import { useId, useMemo, useState, type ClipboardEvent } from 'react'
import {
  Ban,
  ChevronDown,
  CodeXml,
  ExternalLink,
  Gauge,
  Loader2,
  Plug,
  RotateCcw,
  Save,
  Send,
  Server,
  Unplug,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import { AuthEditor } from '@/components/auth-editor'
import { BenchmarkDialog } from '@/components/benchmark-dialog'
import { BodyEditor } from '@/components/body-editor'
import { BodyGenerateDialog } from '@/components/body-generate-dialog'
import { CodegenDialog } from '@/components/codegen-dialog'
import { ExamplesPanel } from '@/components/examples-panel'
import { FlowUntilButton } from '@/components/flow-until-button'
import { GRPCEditor } from '@/components/grpc-editor'
import { CookieJar } from '@/components/cookie-jar'
import { PathVarsEditor } from '@/components/path-vars-editor'
import { ProtocolPicker } from '@/components/protocol-picker'
import { RequestDocs } from '@/components/request-docs'
import { ResponseView } from '@/components/response-view'
import { ScriptsEditor } from '@/components/scripts-editor'
import { SeloSincronizada } from '@/components/sync-banner'
import { TrustBanner } from '@/components/trust-banner'
import { VarInput } from '@/components/var-input'
import { KeyValueEditor } from '@/components/key-value-editor'
import { RunOptionsEditor } from '@/components/run-options-editor'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useWorkspace } from '@/hooks/use-workspace'
import { reportError } from '@/hooks/workspace/feedback'
import { useHerancaDeAuth } from '@/hooks/workspace/use-heranca'
import { useTextos } from '@/i18n'
import { analisarDestinoDoMock, aplicarAlvoDoMock, type DestinoDoMock } from '@/lib/alvo-do-mock'
import { apiPortable, pareceCurl } from '@/lib/api-portable'
import { camposDoCurl } from '@/lib/curl-colado'
import { aplicarCorpoGerado, temSpecDeCorpo } from '@/lib/gerar-corpo-ia'
import { sugestaoGraphQL } from '@/lib/graphql-body'
import { contarPathVars } from '@/lib/path-vars'
import { aplicarProtocolo, protocoloDaRequisicao, type Protocolo } from '@/lib/protocolo'
import { camposDaURL, urlComQuery } from '@/lib/query'
import { errosDoScriptDaRequisicao } from '@/lib/resposta-da-aba'
import { temScript } from '@/lib/script-results'
import { temEdicaoLocal } from '@/lib/sincronizada'
import { isDirty, type Tab } from '@/lib/tabs'
import {
  HTTP_METHODS,
  colecaoConfiavel,
  colecaoSomenteLeitura,
  overrideCount,
  type Body,
  type Mock,
  type RequestSection,
  type ResponseModel,
  type VariavelEmVigor,
} from '@/lib/types'
import { cn } from '@/lib/utils'

/**
 * Um exemplo aberto na lista: o mesmo painel de uma resposta, sem os cookies
 * (que o exemplo não guarda à parte) e sem o Enviado (dele só há o método e a
 * URL, que a lista já mostra). Fora do componente, para ser estável.
 */
const verExemplo = (response: ResponseModel) => (
  <ResponseView response={response} ocultar={['cookies', 'request']} />
)

/**
 * Os verbos do seletor. Um verbo fora da lista — PURGE, PROPFIND, vindo de uma
 * coleção do Postman ou de um `curl -X` — entra no fim: sem ele o seletor
 * ficaria em branco, escondendo o que vai ser enviado.
 */
function metodosDoSeletor(atual: string): readonly string[] {
  return !atual || (HTTP_METHODS as readonly string[]).includes(atual)
    ? HTTP_METHODS
    : [...HTTP_METHODS, atual]
}

/** Conta apenas as linhas ativas, que é o que de fato vai na requisição. */
function activeCount(items: { enabled: boolean; key: string }[]): number {
  return items.filter((i) => i.enabled && i.key.trim()).length
}

/** Quanto o corpo tem de conteúdo, para o contador da aba. */
function contarCorpo(body: Body): number {
  switch (body.mode) {
    case 'none':
      return 0
    case 'raw':
      return body.raw ? 1 : 0
    case 'binary':
      return body.fileId ? 1 : 0
    case 'graphql':
      return body.graphql?.query ? 1 : 0
    case 'grpc':
      return body.grpc?.service || body.grpc?.method || body.grpc?.payload ? 1 : 0
    default:
      return activeCount(body.fields ?? [])
  }
}

export function RequestPanel({ tab }: { tab: Tab }) {
  const ws = useWorkspace()
  const t = useTextos()
  const p = t.requisicao.painel
  const { draft } = tab
  const dirty = useMemo(() => isDirty(tab), [tab])

  const update = (patch: Parameters<typeof ws.updateDraft>[1]) => ws.updateDraft(tab.id, patch)
  const [codigoAberto, setCodigoAberto] = useState(false)
  const [benchmarkAberto, setBenchmarkAberto] = useState(false)
  const [gerarCorpoAberto, setGerarCorpoAberto] = useState(false)
  // O campo de URL: o alvo estável do foco depois de "Restaurar do arquivo",
  // cujo botão some com a edição local que ele descarta.
  const idDaUrl = useId()

  // De quem vem a autenticação em "herdar": as pastas acima e a coleção.
  const heranca = useHerancaDeAuth(draft.collectionId, draft.folderId)
  const colecao = ws.collections.find((c) => c.id === draft.collectionId) ?? null
  const confiavel = colecaoConfiavel(colecao)
  // Numa coleção sincronizada com um arquivo a requisição é do arquivo: os
  // campos continuam editáveis, mas como rascunho para o envio — nada disso se
  // salva. Nome e descrição, que não mudam o envio, viram texto.
  const sincronizada = colecaoSomenteLeitura(colecao)
  const doArquivo = sincronizada && tab.saved !== null
  const edicaoLocal = doArquivo && temEdicaoLocal(tab)
  const s = t.nucleo.sincronizada
  // Só o erro que veio do script desta requisição marca linha no editor; o de
  // uma pasta ou da coleção apareceria no lugar errado.
  const errosDoScript = useMemo(() => errosDoScriptDaRequisicao(tab.response, t), [tab.response, t])

  // Leituras com guarda porque testes de desenho raso usam um Proxy que
  // devolve função para propriedades não definidas no mock de workspace.
  const listaDeMocks = Array.isArray(ws.mocks) ? ws.mocks : SEM_MOCKS
  const listaDeServicos = useMemo(
    () => (Array.isArray(ws.servicos) ? ws.servicos.map((s) => s.service) : []),
    [ws.servicos],
  )
  const variaveisDaColecao =
    draft.collectionId === ws.activeCollectionId && Array.isArray(ws.variables)
      ? ws.variables
      : SEM_VARIAVEIS

  const destinoDoMock = useMemo(
    () =>
      analisarDestinoDoMock({
        req: draft,
        mockServer: ws.mockServer,
        mocks: listaDeMocks,
        servicos: listaDeServicos,
        variaveis: variaveisDaColecao,
      }),
    [draft, ws.mockServer, listaDeMocks, listaDeServicos, variaveisDaColecao],
  )

  const selecionarDestinoMock = (alvo: string | null) => {
    update((atual) => {
      const headers = aplicarAlvoDoMock(atual.headers, alvo)
      return headers === null ? {} : { headers }
    })
  }

  /**
   * Um comando cURL colado no campo de URL vira a requisição: é o atalho de
   * quem copia o exemplo de uma documentação. Quem interpreta o comando é o
   * servidor, o mesmo da importação; daqui só sai o que a aba troca.
   */
  const colarNaURL = (e: ClipboardEvent<HTMLInputElement>) => {
    const texto = e.clipboardData.getData('text')
    if (!pareceCurl(texto)) return
    e.preventDefault()
    apiPortable
      .importarCurl(texto)
      .then(({ request, warnings }) => {
        update((atual) => camposDoCurl(atual, request))
        if (warnings?.length) {
          toast.warning(p.curlIncompleto, {
            // Um aviso por linha: juntos num parágrafo só, ninguém os lê no
            // tempo do toast.
            description:
              warnings.length === 1 ? (
                warnings[0]
              ) : (
                <ul className="list-disc space-y-1 pl-4">
                  {warnings.map((aviso, i) => (
                    <li key={i}>{aviso}</li>
                  ))}
                </ul>
              ),
            duration: 12000,
          })
        } else {
          toast.success(p.curlConvertido)
        }
      })
      .catch((err: unknown) => {
        reportError(err, p.curlIlegivel)
      })
  }

  const bodyCount = contarCorpo(draft.body)
  const podeGerarCorpo = tab.saved !== null && temSpecDeCorpo(draft.contract)
  // O protocolo é lido da própria requisição, e não de um campo à parte: o
  // seletor ao lado do nome o mostra e, na troca, edita a requisição.
  const protocolo = protocoloDaRequisicao(draft)
  // Uma URL ws:// muda o que a aba faz: em vez de mandar e esperar, ela abre
  // uma sessão e fica ouvindo.
  const socket = protocolo === 'websocket'
  const ehGRPCMode = protocolo === 'grpc'
  const grpcStreaming =
    ehGRPCMode && tab.grpcStreamType !== undefined && tab.grpcStreamType !== 'unary'
  const modoSessao = socket || grpcStreaming

  const trocarProtocolo = (alvo: Protocolo) => {
    const mudanca = aplicarProtocolo(draft, alvo)
    if (mudanca === null) {
      toast.info(t.requisicao.protocolo.urlComVariavel, {
        description:
          alvo === 'grpc'
            ? t.requisicao.protocolo.urlComVariavelDicaGRPC
            : t.requisicao.protocolo.urlComVariavelDica,
      })
      return
    }
    if (Object.keys(mudanca).length > 0) update(mudanca)
    // A consulta/chamada se escreve no Body: quem escolheu GraphQL ou gRPC já a encontra aberta.
    if (alvo === 'graphql' || alvo === 'grpc') ws.setTabSection(tab.id, 'body')
  }

  const secaoEfetiva: RequestSection =
    ehGRPCMode &&
    (tab.section === 'params' ||
      tab.section === 'cookies' ||
      tab.section === 'examples' ||
      (tab.section === 'scripts' && grpcStreaming))
      ? 'body'
      : tab.section

  /** Depois da troca o que falta é o endereço: o foco vai para o fim dele. */
  const focarURL = () => {
    const campo = document.getElementById(idDaUrl)
    campo?.focus()
    if (campo instanceof HTMLInputElement) {
      // No próximo quadro: o valor novo (o `ws://` da troca) já está no campo.
      requestAnimationFrame(() => campo.setSelectionRange(campo.value.length, campo.value.length))
    }
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex flex-col gap-2 border-b p-3">
        {/* Na requisição do arquivo, quebra de linha em vez de esconder: num
            editor estreito o selo, o "alterada" e o Restaurar descem para a
            linha de baixo. Só nela: nas outras o campo do nome encolhe para dar
            lugar ao "não salva". Se quebrasse, o selo iria para uma linha nova,
            e o editor pularia na primeira tecla de cada edição. */}
        <div className={cn('flex items-center gap-x-2 gap-y-1', doArquivo && 'flex-wrap')}>
          <ProtocolPicker value={protocolo} onChange={trocarProtocolo} focarDepois={focarURL} />
          {doArquivo ? (
            <span className="max-w-full min-w-0 truncate px-1 text-sm leading-7 font-medium">{draft.name}</span>
          ) : (
            <Input
              value={draft.name}
              onChange={(e) => update({ name: e.target.value })}
              placeholder={p.nomePlaceholder}
              aria-label={p.nomePlaceholder}
              // Da largura do nome, para o "não salva" ficar encostado nele.
              className="h-7 w-auto max-w-md min-w-12 [field-sizing:content] border-0 text-ellipsis bg-transparent px-1 text-sm font-medium shadow-none focus-visible:ring-1"
            />
          )}
          {sincronizada && colecao?.source && <SeloSincronizada arquivo={colecao.source.path} />}
          {edicaoLocal ? (
            <>
              <Badge variant="secondary" className="max-w-full text-[10px]" title={s.alteradaDica}>
                <span className="truncate">{s.alterada}</span>
              </Badge>
              <Button
                variant="ghost"
                size="xs"
                className="max-w-full"
                onClick={() => {
                  ws.restoreFromFile(tab.id)
                  document.getElementById(idDaUrl)?.focus()
                }}
                title={s.restaurarDica}
              >
                <RotateCcw /> <span className="truncate">{s.restaurar}</span>
              </Button>
            </>
          ) : (
            dirty &&
            !doArquivo && (
              <Badge variant="secondary" className="text-[10px]">
                {t.comum.estados.naoSalva}
              </Badge>
            )
          )}
        </div>

        {/* Os botões descem juntos para a linha de baixo quando o método e a URL
            ficariam com menos de 24rem ao lado deles. É a largura que falta, e não
            uma medida fixa do painel, porque os botões variam: "Executar fluxo"
            só existe em requisição de fluxo, e os rótulos mudam com a língua. */}
        <div className="flex flex-wrap items-center gap-2">
          <div className="flex min-w-0 grow basis-96 items-center gap-2">
            {socket ? (
              <div
                className="method-color border-input flex h-9 w-[7.5rem] shrink-0 items-center justify-center rounded-md border font-mono text-xs font-bold"
                data-method="WS"
                title={p.metodoWebSocket}
              >
                WS
              </div>
            ) : ehGRPCMode ? (
              <div
                className="method-color border-input flex h-9 w-[7.5rem] shrink-0 items-center justify-center rounded-md border font-mono text-xs font-bold"
                data-method="gRPC"
                title={p.metodoGRPC}
              >
                gRPC
              </div>
            ) : (
              <Select value={draft.method} onValueChange={(v) => update({ method: v })}>
                <SelectTrigger
                  className="method-color w-[7.5rem] font-mono text-xs font-bold"
                  data-method={draft.method}
                  aria-label={t.comum.campos.metodo}
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {metodosDoSeletor(draft.method).map((m) => (
                    <SelectItem key={m} value={m}>
                      <span className="method-color font-mono text-xs font-bold" data-method={m}>
                        {m}
                      </span>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}

            <VarInput
              id={idDaUrl}
              value={draft.url}
              // A URL é a fonte enquanto se digita nela; a query e as variáveis
              // de caminho acompanham. O caminho inverso está na aba Params.
              onChange={(url) => update(camposDaURL(url, draft))}
              onPaste={colarNaURL}
              onKeyDown={(e) => {
                if (e.key !== 'Enter') return
                // Marcada como tratada: com Ctrl/Cmd, o atalho global de enviar
                // também veria a tecla, e a requisição sairia duas vezes.
                e.preventDefault()
                void ws.runTab(tab.id, grpcStreaming ? { grpcStreaming: true } : undefined)
              }}
              placeholder={ehGRPCMode ? p.urlPlaceholderGRPC : p.urlPlaceholder}
              aria-label={t.comum.campos.url}
              spellCheck={false}
              className="flex-1 font-mono text-xs"
            />
          </div>

          <div className="flex flex-wrap items-center gap-1.5">
            {/* Enquanto corre, o botão vira o de desistir: numa resposta comum isso
                cancela a espera, e num fluxo SSE é o único jeito de terminá-lo,
                já que ele fica aberto até alguém fechar. */}
            {tab.running ? (
              <Button
                variant="destructive"
                onClick={() => ws.stopTab(tab.id)}
                // A largura do Enviar com a seta, que ele substitui: outra faria
                // os botões ao lado andarem, ou a linha quebrar, a cada envio.
                className={modoSessao ? 'min-w-[7rem]' : 'min-w-[8.5rem]'}
              >
                {modoSessao ? <Unplug /> : <Loader2 className="animate-spin" />}
                {modoSessao ? p.desconectar : t.comum.acoes.parar}
              </Button>
            ) : modoSessao ? (
              <Button
                onClick={() =>
                  void ws.runTab(tab.id, grpcStreaming ? { grpcStreaming: true } : undefined)
                }
                className="min-w-[7rem]"
              >
                <Plug /> {p.conectar}
              </Button>
            ) : (
              // Um botão dividido: o clique comum envia, a seta guarda o envio
              // sem scripts — o jeito de saber se o defeito está na API ou num
              // script da coleção, da pasta ou da requisição, sem apagá-los.
              <div className="flex">
                <Button
                  onClick={() => void ws.runTab(tab.id)}
                  title={p.enviarDica}
                  className="min-w-[6rem] rounded-r-none"
                >
                  <Send /> {t.comum.acoes.enviar}
                </Button>
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button
                      className="border-primary-foreground/20 rounded-l-none border-l px-2"
                      aria-label={p.maisFormasDeEnviar}
                      title={p.maisFormasDeEnviar}
                    >
                      <ChevronDown className="size-3.5" />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end" className="w-64">
                    <DropdownMenuItem
                      onSelect={() => void ws.runTab(tab.id, { skipScripts: true })}
                      className="flex-col items-start gap-0.5"
                    >
                      <span className="flex items-center gap-2 font-medium">
                        <Ban className="size-4" /> {p.enviarSemScripts}
                      </span>
                      <span className="text-muted-foreground text-xs">
                        {p.enviarSemScriptsDica}
                      </span>
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </div>
            )}

            {/* Ao lado do Enviar porque é a mesma pergunta — "executa isto" —,
                com o caminho que a alimenta rodando antes. Um socket não entra em
                fluxo: os passos vão pelo runner HTTP. */}
            {!modoSessao && <FlowUntilButton tab={tab} />}

            <Button
              variant="outline"
              size="icon"
              onClick={() => setCodigoAberto(true)}
              aria-label={p.codigo}
              title={p.gerarCodigoDica}
            >
              <CodeXml />
            </Button>

            {!modoSessao && (
              <Button
                variant="outline"
                size="icon"
                onClick={() => setBenchmarkAberto(true)}
                aria-label={p.benchmark}
                title={p.benchmarkDica}
              >
                <Gauge />
              </Button>
            )}

            {sincronizada ? (
              // Desligado, e não escondido: quem procura o Salvar encontra o
              // motivo. Desligado por aria-disabled, e não por `disabled`: o
              // botão continua no Tab, a dica (title) chega ao leitor de tela e,
              // acionado, só diz por que não salva (saveTab recusa com o aviso).
              <Button
                variant="outline"
                size="icon"
                aria-disabled="true"
                aria-label={t.comum.acoes.salvar}
                onClick={() => void ws.saveTab(tab.id)}
                title={tab.saved ? s.acaoBloqueada : s.rascunhoNaoSalvavel}
                className="aria-disabled:cursor-not-allowed aria-disabled:opacity-50"
              >
                <Save />
              </Button>
            ) : (
              <Button
                variant="outline"
                size="icon"
                aria-label={t.comum.acoes.salvar}
                onClick={() => void ws.saveTab(tab.id)}
                disabled={!dirty}
                title={p.salvarDica}
              >
                <Save />
              </Button>
            )}
          </div>
        </div>

        {destinoDoMock && (
          <BarraDestinoDoMock
            destino={destinoDoMock}
            servidorNoAr={Boolean(ws.mockServer?.running)}
            onSelecionar={selecionarDestinoMock}
            onAbrir={(efetivo) => {
              if (efetivo.tipo === 'mock') ws.openMock(efetivo.mock)
              else void ws.openService(efetivo.servico.id)
            }}
            onLigarServidor={() => void ws.applyMockServer({ enabled: true })}
          />
        )}
      </div>

      {/* O que está na tela, salvo ou não: vale também para um rascunho. */}
      <CodegenDialog
        open={codigoAberto}
        onOpenChange={setCodigoAberto}
        name={draft.name}
        requestId={tab.id}
        draft={draft}
        environments={ws.environments}
        environmentId={ws.activeEnvironmentId}
      />

      {!modoSessao && (
        <BenchmarkDialog
          open={benchmarkAberto}
          onOpenChange={setBenchmarkAberto}
          name={draft.name}
          requestId={tab.id}
          draft={draft}
          environments={ws.environments}
          environmentId={ws.activeEnvironmentId}
        />
      )}

      {podeGerarCorpo && draft.contract && (
        <BodyGenerateDialog
          key={tab.id}
          open={gerarCorpoAberto}
          onOpenChange={setGerarCorpoAberto}
          requestId={tab.id}
          requestName={draft.name}
          contract={draft.contract}
          onApplied={(res) => update((atual) => aplicarCorpoGerado(atual, res))}
        />
      )}

      <Tabs
        // Controlado pela aba, e não pelo componente: o painel é uma instância
        // só para todas as abas, então um estado interno seria compartilhado.
        value={secaoEfetiva}
        onValueChange={(v) => ws.setTabSection(tab.id, v as RequestSection)}
        className="min-h-0 flex-1 gap-0"
      >
        {/* A largura máxima desconta a margem: sem isso a lista passaria da
            borda do painel em vez de rolar dentro dele. */}
        <TabsList className="mx-3 mt-3 max-w-[calc(100%-1.5rem)] self-start">
          {!ehGRPCMode && (
            <TabsTrigger value="params">
              Params{' '}
              <CountBadge count={activeCount(draft.query) + contarPathVars(draft.pathVariables)} />
            </TabsTrigger>
          )}
          <TabsTrigger value="headers">
            {ehGRPCMode ? t.requisicao.grpc.abaMetadata : 'Headers'}{' '}
            <CountBadge count={activeCount(draft.headers)} />
          </TabsTrigger>
          {!ehGRPCMode && (
            <TabsTrigger value="cookies">
              Cookies <CountBadge count={activeCount(draft.cookies ?? [])} />
            </TabsTrigger>
          )}
          <TabsTrigger value="body">
            {ehGRPCMode ? t.requisicao.grpc.abaMensagem : 'Body'}{' '}
            <CountBadge count={bodyCount} />
          </TabsTrigger>
          <TabsTrigger value="auth">
            Auth
            {draft.auth.type !== 'none' && draft.auth.type !== 'inherit' && <Dot />}
          </TabsTrigger>
          {!grpcStreaming && (
            <TabsTrigger value="scripts">
              Scripts {temScript(draft.scripts) && <Dot />}
            </TabsTrigger>
          )}
          <TabsTrigger value="options">
            {p.abaOpcoes} <CountBadge count={overrideCount(draft.options)} />
          </TabsTrigger>
          {!ehGRPCMode && (
            <TabsTrigger value="examples">
              {t.comum.termos.exemplos} <CountBadge count={draft.examples?.length ?? 0} />
            </TabsTrigger>
          )}
          <TabsTrigger value="docs">
            Docs {(draft.description ?? '').trim() !== '' && <Dot />}
          </TabsTrigger>
        </TabsList>

        <div className="flex min-h-0 flex-1 flex-col overflow-y-auto p-3">
          <TabsContent value="params" className="flex flex-col gap-4">
            <KeyValueEditor
              items={draft.query}
              onChange={(query) => update({ query, url: urlComQuery(draft.url, query) })}
              keyPlaceholder={t.requisicao.secoes.parametro}
              emptyHint={t.requisicao.secoes.semParametros}
            />
            {/* Só aparece com um `:nome` no caminho; as linhas seguem a URL. */}
            <PathVarsEditor
              items={draft.pathVariables ?? []}
              onChange={(pathVariables) => update({ pathVariables })}
            />
          </TabsContent>

          <TabsContent value="headers">
            <KeyValueEditor
              items={draft.headers}
              onChange={(headers) => update({ headers })}
              keyPlaceholder={ehGRPCMode ? t.requisicao.grpc.metadataChave : 'Header'}
              emptyHint={
                ehGRPCMode ? t.requisicao.grpc.semMetadata : t.requisicao.secoes.semHeaders
              }
            />
          </TabsContent>

          <TabsContent value="cookies" className="flex flex-col gap-3">
            {(draft.cookies ?? []).length > 0 && (
              <p className="text-muted-foreground text-xs">
                {t.requisicao.secoes.cookiesExplicacao(<code className="font-mono">Cookie</code>)}
              </p>
            )}
            <KeyValueEditor
              items={draft.cookies ?? []}
              onChange={(cookies) => update({ cookies })}
              keyPlaceholder="Cookie"
              emptyHint={t.requisicao.secoes.semCookies}
            />

            <CookieJar
              collectionId={draft.collectionId}
              ligado={draft.options?.cookieJar ?? ws.runOptionsOf(draft.collectionId).cookieJar}
              response={tab.response}
            />
          </TabsContent>

          <TabsContent value="body" className="min-h-0">
            {socket ? (
              <p className="text-muted-foreground px-1 py-4 text-center text-sm">
                {t.requisicao.secoes.webSocketSemCorpo}
              </p>
            ) : ehGRPCMode ? (
              <GRPCEditor
                key={tab.id}
                draft={draft}
                collectionId={draft.collectionId}
                environmentId={ws.activeEnvironmentId ?? undefined}
                onChange={(grpc) => update({ body: { ...draft.body, mode: 'grpc', grpc } })}
                onStreamTypeChange={(st) => ws.setTabGRPCStreamType(tab.id, st)}
              />
            ) : (
              <BodyEditor
                body={draft.body}
                onChange={(body) => update({ body })}
                // A forma de função lê o rascunho já com o corpo novo: o
                // método e o Content-Type sugeridos dependem dele.
                onGraphQLChosen={() => update((d) => sugestaoGraphQL(d) ?? {})}
                onGenerateWithAI={podeGerarCorpo ? () => setGerarCorpoAberto(true) : undefined}
              />
            )}
          </TabsContent>

          <TabsContent value="auth">
            <AuthEditor
              // A chave recomeça o bloco de token do OAuth 2.0 a cada aba.
              key={tab.id}
              auth={draft.auth}
              onChange={(auth) => update({ auth })}
              idPrefix="req-auth"
              heranca={heranca}
              collectionId={draft.collectionId}
              environmentId={ws.activeEnvironmentId ?? undefined}
            />
          </TabsContent>

          <TabsContent value="scripts" className="flex min-h-0 flex-col gap-2">
            {colecao && !confiavel && (
              <TrustBanner
                compacto
                nome={colecao.name}
                onTrust={() => ws.trustCollection(colecao.id)}
              />
            )}
            {/* O editor ocupa a altura do pai, como o corpo em modo raw. O
                mínimo cabe na divisão padrão: maior que ela, a lista de erros,
                no pé do editor, ficaria fora da vista. */}
            <div className="min-h-[14rem] flex-1">
              <ScriptsEditor
                key={tab.id}
                value={draft.scripts}
                onChange={(scripts) => update({ scripts })}
                nivel="request"
                idPrefix={`req-${tab.id}-scripts`}
                erros={errosDoScript}
                aba={tab.scriptPhase}
                onAba={(fase) => ws.setTabSection(tab.id, 'scripts', fase)}
              />
            </div>
          </TabsContent>

          <TabsContent value="options" className="flex flex-col gap-3">
            <p className="text-muted-foreground text-xs">
              {t.requisicao.secoes.opcoesExplicacao}
            </p>
            <RunOptionsEditor
              value={draft.options ?? {}}
              effective={ws.runOptionsOf(draft.collectionId)}
              onChange={(patch) => update({ options: { ...draft.options, ...patch } })}
              allowInherit
              idPrefix={`req-${tab.id}`}
            />
          </TabsContent>

          <TabsContent value="examples">
            <ExamplesPanel
              // Um rascunho não tem onde guardar exemplo: o painel explica.
              requestId={tab.saved ? tab.id : null}
              examples={draft.examples ?? []}
              somenteLeitura={sincronizada}
              onChanged={ws.applyServerRequest}
              onMockCreated={() => void ws.reloadMocks()}
              // O servidor mock que o provider conhece é o da coleção ativa: só
              // vale para uma requisição dela. Desligado, o aviso de "mock
              // criado" diz que falta ligá-lo.
              servidorMockDesligado={
                ws.mockServer && ws.mockServer.collectionId === draft.collectionId ? !ws.mockServer.running : undefined
              }
              renderResponse={verExemplo}
            />
          </TabsContent>

          <TabsContent value="docs" className="min-h-0">
            <RequestDocs
              // O modo inicial (prévia ou edição) é decidido por aba.
              key={tab.id}
              value={draft.description ?? ''}
              onChange={(description) => update({ description })}
              somenteLeitura={doArquivo}
            />
          </TabsContent>
        </div>
      </Tabs>
    </div>
  )
}

function CountBadge({ count }: { count: number }) {
  if (count === 0) return null
  return (
    <span className="bg-muted-foreground/15 rounded px-1 font-mono text-[10px] tabular-nums">
      {count}
    </span>
  )
}

function Dot() {
  return <span className={cn('bg-primary size-1.5 rounded-full')} />
}

const SEM_MOCKS: readonly Mock[] = []
const SEM_VARIAVEIS: readonly VariavelEmVigor[] = []
const PREFIXO_ALVO_MOCK = 'alvo:'

/**
 * Barra compacta abaixo da URL quando a requisição aponta para o servidor mock
 * da coleção: permite escolher o mock ou serviço de destino sem editar o
 * header `X-Resqui-Mock` manualmente.
 */
function BarraDestinoDoMock({
  destino,
  servidorNoAr,
  onSelecionar,
  onAbrir,
  onLigarServidor,
}: {
  destino: DestinoDoMock
  servidorNoAr: boolean
  onSelecionar: (alvo: string | null) => void
  onAbrir: (efetivo: NonNullable<DestinoDoMock['efetivo']>) => void
  onLigarServidor: () => void
}) {
  const t = useTextos()
  const d = t.requisicao.destinoMock
  const temOpcoes =
    destino.mocksDaRota.length > 0 || destino.servicosDoCaminho.length > 0 || destino.forcado !== null

  const rotuloPadrao = () => {
    switch (destino.padrao.tipo) {
      case 'mock':
        return d.automaticoCom(destino.padrao.mock.name.trim() || destino.padrao.mock.path)
      case 'servico':
        return d.automaticoCom(destino.padrao.servico.name)
      case 'proxy':
        return d.automaticoCom(d.proxyFallback)
      default:
        return d.automatico
    }
  }

  const valorSelecionado = destino.forcado ? `${PREFIXO_ALVO_MOCK}${destino.forcado}` : 'auto'
  const rotuloSelecionado = (() => {
    if (!destino.forcado) return rotuloPadrao()
    const mock = destino.mocksDaRota.find((m) => m.name.trim() === destino.forcado)
    if (mock) return d.mockComTipo(mock.name, mock.kind === 'code' ? d.codigo : String(mock.status))
    const svc = destino.servicosDoCaminho.find((s) => s.name.trim() === destino.forcado)
    if (svc) return d.servicoEm(svc.name, svc.pathPrefix)
    return d.foraDaRota(destino.forcado)
  })()

  return (
    <div className="bg-muted/30 flex flex-wrap items-center gap-2 rounded-md border px-2.5 py-1.5 text-xs">
      <span className="flex shrink-0 items-center gap-1.5 font-medium">
        <span
          aria-hidden
          className={cn(
            'size-2 shrink-0 rounded-full',
            servidorNoAr ? 'bg-status-ok' : 'bg-muted-foreground/40',
          )}
        />
        <Server className="text-muted-foreground size-3.5 shrink-0" aria-hidden />
        <span>{d.rotulo}</span>
      </span>

      {temOpcoes ? (
        <div className="flex min-w-0 items-center gap-1">
          <Select
            value={valorSelecionado}
            onValueChange={(v) =>
              onSelecionar(v === 'auto' ? null : v.slice(PREFIXO_ALVO_MOCK.length))
            }
          >
            <SelectTrigger size="sm" aria-label={d.aria} className="h-7 max-w-80 min-w-44 text-xs">
              <SelectValue>{rotuloSelecionado}</SelectValue>
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="auto" className="text-xs">
                {rotuloPadrao()}
              </SelectItem>
              {destino.mocksDaRota.length > 0 && (
                <SelectGroup>
                  <SelectLabel>{d.grupoMocks}</SelectLabel>
                  {destino.mocksDaRota.map((m) => {
                    const nome = m.name.trim()
                    const tipo = m.kind === 'code' ? d.codigo : String(m.status)
                    return (
                      <SelectItem
                        key={m.id || `${nome}-${m.position}`}
                        value={`${PREFIXO_ALVO_MOCK}${nome}`}
                        className="text-xs"
                      >
                        {d.mockComTipo(nome, tipo)}
                      </SelectItem>
                    )
                  })}
                </SelectGroup>
              )}
              {destino.servicosDoCaminho.length > 0 && (
                <SelectGroup>
                  <SelectLabel>{d.grupoServicos}</SelectLabel>
                  {destino.servicosDoCaminho.map((s) => {
                    const nome = s.name.trim()
                    return (
                      <SelectItem
                        key={s.id || nome}
                        value={`${PREFIXO_ALVO_MOCK}${nome}`}
                        className="text-xs"
                      >
                        {d.servicoEm(nome, s.pathPrefix)}
                      </SelectItem>
                    )
                  })}
                </SelectGroup>
              )}
              {destino.foraDaRota && destino.forcado && (
                <SelectItem
                  value={`${PREFIXO_ALVO_MOCK}${destino.forcado}`}
                  className="text-status-warn text-xs"
                >
                  {d.foraDaRota(destino.forcado)}
                </SelectItem>
              )}
            </SelectContent>
          </Select>

          {destino.forcado !== null && (
            <Button
              variant="ghost"
              size="icon-xs"
              title={d.limparForcado}
              aria-label={d.limparForcado}
              onClick={() => onSelecionar(null)}
            >
              <X className="size-3.5" />
            </Button>
          )}
        </div>
      ) : (
        <span className="text-muted-foreground min-w-0 truncate">
          {destino.padrao.tipo === 'proxy'
            ? d.automaticoCom(d.proxyFallback)
            : destino.padrao.tipo === 'mock'
              ? d.automaticoCom(destino.padrao.mock.path)
              : d.semRotaAtiva(destino.metodo, destino.caminho)}
        </span>
      )}

      {destino.efetivo && (
        <Button
          variant="ghost"
          size="xs"
          onClick={() => destino.efetivo && onAbrir(destino.efetivo)}
          title={
            destino.efetivo.tipo === 'mock'
              ? d.abrirMock(destino.efetivo.mock.name || destino.efetivo.mock.path)
              : d.abrirServico(destino.efetivo.servico.name)
          }
        >
          <ExternalLink className="size-3" /> {d.abrir}
        </Button>
      )}

      {!servidorNoAr && (
        <span className="ml-auto flex shrink-0 items-center gap-1.5">
          <span className="text-muted-foreground">{d.servidorDesligado}</span>
          <Button variant="outline" size="xs" onClick={onLigarServidor}>
            {d.ligarServidor}
          </Button>
        </span>
      )}
    </div>
  )
}
