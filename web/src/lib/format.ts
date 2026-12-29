/**
 * Formatações compartilhadas pelos painéis.
 *
 * Tamanho, duração e momento moram no módulo de idiomas, que os escreve no
 * idioma em vigor; os nomes daqui ficam porque meio mundo os importa. O import
 * leva a extensão porque este módulo também é carregado direto pelo Node.
 */

import { formatarBytes, formatarDuracao, formatarMomento, textos } from '../i18n/index.ts'

/** Tamanho em B, KB ou MB (ver `formatarBytes`). */
export function formatBytes(bytes: number): string {
  return formatarBytes(bytes)
}

/** Duração em µs, ms ou s (ver `formatarDuracao`). */
export function formatDuration(ms: number): string {
  return formatarDuracao(ms)
}

/**
 * Uma mensagem do servidor como frase da tela. As mensagens do servidor seguem
 * a regra dos erros — minúscula, sem ponto final —, e a tela as mostra sozinhas
 * ou depois de outra frase: sem isto, saem emendadas e em minúscula no meio de
 * textos com maiúscula.
 */
export function comoFrase(texto: string): string {
  const limpo = texto.trim()
  if (limpo === '') return ''
  const comMaiuscula = limpo.charAt(0).toLocaleUpperCase() + limpo.slice(1)
  return /[.!?…]$/.test(comMaiuscula) ? comMaiuscula : `${comMaiuscula}.`
}

export type StatusTone = 'ok' | 'warn' | 'error' | 'neutral'

export function statusTone(status: number): StatusTone {
  if (status >= 200 && status < 300) return 'ok'
  if (status >= 300 && status < 400) return 'warn'
  if (status >= 400) return 'error'
  return 'neutral'
}

export const statusToneClass: Record<StatusTone, string> = {
  ok: 'text-status-ok',
  warn: 'text-status-warn',
  error: 'text-status-error',
  neutral: 'text-muted-foreground',
}

/**
 * Status HTTP oferecidos ao montar um mock, agrupados por classe. Não é a
 * tabela inteira da IANA: são os que se escolhe na prática, e o editor aceita
 * qualquer outro que já esteja gravado.
 *
 * O nome da classe é um getter, e não um texto: a tabela é avaliada uma vez,
 * e o nome tem de sair no idioma da hora em que se desenha. A forma continua
 * `classe: string` para quem já a lê. O texto padrão de cada código é o da
 * RFC e não se traduz.
 */
export const STATUS_HTTP: { readonly classe: string; codigos: [number, string][] }[] = [
  {
    get classe() {
      return textos().resposta.classesDeStatus.sucesso
    },
    codigos: [
      [200, 'OK'],
      [201, 'Created'],
      [202, 'Accepted'],
      [204, 'No Content'],
      [206, 'Partial Content'],
    ],
  },
  {
    get classe() {
      return textos().resposta.classesDeStatus.redirecionamento
    },
    codigos: [
      [301, 'Moved Permanently'],
      [302, 'Found'],
      [303, 'See Other'],
      [304, 'Not Modified'],
      [307, 'Temporary Redirect'],
      [308, 'Permanent Redirect'],
    ],
  },
  {
    get classe() {
      return textos().resposta.classesDeStatus.erroDoCliente
    },
    codigos: [
      [400, 'Bad Request'],
      [401, 'Unauthorized'],
      [403, 'Forbidden'],
      [404, 'Not Found'],
      [405, 'Method Not Allowed'],
      [409, 'Conflict'],
      [410, 'Gone'],
      [415, 'Unsupported Media Type'],
      [422, 'Unprocessable Content'],
      [429, 'Too Many Requests'],
    ],
  },
  {
    get classe() {
      return textos().resposta.classesDeStatus.erroDoServidor
    },
    codigos: [
      [500, 'Internal Server Error'],
      [501, 'Not Implemented'],
      [502, 'Bad Gateway'],
      [503, 'Service Unavailable'],
      [504, 'Gateway Timeout'],
    ],
  },
]

/** Texto padrão de um status, ou vazio quando ele não está no catálogo. */
export function statusText(code: number): string {
  for (const grupo of STATUS_HTTP) {
    const achado = grupo.codigos.find(([c]) => c === code)
    if (achado) return achado[1]
  }
  return ''
}

/** Formata JSON com indentação; devolve o original se não for JSON válido. */
export function prettyJson(text: string): string {
  try {
    return JSON.stringify(JSON.parse(text), null, 2)
  } catch {
    return text
  }
}

/** Reindenta XML/HTML; devolve o original se o conteúdo não for bem formado. */
export function prettyXml(text: string): string {
  const trimmed = text.trim()
  if (!trimmed) return text
  const doc = new DOMParser().parseFromString(trimmed, 'application/xml')
  if (doc.querySelector('parsererror')) return text

  // A serialização em uma linha só é reindentada por profundidade de tag.
  const oneLine = new XMLSerializer().serializeToString(doc).replace(/>\s+</g, '><')
  const out: string[] = []
  let depth = 0
  for (const part of oneLine.split(/(<[^>]+>)/).filter((p) => p.trim())) {
    if (!part.startsWith('<')) {
      out.push('  '.repeat(depth) + part.trim())
      continue
    }
    const fechamento = part.startsWith('</')
    const autoFechado = part.endsWith('/>') || part.startsWith('<?') || part.startsWith('<!')
    if (fechamento) depth = Math.max(0, depth - 1)
    out.push('  '.repeat(depth) + part)
    if (!fechamento && !autoFechado) depth++
  }
  return out.join('\n')
}

export function isXmlContent(contentType: string): boolean {
  return /\bxml\b/i.test(contentType)
}

export function isJsonContent(contentType: string): boolean {
  return /\bjson\b/i.test(contentType)
}

export function isHtmlContent(contentType: string): boolean {
  return /\bhtml\b/i.test(contentType)
}

export function isImageContent(contentType: string): boolean {
  return /^image\//i.test(contentType)
}

/**
 * Data e hora curtas para o histórico: só a hora quando é de hoje, dia e mês
 * com a hora quando não é, no idioma em vigor (ver `formatarMomento`).
 */
export function formatTime(iso: string): string {
  return formatarMomento(iso)
}

/** Extrai o caminho legível de uma URL, para rótulos compactos. */
export function shortUrl(url: string): string {
  try {
    const u = new URL(url)
    return `${u.host}${u.pathname}${u.search}`
  } catch {
    return url
  }
}

/**
 * Descrição em Markdown reduzida a uma linha de texto puro, para onde não há
 * como formatar: a prévia na barra lateral e os tooltips do sistema. É uma
 * raspagem da marcação mais comum, e não um parser — o texto renderizado de
 * verdade fica no diálogo de descrição.
 */
export function markdownParaTexto(src: string): string {
  return src
    .replace(/```[\s\S]*?```/g, ' ') // blocos de código inteiros
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1') // imagens viram o texto alternativo
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1') // links viram o texto deles
    .replace(/^\s{0,3}#{1,6}\s+/gm, '') // marcas de título
    .replace(/^\s{0,3}>\s?/gm, '') // citações
    .replace(/^\s*([-*+]|\d{1,9}[.)])\s+/gm, '') // marcadores de lista
    .replace(/[*_~`]/g, '') // ênfase, riscado e código
    .replace(/\s+/g, ' ')
    .trim()
}
