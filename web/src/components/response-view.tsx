import { memo, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { AlertTriangle, ArrowLeft, ChevronDown, ChevronUp, Filter, Lock, Search, Unlock, X } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { CodeBlock } from '@/components/code-block'
import { CopyButton } from '@/components/copy-button'
import { Input } from '@/components/ui/input'
import { SSEEvents } from '@/components/sse-events'
import { TimingButton } from '@/components/timing-breakdown'
import { WSMessages } from '@/components/ws-messages'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { buscarNoTexto, fatiarLinhaComOcorrencias } from '@/lib/busca-na-resposta'
import {
  formatBytes,
  isHtmlContent,
  isImageContent,
  isJsonContent,
  isXmlContent,
  prettyJson,
  prettyXml,
  statusTone,
  statusToneClass,
} from '@/lib/format'
import { formatarDataHora, formatarNumero, useTextos } from '@/i18n'
import { highlightDesativado, languageFor } from '@/lib/highlight'
import { avaliarJsonPath } from '@/lib/jsonpath'
import { temLinhaEnorme } from '@/lib/resposta-da-aba'
import type { Network, ResponseCookie, ResponseModel } from '@/lib/types'
import { cn } from '@/lib/utils'

/** Uma aba a mais no painel da resposta, entregue por quem o monta. */
export interface AbaDaResposta {
  /** Valor da aba. Não pode repetir o de uma das fixas (`AbaFixa`). */
  id: string
  /** O que vai no gatilho: o nome e, se fizer sentido, um contador. */
  rotulo: React.ReactNode
  /** Desenhado dentro de uma área com rolagem vertical própria. */
  conteudo: React.ReactNode
}

/**
 * Os valores das abas que o painel desenha sozinho. A primeira muda com o tipo
 * de resposta — corpo, eventos de um fluxo ou mensagens de uma sessão —, e as
 * outras três são sempre as mesmas.
 */
export type AbaFixa = 'body' | 'events' | 'messages' | 'headers' | 'cookies' | 'request'

export interface ResponseViewProps {
  response: ResponseModel
  /**
   * Há uma execução em curso. Numa resposta comum o painel esmaece, porque o
   * que está nele vai ser trocado; num fluxo ou sessão ele mostra "ao vivo".
   */
  running?: boolean
  /** Leva um cookie da resposta para a requisição. Ausente, o botão "Usar" some. */
  onUseCookie?: (cookie: ResponseCookie) => void
  /** Manda texto pela sessão de WebSocket que a resposta retrata. Ausente, o campo de escrever some. */
  onSend?: (texto: string) => void
  /** Finaliza o lado de envio do cliente em streams gRPC (half-close). */
  onEndStream?: () => void
  /** Permite ocultar o campo de envio em server streaming gRPC. */
  canSend?: boolean
  /**
   * Abas além das fixas, depois delas e na ordem dada — resultados de teste,
   * console. Passe uma lista estável (um `useMemo`): o painel só é redesenhado
   * quando alguma propriedade muda de identidade.
   */
  abasExtras?: AbaDaResposta[]
  /** Abas fixas que não têm o que mostrar onde o painel está sendo usado. */
  ocultar?: readonly ('cookies' | 'request')[]
  /**
   * A aba aberta, quando quem monta o painel quer decidir — abrir os testes
   * assim que um falha, por exemplo. Sem isto o painel cuida sozinho, e começa
   * pela primeira.
   */
  aba?: string
  onAba?: (id: string) => void
  /**
   * Ações sobre a resposta, desenhadas na linha do status — guardá-la como
   * exemplo, por exemplo. Ausente onde a resposta é só para ler.
   */
  acoes?: React.ReactNode
}

/**
 * Painel de resposta (status, tempo, tamanho, conexão e abas), desacoplado do
 * workspace para reúso em rodadas, exemplos e docs. Memoizado porque o realce
 * de corpos grandes é custoso e o pai redesenha a cada tecla no editor.
 */
export const ResponseView = memo(function ResponseView({
  response,
  running = false,
  onUseCookie,
  onSend,
  onEndStream,
  canSend = true,
  abasExtras,
  ocultar,
  aba,
  onAba,
  acoes,
}: ResponseViewProps) {
  const t = useTextos()
  const headerCount = Object.keys(response.headers ?? {}).length
  const trailerEntries = response.grpc?.trailers ?? {}
  const trailerCount = Object.keys(trailerEntries).length
  const cookies = response.cookies ?? []
  const fluxo = Boolean(response.stream)
  const sessao = Boolean(response.webSocket)
  // Uma conexão viva não é uma resposta velha esperando ser trocada: o que
  // está na tela é o que acabou de chegar, e apagá-lo mentiria.
  const aoVivo = (fluxo || sessao) && running
  const comCookies = !ocultar?.includes('cookies')
  const comEnviado = !ocultar?.includes('request')
  const primeira: AbaFixa = sessao ? 'messages' : fluxo ? 'events' : 'body'

  return (
    <div className={cn('flex h-full min-h-0 flex-col', running && !aoVivo && 'opacity-60')}>
      {/* Um contêiner: num painel estreito, com a resposta ao lado, a ação
          escrita fica só com o ícone (ver ResponsePanel). */}
      <div className="@container flex flex-wrap items-center gap-x-4 gap-y-1 border-b px-3 py-2">
        {response.error ? (
          <span className="text-destructive flex items-center gap-1.5 text-sm font-medium">
            <AlertTriangle className="size-4" /> {t.resposta.status.falha}
          </span>
        ) : !response.status && !sessao && !fluxo ? (
          // Sem erro de rede e sem status: a requisição não saiu — o script de
          // pré-requisição quebrou ou mandou pular. Um "0" ali pareceria um
          // status que o servidor devolveu.
          <span
            className="text-muted-foreground text-sm font-medium"
            title={t.resposta.status.naoEnviadaDica}
          >
            {t.resposta.status.naoEnviada}
          </span>
        ) : !response.error && response.grpc ? (
          <span
            className={cn(
              'font-mono text-sm font-semibold',
              statusToneClass[statusTone(response.status)],
            )}
          >
            {response.grpc.code} {response.grpc.codeName}
          </span>
        ) : (
          <span
            className={cn(
              'font-mono text-sm font-semibold',
              statusToneClass[statusTone(response.status)],
            )}
          >
            {response.status} {response.statusText}
          </span>
        )}
        {aoVivo ? (
          <span className="text-muted-foreground flex items-center gap-1.5 text-xs">
            <span className="bg-primary size-1.5 animate-pulse rounded-full" />
            {t.resposta.status.aoVivo}
          </span>
        ) : (
          <>
            {/* Só o que foi medido: um exemplo não tem tempo, e uma requisição
                que falhou ou não saiu não tem tamanho. O tempo abre as fases
                da conexão, quando o servidor as mediu. */}
            {response.durationMs > 0 && (
              <TimingButton
                timings={response.timings}
                totalMs={response.durationMs}
                reused={response.network?.reused}
                httpVersion={response.network?.httpVersion}
              />
            )}
            {Boolean(response.status) && (
              <Stat label={t.resposta.status.tamanho} value={formatBytes(response.size)} />
            )}
          </>
        )}
        {response.close && (
          <Badge
            variant="outline"
            className="font-mono text-[10px] font-normal"
            title={response.close.reason || t.resposta.status.semMotivo}
          >
            {t.resposta.status.fechado(response.close.code)}
          </Badge>
        )}
        {response.grpc?.streamType && (
          <Badge variant="outline" className="font-mono text-[10px] font-normal">
            {response.grpc.streamType}
          </Badge>
        )}
        {response.contentType && (
          <Badge variant="outline" className="font-mono text-[10px] font-normal">
            {response.contentType.split(';')[0]}
          </Badge>
        )}
        {/* Num grupo só: se a linha quebrar, descem juntas, à direita. */}
        {(response.network || acoes) && (
          <div className="ml-auto flex items-center gap-1">
            {response.network && (
              <NetworkDetails network={response.network} url={response.request?.url} />
            )}
            {acoes}
          </div>
        )}
      </div>

      {response.error && (
        <div className="border-destructive/30 bg-destructive/10 text-destructive mx-3 mt-3 rounded-lg border px-3 py-2 text-sm">
          {response.error}
        </div>
      )}

      {!response.error && response.grpc && response.grpc.code !== 0 && response.grpc.message && (
        <div className="border-destructive/30 bg-destructive/10 text-destructive mx-3 mt-3 rounded-lg border px-3 py-2 text-sm">
          {response.grpc.message}
        </div>
      )}

      {/* Avisos do transporte: a resposta chegou, mas não como veio — uma
          codificação que não se decodifica deixa o corpo como chegou, e sem o
          aviso ele pareceria lixo mandado pelo servidor. */}
      {(response.warnings?.length ?? 0) > 0 && (
        <div
          role="note"
          className="border-status-warn/40 bg-status-warn/10 mx-3 mt-3 flex items-start gap-1.5 rounded-lg border px-3 py-2 text-xs"
        >
          <AlertTriangle className="text-status-warn mt-px size-3.5 shrink-0" aria-hidden />
          <ul className="flex flex-col gap-0.5">
            {response.warnings?.map((aviso, i) => (
              <li key={i}>{aviso}</li>
            ))}
          </ul>
        </div>
      )}

      {/* A troca entre resposta comum, fluxo e sessão remonta as abas: a
          primeira delas muda de nome, e a que estava aberta pode nem existir
          do outro lado. */}
      <Tabs
        key={sessao ? 'sessao' : fluxo ? 'fluxo' : 'corpo'}
        // Controlado só quando quem monta o painel pede; senão a aba aberta é
        // assunto do próprio painel.
        {...(aba === undefined ? { defaultValue: primeira } : { value: aba, onValueChange: onAba })}
        className="min-h-0 flex-1 gap-0"
      >
        {/* A largura máxima desconta a margem: sem isso a lista passaria da
            borda do painel em vez de rolar dentro dele. */}
        <TabsList className="mx-3 mt-3 max-w-[calc(100%-1.5rem)] self-start">
          {sessao ? (
            <TabsTrigger value="messages">
              {t.resposta.abas.mensagens}
              <Contador>{formatarNumero(response.messageCount ?? 0)}</Contador>
            </TabsTrigger>
          ) : fluxo ? (
            <TabsTrigger value="events">
              {t.resposta.abas.eventos}
              <Contador>{formatarNumero(response.eventCount ?? 0)}</Contador>
            </TabsTrigger>
          ) : (
            <TabsTrigger value="body">{t.resposta.abas.corpo}</TabsTrigger>
          )}
          <TabsTrigger value="headers">
            Headers
            {headerCount + trailerCount > 0 && <Contador>{headerCount + trailerCount}</Contador>}
          </TabsTrigger>
          {comCookies && (
            <TabsTrigger value="cookies">
              Cookies
              {cookies.length > 0 && <Contador>{cookies.length}</Contador>}
            </TabsTrigger>
          )}
          {comEnviado && <TabsTrigger value="request">{t.resposta.abas.enviado}</TabsTrigger>}
          {abasExtras?.map((extra) => (
            <TabsTrigger key={extra.id} value={extra.id}>
              {extra.rotulo}
            </TabsTrigger>
          ))}
        </TabsList>

        <div className="min-h-0 flex-1 overflow-hidden p-3">
          {sessao ? (
            <TabsContent value="messages" className="h-full min-h-0">
              <WSMessages
                messages={response.messages ?? []}
                connected={running}
                total={response.messageCount ?? 0}
                onSend={onSend}
                onEndStream={onEndStream}
                canSend={canSend}
              />
            </TabsContent>
          ) : fluxo ? (
            <TabsContent value="events" className="h-full min-h-0">
              <SSEEvents
                events={response.events ?? []}
                running={running}
                total={response.eventCount ?? 0}
              />
            </TabsContent>
          ) : (
            <TabsContent value="body" className="h-full min-h-0">
              <BodyView response={response} />
            </TabsContent>
          )}
          <TabsContent value="headers" className="h-full min-h-0 overflow-y-auto">
            <div className="flex flex-col gap-3">
              <HeaderTable headers={response.headers} />
              {trailerCount > 0 && (
                <div>
                  <p className="text-muted-foreground mb-1.5 text-xs font-medium">
                    {t.resposta.headers.trailers}
                  </p>
                  <HeaderTable headers={trailerEntries} />
                </div>
              )}
            </div>
          </TabsContent>
          {comCookies && (
            <TabsContent value="cookies" className="h-full min-h-0 overflow-y-auto">
              <CookieTable cookies={cookies} onUse={onUseCookie} />
            </TabsContent>
          )}
          {comEnviado && (
            <TabsContent value="request" className="h-full min-h-0 overflow-y-auto">
              <SentRequest response={response} />
            </TabsContent>
          )}
          {abasExtras?.map((extra) => (
            <TabsContent
              key={extra.id}
              value={extra.id}
              className="h-full min-h-0 overflow-y-auto"
            >
              {extra.conteudo}
            </TabsContent>
          ))}
        </div>
      </Tabs>
    </div>
  )
})

/** O número ao lado do nome de uma aba, no molde dos contadores do editor. */
function Contador({ children }: { children: React.ReactNode }) {
  return (
    <span className="bg-muted-foreground/15 rounded px-1 font-mono text-[10px] tabular-nums">
      {children}
    </span>
  )
}

/**
 * Resumo da conexão na linha do status (detalhes longos abrem em popover).
 * Infere TLS pela URL enviada quando `tlsVersion` está ausente: falhas em
 * conexões reaproveitadas chegam sem o estado do handshake.
 */
function NetworkDetails({ network, url }: { network: Network; url?: string }) {
  const t = useTextos().resposta.conexao
  const comDetalhes = Boolean(network.tlsVersion)
  const seguro = comDetalhes || /^(https|wss|grpcs):/i.test(url ?? '')
  const resumo = network.httpVersion || t.resumo

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="xs"
          className="text-muted-foreground hover:text-foreground -my-1 gap-1.5 font-mono text-[11px] font-normal"
          title={t.detalhes}
        >
          {seguro ? <Lock /> : <Unlock />}
          {resumo}
          {comDetalhes && <span className="hidden sm:inline">· {network.tlsVersion}</span>}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-80 p-3">
        <div className="flex flex-col gap-2">
          <Grupo titulo={t.rede}>
            <Linha label={t.protocolo} value={network.httpVersion} />
            <Linha label={t.enderecoLocal} value={network.localAddress} />
            <Linha label={t.enderecoRemoto} value={network.remoteAddress} />
            {network.reused && (
              <p className="text-muted-foreground pt-1 text-[11px]">{t.reaproveitada}</p>
            )}
          </Grupo>

          {comDetalhes && (
            <>
              <Grupo titulo="TLS">
                <Linha label={t.protocolo} value={network.tlsVersion} />
                <Linha label={t.cifra} value={network.tlsCipher} />
              </Grupo>
              <Grupo titulo={t.certificado}>
                <Linha label={t.dono} value={network.certificateCn} />
                <Linha label={t.emissor} value={network.issuerCn} />
                <Linha
                  label={t.validoAte}
                  value={network.certExpiresAt ? formatarDataHora(network.certExpiresAt) : undefined}
                />
              </Grupo>
            </>
          )}
          {!seguro && (
            <p className="text-muted-foreground border-t pt-2 text-[11px]">{t.textoClaro}</p>
          )}
        </div>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function Grupo({ titulo, children }: { titulo: string; children: React.ReactNode }) {
  return (
    <div className="flex flex-col gap-0.5 border-t pt-2 first:border-t-0 first:pt-0">
      <span className="text-muted-foreground text-[10px] font-medium tracking-wide uppercase">
        {titulo}
      </span>
      {children}
    </div>
  )
}

function Linha({ label, value }: { label: string; value?: string }) {
  if (!value) return null
  return (
    <div className="grid grid-cols-[7rem_1fr] items-baseline gap-2">
      <span className="text-muted-foreground text-xs">{label}</span>
      <span className="font-mono text-xs break-all">{value}</span>
    </div>
  )
}

/**
 * O corpo de uma resposta: imagem, aviso de binário, prévia de HTML ou o texto
 * realçado, com os selos que explicam o que se está vendo (convertido, cortado,
 * sem realce). Serve sozinho onde só o corpo interessa.
 */
export function BodyView({ response }: { response: ResponseModel }) {
  const t = useTextos().resposta.corpo
  const [original, setOriginal] = useState(false)
  const [previa, setPrevia] = useState(false)
  const [buscaAberta, setBuscaAberta] = useState(false)
  const [busca, setBusca] = useState('')
  const [diferenciarCaixa, setDiferenciarCaixa] = useState(false)
  const [soOcorrencias, setSoOcorrencias] = useState(false)
  const [indiceAtivo, setIndiceAtivo] = useState(0)
  const [jsonPathAberto, setJsonPathAberto] = useState(false)
  const [jsonPathExpr, setJsonPathExpr] = useState('')
  const buscaInputRef = useRef<HTMLInputElement | null>(null)
  const matchRefs = useRef<(HTMLElement | null)[]>([])

  const isJson = isJsonContent(response.contentType)
  const isXml = isXmlContent(response.contentType)
  const isHtml = isHtmlContent(response.contentType)
  // HTML também é XML na prática, mas a prévia serve melhor que a indentação.
  const formatavel = isJson || (isXml && !isHtml)

  const jsonParsed = useMemo(() => {
    if (!isJson || response.bodyBase64 || !response.body) return { ok: false as const, valor: undefined }
    try {
      return { ok: true as const, valor: JSON.parse(response.body) }
    } catch {
      return { ok: false as const, valor: undefined }
    }
  }, [isJson, response.body, response.bodyBase64])

  const jsonPathRes = useMemo(() => {
    if (!jsonPathAberto || !jsonPathExpr.trim() || !jsonParsed.ok) return null
    return avaliarJsonPath(jsonParsed.valor, jsonPathExpr)
  }, [jsonPathAberto, jsonPathExpr, jsonParsed])

  const formatado = useMemo(() => {
    if (response.bodyBase64 || !formatavel) return response.body
    return isJson ? prettyJson(response.body) : prettyXml(response.body)
  }, [response, formatavel, isJson])
  // Um JSON cortado ou inválido não se formata: escolher entre dois textos
  // iguais não serviria para nada.
  const formatou = formatado !== response.body
  const baseText = original ? response.body : formatado
  const text = jsonPathRes?.ok ? jsonPathRes.formatado : baseText
  // A escolha sobrevive à resposta seguinte, que pode não ser HTML.
  const emPrevia = isHtml && previa

  const language = languageFor(response.contentType)
  const semRealce = highlightDesativado(text, language)

  const resultadoBusca = useMemo(
    () => (buscaAberta && busca ? buscarNoTexto(text, busca, diferenciarCaixa) : null),
    [buscaAberta, busca, text, diferenciarCaixa],
  )
  const ocorrenciasPorLinha = useMemo(() => {
    const mapa = new Map<number, typeof resultadoBusca extends null ? never : NonNullable<typeof resultadoBusca>['ocorrencias']>()
    if (!resultadoBusca) return mapa
    for (const oc of resultadoBusca.ocorrencias) {
      const lista = mapa.get(oc.linha)
      if (lista) lista.push(oc)
      else mapa.set(oc.linha, [oc])
    }
    return mapa
  }, [resultadoBusca])

  useEffect(() => {
    setIndiceAtivo(0)
  }, [busca, diferenciarCaixa, text])

  useEffect(() => {
    if (resultadoBusca && resultadoBusca.total > 0) {
      matchRefs.current[indiceAtivo]?.scrollIntoView({ block: 'center' })
    }
  }, [indiceAtivo, resultadoBusca])

  const navegarBusca = useCallback(
    (delta: number) => {
      if (!resultadoBusca || resultadoBusca.total === 0) return
      setIndiceAtivo((i) => (i + delta + resultadoBusca.total) % resultadoBusca.total)
    },
    [resultadoBusca],
  )

  const onKeyContainer = (e: React.KeyboardEvent) => {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'f') {
      e.preventDefault()
      setBuscaAberta(true)
      setTimeout(() => buscaInputRef.current?.focus(), 0)
    }
  }

  if (response.bodyBase64) {
    if (isImageContent(response.contentType)) {
      return (
        <div className="flex h-full items-center justify-center overflow-auto rounded-lg border p-4">
          <img
            src={`data:${response.contentType};base64,${response.body}`}
            alt={t.imagem}
            className="max-h-full max-w-full object-contain"
          />
        </div>
      )
    }
    return (
      <p className="text-muted-foreground p-6 text-center text-sm">
        {t.binaria}
        {response.bodyTruncated && ` ${t.soOComecoGuardado}`}
      </p>
    )
  }

  if (!response.body) {
    // Numa falha não houve resposta, e o motivo já está no quadro do erro.
    if (response.error && !response.status) return null
    return <p className="text-muted-foreground p-6 text-center text-sm">{t.vazio}</p>
  }

  const linhasTexto = resultadoBusca ? text.split('\n') : []
  matchRefs.current = []

  return (
    <div className="flex h-full min-h-0 flex-col gap-2" onKeyDown={onKeyContainer} tabIndex={-1}>
      {/* A barra fica acima do corpo, e não flutuando sobre ele: linhas longas
          passariam por baixo dos botões e ficariam ilegíveis. */}
      <div className="flex shrink-0 flex-wrap items-center gap-1.5">
        {response.bodyCharset && (
          <Badge variant="outline" className="text-[10px] font-normal">
            {t.convertidoDe(response.bodyCharset)}
          </Badge>
        )}
        {response.bodyTruncated && (
          // Sem o aviso, um JSON cortado no meio parece um JSON que o servidor
          // mandou quebrado.
          <Badge
            variant="outline"
            className="text-[10px] font-normal"
            title={t.cortadaDica}
          >
            {t.cortada}
          </Badge>
        )}
        {semRealce && (
          <Badge variant="outline" className="text-muted-foreground text-[10px] font-normal">
            {t.semRealce}
          </Badge>
        )}
        <div className="ml-auto flex items-center gap-1">
          {!emPrevia && (
            <Button
              variant={buscaAberta ? 'secondary' : 'ghost'}
              size="xs"
              onClick={() => {
                setBuscaAberta((v) => !v)
                if (!buscaAberta) setTimeout(() => buscaInputRef.current?.focus(), 0)
              }}
              title={t.buscar}
            >
              <Search className="size-3.5" />
              <span className="hidden sm:inline">{t.buscar}</span>
            </Button>
          )}
          {jsonParsed.ok && (
            <Button
              variant={jsonPathAberto ? 'secondary' : 'ghost'}
              size="xs"
              onClick={() => setJsonPathAberto((v) => !v)}
              title="JSONPath"
            >
              <Filter className="size-3.5" />
              <span className="hidden sm:inline">JSONPath</span>
            </Button>
          )}
          {isHtml && (
            <ModoDeExibicao
              primeiro={t.codigo}
              segundo={t.previa}
              noSegundo={previa}
              onEscolher={setPrevia}
            />
          )}
          {formatou && !jsonPathRes?.ok && (
            <ModoDeExibicao
              primeiro={t.formatado}
              segundo={t.original}
              noSegundo={original}
              onEscolher={setOriginal}
            />
          )}
          {!emPrevia && <CopyButton text={text} />}
        </div>
      </div>

      {jsonPathAberto && jsonParsed.ok && (
        <div className="bg-muted/30 flex shrink-0 flex-wrap items-center gap-2 rounded-md border px-2 py-1.5">
          <Input
            value={jsonPathExpr}
            onChange={(e) => setJsonPathExpr(e.target.value)}
            placeholder="$.items[*].name"
            aria-label={t.jsonPathPlaceholder}
            className="h-7 flex-1 font-mono text-xs"
          />
          {jsonPathRes?.ok && (
            <Badge variant="outline" className="font-mono text-[10px] font-normal tabular-nums">
              {t.jsonPathItens(jsonPathRes.quantidade)}
            </Badge>
          )}
          {jsonPathRes && !jsonPathRes.ok && (
            <span role="alert" className="text-destructive text-[11px]">
              {t.jsonPathErros[jsonPathRes.codigo](jsonPathRes.detalhe ?? '')}
            </span>
          )}
          <Button
            variant="ghost"
            size="icon-xs"
            aria-label={t.fechar}
            onClick={() => {
              setJsonPathAberto(false)
              setJsonPathExpr('')
            }}
          >
            <X className="size-3.5" />
          </Button>
        </div>
      )}

      {buscaAberta && !emPrevia && (
        <div className="bg-muted/30 flex shrink-0 flex-wrap items-center gap-1.5 rounded-md border px-2 py-1.5">
          <Input
            ref={buscaInputRef}
            value={busca}
            onChange={(e) => setBusca(e.target.value)}
            placeholder={t.buscarPlaceholder}
            aria-label={t.buscar}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault()
                navegarBusca(e.shiftKey ? -1 : 1)
              } else if (e.key === 'Escape') {
                setBuscaAberta(false)
              }
            }}
            className="h-7 flex-1 text-xs"
          />
          <Button
            variant={diferenciarCaixa ? 'secondary' : 'ghost'}
            size="xs"
            aria-pressed={diferenciarCaixa}
            onClick={() => setDiferenciarCaixa((v) => !v)}
            title={t.diferenciarMaiusculas}
            className="font-mono text-[11px]"
          >
            {t.siglaMaiusculas}
          </Button>
          <Button
            variant={soOcorrencias ? 'secondary' : 'ghost'}
            size="xs"
            aria-pressed={soOcorrencias}
            onClick={() => setSoOcorrencias((v) => !v)}
            className="text-[11px]"
          >
            {t.soLinhas}
          </Button>
          {resultadoBusca && (
            <span className="text-muted-foreground min-w-12 text-center font-mono text-[11px] tabular-nums">
              {resultadoBusca.total > 0 ? `${indiceAtivo + 1}/${resultadoBusca.total}` : '0/0'}
            </span>
          )}
          <Button variant="ghost" size="icon-xs" onClick={() => navegarBusca(-1)} aria-label={t.anterior}>
            <ChevronUp className="size-3.5" />
          </Button>
          <Button variant="ghost" size="icon-xs" onClick={() => navegarBusca(1)} aria-label={t.proximo}>
            <ChevronDown className="size-3.5" />
          </Button>
          <Button variant="ghost" size="icon-xs" onClick={() => setBuscaAberta(false)} aria-label={t.fechar}>
            <X className="size-3.5" />
          </Button>
        </div>
      )}

      {emPrevia ? (
        // sandbox vazio: renderiza o documento sem scripts, formulários ou
        // acesso à origem do resqui.
        <iframe
          title={t.previaDaResposta}
          srcDoc={response.body}
          sandbox=""
          referrerPolicy="no-referrer"
          className="bg-background min-h-0 flex-1 rounded-lg border"
        />
      ) : resultadoBusca && busca ? (
        <div className="bg-muted/30 min-h-0 flex-1 overflow-auto rounded-lg border p-2 font-mono text-xs leading-relaxed">
          {soOcorrencias && resultadoBusca.linhasComOcorrencia.size === 0 ? (
            <p className="text-muted-foreground p-4 text-center">{t.semOcorrencias}</p>
          ) : (
            linhasTexto.map((linha, i) => {
              if (soOcorrencias && !resultadoBusca.linhasComOcorrencia.has(i)) return null
              const trechos = fatiarLinhaComOcorrencias(linha, ocorrenciasPorLinha.get(i) ?? [])
              return (
                <div key={i} className="flex gap-3">
                  <span className="text-muted-foreground/60 w-8 shrink-0 text-right select-none tabular-nums">
                    {i + 1}
                  </span>
                  <span className="flex-1 whitespace-pre-wrap break-all">
                    {trechos.map((tr, ti) =>
                      tr.destaque ? (
                        <mark
                          key={ti}
                          ref={(el) => {
                            if (tr.ordem !== undefined) matchRefs.current[tr.ordem] = el
                          }}
                          className={cn(
                            'rounded px-0.5',
                            tr.ordem === indiceAtivo
                              ? 'bg-amber-400 text-black'
                              : 'bg-amber-200/70 text-foreground dark:bg-amber-500/30',
                          )}
                        >
                          {tr.texto}
                        </mark>
                      ) : (
                        <span key={ti}>{tr.texto}</span>
                      ),
                    )}
                  </span>
                </div>
              )
            })
          )}
        </div>
      ) : (
        <CodeBlock
          code={text}
          language={language}
          className={cn('min-h-0 flex-1', temLinhaEnorme(text) && 'break-all whitespace-pre-wrap')}
        />
      )}
    </div>
  )
}

/** A escolha entre dois modos de ver o corpo, com o atual marcado. */
function ModoDeExibicao({
  primeiro,
  segundo,
  noSegundo,
  onEscolher,
}: {
  primeiro: string
  segundo: string
  /** O segundo modo é o que está na tela. */
  noSegundo: boolean
  onEscolher: (noSegundo: boolean) => void
}) {
  const t = useTextos().resposta.corpo
  return (
    <div role="group" aria-label={t.modo} className="bg-muted/60 flex items-center gap-1 rounded-md p-0.5">
      {[primeiro, segundo].map((rotulo, i) => {
        const ativo = noSegundo === (i === 1)
        return (
          <button
            key={rotulo}
            type="button"
            onClick={() => onEscolher(i === 1)}
            aria-pressed={ativo}
            className={cn(
              'focus-visible:ring-ring/40 rounded px-2 py-0.5 text-xs transition-colors outline-none focus-visible:ring-[3px]',
              ativo ? 'bg-background font-medium shadow-xs' : 'text-muted-foreground hover:text-foreground',
            )}
          >
            {rotulo}
          </button>
        )
      })}
    </div>
  )
}

/**
 * Headers em duas colunas, em ordem alfabética; valores repetidos na mesma
 * linha, salvo os de Set-Cookie, que a vírgula não separa: um por linha.
 */
export function HeaderTable({ headers }: { headers: Record<string, string[]> }) {
  const t = useTextos()
  const entries = Object.entries(headers ?? {}).sort(([a], [b]) => a.localeCompare(b))
  if (entries.length === 0) {
    return <p className="text-muted-foreground p-6 text-center text-sm">{t.resposta.headers.vazio}</p>
  }
  return (
    <div className="overflow-hidden rounded-lg border">
      {entries.map(([name, values]) => (
        <div
          key={name}
          className="grid grid-cols-[minmax(9rem,1fr)_2fr] gap-3 border-b px-3 py-1.5 last:border-b-0"
        >
          <span className="text-muted-foreground font-mono text-xs break-all">{name}</span>
          <span className="font-mono text-xs break-all">
            {name.toLowerCase() === 'set-cookie'
              ? values.map((valor, i) => (
                  <span key={i} className="block">
                    {valor}
                  </span>
                ))
              : values.join(', ')}
          </span>
        </div>
      ))}
    </div>
  )
}

/**
 * Os Set-Cookie da resposta, um por linha, com os atributos que vieram. Sem
 * `onUse` a tabela só mostra: não há requisição para onde levar o cookie.
 */
export function CookieTable({
  cookies,
  onUse,
}: {
  cookies: ResponseCookie[]
  onUse?: (cookie: ResponseCookie) => void
}) {
  const t = useTextos().resposta.cookies
  if (cookies.length === 0) {
    return <p className="text-muted-foreground p-6 text-center text-sm">{t.nenhum}</p>
  }
  return (
    <div className="overflow-hidden rounded-lg border">
      {cookies.map((cookie, i) => (
        <div key={i} className="flex flex-col gap-1 border-b px-3 py-2 last:border-b-0">
          <div className="flex items-start gap-2">
            {/* Sem nome é uma linha que o servidor mandou e o parser recusou:
                mostra-se o texto cru, que é tudo que se sabe dela. */}
            {cookie.name ? (
              <>
                <span className="text-muted-foreground w-36 shrink-0 font-mono text-xs break-all">
                  {cookie.name}
                </span>
                <span className="flex-1 font-mono text-xs break-all">{cookie.value}</span>
                {onUse && (
                  <Button
                    variant="ghost"
                    size="xs"
                    onClick={() => onUse(cookie)}
                    title={t.usarDica}
                    className="-my-1"
                  >
                    <ArrowLeft /> {t.usar}
                  </Button>
                )}
              </>
            ) : (
              <span className="text-muted-foreground flex-1 font-mono text-xs break-all">
                {cookie.raw}
              </span>
            )}
          </div>
          <CookieAttributes cookie={cookie} />
        </div>
      ))}
    </div>
  )
}

function CookieAttributes({ cookie }: { cookie: ResponseCookie }) {
  const t = useTextos().resposta.cookies
  // Os nomes de atributo do protocolo (max-age, secure, httpOnly, sameSite)
  // ficam como o Set-Cookie os escreve.
  const atributos: string[] = []
  if (cookie.domain) atributos.push(t.dominio(cookie.domain))
  if (cookie.path) atributos.push(t.caminho(cookie.path))
  if (cookie.expires) atributos.push(t.expira(formatarDataHora(cookie.expires)))
  // Zero é atributo ausente; negativo é Max-Age=0, que remove o cookie.
  if (cookie.maxAge) {
    atributos.push(cookie.maxAge < 0 ? t.apagarAgora : `max-age ${cookie.maxAge}s`)
  }
  if (cookie.secure) atributos.push('secure')
  if (cookie.httpOnly) atributos.push('httpOnly')
  if (cookie.sameSite) atributos.push(`sameSite ${cookie.sameSite}`)

  if (atributos.length === 0) return null
  return (
    <div className="flex flex-wrap gap-1">
      {atributos.map((a) => (
        <Badge key={a} variant="outline" className="text-[10px] font-normal">
          {a}
        </Badge>
      ))}
    </div>
  )
}

/** O que de fato saiu: verbo e URL resolvidos, headers e corpo enviados. */
export function SentRequest({ response }: { response: ResponseModel }) {
  const t = useTextos().resposta.headers
  const req = response.request
  return (
    <div className="flex flex-col gap-3">
      <div className="rounded-lg border p-3">
        <p className="font-mono text-xs break-all">
          <span className="method-color font-bold" data-method={req?.method}>
            {req?.method}
          </span>{' '}
          {req?.url}
        </p>
      </div>
      <div>
        <p className="text-muted-foreground mb-1.5 text-xs font-medium">{t.enviados}</p>
        <HeaderTable headers={req?.headers ?? {}} />
      </div>
      {req?.body && (
        <div>
          <p className="text-muted-foreground mb-1.5 text-xs font-medium">{t.corpoEnviado}</p>
          <CodeBlock
            code={req.body}
            language={languageFor(req.headers?.['Content-Type']?.[0] ?? '')}
            className="max-h-64"
          />
        </div>
      )}
    </div>
  )
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <span className="text-muted-foreground text-xs">
      {label} <span className="text-foreground font-mono tabular-nums">{value}</span>
    </span>
  )
}
