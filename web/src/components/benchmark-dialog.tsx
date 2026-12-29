import { useEffect, useMemo, useRef, useState } from 'react'
import { AlertTriangle, Check, Copy, Download, Gauge, Loader2, Play, Square } from 'lucide-react'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { formatarBytes, formatarDuracao, formatarNumero, useTextos, type Textos } from '@/i18n'
import { ApiError } from '@/lib/api'
import {
  corpoDoBenchmark,
  formatarRelatorioBenchmark,
  LIMITES_BENCHMARK,
  PRESETS_BENCHMARK,
  problemaDoBenchmark,
  runBenchmark,
  type BenchmarkPresetId,
  type ProblemaBenchmark,
} from '@/lib/api-benchmark'
import { nomeSeguro } from '@/lib/api-portable'
import type {
  BenchmarkConfig,
  BenchmarkMode,
  BenchmarkSnapshot,
  BenchmarkTarget,
} from '@/lib/benchmark-types'
import type { Environment, RequestModel } from '@/lib/types'
import { cn } from '@/lib/utils'

interface BenchmarkDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  name: string
  requestId?: string | null
  draft?: RequestModel | null
  environments: Pick<Environment, 'id' | 'name'>[]
  environmentId: string | null
}

type Fase = 'ocioso' | 'executando' | 'concluido' | 'interrompido'

const SEM_AMBIENTE = '__nenhum__'

const CONFIG_INICIAL: BenchmarkConfig = { ...PRESETS_BENCHMARK[1].config }

function rotuloDoPreset(id: BenchmarkPresetId, l: Textos['requisicao']['benchmark']): string {
  switch (id) {
    case 'leve':
      return l.presetLeve
    case 'padrao':
      return l.presetPadrao
    case 'pico':
      return l.presetPico
    case 'sustentado':
      return l.presetSustentado
  }
}

function mensagemDeProblema(p: ProblemaBenchmark, l: Textos['requisicao']['benchmark']): string {
  switch (p.tipo) {
    case 'semUrl':
      return l.erroSemUrl
    case 'webSocket':
      return l.erroWebSocket
    case 'requests':
      return l.erroFaixaRequisicoes(p.min, p.max)
    case 'durationSeconds':
      return l.erroFaixaDuracao(p.min, p.max)
    case 'concurrency':
      return l.erroFaixaConcorrencia(p.min, p.max)
    case 'warmup':
      return l.erroFaixaAquecimento(p.min, p.max)
  }
}

function corDoStatus(codigo: string): string {
  if (codigo.startsWith('2')) return 'bg-emerald-500'
  if (codigo.startsWith('3')) return 'bg-sky-500'
  if (codigo.startsWith('4')) return 'bg-amber-500'
  if (codigo.startsWith('5')) return 'bg-rose-500'
  return 'bg-muted-foreground'
}

function badgeDoStatus(codigo: string): string {
  if (codigo.startsWith('2')) return 'border-emerald-500/40 text-emerald-600 dark:text-emerald-400'
  if (codigo.startsWith('3')) return 'border-sky-500/40 text-sky-600 dark:text-sky-400'
  if (codigo.startsWith('4')) return 'border-amber-500/40 text-amber-600 dark:text-amber-400'
  if (codigo.startsWith('5')) return 'border-rose-500/40 text-rose-600 dark:text-rose-400'
  return ''
}

function lerInteiro(raw: string): number {
  const n = Number.parseInt(raw, 10)
  return Number.isNaN(n) ? 0 : n
}

/**
 * Diálogo de mini benchmark / teste de carga rápido para uma requisição HTTP,
 * GraphQL ou gRPC unária, com transmissão SSE em tempo real.
 */
export function BenchmarkDialog({
  open,
  onOpenChange,
  name,
  requestId,
  draft,
  environments,
  environmentId,
}: BenchmarkDialogProps) {
  const t = useTextos()
  const l = t.requisicao.benchmark

  const [config, setConfig] = useState<BenchmarkConfig>(CONFIG_INICIAL)
  const [envEscolhido, setEnvEscolhido] = useState<string>(environmentId ?? SEM_AMBIENTE)
  const [fase, setFase] = useState<Fase>('ocioso')
  const [alvo, setAlvo] = useState<BenchmarkTarget | null>(null)
  const [configUsada, setConfigUsada] = useState<BenchmarkConfig | null>(null)
  const [snapshot, setSnapshot] = useState<BenchmarkSnapshot | null>(null)
  const [erro, setErro] = useState<string | null>(null)
  const [copiado, setCopiado] = useState(false)
  const controle = useRef<AbortController | null>(null)

  const chave = `${open}:${requestId ?? ''}`
  const [chaveAnterior, setChaveAnterior] = useState(chave)
  if (chave !== chaveAnterior) {
    setChaveAnterior(chave)
    if (open && fase !== 'executando') {
      setEnvEscolhido(environmentId ?? SEM_AMBIENTE)
      setErro(null)
    }
  }

  useEffect(() => () => controle.current?.abort(), [])

  const executando = fase === 'executando'
  const aquecendo =
    executando &&
    snapshot !== null &&
    snapshot.warmupTarget > 0 &&
    snapshot.warmupCompleted < snapshot.warmupTarget &&
    snapshot.completed === 0

  const problema = useMemo(
    () => problemaDoBenchmark(config, draft?.url ?? ''),
    [config, draft?.url],
  )

  const cfgResultado = configUsada ?? config
  const taxaSucesso = useMemo(() => {
    if (!snapshot || snapshot.completed === 0) return 0
    return (snapshot.succeeded / snapshot.completed) * 100
  }, [snapshot])

  const percentualProgresso = useMemo(() => {
    if (!snapshot) return 0
    if (aquecendo) {
      return snapshot.warmupTarget > 0
        ? Math.min(100, (snapshot.warmupCompleted / snapshot.warmupTarget) * 100)
        : 0
    }
    if (cfgResultado.mode === 'duration') {
      const alvoMs = snapshot.durationTargetMs || cfgResultado.durationSeconds * 1000
      return alvoMs > 0 ? Math.min(100, (snapshot.elapsedMs / alvoMs) * 100) : 0
    }
    const alvoReq = snapshot.target || cfgResultado.requests
    return alvoReq > 0 ? Math.min(100, (snapshot.completed / alvoReq) * 100) : 0
  }, [snapshot, aquecendo, cfgResultado])

  const statusOrdenados = useMemo(() => {
    if (!snapshot) return []
    return Object.entries(snapshot.statusCodes).sort(([a], [b]) => a.localeCompare(b))
  }, [snapshot])

  const maxHistCount = useMemo(() => {
    if (!snapshot || snapshot.histogram.length === 0) return 0
    return Math.max(...snapshot.histogram.map((b) => b.count), 1)
  }, [snapshot])

  const maxTimelineCount = useMemo(() => {
    if (!snapshot || snapshot.timeline.length === 0) return 0
    return Math.max(...snapshot.timeline.map((p) => p.count), 1)
  }, [snapshot])

  const fecharOuMudar = (aberto: boolean) => {
    if (!aberto) {
      controle.current?.abort()
      controle.current = null
    }
    onOpenChange(aberto)
  }

  const iniciar = async () => {
    if (problema) {
      setErro(mensagemDeProblema(problema, l))
      return
    }
    controle.current?.abort()
    const abort = new AbortController()
    controle.current = abort

    setErro(null)
    setSnapshot(null)
    setAlvo(null)
    setConfigUsada(config)
    setFase('executando')

    const payload = corpoDoBenchmark(
      { requestId, draft },
      config,
      envEscolhido === SEM_AMBIENTE ? null : envEscolhido,
    )

    try {
      const fim = await runBenchmark(payload, {
        signal: abort.signal,
        onEvent: (ev) => {
          if (ev.type === 'start') {
            setAlvo(ev.target)
            setConfigUsada(ev.config)
            return
          }
          if (ev.type === 'progress') {
            setSnapshot(ev.snapshot)
            return
          }
          if (ev.type === 'done') {
            setAlvo(ev.target)
            setConfigUsada(ev.config)
            setSnapshot(ev.snapshot)
            setFase(ev.aborted ? 'interrompido' : 'concluido')
          }
        },
      })
      if (abort.signal.aborted || fim === 'parada') {
        setFase('interrompido')
      } else if (fim === 'cortada') {
        setFase('interrompido')
        setErro(l.cortada)
      }
    } catch (err) {
      if (abort.signal.aborted) {
        setFase('interrompido')
        return
      }
      setFase('ocioso')
      setErro(err instanceof ApiError && err.message ? err.message : l.falha)
    } finally {
      if (controle.current === abort) {
        controle.current = null
      }
    }
  }

  const parar = () => {
    controle.current?.abort()
  }

  const copiarResumo = async () => {
    if (!snapshot || !alvo) return
    try {
      await navigator.clipboard.writeText(formatarRelatorioBenchmark(alvo, cfgResultado, snapshot))
      setCopiado(true)
      toast.success(l.resumoCopiado)
      setTimeout(() => setCopiado(false), 1500)
    } catch {
      toast.error(l.erroAoCopiar)
    }
  }

  const exportarJson = () => {
    if (!snapshot || !alvo) return
    const dados = JSON.stringify(
      {
        target: alvo,
        config: cfgResultado,
        snapshot,
        exportedAt: new Date().toISOString(),
      },
      null,
      2,
    )
    const blob = new Blob([dados], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${nomeSeguro(name, 'benchmark')}-benchmark.json`
    a.click()
    URL.revokeObjectURL(url)
  }

  const atualizarConfig = (patch: Partial<BenchmarkConfig>) => {
    setConfig((atual) => ({ ...atual, ...patch }))
    setErro(null)
  }

  const textoProgresso = (() => {
    if (!snapshot) return ''
    if (aquecendo) return l.progressoAquecimento(snapshot.warmupCompleted, snapshot.warmupTarget)
    if (cfgResultado.mode === 'duration') {
      return l.progressoDuracao((snapshot.elapsedMs / 1000).toFixed(1), cfgResultado.durationSeconds)
    }
    return l.progressoRequisicoes(snapshot.completed, snapshot.target || cfgResultado.requests)
  })()

  return (
    <Dialog open={open} onOpenChange={fecharOuMudar}>
      <DialogContent className="flex max-h-[90vh] flex-col gap-4 overflow-hidden sm:max-w-3xl">
        <DialogHeader className="gap-1">
          <div className="flex flex-wrap items-center gap-2 pr-6">
            <Gauge className="text-primary size-4 shrink-0" aria-hidden />
            <DialogTitle className="text-base">{l.titulo}</DialogTitle>
            {fase === 'executando' && (
              <Badge variant="secondary" className="gap-1 text-[10px]">
                <Loader2 className="size-3 animate-spin" aria-hidden />
                {aquecendo ? l.estadoAquecendo : l.estadoExecutando}
              </Badge>
            )}
            {fase === 'concluido' && (
              <Badge variant="default" className="text-[10px]">
                {l.estadoConcluido}
              </Badge>
            )}
            {fase === 'interrompido' && (
              <Badge variant="outline" className="border-amber-500/40 text-[10px] text-amber-500">
                {l.estadoInterrompido}
              </Badge>
            )}
          </div>
          <DialogDescription className="truncate font-mono text-xs">
            {alvo
              ? `${alvo.method} ${alvo.url}`
              : `${draft?.method ?? ''} ${draft?.url ?? ''}`.trim() || l.descricao}
          </DialogDescription>
        </DialogHeader>

        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto pr-1">
          <div className="bg-card/40 flex flex-col gap-3 rounded-lg border p-3.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-muted-foreground text-xs font-medium">{l.presets}</span>
              <div className="flex flex-wrap items-center gap-1.5">
                {PRESETS_BENCHMARK.map((preset) => {
                  const ativo =
                    config.mode === preset.config.mode &&
                    config.concurrency === preset.config.concurrency &&
                    config.warmup === preset.config.warmup &&
                    (config.mode === 'duration'
                      ? config.durationSeconds === preset.config.durationSeconds
                      : config.requests === preset.config.requests)
                  return (
                    <Button
                      key={preset.id}
                      type="button"
                      size="xs"
                      variant={ativo ? 'default' : 'outline'}
                      disabled={executando}
                      onClick={() => atualizarConfig(preset.config)}
                    >
                      {rotuloDoPreset(preset.id, l)}
                    </Button>
                  )
                })}
              </div>
            </div>

            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
              <div className="grid gap-1.5">
                <Label htmlFor="bench-mode" className="text-xs">
                  {l.modo}
                </Label>
                <Select
                  value={config.mode}
                  disabled={executando}
                  onValueChange={(v) => atualizarConfig({ mode: v as BenchmarkMode })}
                >
                  <SelectTrigger id="bench-mode" className="h-8 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="requests">{l.modoRequisicoes}</SelectItem>
                    <SelectItem value="duration">{l.modoDuracao}</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              {config.mode === 'requests' ? (
                <div className="grid gap-1.5">
                  <Label htmlFor="bench-requests" className="text-xs">
                    {l.requisicoes}
                  </Label>
                  <Input
                    id="bench-requests"
                    type="number"
                    min={1}
                    max={LIMITES_BENCHMARK.maxRequests}
                    disabled={executando}
                    value={config.requests}
                    onChange={(e) => atualizarConfig({ requests: lerInteiro(e.target.value) })}
                    className="h-8 font-mono text-xs"
                  />
                </div>
              ) : (
                <div className="grid gap-1.5">
                  <Label htmlFor="bench-duration" className="text-xs">
                    {l.duracaoSegundos}
                  </Label>
                  <Input
                    id="bench-duration"
                    type="number"
                    min={1}
                    max={LIMITES_BENCHMARK.maxDurationSeconds}
                    disabled={executando}
                    value={config.durationSeconds}
                    onChange={(e) => atualizarConfig({ durationSeconds: lerInteiro(e.target.value) })}
                    className="h-8 font-mono text-xs"
                  />
                </div>
              )}

              <div className="grid gap-1.5">
                <Label htmlFor="bench-concurrency" className="text-xs">
                  {l.concorrencia}
                </Label>
                <Input
                  id="bench-concurrency"
                  type="number"
                  min={1}
                  max={LIMITES_BENCHMARK.maxConcurrency}
                  disabled={executando}
                  value={config.concurrency}
                  onChange={(e) => atualizarConfig({ concurrency: lerInteiro(e.target.value) })}
                  className="h-8 font-mono text-xs"
                />
              </div>

              <div className="grid gap-1.5">
                <Label htmlFor="bench-warmup" className="text-xs">
                  {l.aquecimento}
                </Label>
                <Input
                  id="bench-warmup"
                  type="number"
                  min={0}
                  max={LIMITES_BENCHMARK.maxWarmup}
                  disabled={executando}
                  value={config.warmup}
                  onChange={(e) => atualizarConfig({ warmup: lerInteiro(e.target.value) })}
                  className="h-8 font-mono text-xs"
                />
              </div>

              <div className="grid gap-1.5">
                <Label htmlFor="bench-env" className="text-xs">
                  {l.ambiente}
                </Label>
                <Select
                  value={envEscolhido}
                  disabled={executando}
                  onValueChange={setEnvEscolhido}
                >
                  <SelectTrigger id="bench-env" className="h-8 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={SEM_AMBIENTE}>{l.semAmbiente}</SelectItem>
                    {environments.map((env) => (
                      <SelectItem key={env.id} value={env.id}>
                        {env.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-2.5">
              <p className="text-muted-foreground text-[11px]">{l.avisoSemScripts}</p>
              <div className="flex items-center gap-2">
                {executando ? (
                  <Button type="button" size="sm" variant="destructive" onClick={parar}>
                    <Square className="size-3.5" aria-hidden />
                    {l.parar}
                  </Button>
                ) : (
                  <Button
                    type="button"
                    size="sm"
                    disabled={problema !== null}
                    onClick={() => void iniciar()}
                  >
                    <Play className="size-3.5" aria-hidden />
                    {l.iniciar}
                  </Button>
                )}
              </div>
            </div>
          </div>

          {erro && (
            <div
              role="alert"
              className="border-destructive/40 bg-destructive/10 text-destructive flex items-start gap-2 rounded-md border px-3 py-2 text-xs"
            >
              <AlertTriangle className="mt-0.5 size-3.5 shrink-0" aria-hidden />
              <span>{erro}</span>
            </div>
          )}

          {problema && !erro && !executando && (
            <p className="text-muted-foreground text-xs">{mensagemDeProblema(problema, l)}</p>
          )}

          {snapshot && (executando || fase === 'concluido' || fase === 'interrompido') && (
            <div className="grid gap-1.5">
              <div className="flex items-center justify-between text-xs tabular-nums">
                <span className="text-muted-foreground">{textoProgresso}</span>
                <span className="font-mono font-medium">
                  {formatarNumero(percentualProgresso, { maximumFractionDigits: 0 })}%
                </span>
              </div>
              <div className="bg-muted h-2 overflow-hidden rounded-full">
                <div
                  className={cn(
                    'h-full rounded-full transition-[width] duration-150',
                    aquecendo ? 'bg-amber-500' : 'bg-primary',
                  )}
                  style={{ width: `${percentualProgresso}%` }}
                />
              </div>
            </div>
          )}

          {!snapshot && !executando && !erro && (
            <p className="text-muted-foreground py-6 text-center text-xs">{l.vazio}</p>
          )}

          {snapshot && snapshot.completed > 0 && (
            <div className="flex flex-col gap-4">
              <div className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
                <KpiCard
                  rotulo={l.kpiRps}
                  valor={formatarNumero(snapshot.rps, { maximumFractionDigits: 1 })}
                  detalhe={l.kpiThroughput(formatarBytes(snapshot.bytesPerSec))}
                />
                <KpiCard
                  rotulo={l.kpiSucesso}
                  valor={`${formatarNumero(taxaSucesso, { maximumFractionDigits: 1 })}%`}
                  detalhe={l.kpiSucessoDetalhe(snapshot.succeeded, snapshot.failed)}
                  destaque={snapshot.failed > 0 ? 'warn' : 'ok'}
                />
                <KpiCard
                  rotulo={l.kpiMediana}
                  valor={formatarDuracao(snapshot.latency.p50Ms)}
                  detalhe={l.kpiMediaDetalhe(formatarDuracao(snapshot.latency.avgMs))}
                />
                <KpiCard
                  rotulo={l.kpiP95}
                  valor={formatarDuracao(snapshot.latency.p95Ms)}
                  detalhe={l.kpiP99Detalhe(formatarDuracao(snapshot.latency.p99Ms))}
                />
              </div>

              <div className="bg-card/40 flex flex-col gap-2 rounded-lg border p-3.5">
                <h3 className="text-xs font-medium">{l.latenciaTitulo}</h3>
                <div className="grid grid-cols-4 gap-2 sm:grid-cols-8">
                  {[
                    [l.latenciaMin, snapshot.latency.minMs],
                    [l.latenciaMedia, snapshot.latency.avgMs],
                    ['p50', snapshot.latency.p50Ms],
                    ['p75', snapshot.latency.p75Ms],
                    ['p90', snapshot.latency.p90Ms],
                    ['p95', snapshot.latency.p95Ms],
                    ['p99', snapshot.latency.p99Ms],
                    [l.latenciaMax, snapshot.latency.maxMs],
                  ].map(([rotulo, ms]) => (
                    <div key={rotulo as string} className="bg-background/50 rounded-md border px-2 py-1.5 text-center">
                      <div className="text-muted-foreground text-[10px]">{rotulo}</div>
                      <div className="mt-0.5 font-mono text-xs font-medium tabular-nums">
                        {formatarDuracao(ms as number)}
                      </div>
                    </div>
                  ))}
                </div>
              </div>

              <div className="grid gap-3 lg:grid-cols-2">
                {snapshot.histogram.length > 0 && (
                  <div className="bg-card/40 flex flex-col gap-2 rounded-lg border p-3.5">
                    <h3 className="text-xs font-medium">{l.histogramaTitulo}</h3>
                    <div className="flex flex-col gap-1.5">
                      {snapshot.histogram.map((bucket, idx) => {
                        const largura = (bucket.count / maxHistCount) * 100
                        return (
                          <div key={idx} className="flex items-center gap-2 text-[11px] tabular-nums">
                            <span className="text-muted-foreground w-24 shrink-0 truncate font-mono">
                              {formatarDuracao(bucket.fromMs)}–{formatarDuracao(bucket.toMs)}
                            </span>
                            <div className="bg-muted h-2.5 flex-1 overflow-hidden rounded-sm">
                              <div
                                className="bg-primary/80 h-full rounded-sm"
                                style={{ width: `${largura}%` }}
                              />
                            </div>
                            <span className="w-10 shrink-0 text-right font-mono">{bucket.count}</span>
                          </div>
                        )
                      })}
                    </div>
                  </div>
                )}

                <div className="bg-card/40 flex flex-col gap-3 rounded-lg border p-3.5">
                  <div className="flex flex-col gap-2">
                    <h3 className="text-xs font-medium">{l.statusTitulo}</h3>
                    <div className="flex flex-col gap-1.5">
                      {statusOrdenados.map(([codigo, count]) => {
                        const pct = (count / snapshot.completed) * 100
                        return (
                          <div key={codigo} className="flex items-center gap-2 text-[11px] tabular-nums">
                            <Badge
                              variant="outline"
                              className={cn('w-12 justify-center font-mono text-[10px]', badgeDoStatus(codigo))}
                            >
                              {codigo}
                            </Badge>
                            <div className="bg-muted h-2.5 flex-1 overflow-hidden rounded-sm">
                              <div
                                className={cn('h-full rounded-sm', corDoStatus(codigo))}
                                style={{ width: `${pct}%` }}
                              />
                            </div>
                            <span className="w-20 shrink-0 text-right font-mono">
                              {count} ({formatarNumero(pct, { maximumFractionDigits: 0 })}%)
                            </span>
                          </div>
                        )
                      })}
                    </div>
                  </div>

                  {snapshot.topErrors.length > 0 && (
                    <div className="flex flex-col gap-1.5 border-t pt-2.5">
                      <h4 className="text-destructive text-xs font-medium">{l.errosTitulo}</h4>
                      <ul className="flex flex-col gap-1">
                        {snapshot.topErrors.map((e) => (
                          <li
                            key={e.message}
                            className="bg-destructive/5 flex items-start gap-2 rounded px-2 py-1 text-[11px]"
                          >
                            <span className="text-destructive shrink-0 font-mono font-medium tabular-nums">
                              {e.count}×
                            </span>
                            <span className="min-w-0 break-all font-mono">{e.message}</span>
                          </li>
                        ))}
                      </ul>
                    </div>
                  )}
                </div>
              </div>

              {snapshot.timeline.length >= 2 && (
                <div className="bg-card/40 flex flex-col gap-2 rounded-lg border p-3.5">
                  <h3 className="text-xs font-medium">{l.timelineTitulo}</h3>
                  <div className="flex h-24 items-end gap-1 overflow-x-auto pb-1">
                    {snapshot.timeline.map((p) => {
                      const altura = Math.max(8, (p.count / maxTimelineCount) * 100)
                      const dica = l.timelinePontoDica(
                        p.second,
                        p.count,
                        p.errors,
                        formatarDuracao(p.avgMs),
                        formatarDuracao(p.p95Ms),
                      )
                      return (
                        <div
                          key={p.second}
                          className="flex min-w-5 flex-1 flex-col items-center gap-1"
                          title={dica}
                        >
                          <div className="flex h-16 w-full items-end justify-center">
                            <div
                              className={cn(
                                'w-full max-w-6 rounded-t-sm',
                                p.errors > 0 ? 'bg-amber-500/80' : 'bg-primary/80',
                              )}
                              style={{ height: `${altura}%` }}
                            />
                          </div>
                          <span className="text-muted-foreground font-mono text-[10px] tabular-nums">
                            {l.timelineSegundo(p.second)}
                          </span>
                        </div>
                      )
                    })}
                  </div>
                </div>
              )}
            </div>
          )}

          {snapshot && snapshot.completed === 0 && !executando && (
            <p className="text-muted-foreground py-4 text-center text-xs">{l.semAmostras}</p>
          )}
        </div>

        {snapshot && alvo && snapshot.completed > 0 && (
          <div className="flex flex-wrap items-center justify-end gap-2 border-t pt-3">
            <Button type="button" size="sm" variant="outline" onClick={() => void copiarResumo()}>
              {copiado ? (
                <Check className="size-3.5 text-emerald-500" aria-hidden />
              ) : (
                <Copy className="size-3.5" aria-hidden />
              )}
              {l.copiarResumo}
            </Button>
            <Button type="button" size="sm" variant="outline" onClick={exportarJson}>
              <Download className="size-3.5" aria-hidden />
              {l.exportarJson}
            </Button>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}

function KpiCard({
  rotulo,
  valor,
  detalhe,
  destaque,
}: {
  rotulo: string
  valor: string
  detalhe: string
  destaque?: 'ok' | 'warn'
}) {
  return (
    <div className="bg-card/40 flex flex-col gap-0.5 rounded-lg border p-3">
      <span className="text-muted-foreground text-[11px]">{rotulo}</span>
      <span
        className={cn(
          'font-mono text-lg font-semibold tabular-nums',
          destaque === 'ok' && 'text-emerald-600 dark:text-emerald-400',
          destaque === 'warn' && 'text-amber-600 dark:text-amber-400',
        )}
      >
        {valor}
      </span>
      <span className="text-muted-foreground truncate text-[11px] tabular-nums">{detalhe}</span>
    </div>
  )
}
