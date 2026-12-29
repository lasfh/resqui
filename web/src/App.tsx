import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { Columns2, History, Rows2, Search, Send, Variable } from 'lucide-react'
import { Toaster } from 'sonner'
import { CommandPalette } from '@/components/command-palette'
import { RequestPanel } from '@/components/request-panel'
import { RequestTabs } from '@/components/request-tabs'
import { ResponsePanel } from '@/components/response-panel'
import { SettingsDialog } from '@/components/settings-dialog'
import { HistoryDialog } from '@/components/history-dialog'
import { MockPanel } from '@/components/mock-panel'
import { MockSidePanel } from '@/components/mock-side-panel'
import { ServiceMainPanel, ServiceSidePanel } from '@/components/service-tab'
import { Sidebar } from '@/components/sidebar'
import { SplitPane } from '@/components/split-pane'
import { VariablesDialog } from '@/components/variables-dialog'
import { Button } from '@/components/ui/button'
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { useLayout, type Layout } from '@/hooks/use-layout'
import { useTheme } from '@/hooks/use-theme'
import { useTabs, useWorkspace } from '@/hooks/use-workspace'
import { WorkspaceProvider } from '@/hooks/workspace-provider'
import { useTextos } from '@/i18n'
import { aoPedirConfiguracoes } from '@/lib/abrir-configuracoes'
import { abasNaoSalvas, atalhoDasAbas } from '@/lib/barra-de-abas'
import { incorporacao } from '@/lib/incorporacao'
import { ehAbaDeMock, ehAbaDeServico } from '@/lib/tabs'
import { colecaoSomenteLeitura } from '@/lib/types'

/** Valor usado pelo seletor de ambiente quando nenhum está ativo. */
const NO_ENV = '__sem_ambiente__'

/**
 * Casca global da aplicação (barra lateral, cabeçalho e diálogos).
 * Não assina `useTabs` para evitar re-render a cada tecla digitada no rascunho.
 */
function Workspace() {
  const ws = useWorkspace()
  const t = useTextos()
  const { theme, toggle } = useTheme()
  const { layout, toggle: alternarLayout } = useLayout()
  // `aba` acompanha a abertura para abrir direto no escopo desejado (ex.: editar variável).
  const [settings, setSettings] = useState<{ open: boolean; aba?: string }>({ open: false })
  const [historyOpen, setHistoryOpen] = useState(false)
  const [variablesOpen, setVariablesOpen] = useState(false)
  const [paletteOpen, setPaletteOpen] = useState(false)
  // A engrenagem abre na coleção; "Geral" (idioma) tem atalho próprio no rodapé.
  const abrirConfiguracoes = useCallback(() => setSettings({ open: true, aba: 'collection' }), [])
  const abrirConfiguracoesEm = useCallback((aba: string) => setSettings({ open: true, aba }), [])
  // Permite que diálogos filhos solicitem uma aba específica (ex.: "Configurar IA").
  useEffect(() => aoPedirConfiguracoes(abrirConfiguracoesEm), [abrirConfiguracoesEm])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        const outroDialogo =
          !paletteOpen && document.querySelector('[role="dialog"], [role="alertdialog"]')
        if (outroDialogo) return
        e.preventDefault()
        setPaletteOpen((v) => !v)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [paletteOpen])

  return (
    <div className="flex h-dvh flex-col overflow-hidden">
      <SplitPane
        direction="horizontal"
        defaultSize={22}
        minSize={14}
        maxSize={40}
        storageKey="resqui.sidebar"
        className="flex-1"
      >
        <Sidebar onOpenSettings={abrirConfiguracoes} />

        <div className="flex h-full min-h-0 flex-col">
          <header className="flex h-11 shrink-0 items-center gap-2 border-b px-2">
            <RequestTabs />

            <div className="ml-auto flex shrink-0 items-center gap-1.5">
              <Select
                value={ws.activeEnvironmentId ?? NO_ENV}
                onValueChange={(v) => ws.setActiveEnvironmentId(v === NO_ENV ? null : v)}
              >
                <SelectTrigger size="sm" className="w-44" aria-label={t.nucleo.cabecalho.ambienteAtivo}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {ws.environments.length === 0 && (
                    <SelectItem value={NO_ENV}>{t.comum.termos.semAmbiente}</SelectItem>
                  )}
                  {ws.environments.map((env) => (
                    <SelectItem key={env.id} value={env.id}>
                      {env.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>

              <Button
                variant="ghost"
                size="icon-sm"
                onClick={() => setPaletteOpen(true)}
                aria-label={t.nucleo.cabecalho.buscar}
                title={t.nucleo.cabecalho.buscar}
              >
                <Search className="size-4" />
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                onClick={() => setVariablesOpen(true)}
                aria-label={t.nucleo.cabecalho.variaveisEmVigor}
                title={t.nucleo.cabecalho.variaveisEmVigor}
              >
                <Variable className="size-4" />
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                onClick={() => setHistoryOpen(true)}
                aria-label={t.comum.termos.historico}
                title={t.comum.termos.historico}
              >
                <History className="size-4" />
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                onClick={alternarLayout}
                aria-label={
                  layout === 'abaixo' ? t.nucleo.cabecalho.respostaAoLado : t.nucleo.cabecalho.respostaAbaixo
                }
                title={
                  layout === 'abaixo' ? t.nucleo.cabecalho.respostaAoLado : t.nucleo.cabecalho.respostaAbaixo
                }
              >
                {layout === 'abaixo' ? (
                  <Columns2 className="size-4" />
                ) : (
                  <Rows2 className="size-4" />
                )}
              </Button>
            </div>
          </header>

          <ActiveTabArea layout={layout} />
        </div>
      </SplitPane>

      <TabShortcuts />

      <SettingsDialog
        open={settings.open}
        onOpenChange={(open) => setSettings((atual) => ({ ...atual, open }))}
        abaInicial={settings.aba}
      />
      <VariablesDialog
        open={variablesOpen}
        onOpenChange={setVariablesOpen}
        onEditar={abrirConfiguracoesEm}
      />
      <HistoryDialog
        open={historyOpen}
        onOpenChange={setHistoryOpen}
        onReplay={ws.openFromHistory}
      />
      <CommandPalette
        open={paletteOpen}
        onOpenChange={setPaletteOpen}
        onOpenSettings={abrirConfiguracoes}
        onOpenHistory={() => setHistoryOpen(true)}
        onOpenVariables={() => setVariablesOpen(true)}
        onToggleTheme={toggle}
        onToggleLayout={alternarLayout}
      />

      {/* Mantido aqui para compartilhar o estado de `useTheme` com o botão. */}
      <Toaster
        theme={theme}
        position="bottom-right"
        richColors
        closeButton
        containerAriaLabel={t.nucleo.avisos.regiao}
        toastOptions={{ closeButtonAriaLabel: t.nucleo.avisos.fechar }}
      />
    </div>
  )
}

/**
 * Área da aba ativa (ou boas-vindas). Isolada da casca porque assina `useTabs`.
 * Os três tipos de aba compartilham o mesmo `SplitPane` e as mesmas chaves.
 */
export function ActiveTabArea({ layout }: { layout: Layout }) {
  const { abaAtiva } = useTabs()
  const { collections } = useWorkspace()
  if (!abaAtiva) return <WelcomeScreen />

  // Serviço novo antes da escolha inicial ocupa toda a área sem divisória.
  if (ehAbaDeServico(abaAtiva) && abaAtiva.escolhendo) {
    return (
      <div className="min-h-0 flex-1">
        <ServiceMainPanel tab={abaAtiva} />
      </div>
    )
  }

  let primeiro: ReactNode
  let segundo: ReactNode
  if (ehAbaDeServico(abaAtiva)) {
    // Sem `key` por id: salvar troca `servico:novo:<n>` por `servico:<id>`.
    primeiro = <ServiceMainPanel tab={abaAtiva} />
    segundo = <ServiceSidePanel tab={abaAtiva} />
  } else if (ehAbaDeMock(abaAtiva)) {
    // Sem `key` por id: salvar troca `mock:novo:<n>` por `mock:<id>` sem perder foco.
    primeiro = <MockPanel tab={abaAtiva} />
    segundo = <MockSidePanel tab={abaAtiva} />
  } else {
    const somenteLeitura = colecaoSomenteLeitura(
      collections.find((c) => c.id === abaAtiva.draft.collectionId),
    )
    primeiro = <RequestPanel tab={abaAtiva} />
    segundo = (
      <ResponsePanel
        tabId={abaAtiva.id}
        response={abaAtiva.response}
        running={abaAtiva.running}
        somenteLeitura={somenteLeitura}
      />
    )
  }

  return (
    <SplitPane
      // Separa a proporção salva de cada orientação.
      key={layout}
      direction={layout === 'abaixo' ? 'vertical' : 'horizontal'}
      defaultSize={layout === 'abaixo' ? 48 : 50}
      minSize={20}
      maxSize={80}
      storageKey={layout === 'abaixo' ? 'resqui.editor' : 'resqui.editor.lado'}
      className="min-h-0 flex-1"
    >
      {primeiro}
      {segundo}
    </SplitPane>
  )
}

/**
 * Atalhos globais de aba (Ctrl/Cmd+Enter, Ctrl/Cmd+S, Alt+W, Alt+Shift+W).
 * Isolado da casca por depender de `useTabs`. Ctrl/Cmd+Enter não é tratado em
 * abas de mock ou serviço para que o painel de teste possa tratá-lo.
 */
export function TabShortcuts() {
  const ws = useWorkspace()
  const { abas, abaAtiva } = useTabs()
  const t = useTextos()
  const [confirmarFechamento, setConfirmarFechamento] = useState(false)

  const naoSalvas = abasNaoSalvas(abas)
  // Apenas id e tipo nas deps para não recriar o listener a cada tecla no rascunho.
  const ativaId = abaAtiva?.id ?? null
  // Mock e serviço não disparam envio por Ctrl/Cmd+Enter.
  const ativaEhMock = abaAtiva ? ehAbaDeMock(abaAtiva) || ehAbaDeServico(abaAtiva) : false

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      // Diálogos têm prioridade sobre os atalhos da aba abaixo.
      const emDialogo =
        e.target instanceof Element && e.target.closest('[role="dialog"], [role="alertdialog"]')
      if (e.defaultPrevented || emDialogo) return

      const atalho = atalhoDasAbas(e, ativaId ? { id: ativaId, mock: ativaEhMock } : null, naoSalvas)
      if (!atalho) return
      e.preventDefault()
      switch (atalho.acao) {
        case 'salvar':
          void ws.saveTab(atalho.id)
          break
        case 'enviar':
          void ws.runTab(atalho.id)
          break
        case 'fechar':
          ws.closeTab(atalho.id)
          break
        case 'fecharTodas':
          ws.closeAllTabs()
          break
        case 'confirmarFecharTodas':
          setConfirmarFechamento(true)
          break
        case 'nada':
          break
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [ws, ativaId, ativaEhMock, naoSalvas])

  return (
    <AlertDialog open={confirmarFechamento} onOpenChange={setConfirmarFechamento}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t.nucleo.fecharAbas.titulo}</AlertDialogTitle>
          <AlertDialogDescription>{t.nucleo.fecharAbas.naoSalvas(naoSalvas)}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{t.comum.acoes.cancelar}</AlertDialogCancel>
          <AlertDialogAction
            className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
            onClick={() => {
              ws.closeAllTabs()
              setConfirmarFechamento(false)
            }}
          >
            {t.nucleo.fecharAbas.fecharTudo}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}

function WelcomeScreen() {
  const ws = useWorkspace()
  const t = useTextos()
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-3 p-8 text-center">
      <Send className="text-muted-foreground/40 size-8" />
      <h2 className="text-lg font-semibold">{t.nucleo.boasVindas.titulo}</h2>
      <p className="text-muted-foreground max-w-sm text-sm">
        {ws.activeCollectionId ? t.nucleo.boasVindas.texto : t.nucleo.boasVindas.crieUmaColecao}
      </p>
      {ws.activeCollectionId && (
        <Button onClick={() => ws.openNewRequest(null)}>{t.nucleo.boasVindas.novaRequisicao}</Button>
      )}
    </div>
  )
}

export default function App() {
  // Sinaliza montagem para o host embutido remover o indicador de carregamento.
  useEffect(() => incorporacao().avisarPronto(), [])
  return (
    <WorkspaceProvider>
      <Workspace />
    </WorkspaceProvider>
  )
}
