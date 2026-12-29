/**
 * Cliente das rotas de token do OAuth 2.0, e a conta pura em volta delas: a
 * espera crescente enquanto o login acontece no navegador e a frase da
 * validade.
 *
 * A troca do código pelo token é sempre do servidor (a página só fala com o
 * próprio resqui, e o segredo do cliente não deve passar pelo navegador). Aqui
 * se pede, se acompanha e se remove — nunca se vê o token.
 */

// A extensão vai escrita porque este módulo também é carregado direto pelo
// Node, nos testes, e lá ela é obrigatória num import de valor.
import { textos, type Textos } from '../i18n/index.ts'
import { post, request } from './api.ts'
import type { EstadoDoToken, Pendencia, PedidoDeToken, TokenInfo, TokenObtido } from './oauth-types'

export const oauthApi = {
  /** O que há guardado para esta configuração, e a URL de retorno do resqui. */
  status: (pedido: PedidoDeToken) => post<EstadoDoToken>('/oauth2/token/status', pedido),

  /**
   * Pede um token. `force` busca outro mesmo havendo um válido guardado — é o
   * "Obter novo token" de quem trocou o escopo no provedor.
   */
  obter: (pedido: PedidoDeToken, force = false) =>
    post<TokenObtido>('/oauth2/token', force ? { ...pedido, force } : pedido),

  /** Como está o login iniciado no navegador. */
  pendencia: (state: string, signal?: AbortSignal) =>
    request<Pendencia>(`/oauth2/pending/${encodeURIComponent(state)}`, { signal }),

  /**
   * Plano B: a URL em que o provedor parou, colada da barra de endereços. Serve
   * quando a URL de retorno não é a do resqui — uma coleção vinda do Postman —
   * e no fluxo implícito, que traz o token no fragmento.
   */
  colar: (state: string, url: string) =>
    post<Pendencia>(`/oauth2/pending/${encodeURIComponent(state)}/paste`, { url }),

  /** Remove o token guardado para esta configuração. */
  esquecer: (pedido: PedidoDeToken) =>
    request<void>('/oauth2/token', { method: 'DELETE', body: JSON.stringify(pedido) }),
}

/** Diz se a resposta de `obter` pede o navegador. */
export function pedeNavegador(r: TokenObtido): r is { authUrl: string; state: string } {
  return 'authUrl' in r && typeof r.authUrl === 'string' && r.authUrl !== ''
}

// ---- Para onde o login volta -----------------------------------------------------

/** O endereço comparável de uma URL de retorno; null quando o texto não é uma URL. */
function enderecoDeRetorno(url: string): string | null {
  if (!URL.canParse(url)) return null
  const u = new URL(url)
  // O provedor devolve a pessoa ao mesmo computador pelos dois nomes.
  const host = u.hostname === 'localhost' ? '127.0.0.1' : u.hostname
  return `${u.protocol}//${host}:${u.port}${u.pathname}`
}

/**
 * Diz se uma URL de retorno, já com as variáveis resolvidas, é a rota deste
 * Resqui (`doResqui`, a que o status devolve). `localhost` e `127.0.0.1` são o
 * mesmo lugar: muito provedor só aceita cadastrar um dos dois.
 */
export function voltaAoResqui(retorno: string, doResqui: string): boolean {
  const endereco = enderecoDeRetorno(retorno)
  return endereco !== null && endereco === enderecoDeRetorno(doResqui)
}

/**
 * Diz se o login de `authUrl` termina sozinho, voltando para este Resqui. Olha
 * o `redirect_uri` que vai mesmo ao provedor, que o servidor já resolveu, e não
 * o campo da tela, que pode ter `{{variáveis}}`. Sem saber qual é a rota do
 * Resqui, a resposta é sim: a espera acontece de todo jeito, e colar a URL
 * continua à mão.
 */
export function loginVoltaSozinho(authUrl: string, doResqui: string | undefined): boolean {
  if (!doResqui || !URL.canParse(authUrl)) return true
  const retorno = new URL(authUrl).searchParams.get('redirect_uri')
  return !retorno || voltaAoResqui(retorno, doResqui)
}

// ---- Espera pelo login no navegador --------------------------------------------

/** A primeira consulta sai logo; a espera entre elas cresce até este teto. */
export const ESPERA_INICIAL_MS = 1000
export const ESPERA_MAXIMA_MS = 5000
/**
 * Quanto se espera pelo login antes de desistir. É a validade da autorização
 * pendente no servidor (cerca de dez minutos): depois disso o `state` já não
 * vale, e insistir só daria erro.
 */
export const LIMITE_DO_LOGIN_MS = 10 * 60 * 1000

/**
 * A espera antes da consulta de número `tentativa` (a partir de 0). Cresce
 * meia vez a cada volta: quem conclui o login em segundos vê o resultado em
 * segundos, e quem foi buscar a senha não deixa a página consultando a cada
 * segundo por dez minutos.
 */
export function proximaEspera(tentativa: number): number {
  const ms = ESPERA_INICIAL_MS * 1.5 ** Math.max(0, tentativa)
  return Math.min(Math.round(ms), ESPERA_MAXIMA_MS)
}

/** Espera `ms`, ou rejeita com AbortError assim que o sinal for abortado. */
export function esperar(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(new DOMException('Cancelado', 'AbortError'))
      return
    }
    const id = setTimeout(() => {
      signal?.removeEventListener('abort', aoAbortar)
      resolve()
    }, ms)
    function aoAbortar() {
      clearTimeout(id)
      reject(new DOMException('Cancelado', 'AbortError'))
    }
    signal?.addEventListener('abort', aoAbortar, { once: true })
  })
}

export interface OpcoesDeAcompanhamento {
  signal?: AbortSignal
  /** Chamado a cada consulta ainda pendente, com o número dela. */
  onTentativa?: (tentativa: number) => void
  /** Substituíveis nos testes; o padrão é a rota e o relógio de verdade. */
  consultar?: (state: string, signal?: AbortSignal) => Promise<Pendencia>
  dormir?: (ms: number, signal?: AbortSignal) => Promise<void>
  agora?: () => number
  limiteMs?: number
}

/**
 * Consulta a pendência até ela sair de `pending`, com espera crescente.
 * Devolve a última resposta (`done` ou `error`). Passado o limite, devolve um
 * erro próprio em vez de continuar; cancelar pelo sinal rejeita com
 * AbortError, que quem chama trata como desistência e não como falha.
 */
export async function acompanharLogin(
  state: string,
  opcoes: OpcoesDeAcompanhamento = {},
): Promise<Pendencia> {
  const {
    signal,
    onTentativa,
    consultar = oauthApi.pendencia,
    dormir = esperar,
    agora = Date.now,
    limiteMs = LIMITE_DO_LOGIN_MS,
  } = opcoes
  const inicio = agora()

  for (let tentativa = 0; ; tentativa++) {
    await dormir(proximaEspera(tentativa), signal)
    const r = await consultar(state, signal)
    if (r.status !== 'pending') return r
    onTentativa?.(tentativa)
    if (agora() - inicio >= limiteMs) {
      return { status: 'error', error: textos().auth.validade.loginExpirou }
    }
  }
}

// ---- Validade -------------------------------------------------------------------

/** A frase da validade de um token guardado, e se ele já venceu. */
export interface Validade {
  texto: string
  vencido: boolean
}

function duracao(ms: number, t: Textos): string {
  const min = Math.round(Math.abs(ms) / 60000)
  const contagens = t.comum.contagens
  if (min < 1) return t.auth.validade.menosDeUmMinuto
  if (min < 60) return contagens.minutos(min)
  const h = Math.floor(min / 60)
  const resto = min % 60
  if (h >= 24) return contagens.dias(Math.round(h / 24))
  return resto === 0 ? contagens.horas(h) : t.auth.validade.horasEMinutos(contagens.horas(h), resto)
}

/**
 * "Vence em 52 minutos", "Venceu há 3 horas" ou, sem `expiresAt`, que o
 * provedor não disse a validade — e então o token nunca é dado como vencido,
 * que é o que o servidor também faz. A frase sai no idioma de `t`; o
 * componente passa o seu, para redesenhar na troca.
 */
export function descreverValidade(
  token: TokenInfo,
  agora: number = Date.now(),
  t: Textos = textos(),
): Validade {
  const v = t.auth.validade
  if (!token.expiresAt) return { texto: v.naoInformada, vencido: false }
  const fim = Date.parse(token.expiresAt)
  if (Number.isNaN(fim)) return { texto: v.ilegivel, vencido: false }
  const falta = fim - agora
  if (falta <= 0) return { texto: v.venceuHa(duracao(falta, t)), vencido: true }
  return { texto: v.valePorMais(duracao(falta, t)), vencido: false }
}
