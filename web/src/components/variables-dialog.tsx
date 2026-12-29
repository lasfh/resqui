import { useMemo } from 'react'
import { VariablesOverview } from '@/components/variables-overview'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { useTabs, useWorkspace } from '@/hooks/use-workspace'
import { useVariables } from '@/hooks/use-variables'
import { useTextos } from '@/i18n'
import { colecaoConfiavel, type OrigemVariavel } from '@/lib/types'
import { referenciasDaRequisicao } from '@/lib/variables'

/** A aba das configurações onde cada escopo se edita. */
const ABA_DO_ESCOPO: Partial<Record<OrigemVariavel, string>> = {
  global: 'globals',
  coleção: 'collection',
  ambiente: 'environments',
}

/**
 * O diálogo "Variáveis em vigor": todos os escopos de uma vez, qual definição
 * vence e quais as que a requisição aberta usa ou deixa sem valor.
 *
 * O conteúdo só existe com o diálogo aberto: ele lê as abas para saber o que a
 * requisição cita, e as abas mudam a cada tecla — fechado, ninguém precisa ser
 * redesenhado por isso.
 */
export function VariablesDialog({
  open,
  onOpenChange,
  onEditar,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** Abre as configurações na aba onde o escopo se edita. */
  onEditar: (aba: string) => void
}) {
  const t = useTextos()
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {/* Ancorado no alto: filtrar muda a altura, e centrado o próprio filtro
          sairia do lugar enquanto se digita. */}
      <DialogContent className="top-[7.5vh] flex max-h-[85vh] translate-y-0 flex-col sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{t.variaveis.quadro.titulo}</DialogTitle>
          <DialogDescription>{t.variaveis.quadro.descricaoDoDialogo}</DialogDescription>
        </DialogHeader>
        {open && (
          <Conteudo
            onEditar={(origem) => {
              const aba = ABA_DO_ESCOPO[origem]
              if (!aba) return
              onOpenChange(false)
              onEditar(aba)
            }}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

function Conteudo({ onEditar }: { onEditar: (origem: OrigemVariavel) => void }) {
  const ws = useWorkspace()
  const { activeTab } = useTabs()
  const { dinamicas } = useVariables()
  const ambiente = ws.environments.find((e) => e.id === ws.activeEnvironmentId)

  // As globais ficam de fora numa coleção em que ainda não se confia: é o que
  // a execução faz, e o painel conta a mesma história.
  const globais = colecaoConfiavel(ws.activeCollection) ? ws.globals : undefined
  const escopos = useMemo(
    () => ({
      globais,
      colecao: ws.activeCollection?.variables,
      ambiente: ambiente?.variables,
    }),
    [globais, ws.activeCollection, ambiente],
  )
  const draft = activeTab?.draft
  const usadas = useMemo(() => (draft ? referenciasDaRequisicao(draft) : undefined), [draft])

  return (
    <div className="min-h-0 flex-1 overflow-y-auto pr-1">
      <VariablesOverview
        escopos={escopos}
        usadas={usadas}
        dinamicas={dinamicas}
        onEditar={onEditar}
      />
    </div>
  )
}
