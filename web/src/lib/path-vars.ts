/**
 * Variáveis de caminho: os segmentos `:nome` da URL, que a aba Params lista e
 * a execução troca pelo valor — `/pedidos/:id` com id=42 vira `/pedidos/42`.
 *
 * Como em `query.ts`, a URL é lida como texto, sem passar por `URL`: ela pode
 * ter `{{variáveis}}`, não ter esquema, ou estar pela metade enquanto se
 * digita. A regra de onde está o caminho é a do parser do Postman, a mesma do
 * lado Go (`internal/adapter/outbound/format/postman/url.go`, `splitURL` e `PathVariable`): divergir
 * dela faria a tela listar uma variável que a execução não troca, ou o
 * contrário.
 */

import type { KeyValue } from './types'

/** Um segmento do caminho, com o lugar dele no texto original da URL. */
interface Segmento {
  texto: string
  inicio: number
  fim: number
}

/**
 * Os trechos `{{...}}` da URL, como intervalos [início, fim). Dentro deles um
 * `:`, uma `/`, um `?` ou um `#` é parte do nome de uma variável, e não um
 * separador — `{{host:porta}}` não é porta, nem `{{a/b}}` caminho. Um `{{` sem
 * fechamento encerra a busca, como no Go: dali em diante tudo é texto comum.
 */
function trechosDeVariavel(url: string, desde: number): [number, number][] {
  const trechos: [number, number][] = []
  let i = desde
  for (;;) {
    const abre = url.indexOf('{{', i)
    if (abre === -1) return trechos
    const fecha = url.indexOf('}}', abre + 2)
    if (fecha === -1) return trechos
    trechos.push([abre, fecha + 2])
    i = fecha + 2
  }
}

/**
 * Parte o caminho da URL em segmentos, pelos passos do parser do Postman:
 * espaços da esquerda saem; o caminho acaba no primeiro `#` ou `?`; `\` vale
 * como `/`; o protocolo vai até o primeiro `://` (e as barras que sobram depois
 * dele não são caminho); o caminho começa na primeira barra. Sem protocolo, uma
 * barra no começo já é caminho — `/users/:id` não tem host.
 */
function segmentosDoCaminho(url: string): Segmento[] {
  let inicio = 0
  while (inicio < url.length && ' \t\r\n'.includes(url[inicio])) inicio++

  const variaveis = trechosDeVariavel(url, inicio)
  // Percorre só o texto fora das variáveis, pulando cada trecho inteiro.
  let v = 0
  const foraDeVariavel = (i: number): boolean => {
    while (v < variaveis.length && variaveis[v][1] <= i) v++
    return !(v < variaveis.length && variaveis[v][0] <= i)
  }

  let fim = url.length
  for (let i = inicio; i < url.length; i++) {
    if ((url[i] === '?' || url[i] === '#') && foraDeVariavel(i)) {
      fim = i
      break
    }
  }

  const barra = (i: number) => url[i] === '/' || url[i] === '\\'

  // A procura recomeça do início: `foraDeVariavel` só anda para a frente.
  v = 0
  let resto = inicio
  for (let i = inicio; i + 2 < fim; i++) {
    // `http:\\h` também é protocolo: a troca de `\` por `/` vem antes, no Go.
    if (url[i] === ':' && barra(i + 1) && barra(i + 2) && foraDeVariavel(i)) {
      // Protocolo vazio ("://h") não é protocolo, como no Go.
      if (i > inicio) {
        resto = i + 3
        while (resto < fim && barra(resto)) resto++
      }
      break
    }
  }

  v = 0
  let caminho = -1
  for (let i = resto; i < fim; i++) {
    if (barra(i) && foraDeVariavel(i)) {
      caminho = i + 1
      break
    }
  }
  if (caminho === -1) return []

  const segmentos: Segmento[] = []
  let comeco = caminho
  for (let i = caminho; i <= fim; i++) {
    if (i === fim || (barra(i) && foraDeVariavel(i))) {
      segmentos.push({ texto: url.slice(comeco, i), inicio: comeco, fim: i })
      comeco = i + 1
    }
  }
  return segmentos
}

/**
 * Separa o nome de uma variável de caminho do segmento, pela regra do SDK do
 * Postman: o segmento começa com `:` e tem ao menos mais um caractere; o nome
 * vai até o primeiro `.`, e o resto (`.json`) é sufixo que fica no lugar.
 * `a:id` e `:` sozinho não são variáveis. Devolve null quando não é.
 */
export function variavelDoSegmento(segmento: string): { nome: string; sufixo: string } | null {
  if (!segmento.startsWith(':')) return null
  const resto = segmento.slice(1)
  const ponto = resto.indexOf('.')
  const nome = ponto === -1 ? resto : resto.slice(0, ponto)
  if (nome === '') return null
  return { nome, sufixo: ponto === -1 ? '' : resto.slice(ponto) }
}

/**
 * Os nomes das variáveis de caminho da URL, na ordem em que aparecem e sem
 * repetição: `/a/:id/b/:id` tem uma variável só, que vale para os dois lugares.
 * Só o caminho conta — `:8080` é porta, `?a=:b` é query, `#:x` é fragmento.
 */
export function nomesDoCaminho(url: string): string[] {
  const nomes: string[] = []
  for (const segmento of segmentosDoCaminho(url)) {
    const variavel = variavelDoSegmento(segmento.texto)
    if (variavel && !nomes.includes(variavel.nome)) nomes.push(variavel.nome)
  }
  return nomes
}

/**
 * Reconstrói a lista de variáveis de caminho a partir da URL. As chaves vêm só
 * da URL, na ordem dela; valor, descrição e o resto de cada linha são
 * preservados pelo nome.
 *
 * Renomear uma variável na URL — digitar `:id` até virar `:idPedido` — passa
 * por nomes que ninguém quis (`:idP`, `:idPe`...), e casar só pelo nome faria
 * o valor sumir na primeira tecla. Então, quando exatamente um nome saiu e
 * exatamente um entrou, o que entrou herda a linha do que saiu. Com mais de um
 * de cada não há como saber quem virou quem, e as linhas novas nascem vazias.
 *
 * Sem nada a mudar, devolve a própria lista recebida: quem compara por
 * identidade não vê uma edição que não houve.
 */
export function pathVarsDaURL(url: string, atuais: KeyValue[]): KeyValue[] {
  const nomes = nomesDoCaminho(url)
  const porNome = new Map<string, KeyValue>()
  for (const linha of atuais) {
    // Duas linhas de mesmo nome (de uma importação) valem pela primeira.
    if (!porNome.has(linha.key)) porNome.set(linha.key, linha)
  }

  const novos = nomes.filter((nome) => !porNome.has(nome))
  const saidas = [...porNome.keys()].filter((chave) => !nomes.includes(chave))
  const herdada =
    novos.length === 1 && saidas.length === 1 ? porNome.get(saidas[0]) : undefined

  const out = nomes.map((nome): KeyValue => {
    const linha = porNome.get(nome)
    if (linha) return linha
    if (herdada) return { ...herdada, key: nome }
    return { key: nome, value: '', enabled: true }
  })

  const igual = out.length === atuais.length && out.every((linha, i) => linha === atuais[i])
  return igual ? atuais : out
}

/**
 * Troca cada `:nome` do caminho pelo valor da variável, para a prévia da URL
 * que vai sair. Só linha ligada e com valor troca — sem valor o Postman envia
 * o `:nome` como está, e a prévia mostra o mesmo. O sufixo (`.json`) fica.
 *
 * O valor entra como foi escrito, sem codificar: a prévia ainda vai passar pela
 * troca das `{{variáveis}}`, e um `%7B%7B` no lugar delas não seria lido por
 * ninguém. Quem codifica o segmento é a execução.
 */
export function aplicarPathVars(url: string, variaveis: KeyValue[]): string {
  const valores = new Map<string, string>()
  for (const linha of variaveis) {
    if (linha.enabled && linha.value !== '' && !valores.has(linha.key)) {
      valores.set(linha.key, linha.value)
    }
  }
  if (valores.size === 0) return url

  let saida = ''
  let ultimo = 0
  for (const segmento of segmentosDoCaminho(url)) {
    const variavel = variavelDoSegmento(segmento.texto)
    const valor = variavel && valores.get(variavel.nome)
    if (variavel && valor !== undefined) {
      saida += url.slice(ultimo, segmento.inicio) + valor + variavel.sufixo
      ultimo = segmento.fim
    }
  }
  return saida + url.slice(ultimo)
}

/**
 * Deixa URL e variáveis de caminho de acordo ao abrir uma requisição: uma
 * criada pela API, ou gravada antes de o campo existir, pode ter `:id` na URL
 * e nenhuma linha. A URL vence, como na query.
 *
 * Só escreve o campo quando há o que escrever — uma requisição sem variáveis
 * na URL e sem o campo passa como veio.
 */
export function normalizarPathVars<T extends { url: string; pathVariables?: KeyValue[] }>(
  req: T,
): T & { pathVariables?: KeyValue[] } {
  const atuais = req.pathVariables ?? []
  const lista = pathVarsDaURL(req.url ?? '', atuais)
  if (lista === req.pathVariables) return req
  if (req.pathVariables === undefined && lista.length === 0) return req
  return { ...req, pathVariables: lista }
}

/** Quantas variáveis de caminho têm valor — o que a aba Params soma ao contador. */
export function contarPathVars(variaveis: KeyValue[] | undefined): number {
  return (variaveis ?? []).filter((v) => v.enabled && v.key !== '' && v.value !== '').length
}
