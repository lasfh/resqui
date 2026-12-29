/**
 * URL e lista de parâmetros são a mesma coisa vista de dois jeitos, e aqui
 * ficam as conversões entre elas.
 *
 * Tudo é feito por texto, sem passar por `URL` nem por `URLSearchParams`: a URL
 * pode conter `{{variáveis}}` — que não formam uma URL válida — e escapar os
 * valores quebraria tanto as variáveis quanto o que o usuário já escreveu
 * codificado à mão.
 */

import { normalizarPathVars, pathVarsDaURL } from './path-vars.ts'
import type { KeyValue } from './types'

/** Separa a URL na parte antes do `?` e na query crua. */
export function splitUrlQuery(url: string): { base: string; query: string } {
  const corte = url.indexOf('?')
  if (corte === -1) return { base: url, query: '' }
  return { base: url.slice(0, corte), query: url.slice(corte + 1) }
}

/** Pares literais de uma query, na ordem em que aparecem. */
function parsePairs(query: string): { key: string; value: string }[] {
  if (query === '') return []
  return query.split('&').map((parte) => {
    const igual = parte.indexOf('=')
    if (igual === -1) return { key: parte, value: '' }
    return { key: parte.slice(0, igual), value: parte.slice(igual + 1) }
  })
}

/** Só as linhas que de fato vão na URL. */
function naURL(rows: KeyValue[]): KeyValue[] {
  return rows.filter((r) => r.enabled && r.key.trim() !== '')
}

/** Reescreve a query da URL a partir das linhas ligadas. */
export function urlComQuery(url: string, rows: KeyValue[]): string {
  const { base } = splitUrlQuery(url)
  const query = naURL(rows)
    .map((r) => `${r.key}=${r.value}`)
    .join('&')
  return query === '' ? base : `${base}?${query}`
}

/**
 * Reconstrói a lista a partir da query da URL, preservando o que a URL não
 * carrega: as linhas desligadas ficam onde estão, e a descrição de uma linha
 * sobrevive à edição do seu valor.
 */
export function queryDaURL(url: string, atuais: KeyValue[]): KeyValue[] {
  const pares = parsePairs(splitUrlQuery(url).query)
  const out: KeyValue[] = []
  let i = 0

  for (const linha of atuais) {
    if (!linha.enabled) {
      out.push(linha)
      continue
    }
    // Linha ligada sem par correspondente saiu da URL e some junto.
    if (i < pares.length) {
      out.push({ ...linha, key: pares[i].key, value: pares[i].value })
      i++
    }
  }
  for (; i < pares.length; i++) {
    out.push({ ...pares[i], enabled: true })
  }
  return out
}

/**
 * O que muda na requisição quando a pessoa edita a URL: a própria URL e as
 * duas listas que moram dentro dela, a query e as variáveis de caminho. É o
 * `onChange` do campo de URL inteiro, para nenhuma das duas ficar para trás.
 */
export function camposDaURL(
  url: string,
  req: { query: KeyValue[]; pathVariables?: KeyValue[] },
): { url: string; query: KeyValue[]; pathVariables: KeyValue[] } {
  return {
    url,
    query: queryDaURL(url, req.query ?? []),
    pathVariables: pathVarsDaURL(url, req.pathVariables ?? []),
  }
}

/**
 * Deixa URL e parâmetros de acordo ao abrir uma requisição. Uma criada pela API
 * pode ter a query só na URL, e uma importada do Postman só na lista; nos dois
 * casos a interface precisa mostrar os dois lados iguais.
 *
 * As variáveis de caminho entram no mesmo passo (`normalizarPathVars`): é a
 * outra lista que mora dentro da URL, e quem abre uma requisição por aqui não
 * precisa lembrar de chamar duas funções.
 */
export function normalizarQuery<
  T extends { url: string; query: KeyValue[]; pathVariables?: KeyValue[] },
>(req: T): T & { pathVariables?: KeyValue[] } {
  return normalizarPathVars(normalizarSoQuery(req))
}

function normalizarSoQuery<T extends { url: string; query: KeyValue[] }>(req: T): T {
  const query = req.query ?? []
  if (splitUrlQuery(req.url).query !== '') {
    return { ...req, query: queryDaURL(req.url, query) }
  }
  if (naURL(query).length > 0) {
    return { ...req, url: urlComQuery(req.url, query) }
  }
  return { ...req, query }
}
