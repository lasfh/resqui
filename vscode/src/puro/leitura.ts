// Leitura estável de um arquivo vinculado na sincronização de fundo: garante
// que conteúdo ainda em gravação não seja enviado (um YAML truncado pode
// continuar válido e fazer o servidor remover requisições). O adiador sozinho
// não basta porque o Serializador repete na hora e o vigia do macOS pode
// agrupar eventos durante escritas em fluxo.

/** Estado do arquivo no disco, segundo um stat. */
export interface EstadoNoDisco {
  /** Última modificação, em milissegundos desde a época. */
  mtimeMs: number;
  /** Tamanho em bytes. */
  tamanho: number;
}

/** Conteúdo lido do disco: o texto e quantos bytes vieram (BOM incluído). */
export interface ConteudoLido {
  texto: string;
  bytes: number;
}

/** O que fazer com o conteúdo lido numa sincronização de fundo. */
export type DecisaoDaLeitura = 'enviar' | 'reagendar' | 'desistir';

/** O que a decisão precisa saber. */
export interface LeituraParaDecidir {
  /** Há uma rodada agendada pelo adiador (o arquivo mudou depois que esta começou). */
  pendente: boolean;
  agoraMs: number;
  /** A espera depois da última mudança (a mesma do adiador). */
  esperaMs: number;
  /** Bytes que a leitura trouxe. */
  bytesLidos: number;
  /** O stat feito DEPOIS da leitura. */
  disco: EstadoNoDisco;
  /** O stat da última rodada que reagendou, se a anterior reagendou. */
  adiado?: EstadoNoDisco;
}

/**
 * decidirLeitura diz se o conteúdo lido pode ir ao servidor.
 *
 * - Mudança mais nova agendada: desiste — a rodada agendada lê de novo.
 * - Modificado há menos que a espera: reagenda (alguém está escrevendo).
 *   mtime no futuro (relógio de outra máquina, num disco de rede) não adia:
 *   senão adiaria até o relógio alcançá-lo, ou para sempre; mtime zero dá
 *   uma idade enorme e também não adia.
 * - Tamanho no disco diferente dos bytes lidos: o arquivo mudou entre a
 *   leitura e o stat; reagenda. Se o stat é o MESMO da rodada que reagendou
 *   (nada mudou em meio segundo), a diferença é do sistema de arquivos, que
 *   informa um tamanho que não é o do conteúdo — esperar não a resolve, e a
 *   leitura vai.
 */
export function decidirLeitura(l: LeituraParaDecidir): DecisaoDaLeitura {
  if (l.pendente) return 'desistir';
  const idade = l.agoraMs - l.disco.mtimeMs;
  if (idade >= 0 && idade < l.esperaMs) return 'reagendar';
  if (l.disco.tamanho !== l.bytesLidos && !mesmoEstado(l.disco, l.adiado)) return 'reagendar';
  return 'enviar';
}

function mesmoEstado(a: EstadoNoDisco, b: EstadoNoDisco | undefined): boolean {
  return b !== undefined && a.mtimeMs === b.mtimeMs && a.tamanho === b.tamanho;
}

/** O disco de um arquivo vinculado (a camada do editor lê pelo VS Code; o teste, de um dublê). */
export interface DiscoDoArquivo {
  ler(): Promise<ConteudoLido>;
  estado(): Promise<EstadoNoDisco>;
}

/** O adiador do vínculo, só no que a leitura usa. */
export interface AdiadorDaLeitura {
  readonly pendente: boolean;
  pedir(): void;
}

/**
 * LeitorEstavel lê o arquivo de um vínculo para a sincronização de fundo:
 * devolve o texto quando ele pode ir ao servidor e undefined quando a rodada
 * deve desistir — e, se for o caso, já pediu ao adiador uma rodada mais
 * tarde. Guarda o stat da última rodada que reagendou (veja decidirLeitura).
 */
export class LeitorEstavel {
  private adiado: EstadoNoDisco | undefined;

  constructor(
    private readonly disco: DiscoDoArquivo,
    private readonly adiador: AdiadorDaLeitura,
    private readonly esperaMs: number,
    private readonly agora: () => number = Date.now,
  ) {}

  /** ler lança a falha da leitura ou do stat para quem chamou decidir o que dizer. */
  async ler(): Promise<string | undefined> {
    const lido = await this.disco.ler();
    const disco = await this.disco.estado();
    const decisao = decidirLeitura({
      pendente: this.adiador.pendente,
      agoraMs: this.agora(),
      esperaMs: this.esperaMs,
      bytesLidos: lido.bytes,
      disco,
      adiado: this.adiado,
    });
    if (decisao === 'desistir') return undefined;
    if (decisao === 'reagendar') {
      this.adiado = disco;
      this.adiador.pedir();
      return undefined;
    }
    this.adiado = undefined;
    return lido.texto;
  }
}

// O bit de arquivo comum do vscode.FileType (File = 1; a API é estável, e o
// teste confere contra a declaração do @types/vscode).
const TIPO_ARQUIVO = 1;

/**
 * arquivoComum diz se o tipo do stat (vscode.FileType) é de arquivo comum.
 * O stat segue o link simbólico: um link para arquivo comum vem como
 * File|SymbolicLink e passa; um link para /dev/zero vem como
 * SymbolicLink|Unknown, com tamanho 0 — o teto de 32 MiB não o pegaria, e a
 * leitura não acabaria nunca. Pasta, dispositivo e FIFO também não passam.
 */
export function arquivoComum(tipo: number): boolean {
  return (tipo & TIPO_ARQUIVO) !== 0;
}

/**
 * textoDoArquivo decodifica o conteúdo do disco em UTF-8 e conta os bytes
 * como vieram: o decodificador tira o BOM do texto, e comparar o tamanho do
 * stat com o texto acusaria, à toa, um arquivo que ainda está mudando.
 */
export function textoDoArquivo(dados: Uint8Array): ConteudoLido {
  return { texto: new TextDecoder('utf-8').decode(dados), bytes: dados.byteLength };
}
