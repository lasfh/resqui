/**
 * Leitura e escrita dos parâmetros de autenticação pelo nome que o Postman dá
 * a eles. Espelha `Auth.Param`, `Auth.SetParam` e `AuthParamSecret` de
 * internal/domain/collection: o formulário de cada tipo fala em `realm`,
 * `consumerKey`, `accessToken`, e não precisa saber onde cada um mora.
 */

import type { Auth } from './types'

/**
 * Os seis nomes que atendem pelos campos que já existiam antes de `params`.
 * Assim digest e NTLM, por exemplo, guardam usuário e senha no mesmo lugar que
 * o basic, e trocar de um tipo para o outro não perde o que foi digitado.
 */
const CAMPO_ANTIGO = {
  token: 'token',
  username: 'username',
  password: 'password',
  key: 'key',
  value: 'apiValue',
  in: 'in',
} as const

type NomeAntigo = keyof typeof CAMPO_ANTIGO

function ehAntigo(key: string): key is NomeAntigo {
  return Object.hasOwn(CAMPO_ANTIGO, key)
}

/** Lê um parâmetro; ausente devolve texto vazio. */
export function authParam(auth: Auth, key: string): string {
  if (ehAntigo(key)) return auth[CAMPO_ANTIGO[key]] ?? ''
  // Só o que foi gravado no mapa conta: `constructor` e outros nomes que todo
  // objeto herda não são parâmetro de ninguém.
  return auth.params && Object.hasOwn(auth.params, key) ? auth.params[key] : ''
}

/**
 * Devolve a autenticação com o parâmetro gravado, sem alterar a original. Valor
 * vazio apaga a chave de `params`, para o JSON não acumular chaves sem
 * conteúdo; num dos seis campos antigos o vazio fica escrito, que é o que diz
 * ao servidor para apagar o valor salvo.
 */
export function setAuthParam(auth: Auth, key: string, value: string): Auth {
  if (ehAntigo(key)) return { ...auth, [CAMPO_ANTIGO[key]]: value }

  const params = { ...auth.params }
  if (value === '') delete params[key]
  else params[key] = value
  return { ...auth, params }
}

/** Nomes que carregam credencial, pelo nome exato. */
const SECRETOS = new Set([
  'password',
  'token',
  'tokenSecret',
  'consumerSecret',
  'clientSecret',
  'accessToken',
  'refreshToken',
  'idToken',
  'secretKey',
  'sessionToken',
  'authKey',
  'secret',
  'privateKey',
  'value',
  'code_verifier',
  'clientToken',
  'passphrase',
])

/** Pedaços que, em qualquer lugar do nome, também o marcam como credencial. */
const PEDACOS_SECRETOS = ['secret', 'password', 'passphrase', 'privatekey']

/**
 * Diz se o parâmetro carrega credencial: é o que decide o campo de senha no
 * formulário. A lista é generosa de propósito, e é a mesma do servidor —
 * esconder um nonce à toa não custa nada.
 */
export function authParamSecret(key: string): boolean {
  if (SECRETOS.has(key)) return true
  const minusculo = key.toLowerCase()
  return PEDACOS_SECRETOS.some((pedaco) => minusculo.includes(pedaco))
}
