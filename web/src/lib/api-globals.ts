/**
 * O cliente das variáveis globais e da lista de variáveis dinâmicas:
 * `GET/PUT /api/globals`, `PATCH /api/globals/variables`, a importação e a
 * exportação no formato do Postman e `GET /api/variables/dynamic`.
 *
 * Usa as peças de lib/api.ts — o token, o prefixo e a mensagem de erro do
 * servidor — em vez de abrir outro caminho até a API.
 */

// A extensão vai escrita porque os testes carregam este módulo direto pelo Node.
import { checarResposta, fetchApi, patch, put, request } from './api.ts'
import type { Globals, KeyValue, MesclaRelato, VariaveisMescladas, VariavelPatch } from './types'

/** Um aviso da importação, no formato de `portable.Warning`. */
export interface AvisoDeImportacao {
  /** Estável entre versões, na forma "assunto.o-que-houve"; serve para agrupar. */
  code: string
  path?: string
  message: string
}

/** O que a importação de um arquivo de globais devolve, já lido. */
export interface GlobaisImportadas {
  /** Como as globais ficaram depois da importação. */
  globals: Globals
  avisos: AvisoDeImportacao[]
  /** O que aconteceu com cada chave, quando o servidor conta. */
  relato: MesclaRelato
}

/** Um arquivo pronto para baixar. */
export interface ArquivoExportado {
  nome: string
  conteudo: string
}

/** O nome do arquivo quando o servidor não manda `Content-Disposition`. */
export const NOME_PADRAO_DA_EXPORTACAO = 'globals.postman_globals.json'

/**
 * As variáveis só com os campos do modelo. O servidor recusa campo que não
 * conhece, e uma linha que passou por um editor pode trazer o que não é dele;
 * a marca de segredo só vai quando vale, como o Go a escreve.
 */
export function paraEnvio(variaveis: readonly KeyValue[]): KeyValue[] {
  return variaveis.map((v) => {
    const limpa: KeyValue = { key: v.key, value: v.value, enabled: v.enabled }
    if (v.description) limpa.description = v.description
    if (v.secret) limpa.secret = true
    return limpa
  })
}

const listaDeTexto = (v: unknown): string[] | undefined =>
  Array.isArray(v) && v.every((x) => typeof x === 'string') ? (v as string[]) : undefined

/**
 * Lê o `report` da resposta de `POST /api/globals/import` sem confiar na forma
 * dele: o servidor não fixa o conteúdo do campo, e um relato que a
 * tela não entende não pode virar exceção depois de a importação já ter
 * gravado. Aceita os avisos como `warningDetails`, `warnings` (objetos ou
 * frases) ou uma lista solta, e as listas de chaves de `MesclaRelato`.
 */
export function lerRelatoDeImportacao(report: unknown): {
  avisos: AvisoDeImportacao[]
  relato: MesclaRelato
} {
  const avisos: AvisoDeImportacao[] = []
  const relato: MesclaRelato = {}
  const lerAvisos = (lista: unknown) => {
    if (!Array.isArray(lista)) return
    for (const item of lista) {
      if (typeof item === 'string') avisos.push({ code: '', message: item })
      else if (item && typeof item === 'object' && typeof (item as AvisoDeImportacao).message === 'string') {
        const { code, path, message } = item as Partial<AvisoDeImportacao>
        avisos.push({
          code: typeof code === 'string' ? code : '',
          ...(typeof path === 'string' && path ? { path } : {}),
          message: message as string,
        })
      }
    }
  }

  if (Array.isArray(report)) {
    lerAvisos(report)
    return { avisos, relato }
  }
  if (!report || typeof report !== 'object') return { avisos, relato }
  const r = report as Record<string, unknown>
  // Os detalhes estruturados valem mais que as frases soltas, quando vêm os dois.
  lerAvisos(Array.isArray(r.warningDetails) ? r.warningDetails : r.warnings)
  for (const campo of ['created', 'filled', 'overwritten', 'unchanged', 'removed'] as const) {
    const lista = listaDeTexto(r[campo])
    if (lista?.length) relato[campo] = lista
  }
  return { avisos, relato }
}

/** O nome do arquivo em `Content-Disposition`, se houver um utilizável. */
export function nomeDoArquivo(disposicao: string | null, padrao = NOME_PADRAO_DA_EXPORTACAO): string {
  if (!disposicao) return padrao
  const estendido = /filename\*\s*=\s*(?:UTF-8|utf-8)''([^;]+)/.exec(disposicao)
  let nome: string | undefined
  if (estendido) {
    try {
      nome = decodeURIComponent(estendido[1].trim())
    } catch {
      nome = undefined
    }
  }
  nome ??= /filename\s*=\s*"([^"]*)"/.exec(disposicao)?.[1] ?? /filename\s*=\s*([^;\s]+)/.exec(disposicao)?.[1]
  // Só o nome: um caminho vindo de fora não escolhe a pasta de quem baixa.
  const limpo = nome?.split(/[\\/]/).pop()?.trim()
  return limpo ? limpo : padrao
}

export const apiGlobais = {
  get: () => request<Globals>('/globals'),

  /** Substitui a lista inteira. */
  save: (variables: readonly KeyValue[]) =>
    put<Globals>('/globals', { variables: paraEnvio(variables) }),

  /**
   * Mexe só nas chaves nomeadas — o mesmo PATCH da coleção e do ambiente. É o
   * caminho para gravar uma variável vinda do balão de sugestão sem atropelar
   * outra gravação feita ao mesmo tempo.
   */
  patch: (variables: readonly VariavelPatch[]) =>
    patch<VariaveisMescladas>('/globals/variables', { variables }),

  /**
   * O arquivo de globais do Postman, como o servidor o escreveu. Lido como
   * texto, e não como JSON, para chegar ao disco byte a byte.
   */
  exportar: async (): Promise<ArquivoExportado> => {
    const res = await fetchApi('/globals/export')
    await checarResposta(res)
    return {
      nome: nomeDoArquivo(res.headers.get('Content-Disposition')),
      conteudo: await res.text(),
    }
  },

  /**
   * Importa um arquivo de globais do Postman. Sobe como veio: quem reconhece
   * o formato — e recusa um ambiente mandado por engano — é o servidor.
   */
  importar: async (arquivo: string): Promise<GlobaisImportadas> => {
    const resposta = await request<{ globals: Globals; report?: unknown }>('/globals/import', {
      method: 'POST',
      body: arquivo,
    })
    return { globals: resposta.globals, ...lerRelatoDeImportacao(resposta.report) }
  },
}

/**
 * Os nomes das variáveis dinâmicas que o servidor sabe gerar, com o `$`. É a
 * fonte da lista do balão; as descrições ficam em lib/dynamic-vars.ts.
 */
export async function listarDinamicas(): Promise<string[]> {
  const { names } = await request<{ names: string[] }>('/variables/dynamic')
  return Array.isArray(names) ? names.filter((n) => typeof n === 'string') : []
}

/** Avisos de mesmo código, juntos, para a tela não repetir dez vezes a mesma frase. */
export interface GrupoDeAvisos {
  code: string
  mensagens: string[]
}

/**
 * Agrupa os avisos pelo código, na ordem do primeiro de cada um. Aviso sem
 * código fica sozinho no grupo dele: sem código não há como saber se dois
 * dizem a mesma coisa.
 */
export function agruparAvisos(avisos: readonly AvisoDeImportacao[]): GrupoDeAvisos[] {
  const grupos: GrupoDeAvisos[] = []
  const porCodigo = new Map<string, GrupoDeAvisos>()
  for (const aviso of avisos) {
    const mensagem = aviso.path ? `${aviso.path}: ${aviso.message}` : aviso.message
    const existente = aviso.code ? porCodigo.get(aviso.code) : undefined
    if (existente) {
      existente.mensagens.push(mensagem)
      continue
    }
    const grupo = { code: aviso.code, mensagens: [mensagem] }
    grupos.push(grupo)
    if (aviso.code) porCodigo.set(aviso.code, grupo)
  }
  return grupos
}
