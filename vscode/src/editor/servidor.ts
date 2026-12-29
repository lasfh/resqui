// Servidor do editor: o gerente do processo (puro) ligado à configuração, ao
// estado do workspace, ao canal de log e às mensagens para a pessoa.

import { access } from 'node:fs/promises';
import * as path from 'node:path';
import * as vscode from 'vscode';
import { deveAutoIniciar, normalizarModoAutoStart } from '../puro/autostart';
import { ErroDoBinario, escolherBinario } from '../puro/binario';
import { idiomaDoResqui } from '../puro/idioma';
import { semLinks } from '../puro/notificacao';
import {
  ErroDeSubida,
  GerenteDoServidor,
  type Instancia,
  type PedidoDeSubida,
  type SaidaInesperada,
} from '../puro/processo';

/** Chave do workspaceState com a porta da última execução, para manter a origem estável. */
const CHAVE_DA_PORTA = 'resqui.porta';

/** ServidorDoEditor é o único dono do processo resqui desta janela. */
export class ServidorDoEditor implements vscode.Disposable {
  readonly log: vscode.LogOutputChannel;
  private readonly gerente: GerenteDoServidor;
  private readonly prontoEmissor = new vscode.EventEmitter<Instancia>();

  /** onPronto avisa a cada instância nova; as abas recriam sessões e recarregam. */
  readonly onPronto = this.prontoEmissor.event;

  constructor(private readonly contexto: vscode.ExtensionContext) {
    this.log = vscode.window.createOutputChannel('Resqui', { log: true });
    this.gerente = new GerenteDoServidor({
      preparar: () => this.preparar(),
      log: (nivel, mensagem) => this.log[nivel](mensagem),
    });
    this.gerente.onPronto((instancia) => {
      void this.contexto.workspaceState.update(CHAVE_DA_PORTA, instancia.porta);
      this.prontoEmissor.fire(instancia);
    });
    this.gerente.onSaidaInesperada((saida) => void this.avisarSaida(saida));
  }

  /** instancia em execução, se houver. */
  get instancia(): Instancia | undefined {
    return this.gerente.instancia;
  }

  /** garantir sobe o servidor se preciso; lança o erro da subida. */
  garantir(): Promise<Instancia> {
    return this.gerente.garantir();
  }

  /**
   * autoIniciar sobe o servidor em segundo plano conforme `resqui.autoStart`,
   * sem mostrar aviso de erro na abertura do editor (falhas ficam só no log).
   */
  async autoIniciar(): Promise<void> {
    const config = vscode.workspace.getConfiguration('resqui');
    const modo = normalizarModoAutoStart(config.get<string>('autoStart'));
    const temWorkspace = (vscode.workspace.workspaceFolders?.length ?? 0) > 0;
    const portaSalva = this.contexto.workspaceState.get<number>(CHAVE_DA_PORTA, 0);
    let bancoExiste = false;
    if (
      modo === 'whenUsed' &&
      temWorkspace &&
      !(Number.isInteger(portaSalva) && portaSalva > 0 && portaSalva < 65536)
    ) {
      const configurado = (config.inspect<string>('databasePath')?.globalValue ?? '').trim();
      if (configurado === '' && this.contexto.storageUri) {
        bancoExiste = await arquivoExiste(vscode.Uri.joinPath(this.contexto.storageUri, 'resqui.db').fsPath);
      }
    }
    if (!deveAutoIniciar({ modo, temWorkspace, bancoExiste, portaSalva })) return;
    try {
      await this.gerente.garantir();
    } catch (err) {
      if (err instanceof ErroDeSubida && err.tipo === 'descartado') return;
      this.log.warn(`auto-start do servidor não concluiu: ${err instanceof Error ? err.message : String(err)}`);
    }
  }

  /** garantirOuAvisar sobe o servidor e, se não der, explica à pessoa; undefined na falha. */
  async garantirOuAvisar(): Promise<Instancia | undefined> {
    try {
      return await this.gerente.garantir();
    } catch (err) {
      await this.avisarFalha(err);
      return undefined;
    }
  }

  /** reiniciarOuAvisar para e sobe de novo; as abas abertas se atualizam pelo onPronto. */
  async reiniciarOuAvisar(): Promise<Instancia | undefined> {
    try {
      return await this.gerente.reiniciar();
    } catch (err) {
      await this.avisarFalha(err);
      return undefined;
    }
  }

  /** parar encerra o processo (o próximo comando sobe outro). */
  parar(): Promise<void> {
    return this.gerente.parar();
  }

  /** dispose para o processo; o deactivate espera por ele. */
  async dispose(): Promise<void> {
    await this.gerente.dispose();
    this.prontoEmissor.dispose();
    this.log.dispose();
  }

  private async preparar(): Promise<PedidoDeSubida> {
    const config = vscode.workspace.getConfiguration('resqui');
    // Lê apenas globalValue para que um .vscode/settings.json do repositório
    // não defina o executável rodado nem o local do banco.
    const binario = await escolherBinario({
      configurado: config.inspect<string>('binaryPath')?.globalValue ?? '',
      dirDaExtensao: this.contexto.extensionPath,
      path: process.env.PATH ?? '',
      plataforma: process.platform,
    });
    this.log.info(`binário do resqui: ${binario.caminho} (${binario.origem})`);
    const porta = this.contexto.workspaceState.get<number>(CHAVE_DA_PORTA, 0);
    return {
      binario: binario.caminho,
      banco: await this.caminhoDoBanco(config.inspect<string>('databasePath')?.globalValue ?? ''),
      porta: Number.isInteger(porta) && porta > 0 && porta < 65536 ? porta : 0,
      idioma: idiomaDoResqui(vscode.env.language),
      workspaces: (vscode.workspace.workspaceFolders ?? []).map((f) => f.uri.fsPath),
    };
  }

  // Banco isolado por workspace; sem workspace aberto, usa o armazenamento global.
  private async caminhoDoBanco(configurado: string): Promise<string> {
    const limpo = configurado.trim();
    if (limpo !== '') {
      if (!path.isAbsolute(limpo)) throw new ErroDoBanco(limpo);
      return limpo;
    }
    const dir = this.contexto.storageUri ?? this.contexto.globalStorageUri;
    await vscode.workspace.fs.createDirectory(dir);
    return vscode.Uri.joinPath(dir, 'resqui.db').fsPath;
  }

  private async avisarSaida(saida: SaidaInesperada): Promise<void> {
    const reiniciar = vscode.l10n.t('Restart');
    const verLog = vscode.l10n.t('Show log');
    const escolha = await vscode.window.showWarningMessage(
      vscode.l10n.t('The Resqui server stopped unexpectedly (exit code {0}).', String(saida.codigo ?? saida.sinal)),
      reiniciar,
      verLog,
    );
    if (escolha === reiniciar) await this.reiniciarOuAvisar();
    else if (escolha === verLog) this.log.show();
  }

  private async avisarFalha(err: unknown): Promise<void> {
    this.log.error(err instanceof Error ? err.message : String(err));
    const mensagem = mensagemDaFalha(err);
    if (mensagem === undefined) return;
    const verLog = vscode.l10n.t('Show log');
    const abrirConfig = vscode.l10n.t('Open settings');
    // Executável que o sistema não roda (outra arquitetura, arquivo
    // truncado, interpretador que falta) também se resolve na configuração.
    const naConfiguracao =
      err instanceof ErroDoBinario || err instanceof ErroDoBanco || (err instanceof ErroDeSubida && err.tipo === 'inicio');
    const acoes = naConfiguracao ? [abrirConfig, verLog] : [verLog];
    const escolha = await vscode.window.showErrorMessage(mensagem, ...acoes);
    if (escolha === verLog) this.log.show();
    else if (escolha === abrirConfig) await vscode.commands.executeCommand('workbench.action.openSettings', 'resqui');
  }
}

/** Caminho de banco configurado que não é absoluto. */
class ErroDoBanco extends Error {
  constructor(readonly caminho: string) {
    super(`escolher banco do resqui: caminho configurado não é absoluto: ${caminho}`);
    this.name = 'ErroDoBanco';
  }
}

/**
 * mensagemDaFalha põe a falha de subida em termos de quem usa: o que houve e
 * o que fazer, no idioma do editor. O err.message é português, para o log, e
 * não entra aqui; o que vem de fora (caminho, saída do processo) passa por
 * semLinks antes de ir para uma notificação. undefined: nada a dizer (a
 * extensão está sendo desativada).
 */
export function mensagemDaFalha(err: unknown): string | undefined {
  if (err instanceof ErroDoBinario) {
    switch (err.motivo) {
      case 'relativo':
        return vscode.l10n.t('The resqui.binaryPath setting must be an absolute path: {0}', semLinks(err.caminho));
      case 'inexistente':
        return vscode.l10n.t('The file in resqui.binaryPath does not exist or is not executable: {0}', semLinks(err.caminho));
      case 'nenhum':
        return vscode.l10n.t('The Resqui executable was not found. Install Resqui or set resqui.binaryPath.');
    }
  }
  if (err instanceof ErroDoBanco) {
    return vscode.l10n.t('The resqui.databasePath setting must be an absolute path: {0}', semLinks(err.caminho));
  }
  if (err instanceof ErroDeSubida) {
    switch (err.tipo) {
      case 'antigo':
        return vscode.l10n.t('This Resqui binary is too old for the extension. Update Resqui.');
      case 'saiu':
        return vscode.l10n.t('Resqui exited before it was ready: {0}', semLinks(ultimaLinha(err.saidaDeErro) || String(err.codigo)));
      case 'prazo':
        return vscode.l10n.t('Resqui did not report that it was ready within 15 seconds.');
      case 'protocolo':
        return vscode.l10n.t('Resqui answered in an unexpected way. Check the log.');
      case 'inicio':
        return mensagemDoInicio(err);
      case 'descartado':
        return undefined;
    }
  }
  return vscode.l10n.t('Could not start Resqui. Check the log.');
}

// O executável nem chegou a rodar: o código do sistema diz o que fazer.
// ENOEXEC e EBADARCH (macOS) são o binário de outra plataforma ou um arquivo
// que não é executável de verdade; ENOENT, com o arquivo já conferido, é o
// interpretador de um script que não existe.
function mensagemDoInicio(err: ErroDeSubida): string {
  const binario = semLinks(err.sistema?.binario ?? '');
  switch (err.sistema?.codigo) {
    case 'ENOEXEC':
    case 'EBADARCH':
    case 'EFTYPE':
      return vscode.l10n.t('The file {0} is not a Resqui executable for this system. Check resqui.binaryPath.', binario);
    case 'ENOENT':
      return vscode.l10n.t('Could not run {0}: the file, or the interpreter it asks for, does not exist.', binario);
    case 'EACCES':
    case 'EPERM':
      return vscode.l10n.t('Could not run {0}: permission denied.', binario);
    case undefined:
    case '':
      return vscode.l10n.t('Could not start Resqui. Check the log.');
    default:
      return vscode.l10n.t('Could not start Resqui (system error {0}). Check the log.', err.sistema?.codigo ?? '');
  }
}

// A última linha da saída de erro costuma ser a causa ("listen tcp ...: bind:
// address already in use"); o resto fica no log.
function ultimaLinha(texto: string): string {
  const linhas = texto.split('\n').map((l) => l.trim()).filter((l) => l !== '');
  const ultima = linhas.at(-1) ?? '';
  return ultima.length > 300 ? ultima.slice(0, 300) + '…' : ultima;
}

function arquivoExiste(caminho: string): Promise<boolean> {
  return access(caminho).then(
    () => true,
    () => false,
  );
}
