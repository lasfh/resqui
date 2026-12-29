import { useEffect, useMemo, useState } from 'react'
import { Loader2 } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { formatarDataHora, useTextos } from '@/i18n'
import { api } from '@/lib/api'
import { compararRespostas, type RespostaParaDiff } from '@/lib/diff-de-resposta'
import type { Example, HistoryEntry, ResponseModel } from '@/lib/types'
import { cn } from '@/lib/utils'

interface BaseItem {
  id: string
  rotulo: string
  grupo: 'exemplo' | 'historico'
  resposta: RespostaParaDiff
}

function exemploHeaders(ex: Example): Record<string, string[]> {
  const out: Record<string, string[]> = {}
  for (const h of ex.headers ?? []) {
    if (!h.enabled || !h.key) continue
    out[h.key] = [...(out[h.key] ?? []), h.value]
  }
  return out
}

function contentTypeDe(headers?: Record<string, string[]>): string {
  if (!headers) return ''
  for (const [k, vals] of Object.entries(headers)) {
    if (k.toLowerCase() === 'content-type' && vals.length > 0) return vals[0]
  }
  return ''
}

/**
 * Diálogo de diff visual entre a resposta atual e qualquer exemplo salvo da
 * requisição ou entrada anterior do histórico.
 */
export function ResponseDiffDialog({
  open,
  onOpenChange,
  response,
  requestId,
  examples = [],
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  response: ResponseModel
  requestId: string
  examples?: Example[]
}) {
  const t = useTextos().resposta.diff
  const [historico, setHistorico] = useState<HistoryEntry[]>([])
  const [carregando, setCarregando] = useState(false)
  const [baseId, setBaseId] = useState<string>('')

  useEffect(() => {
    if (!open) return
    let ativo = true
    setCarregando(true)
    api.history
      .list()
      .then((lista) => {
        if (ativo) setHistorico(lista)
      })
      .catch(() => {
        if (ativo) setHistorico([])
      })
      .finally(() => {
        if (ativo) setCarregando(false)
      })
    return () => {
      ativo = false
    }
  }, [open])

  const opcoes = useMemo<BaseItem[]>(() => {
    const lista: BaseItem[] = []
    for (const ex of examples) {
      const headers = exemploHeaders(ex)
      lista.push({
        id: `ex:${ex.id || ex.name}`,
        rotulo: `${t.exemplo}: ${ex.name} (${ex.status})`,
        grupo: 'exemplo',
        resposta: {
          status: ex.status,
          contentType: contentTypeDe(headers) || (ex.language === 'json' ? 'application/json' : ''),
          headers,
          body: ex.body ?? '',
        },
      })
    }
    const ordenados = [...historico].sort((a, b) => {
      const aMesma = a.requestId === requestId ? 1 : 0
      const bMesma = b.requestId === requestId ? 1 : 0
      return bMesma - aMesma
    })
    for (const h of ordenados) {
      if (!h.response || h.response.stream || h.response.webSocket) continue
      lista.push({
        id: `hist:${h.id}`,
        rotulo: `${h.method} ${h.name || h.url} · ${h.status} · ${formatarDataHora(h.createdAt)}`,
        grupo: 'historico',
        resposta: {
          status: h.response.status,
          contentType: h.response.contentType,
          headers: h.response.headers,
          body: h.response.body ?? '',
        },
      })
    }
    return lista
  }, [examples, historico, requestId, t.exemplo])

  useEffect(() => {
    if (!open) return
    if (opcoes.length > 0 && !opcoes.some((o) => o.id === baseId)) {
      setBaseId(opcoes[0].id)
    }
  }, [open, opcoes, baseId])

  const selecionada = opcoes.find((o) => o.id === baseId) ?? null
  const diff = useMemo(() => {
    if (!selecionada) return null
    return compararRespostas(selecionada.resposta, {
      status: response.status,
      contentType: response.contentType,
      headers: response.headers,
      body: response.body ?? '',
    })
  }, [selecionada, response])

  const headersMudaram = diff?.cabecalhos.filter((h) => h.tipo !== 'igual') ?? []

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[85vh] max-w-4xl flex-col gap-3">
        <DialogHeader>
          <DialogTitle>{t.titulo}</DialogTitle>
          <DialogDescription>{t.descricao}</DialogDescription>
        </DialogHeader>

        <div className="flex items-center gap-2">
          {opcoes.length > 0 ? (
            <Select value={baseId} onValueChange={setBaseId}>
              <SelectTrigger size="sm" className="w-full font-mono text-xs">
                <SelectValue placeholder={t.selecionarBase} />
              </SelectTrigger>
              <SelectContent>
                {opcoes.map((o) => (
                  <SelectItem key={o.id} value={o.id} className="font-mono text-xs">
                    {o.rotulo}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          ) : carregando ? (
            <span className="text-muted-foreground flex items-center gap-1.5 text-xs">
              <Loader2 className="size-3.5 animate-spin" aria-hidden /> {t.carregando}
            </span>
          ) : (
            <p className="text-muted-foreground text-xs">{t.semBases}</p>
          )}
        </div>

        {diff && (
          <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto">
            {diff.identicas ? (
              <p className="text-status-ok rounded-lg border px-3 py-6 text-center text-sm font-medium">
                {t.identicas}
              </p>
            ) : (
              <>
                <div className="flex flex-wrap items-center gap-2 text-xs">
                  <span className="text-muted-foreground">{t.status}:</span>
                  {diff.statusMudou ? (
                    <>
                      <Badge variant="outline" className="bg-status-error/10 text-status-error font-mono">
                        {diff.statusAntes}
                      </Badge>
                      <span className="text-muted-foreground">→</span>
                      <Badge variant="outline" className="bg-status-ok/10 text-status-ok font-mono">
                        {diff.statusDepois}
                      </Badge>
                    </>
                  ) : (
                    <Badge variant="outline" className="font-mono">
                      {diff.statusDepois} ({t.igual})
                    </Badge>
                  )}
                  {!diff.corpo.grandeDemais && (
                    <span className="ml-auto font-mono text-[11px]">
                      <span className="text-status-ok">+{diff.corpo.mais}</span>{' '}
                      <span className="text-status-error">-{diff.corpo.menos}</span>
                    </span>
                  )}
                </div>

                {headersMudaram.length > 0 && (
                  <div className="overflow-hidden rounded-lg border text-xs">
                    <div className="bg-muted/40 border-b px-3 py-1.5 font-medium">{t.headersAlterados}</div>
                    {headersMudaram.map((h) => (
                      <div key={h.nome} className="grid grid-cols-[10rem_1fr] gap-2 border-b px-3 py-1 font-mono last:border-b-0">
                        <span className="text-muted-foreground truncate">{h.nome}</span>
                        <div className="flex flex-col gap-0.5 break-all">
                          {h.antes !== undefined && (
                            <span className="text-status-error">- {h.antes}</span>
                          )}
                          {h.depois !== undefined && (
                            <span className="text-status-ok">+ {h.depois}</span>
                          )}
                        </div>
                      </div>
                    ))}
                  </div>
                )}

                {diff.corpo.grandeDemais ? (
                  <p className="text-muted-foreground rounded-lg border p-4 text-center text-xs">
                    {t.grandeDemais}
                  </p>
                ) : (
                  <div className="overflow-auto rounded-lg border font-mono text-xs">
                    {diff.corpo.trechos.map((trecho, ti) =>
                      trecho.tipo === 'recolhido' ? (
                        <div
                          key={`r-${ti}`}
                          className="bg-muted/40 text-muted-foreground border-b px-3 py-1 text-center text-[11px] last:border-b-0"
                        >
                          ⋯ {t.linhasIguais(trecho.quantas)}
                        </div>
                      ) : (
                        trecho.linhas.map((linha, li) => (
                          <div
                            key={`l-${ti}-${li}`}
                            className={cn(
                              'flex whitespace-pre-wrap break-all px-2 py-0.5',
                              linha.tipo === 'mais' && 'bg-status-ok/10 text-status-ok',
                              linha.tipo === 'menos' && 'bg-status-error/10 text-status-error',
                            )}
                          >
                            <span className="text-muted-foreground w-4 shrink-0 select-none">
                              {linha.tipo === 'mais' ? '+' : linha.tipo === 'menos' ? '-' : ' '}
                            </span>
                            <span className="flex-1">{linha.texto || ' '}</span>
                          </div>
                        ))
                      ),
                    )}
                  </div>
                )}
              </>
            )}
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}
