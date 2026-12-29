import { useCallback, useEffect, useRef, useState } from 'react'
import { Activity, Loader2, Sparkles } from 'lucide-react'
import { ChatDoMock } from '@/components/ai-chat'
import { CodeEditor } from '@/components/code-editor'
import { MockInspector } from '@/components/mock-inspector'
import { MockTryPanel } from '@/components/mock-try-panel'
import { Label } from '@/components/ui/label'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useChatDeIA } from '@/hooks/use-chat-de-ia'
import { useWorkspace } from '@/hooks/use-workspace'
import { useTextos } from '@/i18n'
import { api } from '@/lib/api'
import { mesmaAbaDoTeste } from '@/lib/sessao-do-teste'
import type { MockTab, PainelDoMock, TesteDoMock } from '@/lib/tabs'
import { mockComCodigo } from '@/lib/types'

/**
 * Segundo painel da aba de mock: "Testar" (mock com código) ou corpo da
 * resposta (resposta fixa), mais a aba IA. A escolha fica salva na aba.
 */
export function MockSidePanel({ tab }: { tab: MockTab }) {
  const { setMockTab } = useWorkspace()
  const t = useTextos()
  const comCodigo = mockComCodigo(tab.draft)
  // A geração continua com o painel no "Testar": o gatilho da IA mostra que ela corre.
  const gerando = useChatDeIA(tab.id).geracao.fase === 'gerando'
  return (
    <Tabs
      value={tab.painel ?? 'principal'}
      onValueChange={(v) => setMockTab(tab.id, { painel: v as PainelDoMock })}
      className="flex h-full min-h-0 flex-col gap-0"
    >
      <div className="border-b px-3 py-2">
        <TabsList>
          <TabsTrigger value="principal">{comCodigo ? t.fluxos.testeDeMock.titulo : t.fluxos.mock.corpo}</TabsTrigger>
          <TabsTrigger value="trafego">
            <Activity /> {t.fluxos.servidorMock.inspetor.aba}
          </TabsTrigger>
          <TabsTrigger value="ia">
            <Sparkles /> {t.ia.chat.aba}
            {gerando && <Loader2 className="size-3 animate-spin" aria-hidden />}
          </TabsTrigger>
        </TabsList>
      </div>
      <TabsContent value="principal" className="min-h-0 flex-1">
        {comCodigo ? <TestarNaAba tab={tab} /> : <CorpoDaResposta tab={tab} />}
      </TabsContent>
      <TabsContent value="trafego" className="min-h-0 flex-1 overflow-y-auto p-3">
        <MockInspector collectionId={tab.draft.collectionId} />
      </TabsContent>
      <TabsContent value="ia" className="min-h-0 flex-1">
        <ChatDoMock tab={tab} />
      </TabsContent>
    </Tabs>
  )
}

/** O corpo do mock de resposta fixa, com a linguagem pelo Content-Type. */
function CorpoDaResposta({ tab }: { tab: MockTab }) {
  const { updateMockDraft } = useWorkspace()
  const t = useTextos()
  const m = t.fluxos.mock
  return (
    <div className="flex h-full min-h-0 flex-col gap-2 p-3">
      {/* A aba já diz "Body": o rótulo é só para o leitor de tela. */}
      <Label htmlFor="mock-corpo" className="sr-only">
        {m.corpo}
      </Label>
      <CodeEditor
        id="mock-corpo"
        value={tab.draft.body ?? ''}
        onChange={(body) => updateMockDraft(tab.id, { body })}
        language={tab.draft.contentType?.includes('json') ? 'json' : 'plain'}
        placeholder={m.placeholderCorpo}
        className="min-h-40 flex-1"
      />
    </div>
  )
}

/**
 * O "Testar" do mock com código, com o pedido de exemplo e o resultado
 * guardados na aba (`tab.teste`): voltar à aba os encontra onde estavam.
 *
 * O teste em curso é do painel, e a área da aba não o remonta ao trocar de
 * aba de mock (nem ao salvar, para não tirar o foco de quem digita). Por isso
 * a sessão é contada aqui: outra aba na frente recomeça o painel — o que
 * corria é abandonado, e a resposta não vai parar na aba errada —, e o Salvar
 * que troca o id não. A resposta vai para o id da aba de agora.
 */
function TestarNaAba({ tab }: { tab: MockTab }) {
  const { setMockTest } = useWorkspace()
  const seed = useEstadoInicial(tab.draft.collectionId)

  const [sessao, setSessao] = useState({ id: tab.id, teste: tab.teste, n: 0 })
  // Ajustada durante o desenho, e não num efeito, para não haver um quadro
  // com o teste da aba anterior.
  if (sessao.id !== tab.id || sessao.teste !== tab.teste) {
    setSessao({ id: tab.id, teste: tab.teste, n: mesmaAbaDoTeste(sessao, tab) ? sessao.n : sessao.n + 1 })
  }

  const idDaAba = useRef(tab.id)
  useEffect(() => {
    idDaAba.current = tab.id
  }, [tab.id])
  const aoMudarOTeste = useCallback(
    (patch: Partial<TesteDoMock>) => setMockTest(idDaAba.current, patch),
    [setMockTest],
  )

  return (
    // O scroll-pt é a altura da linha do "Testar", presa no alto do painel:
    // voltar a um campo pelo teclado não o deixa debaixo dela.
    <div className="flex h-full min-h-0 scroll-pt-14 flex-col overflow-y-auto p-3">
      <MockTryPanel
        key={sessao.n}
        collectionId={tab.draft.collectionId}
        code={tab.draft.code ?? ''}
        method={tab.draft.method}
        path={tab.draft.path}
        seed={seed}
        idPrefixo="mock-teste"
        teste={tab.teste}
        onTeste={aoMudarOTeste}
        atalho
        tituloVisivel={false}
        className="rounded-none border-0 p-0"
      />
    </div>
  )
}

/**
 * O estado inicial dos mocks com código da coleção, de onde o "Testar" parte.
 * O da coleção ativa o workspace já tem; o de outra — a aba pode ser de um
 * mock que não é da coleção aberta — é lido do servidor. Enquanto a leitura
 * não chega (ou se ela falhar), vale o vazio, como no servidor.
 */
function useEstadoInicial(collectionId: string): string | undefined {
  const { mockServer } = useWorkspace()
  const daAtiva = mockServer?.collectionId === collectionId
  const [lido, setLido] = useState<{ collectionId: string; seed: string } | null>(null)

  useEffect(() => {
    if (daAtiva) return
    let vale = true
    api.mockServer
      .get(collectionId)
      .then((servidor) => {
        if (vale) setLido({ collectionId, seed: servidor.seed ?? '' })
      })
      .catch(() => {})
    return () => {
      vale = false
    }
  }, [collectionId, daAtiva])

  if (daAtiva) return mockServer?.seed
  return lido?.collectionId === collectionId ? lido.seed : undefined
}
