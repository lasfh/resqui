import { useCallback, useEffect, useRef, useState } from 'react'
import { Eraser } from 'lucide-react'
import { MethodBadge } from '@/components/method-badge'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { reportError } from '@/hooks/workspace/feedback'
import { api } from '@/lib/api'
import { formatarBytes, formatarDuracao, formatarMomento, textos, useTextos } from '@/i18n'
import { shortUrl, statusTone, statusToneClass } from '@/lib/format'
import type { HistoryEntry } from '@/lib/types'
import { cn } from '@/lib/utils'

export function HistoryDialog({
  open,
  onOpenChange,
  onReplay,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onReplay: (entry: HistoryEntry) => void
}) {
  const t = useTextos()
  const [entries, setEntries] = useState<HistoryEntry[]>([])
  const [loading, setLoading] = useState(false)
  const [confirmarLimpeza, setConfirmarLimpeza] = useState(false)
  const conteudo = useRef<HTMLDivElement>(null)
  const botaoLimpar = useRef<HTMLButtonElement>(null)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      setEntries(await api.history.list(200))
    } catch (err) {
      // Lido na hora do erro, e não do desenho: o callback é estável e não
      // acompanharia a troca de idioma.
      reportError(err, textos().navegacao.historico.naoFoiPossivelCarregar)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    if (open) void load()
  }, [open, load])

  const clear = async () => {
    try {
      await api.history.clear()
      setEntries([])
    } catch (err) {
      reportError(err, t.navegacao.historico.naoFoiPossivelLimpar)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent ref={conteudo} className="flex max-h-[80vh] flex-col sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t.comum.termos.historico}</DialogTitle>
          {/* Sem lista não há em que clicar: a frase fica só para o leitor de tela. */}
          <DialogDescription className={!loading && entries.length === 0 ? 'sr-only' : undefined}>
            {t.navegacao.historico.descricao}
          </DialogDescription>
        </DialogHeader>

        <div className="min-h-0 flex-1 overflow-y-auto">
          {loading ? (
            <p className="text-muted-foreground py-8 text-center text-sm">{t.comum.mensagens.carregando}</p>
          ) : entries.length === 0 ? (
            <p className="text-muted-foreground py-8 text-center text-sm">{t.navegacao.historico.vazio}</p>
          ) : (
            <div className="overflow-hidden rounded-lg border">
              {entries.map((entry) => (
                <button
                  key={entry.id}
                  onClick={() => {
                    onReplay(entry)
                    onOpenChange(false)
                  }}
                  className="hover:bg-accent/60 grid w-full grid-cols-[3rem_1fr_auto] items-center gap-2 border-b px-2 py-1.5 text-left last:border-b-0"
                >
                  <MethodBadge method={entry.method} className="text-right" />
                  <span className="min-w-0">
                    <span className="block truncate text-xs">{shortUrl(entry.url)}</span>
                    <span className="text-muted-foreground block truncate text-[11px]">
                      {entry.name || t.comum.estados.semNome} · {formatarMomento(entry.createdAt)}
                    </span>
                  </span>
                  <span className="flex items-center gap-2 text-right">
                    <span className="text-muted-foreground font-mono text-[11px] tabular-nums">
                      {formatarDuracao(entry.durationMs)} · {formatarBytes(entry.size)}
                    </span>
                    <span
                      className={cn(
                        'w-8 font-mono text-xs font-semibold tabular-nums',
                        statusToneClass[statusTone(entry.status)],
                      )}
                    >
                      {entry.status || '—'}
                    </span>
                  </span>
                </button>
              ))}
            </div>
          )}
        </div>

        {entries.length > 0 && (
          <div className="flex justify-end">
            <Button
              ref={botaoLimpar}
              variant="ghost"
              size="sm"
              onClick={() => setConfirmarLimpeza(true)}
              className="text-muted-foreground hover:text-destructive"
            >
              <Eraser /> {t.navegacao.historico.limpar}
            </Button>
          </div>
        )}

        <AlertDialog open={confirmarLimpeza} onOpenChange={setConfirmarLimpeza}>
          <AlertDialogContent
            // O foco volta ao botão; limpo o histórico, ele não existe mais, e
            // o foco fica no diálogo em vez de cair no <body>.
            onCloseAutoFocus={(e) => {
              e.preventDefault()
              ;(botaoLimpar.current ?? conteudo.current)?.focus()
            }}
          >
            <AlertDialogHeader>
              <AlertDialogTitle>{t.navegacao.historico.limparTitulo}</AlertDialogTitle>
              <AlertDialogDescription>{t.navegacao.historico.limparDescricao}</AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{t.comum.acoes.cancelar}</AlertDialogCancel>
              <AlertDialogAction
                className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
                onClick={() => void clear()}
              >
                {t.comum.acoes.limpar}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </DialogContent>
    </Dialog>
  )
}
