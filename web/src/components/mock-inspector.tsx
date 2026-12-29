import { useEffect, useMemo, useRef, useState } from 'react'
import { Activity, ChevronDown, ChevronRight, ExternalLink, Plus, Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import { MethodBadge } from '@/components/method-badge'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { useWorkspace } from '@/hooks/use-workspace'
import { useTextos } from '@/i18n'
import { acompanharTrafegoMock, limparTrafegoMock } from '@/lib/api-mock-events'
import { formatDuration, statusTone, statusToneClass } from '@/lib/format'
import {
  entradaParaMockDraft,
  entradaParaRequisicaoDraft,
  filtrarTrafegoMock,
} from '@/lib/mock-inspecao'
import type { MockTrafficEntry, MockTrafficOutcome } from '@/lib/types'
import { cn } from '@/lib/utils'

const MAX_ENTRADAS_UI = 200

/**
 * Inspetor ao vivo do servidor mock de uma coleção: consome o stream SSE,
 * permite filtrar chamadas, inspecionar headers/corpos e criar mocks ou abrir
 * requisições diretamente a partir do tráfego capturado.
 */
export function MockInspector({
  collectionId,
  mockUrl,
  className,
  ocultarCabecalho = false,
  onAcao,
}: {
  collectionId: string
  mockUrl?: string
  className?: string
  ocultarCabecalho?: boolean
  onAcao?: () => void
}) {
  const ws = useWorkspace()
  const t = useTextos()
  const ins = t.fluxos.servidorMock.inspetor
  const [entradas, setEntradas] = useState<MockTrafficEntry[]>([])
  const [busca, setBusca] = useState('')
  const [filtro, setFiltro] = useState<MockTrafficOutcome | 'all'>('all')
  const [aberta, setAberta] = useState<number | null>(null)
  const [limpando, setLimpando] = useState(false)
  const ultimoSeq = useRef(0)

  useEffect(() => {
    setEntradas([])
    setAberta(null)
    ultimoSeq.current = 0
    if (!collectionId) return

    const ctrl = new AbortController()
    let ativo = true
    let timer: ReturnType<typeof setTimeout> | undefined

    const conectar = async () => {
      while (ativo && !ctrl.signal.aborted) {
        try {
          await acompanharTrafegoMock(
            collectionId,
            ultimoSeq.current,
            (ev) => {
              if (!ativo) return
              if (ev.event === 'cleared' || ev.event === 'reset') {
                setEntradas([])
                setAberta(null)
                if (ev.event === 'reset') ultimoSeq.current = 0
                return
              }
              if (ev.event === 'entry') {
                const nova = ev.data
                ultimoSeq.current = Math.max(ultimoSeq.current, nova.seq)
                setEntradas((atual) => {
                  if (atual.some((x) => x.seq === nova.seq)) return atual
                  return [nova, ...atual].slice(0, MAX_ENTRADAS_UI)
                })
              }
            },
            ctrl.signal,
          )
        } catch {
          // A reconexão com backoff curto mantém o inspetor vivo quando o servidor reinicia.
        }
        if (!ativo || ctrl.signal.aborted) break
        await new Promise<void>((resolve) => {
          timer = setTimeout(resolve, 1500)
        })
      }
    }

    void conectar()
    return () => {
      ativo = false
      if (timer) clearTimeout(timer)
      ctrl.abort()
    }
  }, [collectionId])

  const visiveis = useMemo(
    () => filtrarTrafegoMock(entradas, busca, filtro),
    [entradas, busca, filtro],
  )

  const limpar = async () => {
    setLimpando(true)
    try {
      await limparTrafegoMock(collectionId)
      setEntradas([])
      setAberta(null)
    } catch {
      toast.error(ins.erroLimpar)
    } finally {
      setLimpando(false)
    }
  }

  const criarMock = (entry: MockTrafficEntry) => {
    ws.openNewMock(entradaParaMockDraft(collectionId, entry))
    onAcao?.()
  }

  const abrirComoRequisicao = (entry: MockTrafficEntry) => {
    const base = mockUrl || ws.mockServer?.url || `http://127.0.0.1:${ws.mockServer?.port ?? 8081}`
    ws.openDraft(entradaParaRequisicaoDraft(entry, base), null, collectionId)
    onAcao?.()
  }

  return (
    <section className={cn('flex flex-col gap-2', className)}>
      {!ocultarCabecalho && (
        <>
          <div className="flex flex-wrap items-center gap-2">
            <div className="flex items-center gap-1.5">
              <Activity className="text-muted-foreground size-4" aria-hidden />
              <h3 className="text-sm font-semibold">{ins.titulo}</h3>
              {entradas.length > 0 && (
                <Badge variant="outline" className="font-mono text-[10px] font-normal tabular-nums">
                  {entradas.length}
                </Badge>
              )}
            </div>
            <Button
              variant="ghost"
              size="xs"
              className="ml-auto"
              disabled={limpando || entradas.length === 0}
              onClick={() => void limpar()}
            >
              <Trash2 /> {ins.limpar}
            </Button>
          </div>
          <p className="text-muted-foreground text-xs">{ins.dica}</p>
        </>
      )}

      <div className="flex flex-wrap items-center gap-2">
        <Input
          value={busca}
          onChange={(e) => setBusca(e.target.value)}
          placeholder={ins.buscar}
          aria-label={ins.buscar}
          className="h-8 min-w-40 flex-1 text-xs"
        />
        <Select value={filtro} onValueChange={(v) => setFiltro(v as MockTrafficOutcome | 'all')}>
          <SelectTrigger size="sm" className="w-32 text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{ins.todos}</SelectItem>
            <SelectItem value="mock">{ins.resultados.mock}</SelectItem>
            <SelectItem value="code">{ins.resultados.code}</SelectItem>
            <SelectItem value="service">{ins.resultados.service}</SelectItem>
            <SelectItem value="proxied">{ins.resultados.proxied}</SelectItem>
            <SelectItem value="not_found">{ins.resultados.not_found}</SelectItem>
            <SelectItem value="error">{ins.resultados.error}</SelectItem>
          </SelectContent>
        </Select>
        {ocultarCabecalho && (
          <div className="flex shrink-0 items-center gap-1.5">
            {entradas.length > 0 && (
              <Badge variant="outline" className="font-mono text-[10px] font-normal tabular-nums">
                {entradas.length}
              </Badge>
            )}
            <Button
              variant="ghost"
              size="xs"
              disabled={limpando || entradas.length === 0}
              onClick={() => void limpar()}
            >
              <Trash2 /> {ins.limpar}
            </Button>
          </div>
        )}
      </div>

      {entradas.length === 0 ? (
        <p className="text-muted-foreground rounded-lg border px-3 py-6 text-center text-xs">
          {ins.vazio}
        </p>
      ) : visiveis.length === 0 ? (
        <p className="text-muted-foreground rounded-lg border px-3 py-6 text-center text-xs">
          {ins.semResultados}
        </p>
      ) : (
        <div className="overflow-hidden rounded-lg border">
          {visiveis.map((entry) => {
            const expandida = aberta === entry.seq
            return (
              <div key={entry.seq} className="border-b last:border-b-0">
                <button
                  type="button"
                  onClick={() => setAberta(expandida ? null : entry.seq)}
                  className="hover:bg-muted/50 flex w-full items-center gap-2 px-2 py-1.5 text-left text-xs"
                >
                  {expandida ? (
                    <ChevronDown className="text-muted-foreground size-3.5 shrink-0" />
                  ) : (
                    <ChevronRight className="text-muted-foreground size-3.5 shrink-0" />
                  )}
                  <MethodBadge method={entry.method} />
                  <span
                    className={cn(
                      'w-9 shrink-0 font-mono font-semibold tabular-nums',
                      statusToneClass[statusTone(entry.status)],
                    )}
                  >
                    {entry.status}
                  </span>
                  <code className="min-w-0 flex-1 truncate font-mono">
                    {entry.path}
                    {entry.query ? `?${entry.query}` : ''}
                  </code>
                  <Badge variant="outline" className="shrink-0 text-[10px] font-normal">
                    {ins.resultados[entry.outcome]}
                  </Badge>
                  <span className="text-muted-foreground shrink-0 font-mono text-[10px] tabular-nums">
                    {formatDuration(entry.durationMs)}
                  </span>
                </button>
                {expandida && (
                  <div className="bg-muted/20 flex flex-col gap-3 border-t px-3 py-2.5 text-xs">
                    <div className="flex flex-wrap items-center gap-2">
                      {entry.matchedName && (
                        <span className="text-muted-foreground font-mono">{entry.matchedName}</span>
                      )}
                      {entry.bodyTruncated && (
                        <Badge variant="outline" className="text-[10px] font-normal">
                          {ins.truncado}
                        </Badge>
                      )}
                      <div className="ml-auto flex items-center gap-1.5">
                        <Button variant="outline" size="xs" onClick={() => criarMock(entry)}>
                          <Plus /> {ins.criarMock}
                        </Button>
                        <Button
                          variant="ghost"
                          size="xs"
                          onClick={() => abrirComoRequisicao(entry)}
                        >
                          <ExternalLink /> {ins.abrirRequisicao}
                        </Button>
                      </div>
                    </div>

                    <DetalhesCorpo
                      titulo={ins.requisicao}
                      headers={entry.requestHeaders}
                      body={entry.requestBody}
                      rotuloHeaders={ins.headers}
                      rotuloCorpo={ins.corpo}
                      rotuloSemCorpo={ins.semCorpo}
                    />
                    <DetalhesCorpo
                      titulo={ins.resposta}
                      headers={entry.responseHeaders}
                      body={entry.responseBody}
                      rotuloHeaders={ins.headers}
                      rotuloCorpo={ins.corpo}
                      rotuloSemCorpo={ins.semCorpo}
                    />
                  </div>
                )}
              </div>
            )
          })}
        </div>
      )}
    </section>
  )
}

function DetalhesCorpo({
  titulo,
  headers,
  body,
  rotuloHeaders,
  rotuloCorpo,
  rotuloSemCorpo,
}: {
  titulo: string
  headers?: Record<string, string[]>
  body?: string
  rotuloHeaders: string
  rotuloCorpo: string
  rotuloSemCorpo: string
}) {
  const pares = Object.entries(headers ?? {}).sort(([a], [b]) => a.localeCompare(b))
  return (
    <div className="flex flex-col gap-1">
      <span className="text-muted-foreground text-[10px] font-medium tracking-wide uppercase">
        {titulo}
      </span>
      {pares.length > 0 && (
        <details className="rounded border px-2 py-1">
          <summary className="text-muted-foreground cursor-pointer text-[11px]">
            {rotuloHeaders} ({pares.length})
          </summary>
          <div className="mt-1 flex flex-col gap-0.5 font-mono text-[11px]">
            {pares.map(([k, vals]) => (
              <div key={k} className="break-all">
                <span className="text-muted-foreground">{k}:</span> {vals.join(', ')}
              </div>
            ))}
          </div>
        </details>
      )}
      {body ? (
        <pre className="bg-background max-h-48 overflow-auto rounded border p-2 font-mono text-[11px] break-all whitespace-pre-wrap">
          {body}
        </pre>
      ) : (
        <span className="text-muted-foreground text-[11px]">
          {rotuloCorpo}: {rotuloSemCorpo}
        </span>
      )}
    </div>
  )
}
