import { useState } from 'react'
import { Bot, ShieldCheck } from 'lucide-react'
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
 * Faixa de confiança para coleções criadas via MCP. Sem confiança, scripts não
 * rodam e globais não entram na execução (evita exfiltração de segredos pelo
 * agente); confiar exige confirmação manual do usuário.
 */
export function TrustBanner({
  nome,
  onTrust,
  compacto = false,
  aviso,
  className,
}: {
  /** O nome da coleção, para a confirmação dizer em qual se vai confiar. */
  nome: string
  onTrust: () => void | Promise<void>
  /** Uma linha só, para lugares estreitos como o editor de scripts. */
  compacto?: boolean
  /**
   * O que fica parado até confiar, quando não são os scripts — os mocks com
   * código, por exemplo. Ausente, o aviso de sempre.
   */
  aviso?: string
  className?: string
}) {
  const t = useTextos()
  const [confirmar, setConfirmar] = useState(false)

  return (
    <div
      role="note"
      className={cn(
        'border-status-warn/40 bg-status-warn/10 flex gap-2 rounded-md border px-2.5 py-2 text-xs',
        compacto ? 'items-center' : 'flex-col',
        className,
      )}
    >
      <p className="flex items-start gap-1.5">
        <Bot className="text-status-warn mt-px size-3.5 shrink-0" aria-hidden />
        <span>
          {aviso ?? (compacto ? t.nucleo.confianca.avisoCompacto : t.nucleo.confianca.aviso)}
        </span>
      </p>
      <Button
        variant="outline"
        size="xs"
        className={cn('shrink-0', compacto ? 'ml-auto' : 'self-start')}
        onClick={() => setConfirmar(true)}
      >
        <ShieldCheck /> {t.nucleo.confianca.confiar}
      </Button>

      <AlertDialog open={confirmar} onOpenChange={setConfirmar}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t.nucleo.confianca.titulo(nome)}</AlertDialogTitle>
            <AlertDialogDescription>{t.nucleo.confianca.descricao}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t.comum.acoes.cancelar}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                setConfirmar(false)
                void onTrust()
              }}
            >
              {t.nucleo.confianca.confiarNaColecao}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
