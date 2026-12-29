// Ponto de entrada da extensão: liga os comandos, a árvore e a aba ao
// servidor resqui desta janela.
//
// A ativação (onStartupFinished) registra coisas, varre o workspace atrás de
// documentos de API e, conforme `resqui.autoStart`, sobe o processo resqui em
// segundo plano para que clientes MCP enxerguem o workspace imediatamente.

import * as vscode from 'vscode';
import { deveFarejar } from './puro/deteccao';
import { ProvedorDeCodeLens } from './editor/codelens';
import { DetectorDeDocumentos } from './editor/deteccao';
import { PainelDaInterface, type EstadoDaInterface } from './editor/interface';
import { ServidorDoEditor } from './editor/servidor';
import { GerenteDeVinculadas, type EstadoDaVinculada } from './editor/vinculadas';

/**
 * API que activate() devolve só no modo de teste (ExtensionMode.Test): dá ao
 * teste de integração os mesmos caminhos dos comandos e um jeito de observar
 * o estado sem raspar a tela.
 */
export interface ApiDeTeste {
  abrirInterface(): Promise<void>;
  abrirOperacao(uri: vscode.Uri, sourceKey: string): Promise<void>;
  /** Quantos ready a interface mandou. */
  prontosDaInterface(): number;
  estadoDaInterface(): EstadoDaInterface;
  fecharInterface(): void;
  /** Arquivos cujas coleções sincronizadas a extensão acompanha. */
  vinculadas(): EstadoDaVinculada[];
  esperarVinculadas(): Promise<void>;
  /** O token vai junto para o teste conferir o resultado pela API, como qualquer cliente. */
  instancia(): { url: string; porta: number; pid: number; token: string } | undefined;
  detectados(): string[];
  varrer(): Promise<void>;
  parar(): Promise<void>;
}

let descartarTudo: (() => Promise<void>) | undefined;

/** activate registra comandos, árvore e ouvintes. */
export function activate(contexto: vscode.ExtensionContext): ApiDeTeste | undefined {
  const icone = vscode.Uri.joinPath(contexto.extensionUri, 'media', 'resqui-cor.svg');
  const servidor = new ServidorDoEditor(contexto);
  const interfaceDoResqui = new PainelDaInterface(servidor, icone);
  const vinculadas = new GerenteDeVinculadas(servidor, interfaceDoResqui);
  const detector = new DetectorDeDocumentos(
    contexto,
    (uri) => vinculadas.abrirDocumento(uri),
    () => vinculadas.chavesVinculadas,
  );
  const codeLens = new ProvedorDeCodeLens();

  let prontosDaInterface = 0;
  interfaceDoResqui.onPagina(() => prontosDaInterface++);

  contexto.subscriptions.push(
    interfaceDoResqui,
    vinculadas,
    detector,
    codeLens,
    vscode.languages.registerCodeLensProvider([{ language: 'yaml' }, { language: 'json' }, { language: 'jsonc' }], codeLens),
    vinculadas.onVinculosMudaram(() => detector.atualizarVisao()),
    vscode.window.registerTreeDataProvider('resqui.documentos', detector),
    vscode.commands.registerCommand('resqui.open', () => interfaceDoResqui.abrir()),
    vscode.commands.registerCommand('resqui.openDocument', async (alvo?: unknown) => {
      const uri = await escolherDocumento(alvo, detector);
      if (uri) await vinculadas.abrirDocumento(uri);
    }),
    vscode.commands.registerCommand('resqui.testOperation', async (uri?: unknown, sourceKey?: unknown) => {
      if (uri instanceof vscode.Uri && typeof sourceKey === 'string' && sourceKey) {
        await vinculadas.abrirOperacao(uri, sourceKey);
      }
    }),
    vscode.commands.registerCommand('resqui.refreshDocs', () => detector.varrer()),
    vscode.commands.registerCommand('resqui.restart', () => servidor.reiniciarOuAvisar()),
    vscode.commands.registerCommand('resqui.showLog', () => servidor.log.show()),
  );

  // O servidor é descartado à parte, no deactivate, que espera o processo
  // encerrar; nas subscriptions ele seria descartado sem espera.
  descartarTudo = () => servidor.dispose();

  void detector.varrer();
  void servidor.autoIniciar();

  if (contexto.extensionMode !== vscode.ExtensionMode.Test) return undefined;
  return {
    abrirInterface: () => interfaceDoResqui.abrir(),
    abrirOperacao: (uri: vscode.Uri, sourceKey: string) => vinculadas.abrirOperacao(uri, sourceKey),
    prontosDaInterface: () => prontosDaInterface,
    estadoDaInterface: () => interfaceDoResqui.estado,
    fecharInterface: () => interfaceDoResqui.fechar(),
    vinculadas: () => vinculadas.estado,
    esperarVinculadas: () => vinculadas.ocioso(),
    instancia: () => {
      const i = servidor.instancia;
      return i && { url: i.url, porta: i.porta, pid: i.pid, token: i.token };
    },
    detectados: () => detector.lista.map((u) => u.toString()),
    varrer: () => detector.varrer(),
    parar: () => servidor.parar(),
  };
}

/** deactivate para o processo resqui, esperando o desligamento gracioso. */
export async function deactivate(): Promise<void> {
  const descartar = descartarTudo;
  descartarTudo = undefined;
  await descartar?.();
}

// escolherDocumento resolve de onde o comando veio: o recurso clicado (árvore,
// explorador, título do editor), o editor ativo se for json/yaml, ou uma lista
// dos detectados.
async function escolherDocumento(alvo: unknown, detector: DetectorDeDocumentos): Promise<vscode.Uri | undefined> {
  if (alvo instanceof vscode.Uri) return alvo;
  const doc = vscode.window.activeTextEditor?.document;
  if (doc && deveFarejar(doc.languageId, doc.fileName)) return doc.uri;
  return detector.escolher();
}
