import { memo, useCallback, useMemo, useState } from 'react'
import { Bookmark, GitCompare, Loader2, Radio } from 'lucide-react'
import { toast } from 'sonner'
import { ResponseDiffDialog } from '@/components/response-diff-dialog'
import { ResponseView, type AbaDaResposta } from '@/components/response-view'
import { SaveExampleDialog } from '@/components/save-example-dialog'
import { ConsoleTabLabel, ScriptConsole } from '@/components/script-console'
import { TestResults, TestsTabLabel } from '@/components/test-results'
import { Button } from '@/components/ui/button'
import { useWorkspace } from '@/hooks/use-workspace'
import { useTextos } from '@/i18n'
import { motivoParaNaoSalvar } from '@/lib/api-examples'
import {
  barradaPeloScript,
  erroForaDaRequisicao,
  proximaAba,
  respostaParaExemplo,
} from '@/lib/resposta-da-aba'
import { ehRascunho } from '@/lib/tabs'
import type { KeyValue, ResponseCookie, ResponseModel, ScriptPhase } from '@/lib/types'

/** As abas que o painel acrescenta às fixas da resposta. */
const ABAS_EXTRAS = ['tests', 'console'] as const

/**
 * O painel de resposta de uma aba: liga o `ResponseView`, que só desenha, ao
 * workspace — levar um cookie para a requisição, mandar mensagem pela sessão,
 * guardar a resposta como exemplo, ir do erro de um script até ele.
 *
 * Recebe a resposta e o estado da execução, e não a aba inteira: a aba muda de
 * identidade a cada tecla digitada no editor ao lado, e com ela este painel
 * seria redesenhado sem que nada nele tivesse mudado.
 */
export const ResponsePanel = memo(function ResponsePanel({
  tabId,
  response,
  running,
  somenteLeitura = false,
}: {
  tabId: string
  response: ResponseModel | null
  running: boolean
  /**
   * A requisição é de uma coleção sincronizada com um arquivo: os exemplos
   * vêm do arquivo, e a resposta não vira exemplo novo.
   */
  somenteLeitura?: boolean
}) {
  const { updateDraft, setTabSection, sendMessage, endStream, applyServerRequest, draftOf } = useWorkspace()
  const t = useTextos()
  // A resposta que vai virar exemplo, montada no clique (ver respostaParaExemplo).
  const [salvarExemplo, setSalvarExemplo] = useState<ResponseModel | null>(null)
  const [diffAberto, setDiffAberto] = useState(false)

  // A aba aberta é do painel, mas acompanha cada resposta nova: fica a que
  // estava (quem lia os headers e reenviou quer continuar neles), e uma
  // requisição barrada pelo próprio script abre nos testes, onde está o motivo.
  // Ajustada durante o desenho, e não num efeito, para não haver um quadro com
  // a aba de antes.
  const [aba, setAba] = useState<{ id: string; de: ResponseModel | null }>(() => ({
    id: response ? proximaAba(undefined, response, ABAS_EXTRAS) : 'body',
    de: response,
  }))
  if (aba.de !== response) {
    setAba({ id: response ? proximaAba(aba.id, response, ABAS_EXTRAS) : aba.id, de: response })
  }
  const escolherAba = useCallback((id: string) => setAba((atual) => ({ ...atual, id })), [])

  /**
   * Leva um cookie da resposta para a aba Cookies da requisição, substituindo
   * o de mesmo nome. É o caminho de volta mais comum — logar, pegar a sessão e
   * mandá-la na próxima chamada — e sem isso ele seria feito na mão, copiando
   * o valor de um painel para o outro.
   */
  const usarCookie = useCallback(
    (cookie: ResponseCookie) => {
      updateDraft(tabId, (draft) => {
        const atuais = draft.cookies ?? []
        const linha: KeyValue = { key: cookie.name, value: cookie.value, enabled: true }
        const existente = atuais.findIndex((c) => c.key === cookie.name)
        return {
          cookies:
            existente >= 0
              ? atuais.map((c, i) => (i === existente ? { ...c, ...linha } : c))
              : [...atuais, linha],
        }
      })
      setTabSection(tabId, 'cookies')
      toast.success(t.resposta.painel.cookieVaiNaProxima(cookie.name))
    },
    [tabId, updateDraft, setTabSection, t],
  )

  const enviar = useCallback((texto: string) => sendMessage(tabId, texto), [tabId, sendMessage])
  const finalizarEnvio = useCallback(() => endStream(tabId), [tabId, endStream])

  /**
   * Do erro de um script até o editor dele. O erro pode ser de um script da
   * pasta ou da coleção, que rodam antes do da requisição: abrir o editor da
   * requisição nesse caso mostraria o código errado, e o aviso diz onde olhar.
   */
  const irParaScript = useCallback(
    (fase: ScriptPhase) => {
      const campo = fase === 'test' ? 'test' : 'preRequest'
      const dono = erroForaDaRequisicao(response, campo)
      if (dono) {
        toast.info(
          dono.level === 'folder'
            ? t.resposta.painel.erroNoScriptDaPasta(dono.name, t.navegacao.arvore.configurarPasta)
            : t.resposta.painel.erroNoScriptDaColecao(dono.name),
        )
        return
      }
      setTabSection(tabId, 'scripts', campo)
    },
    [response, tabId, setTabSection, t],
  )

  // Testes e console aparecem sempre numa resposta HTTP, mesmo vazios, como
  // no Postman: uma aba que some e volta conforme a execução tira do lugar
  // quem estava lendo, e o vazio explica que não houve teste.
  const abasExtras = useMemo<AbaDaResposta[] | undefined>(() => {
    if (!response) return undefined
    return [
      {
        id: 'tests',
        rotulo: <TestsTabLabel tests={response.tests} script={response.script} />,
        conteudo: (
          <TestResults
            tests={response.tests}
            script={response.script}
            onIrParaScript={irParaScript}
          />
        ),
      },
      {
        id: 'console',
        rotulo: <ConsoleTabLabel entries={response.console} />,
        conteudo: <ScriptConsole entries={response.console} />,
      },
    ]
  }, [response, irParaScript])

  // Guardar como exemplo só faz sentido para uma resposta HTTP de uma
  // requisição salva; o diálogo explica os outros casos, mas um botão que só
  // leva a uma recusa não precisa estar na tela.
  const podeSalvarExemplo =
    !somenteLeitura &&
    response !== null &&
    !running &&
    !ehRascunho(tabId) &&
    !barradaPeloScript(response) &&
    motivoParaNaoSalvar(response) === null
  const podeComparar =
    response !== null && !running && !response.stream && !response.webSocket && Boolean(response.status)
  const acoes = useMemo(
    () =>
      podeSalvarExemplo || podeComparar ? (
        <>
          {podeComparar && (
            <Button
              variant="ghost"
              size="xs"
              onClick={() => setDiffAberto(true)}
              title={t.resposta.diff.comparar}
              className="text-muted-foreground hover:text-foreground -my-1"
            >
              <GitCompare /> <span className="@max-[45rem]:sr-only">{t.resposta.diff.comparar}</span>
            </Button>
          )}
          {podeSalvarExemplo && (
            <Button
              variant="ghost"
              size="xs"
              onClick={() => {
                if (response) setSalvarExemplo(respostaParaExemplo(response, draftOf(tabId)))
              }}
              // Num painel estreito (a resposta ao lado) sobra só o ícone: escrito,
              // o botão não cabe ao lado do status e da conexão com TLS. O contêiner
              // é a linha do status, do ResponseView; o nome continua lá para o
              // leitor de tela.
              title={t.resposta.painel.salvarComoExemplo}
              className="text-muted-foreground hover:text-foreground -my-1"
            >
              <Bookmark /> <span className="@max-[45rem]:sr-only">{t.resposta.painel.salvarComoExemplo}</span>
            </Button>
          )}
        </>
      ) : undefined,
    [podeSalvarExemplo, podeComparar, response, draftOf, tabId, t],
  )

  if (running && !response) {
    return (
      <Centered>
        <Loader2 className="text-muted-foreground size-5 animate-spin" />
        <p className="text-muted-foreground text-sm">{t.resposta.painel.enviando}</p>
      </Centered>
    )
  }
  if (!response) {
    return (
      <Centered>
        <Radio className="text-muted-foreground/50 size-6" />
        <p className="text-muted-foreground text-sm">{t.resposta.painel.vazio}</p>
      </Centered>
    )
  }
  return (
    <>
      <ResponseView
        response={response}
        running={running}
        onUseCookie={usarCookie}
        onSend={enviar}
        onEndStream={response.grpc ? finalizarEnvio : undefined}
        canSend={response.grpc?.streamType !== 'server_streaming'}
        abasExtras={abasExtras}
        aba={aba.id}
        onAba={escolherAba}
        acoes={acoes}
      />
      <SaveExampleDialog
        open={salvarExemplo !== null}
        onOpenChange={(aberto) => {
          if (!aberto) setSalvarExemplo(null)
        }}
        requestId={tabId}
        response={salvarExemplo}
        onSaved={(request) => {
          applyServerRequest(request)
          setTabSection(tabId, 'examples')
        }}
      />
      <ResponseDiffDialog
        open={diffAberto}
        onOpenChange={setDiffAberto}
        response={response}
        requestId={tabId}
        examples={draftOf(tabId)?.examples}
      />
    </>
  )
})

function Centered({ children }: { children: React.ReactNode }) {
  return <div className="flex h-full flex-col items-center justify-center gap-2 p-6">{children}</div>
}
