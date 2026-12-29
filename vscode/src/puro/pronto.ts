// Leitura da linha "ready" que o resqui escreve na saída padrão no modo
// -managed.
//
// O protocolo é uma única linha JSON compacta, e nada mais vai para a saída
// padrão. Ainda assim o leitor desconfia: o pipe entrega pedaços arbitrários
// (a linha pode chegar partida), um binário errado pode despejar qualquer
// coisa ali, e o endereço anunciado vira a origem em que a aba confia — então
// só se aceita http no loopback, com porta.

/** O que a linha ready anuncia, já conferido. */
export interface Pronto {
  /** Endereço base, sem barra final: http://127.0.0.1:53211 */
  url: string;
  porta: number;
  versao: string;
}

/** Erro de protocolo: a saída padrão não trouxe uma linha ready válida. */
export class ErroDoPronto extends Error {
  constructor(mensagem: string) {
    super(mensagem);
    this.name = 'ErroDoPronto';
  }
}

/**
 * Teto do que se acumula antes da primeira quebra de linha. A linha legítima
 * tem menos de 100 bytes; um binário que escreve megabytes sem "\n" não é o
 * resqui gerenciado e não deve fazer a extensão crescer sem limite.
 */
export const LIMITE_DA_LINHA = 16 * 1024;

/**
 * LeitorDoPronto junta os pedaços da saída padrão até a primeira linha e a
 * interpreta. Depois de entregar a linha ele ignora o resto: o protocolo não
 * prevê mais nada ali, mas o pipe continua sendo drenado por quem o usa.
 */
export class LeitorDoPronto {
  private acumulado = '';
  private terminou = false;

  /**
   * receber devolve o Pronto quando a linha completa chega, undefined
   * enquanto falta pedaço, e lança ErroDoPronto se a linha for inválida.
   */
  receber(pedaco: string): Pronto | undefined {
    if (this.terminou) return undefined;
    this.acumulado += pedaco;
    const fim = this.acumulado.indexOf('\n');
    if (fim < 0) {
      if (this.acumulado.length > LIMITE_DA_LINHA) {
        this.terminou = true;
        throw new ErroDoPronto('ler linha ready: saída padrão sem quebra de linha além do limite');
      }
      return undefined;
    }
    this.terminou = true;
    const linha = this.acumulado.slice(0, fim);
    this.acumulado = '';
    return interpretarPronto(linha);
  }
}

/** interpretarPronto confere uma linha ready isolada. */
export function interpretarPronto(linha: string): Pronto {
  let dados: unknown;
  try {
    dados = JSON.parse(linha.replace(/\r$/, ''));
  } catch {
    throw new ErroDoPronto('ler linha ready: não é JSON');
  }
  if (typeof dados !== 'object' || dados === null) throw new ErroDoPronto('ler linha ready: não é objeto');
  const { event, url, version } = dados as Record<string, unknown>;
  if (event !== 'ready') throw new ErroDoPronto('ler linha ready: evento inesperado');
  if (typeof url !== 'string') throw new ErroDoPronto('ler linha ready: url ausente');
  const versao = typeof version === 'string' ? version : '';
  const { base, porta } = conferirEndereco(url);
  return { url: base, porta, versao };
}

/**
 * conferirEndereco aceita só http em IP de loopback literal com porta. O
 * servidor gerenciado sempre escuta em 127.0.0.1 (a extensão pede assim); um
 * nome como "localhost" depende do resolvedor e um IP de fora exporia a API.
 */
export function conferirEndereco(url: string): { base: string; porta: number } {
  let u: URL;
  try {
    u = new URL(url);
  } catch {
    throw new ErroDoPronto('ler linha ready: url inválida');
  }
  const loopback = /^127(\.\d{1,3}){3}$/.test(u.hostname) || u.hostname === '[::1]';
  if (u.protocol !== 'http:' || !loopback || u.username !== '' || u.password !== '') {
    throw new ErroDoPronto('ler linha ready: url fora do loopback');
  }
  if (u.port === '' || (u.pathname !== '/' && u.pathname !== '') || u.search !== '' || u.hash !== '') {
    throw new ErroDoPronto('ler linha ready: url com formato inesperado');
  }
  return { base: `${u.protocol}//${u.host}`, porta: Number(u.port) };
}
