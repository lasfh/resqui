import { useEffect, useMemo } from 'react'
import { Loader2, Sparkles } from 'lucide-react'
import { ChatDoServico, NovoServicoComIA } from '@/components/ai-chat'
import { CodeEditor } from '@/components/code-editor'
import { ServiceConfig } from '@/components/service-config'
import { ServiceConsole } from '@/components/service-console'
import { ServiceFiles } from '@/components/service-files'
import { ServiceHeader } from '@/components/service-header'
import { ServicePresets } from '@/components/service-presets'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useChatDeIA } from '@/hooks/use-chat-de-ia'
import { useWorkspace } from '@/hooks/use-workspace'
import { usePredefinicoes } from '@/hooks/workspace/use-predefinicoes'
import { useServicoAoVivo } from '@/hooks/workspace/use-servico-ao-vivo'
import { useTextos } from '@/i18n'
import { bytesDoTexto } from '@/lib/mock-codigo'
import { linguagemDoArquivo, statusEfetivo } from '@/lib/servicos'
import { MAX_SERVICE_FILE_BYTES, type ServiceStatus } from '@/lib/servicos-types'
import { servicoIdDaAba, type PainelDoServico, type ServiceTab } from '@/lib/tabs'
import { cn } from '@/lib/utils'

/**
 * O estado do serviço da aba: o que chegou ao vivo pelo SSE e, antes disso,
 * o da lista da coleção. Cada estado novo vai também para a lista, para o
 * ponto da barra lateral acompanhar sem reler.
 */
function useEstadoDaAba(tab: ServiceTab) {
  const ws = useWorkspace()
  const serviceId = servicoIdDaAba(tab.id)
  const vivo = useServicoAoVivo(serviceId)
  const daLista = ws.servicos.find((s) => s.service.id === serviceId)?.status ?? null
  const status: ServiceStatus | null = statusEfetivo(tab.saved, vivo.console.status ?? daLista)
  const { atualizarStatusDoServico } = ws
  useEffect(() => {
    if (vivo.console.status) atualizarStatusDoServico(vivo.console.status)
  }, [vivo.console.status, atualizarStatusDoServico])
  // O SSE disse que o serviço não existe mais (apagado em outra janela): a
  // aba confere e fecha, ou vira serviço novo se tinha edição.
  const { servicoSumiu } = ws
  useEffect(() => {
    if (vivo.removido && serviceId) void servicoSumiu(serviceId)
  }, [vivo.removido, serviceId, servicoSumiu])
  return { serviceId, vivo, status }
}

/**
 * Primeiro painel da aba de serviço: cabeçalho e lista plana de arquivos ao
 * lado do editor (`CodeEditor`). Num serviço novo, antes da escolha inicial,
 * os cartões de predefinição ocupam o painel.
 */
export function ServiceMainPanel({ tab }: { tab: ServiceTab }) {
  const ws = useWorkspace()
  const t = useTextos()
  const a = t.servicos.arquivos
  const { status } = useEstadoDaAba(tab)
  const { predefinicoes } = usePredefinicoes()
  const preset = predefinicoes?.find((p) => p.id === (tab.saved?.preset ?? tab.draft.preset)) ?? null

  // Nos cartões, "Gerar com IA" põe o chat no lugar deles (com a volta).
  if (tab.escolhendo) return tab.comIA ? <NovoServicoComIA tab={tab} /> : <ServicePresets tab={tab} />

  const arquivo = tab.arquivo ? (tab.draft.files ?? []).find((f) => f.path === tab.arquivo) : undefined
  const grande = arquivo ? bytesDoTexto(arquivo.content) > MAX_SERVICE_FILE_BYTES : false

  return (
    // Numa janela baixa, o cabeçalho com um quadro toma quase tudo: o painel
    // rola, e os arquivos com o editor nunca ficam com altura zero.
    <div className="flex h-full min-h-0 flex-col overflow-y-auto">
      <ServiceHeader tab={tab} status={status} preset={preset} />
      <div className="flex min-h-48 flex-1">
        <div className="w-48 shrink-0 border-r">
          <ServiceFiles tab={tab} />
        </div>
        <div className="flex min-w-0 flex-1 flex-col gap-1 p-2 [container-type:size]">
          {arquivo ? (
            <>
              <CodeEditor
                // Um editor por arquivo: o realce e o desfazer são do texto
                // de cada um, e trocar de arquivo não pode levar o histórico
                // de um para o outro.
                key={arquivo.path}
                value={arquivo.content}
                onChange={(content) =>
                  ws.updateServiceDraft(tab.id, (draft) => ({
                    files: (draft.files ?? []).map((f) => (f.path === arquivo.path ? { ...f, content } : f)),
                  }))
                }
                language={linguagemDoArquivo(arquivo.path)}
                aria-label={a.conteudo(arquivo.path)}
                lineNumbers
                wrap={false}
                className="min-h-[max(11rem,90cqh)] flex-1"
              />
              {grande && <p className="text-destructive text-xs">{a.grande(arquivo.path)}</p>}
            </>
          ) : (
            <p className="text-muted-foreground m-auto text-sm">{a.escolha}</p>
          )}
        </div>
      </div>
    </div>
  )
}

/**
 * Segundo painel da aba de serviço: Configuração, Console e IA. O painel ativo
 * fica na aba. Serviço não salvo não tem console (o SSE é do serviço salvo) e a
 * IA só escreve arquivos de um serviço salvo em modo predefinição.
 */
export function ServiceSidePanel({ tab }: { tab: ServiceTab }) {
  const ws = useWorkspace()
  const t = useTextos()
  const c = t.ia.chat
  const { serviceId, vivo } = useEstadoDaAba(tab)
  const linhas = vivo.console.linhas.length
  const comErro = useMemo(() => vivo.console.linhas.some((l) => l.src === 'stderr'), [vivo.console.linhas])
  // A geração continua com o painel em outra aba: o gatilho da IA mostra que ela corre.
  const gerando = useChatDeIA(tab.id).geracao.fase === 'gerando'

  // Na escolha do primeiro uso a área é toda dos cartões (ActiveTabArea):
  // não há configuração nem console a mostrar.
  if (tab.escolhendo) return null

  // Vale o modo salvo, e não o do rascunho: a revisão lê o serviço salvo.
  const semIA = !tab.saved ? c.abaSalveAntes : tab.saved.mode !== 'preset' ? c.abaSoPredefinicao : null
  const painel: PainelDoServico = tab.painel === 'ia' && semIA ? 'config' : tab.painel

  return (
    <Tabs
      value={painel}
      onValueChange={(v) => ws.setServiceTab(tab.id, { painel: v as PainelDoServico })}
      className="flex h-full min-h-0 flex-col gap-0"
    >
      <div className="border-b px-3 py-2">
        <TabsList>
          <TabsTrigger value="config">{t.servicos.config.titulo}</TabsTrigger>
          <TabsTrigger value="console" disabled={!serviceId}>
            {t.servicos.config.console}
            {linhas > 0 && (
              <span
                className={cn(
                  'bg-muted-foreground/15 rounded px-1 font-mono text-[10px] tabular-nums',
                  comErro && 'bg-status-error/15 text-status-error',
                )}
              >
                {linhas}
              </span>
            )}
          </TabsTrigger>
          {/* O gatilho desligado não recebe o ponteiro: a dica do motivo fica no invólucro. */}
          <span title={semIA ?? undefined} className="flex h-full">
            <TabsTrigger value="ia" disabled={!!semIA} aria-description={semIA ?? undefined}>
              <Sparkles /> {c.aba}
              {gerando && <Loader2 className="size-3 animate-spin" aria-hidden />}
            </TabsTrigger>
          </span>
        </TabsList>
      </div>
      <TabsContent value="config" className="min-h-0 flex-1 overflow-y-auto p-3">
        <ServiceConfig tab={tab} />
      </TabsContent>
      <TabsContent value="console" className="min-h-0 flex-1 p-3">
        <ServiceConsole serviceId={serviceId} vivo={vivo} />
      </TabsContent>
      <TabsContent value="ia" className="min-h-0 flex-1">
        {!semIA && <ChatDoServico tab={tab} />}
      </TabsContent>
    </Tabs>
  )
}
