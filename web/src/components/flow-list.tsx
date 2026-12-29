import { useRef, useState } from 'react'
import { Plus, Trash2, Waypoints } from 'lucide-react'
import { FlowDialog } from '@/components/flow-dialog'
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
import { useWorkspace } from '@/hooks/use-workspace'
import { reportError } from '@/hooks/workspace/feedback'
import { useTextos } from '@/i18n'
import { api } from '@/lib/api'
import { emptyFlow, type Flow } from '@/lib/types'
import { cn } from '@/lib/utils'

/**
 * Lista os fluxos da coleção na barra lateral. Ficam ao lado das requisições,
 * e não dentro da árvore: um fluxo não é um item que se abre numa aba, é um
 * caminho que passa por vários deles.
 */
export function FlowList({ collectionId }: { collectionId: string }) {
  const ws = useWorkspace()
  const t = useTextos()
  const [editando, setEditando] = useState<Partial<Flow> | null>(null)
  const [removendo, setRemovendo] = useState<string | null>(null)
  // O fluxo fica depois de a pergunta fechar: o título não pode se esvaziar
  // enquanto ela some da tela.
  const [exclusao, setExclusao] = useState<{ aberta: boolean; fluxo: Flow | null }>({
    aberta: false,
    fluxo: null,
  })
  const novo = useRef<HTMLButtonElement>(null)
  // Para onde o foco volta ao fechar a pergunta: ela abre por estado, sem um
  // gatilho do Radix que o devolva.
  const voltarA = useRef<HTMLButtonElement | null>(null)

  const remover = async (fluxo: Flow) => {
    setRemovendo(fluxo.id)
    try {
      await api.flows.remove(fluxo.id)
      await ws.reloadFlows()
    } catch (err) {
      reportError(err, t.fluxos.lista.erroAoRemover)
    } finally {
      setRemovendo(null)
    }
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="border-b p-2">
        <Button
          ref={novo}
          variant="outline"
          size="xs"
          className="w-full"
          onClick={() => setEditando(emptyFlow(collectionId))}
        >
          <Plus /> {t.fluxos.lista.novoFluxo}
        </Button>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto p-1">
        {ws.flows.length === 0 ? (
          <p className="text-muted-foreground px-3 py-6 text-center text-xs">
            {t.fluxos.lista.vazia}
          </p>
        ) : (
          ws.flows.map((fluxo) => (
            <div
              key={fluxo.id}
              className={cn(
                'group hover:bg-accent/60 flex items-center gap-1.5 rounded-md px-2 py-1.5 text-xs',
                removendo === fluxo.id && 'opacity-40',
              )}
            >
              <button
                type="button"
                onClick={() => setEditando(fluxo)}
                className="flex min-w-0 flex-1 items-center gap-1.5 text-left outline-none"
                title={`${fluxo.name}\n${t.fluxos.lista.passos(fluxo.steps.length)}`}
              >
                <Waypoints className="text-muted-foreground size-3.5 shrink-0" />
                <span className="truncate">{fluxo.name}</span>
                <span className="text-muted-foreground shrink-0 font-mono">
                  {fluxo.steps.length}
                </span>
              </button>

              <Button
                variant="ghost"
                size="icon-xs"
                aria-label={t.fluxos.lista.remover(fluxo.name)}
                title={t.fluxos.lista.remover(fluxo.name)}
                disabled={removendo === fluxo.id}
                onClick={(e) => {
                  voltarA.current = e.currentTarget
                  setExclusao({ aberta: true, fluxo })
                }}
                className="text-muted-foreground hover:text-destructive opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
              >
                <Trash2 className="size-3" />
              </Button>
            </div>
          ))
        )}
      </div>

      {editando && (
        <FlowDialog
          // A `key` recarrega o formulário ao trocar de fluxo editado.
          key={editando.id ?? 'novo'}
          open
          onOpenChange={(aberto) => !aberto && setEditando(null)}
          collectionId={collectionId}
          flow={editando}
          onSaved={() => void ws.reloadFlows()}
        />
      )}

      <AlertDialog
        open={exclusao.aberta}
        onOpenChange={(aberta) => setExclusao((atual) => ({ ...atual, aberta }))}
      >
        <AlertDialogContent
          onCloseAutoFocus={(e) => {
            e.preventDefault()
            voltarA.current?.focus()
          }}
        >
          <AlertDialogHeader>
            <AlertDialogTitle>
              {exclusao.fluxo && t.fluxos.lista.excluirTitulo(exclusao.fluxo.name)}
            </AlertDialogTitle>
            <AlertDialogDescription>{t.fluxos.lista.excluirDescricao}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t.comum.acoes.cancelar}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => {
                // A lixeira deste fluxo vai sumir com ele: o foco vai para o "Novo fluxo".
                voltarA.current = novo.current
                if (exclusao.fluxo) void remover(exclusao.fluxo)
              }}
            >
              {t.comum.acoes.excluir}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
