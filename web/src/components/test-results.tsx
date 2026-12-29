import { useState } from 'react'
import { AlertTriangle, CheckCircle2, CircleSlash, Variable, XCircle } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { useTextos, type Textos } from '@/i18n'
import { formatDuration } from '@/lib/format'
import {
  agruparMudancas,
  agruparPorFase,
  errosDoRelato,
  filtrarTestes,
  resumirTestes,
  semPosicao,
  situacaoDoTeste,
  textoDoResumo,
  type ErroDeScript,
} from '@/lib/script-results'
import type { FiltroDeTestes } from '@/lib/scripts-types'
import type { ScriptPhase, ScriptReport, TestResult } from '@/lib/types'
import { cn } from '@/lib/utils'

/** Os filtros, na ordem da tela; o rótulo sai do dicionário na hora de desenhar. */
const FILTROS: { id: FiltroDeTestes; rotulo: (t: Textos) => string }[] = [
  { id: 'todos', rotulo: (t) => t.resposta.testes.filtros.todos },
  { id: 'aprovados', rotulo: (t) => t.resposta.testes.filtros.aprovados },
  { id: 'reprovados', rotulo: (t) => t.resposta.testes.filtros.reprovados },
]

export interface TestResultsProps {
  /** Os `pm.test` da execução, na ordem em que rodaram. */
  tests: readonly TestResult[] | undefined
  /** Erros de script, avisos, requisição pulada e variáveis alteradas. */
  script?: ScriptReport
  /** O filtro, quando quem monta quer guardá-lo entre execuções. */
  filtro?: FiltroDeTestes
  onFiltro?: (filtro: FiltroDeTestes) => void
  /**
   * Leva ao script que quebrou — abrir a seção Scripts da requisição na fase
   * certa. Ausente, o erro aparece sem o botão. A linha vem da mensagem e
   * pode ser de um script da pasta ou da coleção, que rodam antes.
   */
  onIrParaScript?: (fase: ScriptPhase, linha?: number) => void
}

/**
 * Os resultados dos scripts de uma execução: os testes com aprovado,
 * reprovado ou pulado, o erro que interrompeu um script, a requisição que o
 * script de pré-requisição mandou não enviar, os avisos e as variáveis que os
 * scripts gravaram (só o nome e o escopo: o valor de um token não tem o que
 * fazer na tela de resultados).
 *
 * Só props, para servir à resposta de uma aba, a um passo de fluxo e a uma
 * requisição de uma rodada de coleção.
 */
export function TestResults({ tests, script, filtro, onFiltro, onIrParaScript }: TestResultsProps) {
  const t = useTextos()
  const tt = t.resposta.testes
  const [filtroLocal, setFiltroLocal] = useState<FiltroDeTestes>('todos')
  const ativo = filtro ?? filtroLocal
  const [usouFiltro, setUsouFiltro] = useState(false)
  const escolher = (f: FiltroDeTestes) => {
    setUsouFiltro(true)
    if (filtro === undefined) setFiltroLocal(f)
    onFiltro?.(f)
  }

  const todos = tests ?? []
  const resumo = resumirTestes(todos)
  const visiveis = filtrarTestes(todos, ativo)
  const grupos = agruparPorFase(visiveis)
  const erros = errosDoRelato(script)
  const mudancas = agruparMudancas(script?.changes)
  const avisos = script?.warnings ?? []
  const contagem: Record<FiltroDeTestes, number> = {
    todos: resumo.total,
    aprovados: resumo.aprovados,
    reprovados: resumo.reprovados,
  }

  // Com tudo aprovado, ou tudo reprovado, o filtro só repetiria o resumo. Fica
  // quando já está filtrando, para dar como voltar a ver todos, e depois de
  // usado: sumir no clique em "Todos" levaria embora o foco do teclado.
  const comFiltro =
    (resumo.aprovados > 0 && resumo.reprovados > 0) || ativo !== 'todos' || usouFiltro

  const nada =
    todos.length === 0 &&
    erros.length === 0 &&
    avisos.length === 0 &&
    mudancas.length === 0 &&
    !script?.skipped

  if (nada) {
    return (
      <p className="text-muted-foreground p-6 text-center text-sm">
        {tt.nenhum(<code className="font-mono text-xs">pm.test(...)</code>)}
      </p>
    )
  }

  return (
    <div className="flex flex-col gap-3">
      {script?.skipped && (
        <div className="bg-muted/50 text-muted-foreground flex items-start gap-2 rounded-lg border p-3 text-xs">
          <CircleSlash className="mt-px size-4 shrink-0" />
          <p>{tt.envioPulado(<code className="font-mono">pm.execution.skipRequest()</code>)}</p>
        </div>
      )}

      {erros.map((erro) => (
        <ErroDoScript key={erro.fase} erro={erro} onIr={onIrParaScript} />
      ))}

      {avisos.length > 0 && (
        <div className="border-status-warn/40 bg-status-warn/5 rounded-lg border p-3 text-xs">
          <p className="text-status-warn mb-1 flex items-center gap-1.5 font-medium">
            <AlertTriangle className="size-3.5" />
            {tt.avisos(avisos.length)}
          </p>
          <ul className="list-disc space-y-0.5 pl-5">
            {avisos.map((aviso, i) => (
              <li key={i}>{aviso}</li>
            ))}
          </ul>
        </div>
      )}

      {todos.length > 0 && (
        <>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            <span
              className={cn(
                'text-sm font-medium',
                resumo.reprovados > 0 ? 'text-status-error' : resumo.aprovados > 0 && 'text-status-ok',
              )}
            >
              {textoDoResumo(resumo)}
            </span>
            {script?.durationMs ? (
              <span className="text-muted-foreground text-xs">
                {tt.scriptsEm(<span className="font-mono tabular-nums">{formatDuration(script.durationMs)}</span>)}
              </span>
            ) : null}
            {comFiltro && (
              <div
                role="group"
                aria-label={tt.filtrarAria}
                className="bg-muted/60 ml-auto flex items-center gap-1 rounded-md p-0.5"
              >
                {FILTROS.map((f) => (
                  <button
                    key={f.id}
                    type="button"
                    onClick={() => escolher(f.id)}
                    aria-pressed={ativo === f.id}
                    className={cn(
                      'focus-visible:ring-ring/40 rounded px-2 py-1 text-xs transition-colors outline-none focus-visible:ring-[3px]',
                      ativo === f.id
                        ? 'bg-background font-medium shadow-xs'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {f.rotulo(t)}
                    <span className="ml-1 font-mono text-[10px] tabular-nums opacity-70">{contagem[f.id]}</span>
                  </button>
                ))}
              </div>
            )}
          </div>

          {visiveis.length === 0 ? (
            <p className="text-muted-foreground p-4 text-center text-sm">
              {ativo === 'reprovados' ? tt.nenhumReprovado : tt.nenhumAprovado}
            </p>
          ) : (
            grupos.map((grupo) => (
              <section key={grupo.fase} aria-label={tt.daFase(t.resposta.fases[grupo.fase])}>
                {/* Com uma fase só, o título não diria nada. */}
                {grupos.length > 1 && (
                  <h4 className="text-muted-foreground mb-1 text-[11px] font-medium tracking-wide uppercase">
                    {t.resposta.fases[grupo.fase]}
                  </h4>
                )}
                <ul className="overflow-hidden rounded-lg border">
                  {grupo.testes.map((teste, i) => (
                    <LinhaDeTeste key={`${teste.name}-${i}`} teste={teste} />
                  ))}
                </ul>
              </section>
            ))
          )}
        </>
      )}

      {mudancas.length > 0 && (
        <section aria-label={tt.variaveisAlteradasAria} className="flex flex-col gap-1.5">
          <h4 className="flex items-center gap-1.5 text-xs font-medium">
            <Variable className="text-muted-foreground size-3.5" />
            {tt.variaveisAlteradas}
          </h4>
          <ul className="overflow-hidden rounded-lg border text-xs">
            {mudancas.map((grupo) => (
              <li
                key={grupo.scope}
                className="flex flex-wrap items-baseline gap-x-2 gap-y-1 border-b px-3 py-2 last:border-b-0"
              >
                <span className="text-muted-foreground w-20 shrink-0">{grupo.rotulo}</span>
                {grupo.itens.map((item) => (
                  <span
                    key={item.key}
                    title={item.unset ? tt.apagadaPeloScript : tt.definidaPeloScript}
                    className={cn(
                      'bg-muted rounded px-1.5 py-0.5 font-mono',
                      item.unset && 'text-muted-foreground line-through',
                    )}
                  >
                    {item.key}
                    {item.unset && <span className="sr-only"> {tt.apagada}</span>}
                  </span>
                ))}
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}

/** Uma linha da lista: ícone da situação, nome e, se falhou, a mensagem. */
function LinhaDeTeste({ teste }: { teste: TestResult }) {
  const t = useTextos()
  const situacao = situacaoDoTeste(teste)
  const Icone =
    situacao === 'aprovado' ? CheckCircle2 : situacao === 'reprovado' ? XCircle : CircleSlash
  return (
    <li className="flex items-start gap-2 border-b px-3 py-2 last:border-b-0">
      <Icone
        aria-hidden
        className={cn(
          'mt-0.5 size-4 shrink-0',
          situacao === 'aprovado' && 'text-status-ok',
          situacao === 'reprovado' && 'text-status-error',
          situacao === 'pulado' && 'text-muted-foreground',
        )}
      />
      <div className="min-w-0 flex-1">
        <p className={cn('text-sm break-words', situacao === 'pulado' && 'text-muted-foreground')}>
          <span className="sr-only">{t.resposta.testes.situacao[situacao]}: </span>
          {teste.name || <span className="text-muted-foreground italic">{t.comum.estados.semNome}</span>}
          {situacao === 'pulado' && (
            <span className="text-muted-foreground ml-2 text-[11px]">{t.resposta.testes.situacao.pulado}</span>
          )}
        </p>
        {teste.error && (
          <p className="text-status-error mt-0.5 font-mono text-xs break-words whitespace-pre-wrap">
            {teste.error}
          </p>
        )}
      </div>
    </li>
  )
}

/** O erro que interrompeu o script de uma fase, em destaque, com a linha. */
function ErroDoScript({
  erro,
  onIr,
}: {
  erro: ErroDeScript
  onIr?: (fase: ScriptPhase, linha?: number) => void
}) {
  const t = useTextos().resposta.testes
  return (
    <div role="alert" className="border-destructive/40 bg-destructive/5 rounded-lg border p-3 text-xs">
      <div className="flex items-center gap-2">
        <p className="text-destructive flex items-center gap-1.5 font-medium">
          <XCircle className="size-3.5" />
          {t.erroNoScript[erro.fase]}
          {erro.line !== undefined && (
            <span className="font-mono font-normal tabular-nums">
              {erro.column ? t.linhaEColuna(erro.line, erro.column) : t.linha(erro.line)}
            </span>
          )}
        </p>
        {onIr && (
          <Button variant="outline" size="xs" className="ml-auto" onClick={() => onIr(erro.fase, erro.line)}>
            {t.verScript}
          </Button>
        )}
      </div>
      <p className="mt-1 font-mono break-words whitespace-pre-wrap">
        {/* A posição já está no título. */}
        {erro.line === undefined ? erro.mensagem : semPosicao(erro.mensagem)}
      </p>
      {erro.fase === 'prerequest' && (
        <p className="text-muted-foreground mt-1">{t.preScriptQuebrado}</p>
      )}
    </div>
  )
}

/**
 * O gatilho da aba "Testes" no painel da resposta: o nome e a contagem
 * aprovados/avaliados, em vermelho quando algo falhou ou um script quebrou.
 */
export function TestsTabLabel({ tests, script }: { tests: readonly TestResult[] | undefined; script?: ScriptReport }) {
  const t = useTextos()
  const resumo = resumirTestes(tests)
  const quebrou = Boolean(script?.preRequestError || script?.testError)
  const falhou = resumo.reprovados > 0 || quebrou
  const avaliados = resumo.aprovados + resumo.reprovados
  return (
    <>
      {t.comum.termos.testes}
      {(resumo.total > 0 || quebrou) && (
        <>
          <span
            aria-hidden
            className={cn(
              'bg-muted-foreground/15 rounded px-1 font-mono text-[10px] tabular-nums',
              falhou && 'bg-status-error/15 text-status-error',
            )}
          >
            {resumo.total === 0 ? '!' : `${resumo.aprovados}/${avaliados}`}
          </span>
          <span className="sr-only">
            {quebrou && resumo.total === 0
              ? t.resposta.testes.erroDeScriptNaAba
              : t.resposta.testes.resumoDaAba(resumo.aprovados, avaliados, quebrou)}
          </span>
        </>
      )}
    </>
  )
}
