import { memo, useCallback, useMemo, useState, type ReactNode } from 'react'
import {
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  CircleAlert,
  CircleDashed,
  Loader2,
} from 'lucide-react'
import { MethodBadge } from '@/components/method-badge'
import { ResponseView } from '@/components/response-view'
import { Button } from '@/components/ui/button'
import { formatarBytes, formatarDuracao, useTextos } from '@/i18n'
import { statusTone, statusToneClass } from '@/lib/format'
import {
  agruparPorIteracao,
  filtrarResultados,
  paginar,
  progressoDaRodada,
  type EstadoDaRodada,
  type FiltroDeResultados,
  type ResultadoDaRequisicao,
} from '@/lib/runner-state'
import type { ConsoleEntry, ResponseModel, ScriptReport, TestResult } from '@/lib/types'
import { cn } from '@/lib/utils'

/**
 * Quantas linhas por página. Paginar, e não virtualizar: uma linha aberta tem
 * altura que só se sabe depois de desenhada (testes, console, a resposta
 * inteira), e uma lista virtual de altura variável é mais código do que a
 * rodada vale. Cem linhas fechadas desenham num piscar.
 */
const POR_PAGINA = 100

/** Como os testes, o console e a resposta de uma linha aberta são desenhados. */
export interface RenderizadoresDaRodada {
  /**
   * Os testes da requisição e o relato dos scripts (erros, avisos). Com isto,
   * os erros de script ficam por conta de quem desenha — o `TestResults` já
   * os mostra; sem isto, uma lista simples e os erros numa faixa vermelha.
   */
  renderTests?: (tests: TestResult[], script?: ScriptReport) => ReactNode
  /** O console dos scripts. Sem isto, uma linha por entrada. */
  renderConsole?: (entries: ConsoleEntry[]) => ReactNode
  /** A resposta guardada. Sem isto, o `ResponseView` numa caixa de altura fixa. */
  renderResponse?: (response: ResponseModel) => ReactNode
}

/**
 * Barra de progresso da rodada e requisição atual (região viva para leitores de tela).
 */
export function RunnerProgress({ estado }: { estado: EstadoDaRodada }) {
  const t = useTextos()
  const p = t.rodada.progresso
  const { feitas, esperadas, fracao } = progressoDaRodada(estado)
  const rodando = estado.fase === 'rodando'
  const corrente = estado.corrente
  const iteracoes = Math.max(estado.iteracoes, 1)

  return (
    <div className="flex flex-col gap-1.5">
      <div
        role="progressbar"
        aria-label={p.rotulo}
        aria-valuemin={0}
        aria-valuemax={esperadas}
        aria-valuenow={feitas}
        className="bg-muted h-1.5 overflow-hidden rounded-full"
      >
        <div
          className={cn(
            'h-full rounded-full transition-[width] duration-200',
            estado.totais.comFalha > 0 ? 'bg-status-error' : 'bg-status-ok',
            !rodando && estado.fase !== 'concluida' && 'opacity-60',
          )}
          style={{ width: `${Math.round(fracao * 1000) / 10}%` }}
        />
      </div>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs">
        <span className="text-muted-foreground tabular-nums">
          {p.requisicoes(feitas, esperadas)}
          {iteracoes > 1 && estado.iteracao >= 0 && (
            <> · {p.iteracao(Math.min(estado.iteracao + 1, iteracoes), iteracoes)}</>
          )}
        </span>
        <span aria-live="polite" className="flex min-w-0 items-center gap-1.5">
          {rodando && corrente && (
            <>
              <Loader2 className="text-muted-foreground size-3.5 shrink-0 animate-spin" />
              <span className="text-muted-foreground">{p.enviando}</span>
              <MethodBadge method={corrente.item.method} />
              <span className="truncate font-medium">{corrente.item.name}</span>
            </>
          )}
        </span>
        {/* O placar dos testes, só quando algum teste rodou. */}
        {estado.totais.testesAprovados + estado.totais.testesReprovados > 0 && (
          <span className="ml-auto flex items-center gap-3 font-mono tabular-nums">
            <span className="text-status-ok" title={p.testesAprovados}>
              ✓ {estado.totais.testesAprovados}
            </span>
            <span
              className={cn(estado.totais.testesReprovados > 0 ? 'text-status-error' : 'text-muted-foreground')}
              title={p.testesReprovados}
            >
              ✗ {estado.totais.testesReprovados}
            </span>
          </span>
        )}
      </div>
    </div>
  )
}

export interface RunnerResultsProps extends RenderizadoresDaRodada {
  estado: EstadoDaRodada
}

/**
 * Os resultados da rodada conforme chegam: agrupados por iteração, com o
 * filtro de falhas e páginas de cem linhas. Enquanto a rodada corre, a lista
 * fica na última página — onde as linhas novas aparecem —, a não ser que você
 * vá para outra; voltar à última religa o acompanhamento.
 *
 * Os renderizadores chegam por propriedade para que os componentes de testes
 * e de console de outras telas possam ser usados aqui sem este arquivo
 * conhecê-los. Passe funções estáveis: as linhas são memoizadas.
 */
export function RunnerResults({
  estado,
  renderTests,
  renderConsole,
  renderResponse,
}: RunnerResultsProps) {
  const t = useTextos()
  const r = t.rodada.resultados
  const [filtro, setFiltro] = useState<FiltroDeResultados>('todas')
  // Nulo é "seguir o fim": a página é sempre a última.
  const [paginaEscolhida, setPaginaEscolhida] = useState<number | null>(null)
  const [abertas, setAbertas] = useState<ReadonlySet<number>>(() => new Set())

  const filtrados = useMemo(
    () => filtrarResultados(estado.resultados, filtro),
    [estado.resultados, filtro],
  )
  const { grupos, pagina, paginas } = useMemo(() => {
    const atual = paginar(filtrados, paginaEscolhida ?? Number.MAX_SAFE_INTEGER, POR_PAGINA)
    return { ...atual, grupos: agruparPorIteracao(atual.itens) }
  }, [filtrados, paginaEscolhida])
  const variasIteracoes = Math.max(estado.iteracoes, 1) > 1

  const alternar = useCallback((indice: number) => {
    setAbertas((atual) => {
      const nova = new Set(atual)
      if (nova.has(indice)) nova.delete(indice)
      else nova.add(indice)
      return nova
    })
  }, [])

  const irPara = (destino: number) =>
    setPaginaEscolhida(destino >= paginas - 1 ? null : Math.max(0, destino))

  const mudarFiltro = (f: FiltroDeResultados) => {
    setFiltro(f)
    setPaginaEscolhida(null)
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <div
          role="group"
          aria-label={r.filtrar}
          className="bg-muted/60 flex items-center gap-1 rounded-md p-0.5"
        >
          <BotaoDeFiltro ativo={filtro === 'todas'} onClick={() => mudarFiltro('todas')}>
            {r.todas} <Contador n={estado.resultados.length} />
          </BotaoDeFiltro>
          <BotaoDeFiltro ativo={filtro === 'falhas'} onClick={() => mudarFiltro('falhas')}>
            {r.comFalha} <Contador n={estado.totais.comFalha} />
          </BotaoDeFiltro>
        </div>
        {estado.totais.puladas > 0 && (
          <span className="text-muted-foreground text-xs">
            {r.puladasPeloPreScript(estado.totais.puladas)}
          </span>
        )}
        {paginas > 1 && (
          <nav aria-label={r.paginas} className="ml-auto flex items-center gap-1 text-xs">
            <Button
              variant="ghost"
              size="icon-xs"
              aria-label={r.paginaAnterior}
              title={r.paginaAnterior}
              disabled={pagina === 0}
              onClick={() => irPara(pagina - 1)}
            >
              <ChevronLeft className="size-3.5" />
            </Button>
            <span className="text-muted-foreground tabular-nums">
              {r.pagina(pagina + 1, paginas)}
            </span>
            <Button
              variant="ghost"
              size="icon-xs"
              aria-label={r.proximaPagina}
              title={r.proximaPagina}
              disabled={pagina >= paginas - 1}
              onClick={() => irPara(pagina + 1)}
            >
              <ChevronRight className="size-3.5" />
            </Button>
          </nav>
        )}
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto pr-1">
        {filtrados.length === 0 ? (
          <p className="text-muted-foreground p-6 text-center text-sm">
            {estado.fase === 'rodando'
              ? filtro === 'falhas'
                ? r.nenhumaFalhaAteAqui
                : r.esperandoPrimeira
              : filtro === 'falhas'
                ? r.nenhumaFalhou
                : r.nenhumaRodou}
          </p>
        ) : (
          <div className="flex flex-col gap-3">
            {grupos.map((grupo) => (
              <section
                key={`${grupo.iteracao}:${grupo.itens[0].indice}`}
                aria-label={variasIteracoes ? r.iteracao(grupo.iteracao + 1) : undefined}
              >
                {variasIteracoes && (
                  <h3 className="text-muted-foreground mb-1 text-[11px] font-medium tracking-wide uppercase">
                    {r.iteracao(grupo.iteracao + 1)}
                  </h3>
                )}
                <ul className="overflow-hidden rounded-lg border">
                  {grupo.itens.map((r) => (
                    <LinhaDoResultado
                      key={r.indice}
                      resultado={r}
                      aberta={abertas.has(r.indice)}
                      onAlternar={alternar}
                      renderTests={renderTests}
                      renderConsole={renderConsole}
                      renderResponse={renderResponse}
                    />
                  ))}
                </ul>
              </section>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}

function BotaoDeFiltro({
  ativo,
  onClick,
  children,
}: {
  ativo: boolean
  onClick: () => void
  children: ReactNode
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={ativo}
      className={cn(
        'flex items-center gap-1.5 rounded px-2 py-1 text-xs transition-colors',
        ativo ? 'bg-background font-medium shadow-xs' : 'text-muted-foreground hover:text-foreground',
      )}
    >
      {children}
    </button>
  )
}

function Contador({ n }: { n: number }) {
  return (
    <span className="bg-muted-foreground/15 rounded px-1 font-mono text-[10px] tabular-nums">{n}</span>
  )
}

interface LinhaProps extends RenderizadoresDaRodada {
  resultado: ResultadoDaRequisicao
  aberta: boolean
  onAlternar: (indice: number) => void
}

/**
 * Uma requisição terminada: o que dá para ler de relance na linha (status,
 * tempo, tamanho, testes) e, aberta, o detalhe. Memoizada: numa rodada longa
 * só a linha nova é desenhada a cada evento.
 */
const LinhaDoResultado = memo(function LinhaDoResultado({
  resultado: r,
  aberta,
  onAlternar,
  renderTests,
  renderConsole,
  renderResponse,
}: LinhaProps) {
  const t = useTextos()
  const aprovados = r.tests.filter((t) => t.passed && !t.skipped).length
  const contados = r.tests.filter((t) => !t.skipped).length
  const pastas = r.item.path ?? []
  const idDetalhe = `rodada-resultado-${r.indice}`

  return (
    <li className={cn('border-b last:border-b-0', r.falhou && 'bg-destructive/5')}>
      <button
        type="button"
        onClick={() => onAlternar(r.indice)}
        aria-expanded={aberta}
        aria-controls={aberta ? idDetalhe : undefined}
        className="hover:bg-accent/50 focus-visible:ring-ring/40 flex w-full items-center gap-2 px-2.5 py-1.5 text-left text-xs outline-none focus-visible:ring-2 focus-visible:ring-inset"
      >
        <ChevronRight
          className={cn('size-3.5 shrink-0 transition-transform', aberta && 'rotate-90')}
        />
        <IconeDoResultado resultado={r} />
        <MethodBadge method={r.response.method || r.item.method} className="w-9" />
        <span className="flex min-w-0 flex-1 items-baseline gap-1.5">
          {pastas.length > 0 && (
            <span className="text-muted-foreground min-w-0 shrink truncate">
              {pastas.join(' / ')} /
            </span>
          )}
          <span className="shrink-0 truncate font-medium">{r.item.name}</span>
        </span>

        {r.skipped ? (
          <span className="text-muted-foreground shrink-0">{t.rodada.linha.pulada}</span>
        ) : (
          <>
            {contados > 0 && (
              <span
                className={cn(
                  'shrink-0 font-mono tabular-nums',
                  aprovados < contados ? 'text-status-error' : 'text-status-ok',
                )}
                title={t.rodada.linha.testesAprovados(aprovados, contados)}
              >
                {aprovados}/{contados}
              </span>
            )}
            <span
              className={cn(
                'w-10 shrink-0 text-right font-mono font-semibold tabular-nums',
                r.response.error ? 'text-status-error' : statusToneClass[statusTone(r.response.status)],
              )}
            >
              {r.response.error ? t.rodada.linha.erro : r.response.status || '—'}
            </span>
            <span className="text-muted-foreground w-16 shrink-0 text-right font-mono tabular-nums">
              {formatarDuracao(r.response.durationMs)}
            </span>
            <span className="text-muted-foreground hidden w-16 shrink-0 text-right font-mono tabular-nums sm:inline">
              {formatarBytes(r.response.size)}
            </span>
          </>
        )}
      </button>

      {r.response.error && (
        <p className="text-destructive px-2.5 pb-1.5 pl-12 text-xs break-words">{r.response.error}</p>
      )}

      {aberta && (
        <div id={idDetalhe} className="flex flex-col gap-3 border-t px-3 py-2.5">
          <DetalheDoResultado
            resultado={r}
            renderTests={renderTests}
            renderConsole={renderConsole}
            renderResponse={renderResponse}
          />
        </div>
      )}
    </li>
  )
})

function IconeDoResultado({ resultado }: { resultado: ResultadoDaRequisicao }) {
  const t = useTextos()
  if (resultado.skipped) {
    return (
      <CircleDashed
        aria-label={t.rodada.linha.iconePulada}
        className="text-muted-foreground size-3.5 shrink-0"
      />
    )
  }
  if (resultado.falhou) {
    return (
      <CircleAlert
        aria-label={t.rodada.linha.iconeComFalha}
        className="text-destructive size-3.5 shrink-0"
      />
    )
  }
  return (
    <CheckCircle2
      aria-label={t.rodada.linha.iconeSemFalha}
      className="size-3.5 shrink-0 text-emerald-600 dark:text-emerald-500"
    />
  )
}

/** O que uma linha aberta mostra: enviado, erros de script, testes, console (quando há) e resposta. */
function DetalheDoResultado({
  resultado: r,
  renderTests,
  renderConsole,
  renderResponse,
}: { resultado: ResultadoDaRequisicao } & RenderizadoresDaRodada) {
  const t = useTextos()
  const l = t.rodada.linha
  const script = r.script
  const avisos = script?.warnings ?? []

  return (
    <>
      <p className="text-muted-foreground font-mono text-[11px] break-all">
        {r.response.method} {r.response.url}
        {r.response.statusText && !r.response.error && (
          <span className="ml-2">
            → {r.response.status} {r.response.statusText}
          </span>
        )}
      </p>

      {r.next?.set && (
        <p className="text-muted-foreground text-xs">
          {r.next.target === null ? l.encerrouIteracao : l.seguirPara(r.next.target)}
        </p>
      )}

      {!renderTests && (script?.preRequestError || script?.testError) && (
        <div className="flex flex-col gap-1">
          {script.preRequestError && (
            <ErroDeScript rotulo={l.erroNoPreScript} mensagem={script.preRequestError} />
          )}
          {script.testError && <ErroDeScript rotulo={l.erroNoScriptDeTeste} mensagem={script.testError} />}
        </div>
      )}

      {!renderTests && avisos.length > 0 && (
        <ul className="text-status-warn flex list-disc flex-col gap-0.5 pl-4 text-xs">
          {avisos.map((aviso, i) => (
            <li key={i}>{aviso}</li>
          ))}
        </ul>
      )}

      <Secao titulo={t.comum.termos.testes} quantidade={r.tests.length}>
        {renderTests ? (
          renderTests(r.tests, script)
        ) : r.tests.length === 0 ? (
          <Vazio>{l.nenhumTeste}</Vazio>
        ) : (
          <TestesSimples tests={r.tests} />
        )}
      </Secao>

      {r.console.length > 0 && (
        <Secao titulo={t.comum.termos.console} quantidade={r.console.length}>
          {renderConsole ? renderConsole(r.console) : <ConsoleSimples entries={r.console} />}
        </Secao>
      )}

      {/* Falhou no envio: não houve resposta, e o erro já está na linha. */}
      {(r.full || !r.response.error) && (
        <Secao titulo={t.comum.termos.resposta}>
          {r.full ? (
            renderResponse ? (
              renderResponse(r.full)
            ) : (
              <div className="h-80 overflow-hidden rounded-md border">
                <ResponseView response={r.full} ocultar={['cookies']} />
              </div>
            )
          ) : (
            <Vazio>{r.skipped ? l.naoEnviada : l.naoGuardada}</Vazio>
          )}
        </Secao>
      )}
    </>
  )
}

function Secao({
  titulo,
  quantidade,
  children,
}: {
  titulo: string
  quantidade?: number
  children: ReactNode
}) {
  return (
    <section className="flex flex-col gap-1.5">
      <h4 className="text-muted-foreground flex items-center gap-1.5 text-[11px] font-medium tracking-wide uppercase">
        {titulo}
        {quantidade !== undefined && quantidade > 0 && <Contador n={quantidade} />}
      </h4>
      {children}
    </section>
  )
}

function Vazio({ children }: { children: ReactNode }) {
  return <p className="text-muted-foreground text-xs">{children}</p>
}

/** `rotulo` é a frase inteira que antecede a mensagem ("Erro no script de pós-resposta: "). */
function ErroDeScript({ rotulo, mensagem }: { rotulo: string; mensagem: string }) {
  return (
    <p className="bg-destructive/10 text-destructive rounded-md px-2.5 py-1.5 font-mono text-xs break-words whitespace-pre-wrap">
      <span className="font-sans font-medium">{rotulo}</span>
      {mensagem}
    </p>
  )
}

/** A lista de testes padrão, para quando quem monta não passa a sua. */
function TestesSimples({ tests }: { tests: TestResult[] }) {
  const t = useTextos()
  const l = t.rodada.linha
  return (
    <ul className="flex flex-col gap-1 text-xs">
      {tests.map((teste, i) => (
        <li key={i} className="flex items-start gap-2">
          {teste.skipped ? (
            <CircleDashed
              aria-label={l.testePulado}
              className="text-muted-foreground mt-px size-3.5 shrink-0"
            />
          ) : teste.passed ? (
            <CheckCircle2
              aria-label={l.testeAprovado}
              className="mt-px size-3.5 shrink-0 text-emerald-600 dark:text-emerald-500"
            />
          ) : (
            <CircleAlert aria-label={l.testeReprovado} className="text-destructive mt-px size-3.5 shrink-0" />
          )}
          <div className="min-w-0">
            <span className={cn(teste.skipped && 'text-muted-foreground')}>{teste.name}</span>
            {teste.error && (
              <p className="text-destructive font-mono break-words whitespace-pre-wrap">{teste.error}</p>
            )}
          </div>
        </li>
      ))}
    </ul>
  )
}

const COR_DO_NIVEL: Record<ConsoleEntry['level'], string> = {
  log: '',
  debug: 'text-muted-foreground',
  info: 'text-sky-700 dark:text-sky-400',
  warn: 'text-status-warn',
  error: 'text-status-error',
}

/** O console padrão: uma linha por entrada, com o nível e a fase. */
function ConsoleSimples({ entries }: { entries: ConsoleEntry[] }) {
  const t = useTextos()
  return (
    <ol className="bg-muted/30 flex max-h-64 flex-col overflow-y-auto rounded-md border font-mono text-[11px]">
      {entries.map((e, i) => (
        <li key={i} className="flex gap-2 border-b px-2 py-1 last:border-b-0">
          <span className="text-muted-foreground w-10 shrink-0">{e.level}</span>
          <span className={cn('min-w-0 flex-1 break-words whitespace-pre-wrap', COR_DO_NIVEL[e.level])}>
            {e.message}
          </span>
          {e.phase && (
            <span className="text-muted-foreground shrink-0">
              {e.phase === 'prerequest' ? t.rodada.linha.fasePre : t.rodada.linha.faseTeste}
            </span>
          )}
        </li>
      ))}
    </ol>
  )
}
