/**
 * Contas do corpo GraphQL que não dependem da tela: as operações de uma
 * consulta, o nome a preencher, a validação das variáveis e o que muda na
 * requisição ao escolher o modo.
 *
 * Nada aqui interpreta GraphQL de verdade — não há schema, e um parser completo
 * seria muito código para pouco. Um varredor que pula comentários e strings e
 * conta chaves basta para achar as operações do nível de cima, que é tudo o
 * que o editor precisa saber.
 */

// Relativo e com extensão: este módulo também é carregado direto pelo Node, nos testes.
import { textos } from '../i18n/index.ts'
import type { Body, GraphQLBody, KeyValue } from './types'

/** Uma operação do documento: o tipo dela e o nome, quando tem. */
export interface OperacaoGraphQL {
  tipo: 'query' | 'mutation' | 'subscription'
  nome?: string
}

/** Um problema nas variáveis, no formato que o `CodeEditor` marca. */
export interface ErroDeVariaveis {
  /** A partir de 1. */
  line: number
  /** A partir de 1. */
  column?: number
  message: string
}

const TIPOS = new Set(['query', 'mutation', 'subscription'])
const NOME = /[_A-Za-z][_0-9A-Za-z]*/y

/**
 * As operações do documento, na ordem em que aparecem. Fragmentos e definições
 * de tipo não são operações e ficam de fora; uma seleção solta (`{ campo }`) é
 * a forma curta de uma consulta sem nome.
 *
 * Só o nível de cima conta: dentro de uma seleção `query` é nome de campo como
 * outro qualquer, e dentro dos parênteses das variáveis uma chave abre um valor
 * padrão (`$f: Filtro = {a: 1}`), não uma seleção.
 */
export function operacoesGraphQL(consulta: string): OperacaoGraphQL[] {
  const operacoes: OperacaoGraphQL[] = []
  let chaves = 0
  let parenteses = 0
  // No começo de uma definição: a próxima palavra diz o que ela é.
  let inicio = true
  // A operação cuja palavra acabou de passar, à espera do nome.
  let semNome: OperacaoGraphQL | null = null

  let i = 0
  while (i < consulta.length) {
    const c = consulta[i]

    if (c === '#') {
      const quebra = consulta.indexOf('\n', i)
      i = quebra === -1 ? consulta.length : quebra + 1
      continue
    }
    if (consulta.startsWith('"""', i)) {
      // A string de bloco só termina num `"""` que não seja `\"""`.
      let fim = consulta.indexOf('"""', i + 3)
      while (fim !== -1 && consulta[fim - 1] === '\\') fim = consulta.indexOf('"""', fim + 3)
      i = fim === -1 ? consulta.length : fim + 3
      semNome = null
      continue
    }
    if (c === '"') {
      let j = i + 1
      while (j < consulta.length && consulta[j] !== '"' && consulta[j] !== '\n') {
        j += consulta[j] === '\\' ? 2 : 1
      }
      i = j + 1
      semNome = null
      continue
    }

    NOME.lastIndex = i
    const palavra = NOME.exec(consulta)
    if (palavra) {
      const texto = palavra[0]
      if (chaves === 0 && parenteses === 0) {
        if (semNome) {
          semNome.nome = texto
          semNome = null
        } else if (inicio) {
          inicio = false
          if (TIPOS.has(texto)) {
            semNome = { tipo: texto as OperacaoGraphQL['tipo'] }
            operacoes.push(semNome)
          }
        }
      }
      i += texto.length
      continue
    }

    if (c === '(') parenteses++
    else if (c === ')') parenteses = Math.max(0, parenteses - 1)
    else if (c === '{' && parenteses === 0) {
      if (chaves === 0 && inicio) operacoes.push({ tipo: 'query' })
      inicio = false
      chaves++
    } else if (c === '}' && parenteses === 0) {
      chaves = Math.max(0, chaves - 1)
      if (chaves === 0) inicio = true
    }
    // Espaço, vírgula e quebra não mudam nada; qualquer outra coisa encerra a
    // espera do nome — `query ($id: ID)` não tem nome.
    if (!/[\s,]/.test(c)) semNome = null
    i++
  }
  return operacoes
}

/**
 * O nome a preencher sozinho: o da operação, quando o documento tem uma só e
 * ela tem nome. Com várias, escolher é da pessoa — mandar o nome errado faz o
 * servidor executar outra operação.
 */
export function operacaoInferida(consulta: string): string {
  const operacoes = operacoesGraphQL(consulta)
  return operacoes.length === 1 ? (operacoes[0].nome ?? '') : ''
}

/**
 * O nome da operação depois de uma edição da consulta. Enquanto o campo estiver
 * vazio ou com o nome que ele mesmo preencheu, acompanha a consulta — renomear
 * a operação renomeia o campo. Um nome que a pessoa escreveu fica.
 */
export function acompanharOperacao(
  consultaAnterior: string,
  consultaNova: string,
  operationName: string,
): string {
  if (operationName !== '' && operationName !== operacaoInferida(consultaAnterior)) {
    return operationName
  }
  return operacaoInferida(consultaNova)
}

/**
 * Troca cada `{{variável}}` por um número com o mesmo tamanho, para validar o
 * JSON antes da substituição: `{"id": {{id}}}` é JSON depois que `id` vira
 * `42`, e acusar erro nele seria falso. O tamanho igual mantém linha e coluna
 * dos erros que sobrarem.
 */
function semVariaveis(texto: string): string {
  return texto.replace(/\{\{[^{}]*?\}\}/g, (v) => '0' + ' '.repeat(v.length - 1))
}

/** Linha e coluna, a partir de 1, de uma posição do texto. */
function linhaEColuna(texto: string, posicao: number): { line: number; column: number } {
  const antes = texto.slice(0, Math.max(0, Math.min(posicao, texto.length)))
  const linhas = antes.split('\n')
  return { line: linhas.length, column: linhas[linhas.length - 1].length + 1 }
}

/**
 * Onde o `JSON.parse` parou, pela mensagem de erro — cada navegador escreve a
 * sua: o Chrome dá a posição (e às vezes linha e coluna), o Firefox linha e
 * coluna, o Safari nada. Sem nada, aponta para o fim do texto, que é onde está
 * o erro mais comum: um fecha-chaves que faltou.
 */
function lugarDoErro(texto: string, mensagem: string): { line: number; column?: number } {
  const lc = /line (\d+) column (\d+)/.exec(mensagem)
  if (lc) return { line: Number(lc[1]), column: Number(lc[2]) }
  const pos = /position (\d+)/.exec(mensagem)
  if (pos) return linhaEColuna(texto, Number(pos[1]))
  return { line: linhaEColuna(texto, texto.length).line }
}

/**
 * Os problemas das variáveis de uma operação GraphQL. Vazio é válido — a
 * operação vai sem variáveis. O resto tem de ser um objeto JSON, depois de as
 * `{{variáveis}}` do Resqui serem trocadas: o servidor GraphQL recusa uma lista
 * ou um número ali, e é melhor saber antes de enviar.
 *
 * A mensagem sai no idioma em vigor na hora da chamada: quem a guarda (um
 * `useMemo`) precisa refazer a conta quando o idioma muda.
 */
export function errosDasVariaveis(texto: string): ErroDeVariaveis[] {
  if (texto.trim() === '') return []
  const limpo = semVariaveis(texto)
  let valor: unknown
  try {
    valor = JSON.parse(limpo)
  } catch (e) {
    const mensagem = e instanceof Error ? e.message : ''
    return [
      { ...lugarDoErro(limpo, mensagem), message: textos().requisicao.graphql.variaveisInvalidas },
    ]
  }
  if (valor === null || typeof valor !== 'object' || Array.isArray(valor)) {
    return [
      {
        line: 1,
        message: textos().requisicao.graphql.variaveisNaoObjeto,
      },
    ]
  }
  return []
}

/** O corpo GraphQL de um `Body`, com os campos garantidos para os editores. */
export function corpoGraphQL(body: Body): Required<GraphQLBody> {
  return {
    query: body.graphql?.query ?? '',
    variables: body.graphql?.variables ?? '',
    operationName: body.graphql?.operationName ?? '',
  }
}

/** Métodos que costumam ir sem corpo: escolher GraphQL com um deles sugere POST. */
const SEM_CORPO = new Set(['GET', 'HEAD', 'OPTIONS'])

/**
 * O que a requisição deve mudar quando a pessoa escolhe o corpo GraphQL: o
 * método vira POST, se era um que vai sem corpo, e o Content-Type passa a ser
 * `application/json`, que é como a consulta é enviada. Devolve só os campos
 * que mudam, ou null quando nada muda.
 *
 * Um Content-Type escrito com `{{variável}}` fica: não há como saber o que ele
 * vai valer. Um PUT ou PATCH também fica — foi escolha de alguém.
 */
export function sugestaoGraphQL(req: {
  method: string
  headers: KeyValue[]
}): { method?: string; headers?: KeyValue[] } | null {
  const patch: { method?: string; headers?: KeyValue[] } = {}
  if (SEM_CORPO.has(req.method.toUpperCase())) patch.method = 'POST'

  const headers = req.headers ?? []
  const indice = headers.findIndex(
    (h) => h.enabled && h.key.trim().toLowerCase() === 'content-type',
  )
  if (indice === -1) {
    patch.headers = [...headers, { key: 'Content-Type', value: 'application/json', enabled: true }]
  } else {
    const atual = headers[indice].value
    if (!/json/i.test(atual) && !atual.includes('{{')) {
      patch.headers = headers.map((h, i) =>
        i === indice ? { ...h, value: 'application/json' } : h,
      )
    }
  }
  return Object.keys(patch).length === 0 ? null : patch
}
