import {
  Fragment,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from 'react'
import {
  AlertTriangle,
  ArrowLeft,
  Bot,
  ChevronDown,
  ChevronRight,
  Eraser,
  Loader2,
  MessageSquarePlus,
  RefreshCw,
  SendHorizontal,
  Server,
  Settings2,
  Sparkles,
  Trash2,
  User,
} from 'lucide-react'
import { toast } from 'sonner'
import { CodeBlock } from '@/components/code-block'
import { MethodBadge } from '@/components/method-badge'
import {
  Alvos,
  AvisoDeOutraColecao,
  ModeloEmUso,
  OpcaoDeContexto,
  OpcoesDeContexto,
  PreviaDoEnvio,
  Progresso,
  SeletorDeLinguagem,
} from '@/components/mock-generate-dialog'
import {
  ArquivoEscolhido,
  Avisos,
  Consumo,
  EstadoDoServicoGerado,
  RascunhoDoServico,
  type GravadoDoRascunho,
} from '@/components/service-generate-draft'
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
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { armazemDoChat, useChatDeIA } from '@/hooks/use-chat-de-ia'
import {
  useColecaoDoDialogo,
  usePrevia,
  useRotaInicial,
  useServicosDoDialogo,
  useStatusDaIA,
} from '@/hooks/use-geracao'
import { useWorkspace } from '@/hooks/use-workspace'
import { usePredefinicoes } from '@/hooks/workspace/use-predefinicoes'
import { injetarStatus, useServicoAoVivo } from '@/hooks/workspace/use-servico-ao-vivo'
import { formatarDataRelativa, formatarDuracao, formatarLista, useIdioma, useTextos, type Textos } from '@/i18n'
import { pedirConfiguracoes } from '@/lib/abrir-configuracoes'
import { api } from '@/lib/api'
import { apiServicos } from '@/lib/api-servicos'
import {
  chaveDaConversa,
  mudancasDoServico,
  mudancasDosMocks,
  partesDasOpcoes,
  resumoDoContexto,
  separadorAntes,
  situacaoDaResposta,
  turnosDoProximoEnvio,
  type EntradaDoChat,
  type EstadoDoChat,
  type MudancaDaEntrada,
  type PendenteDoChat,
} from '@/lib/chat-de-ia'
import { comoFrase } from '@/lib/format'
import {
  alvoDaGeracaoDoMock,
  comAsSubstituicoes,
  configuracaoProntaParaGerar,
  conflitosDoRascunho,
  destinoDoStatus,
  escolhaInicial,
  marcadosPorPadrao,
  pedidoDeGeracao,
  planoDeAplicacao,
  podarEscolha,
  saidaDoErro,
  type EscolhaDaGeracao,
  type PlanoDeAplicacao,
} from '@/lib/geracao'
import { aplicadoDe, aplicarRascunho } from '@/lib/geracao-acoes'
import {
  alvosGravados,
  escolhaDoServico,
  estadoPedeCorrecao,
  tetoFechaODestinoServico,
  textoDoConsole,
} from '@/lib/geracao-servico'
import {
  MAX_BYTES_DO_PEDIDO,
  MAX_LINHAS_DO_CONSOLE_DA_GERACAO,
  ehLocal,
  type AIStatus,
  type MockGenerationResult,
} from '@/lib/ia-types'
import { bytesDoTexto, estadoFormatado, mesclarEstadoInicial } from '@/lib/mock-codigo'
import { ocupadosDe } from '@/lib/servicos'
import { MAX_SERVICES_PER_COLLECTION } from '@/lib/servicos-types'
import { servicoIdDaAba, type MockTab, type ServiceTab } from '@/lib/tabs'
import { requisicoesDaArvore } from '@/lib/tree'
import type { Mock } from '@/lib/types'
import { cn } from '@/lib/utils'

/**
 * Geração com IA como chat (painel IA de serviço salvo, aba de serviço novo e
 * segundo painel de mock). O estado fica em `hooks/use-chat-de-ia.ts` por aba,
 * sobrevivendo à desmontagem; todo texto vindo do modelo é exibido como texto,
 * nunca como HTML.
 */

/** "Configurar IA": abre Configurações › IA. */
const abrirAbaIA = () => pedirConfiguracoes('ai')

/** O que vale para o erro da última resposta, quando ele é desta sessão. */
interface AcoesDoErro {
  kind: string
  onTentarDeNovo: () => void
  onAjustar: () => void
  /** "Tirar o corpo dos exemplos", quando o contexto não coube e eles estão ligados. */
  onTirarCorpos?: () => void
}

export interface PropsDoPainelDoChat {
  t: Textos
  estado: EstadoDoChat
  status: AIStatus | null
  erroDoStatus: string | null
  configuracaoMudou: boolean
  /** O que vem acima da conversa: a linguagem de um serviço novo, de que coleção é, o alvo do mock. */
  cabecalho?: ReactNode
  /** O texto da conversa vazia, e o exemplo do que pedir. */
  vazio: string
  exemplo: string
  /** A linha "Contexto" fechada: o resumo do que vai. */
  resumoDoContexto: string
  /** O que a linha "Contexto" abre: alvos, opções, console, prévia. */
  contexto: ReactNode
  contextoAberto: boolean
  onContexto: (aberto: boolean) => void
  podeEnviar: boolean
  /** Por que não dá para enviar (alvo faltando, pedido grande, teto); null quando não há o que dizer. */
  motivo: string | null
  /** O motivo é a falta de alvo, que se resolve em "Contexto": com ele fechado, a frase o abre. */
  faltaAlvo?: boolean
  pedidoInvalido?: boolean
  onPedido: (texto: string) => void
  onEnviar: (texto: string) => void
  onCancelar: () => void
  onNovaConversa: () => void
  onLimpar: () => void
  /** O conteúdo da resposta pendente (os arquivos, o código, os botões). */
  pendente?: ReactNode
  /** O que vai embaixo de uma resposta aplicada nesta sessão (o estado ao vivo do serviço). */
  depoisDaAplicada?: (entrada: EntradaDoChat) => ReactNode
  acoesDoErro?: AcoesDoErro
  /** O relógio do progresso; o componente tem o seu quando não vem (os testes o fixam). */
  agora?: number
  /** O campo do pedido, para o foco pedido pelos botões "… com IA". */
  campo?: RefObject<HTMLTextAreaElement | null>
  /** O foco pedido foi dado: o armazém esquece o pedido. */
  onFocoDado?: () => void
}

/**
 * O chat desenhado: a linha do modelo com "Nova conversa" e "Limpar
 * conversa"; as mensagens, rolando, com a resposta em andamento; e embaixo a
 * linha "Contexto" e o campo do pedido. Não chama a API: quem o usa passa o
 * estado e as ações.
 */
export function PainelDoChat(p: PropsDoPainelDoChat) {
  const { t, estado } = p
  const c = t.ia.chat
  const g = t.ia.geracao
  const gerando = estado.geracao.fase === 'gerando'
  const [limpando, setLimpando] = useState(false)
  const [relogio, setRelogio] = useState(() => Date.now())
  const agora = p.agora ?? relogio
  const lista = useRef<HTMLDivElement>(null)
  const botaoDoContexto = useRef<HTMLButtonElement>(null)
  const campoProprio = useRef<HTMLTextAreaElement>(null)
  const campo = p.campo ?? campoProprio
  const entradas = estado.entradas
  const ultima = entradas.at(-1)
  const pendente = estado.pendente?.entradaId ?? null

  // O relógio da etapa só anda enquanto a geração corre.
  useEffect(() => {
    if (!gerando || p.agora !== undefined) return
    const id = setInterval(() => setRelogio(Date.now()), 500)
    return () => clearInterval(id)
  }, [gerando, p.agora])

  // Uma mensagem nova (o pedido, a resposta, o andamento) leva a lista ao fim.
  useEffect(() => {
    const el = lista.current
    if (el) el.scrollTop = el.scrollHeight
  }, [entradas.length, estado.emCurso, gerando, pendente])

  // O foco pedido pelos botões "Ajustar/Corrigir com IA", uma vez.
  const { focoPedido } = estado
  const { onFocoDado } = p
  useEffect(() => {
    if (!focoPedido) return
    campo.current?.focus()
    onFocoDado?.()
  }, [focoPedido, campo, onFocoDado])

  const enviar = () => {
    if (p.podeEnviar) p.onEnviar(estado.pedido.trim())
  }

  return (
    // A rolagem de fora só entra numa janela baixa demais até para o mínimo:
    // o campo do pedido nunca fica fora de alcance.
    <div className="@container flex h-full min-h-0 flex-col overflow-y-auto">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1 border-b px-3 py-2">
        {/* Num painel estreito (ao lado), os botões descem em vez de espremer o modelo. */}
        <div className="min-w-0 flex-[1_1_16rem]">
          <ModeloEmUso t={t} status={p.status} erro={p.erroDoStatus} onAbrirAbaIA={abrirAbaIA} />
        </div>
        <div className="ml-auto flex items-center gap-1">
          <Button
            variant="ghost"
            size="xs"
            onClick={p.onNovaConversa}
            disabled={gerando || estado.conversa === null}
            title={c.novaConversaDica}
          >
            <MessageSquarePlus /> {c.novaConversa}
          </Button>
          <Button
            variant="ghost"
            size="xs"
            onClick={() => setLimpando(true)}
            disabled={gerando || (entradas.length === 0 && !estado.pendente)}
            className="text-muted-foreground hover:text-destructive"
          >
            <Eraser /> {c.limpar}
          </Button>
        </div>
      </div>

      {p.cabecalho && <div className="flex flex-col gap-2 border-b px-3 py-2">{p.cabecalho}</div>}

      {/* Quem não vê a tela ouve a etapa e a chegada da resposta. A região
          existe sempre: uma que nasce com o texto nem sempre é lida. */}
      <p role="status" aria-live="polite" className="sr-only">
        {gerando ? g.etapas[estado.geracao.etapa] : ''}
      </p>

      {/* Com Contexto aberto a lista encolhe, mas a conversa não some: guarda
          até 6rem do que sobra além do cabeçalho, do Contexto no mínimo e do
          campo (uns 16rem). Num painel baixo cede antes de empurrar o campo
          para fora; vazia, cede tudo. */}
      <div
        ref={lista}
        className={cn(
          'relative flex-1 overflow-y-auto px-3',
          entradas.length > 0 || estado.emCurso ? 'min-h-[clamp(0px,calc(100%-16rem),6rem)]' : 'min-h-0',
        )}
      >
        <div className="py-3">
          {estado.historico === 'lendo' && (
            <p className="text-muted-foreground mb-3 flex items-center gap-1.5 text-xs">
              <Loader2 className="size-3.5 animate-spin" aria-hidden /> {c.lendoHistorico}
            </p>
          )}
          {estado.historico === 'falhou' && <p className="text-status-warn mb-3 text-xs">{c.historicoFalhou}</p>}

          {entradas.length === 0 && !estado.emCurso && estado.historico !== 'lendo' && (
            <div className="text-muted-foreground mx-auto flex max-w-md flex-col items-center gap-1.5 py-6 text-center text-sm">
              <Sparkles className="size-5" aria-hidden />
              <p>{p.vazio}</p>
            </div>
          )}

          <section role="log" aria-live="polite" aria-label={c.mensagens}>
            <ol className="flex flex-col gap-3">
              {entradas.map((entrada, i) => {
                const situacao = situacaoDaResposta(entrada, pendente)
                const daSessao = entrada.status === 'error' && entrada === ultima && estado.geracao.fase === 'falhou'
                return (
                  <Fragment key={entrada.id}>
                    {separadorAntes(entradas, i) && <Separador texto={c.separador} />}
                    <BolhaDoPedido t={t} prompt={entrada.prompt} targets={entrada.targets} console={entrada.console} />
                    <BolhaDaResposta
                      t={t}
                      entrada={entrada}
                      situacao={situacao}
                      conteudo={situacao === 'pendente' ? p.pendente : null}
                      depois={entrada.applied ? p.depoisDaAplicada?.(entrada) : null}
                      acoes={daSessao && !gerando ? p.acoesDoErro : undefined}
                    />
                  </Fragment>
                )
              })}
              {estado.emCurso && (
                <>
                  {estado.emCurso.fresh && entradas.length > 0 && <Separador texto={c.separador} />}
                  <BolhaDoPedido
                    t={t}
                    prompt={estado.emCurso.prompt}
                    targets={estado.emCurso.targets}
                    console={estado.emCurso.console}
                  />
                </>
              )}
            </ol>
          </section>

          {gerando && (
            // Fora da região viva: o relógio muda a cada meio segundo, e a etapa
            // já é anunciada pela linha de situação.
            <div className="mt-3 flex flex-col gap-2 rounded-lg border p-2.5">
              <Progresso t={t} estado={estado.geracao} agora={agora} local={estado.local} compacto />
              <Button variant="outline" size="xs" className="w-fit" onClick={p.onCancelar}>
                {t.comum.acoes.cancelar}
              </Button>
            </div>
          )}
        </div>
      </div>

      {/* Só a caixa do Contexto encolhe (e rola): o campo do pedido e o Enviar
          ficam sempre à vista, numa janela baixa também. */}
      <div className="flex min-h-0 flex-col gap-2 border-t px-3 py-2">
        {p.configuracaoMudou && (
          <p
            role="alert"
            className="border-status-warn/40 bg-status-warn/10 flex shrink-0 items-start gap-1.5 rounded-md border px-2.5 py-2 text-xs"
          >
            <AlertTriangle className="text-status-warn mt-px size-3.5 shrink-0" aria-hidden />
            <span>{g.configuracaoMudou}</span>
          </p>
        )}

        <button
          ref={botaoDoContexto}
          type="button"
          onClick={() => p.onContexto(!p.contextoAberto)}
          aria-expanded={p.contextoAberto}
          aria-controls="ia-chat-contexto"
          className="text-muted-foreground hover:text-foreground flex min-w-0 shrink-0 items-center gap-1 text-left text-xs"
        >
          {p.contextoAberto ? (
            <ChevronDown className="size-3.5 shrink-0" aria-hidden />
          ) : (
            <ChevronRight className="size-3.5 shrink-0" aria-hidden />
          )}
          <span className="text-foreground font-medium">{c.contexto}</span>
          <span className="min-w-0 truncate">{p.resumoDoContexto}</span>
        </button>
        {p.contextoAberto && (
          // `relative`: os textos só para o leitor de tela são absolutos, e sem ele
          // escapam desta rolagem e esticam a página inteira.
          <div id="ia-chat-contexto" className="relative flex max-h-96 min-h-16 shrink flex-col gap-4 overflow-y-auto rounded-md border p-2.5">
            {p.contexto}
          </div>
        )}

        <form
          className="flex shrink-0 items-end gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            enviar()
          }}
        >
          <Textarea
            ref={campo}
            id="ia-chat-pedido"
            value={estado.pedido}
            onChange={(e) => p.onPedido(e.target.value)}
            onKeyDown={(e) => {
              // Enter envia; Shift+Enter quebra a linha. No meio de uma
              // composição (acentos, IME) o Enter é da composição.
              if (e.key !== 'Enter' || e.shiftKey || e.nativeEvent.isComposing) return
              e.preventDefault()
              enviar()
            }}
            placeholder={c.exemplo(p.exemplo)}
            aria-label={c.campo}
            aria-describedby="ia-chat-dica"
            aria-invalid={p.pedidoInvalido || undefined}
            rows={1}
            className="max-h-48 min-h-9 resize-none text-sm [field-sizing:content]"
          />
          <Button type="submit" size="icon" disabled={!p.podeEnviar} aria-label={c.enviar} title={c.enviar}>
            <SendHorizontal />
          </Button>
        </form>
        <p id="ia-chat-dica" className={cn('shrink-0 text-xs', p.motivo ? 'text-status-warn' : 'text-muted-foreground')}>
          {p.motivo && p.faltaAlvo && !p.contextoAberto ? (
            <button
              type="button"
              className="cursor-pointer text-left underline underline-offset-2"
              onClick={() => {
                p.onContexto(true)
                // Aberto o Contexto, este botão some: o foco vai para o dele.
                botaoDoContexto.current?.focus()
              }}
            >
              {p.motivo}
            </button>
          ) : (
            (p.motivo ?? c.enviarDica)
          )}
        </p>
      </div>

      <AlertDialog open={limpando} onOpenChange={setLimpando}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{c.limparTitulo}</AlertDialogTitle>
            <AlertDialogDescription>{c.limparTexto}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t.comum.acoes.cancelar}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={p.onLimpar}
            >
              {c.limparConfirmar}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}

/** O separador "Nova conversa": a partir dele, a IA não recebe os pedidos de cima. */
function Separador({ texto }: { texto: string }) {
  return (
    <li role="separator" className="text-muted-foreground flex items-center gap-2 text-[11px]">
      <span className="bg-border h-px flex-1" aria-hidden />
      {texto}
      <span className="bg-border h-px flex-1" aria-hidden />
    </li>
  )
}

/** O pedido da pessoa e, pequeno, o que foi junto. */
function BolhaDoPedido({
  t,
  prompt,
  targets,
  console: comConsole,
}: {
  t: Textos
  prompt: string
  targets?: number
  console?: boolean
}) {
  const c = t.ia.chat
  const junto = resumoDoContexto([!!targets && c.alvos(targets), comConsole && c.console])
  return (
    <li className="flex flex-col items-end gap-0.5">
      <span className="text-muted-foreground flex items-center gap-1 text-[11px]">
        <User className="size-3" aria-hidden /> {c.voce}
      </span>
      <p className="bg-primary/10 max-w-[90%] rounded-lg px-2.5 py-1.5 text-sm break-words whitespace-pre-wrap">
        {prompt}
      </p>
      {junto && <span className="text-muted-foreground text-[11px]">{junto}</span>}
    </li>
  )
}

const COR_DA_MUDANCA: Record<MudancaDaEntrada['kind'], string> = {
  new: 'text-status-ok',
  changed: 'text-status-warn',
  removed: 'text-destructive',
}

/**
 * A resposta da IA. A pendente traz o conteúdo que veio de quem a desenha (os
 * arquivos e os botões, que já trazem as notas e os avisos); as outras, só o
 * resumo gravado: as notas, os avisos, o que mudou, o modelo e o estado.
 */
function BolhaDaResposta({
  t,
  entrada,
  situacao,
  conteudo,
  depois,
  acoes,
}: {
  t: Textos
  entrada: EntradaDoChat
  situacao: ReturnType<typeof situacaoDaResposta>
  conteudo: ReactNode
  depois: ReactNode
  acoes?: AcoesDoErro
}) {
  const c = t.ia.chat
  const g = t.ia.geracao
  const comConteudo = situacao === 'pendente' && !!conteudo
  const rodape = [
    entrada.model && entrada.durationMs ? g.modeloEDuracao(entrada.model, formatarDuracao(entrada.durationMs)) : entrada.model,
  ].filter(Boolean)
  return (
    <li className="flex flex-col gap-2 rounded-lg border p-2.5 text-sm">
      <span className="text-muted-foreground flex flex-wrap items-center gap-1.5 text-[11px]">
        <Bot className="size-3" aria-hidden /> {c.ia}
        {entrada.at && <span>· {formatarDataRelativa(entrada.at)}</span>}
        {entrada.status === 'ok' && situacao !== 'pendente' && (
          <Badge
            variant="outline"
            className={cn('ml-auto text-[10px]', situacao === 'aplicada' && 'border-status-ok/40 text-status-ok')}
          >
            {c.situacoes[situacao]}
          </Badge>
        )}
      </span>

      {entrada.status === 'error' && (
        <div role="alert" className="border-destructive/40 bg-destructive/5 flex flex-col gap-2 rounded-md border p-2.5">
          <p className="text-destructive flex items-center gap-1.5 font-medium">
            <AlertTriangle className="size-4 shrink-0" aria-hidden /> {g.falhou}
          </p>
          {entrada.error && <p className="text-xs whitespace-pre-wrap">{comoFrase(entrada.error)}</p>}
          {acoes && <AcoesDaFalha t={t} acoes={acoes} />}
        </div>
      )}

      {entrada.status === 'cancelled' && <p className="text-muted-foreground text-xs">{c.cancelada}</p>}

      {entrada.status === 'ok' &&
        (comConteudo ? (
          <div className="flex flex-col gap-3">{conteudo}</div>
        ) : (
          <>
            {entrada.notes && <p className="text-xs whitespace-pre-wrap">{entrada.notes}</p>}
            {entrada.warnings && entrada.warnings.length > 0 && <Avisos t={t} avisos={entrada.warnings} recolhido />}
            {entrada.changes && entrada.changes.length > 0 ? (
              <div className="flex flex-col gap-1">
                <span className="text-muted-foreground text-xs font-medium">{c.oQueMudou}</span>
                <ul className="flex flex-col gap-0.5 text-xs">
                  {entrada.changes.map((m) => (
                    <li key={`${m.kind}:${m.path}`} className="flex items-baseline gap-2">
                      <span className={cn('min-w-0 truncate font-mono', m.kind === 'removed' && 'line-through')} title={m.path}>
                        {m.path}
                      </span>
                      <span className={cn('shrink-0 text-[11px]', COR_DA_MUDANCA[m.kind])}>{c.mudancas[m.kind]}</span>
                    </li>
                  ))}
                </ul>
              </div>
            ) : (
              <p className="text-muted-foreground text-xs">{c.semMudancas}</p>
            )}
            {situacao === 'naoAplicada' && <p className="text-muted-foreground text-[11px]">{c.soResumo}</p>}
            {rodape.length > 0 && <p className="text-muted-foreground text-[11px]">{rodape.join(' · ')}</p>}
          </>
        ))}

      {depois}
    </li>
  )
}

/** O que fazer diante do erro da última resposta: configurar, tentar de novo, ajustar, tirar os corpos. */
function AcoesDaFalha({ t, acoes }: { t: Textos; acoes: AcoesDoErro }) {
  const g = t.ia.geracao
  const saida = saidaDoErro(acoes.kind)
  return (
    <div className="flex flex-wrap gap-2">
      {acoes.kind === 'context' && acoes.onTirarCorpos && (
        <Button size="xs" variant="outline" onClick={acoes.onTirarCorpos}>
          {g.tirarCorposDosExemplos}
        </Button>
      )}
      {saida === 'configurar' && (
        <Button size="xs" variant="outline" onClick={abrirAbaIA}>
          <Settings2 /> {g.abrirAbaIA}
        </Button>
      )}
      {saida === 'tentarDeNovo' && (
        <Button size="xs" variant="outline" onClick={acoes.onTentarDeNovo}>
          <RefreshCw /> {t.comum.acoes.tentarDeNovo}
        </Button>
      )}
      <Button size="xs" variant="ghost" onClick={acoes.onAjustar}>
        {g.ajustarPedido}
      </Button>
    </div>
  )
}

/**
 * Estado do dono, leitura do histórico gravado, provedor em uso e ações comuns
 * (enviar, cancelar, nova conversa, limpar e saídas do erro).
 */
function useChat(dono: string, t: Textos) {
  const estado = useChatDeIA(dono)
  const ia = useStatusDaIA(t)
  const [contextoAberto, setContextoAberto] = useState(false)
  const campo = useRef<HTMLTextAreaElement>(null)

  useEffect(() => {
    void armazemDoChat.garantirHistorico(dono)
  }, [dono])

  const onFocoDado = useCallback(() => armazemDoChat.consumirFoco(dono), [dono])

  return { estado, ia, contextoAberto, setContextoAberto, campo, onFocoDado }
}

/** O que muda do envio de um chat para o outro. */
interface EnvioDoPainel {
  collectionId: string
  escolha: EscolhaDaGeracao
  /** A foto do console que vai na revisão de um serviço; vazia, nada. */
  console: string
  idioma: string
  status: AIStatus | null
  mudancas: (resultado: MockGenerationResult) => MudancaDaEntrada[] | Promise<MudancaDaEntrada[]>
  onMudou: () => void
}

/**
 * Envia pelo armazém; no fim, só a configuração que mudou pede alguma coisa. O
 * cancelamento a própria conversa já diz, sem um aviso por cima do campo.
 */
function enviarPeloArmazem(dono: string, texto: string, e: EnvioDoPainel) {
  const destino = destinoDoStatus(e.status)
  const servico = e.escolha.destino === 'servico'
  void armazemDoChat
    .enviar(dono, {
      collectionId: e.collectionId,
      chave: chaveDaConversa(e.escolha),
      prompt: texto,
      montar: (turnos) => pedidoDeGeracao(e.escolha, texto, turnos, e.idioma, destino, e.console),
      targets: e.escolha.requestIds.length + (servico ? 0 : e.escolha.mockIds.length),
      console: !!e.console,
      alvos: [...e.escolha.requestIds],
      local: ehLocal(e.status),
      provider: e.status?.provider,
      mudancas: e.mudancas,
    })
    .then((fim) => {
      if (fim?.tipo === 'erro' && fim.kind === 'changed') e.onMudou()
    })
}

/**
 * Chat de um serviço em contêiner (revisão com arquivos e console, ou criação
 * pelo cartão "Gerar com IA"). Ao criar, a aba vira a do serviço mantendo a conversa.
 */
export function ChatDoServico({ tab }: { tab: ServiceTab }) {
  const ws = useWorkspace()
  const t = useTextos()
  const idioma = useIdioma()
  const s = t.ia.servico
  const c = t.ia.chat
  const g = t.ia.geracao
  const dono = tab.id
  const { estado, ia, contextoAberto, setContextoAberto, campo, onFocoDado } = useChat(dono, t)
  const { predefinicoes } = usePredefinicoes()
  const collectionId = tab.draft.collectionId
  const salvoId = servicoIdDaAba(tab.id)
  const dados = useColecaoDoDialogo(collectionId)
  const colecao = ws.collections.find((x) => x.id === collectionId)
  const requisicoes = useMemo(() => requisicoesDaArvore(dados.tree), [dados.tree])
  const servicosDaColecao = useServicosDoDialogo(collectionId, ws.servicosDisponiveis)
  const ocupados = useMemo(
    () => (servicosDaColecao.lista ? ocupadosDe(servicosDaColecao.lista.map((x) => x.service)) : null),
    [servicosDaColecao.lista],
  )
  const vivo = useServicoAoVivo(salvoId)
  const statusDoServico = vivo.console.status ?? ws.servicos.find((x) => x.service.id === salvoId)?.status ?? null

  // A escolha: a da pessoa, quando ela mexeu; senão a padrão — num salvo, as
  // requisições da última geração gravada nele (`aiTargets`), que existem na
  // árvore; num novo, nenhuma. Derivada a cada desenho: a árvore que chega
  // depois marca os gravados sem efeito nenhum, e o que sumiu sai.
  const aiTargets = tab.saved?.aiTargets
  const padrao = useMemo(
    () =>
      escolhaDoServico(
        salvoId ? alvosGravados(aiTargets, requisicoes.map((r) => r.id)) : [],
        salvoId ? { serviceId: salvoId } : {},
      ),
    [salvoId, aiTargets, requisicoes],
  )
  const base = podarEscolha(estado.escolha ?? padrao, dados.idsDeRequisicoes, null)
  // O console se liga sozinho com o serviço em falha, até a pessoa mexer nele.
  const consoleLigado = !!salvoId && (estado.consoleEscolhido ?? estadoPedeCorrecao(statusDoServico?.state))
  const escolha: EscolhaDaGeracao = {
    ...base,
    destino: 'servico',
    mockIds: [],
    serviceId: salvoId ?? '',
    preset: salvoId ? '' : base.preset,
    incluirConsole: consoleLigado,
  }
  const textoDoConsoleAgora = useMemo(
    () => (consoleLigado ? textoDoConsole(vivo.console.linhas) : ''),
    [consoleLigado, vivo.console.linhas],
  )
  const linhasNaFoto = consoleLigado
    ? textoDoConsoleAgora
      ? textoDoConsoleAgora.split('\n').length
      : 0
    : Math.min(vivo.console.linhas.length, MAX_LINHAS_DO_CONSOLE_DA_GERACAO)

  const bloqueio = salvoId
    ? null
    : !ws.servicosDisponiveis
      ? s.semGerente
      : tetoFechaODestinoServico('', undefined, servicosDaColecao.lista?.length ?? 0, MAX_SERVICES_PER_COLLECTION)
        ? s.teto(MAX_SERVICES_PER_COLLECTION)
        : null
  const pedido = estado.pedido
  const pedidoGrande = bytesDoTexto(pedido) > MAX_BYTES_DO_PEDIDO
  // Numa revisão os alvos são os arquivos atuais: nenhuma requisição precisa estar marcada.
  const alvosBastam = !!salvoId || escolha.requestIds.length > 0
  const faltaAlvo = !bloqueio && !pedidoGrande && pedido.trim() !== '' && !alvosBastam
  const gerando = estado.geracao.fase === 'gerando'
  const chave = chaveDaConversa(escolha)
  const destino = useMemo(() => destinoDoStatus(ia.status), [ia.status])

  const previa = usePrevia(
    contextoAberto && !gerando && pedido.trim() !== '' && !pedidoGrande && alvosBastam && !bloqueio,
    collectionId,
    escolha,
    pedido,
    turnosDoProximoEnvio(estado, chave),
    idioma,
    destino,
    ia.relerPorMudanca,
    textoDoConsoleAgora,
  )

  const podeEnviar =
    !gerando &&
    pedido.trim() !== '' &&
    !pedidoGrande &&
    alvosBastam &&
    !bloqueio &&
    configuracaoProntaParaGerar(ia.status, previa.previa)

  const mudarEscolha = (nova: EscolhaDaGeracao) => armazemDoChat.mudarEscolha(dono, nova)

  const enviar = (texto: string) => {
    ia.esquecerMudanca()
    enviarPeloArmazem(dono, texto, {
      collectionId,
      escolha,
      console: textoDoConsoleAgora,
      idioma,
      status: ia.status,
      onMudou: ia.relerPorMudanca,
      // O que mudou é contado contra o serviço salvo, relido agora: a tela
      // de antes pode estar velha.
      mudancas: async (r) => {
        if (!r.service) return mudancasDosMocks(r)
        if (!r.service.serviceId) return mudancasDoServico(null, r.service)
        const atuais = await apiServicos
          .get(r.service.serviceId)
          .then((x) => x.service.files ?? [])
          .catch(() => null)
        return mudancasDoServico(atuais, r.service)
      },
    })
  }

  /** "Corrigir com IA": o console liga e o pedido de correção fica escrito, com o foco no campo. */
  const corrigirComOErro = () =>
    armazemDoChat.pedirFoco(dono, { pedido: s.pedidoCorrigirComErro, trocar: true, console: true })

  /**
   * Depois de "Criar serviço" ou "Atualizar serviço": a resposta fica
   * aplicada; a lista, o ponto da barra lateral e a aba acompanham. O serviço
   * criado ocupa esta aba (que era a de um novo), no painel IA.
   */
  const aposGravar = (pendente: PendenteDoChat, feito: GravadoDoRascunho) => {
    armazemDoChat.aplicada(dono, pendente.entradaId, feito.servico.id)
    injetarStatus(feito.servico.id, feito.status)
    ws.atualizarStatusDoServico(feito.status)
    servicosDaColecao.reler()
    void ws.reloadServicos()
    if (feito.tipo === 'atualizado') ws.servicoGravadoFora(feito.servico)
    else ws.servicoCriadoNaAba(tab.id, feito.servico)
  }

  const pendente = estado.pendente
  const gerado = pendente?.resultado.service

  const resumo = resumoDoContexto([
    escolha.requestIds.length > 0 ? c.alvos(escolha.requestIds.length) : salvoId ? c.arquivosAtuais : c.semAlvos,
    ...partesDasOpcoes(t, escolha, consoleLigado),
  ])

  return (
    <PainelDoChat
      t={t}
      estado={estado}
      status={ia.status}
      erroDoStatus={ia.erro}
      configuracaoMudou={ia.mudou}
      cabecalho={
        !salvoId || !dados.ativa || colecao?.origin === 'mcp' ? (
          <>
            {!dados.ativa && colecao && <AvisoDeOutraColecao texto={g.deOutraColecao(colecao.name)} />}
            {colecao?.origin === 'mcp' && <p className="text-status-warn text-xs">{g.naoConfiavel}</p>}
            {!salvoId && (
              <SeletorDeLinguagem
                t={t}
                predefinicoes={predefinicoes}
                preset={escolha.preset}
                onPreset={(preset) => mudarEscolha({ ...escolha, preset })}
                travado={gerando}
              />
            )}
          </>
        ) : undefined
      }
      vazio={salvoId ? c.vazioServico : c.vazioServicoNovo}
      exemplo={c.exemploServico}
      resumoDoContexto={resumo}
      contextoAberto={contextoAberto}
      onContexto={setContextoAberto}
      contexto={
        <>
          <Alvos
            t={t}
            escolha={escolha}
            onEscolha={mudarEscolha}
            requisicoes={requisicoes}
            mocks={[]}
            rota={null}
            servico
          />
          <OpcoesDeContexto t={t} escolha={escolha} onEscolha={mudarEscolha} />
          {salvoId && (
            <OpcaoDeContexto
              id="ia-chat-console"
              marcado={consoleLigado}
              onChange={(ligado) => armazemDoChat.mudarConsole(dono, ligado)}
              rotulo={s.incluirConsole(linhasNaFoto)}
              dica={s.incluirConsoleDica}
            />
          )}
          <PreviaDoEnvio t={t} previa={previa} alvosBastam={alvosBastam} />
        </>
      }
      podeEnviar={podeEnviar}
      motivo={bloqueio ?? (pedidoGrande ? g.pedidoGrande : faltaAlvo ? c.faltaAlvo : null)}
      faltaAlvo={faltaAlvo}
      pedidoInvalido={pedidoGrande}
      onPedido={(texto) => armazemDoChat.mudarPedido(dono, texto)}
      onEnviar={enviar}
      onCancelar={() => armazemDoChat.cancelar(dono)}
      onNovaConversa={() => armazemDoChat.novaConversa(dono)}
      onLimpar={() => void armazemDoChat.limpar(dono)}
      pendente={
        pendente && gerado ? (
          <RascunhoDoServico
            // Uma resposta nova é outro rascunho: o arquivo escolhido e o
            // erro do anterior não passam para ela.
            key={pendente.entradaId}
            t={t}
            collectionId={collectionId}
            resultado={pendente.resultado}
            gerado={gerado}
            predefinicoes={predefinicoes}
            ocupados={ocupados}
            alvos={pendente.alvos}
            local={pendente.local}
            gravado={null}
            onGravado={(feito) => aposGravar(pendente, feito)}
            onDescartar={() => armazemDoChat.descartar(dono)}
            onCorrigir={corrigirComOErro}
            noChat
          />
        ) : undefined
      }
      depoisDaAplicada={(entrada) =>
        estado.aplicadoNaSessao?.entradaId === entrada.id ? (
          <EstadoDoServicoGerado
            t={t}
            serviceId={estado.aplicadoNaSessao.serviceId}
            collectionId={collectionId}
            onCorrigir={corrigirComOErro}
            semAbrirAba
          />
        ) : null
      }
      acoesDoErro={acoesDoErro(dono, estado, escolha, enviar)}
      campo={campo}
      onFocoDado={onFocoDado}
    />
  )
}

/** As saídas do erro da última resposta: tentar de novo, ajustar, tirar os corpos dos exemplos. */
function acoesDoErro(
  dono: string,
  estado: EstadoDoChat,
  escolha: EscolhaDaGeracao,
  enviar: (texto: string) => void,
): AcoesDoErro | undefined {
  const erro = estado.geracao.erro
  if (estado.geracao.fase !== 'falhou' || !erro) return undefined
  const texto = estado.geracao.pedido
  return {
    kind: erro.kind,
    onTentarDeNovo: () => enviar(texto),
    onAjustar: () => armazemDoChat.pedirFoco(dono, { pedido: texto, trocar: true }),
    // O conserto mais comum, num clique: sem os corpos dos exemplos (e, com
    // eles, os das últimas respostas). A escolha muda, e o envio seguinte
    // começa uma conversa nova — que é o que cabe na janela.
    onTirarCorpos: escolha.includeExampleBodies
      ? () => {
          armazemDoChat.mudarEscolha(dono, { ...escolha, includeExampleBodies: false })
          armazemDoChat.pedirFoco(dono, { pedido: texto, trocar: true })
        }
      : undefined,
  }
}

/**
 * A aba de um serviço novo depois do cartão "Gerar com IA": o chat ocupa a
 * área no lugar dos cartões, com o caminho de volta a eles.
 */
export function NovoServicoComIA({ tab }: { tab: ServiceTab }) {
  const ws = useWorkspace()
  const t = useTextos()
  const c = t.ia.chat
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex flex-wrap items-center gap-2 border-b px-3 py-2">
        <Button variant="ghost" size="xs" onClick={() => ws.setServiceTab(tab.id, { comIA: false })}>
          <ArrowLeft /> {c.voltarAosCartoes}
        </Button>
        <h2 className="flex items-center gap-1.5 text-sm font-semibold">
          <Sparkles className="size-4" aria-hidden /> {c.novoServico}
        </h2>
      </div>
      <div className="mx-auto flex min-h-0 w-full max-w-5xl flex-1 flex-col">
        <ChatDoServico tab={tab} />
      </div>
    </div>
  )
}

/**
 * O chat de um mock: ajusta o próprio mock com código salvo, ou gera para a
 * rota do mock (novo, ou de resposta fixa — que vira com código ao atualizar).
 * A lista de alvos só aparece quando a rota não tem requisição na coleção:
 * aí a pessoa escolhe qual deve ganhar o mock.
 */
export function ChatDoMock({ tab }: { tab: MockTab }) {
  const ws = useWorkspace()
  const t = useTextos()
  const idioma = useIdioma()
  const c = t.ia.chat
  const g = t.ia.geracao
  const dono = tab.id
  const { estado, ia, contextoAberto, setContextoAberto, campo, onFocoDado } = useChat(dono, t)
  const collectionId = tab.draft.collectionId
  const dados = useColecaoDoDialogo(collectionId)
  const colecao = ws.collections.find((x) => x.id === collectionId)
  const requisicoes = useMemo(() => requisicoesDaArvore(dados.tree), [dados.tree])
  const { alvo, refinar } = useMemo(() => alvoDaGeracaoDoMock(tab.draft, tab.saved), [tab.draft, tab.saved])

  // A requisição da rota, achada como o diálogo acha (a árvore não traz as
  // URLs): marcada, ela é o alvo.
  const [daRota, setDaRota] = useState<string | null>(null)
  const rota = useRotaInicial(alvo.rota, requisicoes, setDaRota)

  const { mockIds, converter } = alvo
  // Ajustando, o alvo é só o mock da aba — nem a requisição da rota achada
  // antes de ele ser criado, nem uma escolha que a pessoa fez quando ele
  // ainda era novo: a requisição e o mock na mesma rota seriam dois alvos
  // para uma rota só, e o servidor recusa.
  const padrao = useMemo(
    () => escolhaInicial(refinar ? { mockIds } : { mockIds, requestIds: daRota ? [daRota] : [] }),
    [refinar, mockIds, daRota],
  )
  const escolha: EscolhaDaGeracao = {
    ...podarEscolha(refinar ? padrao : (estado.escolha ?? padrao), dados.idsDeRequisicoes, dados.idsDeMocks),
    destino: 'mocks',
  }
  const total = escolha.requestIds.length + escolha.mockIds.length
  // A rota sem requisição (ou a pessoa já escolheu outra): a lista aparece.
  const mostrarAlvos = !refinar && (rota?.achou === false || estado.escolha !== null)
  const pedido = estado.pedido
  const pedidoGrande = bytesDoTexto(pedido) > MAX_BYTES_DO_PEDIDO
  const gerando = estado.geracao.fase === 'gerando'
  const chave = chaveDaConversa(escolha)
  const destino = useMemo(() => destinoDoStatus(ia.status), [ia.status])
  const previa = usePrevia(
    contextoAberto && !gerando && pedido.trim() !== '' && !pedidoGrande && total > 0,
    collectionId,
    escolha,
    pedido,
    turnosDoProximoEnvio(estado, chave),
    idioma,
    destino,
    ia.relerPorMudanca,
  )
  const podeEnviar =
    !gerando && pedido.trim() !== '' && !pedidoGrande && total > 0 && configuracaoProntaParaGerar(ia.status, previa.previa)
  const mudarEscolha = (nova: EscolhaDaGeracao) => armazemDoChat.mudarEscolha(dono, nova)

  const enviar = (texto: string) => {
    ia.esquecerMudanca()
    enviarPeloArmazem(dono, texto, {
      collectionId,
      escolha,
      console: '',
      idioma,
      status: ia.status,
      onMudou: ia.relerPorMudanca,
      // Contra os mocks da coleção: o de resposta fixa que se converte é
      // atualizado, embora a resposta do modelo o traga como novo.
      mudancas: (r) => mudancasDosMocks(r, dados.mocks, converter),
    })
  }

  const [gravando, setGravando] = useState(false)
  const pendente = estado.pendente

  /**
   * "Criar mock" / "Atualizar mock": grava como o "Criar" do diálogo, e a aba
   * acompanha o gravado (`aposGeracao`): recarrega o mock reescrito, ou dá
   * lugar ao mock criado na rota dela — e o chat vai junto.
   */
  const aplicar = async (de: PendenteDoChat, plano: PlanoDeAplicacao) => {
    setGravando(true)
    const feito = await aplicarRascunho(api, {
      collectionId,
      plano,
      estado: de.resultado.state,
      incluirEstado: true,
      aplicados: new Set(),
      criados: new Map(),
    })
    setGravando(false)
    if (feito.erroNoEstado !== null) toast.error(g.erroAoGravarEstado, { description: feito.erroNoEstado || undefined })
    if (feito.falhas.length > 0) toast.error(g.falhasAoGravar(feito.falhas.length), { description: feito.falhas[0] })
    if (feito.gravadosAgora === 0) return
    // Sem aviso de sucesso: a resposta passa a dizer "aplicada", e o aviso
    // cobriria o campo do pedido e o botão de enviar por alguns segundos.
    armazemDoChat.aplicada(dono, de.entradaId)
    dados.reler()
    void ws.reloadMocks()
    void ws.reloadMockServer()
    void ws.aposGeracao(tab.id, aplicadoDe(feito))
  }

  const alvoTexto = refinar
    ? c.esteMock
    : rota?.procurando
      ? c.procurandoAlvo
      : total > 0
        ? c.alvos(total)
        : c.semAlvos
  const resumo = resumoDoContexto([alvoTexto, ...partesDasOpcoes(t, escolha, false)])
  const faltaAlvo = !pedidoGrande && pedido.trim() !== '' && total === 0 && !rota?.procurando
  const deAgente = colecao?.origin === 'mcp'
  const deOutra = !dados.ativa && !!colecao

  return (
    <PainelDoChat
      t={t}
      estado={estado}
      status={ia.status}
      erroDoStatus={ia.erro}
      configuracaoMudou={ia.mudou}
      cabecalho={
        // O nome do mock está logo acima, na mesma aba: a faixa só aparece
        // quando há o que dizer.
        converter || rota?.achou === false || deOutra || deAgente ? (
          <>
            {converter && <p className="text-muted-foreground text-xs">{c.convertendo}</p>}
            {rota?.achou === false && <p className="text-status-warn text-xs">{g.rotaSemRequisicao(rota.texto)}</p>}
            {deOutra && <AvisoDeOutraColecao texto={g.deOutraColecao(colecao.name)} />}
            {deAgente && <p className="text-status-warn text-xs">{g.naoConfiavel}</p>}
          </>
        ) : undefined
      }
      vazio={c.vazioMock}
      exemplo={c.exemploMock}
      resumoDoContexto={resumo}
      contextoAberto={contextoAberto}
      onContexto={setContextoAberto}
      contexto={
        <>
          {mostrarAlvos && (
            <Alvos
              t={t}
              escolha={escolha}
              onEscolha={mudarEscolha}
              requisicoes={requisicoes}
              mocks={[]}
              // A rota sem requisição já é dita no topo do chat, à vista com Contexto fechado.
              rota={null}
              soRequisicoes
            />
          )}
          <OpcoesDeContexto t={t} escolha={escolha} onEscolha={mudarEscolha} />
          <PreviaDoEnvio t={t} previa={previa} alvosBastam={total > 0} />
        </>
      }
      podeEnviar={podeEnviar}
      motivo={
        pedidoGrande
          ? g.pedidoGrande
          : faltaAlvo
            ? c.faltaAlvo
            : pedido.trim() && total === 0
              ? c.procurandoAlvo
              : null
      }
      faltaAlvo={faltaAlvo}
      pedidoInvalido={pedidoGrande}
      onPedido={(texto) => armazemDoChat.mudarPedido(dono, texto)}
      onEnviar={enviar}
      onCancelar={() => armazemDoChat.cancelar(dono)}
      onNovaConversa={() => armazemDoChat.novaConversa(dono)}
      onLimpar={() => void armazemDoChat.limpar(dono)}
      pendente={
        pendente && !pendente.resultado.service ? (
          <MockPendente
            key={pendente.entradaId}
            t={t}
            resultado={pendente.resultado}
            existentes={dados.mocks}
            seedAtual={dados.seed}
            converter={converter}
            local={pendente.local}
            gravando={gravando}
            desligado={gerando}
            onAplicar={(plano) => void aplicar(pendente, plano)}
            onDescartar={() => armazemDoChat.descartar(dono)}
          />
        ) : undefined
      }
      acoesDoErro={acoesDoErro(dono, estado, escolha, enviar)}
      campo={campo}
      onFocoDado={onFocoDado}
    />
  )
}

/**
 * Resposta pendente de um mock: código gerado (com diff quando reescreve um
 * existente), estado inicial proposto, notas, avisos e consumo. Grava os mocks
 * sem erro de sintaxe substituindo a rota e acrescenta chaves novas ao estado.
 */
export function MockPendente({
  t,
  resultado,
  existentes,
  seedAtual,
  converter,
  local,
  gravando,
  desligado,
  onAplicar,
  onDescartar,
}: {
  t: Textos
  resultado: MockGenerationResult
  existentes: Mock[]
  /** O estado inicial da coleção: aplicar acrescenta a ele as chaves que faltam. */
  seedAtual: string
  converter?: string
  local: boolean
  gravando: boolean
  /** Uma geração corre: os botões esperam. */
  desligado: boolean
  onAplicar: (plano: PlanoDeAplicacao) => void
  onDescartar: () => void
}) {
  const c = t.ia.chat
  const g = t.ia.geracao
  const { mocks, conflitos } = useMemo(() => {
    const conflitos = conflitosDoRascunho(resultado.mocks, existentes, converter)
    return { conflitos, mocks: comAsSubstituicoes(resultado.mocks, conflitos, new Map()) }
  }, [resultado.mocks, existentes, converter])
  const plano = planoDeAplicacao({ ...resultado, mocks }, marcadosPorPadrao(resultado), new Set(), existentes)
  const chavesNovas = useMemo(() => mesclarEstadoInicial(seedAtual, resultado.state).novas, [seedAtual, resultado.state])
  const novos = plano.criar.length
  const revistos = plano.atualizar.length
  const rotulo =
    novos + revistos === 1 ? (revistos === 1 ? c.atualizarMock : c.criarMock) : g.aplicar(novos, revistos)

  return (
    <>
      <ul className="flex flex-col gap-3" aria-label={g.rascunho}>
        {mocks.map((m) => {
          const nome = m.name || `${m.method} ${m.path}`
          const antes = m.replaces ? existentes.find((x) => x.id === m.replaces) : undefined
          const conflito = conflitos.get(m.target)
          // O código de antes só existe num mock com código; o de resposta
          // fixa convertido não tem com o que comparar.
          const codigoAntes = antes?.kind === 'code' ? (antes.code ?? '') : null
          return (
            <li key={m.target} className="flex flex-col gap-2">
              <div className="flex flex-wrap items-center gap-2 text-xs">
                <MethodBadge method={m.method} />
                <span className="min-w-0 font-mono break-all">{m.path}</span>
                <span className="min-w-0 flex-1 truncate font-medium">{nome}</span>
                <Badge variant={m.replaces ? 'outline' : 'secondary'}>{m.replaces ? g.revisto : g.novo}</Badge>
              </div>
              {conflito && !conflito.ocupado && (
                <p className="text-muted-foreground text-xs">
                  {c.recebeOCodigo(conflito.substituido.name || `${m.method} ${m.path}`)}{' '}
                  {conflito.substituido.enabled ? g.substituirDica : g.substituirDesligado}
                </p>
              )}
              {m.error && (
                <div className="border-destructive/40 bg-destructive/5 rounded-md border px-2.5 py-1.5 text-xs">
                  <p className="text-destructive font-medium">
                    {g.erroDeSintaxe}
                    {m.error.line > 0 && ` — ${g.naPosicao(m.error.line, Math.max(1, m.error.column))}`}
                  </p>
                  <p className="font-mono text-[11px] whitespace-pre-wrap">{m.error.message}</p>
                </div>
              )}
              {codigoAntes !== null && codigoAntes !== m.code ? (
                <ArquivoEscolhido
                  t={t}
                  arquivo={{ path: nome, marca: 'alterado', antes: codigoAntes, depois: m.code }}
                  linguagem="javascript"
                  rotulo={g.codigoDe(nome)}
                />
              ) : (
                <div aria-label={g.codigoDe(nome)} role="group">
                  <CodeBlock code={m.code} language="javascript" className="max-h-72" />
                </div>
              )}
            </li>
          )
        })}
      </ul>

      {resultado.state.trim() && (
        <details className="rounded-md border text-xs">
          <summary className="cursor-pointer px-2.5 py-1.5 font-medium">{g.estadoInicial}</summary>
          <pre className="bg-muted/40 max-h-48 overflow-auto border-t px-2.5 py-1.5 font-mono text-[11px] whitespace-pre-wrap">
            {estadoFormatado(resultado.state)}
          </pre>
        </details>
      )}
      {chavesNovas.length > 0 && (
        <p className="text-muted-foreground text-xs">{c.estadoEntra(formatarLista(chavesNovas))}</p>
      )}

      {resultado.notes.trim() && <p className="text-xs whitespace-pre-wrap">{resultado.notes}</p>}
      {resultado.warnings.length > 0 && <Avisos t={t} avisos={resultado.warnings} />}
      <Consumo t={t} resultado={resultado} local={local} />

      {/* À vista mesmo com o código comprido: gruda no pé da conversa enquanto a
          resposta passa por ele. */}
      <div className="bg-background sticky bottom-0 flex flex-wrap items-center justify-end gap-2 border-t py-2">
        <Button variant="ghost" size="sm" className="mr-auto" onClick={onDescartar} disabled={gravando || desligado}>
          <Trash2 /> {g.descartar}
        </Button>
        <Button size="sm" onClick={() => onAplicar(plano)} disabled={gravando || desligado || novos + revistos === 0}>
          {gravando ? <Loader2 className="animate-spin" /> : <Server />}
          {gravando ? g.gravando : rotulo}
        </Button>
      </div>
    </>
  )
}
