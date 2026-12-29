/**
 * Tipos das rotas de token do OAuth 2.0. Os nomes são os do
 * JSON que o servidor fala.
 *
 * Nenhum deles carrega o valor do token: ele fica no servidor, fora das
 * colunas de autenticação, e não volta para a página — nem na exportação, nem
 * num GET. A tela só sabe que existe um, de que tipo e até quando vale.
 */

import type { Auth } from './types'

/** O que se sabe de um token guardado, sem o token. */
export interface TokenInfo {
  tokenType: string
  scope?: string
  /** Ausente quando o servidor de autorização não disse a validade. */
  expiresAt?: string
  obtainedAt: string
  hasRefreshToken: boolean
}

/**
 * O que identifica o token: a autenticação OAuth 2.0 em edição e o contexto em
 * que as `{{variáveis}}` dela são resolvidas. O servidor resolve com a mesma
 * conta de uma execução, para a chave do token guardado ser a que a execução
 * vai procurar.
 */
export interface PedidoDeToken {
  auth: Auth
  collectionId?: string
  environmentId?: string
}

/** POST /api/oauth2/token/status. */
export interface EstadoDoToken {
  /** O fluxo em vigor, já com o padrão aplicado. */
  grant: string
  /** O fluxo passa pelo navegador. */
  interactive: boolean
  /** A URL de retorno do resqui, para a pessoa cadastrar no provedor. */
  redirectUri: string
  /** Há um token guardado para esta configuração. */
  cached: boolean
  token?: TokenInfo
}

/**
 * POST /api/oauth2/token: um fluxo sem navegador devolve o token pronto; um com
 * navegador devolve a URL de autorização e o `state` que acompanha o retorno.
 */
export type TokenObtido = { token: TokenInfo } | { authUrl: string; state: string }

/** GET /api/oauth2/pending/{state} e POST …/paste. */
export interface Pendencia {
  status: 'pending' | 'done' | 'error'
  error?: string
  token?: TokenInfo
}
