/**
 * O arquivo de dados de uma rodada (CSV ou JSON), do lado da tela.
 *
 * Isto existe só para a prévia — nomes das colunas, primeiras linhas e
 * contagem — e para sugerir o número de iterações. Quem interpreta o arquivo
 * de verdade é o servidor, com a coerção de tipos do Newman (campo sem aspas
 * que parece número vira número, entre aspas é sempre texto); a tela mostra o
 * texto como está escrito, sem adivinhar tipo, para não prometer uma conversão
 * que não é ela quem faz.
 */

// Com extensão: este módulo é carregado direto pelo Node, nos testes.
import { textos, type Textos } from '../i18n/index.ts'

export type FormatoDeDados = 'csv' | 'json'

/** O que a tela mostra do arquivo antes de rodar. */
export interface PreviaDosDados {
  formato: FormatoDeDados
  /** Os nomes das variáveis: o cabeçalho do CSV, as chaves dos objetos do JSON. */
  colunas: string[]
  /** As primeiras linhas, uma célula por coluna, como texto. */
  linhas: string[][]
  /** Quantas linhas há no arquivo inteiro: uma iteração cada. */
  total: number
  /** O motivo de o arquivo não servir; com ele, o resto vem vazio. */
  erro: string | null
}

/**
 * Teto do corpo do pedido no servidor. O arquivo vai embutido num JSON, e o
 * que conta é o tamanho depois de escapar aspas e quebras de linha.
 */
export const LIMITE_DO_ENVIO = 5 * 1024 * 1024
/** Folga para o resto do corpo — ids, opções — além do conteúdo. */
const FOLGA_DO_PEDIDO = 16 * 1024

/** Quantos bytes o conteúdo ocupa dentro do corpo JSON do pedido. */
export function bytesNoEnvio(conteudo: string): number {
  return new TextEncoder().encode(JSON.stringify(conteudo)).length
}

/** O conteúdo cabe no corpo de um pedido de rodada. */
export function cabeNoEnvio(conteudo: string): boolean {
  return bytesNoEnvio(conteudo) + FOLGA_DO_PEDIDO <= LIMITE_DO_ENVIO
}

/**
 * O formato pela extensão do nome e, sem extensão conhecida, pelo primeiro
 * caractere: JSON de dados começa com `[` (ou `{`, que o servidor recusa com
 * uma mensagem melhor do que a de um CSV de uma coluna chamada `{`).
 */
export function formatoDoArquivo(nome: string, conteudo: string): FormatoDeDados {
  const minusculo = nome.toLowerCase()
  if (minusculo.endsWith('.json')) return 'json'
  if (minusculo.endsWith('.csv') || minusculo.endsWith('.txt')) return 'csv'
  const inicio = conteudo.replace(/^﻿/, '').trimStart()[0]
  return inicio === '[' || inicio === '{' ? 'json' : 'csv'
}

function falha(formato: FormatoDeDados, erro: string): PreviaDosDados {
  return { formato, colunas: [], linhas: [], total: 0, erro }
}

/**
 * Monta a prévia do arquivo, com no máximo `maxLinhas` linhas. O erro sai nos
 * textos de `t` — por padrão, os do idioma em vigor na hora da chamada; quem
 * guarda a prévia passa os seus, para refazê-la quando o idioma muda.
 */
export function previaDosDados(
  conteudo: string,
  formato: FormatoDeDados,
  maxLinhas = 5,
  t: Textos = textos(),
): PreviaDosDados {
  return formato === 'json' ? previaJSON(conteudo, maxLinhas, t) : previaCSV(conteudo, maxLinhas, t)
}

// ---------------------------------------------------------------------------
// JSON
// ---------------------------------------------------------------------------

/** Texto de uma célula: string como está, o resto como JSON. */
function celula(valor: unknown): string {
  if (valor === undefined) return ''
  if (typeof valor === 'string') return valor
  return JSON.stringify(valor)
}

function previaJSON(conteudo: string, maxLinhas: number, textosDaTela: Textos): PreviaDosDados {
  const t = textosDaTela.rodada.arquivoDeDados
  let raiz: unknown
  try {
    raiz = JSON.parse(conteudo.replace(/^﻿/, ''))
  } catch (err) {
    // O detalhe é a frase do motor de JavaScript, que vem na língua dele.
    return falha('json', err instanceof Error ? t.jsonInvalidoPorque(err.message) : t.jsonInvalido)
  }
  if (!Array.isArray(raiz)) {
    return falha('json', t.raizNaoELista)
  }
  const fora = raiz.findIndex((v) => typeof v !== 'object' || v === null || Array.isArray(v))
  if (fora !== -1) {
    return falha('json', t.itemNaoEObjeto(fora + 1))
  }

  // As colunas são a união das chaves, na ordem em que aparecem: uma linha
  // pode ter uma variável que as outras não têm.
  const vistas = new Set<string>()
  for (const linha of raiz as Record<string, unknown>[]) {
    for (const chave of Object.keys(linha)) vistas.add(chave)
  }
  const colunas = [...vistas]
  const linhas = (raiz as Record<string, unknown>[])
    .slice(0, maxLinhas)
    .map((linha) => colunas.map((c) => celula(linha[c])))
  return { formato: 'json', colunas, linhas, total: raiz.length, erro: null }
}

// ---------------------------------------------------------------------------
// CSV
// ---------------------------------------------------------------------------

/**
 * Separa o CSV em registros pelas regras que o servidor também segue: aspas
 * duplas delimitam campo, `""` dentro delas é uma aspa, quebra de linha entre
 * aspas faz parte do valor, campo sem aspas é aparado, os três fins de linha
 * valem e linha em branco não é registro.
 *
 * Só os primeiros `guardar` registros são guardados, mas a contagem vai até o
 * fim: a prévia precisa do total sem guardar o arquivo inteiro em células.
 */
function registrosCSV(
  conteudo: string,
  guardar: number,
): { registros: string[][]; total: number; aspasAbertas: boolean } {
  const texto = conteudo.replace(/^﻿/, '')
  const registros: string[][] = []
  let total = 0

  let campos: string[] = []
  let campo = ''
  let entreAspas = false
  let comAspas = false

  const fecharCampo = () => {
    campos.push(comAspas ? campo : campo.trim())
    campo = ''
    comAspas = false
  }
  const fecharRegistro = () => {
    fecharCampo()
    // Uma linha em branco vira um registro de um campo vazio: não conta.
    const vazio = campos.length === 1 && campos[0] === ''
    if (!vazio) {
      if (registros.length < guardar) registros.push(campos)
      total++
    }
    campos = []
  }

  for (let i = 0; i < texto.length; i++) {
    const c = texto[i]
    if (entreAspas) {
      if (c === '"') {
        if (texto[i + 1] === '"') {
          campo += '"'
          i++
        } else {
          entreAspas = false
        }
      } else {
        campo += c
      }
      continue
    }
    if (c === ',') {
      fecharCampo()
    } else if (c === '\r' || c === '\n') {
      if (c === '\r' && texto[i + 1] === '\n') i++
      fecharRegistro()
    } else if (c === '"' && !comAspas && campo.trim() === '') {
      // Aspa no começo do campo (depois de espaços) abre um campo entre aspas.
      entreAspas = true
      comAspas = true
      campo = ''
    } else if (comAspas && (c === ' ' || c === '\t')) {
      // Espaço depois da aspa que fecha não é do valor: `"007" ,z` é `007`.
    } else {
      campo += c
    }
  }
  // O último registro pode terminar sem quebra de linha.
  if (campo !== '' || comAspas || campos.length > 0) fecharRegistro()

  return { registros, total, aspasAbertas: entreAspas }
}

function previaCSV(conteudo: string, maxLinhas: number, textosDaTela: Textos): PreviaDosDados {
  const { registros, total, aspasAbertas } = registrosCSV(conteudo, maxLinhas + 1)
  const t = textosDaTela.rodada.arquivoDeDados
  if (aspasAbertas) return falha('csv', t.aspaAberta)
  if (total === 0) return falha('csv', t.csvVazio)

  const [cabecalho, ...resto] = registros
  if (cabecalho.every((c) => c === '')) {
    return falha('csv', t.csvSemCabecalho)
  }
  // Colunas a mais numa linha são descartadas e as que faltam ficam vazias,
  // como o servidor faz.
  const linhas = resto.map((r) => cabecalho.map((_, i) => r[i] ?? ''))
  return { formato: 'csv', colunas: cabecalho, linhas, total: total - 1, erro: null }
}

// ---------------------------------------------------------------------------
// Leitura no navegador
// ---------------------------------------------------------------------------

/**
 * Lê o arquivo escolhido como texto UTF-8. Pelo `FileReader`, e não por um
 * envio ao servidor: o arquivo de dados é da rodada, não da coleção, e não há
 * por que guardá-lo ao lado do banco.
 */
export function lerArquivoDeDados(arquivo: File): Promise<string> {
  return new Promise((resolver, rejeitar) => {
    const leitor = new FileReader()
    leitor.onload = () => resolver(typeof leitor.result === 'string' ? leitor.result : '')
    // texto-fixo: erro interno; quem chama mostra a própria frase, no idioma da tela
    leitor.onerror = () => rejeitar(leitor.error ?? new Error('não foi possível ler o arquivo'))
    leitor.readAsText(arquivo, 'utf-8')
  })
}
