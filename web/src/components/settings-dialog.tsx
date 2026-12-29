import { ABAS_DE_CONFIGURACAO } from '@/components/settings/registry'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useWorkspace } from '@/hooks/use-workspace'
import { useTextos } from '@/i18n'

/**
 * O diálogo de configurações. É só a casca: quais abas existem, em que ordem e
 * o que cada uma desenha está em components/settings/registry.ts, e cada aba é
 * um arquivo próprio em components/settings/. Uma aba nova não passa por aqui.
 */
export function SettingsDialog({
  open,
  onOpenChange,
  abaInicial,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  /**
   * A aba que abre — quem chega pelo "editar" de uma variável cai direto no
   * escopo dela. Ausente, a primeira do registro. Vale a cada abertura: o
   * conteúdo do diálogo é desmontado ao fechar.
   */
  abaInicial?: string
}) {
  const { activeCollectionId } = useWorkspace()
  const t = useTextos()
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {/* Ancorado no alto, e não centrado: a altura muda com a aba, e centrado a
          barra de abas sairia de baixo do ponteiro a cada troca. */}
      <DialogContent className="top-[7.5vh] flex max-h-[85vh] translate-y-0 flex-col sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{t.comum.termos.configuracoes}</DialogTitle>
          <DialogDescription className="sr-only">{t.configuracoes.dialogo.descricao}</DialogDescription>
        </DialogHeader>

        <Tabs
          defaultValue={
            ABAS_DE_CONFIGURACAO.some((a) => a.id === abaInicial)
              ? abaInicial
              : ABAS_DE_CONFIGURACAO[0].id
          }
          className="min-h-0 flex-1"
        >
          <TabsList className="self-start">
            {ABAS_DE_CONFIGURACAO.map((aba) => (
              <TabsTrigger key={aba.id} value={aba.id}>
                {aba.rotulo(t)}
              </TabsTrigger>
            ))}
          </TabsList>
          <div className="min-h-0 flex-1 overflow-y-auto pt-2 pr-1">
            {ABAS_DE_CONFIGURACAO.map(({ id, Conteudo, porColecao }) => (
              <TabsContent key={id} value={id}>
                {/* A `key` recarrega o formulário ao trocar de coleção. */}
                <Conteudo key={porColecao ? (activeCollectionId ?? 'nenhuma') : undefined} />
              </TabsContent>
            ))}
          </div>
        </Tabs>
      </DialogContent>
    </Dialog>
  )
}
