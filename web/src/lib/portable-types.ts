/**
 * Tipos da importação, da exportação, da geração de código e dos exemplos —
 * o que as rotas de `/api/import`, `/api/codegen` e `/api/requests/{id}/examples`
 * falam. Os nomes dos campos são os do JSON do servidor, sem tradução; o que já
 * existe em `lib/types.ts` (`Example`, `Environment`, `Globals`, `ImportResult`)
 * vem de lá.
 */

import type {
  Environment,
  Globals,
  ImportResult,
  MesclaRelato,
  RequestModel,
} from './types'

/**
 * O que um arquivo é, pela detecção do servidor. É isso que decide por onde ele
 * entra: coleção, ambiente de uma coleção, globais ou rascunho de requisição.
 * `postman-collection-v1` tem nome próprio para a mensagem dizer como exportar
 * de novo — o resqui não lê o formato antigo.
 */
export type ImportKind =
  | 'resqui'
  | 'postman-collection'
  | 'postman-collection-v1'
  | 'postman-environment'
  | 'postman-globals'
  | 'openapi'
  | 'curl'
  | 'unknown'

/** Resposta de `POST /api/import/detect`. */
export interface ImportDetection {
  kind: ImportKind
  /** O nome que o próprio arquivo declara: da coleção, do ambiente, da API. */
  name?: string
  /** Frase do servidor sobre o que o arquivo é, quando ele manda uma. */
  message?: string
}

/**
 * Um aviso de importação com código estável. O código agrupa — "scripts que
 * ficaram de fora" aparece uma vez com dez itens, e não dez vezes —, e o
 * caminho diz em que item da árvore aconteceu, quando o conversor sabe dizer.
 */
export interface ImportWarning {
  code: string
  path?: string
  message: string
}

/**
 * Resultado de importar uma coleção. `warningDetails` vem na mesma ordem de
 * `warnings`; um servidor anterior a ele manda só as frases.
 */
export interface CollectionImportResult extends ImportResult {
  warningDetails?: ImportWarning[]
}

/** Resultado de `POST /api/collections/{id}/environments/import`. */
export interface EnvironmentImportResult {
  environment: Environment
  warnings?: string[]
  warningDetails?: ImportWarning[]
}

/**
 * O relato de importar as globais do Postman: a mescla com as que já havia e,
 * se houver, os avisos de leitura do arquivo.
 */
export interface GlobalsImportReport extends MesclaRelato {
  warnings?: string[]
  warningDetails?: ImportWarning[]
}

/** Resultado de `POST /api/globals/import`. */
export interface GlobalsImportResult {
  globals: Globals
  report?: GlobalsImportReport
}

/** Resultado de `POST /api/import/curl`: um rascunho, ainda sem id nem coleção. */
export interface CurlImportResult {
  request: Partial<RequestModel>
  /** O que o comando tinha e não coube — `@arquivo`, `--compressed`. Nunca cita valores. */
  warnings?: string[]
}

/** O que acabou de entrar, para quem abriu a importação recarregar e ativar. */
export type Importado =
  | { tipo: 'colecao'; result: CollectionImportResult }
  | { tipo: 'ambiente'; collectionId: string; result: EnvironmentImportResult }
  | { tipo: 'globais'; result: GlobalsImportResult }

/** Formatos em que uma coleção sai. */
export type CollectionExportFormat = 'resqui' | 'postman'

/** Um arquivo exportado, pronto para virar download. */
export interface ArquivoExportado {
  /** Nome sugerido para salvar. */
  nome: string
  conteudo: string
  /**
   * O que mudou de forma na conversão, quando o servidor conta — na
   * exportação para o Postman, pelo header `X-Resqui-Warnings`.
   */
  avisos?: ImportWarning[]
}

/** Um alvo da geração de código, como `GET /api/codegen/targets` o descreve. */
export interface CodegenTarget {
  id: string
  label: string
  /**
   * A linguagem do código, para o realce: shell, http, javascript, python, go,
   * java, csharp ou php.
   */
  language: string
}

/** Os shells em que os alvos de linha de comando sabem escrever. */
export type CodegenShell = 'bash' | 'cmd' | 'powershell'

/** Corpo de `POST /api/codegen`. Os scripts da requisição não rodam. */
export interface CodegenPayload {
  target: string
  /** A requisição salva; ausente num rascunho que nunca foi salvo. */
  requestId?: string
  /** O que está na tela, editado ou não: vale por cima da salva. */
  draft?: Partial<RequestModel>
  environmentId?: string
  options?: { shell?: CodegenShell }
}

/** Resposta de `POST /api/codegen`. */
export interface CodegenResult {
  code: string
  language: string
  /** O que o código não carrega sozinho, como o conteúdo dos arquivos do corpo. */
  warnings?: string[]
}
