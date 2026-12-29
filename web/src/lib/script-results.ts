/**
 * As contas puras das telas de resultado dos scripts: resumo e filtro dos
 * testes, posição de um erro de script, agrupamento das variáveis alteradas e
 * o console em texto. Ficam fora dos componentes para serem testadas sem DOM.
 */

import { textos } from '../i18n/index.ts'
import { formatDuration } from './format.ts'
import type {
  FiltroDeTestes,
  NivelDoConsole,
  ResumoDeTestes,
} from './scripts-types'
import type { ConsoleEntry, Scripts, ScriptPhase, TestResult, VariableRef } from './types'

/**
 * O nome de cada fase na tela, com os nomes que o Postman usa hoje, no idioma
 * em vigor. É função, e não tabela, para acompanhar a troca de idioma.
 */
export function rotuloDaFase(fase: ScriptPhase): string {
  return textos().resposta.fases[fase]
}

/** Classifica um teste. Pulado vence: um teste pulado não passou nem falhou. */
export function situacaoDoTeste(teste: TestResult): 'aprovado' | 'reprovado' | 'pulado' {
  if (teste.skipped) return 'pulado'
  return teste.passed ? 'aprovado' : 'reprovado'
}

/** Conta os testes de uma execução por situação. */
export function resumirTestes(testes: readonly TestResult[] | undefined): ResumoDeTestes {
  const resumo: ResumoDeTestes = { total: 0, aprovados: 0, reprovados: 0, pulados: 0 }
  for (const teste of testes ?? []) {
    resumo.total++
    const situacao = situacaoDoTeste(teste)
    if (situacao === 'aprovado') resumo.aprovados++
    else if (situacao === 'reprovado') resumo.reprovados++
    else resumo.pulados++
  }
  return resumo
}

/**
 * "3 de 4 aprovados". Os pulados ficam fora da conta — não rodaram, então não
 * aprovam nem reprovam — e aparecem à parte quando existem.
 */
export function textoDoResumo(resumo: ResumoDeTestes): string {
  const t = textos().resposta.testes
  const avaliados = resumo.aprovados + resumo.reprovados
  if (resumo.pulados === 0) return t.resumo(resumo.aprovados, avaliados)
  return t.resumoComPulados(resumo.aprovados, avaliados, resumo.pulados)
}

/** Os testes que o filtro deixa ver. "Todos" inclui os pulados. */
export function filtrarTestes(testes: readonly TestResult[], filtro: FiltroDeTestes): TestResult[] {
  if (filtro === 'todos') return [...testes]
  const procurada = filtro === 'aprovados' ? 'aprovado' : 'reprovado'
  return testes.filter((t) => situacaoDoTeste(t) === procurada)
}

/**
 * Separa os testes pela fase em que rodaram, na ordem em que cada fase
 * aparece. Um `pm.test` no script de pré-requisição é raro, mas existe, e
 * misturado aos de pós-resposta confundiria. Teste sem fase conta como
 * pós-resposta, que é onde quase todos moram.
 */
export function agruparPorFase(
  testes: readonly TestResult[],
): { fase: ScriptPhase; testes: TestResult[] }[] {
  const grupos = new Map<ScriptPhase, TestResult[]>()
  for (const teste of testes) {
    const fase = teste.phase ?? 'test'
    const lista = grupos.get(fase) ?? []
    lista.push(teste)
    grupos.set(fase, lista)
  }
  return [...grupos].map(([fase, lista]) => ({ fase, testes: lista }))
}

/**
 * Lê a posição de um erro de script na mensagem do servidor, que a escreve
 * como "(linha 3, coluna 7)" — ou "(line 3, column 7)", "(línea 3, columna
 * 7)": o servidor responde no idioma do pedido, e a mensagem pode ter sido
 * guardada (histórico, rodada) num idioma que não é mais o da tela. Vale a
 * última ocorrência: a mensagem pode citar um texto do usuário que também
 * tenha a palavra.
 */
export function posicaoDoErro(mensagem: string | undefined): { line: number; column?: number } | null {
  if (!mensagem) return null
  let achada: { line: number; column?: number } | null = null
  for (const m of mensagem.matchAll(/(?:linha|line|línea) (\d+)(?:, (?:coluna|column|columna) (\d+))?/g)) {
    const line = Number(m[1])
    if (line < 1) continue
    achada = m[2] ? { line, column: Number(m[2]) } : { line }
  }
  return achada
}

/**
 * A mensagem sem a posição do fim, para quem já a mostra à parte. A que está
 * no meio do texto fica: é da mensagem, e não a marca que o servidor põe.
 */
export function semPosicao(mensagem: string): string {
  return mensagem.replace(/\s*\((?:linha|line|línea) \d+(?:, (?:coluna|column|columna) \d+)?\)\s*$/, '')
}

/** Um erro que interrompeu um script, com a fase e a posição, se houver. */
export interface ErroDeScript {
  fase: ScriptPhase
  mensagem: string
  line?: number
  column?: number
}

/** Os erros de script de um relato, na ordem das fases. */
export function errosDoRelato(
  script: { preRequestError?: string; testError?: string } | undefined,
): ErroDeScript[] {
  const erros: ErroDeScript[] = []
  const pares: [ScriptPhase, string | undefined][] = [
    ['prerequest', script?.preRequestError],
    ['test', script?.testError],
  ]
  for (const [fase, mensagem] of pares) {
    if (!mensagem) continue
    erros.push({ fase, mensagem, ...posicaoDoErro(mensagem) })
  }
  return erros
}


/** A ordem dos escopos na tela: do mais largo ao mais estreito, como no Postman. */
const ORDEM_DOS_ESCOPOS: VariableRef['scope'][] = ['globals', 'collection', 'environment', 'local']

/**
 * As variáveis alteradas, por escopo, com o nome do escopo no idioma em vigor.
 * Uma chave repetida no mesmo escopo aparece uma vez só, com o último estado:
 * definir e depois apagar é apagar.
 */
export function agruparMudancas(
  mudancas: readonly VariableRef[] | undefined,
): { scope: VariableRef['scope']; rotulo: string; itens: VariableRef[] }[] {
  const porEscopo = new Map<VariableRef['scope'], Map<string, VariableRef>>()
  for (const mudanca of mudancas ?? []) {
    const chaves = porEscopo.get(mudanca.scope) ?? new Map<string, VariableRef>()
    chaves.delete(mudanca.key)
    chaves.set(mudanca.key, mudanca)
    porEscopo.set(mudanca.scope, chaves)
  }
  // Escopo que o servidor mande e esta versão não conheça vai para o fim.
  const escopos = [
    ...ORDEM_DOS_ESCOPOS.filter((s) => porEscopo.has(s)),
    ...[...porEscopo.keys()].filter((s) => !ORDEM_DOS_ESCOPOS.includes(s)),
  ]
  const rotulos: Partial<Record<string, string>> = textos().resposta.escopos
  return escopos.map((scope) => ({
    scope,
    rotulo: rotulos[scope] ?? scope,
    itens: [...(porEscopo.get(scope)?.values() ?? [])],
  }))
}

/** Os níveis do console, na ordem dos filtros. */
export const NIVEIS_DO_CONSOLE: readonly NivelDoConsole[] = ['log', 'info', 'warn', 'error', 'debug']

/** Quantas linhas há de cada nível. */
export function contarPorNivel(linhas: readonly ConsoleEntry[]): Record<NivelDoConsole, number> {
  const contagem: Record<NivelDoConsole, number> = { log: 0, info: 0, warn: 0, error: 0, debug: 0 }
  for (const linha of linhas) {
    if (linha.level in contagem) contagem[linha.level]++
    // Nível desconhecido conta como log, que é como ele é mostrado.
    else contagem.log++
  }
  return contagem
}

/** O nível de uma linha como a tela o trata: desconhecido vira log. */
export function nivelDe(linha: ConsoleEntry): NivelDoConsole {
  return NIVEIS_DO_CONSOLE.includes(linha.level) ? linha.level : 'log'
}

/** As linhas dos níveis ligados, na ordem em que foram escritas. */
export function filtrarConsole(
  linhas: readonly ConsoleEntry[],
  niveis: ReadonlySet<NivelDoConsole>,
): ConsoleEntry[] {
  return linhas.filter((l) => niveis.has(nivelDe(l)))
}

/**
 * O console em texto, uma entrada por linha, para colar num chamado:
 * `[12 ms] [pré-requisição] warn: mensagem`, com a fase no idioma em vigor (o
 * nível é o do `console`, e não se traduz). Mensagem de várias linhas segue
 * recuada, para não se confundir com a entrada seguinte.
 */
export function consoleComoTexto(linhas: readonly ConsoleEntry[]): string {
  const fases = textos().resposta.fasesNoTexto
  return linhas
    .map((l) => {
      const fase = l.phase ? ` [${fases[l.phase]}]` : ''
      const mensagem = l.message.replace(/\n/g, '\n    ')
      return `[${formatDuration(l.elapsedMs ?? 0)}]${fase} ${nivelDe(l)}: ${mensagem}`
    })
    .join('\n')
}

/** Quantas linhas um script tem; vazio é zero, e não uma linha. */
export function contarLinhas(codigo: string | undefined): number {
  if (!codigo) return 0
  let linhas = 1
  for (let i = 0; i < codigo.length; i++) if (codigo.charCodeAt(i) === 10) linhas++
  return linhas
}

/** Diz se há algum script, em alguma fase — o ponto no gatilho da aba. */
export function temScript(scripts: Scripts | undefined): boolean {
  return Boolean(scripts?.preRequest?.trim() || scripts?.test?.trim())
}

/**
 * Grava o código de uma fase. Código vazio tira a chave em vez de guardar uma
 * string vazia: assim `{}` e um script apagado são a mesma coisa para quem
 * compara rascunhos, e o servidor recebe o mesmo que gravaria. Só espaços não
 * conta como vazio aqui — o campo é controlado, e apagar o espaço que se
 * acabou de digitar o tiraria da tela; quem compara usa `mesmosScripts`.
 */
export function comScript(
  scripts: Scripts | undefined,
  campo: 'preRequest' | 'test',
  codigo: string,
): Scripts {
  const proximo: Scripts = { ...scripts }
  if (codigo === '') delete proximo[campo]
  else proximo[campo] = codigo
  return proximo
}

/** Compara dois conjuntos de scripts como o servidor os guardaria. */
export function mesmosScripts(a: Scripts | undefined, b: Scripts | undefined): boolean {
  const norm = (s: string | undefined) => (s && s.trim() !== '' ? s : '')
  return norm(a?.preRequest) === norm(b?.preRequest) && norm(a?.test) === norm(b?.test)
}
