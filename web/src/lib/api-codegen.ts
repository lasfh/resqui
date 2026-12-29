/**
 * O cliente da geração de código e as contas puras em volta dele: o corpo do
 * pedido (que vale também para um rascunho nunca salvo), o realce pela
 * linguagem do alvo e a lembrança do último alvo escolhido.
 */

// A extensão vai escrita nos imports de valor porque este módulo também é
// carregado direto pelo Node, nos testes.
import { api, post, request } from './api.ts'
import type { Language } from './highlight-base.ts'
import { paraExecucao } from './request-model.ts'
import { ehRascunho } from './tabs.ts'
import type {
  CodegenPayload,
  CodegenResult,
  CodegenShell,
  CodegenTarget,
} from './portable-types'
import type { RequestModel } from './types'
import type { Textos } from '../i18n/index.ts'
import { rotaAusente } from './api-portable.ts'

export const apiCodegen = {
  targets: () => request<CodegenTarget[]>('/codegen/targets'),
  generate: (payload: CodegenPayload) => post<CodegenResult>('/codegen', payload),
}

/**
 * O alvo de reserva para um servidor que ainda não lista alvos: o cURL, que a
 * rota antiga de cada requisição salva já sabe escrever.
 */
export const ALVO_CURL: CodegenTarget = { id: 'curl', label: 'cURL', language: 'shell' }

/**
 * A lista de alvos. Um servidor sem a rota nova ainda gera cURL de requisição
 * salva, e a lista cai para ele em vez de deixar o diálogo vazio.
 */
export async function carregarAlvos(): Promise<CodegenTarget[]> {
  try {
    const alvos = await apiCodegen.targets()
    return alvos.length > 0 ? alvos : [ALVO_CURL]
  } catch (err) {
    if (rotaAusente(err)) return [ALVO_CURL]
    throw err
  }
}

/**
 * Gera o código. Sem a rota nova no servidor, o cURL de uma requisição salva
 * ainda sai pela rota antiga (sem a escolha de shell, que ela não conhece).
 */
export async function gerarCodigo(payload: CodegenPayload): Promise<CodegenResult> {
  try {
    return await apiCodegen.generate(payload)
  } catch (err) {
    if (!rotaAusente(err) || payload.target !== 'curl' || !payload.requestId) throw err
    const antigo = await api.requests.curl(payload.requestId, {
      request: payload.draft,
      environmentId: payload.environmentId,
    })
    return { code: antigo.command, language: 'shell', warnings: antigo.notes }
  }
}

/** De onde vem a requisição a transformar em código. */
export interface FonteDoCodigo {
  /** O id da aba ou da requisição; um id de rascunho não vai ao servidor. */
  requestId?: string | null
  /** O que está na tela. Ausente, vale a requisição salva. */
  draft?: RequestModel | null
}

/**
 * Monta o corpo de `POST /api/codegen`.
 *
 * Um rascunho nunca salvo não tem id no servidor: vai só o conteúdo, sem o id
 * local (`draft:3`), que o servidor tomaria por uma requisição inexistente. Uma
 * requisição salva vai com o id — é por ele que o servidor acha a pasta e as
 * heranças — e com o que está na tela por cima, editado ou não, como a
 * execução já faz.
 */
export function corpoDoCodigo(
  fonte: FonteDoCodigo,
  target: string,
  opcoes: { environmentId?: string | null; shell?: CodegenShell | null } = {},
): CodegenPayload {
  const payload: CodegenPayload = { target }
  const id = fonte.requestId ?? fonte.draft?.id ?? null
  const salva = id !== null && id !== '' && !ehRascunho(id)
  if (salva) payload.requestId = id
  if (fonte.draft) {
    const conteudo = paraExecucao(fonte.draft)
    if (!salva) delete conteudo.id
    payload.draft = conteudo
  }
  if (opcoes.environmentId) payload.environmentId = opcoes.environmentId
  if (opcoes.shell && aceitaShell(target)) payload.options = { shell: opcoes.shell }
  return payload
}

/** Os alvos que escrevem uma linha de comando, e por isso dependem do shell. */
const ALVOS_DE_SHELL = new Set(['curl', 'httpie'])

export function aceitaShell(target: string): boolean {
  return ALVOS_DE_SHELL.has(target)
}

export const SHELLS: readonly CodegenShell[] = ['bash', 'cmd', 'powershell']

/**
 * Como a tela chama cada shell. Guarda a função, e não o texto, para o rótulo
 * acompanhar a troca de idioma: desenhe com `ROTULO_DO_SHELL[s](t)`. Os nomes
 * de programa ficam como são em toda língua.
 */
export const ROTULO_DO_SHELL: Record<CodegenShell, (t: Textos) => string> = {
  bash: () => 'Bash / zsh',
  cmd: (t) => t.transferencia.codigo.shellCmd,
  powershell: () => 'PowerShell',
}

export function ehShell(valor: string | null | undefined): valor is CodegenShell {
  return valor === 'bash' || valor === 'cmd' || valor === 'powershell'
}

/**
 * O tokenizador para a linguagem de um alvo. Os realçadores da casa são os do
 * que o resqui exibe — JSON, XML, JavaScript, GraphQL —, e o de JavaScript
 * serve às linguagens de sintaxe parecida (aspas, comentários `//` e `/* *\/`,
 * números): Java, C#, Go e PHP. Python e shell comentam com `#`, que ele
 * pintaria como erro; esses, e a mensagem HTTP, saem sem cores.
 */
export function realceDoAlvo(language: string): Language {
  switch (language) {
    case 'javascript':
    case 'java':
    case 'csharp':
    case 'go':
    case 'php':
      return 'javascript'
    case 'json':
      return 'json'
    default:
      return 'plain'
  }
}

/** Chaves das preferências da geração de código, no padrão das outras. */
export const CHAVE_DO_ALVO = 'resqui.codegen.target'
export const CHAVE_DO_SHELL = 'resqui.codegen.shell'

export function lerPreferencia(chave: string): string | null {
  try {
    return localStorage.getItem(chave)
  } catch {
    return null
  }
}

export function gravarPreferencia(chave: string, valor: string): void {
  try {
    localStorage.setItem(chave, valor)
  } catch {
    // preferência não persistida; não afeta a sessão atual
  }
}

/**
 * O alvo com que o diálogo abre: o último escolhido, se o servidor ainda o
 * oferece, senão o primeiro da lista.
 */
export function alvoInicial(alvos: readonly CodegenTarget[], lembrado: string | null): string {
  if (lembrado && alvos.some((a) => a.id === lembrado)) return lembrado
  return alvos[0]?.id ?? ALVO_CURL.id
}
