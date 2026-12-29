import { useMemo, useState } from 'react'
import { Play } from 'lucide-react'
import { FlowStepsEditor } from '@/components/flow-steps-editor'
import { FlowRunPanel } from '@/components/flow-run-panel'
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useWorkspace } from '@/hooks/use-workspace'
import { reportError } from '@/hooks/workspace/feedback'
import { useTextos } from '@/i18n'
import { api } from '@/lib/api'
import { requisicoesDaArvore } from '@/lib/tree'
import { PASSO_LOCAL, type Flow, type FlowRun, type FlowStep } from '@/lib/types'

/**
 * Cria, edita e executa um fluxo.
 *
 * É um diálogo, e não uma aba: um fluxo não tem corpo nem headers para editar
 * lado a lado com uma resposta — tem uma ordem de passos, que cabe numa lista.
 * Executar sempre grava antes, porque quem roda o fluxo é o servidor, a partir
 * do que está no banco: rodar o formulário sem salvar mostraria um resultado
 * que não corresponde a nada guardado.
 */
export function FlowDialog({
  open,
  onOpenChange,
  collectionId,
  flow,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  collectionId: string
  /** Fluxo existente, ou os campos de um novo. */
  flow: Partial<Flow>
  onSaved: () => void
}) {
  const ws = useWorkspace()
  const t = useTextos()
  const [draft, setDraft] = useState<Partial<Flow>>(flow)
  const [salvando, setSalvando] = useState(false)
  const [executando, setExecutando] = useState(false)
  const [relato, setRelato] = useState<FlowRun | null>(null)
  const [aba, setAba] = useState('passos')

  const requisicoes = useMemo(() => requisicoesDaArvore(ws.tree), [ws.tree])
  const passos = draft.steps ?? []

  const set = (patch: Partial<Flow>) => setDraft((atual) => ({ ...atual, ...patch }))

  /** Grava e devolve o fluxo salvo, ou null quando o servidor recusou. */
  const persistir = async (): Promise<Flow | null> => {
    setSalvando(true)
    try {
      const corpo = { ...draft, steps: passos.map(semIdLocal) }
      const salvo = draft.id
        ? await api.flows.update(draft.id, corpo)
        : await api.flows.create(collectionId, corpo)
      // Os ids dos passos vêm do servidor: sem trazê-los de volta, salvar duas
      // vezes seguidas criaria passos novos no lugar de atualizar os mesmos.
      setDraft(salvo)
      onSaved()
      return salvo
    } catch (err) {
      reportError(err, t.fluxos.dialogo.erroAoSalvar)
      return null
    } finally {
      setSalvando(false)
    }
  }

  const salvar = async () => {
    if (await persistir()) onOpenChange(false)
  }

  const executar = async () => {
    const salvo = await persistir()
    if (!salvo) return

    setExecutando(true)
    setAba('resultado')
    try {
      const resultado = await api.flows.run(salvo.id, {
        // O ambiente é o mesmo da barra superior: um fluxo roda contra a API
        // que está selecionada, como qualquer requisição.
        environmentId: ws.activeEnvironmentId ?? undefined,
      })
      // Uma falha aparece no relato, no passo em que aconteceu.
      setRelato(resultado)
    } catch (err) {
      setAba('passos')
      reportError(err, t.fluxos.dialogo.erroAoExecutar)
    } finally {
      setExecutando(false)
    }
  }

  const podeExecutar = passos.some((p) => !p.disabled && p.requestId)

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[85vh] flex-col sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{draft.id ? t.fluxos.dialogo.tituloEditar : t.fluxos.dialogo.tituloNovo}</DialogTitle>
          <DialogDescription>
            {t.fluxos.dialogo.descricao}
          </DialogDescription>
        </DialogHeader>

        <div className="flex items-end gap-2">
          <div className="grid min-w-0 flex-1 gap-2">
            <Label htmlFor="fluxo-nome">{t.comum.campos.nome}</Label>
            <Input
              id="fluxo-nome"
              value={draft.name ?? ''}
              onChange={(e) => set({ name: e.target.value })}
              placeholder={t.fluxos.dialogo.placeholderNome}
            />
          </div>
          <div className="grid min-w-0 flex-1 gap-2">
            <Label htmlFor="fluxo-descricao">{t.comum.campos.descricao}</Label>
            <Input
              id="fluxo-descricao"
              value={draft.description ?? ''}
              onChange={(e) => set({ description: e.target.value })}
              placeholder={t.fluxos.dialogo.placeholderDescricao}
            />
          </div>
        </div>

        <Tabs value={aba} onValueChange={setAba} className="flex min-h-0 flex-1 flex-col">
          <TabsList>
            <TabsTrigger value="passos">
              {t.fluxos.dialogo.abaPassos} {passos.length > 0 && `(${passos.length})`}
            </TabsTrigger>
            <TabsTrigger value="resultado" disabled={!relato && !executando}>
              {t.fluxos.dialogo.abaResultado}
            </TabsTrigger>
          </TabsList>

          <TabsContent value="passos" className="min-h-0 flex-1 overflow-y-auto pt-2 pr-1">
            <FlowStepsEditor
              steps={passos}
              onChange={(steps) => set({ steps })}
              requisicoes={requisicoes}
            />
          </TabsContent>

          <TabsContent value="resultado" className="min-h-0 flex-1 overflow-y-auto pt-2 pr-1">
            {executando ? (
              <p className="text-muted-foreground px-3 py-8 text-center text-sm">
                {t.fluxos.dialogo.executandoPassos}
              </p>
            ) : relato ? (
              <FlowRunPanel run={relato} />
            ) : null}
          </TabsContent>
        </Tabs>

        <div className="flex items-center justify-end gap-2 border-t pt-3">
          <Button
            variant="ghost"
            onClick={() => void executar()}
            disabled={salvando || executando || !podeExecutar}
            className="mr-auto"
          >
            <Play /> {executando ? t.fluxos.dialogo.executando : t.fluxos.dialogo.salvarEExecutar}
          </Button>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t.comum.acoes.fechar}
          </Button>
          <Button onClick={() => void salvar()} disabled={salvando || executando}>
            {salvando ? t.comum.mensagens.salvando : t.comum.acoes.salvar}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

/** Tira o id que só existia para desenhar a lista, antes de mandar ao servidor. */
function semIdLocal(passo: FlowStep): FlowStep {
  return passo.id.startsWith(PASSO_LOCAL) ? { ...passo, id: '' } : passo
}
