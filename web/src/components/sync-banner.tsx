import { useRef, useState } from 'react'
import { FileLock2, Unlink } from 'lucide-react'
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
import { useTextos } from '@/i18n'
import { cn } from '@/lib/utils'

/**
 * Faixa de coleção sincronizada com um arquivo (VS Code): informa que a edição
 * local vale só para envio e pede confirmação ao desvincular (irreversível pela
 * tela). É `@container` para ocultar o ícone em barras muito estreitas.
 */
export function SyncBanner({
  nome,
  arquivo,
  onUnlink,
  onDesvinculada,
  className,
}: {
  /** O nome da coleção, para a confirmação dizer qual se desvincula. */
  nome: string
  /** O caminho do arquivo de origem (`source.path`). */
  arquivo: string
  /** Desvincula; devolve se deu certo (a falha já foi avisada por quem desvincula). */
  onUnlink: () => Promise<boolean>
  /**
   * Depois de desvincular com sucesso. A faixa some com a coleção comum, e o
   * foco não pode ficar no botão que sumiu: quem desenha a faixa diz para
   * onde ele vai.
   */
  onDesvinculada?: () => void
  className?: string
}) {
  const t = useTextos()
  const s = t.nucleo.sincronizada
  const [confirmar, setConfirmar] = useState(false)
  const botao = useRef<HTMLButtonElement>(null)
  // Confirmado o desvínculo, o diálogo fecha sem devolver o foco ao botão: se
  // a coleção for desvinculada, a faixa some com ele. Cancelado, devolve.
  const confirmado = useRef(false)

  const desvincular = async () => {
    confirmado.current = true
    setConfirmar(false)
    // Deu errado: a faixa fica, e o foco volta ao botão de onde a pessoa saiu.
    if (await onUnlink()) onDesvinculada?.()
    else botao.current?.focus()
  }

  return (
    <div
      role="note"
      className={cn(
        'border-primary/30 bg-primary/5 @container flex flex-col gap-2 rounded-md border px-2.5 py-2 text-xs',
        className,
      )}
    >
      <div className="flex items-start gap-1.5">
        <FileLock2 className="text-primary mt-px size-3.5 shrink-0 @max-[6rem]:hidden" aria-hidden />
        <div className="min-w-0 flex-1 break-words">
          <p>
            {s.faixa(
              // <bdi>: um nome de arquivo em hebraico ou árabe não reordena a
              // frase em volta dele.
              <code className="block truncate font-mono" title={arquivo}>
                <bdi>{arquivo}</bdi>
              </code>,
            )}
          </p>
          <p className="text-muted-foreground">{s.faixaDetalhe}</p>
        </div>
      </div>
      <Button
        ref={botao}
        variant="outline"
        size="xs"
        className="max-w-full self-start"
        onClick={() => setConfirmar(true)}
      >
        <Unlink /> <span className="truncate">{s.desvincular}</span>
      </Button>

      <AlertDialog open={confirmar} onOpenChange={setConfirmar}>
        <AlertDialogContent
          onCloseAutoFocus={(e) => {
            if (!confirmado.current) return
            confirmado.current = false
            e.preventDefault()
          }}
        >
          <AlertDialogHeader>
            <AlertDialogTitle>{s.desvincularTitulo(nome)}</AlertDialogTitle>
            <AlertDialogDescription>{s.desvincularDescricao(arquivo)}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t.comum.acoes.cancelar}</AlertDialogCancel>
            <AlertDialogAction onClick={() => void desvincular()}>
              {s.desvincularConfirmar}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}

/**
 * Selo de coleção sincronizada (com o caminho do arquivo no `title`). Em
 * contêineres estreitos (`@container`), exibe só o ícone e mantém o rótulo para
 * leitores de tela para não truncar o nome da coleção.
 */
export function SeloSincronizada({ arquivo, className }: { arquivo: string; className?: string }) {
  const t = useTextos()
  const s = t.nucleo.sincronizada
  return (
    <span
      title={s.seloDica(arquivo)}
      className={cn(
        'border-primary/30 text-primary inline-flex shrink-0 items-center gap-1 rounded border px-1 text-[10px] leading-4 font-medium',
        className,
      )}
    >
      <FileLock2 className="size-3" aria-hidden />
      <span className="@max-[18rem]:sr-only">{s.selo}</span>
    </span>
  )
}
