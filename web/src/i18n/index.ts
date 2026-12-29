/**
 * Dicionários de idioma tipados (pt-BR como fonte da verdade, en e es).
 * Mantido fora do React para atender também erros de API, toasts e `Accept-Language`.
 * Carregável direto pelo Node nos testes (imports com extensão, sem JSX).
 */

import { useSyncExternalStore } from 'react'
import { en } from './locales/en/index.ts'
import { es } from './locales/es/index.ts'
import { ptBR } from './locales/pt-BR/index.ts'

export { marcar } from './marcacao.ts'

export type Idioma = 'pt-BR' | 'en' | 'es'

/** Nomes nativos dos idiomas oferecidos (independentes do idioma em vigor). */
// texto-fixo: o nome de cada idioma na própria língua não muda com o idioma em vigor
export const IDIOMAS: { valor: Idioma; rotulo: string }[] = [
  { valor: 'pt-BR', rotulo: 'Português (Brasil)' },
  { valor: 'en', rotulo: 'English' },
  { valor: 'es', rotulo: 'Español' },
]

/** A forma de todos os textos da interface, tirada do pt-BR. */
export type Textos = typeof ptBR

const DICIONARIOS: Record<Idioma, Textos> = { 'pt-BR': ptBR, en, es }

/** Onde a escolha explícita fica guardada, no padrão das outras preferências. */
export const CHAVE_DO_IDIOMA = 'resqui.idioma'

// --- Detecção ----------------------------------------------------------------

/**
 * O idioma suportado que casa com uma etiqueta BCP 47, por prefixo: `pt` e
 * `pt-*` são pt-BR (não há pt-PT para oferecer, e o mais perto é o nosso),
 * `en-*` é inglês e `es-*` é espanhol. Sem casamento, `null`.
 */
export function idiomaDaEtiqueta(etiqueta: string | null | undefined): Idioma | null {
  // O separador do subtag pode vir como `-` (BCP 47), `_` ou `.` (o `LANG` do
  // sistema, "pt_BR.UTF-8"), e uma etiqueta copiada de um header traz `;q=`.
  const prefixo = (etiqueta ?? '').trim().toLowerCase().split(/[-_.;@]/)[0]
  if (prefixo === 'pt') return 'pt-BR'
  if (prefixo === 'en') return 'en'
  if (prefixo === 'es') return 'es'
  return null
}

/**
 * Seleciona o idioma por precedência: (1) escolha salva; (2) idioma do host
 * (`?lang=` no modo embutido — não suportado cai em `en`); (3) primeira
 * preferência suportada do navegador (nenhuma suportada cai em `en`); (4) `pt-BR`.
 */
export function detectarIdioma(preferencias: readonly string[], salvo: string | null, doHost?: string | null): Idioma {
  const escolhido = idiomaDaEtiqueta(salvo)
  if (escolhido) return escolhido
  // `*` e etiqueta vazia não declaram língua nenhuma.
  const declarada = (p: string) => p !== '' && p !== '*'
  const host = (doHost ?? '').trim()
  if (declarada(host)) return idiomaDaEtiqueta(host) ?? 'en'
  const declaradas = preferencias.map((p) => p.trim()).filter(declarada)
  for (const etiqueta of declaradas) {
    const idioma = idiomaDaEtiqueta(etiqueta)
    if (idioma) return idioma
  }
  return declaradas.length > 0 ? 'en' : 'pt-BR'
}

// --- Estado ------------------------------------------------------------------

// Inicia em pt-BR para manter o padrão fora do navegador (Node/SSR).
let atual: Idioma = 'pt-BR'
const ouvintes = new Set<(idioma: Idioma) => void>()

function armazem(): Storage | null {
  try {
    return typeof window === 'undefined' ? null : window.localStorage
  } catch {
    // localStorage indisponível (modo privado, política do navegador)
    return null
  }
}

/** Leva o idioma para o documento: `<html lang>`, o título e a descrição. */
function aplicarNoDocumento(idioma: Idioma): void {
  if (typeof document === 'undefined') return
  const t = DICIONARIOS[idioma]
  document.documentElement.lang = idioma
  document.title = t.comum.aplicacao.titulo
  document.querySelector('meta[name="description"]')?.setAttribute('content', t.comum.aplicacao.descricao)
}

function ehIdioma(valor: string): valor is Idioma {
  return IDIOMAS.some((i) => i.valor === valor)
}

/** O idioma em vigor. */
export function idiomaAtual(): Idioma {
  return atual
}

/**
 * Inicializa o idioma antes do primeiro render sem persistir no armazenamento,
 * permitindo acompanhar mudanças futuras do navegador ou do host.
 */
export function iniciarIdioma(doHost?: string | null): Idioma {
  let salvo: string | null = null
  try {
    salvo = armazem()?.getItem(CHAVE_DO_IDIOMA) ?? null
  } catch {
    // sem leitura, vale o do navegador
  }
  // Há navegador que deixa `languages` vazio e só declara `language`.
  const preferencias =
    typeof navigator === 'undefined'
      ? []
      : navigator.languages?.length
        ? navigator.languages
        : [navigator.language].filter(Boolean)
  atual = detectarIdioma(preferencias, salvo, doHost)
  aplicarNoDocumento(atual)
  return atual
}

/**
 * Troca o idioma na hora: grava a escolha, atualiza o documento e avisa quem
 * escuta (os componentes, por `useTextos`, re-renderizam). Valor fora da lista
 * é ignorado — ele pode vir de um `<select>` ou do armazenamento.
 */
export function definirIdioma(idioma: Idioma): void {
  if (!ehIdioma(idioma)) return
  try {
    armazem()?.setItem(CHAVE_DO_IDIOMA, idioma)
  } catch {
    // preferência não persistida; a sessão atual troca do mesmo jeito
  }
  if (idioma === atual) return
  atual = idioma
  aplicarNoDocumento(idioma)
  for (const ouvinte of [...ouvintes]) ouvinte(idioma)
}

/** Escuta as trocas de idioma; devolve a função que para de escutar. */
export function assinarIdioma(ouvinte: (idioma: Idioma) => void): () => void {
  ouvintes.add(ouvinte)
  return () => {
    ouvintes.delete(ouvinte)
  }
}

/** Total de ouvintes ativos (usado em testes para detectar vazamento de inscrição). */
export function quantosEscutam(): number {
  return ouvintes.size
}

/** Os textos de um idioma qualquer — para testes e para quem precisa de dois. */
export function textosDe(idioma: Idioma): Textos {
  return DICIONARIOS[idioma]
}

/**
 * Os textos no idioma em vigor, para código fora do React (lib/, toasts).
 * Chame no momento de escrever o texto, nunca no carregamento do módulo.
 */
export function textos(): Textos {
  return DICIONARIOS[atual]
}

/** O idioma em vigor, re-renderizando o componente quando ele muda. */
export function useIdioma(): Idioma {
  return useSyncExternalStore(assinarIdioma, idiomaAtual, idiomaAtual)
}

/** Os textos no idioma em vigor, re-renderizando o componente quando ele muda. */
export function useTextos(): Textos {
  return DICIONARIOS[useIdioma()]
}

// --- Formatadores ------------------------------------------------------------

// Inglês americano; espanhol neutro para o `Intl`.
const LOCALE_DO_INTL: Record<Idioma, string> = { 'pt-BR': 'pt-BR', en: 'en-US', es: 'es' }

/** A etiqueta do Intl para o idioma em vigor, para quem precisar chamar o Intl direto. */
export function localeDoIntl(idioma: Idioma = atual): string {
  return LOCALE_DO_INTL[idioma]
}

/** Número no idioma em vigor: separador de milhar e decimal da língua. */
export function formatarNumero(n: number, opcoes?: Intl.NumberFormatOptions): string {
  return new Intl.NumberFormat(LOCALE_DO_INTL[atual], opcoes).format(n)
}

// Medida com no máximo `casas` decimais, no separador da língua e sem zeros à
// direita: "8 MB", e não "8.00 MB"; "1,5 MB" em português, "1.5 MB" em inglês.
// Sem separador de milhar: em "2.048 MB" o ponto se leria como decimal.
function medida(n: number, casas: number): string {
  return formatarNumero(n, { maximumFractionDigits: casas, useGrouping: false })
}

/**
 * Tamanho em bytes, em B, KB ou MB (base 1024), com o número no formato do
 * idioma em vigor. É o mesmo de `formatBytes` (lib/format.ts).
 */
export function formatarBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${medida(bytes / 1024, 1)} KB`
  return `${medida(bytes / (1024 * 1024), 2)} MB`
}

/**
 * Duração em µs, ms ou s, com o número no formato do idioma em vigor. É o
 * mesmo de `formatDuration` (lib/format.ts).
 */
export function formatarDuracao(ms: number): string {
  if (ms < 1) return `${Math.round(ms * 1000)} µs`
  if (ms < 1000) return `${ms < 10 ? medida(ms, 1) : Math.round(ms)} ms`
  return `${medida(ms / 1000, 2)} s`
}

function comoData(valor: string | number | Date): Date | null {
  const data = valor instanceof Date ? valor : new Date(valor)
  return Number.isNaN(data.getTime()) ? null : data
}

/**
 * Data e hora completas no idioma em vigor; inválida, texto vazio. Sem opções,
 * o mesmo que `toLocaleString()` mostra — dia, mês, ano e hora com segundos.
 */
export function formatarDataHora(valor: string | number | Date, opcoes?: Intl.DateTimeFormatOptions): string {
  const data = comoData(valor)
  if (!data) return ''
  return data.toLocaleString(LOCALE_DO_INTL[atual], opcoes)
}

/**
 * Momento curto (só hora se hoje; dia/mês e hora caso contrário).
 * Usa `2-digit` em pt-BR e `numeric` em en/es para seguir a convenção local.
 */
export function formatarMomento(valor: string | number | Date, agora: Date = new Date()): string {
  const data = comoData(valor)
  if (!data) return ''
  const locale = LOCALE_DO_INTL[atual]
  const digitos = atual === 'pt-BR' ? '2-digit' : 'numeric'
  return data.toDateString() === agora.toDateString()
    ? data.toLocaleTimeString(locale, { hour: digitos, minute: '2-digit', second: '2-digit' })
    : data.toLocaleString(locale, { day: digitos, month: digitos, hour: digitos, minute: '2-digit' })
}

// Degraus da data relativa: a unidade, até quantos segundos ela vale a pena e
// quantos segundos ela tem. Mês e ano são aproximados — para "há 3 meses" basta.
const DEGRAUS: [Intl.RelativeTimeFormatUnit, number, number][] = [
  ['second', 60, 1],
  ['minute', 60 * 60, 60],
  ['hour', 24 * 60 * 60, 60 * 60],
  ['day', 7 * 24 * 60 * 60, 24 * 60 * 60],
  ['week', 30 * 24 * 60 * 60, 7 * 24 * 60 * 60],
  ['month', 365 * 24 * 60 * 60, 30 * 24 * 60 * 60],
  ['year', Infinity, 365 * 24 * 60 * 60],
]

/**
 * Distância até agora, no idioma em vigor: "há 5 minutos", "ontem", "em 2
 * horas". A unidade é a maior que cabe, e o Intl escolhe as formas da língua
 * ("ontem" em vez de "há 1 dia"). Data inválida, texto vazio.
 */
export function formatarDataRelativa(valor: string | number | Date, agora: Date = new Date()): string {
  const data = comoData(valor)
  if (!data) return ''
  const segundos = (data.getTime() - agora.getTime()) / 1000
  const distancia = Math.abs(segundos)
  const [unidade, , tamanho] = DEGRAUS.find(([, limite]) => distancia < limite) ?? DEGRAUS[DEGRAUS.length - 1]
  const quantidade = Math.round(segundos / tamanho)
  return new Intl.RelativeTimeFormat(LOCALE_DO_INTL[atual], { numeric: 'auto' }).format(quantidade, unidade)
}

/**
 * Lista com a conjunção da língua: "a, b e c", "a, b and c", "a, b y c"; com
 * `'ou'`, a disjunção. É o que evita montar "e"/"and" à mão.
 */
export function formatarLista(itens: readonly string[], tipo: 'e' | 'ou' = 'e'): string {
  return new Intl.ListFormat(LOCALE_DO_INTL[atual], {
    type: tipo === 'e' ? 'conjunction' : 'disjunction',
  }).format(itens)
}
