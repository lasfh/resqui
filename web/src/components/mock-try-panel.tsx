import { useEffect, useMemo, useRef, useState, type Ref } from 'react'
import { AlertTriangle, Clock, Loader2, Play } from 'lucide-react'
import { CodeEditor } from '@/components/code-editor'
import { MethodBadge } from '@/components/method-badge'
import { SSEEvents } from '@/components/sse-events'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { WSMessages } from '@/components/ws-messages'
import { useTextos, type Textos } from '@/i18n'
import { ApiError } from '@/lib/api'
import { apiMockCodigo } from '@/lib/api-ia'
import { prettyJson, statusText, statusTone, statusToneClass } from '@/lib/format'
import {
  HORIZONTE_PADRAO_MS,
  MAX_ENTRADAS_DO_TESTE,
  type MockTryResult,
  type MockTryStream,
  type TipoDoTeste,
} from '@/lib/ia-types'
import {
  HORIZONTES_DO_TESTE_MS,
  MAX_BYTES_DO_CODIGO,
  MAX_BYTES_DO_CORPO_DE_TESTE,
  bytesDoTexto,
  caminhoDeExemplo,
  comHeadersDoTipo,
  cortarParaATela,
  entradasDoWebSocket,
  estadoFormatado,
  marcaDoErro,
  ondeORodou,
  pedidoDeTeste,
  resumoDaTranscricao,
  roteiroDoTeste,
  situacaoDoTeste,
  tempoDoTeste,
  tipoPeloCodigo,
  tituloDoErro,
  usaTemporizador,
} from '@/lib/mock-codigo'
import { testeVazio, type TesteDoMock } from '@/lib/tabs'
import { cn } from '@/lib/utils'

/**
 * Painel "Testar" de um mock com código. Executa em trabalhador avulso sem
 * ligar o mock nem alterar o estado em produção; SSE e WebSocket rodam com
 * relógio simulado. Todo retorno do código é exibido como texto.
 */
export function MockTryPanel({
  collectionId,
  code,
  method,
  path,
  seed,
  idPrefixo,
  className,
  teste,
  onTeste,
  atalho = false,
  tituloVisivel = true,
}: {
  collectionId: string
  code: string
  method: string
  /** O caminho do mock, com `{{nome}}` e `:nome` — é dele que saem os `req.params`. */
  path: string
  seed?: string
  /** Prefixo dos ids dos campos, para o painel aparecer mais de uma vez na tela. */
  idPrefixo: string
  className?: string
  /**
   * O estado do teste guardado fora do painel — o da aba de mock. Com ele, o
   * painel lê daqui e manda cada mudança por `onTeste`, inclusive a marca do
   * erro que o editor do código desenha. Sem ele, o painel guarda o seu.
   */
  teste?: TesteDoMock
  onTeste?: (patch: Partial<TesteDoMock>) => void
  /**
   * Ctrl/Cmd+Enter roda o teste, fora de um diálogo e se ninguém tratou a
   * tecla antes. Só para o painel que está na frente: a aba de mock.
   */
  atalho?: boolean
  /**
   * Na aba de mock o gatilho "Testar" já é o título: ali ele fica só para o
   * leitor de tela, que dá o nome da seção por ele.
   */
  tituloVisivel?: boolean
}) {
  const t = useTextos()
  const l = t.fluxos.testeDeMock
  const [proprio, setProprio] = useState<TesteDoMock>(testeVazio)
  const estado = teste ?? proprio
  const mudar = (patch: Partial<TesteDoMock>) => {
    if (teste && onTeste) onTeste(patch)
    else setProprio((atual) => ({ ...atual, ...patch }))
  }
  // O caminho concreto acompanha o do mock até a pessoa escrever nele.
  const caminho = estado.caminho ?? caminhoDeExemplo(path)
  const [testando, setTestando] = useState(false)
  const emCurso = useRef<AbortController | null>(null)
  // Num WebSocket, ou num painel baixo, o formulário ocupa a vista toda e o
  // resultado nasce embaixo dela: a linha de situação dele vem para a vista
  // quando um teste acaba (e só então: voltar à aba não mexe na rolagem).
  const linhaDoResultado = useRef<HTMLDivElement>(null)
  const acabou = useRef(false)
  useEffect(() => {
    if (!acabou.current) return
    acabou.current = false
    linhaDoResultado.current?.scrollIntoView({ block: 'nearest' })
  })

  // Sair da tela no meio de um teste o abandona: a resposta não tem mais onde aparecer.
  useEffect(() => () => emCurso.current?.abort(), [])

  // "Testar como" acompanha o código até a pessoa escolher.
  const tipo = estado.pedirComo ?? tipoPeloCodigo(code)
  const horizonte = estado.horizonteMs ?? HORIZONTE_PADRAO_MS
  const mensagens = estado.mensagens ?? ''
  const fecharNoFim = estado.fecharNoFim ?? false
  const entradas = useMemo(
    () => (tipo === 'websocket' ? entradasDoWebSocket(mensagens, fecharNoFim, horizonte) : null),
    [tipo, mensagens, fecharNoFim, horizonte],
  )
  const muitasEntradas = (entradas?.inputs.length ?? 0) > MAX_ENTRADAS_DO_TESTE
  // Um handle comum que espera um temporizador também roda no relógio
  // simulado, e a espera pode passar do tempo padrão: o "Tempo simulado" vale
  // para ele também.
  const temporizador = usaTemporizador(code)
  const simulaTempo = tipo !== 'http' || temporizador

  const grandeDemais = bytesDoTexto(code) > MAX_BYTES_DO_CODIGO
  const corpoGrande = bytesDoTexto(estado.corpo) > MAX_BYTES_DO_CORPO_DE_TESTE
  const podeTestar = code.trim() !== '' && !grandeDemais && !corpoGrande && !muitasEntradas

  const testar = async () => {
    emCurso.current?.abort()
    const controle = new AbortController()
    emCurso.current = controle
    setTestando(true)
    mudar({ falha: null })
    try {
      const pedido = pedidoDeTeste({ method, path: caminho, query: estado.query, headers: estado.headers, body: estado.corpo })
      const stream = roteiroDoTeste(tipo, horizonte, entradas ?? undefined, temporizador)
      const r = await apiMockCodigo.try(
        collectionId,
        {
          code,
          path,
          ...(seed?.trim() ? { seed } : {}),
          request: comHeadersDoTipo(pedido, tipo),
          ...(stream ? { stream } : {}),
        },
        controle.signal,
      )
      // O roteiro fica com o resultado: é dele que sai até quando o relógio
      // andou e se foi o cliente simulado que fechou a sessão.
      mudar({ resultado: r, roteiro: stream ?? null, marca: marcaDoErro(r.error) })
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') return
      mudar({ resultado: null, falha: err instanceof ApiError && err.message ? err.message : l.erroAoTestar })
    } finally {
      if (emCurso.current === controle) {
        emCurso.current = null
        acabou.current = true
        setTestando(false)
      }
    }
  }

  // O atalho chama sempre o `testar` do último desenho, que lê o pedido de agora.
  const testarAgora = useRef<(() => void) | null>(null)
  useEffect(() => {
    testarAgora.current = podeTestar ? () => void testar() : null
  })
  useEffect(() => {
    if (!atalho) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Enter' || !(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey || e.defaultPrevented) return
      // Dentro de um diálogo a tecla é dele (a importação, a geração).
      if (e.target instanceof Element && e.target.closest('[role="dialog"], [role="alertdialog"]')) return
      // Tratada mesmo sem o que testar: é deste painel, e o atalho de enviar
      // das requisições não tem o que fazer numa aba de mock.
      e.preventDefault()
      testarAgora.current?.()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [atalho])

  const id = (campo: string) => `${idPrefixo}-${campo}`

  return (
    // A largura que manda é a do painel, e não a da janela: o mesmo painel
    // mora numa aba estreita, ao lado da definição, e no diálogo da geração.
    <section className={cn('@container flex flex-col gap-3 rounded-lg border p-3', className)} aria-labelledby={id('titulo')}>
      <div className="flex flex-col gap-0.5">
        <h4 id={id('titulo')} className={tituloVisivel ? 'text-sm font-semibold' : 'sr-only'}>
          {l.titulo}
        </h4>
        <p className="text-muted-foreground text-xs">{l.dica}</p>
      </div>

      {/* O botão em cima: no pé do formulário, ele empurrava o resultado para
          fora da vista, e testar parecia não fazer nada. Na aba, a linha
          fica presa no alto: o fim do teste rola até o resultado, e repetir
          não pode pedir a volta. O -top-3 desconta o p-3 de quem rola: sem
          ele, o formulário apareceria acima da linha. */}
      <div
        className={cn(
          'flex flex-wrap items-center justify-between gap-2',
          !tituloVisivel && 'bg-background sticky -top-3 z-10 -my-2 py-2',
        )}
      >
        <Segmentos
          id={id('como')}
          rotulo={l.pedirComo}
          opcoes={TIPOS_DO_TESTE.map((valor) => [valor, l.comos[valor]] as const)}
          valor={tipo}
          onEscolher={(pedirComo) => mudar({ pedirComo })}
        />
        <Button size="sm" variant="outline" onClick={() => void testar()} disabled={testando || !podeTestar}>
          {testando ? <Loader2 className="animate-spin" /> : <Play />}
          {testando ? l.testando : l.testar}
        </Button>
      </div>

      <div className="flex flex-wrap items-end gap-2">
        <div className="grid min-w-56 flex-1 gap-1.5">
          <Label htmlFor={id('caminho')} className="text-xs">
            {l.caminho}
          </Label>
          <div className="flex items-center gap-2">
            <MethodBadge method={method} className="w-10" />
            <Input
              id={id('caminho')}
              value={caminho}
              onChange={(e) => mudar({ caminho: e.target.value })}
              spellCheck={false}
              className="h-8 font-mono text-xs"
            />
          </div>
        </div>
        <div className="grid w-40 gap-1.5">
          <Label htmlFor={id('query')} className="text-xs">
            {l.query}
          </Label>
          <Input
            id={id('query')}
            value={estado.query}
            onChange={(e) => mudar({ query: e.target.value })}
            placeholder={l.queryPlaceholder}
            spellCheck={false}
            className="h-8 font-mono text-xs"
          />
        </div>
      </div>

      <div className="grid gap-2 @md:grid-cols-2">
        <div className="grid gap-1.5">
          <Label htmlFor={id('headers')} className="text-xs">
            {l.headers}
          </Label>
          <Textarea
            id={id('headers')}
            value={estado.headers}
            onChange={(e) => mudar({ headers: e.target.value })}
            placeholder={l.headersPlaceholder}
            spellCheck={false}
            className="h-24 resize-none font-mono text-xs"
          />
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor={id('corpo')} className="text-xs">
            {l.corpo}
          </Label>
          <CodeEditor
            id={id('corpo')}
            value={estado.corpo}
            onChange={(corpo) => mudar({ corpo })}
            language="json"
            placeholder={t.fluxos.mock.placeholderCorpo}
            className="h-24"
          />
        </div>
      </div>

      {tipo === 'websocket' && (
        <div className="grid gap-1.5">
          <Label htmlFor={id('mensagens')} className="text-xs">
            {l.oQueOClienteManda}
          </Label>
          <Textarea
            id={id('mensagens')}
            value={mensagens}
            onChange={(e) => mudar({ mensagens: e.target.value })}
            placeholder={l.mensagensPlaceholder}
            aria-describedby={id('mensagens-dica')}
            spellCheck={false}
            className="h-20 resize-y font-mono text-xs"
          />
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p id={id('mensagens-dica')} className="text-muted-foreground text-xs">
              {l.oQueOClienteMandaDica(<code className="font-mono">{l.exemploDeInstante}</code>)}
            </p>
            <div className="flex shrink-0 items-center gap-2">
              <Switch
                id={id('fechar')}
                checked={fecharNoFim}
                onCheckedChange={(fechar) => mudar({ fecharNoFim: fechar })}
              />
              <Label htmlFor={id('fechar')} className="text-xs">
                {l.fecharNoFim}
              </Label>
            </div>
          </div>
          {entradas && entradas.foraDoTempo > 0 && (
            <p className="text-status-warn text-xs">{l.foraDoTempo(entradas.foraDoTempo)}</p>
          )}
        </div>
      )}

      {simulaTempo && (
        <Segmentos
          id={id('simular')}
          rotulo={l.simularPor}
          opcoes={HORIZONTES_DO_TESTE_MS.map((ms) => [String(ms), l.segundos(ms / 1000)] as const)}
          valor={String(horizonte)}
          onEscolher={(ms) => mudar({ horizonteMs: Number(ms) })}
        />
      )}

      {/* Por que o "Testar" está desligado. */}
      {(grandeDemais || corpoGrande || muitasEntradas) && (
        <div className="text-destructive flex flex-col gap-1 text-xs">
          {grandeDemais && <p>{t.fluxos.mock.codigoGrande}</p>}
          {corpoGrande && <p>{l.corpoGrande}</p>}
          {muitasEntradas && <p>{l.muitasMensagens(MAX_ENTRADAS_DO_TESTE)}</p>}
        </div>
      )}

      {/* A região viva é só a linha de situação (status e duração, ou o
          erro): corpo, headers e logs chegam a centenas de KiB, e seriam lidos
          inteiros a cada teste. */}
      <p role="status" aria-live="polite" className="sr-only">
        {estado.falha ?? (estado.resultado ? situacaoDoTeste(t, estado.resultado, estado.roteiro) : '')}
      </p>
      {estado.falha && (
        <div ref={linhaDoResultado} className="text-destructive text-xs">
          {estado.falha}
        </div>
      )}
      {estado.resultado && (
        <ResultadoDoTeste t={t} resultado={estado.resultado} roteiro={estado.roteiro} refDaLinha={linhaDoResultado} />
      )}
    </section>
  )
}

/** As formas de pedir o teste, na ordem do seletor. */
const TIPOS_DO_TESTE: readonly TipoDoTeste[] = ['http', 'sse', 'websocket']

/**
 * Um seletor de poucas opções lado a lado, com o rótulo antes — o mesmo
 * desenho do tipo do mock (resposta fixa ou código) na aba. São rádios de
 * verdade, escondidos: as setas do teclado andam entre as opções.
 */
function Segmentos<V extends string>({
  id,
  rotulo,
  opcoes,
  valor,
  onEscolher,
}: {
  id: string
  rotulo: string
  opcoes: readonly (readonly [V, string])[]
  valor: V
  onEscolher: (valor: V) => void
}) {
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
      <span id={id} className="text-xs font-medium">
        {rotulo}
      </span>
      <div
        role="radiogroup"
        aria-labelledby={id}
        className="inline-flex rounded-md border p-0.5"
      >
        {opcoes.map(([opcao, texto]) => (
          <label
            key={opcao}
            className={cn(
              // relative: o rádio sr-only é absoluto e, sem um ancestral posicionado,
              // fica fora do painel que rola, e focá-lo pelo teclado rola a página inteira.
              'relative flex cursor-pointer items-center rounded px-2.5 py-0.5 text-xs',
              'has-[:focus-visible]:ring-ring/50 has-[:focus-visible]:ring-2',
              opcao === valor
                ? 'bg-accent text-accent-foreground font-medium'
                : 'text-muted-foreground hover:text-foreground',
            )}
          >
            <input
              type="radio"
              name={id}
              value={opcao}
              checked={opcao === valor}
              onChange={() => onEscolher(opcao)}
              className="sr-only"
            />
            {texto}
          </label>
        ))}
      </div>
    </div>
  )
}

/**
 * O que o código respondeu, ou o erro dele; logs e estado depois em
 * seguida. Numa resposta em fluxo (SSE) ou numa sessão de WebSocket, a
 * transcrição no relógio simulado: os eventos ou a conversa, desenhados como
 * na resposta de uma requisição, e como a sessão fechou. `roteiro` é o que o
 * teste mandou (null: nenhum), para dizer quem fechou e até quando o relógio
 * andou.
 */
export function ResultadoDoTeste({
  t,
  resultado,
  roteiro,
  refDaLinha,
}: {
  t: Textos
  resultado: MockTryResult
  roteiro?: MockTryStream | null
  /** A linha de situação, que o painel traz para a vista quando um teste acaba. */
  refDaLinha?: Ref<HTMLDivElement>
}) {
  const l = t.fluxos.testeDeMock
  const { response, error } = resultado
  const resumo = resumoDaTranscricao(t, resultado, roteiro)
  const tempo = tempoDoTeste(t, resultado, roteiro)
  const onde = ondeORodou(t, resultado)
  const tipo = response?.headers.find(([nome]) => nome.toLowerCase() === 'content-type')?.[1] ?? ''
  const corpo = response && tipo.includes('json') ? prettyJson(response.body) : (response?.body ?? '')
  // Formatado antes de cortar: cortar antes deixaria um JSON pela metade, que
  // não se formata.
  const estado = useMemo(
    () => (resultado.state ? cortarParaATela(estadoFormatado(resultado.state)) : null),
    [resultado.state],
  )

  return (
    <div className="flex flex-col gap-2 text-xs">
      {/* A margem de rolagem deixa à vista também o começo do que vem abaixo. */}
      <div ref={refDaLinha} className="flex scroll-mb-16 flex-wrap items-baseline gap-x-3 gap-y-1">
        <span className="font-semibold">{l.resultado}</span>
        {resumo && <span>{resumo}</span>}
        {response && !resumo && (
          <span className={cn('font-mono font-semibold', statusToneClass[statusTone(response.status)])}>
            {response.status} {statusText(response.status)}
          </span>
        )}
        {tempo && <span className="text-muted-foreground">{tempo}</span>}
        {response && response.delayMs > 0 && (
          <span className="text-muted-foreground">{l.atraso(response.delayMs)}</span>
        )}
        {onde && <span className="text-muted-foreground">{onde}</span>}
      </div>

      {error && (
        <div className="border-destructive/40 bg-destructive/5 flex flex-col gap-1 rounded-md border px-2.5 py-2">
          <p className="text-destructive flex items-center gap-1.5 font-medium">
            <AlertTriangle className="size-3.5 shrink-0" aria-hidden />
            {tituloDoErro(t, error)}
          </p>
          <pre className="font-mono text-[11px] break-words whitespace-pre-wrap">{error.message}</pre>
        </div>
      )}

      {resultado.type === 'sse' && (
        // A lista ocupa a altura que precisa, até um teto; dali para baixo rola.
        <div className="flex max-h-80 flex-col">
          <SSEEvents events={resultado.events ?? []} running={false} total={resultado.events?.length ?? 0} />
        </div>
      )}
      {resultado.type === 'websocket' && (
        <div className="flex max-h-80 flex-col">
          {/* A sessão do teste já acabou: sem onSend, o campo de escrita não aparece. */}
          <WSMessages messages={resultado.messages ?? []} connected={false} total={resultado.messages?.length ?? 0} />
        </div>
      )}
      {resultado.close && (
        <p className="text-muted-foreground font-mono">
          {t.resposta.status.fechado(resultado.close.code)}
          {resultado.close.reason ? ` · ${resultado.close.reason}` : ''}
        </p>
      )}

      {response && (
        <div className="flex flex-col gap-1">
          {response.headers.length > 0 && (
            <dl className="bg-muted/40 grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5 rounded-md border px-2.5 py-1.5 font-mono text-[11px]">
              {response.headers.map(([nome, valor], i) => (
                <div key={`${nome}-${i}`} className="contents">
                  <dt className="text-muted-foreground">{nome}</dt>
                  <dd className="break-all">{valor}</dd>
                </div>
              ))}
            </dl>
          )}
          {/* Numa transcrição o corpo é a lista acima; aqui ficam só os headers da abertura. */}
          {!resumo &&
            (response.body === '' ? (
              <p className="text-muted-foreground">{l.semCorpo}</p>
            ) : (
              <pre className="bg-muted/40 max-h-60 overflow-auto rounded-md border px-2.5 py-1.5 font-mono text-[11px] whitespace-pre-wrap">
                {corpo}
              </pre>
            ))}
          {!resumo && response.bodyTruncated && <p className="text-status-warn">{l.corpoCortado}</p>}
        </div>
      )}

      {resultado.simulated && (
        <p className="text-muted-foreground flex items-start gap-1.5">
          <Clock className="mt-px size-3.5 shrink-0" aria-hidden />
          <span>{l.legendaSimulado}</span>
        </p>
      )}

      {resultado.logs.length > 0 && (
        <div className="flex flex-col gap-1">
          <span className="font-semibold">{l.logs}</span>
          <pre className="bg-muted/40 max-h-40 overflow-auto rounded-md border px-2.5 py-1.5 font-mono text-[11px] whitespace-pre-wrap">
            {resultado.logs.join('\n')}
          </pre>
        </div>
      )}

      {resultado.stateError && (
        // O código respondeu bem: a resposta acima vale. Só o estado
        // depois da chamada não pôde ser lido (um BigInt, grande demais).
        <div className="border-status-warn/40 bg-status-warn/10 flex flex-col gap-1 rounded-md border px-2.5 py-2">
          <p className="text-status-warn flex items-center gap-1.5 font-medium">
            <AlertTriangle className="size-3.5 shrink-0" aria-hidden />
            {l.estadoIlegivel}
          </p>
          <pre className="font-mono text-[11px] break-words whitespace-pre-wrap">{resultado.stateError.message}</pre>
        </div>
      )}

      {estado && (
        <details className="flex flex-col gap-1">
          <summary className="cursor-pointer font-semibold">{l.estadoDepois}</summary>
          <pre className="bg-muted/40 mt-1 max-h-40 overflow-auto rounded-md border px-2.5 py-1.5 font-mono text-[11px] whitespace-pre-wrap">
            {estado.texto}
          </pre>
          {estado.cortado && <p className="text-status-warn mt-1">{t.fluxos.servidorMock.estadoCortado}</p>}
        </details>
      )}
    </div>
  )
}
