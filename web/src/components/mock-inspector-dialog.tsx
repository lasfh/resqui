import { Activity } from 'lucide-react'
import { MockInspector } from '@/components/mock-inspector'
import { Badge } from '@/components/ui/badge'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { useTextos } from '@/i18n'

interface MockInspectorDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  collectionId: string | null
  mockUrl?: string
  mockRunning?: boolean
}

/**
 * Modal dedicado ao inspetor ao vivo do servidor mock. Só conecta o fluxo SSE
 * enquanto está aberto, evitando tráfego de fundo desnecessário.
 */
export function MockInspectorDialog({
  open,
  onOpenChange,
  collectionId,
  mockUrl,
  mockRunning = false,
}: MockInspectorDialogProps) {
  const t = useTextos()
  const ins = t.fluxos.servidorMock.inspetor

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[85vh] flex-col gap-3 overflow-hidden sm:max-w-3xl">
        <DialogHeader className="gap-1">
          <div className="flex flex-wrap items-center gap-2 pr-6">
            <Activity className="text-primary size-4 shrink-0" aria-hidden />
            <DialogTitle className="text-base">{ins.titulo}</DialogTitle>
            {mockRunning && mockUrl && (
              <Badge variant="outline" className="font-mono text-[10px] font-normal">
                {mockUrl.replace(/^https?:\/\//, '')}
              </Badge>
            )}
          </div>
          <DialogDescription className="text-xs">{ins.dica}</DialogDescription>
        </DialogHeader>

        <div className="min-h-0 flex-1 overflow-y-auto pr-1">
          {open && collectionId && (
            <MockInspector
              collectionId={collectionId}
              mockUrl={mockUrl}
              ocultarCabecalho
              onAcao={() => onOpenChange(false)}
            />
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
