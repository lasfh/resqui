// Gerente do processo resqui por janela do editor.
//
// A ativação pode subir o processo em segundo plano conforme resqui.autoStart
// (ver editor/servidor.ts); garantir() centraliza três garantias:
//
//   - corrida: chamadas simultâneas compartilham a mesma promessa de subida;
//   - ciclo de vida: fechar stdin pede desligamento gracioso, inclusive se o
//     editor cair sem chamar deactivate;
//   - segredo: RESQUI_TOKEN vai só pelo ambiente e é mascarado antes do log.

import { spawn, type ChildProcess } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { open } from 'node:fs/promises';
import { LeitorDoPronto, ErroDoPronto, type Pronto } from './pronto';

/** O que a subida precisa saber; lido de novo a cada subida (a configuração pode mudar). */
export interface PedidoDeSubida {
  binario: string;
  banco: string;
  /** Porta pedida; 0 deixa o sistema escolher. */
  porta: number;
  /** Idioma do servidor (RESQUI_LANG): pt-BR, en ou es. */
  idioma: string;
  /** Pastas do workspace aberto (RESQUI_WORKSPACES em JSON) para descoberta do MCP. */
  workspaces?: string[];
}

/** Servidor em execução. */
export interface Instancia {
  url: string;
  porta: number;
  versao: string;
  /** Token desta execução: só para o header X-Resqui-Token, nunca para log. */
  token: string;
  pid: number;
}

/** Por que a subida falhou; a camada do editor traduz cada tipo numa mensagem. */
export type TipoDeFalha = 'antigo' | 'saiu' | 'prazo' | 'protocolo' | 'inicio' | 'descartado';

/**
 * O que o sistema disse quando o executável nem chegou a rodar (tipo
 * 'inicio'): o código do erro (ENOEXEC, EBADARCH, ENOENT, EACCES…) e o
 * caminho tentado. A mensagem do Node é para o log; a tela diz o que fazer a
 * partir do código.
 */
export interface FalhaDoSistema {
  codigo: string;
  binario: string;
}

/** Falha de subida, com o fim da saída de erro do processo (já sem o token). */
export class ErroDeSubida extends Error {
  constructor(
    readonly tipo: TipoDeFalha,
    mensagem: string,
    readonly saidaDeErro = '',
    readonly codigo: number | null = null,
    readonly sistema?: FalhaDoSistema,
  ) {
    super(mensagem);
    this.name = 'ErroDeSubida';
  }
}

/** codigoDoErro lê o code de um erro do Node (spawn), ou vazio. */
function codigoDoErro(err: unknown): string {
  const codigo = (err as NodeJS.ErrnoException | undefined)?.code;
  return typeof codigo === 'string' ? codigo : '';
}

/** Resultado da inspeção do cabeçalho do executável no Linux. */
export type FormatoExecutavelLinux = 'valido' | 'elf-outra-arquitetura' | 'invalido';

const MAQUINA_ELF_POR_ARCH: Record<string, number> = {
  ia32: 3,
  ppc64: 21,
  s390x: 22,
  arm: 40,
  x64: 62,
  arm64: 183,
  riscv64: 243,
  loong64: 258,
};

/**
 * formatoExecutavelLinux confere se os primeiros bytes do arquivo são um
 * script com shebang (#!) ou um ELF executável (ET_EXEC/ET_DYN). No Linux com
 * glibc, posix_spawnp cai em /bin/sh ao receber ENOEXEC do kernel, o que
 * transformaria lixo binário ou um executável de outro sistema em erro de
 * sintaxe do shell em vez de falha de início.
 */
export function formatoExecutavelLinux(
  cabecalho: Uint8Array,
  arquitetura: string = process.arch,
): FormatoExecutavelLinux {
  if (cabecalho.length >= 2 && cabecalho[0] === 0x23 && cabecalho[1] === 0x21) {
    return 'valido';
  }
  if (
    cabecalho.length < 20 ||
    cabecalho[0] !== 0x7f ||
    cabecalho[1] !== 0x45 ||
    cabecalho[2] !== 0x4c ||
    cabecalho[3] !== 0x46
  ) {
    return 'invalido';
  }
  const eiClass = cabecalho[4];
  const eiData = cabecalho[5];
  const eiVersion = cabecalho[6];
  if ((eiClass !== 1 && eiClass !== 2) || (eiData !== 1 && eiData !== 2) || eiVersion !== 1) {
    return 'invalido';
  }
  const lerU16 = (offset: number): number =>
    eiData === 1 ? cabecalho[offset] | (cabecalho[offset + 1] << 8) : (cabecalho[offset] << 8) | cabecalho[offset + 1];
  const tipo = lerU16(16);
  if (tipo !== 2 && tipo !== 3) {
    return 'invalido';
  }
  const maquina = lerU16(18);
  const maquinaEsperada = MAQUINA_ELF_POR_ARCH[arquitetura];
  if (maquinaEsperada !== undefined && maquina !== maquinaEsperada) {
    return 'elf-outra-arquitetura';
  }
  return 'valido';
}

async function inspecionarExecutavel(binario: string): Promise<'valido' | 'elf-outra-arquitetura'> {
  if (process.platform !== 'linux') return 'valido';
  let arquivo;
  try {
    arquivo = await open(binario, 'r');
  } catch {
    // Deixa o spawn reportar o erro nativo do sistema (ENOENT, EACCES, EPERM...).
    return 'valido';
  }
  try {
    const buffer = new Uint8Array(64);
    const { bytesRead } = await arquivo.read(buffer, 0, buffer.length, 0);
    const formato = formatoExecutavelLinux(buffer.subarray(0, bytesRead));
    if (formato === 'invalido') {
      throw new ErroDeSubida('inicio', 'iniciar resqui: spawn ENOEXEC', '', null, {
        codigo: 'ENOEXEC',
        binario,
      });
    }
    return formato;
  } finally {
    await arquivo.close();
  }
}

function pareceFalhaDeShellEmBinario(codigo: number | null, saidaDeErro: string): boolean {
  return (
    codigo === 126 ||
    codigo === 127 ||
    /\x7fELF|cannot execute binary file|Exec format error|syntax error/i.test(saidaDeErro)
  );
}

/** Saída que ninguém pediu: o processo morreu com a interface aberta. */
export interface SaidaInesperada {
  codigo: number | null;
  sinal: NodeJS.Signals | null;
  saidaDeErro: string;
}

/** Nível de uma linha de log. */
export type Nivel = 'info' | 'warn' | 'error';

/** Opções do gerente. */
export interface OpcoesDoGerente {
  preparar: () => Promise<PedidoDeSubida>;
  log?: (nivel: Nivel, mensagem: string) => void;
  /** Prazo para a linha ready (padrão: 15 s). */
  prazoDoProntoMs?: number;
  /** Espera após fechar stdin antes de SIGKILL (padrão: 3 s). */
  prazoDaParadaMs?: number;
  /** Ambiente base do filho; o padrão é o do processo atual. */
  ambiente?: NodeJS.ProcessEnv;
}

/** Texto que o pacote flag do Go escreve quando recebe uma flag desconhecida. */
const FLAG_DESCONHECIDA = 'flag provided but not defined';

/** Quanto da saída de erro se guarda para explicar uma falha. */
const TETO_DA_SAIDA_DE_ERRO = 8 * 1024;

interface Execucao {
  filho: ChildProcess;
  instancia: Instancia;
  /** true quando a parada foi pedida: a saída não é "inesperada". */
  esperada: boolean;
  saiu: Promise<void>;
  saidaDeErro: () => string;
}

/** GerenteDoServidor sobe, observa e para o processo resqui. */
export class GerenteDoServidor {
  private atual: Execucao | undefined;
  private subindo: Promise<Instancia> | undefined;
  private parando: Promise<void> | undefined;
  private descartado = false;
  private readonly aoFicarPronto = new Set<(i: Instancia) => void>();
  private readonly aoSairSemPedido = new Set<(s: SaidaInesperada) => void>();

  constructor(private readonly opcoes: OpcoesDoGerente) {}

  /**
   * instancia em execução, se houver. A que já recebeu o pedido de parada não
   * conta: quem pergunta (o DELETE de uma aba fechada no deactivate, por
   * exemplo) falaria com um processo que está saindo.
   */
  get instancia(): Instancia | undefined {
    return this.atual && !this.atual.esperada ? this.atual.instancia : undefined;
  }

  /** onPronto avisa a cada instância nova (primeira subida e reinícios). */
  onPronto(ouvinte: (i: Instancia) => void): () => void {
    this.aoFicarPronto.add(ouvinte);
    return () => this.aoFicarPronto.delete(ouvinte);
  }

  /** onSaidaInesperada avisa quando o processo morre sem que a parada tenha sido pedida. */
  onSaidaInesperada(ouvinte: (s: SaidaInesperada) => void): () => void {
    this.aoSairSemPedido.add(ouvinte);
    return () => this.aoSairSemPedido.delete(ouvinte);
  }

  /**
   * garantir devolve a instância em execução ou sobe uma. Chamadas
   * simultâneas compartilham a mesma subida.
   */
  garantir(): Promise<Instancia> {
    if (this.descartado) return Promise.reject(new ErroDeSubida('descartado', 'subir resqui: extensão desativada'));
    // Instância com parada pedida está morrendo: entregá-la faria o chamador
    // falar com um processo que some em instantes. Quem chega no meio de uma
    // parada (o reinício, por exemplo) espera por ela e recebe a próxima.
    if (this.atual && !this.atual.esperada) return Promise.resolve(this.atual.instancia);
    if (!this.subindo) {
      this.subindo = this.subir().finally(() => {
        this.subindo = undefined;
      });
    }
    return this.subindo;
  }

  /** reiniciar para o processo atual (se houver) e sobe outro. */
  async reiniciar(): Promise<Instancia> {
    await this.subindo?.catch(() => undefined);
    await this.parar();
    return this.garantir();
  }

  /**
   * parar fecha a entrada padrão, espera o desligamento gracioso e, passado o
   * prazo, mata o processo. Chamadas simultâneas esperam a mesma parada.
   */
  parar(): Promise<void> {
    // Marcada já, de forma síncrona: um garantir() logo depois desta chamada
    // não pode receber a instância que vai ser encerrada.
    if (this.atual) this.atual.esperada = true;
    if (!this.parando) {
      this.parando = this.pararAgora().finally(() => {
        this.parando = undefined;
      });
    }
    return this.parando;
  }

  /** dispose para o processo e recusa subidas novas (deactivate da extensão). */
  async dispose(): Promise<void> {
    this.descartado = true;
    await this.subindo?.catch(() => undefined);
    await this.parar();
    this.aoFicarPronto.clear();
    this.aoSairSemPedido.clear();
  }

  private async pararAgora(): Promise<void> {
    // Uma subida em andamento termina antes: senão o processo dela ficaria
    // órfão, vivo depois de a parada ter "terminado".
    await this.subindo?.catch(() => undefined);
    if (this.atual) await this.encerrar(this.atual);
  }

  private async encerrar(execucao: Execucao): Promise<void> {
    execucao.esperada = true;
    this.log('info', `parando o resqui (pid ${execucao.instancia.pid})`);
    execucao.filho.stdin?.end();
    const prazo = this.opcoes.prazoDaParadaMs ?? 3000;
    if (!(await dentroDoPrazo(execucao.saiu, prazo))) {
      this.log('warn', `o resqui não encerrou em ${prazo} ms; matando o processo`);
      execucao.filho.kill('SIGKILL');
      await dentroDoPrazo(execucao.saiu, 2000);
    }
    if (this.atual === execucao) this.atual = undefined;
  }

  private async subir(): Promise<Instancia> {
    await this.parando;
    const pedido = await this.opcoes.preparar();
    const formato = await inspecionarExecutavel(pedido.binario);
    let instancia: Instancia;
    try {
      instancia = await this.tentar(pedido, pedido.porta, formato);
    } catch (err) {
      // A porta lembrada pode ter sido tomada por outro programa desde a última
      // vez. O resqui gerenciado não diz "porta ocupada" de forma estruturada,
      // então qualquer saída antes do ready numa porta fixa ganha uma segunda
      // chance com porta livre; se a causa era outra, ela se repete e é relatada.
      if (!(err instanceof ErroDeSubida) || err.tipo !== 'saiu' || pedido.porta === 0) throw err;
      this.log('warn', `o resqui não subiu na porta ${pedido.porta}; tentando uma porta livre`);
      instancia = await this.tentar(pedido, 0, formato);
    }
    // Desativada no meio da subida: quem chamou dispose já parou o que havia,
    // então este processo recém-nascido é encerrado aqui mesmo.
    if (this.descartado) {
      if (this.atual) await this.encerrar(this.atual);
      throw new ErroDeSubida('descartado', 'subir resqui: extensão desativada');
    }
    for (const ouvinte of this.aoFicarPronto) ouvinte(instancia);
    return instancia;
  }

  private tentar(
    pedido: PedidoDeSubida,
    porta: number,
    formato: 'valido' | 'elf-outra-arquitetura',
  ): Promise<Instancia> {
    const token = randomBytes(32).toString('base64url');
    const args = ['-addr', `127.0.0.1:${porta}`, '-db', pedido.banco, '-managed', '-embed', 'vscode'];
    const ambiente: NodeJS.ProcessEnv = {
      ...(this.opcoes.ambiente ?? process.env),
      RESQUI_TOKEN: token,
      RESQUI_LANG: pedido.idioma,
    };
    if (pedido.workspaces && pedido.workspaces.length > 0) {
      ambiente.RESQUI_WORKSPACES = JSON.stringify(pedido.workspaces);
    }
    const ocultar = (texto: string) => texto.split(token).join('***');

    this.log('info', `iniciando ${pedido.binario} ${args.join(' ')}`);
    let filho: ChildProcess;
    try {
      // Sem shell: caminho com espaço e caracteres especiais vão como estão, e
      // nada do caminho do banco ou do binário é interpretado.
      filho = spawn(pedido.binario, args, {
        env: ambiente,
        stdio: ['pipe', 'pipe', 'pipe'],
        shell: false,
        windowsHide: true,
      });
    } catch (err) {
      return Promise.reject(
        new ErroDeSubida('inicio', `iniciar resqui: ${(err as Error).message}`, '', null, {
          codigo: codigoDoErro(err),
          binario: pedido.binario,
        }),
      );
    }

    // O token é apagado na LINHA, não no pedaço: o pipe corta onde quiser, e
    // apagar pedaço por pedaço deixaria passar as duas metades de um token
    // que caiu na fronteira. Só texto já apagado chega ao log e à saidaDeErro.
    let saidaDeErro = '';
    let resto = '';
    const registrar = (limpo: string, quebra: string) => {
      saidaDeErro = (saidaDeErro + limpo + quebra).slice(-TETO_DA_SAIDA_DE_ERRO);
      const linha = limpo.replace(/\r$/, '');
      if (linha.trim() !== '') this.log('info', linha);
    };
    filho.stderr?.setEncoding('utf8');
    filho.stderr?.on('data', (pedaco: string) => {
      const linhas = (resto + pedaco).split('\n');
      resto = linhas.pop() ?? '';
      for (const linha of linhas) registrar(ocultar(linha), '\n');
      // Linha sem fim além do teto: sai o que já não pode ser começo de um
      // token (fica para trás o bastante para completá-lo), e a memória não
      // cresce com um processo que escreve sem "\n".
      if (resto.length > TETO_DA_SAIDA_DE_ERRO) {
        const limpo = ocultar(resto);
        const corte = Math.max(0, limpo.length - (token.length - 1));
        registrar(limpo.slice(0, corte), '');
        resto = limpo.slice(corte);
      }
    });
    filho.stderr?.on('end', () => {
      if (resto !== '') registrar(ocultar(resto), '');
      resto = '';
    });
    // EPIPE ao fechar a entrada de um processo que já morreu não é erro nosso.
    filho.stdin?.on('error', () => undefined);

    // 'close' e não 'exit': o 'exit' pode chegar antes de a saída de erro ser
    // lida até o fim, e é nela que está o motivo da falha (inclusive o "flag
    // provided but not defined" do binário antigo). A entrada padrão não entra
    // na conta do 'close', então fechá-la não atrasa nada.
    const saiu = new Promise<{ codigo: number | null; sinal: NodeJS.Signals | null }>((resolve) => {
      filho.once('close', (codigo: number | null, sinal: NodeJS.Signals | null) => resolve({ codigo, sinal }));
    });

    return new Promise<Instancia>((resolve, reject) => {
      let resolvido = false;
      const prazoMs = this.opcoes.prazoDoProntoMs ?? 15000;
      const falhar = (erro: ErroDeSubida) => {
        if (resolvido) return;
        resolvido = true;
        clearTimeout(relogio);
        filho.kill('SIGKILL');
        reject(erro);
      };
      const relogio = setTimeout(() => {
        falhar(new ErroDeSubida('prazo', `subir resqui: sem linha ready em ${prazoMs} ms`, saidaDeErro));
      }, prazoMs);

      filho.once('error', (err) => {
        falhar(
          new ErroDeSubida('inicio', `iniciar resqui: ${ocultar(err.message)}`, saidaDeErro, null, {
            codigo: codigoDoErro(err),
            binario: pedido.binario,
          }),
        );
      });

      const leitor = new LeitorDoPronto();
      filho.stdout?.setEncoding('utf8');
      filho.stdout?.on('data', (pedaco: string) => {
        if (resolvido) return; // drena o pipe; o protocolo não prevê nada depois do ready
        let pronto: Pronto | undefined;
        try {
          pronto = leitor.receber(pedaco);
        } catch (err) {
          const msg = err instanceof ErroDoPronto ? err.message : String(err);
          falhar(new ErroDeSubida('protocolo', `subir resqui: ${msg}`, saidaDeErro));
          return;
        }
        if (!pronto) return;
        resolvido = true;
        clearTimeout(relogio);
        const instancia: Instancia = { ...pronto, token, pid: filho.pid ?? 0 };
        const execucao: Execucao = {
          filho,
          instancia,
          esperada: false,
          saiu: saiu.then(() => undefined),
          saidaDeErro: () => saidaDeErro,
        };
        this.atual = execucao;
        this.log('info', `resqui pronto em ${instancia.url} (versão ${instancia.versao || '?'}, pid ${instancia.pid})`);
        void saiu.then(({ codigo, sinal }) => this.aoSair(execucao, codigo, sinal));
        resolve(instancia);
      });

      void saiu.then(({ codigo }) => {
        if (resolvido) return;
        if (formato === 'elf-outra-arquitetura' && pareceFalhaDeShellEmBinario(codigo, saidaDeErro)) {
          falhar(
            new ErroDeSubida('inicio', 'iniciar resqui: spawn ENOEXEC', saidaDeErro, null, {
              codigo: 'ENOEXEC',
              binario: pedido.binario,
            }),
          );
          return;
        }
        // Binário de antes do modo gerenciado: o pacote flag recusa as flags
        // novas. Reconhecer o caso vira uma mensagem que diz o que fazer.
        const tipo: TipoDeFalha = saidaDeErro.includes(FLAG_DESCONHECIDA) ? 'antigo' : 'saiu';
        falhar(new ErroDeSubida(tipo, `subir resqui: o processo saiu com código ${codigo} antes de ficar pronto`, saidaDeErro, codigo));
      });
    });
  }

  private aoSair(execucao: Execucao, codigo: number | null, sinal: NodeJS.Signals | null): void {
    if (this.atual === execucao) this.atual = undefined;
    if (execucao.esperada) {
      this.log('info', `resqui encerrado (código ${codigo ?? sinal})`);
      return;
    }
    this.log('error', `o resqui parou sem ser pedido (código ${codigo ?? sinal})`);
    const saida: SaidaInesperada = { codigo, sinal, saidaDeErro: execucao.saidaDeErro() };
    for (const ouvinte of this.aoSairSemPedido) ouvinte(saida);
  }

  private log(nivel: Nivel, mensagem: string): void {
    this.opcoes.log?.(nivel, mensagem);
  }
}

/** dentroDoPrazo diz se a promessa terminou antes do prazo. */
function dentroDoPrazo(p: Promise<unknown>, ms: number): Promise<boolean> {
  return new Promise((resolve) => {
    const relogio = setTimeout(() => resolve(false), ms);
    p.then(
      () => {
        clearTimeout(relogio);
        resolve(true);
      },
      () => {
        clearTimeout(relogio);
        resolve(true);
      },
    );
  });
}
