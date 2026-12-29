// Chamada HTTP comum à API do resqui, usada pelos clientes em src/puro/.
//
// Toda chamada leva o X-Resqui-Token: o token desta execução é a única coisa
// que separa a API de qualquer outro processo da máquina. O fetch global do
// Node basta — a extensão não traz dependência de runtime.

/** Teto do documento: o mesmo limite do servidor (32 MiB). */
export const TETO_DO_DOCUMENTO = 32 * 1024 * 1024;

/** Prazo de cada chamada. Documento grande demora para converter, mas não para sempre. */
const PRAZO_MS = 60_000;

/**
 * De onde veio o texto de um ErroDaApi: do servidor (o error do corpo, já no
 * idioma pedido, pode ir para a tela) ou daqui (texto em português para o
 * log; a tela diz o motivo pela tradução da camada do editor).
 */
export type OrigemDoErro = 'servidor' | 'status' | 'resposta' | 'local';

/** Erro devolvido pela API, com o status e a mensagem do servidor. */
export class ErroDaApi extends Error {
  constructor(
    readonly status: number,
    mensagem: string,
    readonly origem: OrigemDoErro = 'local',
  ) {
    super(mensagem);
    this.name = 'ErroDaApi';
  }

  /** documentoInvalido: o conteúdo não é Swagger 2.0/OpenAPI 3 legível (422). */
  get documentoInvalido(): boolean {
    return this.status === 422;
  }
}

/** Assinatura do fetch, injetável no teste. */
export type Buscar = typeof fetch;

/**
 * DestinoDaApi é um servidor específico: a base e o token daquela execução, e
 * o idioma em que as mensagens de erro devem vir.
 */
export interface DestinoDaApi {
  base: string;
  token: string;
  /** Idioma das mensagens de erro (Accept-Language). */
  idioma: string;
  buscar?: Buscar;
}

/**
 * chamarApi é a chamada comum a todos os clientes da API do resqui: token,
 * idioma, prazo, nada de redirecionamento (a resposta de outro endereço não
 * é do resqui) e o erro com a mensagem do servidor quando ele mandou uma.
 * O corpo já vem serializado: cada cliente confere o próprio teto antes.
 * rotulo entra só no texto dos erros montados aqui, que vão para o log.
 */
export async function chamarApi(destino: DestinoDaApi, metodo: string, caminho: string, rotulo: string, corpo?: string): Promise<unknown> {
  const headers: Record<string, string> = {
    'X-Resqui-Token': destino.token,
    'Accept-Language': destino.idioma,
  };
  if (corpo !== undefined) headers['Content-Type'] = 'application/json';
  const resposta = await (destino.buscar ?? fetch)(destino.base + caminho, {
    method: metodo,
    headers,
    body: corpo,
    redirect: 'error',
    signal: AbortSignal.timeout(PRAZO_MS),
  });
  if (resposta.status === 204) return undefined;
  const texto = await resposta.text();
  if (!resposta.ok) throw erroDaResposta(texto, resposta.status, metodo, rotulo);
  try {
    return JSON.parse(texto);
  } catch {
    throw new ErroDaApi(resposta.status, `${metodo.toLowerCase()} ${rotulo}: resposta não é JSON`, 'resposta');
  }
}

/**
 * criarSessaoDeInterface troca o token mestre desta execução por um
 * sessionToken efêmero entregue ao iframe via postMessage. O token mestre
 * permanece apenas no processo Node da extensão.
 */
export async function criarSessaoDeInterface(destino: DestinoDaApi): Promise<string> {
  const dados = (await chamarApi(
    destino,
    'POST',
    '/api/auth/session',
    'sessão da interface',
    JSON.stringify({ mode: 'token' }),
  )) as { sessionToken?: unknown };
  if (typeof dados?.sessionToken !== 'string' || dados.sessionToken === '') {
    throw new ErroDaApi(200, 'post sessão da interface: sessionToken ausente', 'resposta');
  }
  return dados.sessionToken;
}

// A mensagem do servidor (no idioma pedido) é o que a faixa de aviso mostra;
// sem ela fica um texto técnico com o status, só para o log.
function erroDaResposta(texto: string, status: number, metodo: string, rotulo: string): ErroDaApi {
  try {
    const dados = JSON.parse(texto) as { error?: unknown };
    if (typeof dados.error === 'string' && dados.error !== '') return new ErroDaApi(status, dados.error, 'servidor');
  } catch {
    // corpo não é JSON: cai no texto genérico
  }
  return new ErroDaApi(status, `${metodo.toLowerCase()} ${rotulo}: status ${status}`, 'status');
}

/**
 * Por que uma chamada falhou, em termos que a camada do editor traduz. O
 * texto dos erros montados aqui é português, para o log; o do Node ("fetch
 * failed") é inglês. Nenhum dos dois vai para a tela: só a mensagem que o
 * servidor mandou, que já vem no idioma pedido.
 */
export type MotivoDaFalha =
  | { tipo: 'servidor'; mensagem: string }
  | { tipo: 'status'; status: number }
  | { tipo: 'grande' }
  | { tipo: 'prazo' }
  | { tipo: 'rede' }
  | { tipo: 'inesperado' };

/** motivoDaFalha classifica o erro de uma chamada à API (chamarApi). */
export function motivoDaFalha(err: unknown): MotivoDaFalha {
  if (err instanceof ErroDaApi) {
    if (err.origem === 'servidor') return { tipo: 'servidor', mensagem: err.message };
    if (err.status === 413) return { tipo: 'grande' };
    if (err.origem === 'status') return { tipo: 'status', status: err.status };
    return { tipo: 'inesperado' };
  }
  // AbortSignal.timeout rejeita com TimeoutError; o fetch do Node, sem
  // conexão (servidor fora do ar, porta fechada), com TypeError.
  if (err instanceof Error && err.name === 'TimeoutError') return { tipo: 'prazo' };
  if (err instanceof TypeError) return { tipo: 'rede' };
  return { tipo: 'inesperado' };
}

/**
 * UltimoEnvio lembra o último conteúdo que o servidor respondeu (aceitando ou
 * recusando com 422), de qual processo, e a faixa de aviso que a resposta
 * deixou. Mandar de novo o mesmo conteúdo ao mesmo processo é desperdício,
 * mas a faixa precisa voltar a ser a daquela resposta: uma falha no meio do
 * caminho (documento grande demais, servidor sem responder) deixa a sua, e
 * desfazer a edição até o conteúdo enviado não pode deixá-la sobre uma
 * coleção que está certa.
 */
export class UltimoEnvio<I> {
  private registro: { instancia: I; conteudo: string; aviso: string } | undefined;

  /** registrar guarda o envio que o servidor respondeu e a faixa que ficou. */
  registrar(instancia: I, conteudo: string, aviso: string): void {
    this.registro = { instancia, conteudo, aviso };
  }

  /** esquecer faz o próximo envio ir de qualquer jeito (a fonte mudou de natureza). */
  esquecer(): void {
    this.registro = undefined;
  }

  /**
   * avisoSeRepetido devolve a faixa que deve estar na tela quando o conteúdo
   * já é o que o servidor respondeu; undefined quando é preciso enviar.
   */
  avisoSeRepetido(instancia: I, conteudo: string): string | undefined {
    const r = this.registro;
    return r && r.instancia === instancia && r.conteudo === conteudo ? r.aviso : undefined;
  }
}
