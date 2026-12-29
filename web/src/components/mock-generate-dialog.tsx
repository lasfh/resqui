import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useReducer,
  useRef,
  useState,
  type Dispatch,
  type ReactNode,
  type SetStateAction,
} from 'react'
import {
  AlertTriangle,
  Bot,
  FlaskConical,
  FolderOpen,
  Globe,
  Loader2,
  RefreshCw,
  Server,
  Settings2,
  Sparkles,
  Trash2,
  XCircle,
} from 'lucide-react'
import { toast } from 'sonner'
import { armazemDoChat } from '@/hooks/use-chat-de-ia'
import {
  entradasDaConversa,
  mudancasDoServico,
  novoIdDeEntrada,
  partesDasOpcoes,
  resumoDoContexto,
  type MudancaDaEntrada,
} from '@/lib/chat-de-ia'
import { idDaAbaDeMock, idDaAbaDeServico } from '@/lib/tabs'
import { CodeBlock } from '@/components/code-block'
import { MethodBadge } from '@/components/method-badge'
import { MockTryPanel } from '@/components/mock-try-panel'
import {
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
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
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
import {
  formatarBytes,
  formatarLista,
  formatarNumero,
  useIdioma,
  useTextos,
  type Textos,
} from '@/i18n'
import { pedirConfiguracoes } from '@/lib/abrir-configuracoes'
import { api } from '@/lib/api'
import { apiIA } from '@/lib/api-ia'
import { comoFrase } from '@/lib/format'
import { NOMES_DOS_PROVEDORES, textoDoEndpointDeTeste } from '@/lib/ia-config'
import {
  DECISAO_PADRAO,
  ESTADO_INICIAL_DA_GERACAO,
  alternarAlvo,
  alternarTodos,
  alvosSumidos,
  avisosDaPrevia,
  comAsSubstituicoes,
  comOsCriados,
  configuracaoProntaParaGerar,
  conflitosDoRascunho,
  decisaoDoConflito,
  decorrido,
  destinoDoStatus,
  escolhaInicial,
  esperaLonga,
  estadoDoSelecionarTodos,
  memoriaDoRascunho,
  pedidoDeGeracao,
  planoDeAplicacao,
  podarEscolha,
  podeMarcarMaisVisiveis,
  rascunhoPendente,
  reduzirGeracao,
  saidaDoErro,
  totalDeAlvos,
  type AlvoInicial,
  type Aplicado,
  type ConflitoDeRota,
  type DecisaoDoConflito,
  type DestinoDaGeracao,
  type EscolhaDaGeracao,
  type EstadoDaGeracao,
  type EstadoDoSelecionarTodos,
  type MemoriaDoRascunho,
} from '@/lib/geracao'
import { aplicadoDe, aplicarRascunho, criarControleDaGeracao } from '@/lib/geracao-acoes'
import {
  alvosGravados,
  escolhaDoServico,
  estadoPedeCorrecao,
  marcadasAoAbrirOServico,
  tetoFechaODestinoServico,
  textoDoConsole,
} from '@/lib/geracao-servico'
import {
  MAX_ALVOS_DA_GERACAO,
  MAX_BYTES_DO_PEDIDO,
  MAX_LINHAS_DO_CONSOLE_DA_GERACAO,
  ehLocal,
  provedorDe,
  type AIStatus,
  type GeneratedMock,
  type MockGenerationPreview,
  type MockGenerationResult,
} from '@/lib/ia-types'
import { ocupadosDe } from '@/lib/servicos'
import {
  MAX_SERVICES_PER_COLLECTION,
  type ServicePreset,
  type ServicePresetId,
} from '@/lib/servicos-types'
import { bytesDoTexto, estadoFormatado, mesclarEstadoInicial } from '@/lib/mock-codigo'
import { requisicoesDaArvore, type RequisicaoDisponivel } from '@/lib/tree'
import { mockComCodigo, type Mock } from '@/lib/types'
import { cn } from '@/lib/utils'

// Os hooks da coleção, dos serviços, da rota e da prévia moram à parte
// (hooks/use-geracao.ts): o chat da aba IA também os usa, e um arquivo de
// componentes que exporta hooks atrapalha a recarga rápida do Vite.

/**
 * Diálogo "Gerar mocks com IA": configura provedor, pedido, alvos e prévia do
 * contexto; permite revisar, testar e ajustar o rascunho antes de gravar.
 * Nada sai antes de Gerar e nada é gravado antes de Criar; o servidor confere
 * provedor/modelo enviados, e todo texto do modelo é renderizado como texto.
 * Fica vinculado ao `collectionId` em que foi aberto.
 */
export function MockGenerateDialog({
  open,
  onOpenChange,
  collectionId,
  inicial,
  onAplicado,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  collectionId: string
  /** O que já vem marcado: a requisição de onde se veio, o mock a rever, uma rota. */
  inicial: AlvoInicial
  /** Depois de gravar: quem abriu relê os mocks e o servidor mock. */
  onAplicado: (aplicado: Aplicado) => void
}) {
  const ws = useWorkspace()
  const t = useTextos()
  const idioma = useIdioma()
  const g = t.ia.geracao
  const s = t.ia.servico
  // As linguagens do destino serviço: as mesmas predefinições dos cartões.
  const { predefinicoes } = usePredefinicoes()

  // O provedor, a credencial e o modelo em uso: sem credencial ou sem modelo, o
  // diálogo explica e leva a Configurações › IA em vez de deixar clicar em
  // Gerar à toa.
  const {
    status: statusIA,
    erro: erroDoStatus,
    mudou: configuracaoMudou,
    relerPorMudanca: relerConfiguracao,
    esquecerMudanca,
  } = useStatusDaIA(t, open)
  // Se a geração que trouxe o rascunho foi num provedor local: o consumo diz
  // "sem custo por token" no lugar do cache. É do envio, não da configuração
  // de agora, que outra aba pode ter trocado.
  const [geracaoLocal, setGeracaoLocal] = useState(false)
  const [escolha, setEscolha] = useState<EscolhaDaGeracao>(() =>
    inicial.servico
      ? escolhaDoServico(marcadasAoAbrirOServico(inicial), inicial.servico)
      : escolhaInicial({ requestIds: inicial.requestIds, mockIds: inicial.mockIds }),
  )
  // Aberto (ou de volta) para rever um serviço: as requisições da última
  // geração gravada nele (`aiTargets`) se marcam quando a lista de serviços e
  // a árvore chegarem — uma vez, e só se a pessoa ainda não mexeu nos alvos.
  const [marcarGravados, setMarcarGravados] = useState(!!inicial.servico?.serviceId)
  // O "Corrigir com IA" da aba já traz o pedido escrito; a pessoa pode mudá-lo.
  const [pedido, setPedido] = useState(() => (inicial.servico?.erro ? s.pedidoCorrigir : ''))
  // A pessoa mexeu na opção do console: o estado failed/exited não a liga mais sozinho.
  const [consoleTocado, setConsoleTocado] = useState(!!inicial.servico?.erro)
  // O rascunho de serviço já gravado (criado ou atualizado), e de qual resultado.
  const [servicoGravado, setServicoGravado] = useState<{ de: MockGenerationResult; feito: GravadoDoRascunho } | null>(
    null,
  )
  const [estado, despachar] = useReducer(reduzirGeracao, ESTADO_INICIAL_DA_GERACAO)
  const [agora, setAgora] = useState(() => Date.now())
  // O laço da geração mora fora do React (lib/geracao-acoes): uma de cada vez,
  // e cancelável ao fechar. `despachar` do useReducer é estável.
  const [controle] = useState(() => criarControleDaGeracao(apiIA.generate, despachar))
  // Fechar com mock do rascunho ainda não criado pede confirmação; o que fazer
  // depois de fechar (ir a Configurações › IA) espera a resposta.
  const [confirmarFechar, setConfirmarFechar] = useState<{ depois?: () => void } | null>(null)

  // O que já se marcou e gravou no rascunho, e os mocks que a conversa criou.
  // Mora aqui, e não no rascunho desenhado, que some ao ir para "Ajustar".
  // Um rascunho novo recomeça as marcações; os criados ficam até descartar.
  const [memoria, setMemoria] = useState<MemoriaDoRascunho>(() => memoriaDoRascunho(null))
  if (memoria.de !== estado.resultado) {
    setMemoria(memoriaDoRascunho(estado.resultado, estado.resultado ? memoria.criados : new Map()))
  }

  const dados = useColecaoDoDialogo(collectionId)
  const colecao = ws.collections.find((c) => c.id === collectionId)
  const requisicoes = useMemo(() => requisicoesDaArvore(dados.tree), [dados.tree])
  const mocksComCodigo = useMemo(() => dados.mocks.filter((m) => mockComCodigo(m)), [dados.mocks])

  const travado = estado.turnos.length > 0
  // Fora da conversa, a escolha perde o alvo que sumiu (requisição apagada,
  // arquivo sincronizado relido, mock removido): ele não conta, não vai na
  // prévia nem na geração. Ajustado no desenho, para nunca ir um id velho.
  if (!travado) {
    const podada = podarEscolha(escolha, dados.idsDeRequisicoes, dados.idsDeMocks)
    if (podada !== escolha) setEscolha(podada)
  }
  const sumidos = travado ? alvosSumidos(escolha, dados.idsDeRequisicoes, dados.idsDeMocks) : 0

  const servicosDoDialogo = useServicosDoDialogo(collectionId, ws.servicosDisponiveis)
  const destinoServico = escolha.destino === 'servico'
  // A marcação dos alvos gravados, ajustada no desenho como a poda. Uma
  // geração já começada desiste dela: os alvos daquela geração são os que vão
  // gravados no serviço, e não podem mudar debaixo dela.
  if (marcarGravados && (travado || estado.fase !== 'pedindo' || !destinoServico || !escolha.serviceId)) {
    setMarcarGravados(false)
  } else if (marcarGravados && servicosDoDialogo.lista && dados.idsDeRequisicoes) {
    setMarcarGravados(false)
    const gravado = servicosDoDialogo.lista.find((x) => x.service.id === escolha.serviceId)?.service
    const marcar = alvosGravados(gravado?.aiTargets, requisicoes.map((r) => r.id))
    setEscolha((atual) => ({ ...atual, requestIds: marcar }))
  }
  const servicoRevisto = destinoServico && escolha.serviceId ? escolha.serviceId : null
  const revistoNaLista = servicoRevisto
    ? (servicosDoDialogo.lista?.find((x) => x.service.id === servicoRevisto) ?? null)
    : null
  // A mesma ligação SSE da aba do serviço (dividida): o estado e as linhas do console.
  const vivo = useServicoAoVivo(servicoRevisto)
  const statusDoRevisto = vivo.console.status ?? revistoNaLista?.status ?? null
  const ocupados = useMemo(
    () => (servicosDoDialogo.lista ? ocupadosDe(servicosDoDialogo.lista.map((x) => x.service)) : null),
    [servicosDoDialogo.lista],
  )
  // Por que o destino serviço não está à mão: sem gerente de serviços, ou o
  // teto da coleção num serviço novo (rever um que já existe continua valendo).
  // O diálogo aberto para rever um serviço nunca esbarra no teto: no destino
  // mocks a escolha não guarda o serviço, mas a volta ao destino serviço o
  // retoma (trocarDestino).
  const motivoSemServico = !ws.servicosDisponiveis
    ? s.semGerente
    : tetoFechaODestinoServico(
          escolha.serviceId,
          inicial.servico?.serviceId,
          servicosDoDialogo.lista?.length ?? 0,
          MAX_SERVICES_PER_COLLECTION,
        )
      ? s.teto(MAX_SERVICES_PER_COLLECTION)
      : null
  const bloqueioDoServico = destinoServico ? motivoSemServico : null

  // O serviço falhou: a opção do console se liga sozinha, até a pessoa mexer nela.
  if (servicoRevisto && !consoleTocado && !escolha.incluirConsole && estadoPedeCorrecao(statusDoRevisto?.state)) {
    setConsoleTocado(true)
    setEscolha((atual) => ({ ...atual, incluirConsole: true }))
  }

  // O console que vai no pedido é uma foto, tirada quando a opção liga e a
  // cada volta ao pedido depois de um rascunho: a prévia mostra exatamente o
  // que vai, sem se refazer a cada linha nova do servidor. Enquanto o console
  // ainda está vazio (a ligação acabou de abrir), a foto espera a primeira linha.
  const consoleLigado = !!servicoRevisto && escolha.incluirConsole
  const linhasDoConsole = vivo.console.linhas
  // Ajustada no desenho, como a poda da escolha: um rascunho que chega
  // descarta a foto, e a volta ao pedido tira outra. Gerando ou na falha,
  // fica a que foi (o "Tentar de novo" manda a mesma).
  const [fotoDoConsole, setFotoDoConsole] = useState('')
  const fotoDevida =
    !consoleLigado || estado.fase === 'pronta'
      ? ''
      : estado.fase === 'pedindo'
        ? fotoDoConsole || textoDoConsole(linhasDoConsole)
        : fotoDoConsole
  if (fotoDevida !== fotoDoConsole) setFotoDoConsole(fotoDevida)
  const linhasNaFoto = consoleLigado
    ? fotoDoConsole
      ? fotoDoConsole.split('\n').length
      : 0
    : Math.min(linhasDoConsole.length, MAX_LINHAS_DO_CONSOLE_DA_GERACAO)

  const trocarDestino = (destino: DestinoDaGeracao) => {
    if (destino === escolha.destino) return
    const opcoes = {
      includeExampleBodies: escolha.includeExampleBodies,
      includeRequestBodies: escolha.includeRequestBodies,
      includeLastResponses: escolha.includeLastResponses,
    }
    if (destino === 'servico') {
      // De volta ao destino serviço, o serviço que o diálogo abriu para rever
      // continua sendo o revisto (a opção do console recomeça desligada).
      // Num serviço novo vêm as requisições do diálogo; numa revisão, as da
      // última geração gravada, marcadas pelo desenho assim que as listas
      // estiverem à mão.
      const revisto = inicial.servico ? { serviceId: inicial.servico.serviceId, preset: inicial.servico.preset } : {}
      setEscolha(escolhaDoServico(marcadasAoAbrirOServico(inicial), revisto, opcoes))
      setMarcarGravados(!!revisto.serviceId)
    } else {
      setMarcarGravados(false)
      setEscolha(escolhaInicial({ ...opcoes, requestIds: inicial.requestIds, mockIds: inicial.mockIds }))
    }
  }

  // A pessoa mexeu nos alvos: os gravados no serviço, se ainda não chegaram,
  // não chegam mais por cima da escolha dela.
  const escolherAlvos = (nova: EscolhaDaGeracao) => {
    setMarcarGravados(false)
    setEscolha(nova)
  }

  const mudarConsole = (ligado: boolean) => {
    setConsoleTocado(true)
    setEscolha((atual) => ({ ...atual, incluirConsole: ligado }))
  }

  /** "Corrigir com IA": volta ao pedido com a correção escrita e o console ligado. */
  const corrigirComOErro = () => {
    mudarConsole(true)
    setFotoDoConsole('')
    setPedido(s.pedidoCorrigirComErro)
    despachar({ tipo: 'ajustar' })
  }

  /** O que a conversa deste diálogo vira no histórico do chat de quem ela gravou. */
  const historicoDaConversa = (de: MockGenerationResult, mudancas: MudancaDaEntrada[]) =>
    entradasDaConversa(
      {
        turnos: estado.turnos,
        pedido: estado.pedido,
        resultado: de,
        alvos: escolha.requestIds.length + escolha.mockIds.length,
        // O provedor em uso, lido aqui: `destino` é declarado mais abaixo.
        provider: destinoDoStatus(statusIA)?.provider,
      },
      mudancas,
      { em: new Date(), novoId: novoIdDeEntrada },
    )

  /**
   * Depois de "Criar serviço" ou "Atualizar serviço": o diálogo fecha, e o
   * que vem depois (ajustar, corrigir com o erro) é no chat da aba do
   * serviço, que abre na aba IA já com o pedido e a resposta desta conversa
   * no histórico. A lista, o ponto da barra lateral e a aba aberta acompanham.
   */
  const aposGravarServico = (de: MockGenerationResult, feito: GravadoDoRascunho) => {
    setServicoGravado({ de, feito })
    injetarStatus(feito.servico.id, feito.status)
    ws.atualizarStatusDoServico(feito.status)
    if (feito.tipo === 'atualizado') ws.servicoGravadoFora(feito.servico)
    void ws.reloadServicos()
    const aba = idDaAbaDeServico(feito.servico.id)
    if (de.service) {
      // Criado, todo arquivo é novo; atualizado, sem o serviço de antes à
      // mão, cada arquivo escrito conta como alterado.
      const gerado = feito.tipo === 'criado' ? { ...de.service, serviceId: '' } : de.service
      armazemDoChat.registrar(aba, historicoDaConversa(de, mudancasDoServico(null, gerado)))
    }
    void ws.openService(feito.servico.id).then(() => ws.setServiceTab(aba, { painel: 'ia' }))
    onAplicado({ atualizados: [], criados: [], servico: { id: feito.servico.id, criado: feito.tipo === 'criado' } })
    fechar(false)
  }

  // Os mocks cuja conversa já foi para o histórico do chat deles: um "Criar"
  // repetido depois de uma falha traz de novo os que já tinham sido gravados.
  const mocksNoHistorico = useRef(new Set<string>())

  /** O pedido e a resposta desta conversa vão para o histórico do chat de cada mock gravado. */
  const registrarMocksNoChat = (de: MockGenerationResult, aplicado: Aplicado) => {
    const gravados = [
      ...aplicado.criados.map((m) => ({ id: m.id, rota: `${m.method} ${m.path}`, kind: 'new' as const })),
      ...aplicado.atualizados.map((id) => {
        const m = dados.mocks.find((x) => x.id === id)
        return { id, rota: m ? `${m.method} ${m.path}` : '', kind: 'changed' as const }
      }),
    ]
    for (const m of gravados) {
      if (mocksNoHistorico.current.has(m.id)) continue
      mocksNoHistorico.current.add(m.id)
      armazemDoChat.registrar(
        idDaAbaDeMock(m.id),
        historicoDaConversa(de, m.rota ? [{ path: m.rota, kind: m.kind }] : []),
      )
    }
  }

  // Fechar o diálogo, ou sair dele, no meio de uma geração a cancela: a
  // conexão fecha, e é isso que para a geração no servidor.
  useEffect(() => () => controle.cancelar(), [controle])

  // O relógio da etapa só anda enquanto o fluxo está aberto.
  useEffect(() => {
    if (estado.fase !== 'gerando') return
    const relogio = setInterval(() => setAgora(Date.now()), 500)
    return () => clearInterval(relogio)
  }, [estado.fase])

  const marcarRequisicao = useCallback(
    (id: string) => setEscolha((atual) => alternarAlvo(atual, 'requestIds', id, true)),
    [],
  )
  const rota = useRotaInicial(inicial.rota, requisicoes, marcarRequisicao)

  const total = totalDeAlvos(escolha)
  // Numa revisão de serviço os alvos são os arquivos atuais: nenhuma
  // requisição precisa estar marcada.
  const alvosBastam = total > 0 || servicoRevisto !== null
  const pedidoGrande = bytesDoTexto(pedido) > MAX_BYTES_DO_PEDIDO
  // O provedor e o modelo que a tela mostra: vão no corpo, e o servidor
  // confere que ainda são os da configuração.
  const destino = useMemo(() => destinoDoStatus(statusIA), [statusIA])

  const previa = usePrevia(
    open && estado.fase === 'pedindo' && pedido.trim() !== '' && !pedidoGrande && alvosBastam && !bloqueioDoServico,
    collectionId,
    escolha,
    pedido,
    estado.turnos,
    idioma,
    destino,
    relerConfiguracao,
    fotoDoConsole,
  )

  // Credencial (a de um local sem token vale), modelo escolhido e um pedido
  // que caiba na janela do modelo, além do que a pessoa escreveu e marcou.
  const podeGerar =
    estado.fase === 'pedindo' &&
    pedido.trim() !== '' &&
    !pedidoGrande &&
    alvosBastam &&
    !bloqueioDoServico &&
    configuracaoProntaParaGerar(statusIA, previa.previa)

  const gerar = async (texto: string) => {
    setAgora(Date.now())
    esquecerMudanca()
    setGeracaoLocal(ehLocal(statusIA))
    const fim = await controle.gerar(
      collectionId,
      pedidoDeGeracao(escolha, texto, estado.turnos, idioma, destino, fotoDoConsole),
    )
    if (fim?.tipo === 'resultado') setPedido('')
    else if (fim?.tipo === 'cancelada') toast(g.cancelada)
    else if (fim?.tipo === 'erro' && fim.kind === 'changed') {
      // O destino que a pessoa viu não é mais o da configuração: nada foi
      // enviado. Volta ao pedido, com o texto, relê o destino e avisa — ela
      // confere e clica em Gerar de novo.
      setPedido(texto)
      despachar({ tipo: 'ajustar' })
      relerConfiguracao()
    }
  }

  const cancelar = () => controle.cancelar()

  const fechar = (aberto: boolean) => {
    if (!aberto) cancelar()
    onOpenChange(aberto)
  }

  /**
   * Fechar pelo X, pelo Esc, por fora ou por Cancelar. Com mock do rascunho
   * ainda não criado, pergunta antes: o rascunho e a conversa se perdem.
   * Durante a geração fecha direto, cancelando-a, como sempre fez.
   */
  // O rascunho de serviço está pendente até ser gravado; o de mocks, até
  // cada mock ser criado.
  const pendente = estado.resultado?.service
    ? servicoGravado?.de !== estado.resultado
    : rascunhoPendente(estado.resultado, memoria.aplicados)

  const pedirParaFechar = (depois?: () => void) => {
    if (estado.fase !== 'gerando' && pendente) {
      setConfirmarFechar({ depois })
      return
    }
    fechar(false)
    depois?.()
  }

  const abrirAbaIA = () => pedirParaFechar(() => pedirConfiguracoes('ai'))

  return (
    <Dialog open={open} onOpenChange={(aberto) => (aberto ? onOpenChange(true) : pedirParaFechar())}>
      <DialogContent className="flex max-h-[90vh] flex-col sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Sparkles className="size-4" aria-hidden /> {g.titulo}
          </DialogTitle>
          <DialogDescription>{destinoServico ? s.descricao : g.descricao}</DialogDescription>
        </DialogHeader>

        {/* Quem não vê a tela ouve a etapa e a chegada do rascunho. A região
            existe desde a abertura: uma que nasce com o texto nem sempre é lida.
            O relógio fica fora dela, senão seria lido a cada segundo. */}
        <p role="status" aria-live="polite" className="sr-only">
          {estado.fase === 'gerando'
            ? g.etapas[estado.etapa]
            : estado.fase === 'pronta' && estado.resultado
              ? estado.resultado.service
                ? s.rascunhoPronto(estado.resultado.service.files.length)
                : g.rascunhoPronto(estado.resultado.mocks.length)
              : ''}
        </p>

        {!dados.ativa && colecao && <AvisoDeOutraColecao texto={g.deOutraColecao(colecao.name)} />}

        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto pt-1 pr-1">
          {estado.fase === 'pedindo' && (
            <>
              <ModeloEmUso
                t={t}
                status={statusIA}
                erro={erroDoStatus}
                onAbrirAbaIA={abrirAbaIA}
              />

              {configuracaoMudou && (
                <p
                  role="alert"
                  className="border-status-warn/40 bg-status-warn/10 flex items-start gap-1.5 rounded-md border px-2.5 py-2 text-xs"
                >
                  <AlertTriangle className="text-status-warn mt-px size-3.5 shrink-0" aria-hidden />
                  <span>{g.configuracaoMudou}</span>
                </p>
              )}

              {colecao?.origin === 'mcp' && (
                <p
                  role="note"
                  className="border-status-warn/40 bg-status-warn/10 flex items-start gap-1.5 rounded-md border px-2.5 py-2 text-xs"
                >
                  <Bot className="text-status-warn mt-px size-3.5 shrink-0" aria-hidden />
                  <span>{g.naoConfiavel}</span>
                </p>
              )}

              {/* No ajuste, o que gerar, a linguagem, os alvos e o contexto são
                  os da conversa: em vez dos controles desligados, uma linha
                  embaixo do campo diz como trocá-los (EscolhaFixa). */}
              {!travado && (
                <SeletorDeDestino
                  t={t}
                  destino={escolha.destino}
                  onDestino={trocarDestino}
                  motivoSemServico={motivoSemServico}
                />
              )}

              {destinoServico &&
                (servicoRevisto ? (
                  <div className="flex flex-col gap-2">
                    <p className="text-sm">
                      {revistoNaLista
                        ? s.revendo(
                            revistoNaLista.service.name,
                            nomeDaLinguagem(predefinicoes, revistoNaLista.service.preset),
                          )
                        : s.lendoServico}
                    </p>
                    <EstadoDoServicoGerado
                      t={t}
                      serviceId={servicoRevisto}
                      collectionId={collectionId}
                      onCorrigir={corrigirComOErro}
                    />
                  </div>
                ) : (
                  !travado && (
                    <SeletorDeLinguagem
                      t={t}
                      predefinicoes={predefinicoes}
                      preset={escolha.preset}
                      onPreset={(preset) => setEscolha((atual) => ({ ...atual, preset }))}
                    />
                  )
                ))}

              {travado && <Conversa t={t} estado={estado} />}

              <div className="grid gap-2">
                <Label htmlFor="ia-pedido">{travado ? g.ajustar : g.pedido}</Label>
                <Textarea
                  id="ia-pedido"
                  value={pedido}
                  onChange={(e) => setPedido(e.target.value)}
                  placeholder={travado ? g.ajustarPlaceholder : destinoServico ? s.pedidoPlaceholder : g.pedidoPlaceholder}
                  rows={3}
                  aria-invalid={pedidoGrande || undefined}
                  aria-describedby={pedidoGrande ? 'ia-pedido-erro' : undefined}
                  className="resize-y text-sm"
                />
                {pedidoGrande && (
                  <p id="ia-pedido-erro" className="text-destructive text-xs">
                    {g.pedidoGrande}
                  </p>
                )}
              </div>

              {travado ? (
                <EscolhaFixa
                  t={t}
                  total={total}
                  sumidos={sumidos}
                  // Só num serviço novo: num salvo, a linha "Ajustando …" já a diz,
                  // e ela não se troca. Com Automática, a que o modelo escolheu.
                  linguagem={
                    destinoServico && !servicoRevisto
                      ? nomeDaLinguagem(predefinicoes, escolha.preset || estado.resultado?.service?.preset)
                      : undefined
                  }
                />
              ) : (
                <>
                  <Alvos
                    t={t}
                    escolha={escolha}
                    onEscolha={escolherAlvos}
                    requisicoes={requisicoes}
                    mocks={mocksComCodigo}
                    rota={rota}
                    servico={destinoServico}
                  />
                  <ContextoRecolhido t={t} escolha={escolha} onEscolha={setEscolha} />
                </>
              )}

              {/* Fora do conjunto travado pela conversa: corrigir com o erro é
                  justamente o que se faz no meio dela. Só há console num
                  serviço salvo, então a opção só existe na revisão. */}
              {servicoRevisto && (
                <OpcaoDeContexto
                  id="ia-console"
                  marcado={escolha.incluirConsole}
                  onChange={mudarConsole}
                  rotulo={s.incluirConsole(linhasNaFoto)}
                  dica={s.incluirConsoleDica}
                />
              )}

              <PreviaDoEnvio t={t} previa={previa} alvosBastam={alvosBastam} />
            </>
          )}

          {estado.fase === 'gerando' && <Progresso t={t} estado={estado} agora={agora} local={geracaoLocal} />}

          {estado.fase === 'falhou' && estado.erro && (
            <div
              role="alert"
              className="border-destructive/40 bg-destructive/5 flex flex-col gap-2 rounded-lg border p-3 text-sm"
            >
              <p className="text-destructive flex items-center gap-1.5 font-semibold">
                <AlertTriangle className="size-4 shrink-0" aria-hidden /> {g.falhou}
              </p>
              <p className="whitespace-pre-wrap">{comoFrase(estado.erro.mensagem)}</p>
              {estado.erro.kind === 'context' && (
                <p className="text-xs">{travado ? g.contextoNaoCabeNaConversa : g.contextoNaoCabe}</p>
              )}
              <div className="flex flex-wrap gap-2">
                {estado.erro.kind === 'context' && !travado && escolha.includeExampleBodies && (
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      // O conserto mais comum, num clique: o pedido volta, sem os
                      // corpos dos exemplos — e, com eles, os das últimas
                      // respostas recebidas, que seguem a mesma opção —, e a
                      // prévia mostra o que vai.
                      setEscolha({ ...escolha, includeExampleBodies: false })
                      setPedido(estado.pedido)
                      despachar({ tipo: 'ajustar' })
                    }}
                  >
                    {g.tirarCorposDosExemplos}
                  </Button>
                )}
                {saidaDoErro(estado.erro.kind) === 'configurar' && (
                  <Button size="sm" variant="outline" onClick={abrirAbaIA}>
                    <Settings2 /> {g.abrirAbaIA}
                  </Button>
                )}
                {saidaDoErro(estado.erro.kind) === 'tentarDeNovo' && (
                  <Button size="sm" variant="outline" onClick={() => void gerar(estado.pedido)}>
                    <RefreshCw /> {t.comum.acoes.tentarDeNovo}
                  </Button>
                )}
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    setPedido(estado.pedido)
                    despachar({ tipo: 'ajustar' })
                  }}
                >
                  {g.ajustarPedido}
                </Button>
                {estado.resultado && (
                  <Button size="sm" variant="ghost" onClick={() => despachar({ tipo: 'voltar' })}>
                    {g.voltarAoRascunho}
                  </Button>
                )}
              </div>
            </div>
          )}

          {estado.fase === 'pronta' && estado.resultado?.service && (
            <RascunhoDoServico
              t={t}
              collectionId={collectionId}
              resultado={estado.resultado}
              gerado={estado.resultado.service}
              predefinicoes={predefinicoes}
              ocupados={ocupados}
              alvos={escolha.requestIds}
              local={geracaoLocal}
              gravado={servicoGravado?.de === estado.resultado ? servicoGravado.feito : null}
              onGravado={(feito) => estado.resultado && aposGravarServico(estado.resultado, feito)}
              onAjustar={() => despachar({ tipo: 'ajustar' })}
              onDescartar={() => {
                despachar({ tipo: 'descartar' })
                setPedido('')
              }}
              onCorrigir={corrigirComOErro}
            />
          )}

          {estado.fase === 'pronta' && estado.resultado && !estado.resultado.service && (
            <Rascunho
              t={t}
              collectionId={collectionId}
              resultado={estado.resultado}
              seedAtual={dados.seed}
              mocksExistentes={dados.mocks}
              converter={inicial.converter}
              local={geracaoLocal}
              memoria={memoria}
              onMemoria={setMemoria}
              onAjustar={() => despachar({ tipo: 'ajustar' })}
              onDescartar={() => {
                despachar({ tipo: 'descartar' })
                setPedido('')
              }}
              onAplicado={(tudo, aplicado) => {
                if (estado.resultado) registrarMocksNoChat(estado.resultado, aplicado)
                dados.reler()
                onAplicado(aplicado)
                if (tudo) fechar(false)
              }}
            />
          )}
        </div>

        {estado.fase === 'pedindo' && (
          <div className="flex items-center justify-end gap-2 border-t pt-3">
            {travado && (
              <Button
                variant="ghost"
                className="mr-auto"
                onClick={() => {
                  despachar({ tipo: 'descartar' })
                  setPedido('')
                }}
              >
                <Trash2 /> {g.descartar}
              </Button>
            )}
            {/* Com rascunho, sair daqui é voltar a ele: um "Cancelar" ao lado
                pareceria cancelar o ajuste, e fecharia o diálogo. */}
            {estado.resultado ? (
              <Button variant="outline" onClick={() => despachar({ tipo: 'voltar' })}>
                {g.voltarAoRascunho}
              </Button>
            ) : (
              <Button variant="outline" onClick={() => pedirParaFechar()}>
                {t.comum.acoes.cancelar}
              </Button>
            )}
            <Button onClick={() => void gerar(pedido.trim())} disabled={!podeGerar}>
              <Sparkles /> {g.gerar}
            </Button>
          </div>
        )}
        {estado.fase === 'gerando' && (
          <div className="flex items-center justify-end gap-2 border-t pt-3">
            <Button variant="outline" onClick={cancelar}>
              {t.comum.acoes.cancelar}
            </Button>
          </div>
        )}
        {estado.fase === 'falhou' && (
          <div className="flex items-center justify-end gap-2 border-t pt-3">
            <Button variant="outline" onClick={() => pedirParaFechar()}>
              {t.comum.acoes.fechar}
            </Button>
          </div>
        )}

        {/* Dentro do conteúdo, como as outras confirmações: o Esc e o clique
            fora fecham só ela, e o diálogo continua aberto atrás. */}
        <AlertDialog open={confirmarFechar !== null} onOpenChange={(aberto) => !aberto && setConfirmarFechar(null)}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>{estado.resultado?.service ? s.fecharTitulo : g.fecharTitulo}</AlertDialogTitle>
              <AlertDialogDescription>{g.fecharDescricao}</AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{g.continuarNoRascunho}</AlertDialogCancel>
              <AlertDialogAction
                className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
                onClick={() => {
                  const depois = confirmarFechar?.depois
                  setConfirmarFechar(null)
                  fechar(false)
                  depois?.()
                }}
              >
                {g.fecharEDescartar}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </DialogContent>
    </Dialog>
  )
}

/** A faixa que diz de que coleção é o diálogo, quando ela não é mais a aberta. */
export function AvisoDeOutraColecao({ texto }: { texto: string }) {
  return (
    <p
      role="note"
      className="border-status-warn/40 bg-status-warn/10 flex items-start gap-1.5 rounded-md border px-2.5 py-2 text-xs"
    >
      <FolderOpen className="text-status-warn mt-px size-3.5 shrink-0" aria-hidden />
      <span>{texto}</span>
    </p>
  )
}

/** O nome da linguagem de um serviço: o da predefinição, ou o id enquanto elas não chegam. */
function nomeDaLinguagem(predefinicoes: ServicePreset[] | null, preset: string | undefined): string {
  return predefinicoes?.find((p) => p.id === preset)?.name ?? preset ?? ''
}

/**
 * O destino da geração: mocks com código ou um serviço em contêiner. O
 * segundo fica desligado, com o motivo, sem gerente de serviços ou no teto
 * da coleção. Numa conversa ele não aparece: ver EscolhaFixa.
 */
function SeletorDeDestino({
  t,
  destino,
  onDestino,
  motivoSemServico,
}: {
  t: Textos
  destino: DestinoDaGeracao
  onDestino: (destino: DestinoDaGeracao) => void
  motivoSemServico: string | null
}) {
  const s = t.ia.servico
  const opcoes: [DestinoDaGeracao, string, string][] = [
    ['mocks', s.destinoMocks, s.destinoMocksDica],
    ['servico', s.destinoServico, s.destinoServicoDica],
  ]
  return (
    <fieldset className="flex flex-col gap-1.5">
      <legend className="mb-1 text-sm font-semibold">{s.destino}</legend>
      <div className="grid gap-2 sm:grid-cols-2">
        {opcoes.map(([valor, rotulo, dica]) => {
          const id = `ia-destino-${valor}`
          const desligado = valor === 'servico' && motivoSemServico !== null && destino !== 'servico'
          return (
            <div
              key={valor}
              className={cn(
                'flex items-start gap-2 rounded-md border px-2.5 py-2',
                destino === valor && 'border-primary/60 bg-primary/5',
                desligado && 'opacity-60',
              )}
            >
              <input
                id={id}
                type="radio"
                name="ia-destino"
                value={valor}
                checked={destino === valor}
                disabled={desligado}
                onChange={() => onDestino(valor)}
                aria-describedby={`${id}-dica`}
                className="accent-primary mt-0.5 size-3.5 shrink-0 cursor-pointer"
              />
              <div className="grid gap-0.5">
                <label htmlFor={id} className="cursor-pointer text-sm font-medium">
                  {rotulo}
                </label>
                <p id={`${id}-dica`} className="text-muted-foreground text-xs">
                  {dica}
                </p>
              </div>
            </div>
          )
        })}
      </div>
      {motivoSemServico && (
        <p role="note" className="text-status-warn flex items-start gap-1.5 text-xs">
          <AlertTriangle className="mt-px size-3.5 shrink-0" aria-hidden /> {motivoSemServico}
        </p>
      )}
    </fieldset>
  )
}

/** O valor de "Automática" no seletor: o Radix não aceita item de valor vazio. */
const LINGUAGEM_AUTOMATICA = 'auto'

/**
 * A linguagem de um serviço novo: Automática (o modelo escolhe pelo pedido;
 * Node.js se ele não disser) ou uma das predefinições, com o tamanho da
 * imagem que o primeiro uso baixa. A dica só fala da Automática.
 */
export function SeletorDeLinguagem({
  t,
  predefinicoes,
  preset,
  onPreset,
  travado = false,
}: {
  t: Textos
  predefinicoes: ServicePreset[] | null
  preset: string
  onPreset: (preset: string) => void
  /** Uma geração corre (no chat). */
  travado?: boolean
}) {
  const s = t.ia.servico
  const idDoSeletor = `${useId()}-ia-linguagem`
  return (
    <div className="grid gap-1.5">
      <Label htmlFor={idDoSeletor}>{s.linguagem}</Label>
      <Select
        value={preset || LINGUAGEM_AUTOMATICA}
        onValueChange={(v) => onPreset(v === LINGUAGEM_AUTOMATICA ? '' : (v as ServicePresetId))}
        disabled={travado}
      >
        {/* Nunca mais largo que a área: no painel IA estreito, o seletor encolhe. */}
        <SelectTrigger id={idDoSeletor} className="w-full max-w-full sm:w-[26rem]">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={LINGUAGEM_AUTOMATICA}>{s.automatica}</SelectItem>
          {(predefinicoes ?? []).map((p) => (
            <SelectItem key={p.id} value={p.id}>
              {s.opcaoDaPredefinicao(p.name, p.imageSizeMB)}
            </SelectItem>
          ))}
          {/* Escolhida antes de as predefinições chegarem (o cartão de uma): sem
              a opção, o seletor ficaria em branco. */}
          {preset && !predefinicoes?.some((p) => p.id === preset) && <SelectItem value={preset}>{preset}</SelectItem>}
        </SelectContent>
      </Select>
      {(!predefinicoes || !preset) && (
        <p className="text-muted-foreground text-xs">{predefinicoes ? s.linguagemDica : s.lendoPredefinicoes}</p>
      )}
    </div>
  )
}

/**
 * O provedor, o modelo e para onde vai, antes de gerar; sem credencial, ou
 * sem modelo num provedor local, o que falta e o atalho para Configurações ›
 * IA, onde está o motivo que o servidor deu. O destino é o que o servidor
 * decidiu (`destination`), nunca deduzido do endereço.
 */
export function ModeloEmUso({
  t,
  status,
  erro,
  onAbrirAbaIA,
}: {
  t: Textos
  status: AIStatus | null
  erro: string | null
  onAbrirAbaIA: () => void
}) {
  const g = t.ia.geracao
  if (erro) return <p className="text-destructive text-xs">{comoFrase(erro)}</p>
  if (!status) {
    return (
      <p className="text-muted-foreground flex items-center gap-1.5 text-xs">
        <Loader2 className="size-3.5 animate-spin" aria-hidden /> {t.ia.aba.carregando}
      </p>
    )
  }
  const provedor = provedorDe(status)
  const nome = NOMES_DOS_PROVEDORES[provedor]
  const local = ehLocal(status)
  const faixa = (texto: string) => (
    <div
      role="note"
      className="border-status-warn/40 bg-status-warn/10 flex flex-wrap items-center gap-2 rounded-md border px-2.5 py-2 text-xs"
    >
      <AlertTriangle className="text-status-warn size-3.5 shrink-0" aria-hidden />
      <span className="min-w-0 flex-1">{texto}</span>
      <Button size="xs" variant="outline" onClick={onAbrirAbaIA}>
        <Settings2 /> {g.abrirAbaIA}
      </Button>
    </div>
  )
  if (status.credential.source === 'none') return faixa(g.semCredencialDe(nome))
  if (local && status.model.trim() === '') return faixa(g.semModeloLocal(nome))
  const esforco = status.effort ? (t.ia.aba.esforcos[status.effort] ?? status.effort) : ''
  return (
    <p className="text-muted-foreground flex flex-wrap items-center gap-x-2 text-xs">
      {/* O nome do provedor é de produto: não se traduz. */}
      <span>
        <span className="text-foreground font-medium">{nome}</span>
        {' · '}
        {status.effortSupported === false || !esforco ? status.model : g.modeloEmUso(status.model, esforco.toLocaleLowerCase())}
      </span>
      {status.destination && (
        <span className="flex items-center gap-1">
          {status.destination === 'this-machine' ? (
            <Server className="size-3.5" aria-hidden />
          ) : (
            <Globe className="size-3.5" aria-hidden />
          )}
          {status.destination === 'this-machine' ? g.nestaMaquina : g.pelaInternet}
        </span>
      )}
      {status.testEndpoint && <span className="text-status-warn">{textoDoEndpointDeTeste(t, provedor)}</span>}
    </p>
  )
}

/** Os pedidos já feitos nesta conversa, do primeiro ao último. */
function Conversa({ t, estado }: { t: Textos; estado: EstadoDaGeracao }) {
  return (
    <div className="flex flex-col gap-1 rounded-md border px-2.5 py-2 text-xs">
      <span className="text-muted-foreground font-medium">{t.ia.geracao.turnos(estado.turnos.length)}</span>
      <ol className="flex list-decimal flex-col gap-0.5 pl-4">
        {estado.turnos.map((turno, i) => (
          <li key={i} className="whitespace-pre-wrap">
            {turno.prompt}
          </li>
        ))}
      </ol>
    </div>
  )
}

/**
 * O que ficou fixo na conversa de um ajuste — o que gerar, os alvos e o
 * contexto —, numa linha no lugar dos controles: quantos alvos vão, a
 * linguagem de um serviço novo e como trocá-los. Avisa quando algum deles não existe mais na coleção.
 */
export function EscolhaFixa({
  t,
  total,
  sumidos = 0,
  linguagem,
}: {
  t: Textos
  total: number
  /** Quantos alvos marcados não existem mais na coleção. */
  sumidos?: number
  /** O nome da linguagem de um serviço novo, que também ficou fixa; fora dele, nada. */
  linguagem?: string
}) {
  const g = t.ia.geracao
  const c = t.ia.chat
  return (
    <div className="flex flex-col gap-1 text-xs">
      <p className="text-muted-foreground">
        {/* Sem alvo nenhum, é um serviço salvo: o que vai são os arquivos dele. */}
        <span className="text-foreground font-medium">{total > 0 ? c.alvos(total) : c.arquivosAtuais}</span>
        {' · '}
        {linguagem && (
          <>
            <span className="text-foreground font-medium">{linguagem}</span>
            {' · '}
          </>
        )}
        {linguagem ? t.ia.servico.alvosFixos : g.alvosFixos}
      </p>
      {sumidos > 0 && (
        <p role="note" className="text-status-warn flex items-start gap-1.5">
          <AlertTriangle className="mt-px size-3.5 shrink-0" aria-hidden /> {g.alvosSumidos(sumidos)}
        </p>
      )}
    </div>
  )
}

/** As opções de contexto do diálogo, recolhidas numa linha que diz o que vai: quase nunca mudam. */
export function ContextoRecolhido({
  t,
  escolha,
  onEscolha,
}: {
  t: Textos
  escolha: EscolhaDaGeracao
  onEscolha: (e: EscolhaDaGeracao) => void
}) {
  return (
    <details className="rounded-md border">
      <summary className="cursor-pointer px-2.5 py-1.5 text-xs">
        <span className="font-medium">{t.ia.geracao.contexto}</span>{' '}
        <span className="text-muted-foreground ml-1">{resumoDoContexto(partesDasOpcoes(t, escolha))}</span>
      </summary>
      <div className="border-t px-2.5 py-2">
        <OpcoesDeContexto t={t} escolha={escolha} onEscolha={onEscolha} />
      </div>
    </details>
  )
}

/**
 * As opções de contexto. A da última resposta recebida fica logo depois da do
 * corpo dos exemplos porque depende dela: o corpo dessas respostas só vai com
 * o corpo dos exemplos ligado, e as duas dicas dizem isso. Mudar qualquer uma
 * muda o corpo do pedido, e com ele a prévia se refaz. Os ids das caixas são
 * de cada lugar: o diálogo pode abrir por cima do chat com Contexto aberto.
 */
export function OpcoesDeContexto({
  t,
  escolha,
  onEscolha,
}: {
  t: Textos
  escolha: EscolhaDaGeracao
  onEscolha: (e: EscolhaDaGeracao) => void
}) {
  const g = t.ia.geracao
  const prefixo = useId()
  return (
    <fieldset className="flex flex-col gap-2">
      {/* O título já está à vista, na linha que se abre: aqui, só para o leitor de tela. */}
      <legend className="sr-only">{g.contexto}</legend>
      <OpcaoDeContexto
        id={`${prefixo}-ia-exemplos`}
        marcado={escolha.includeExampleBodies}
        onChange={(v) => onEscolha({ ...escolha, includeExampleBodies: v })}
        rotulo={g.incluirExemplos}
        dica={g.incluirExemplosDica}
      />
      <OpcaoDeContexto
        id={`${prefixo}-ia-ultimas-respostas`}
        marcado={escolha.includeLastResponses}
        onChange={(v) => onEscolha({ ...escolha, includeLastResponses: v })}
        rotulo={g.incluirUltimasRespostas}
        dica={g.incluirUltimasRespostasDica}
      />
      <OpcaoDeContexto
        id={`${prefixo}-ia-corpos`}
        marcado={escolha.includeRequestBodies}
        onChange={(v) => onEscolha({ ...escolha, includeRequestBodies: v })}
        rotulo={g.incluirCorpos}
        dica={g.incluirCorposDica}
      />
    </fieldset>
  )
}

/** Uma caixa de opção de contexto, com a explicação embaixo. */
export function OpcaoDeContexto({
  id,
  marcado,
  onChange,
  rotulo,
  dica,
}: {
  id: string
  marcado: boolean
  onChange: (marcado: boolean) => void
  rotulo: string
  dica: string
}) {
  return (
    <div className="flex items-start gap-2">
      <input
        id={id}
        type="checkbox"
        checked={marcado}
        onChange={(e) => onChange(e.target.checked)}
        aria-describedby={`${id}-dica`}
        className="accent-primary mt-0.5 size-3.5 shrink-0 cursor-pointer"
      />
      <div className="grid gap-0.5">
        <label htmlFor={id} className="cursor-pointer text-sm">
          {rotulo}
        </label>
        <p id={`${id}-dica`} className="text-muted-foreground text-xs">
          {dica}
        </p>
      </div>
    </div>
  )
}

/** Os alvos: as requisições da coleção e os mocks com código a rever, até o teto. */
export function Alvos({
  t,
  escolha,
  onEscolha,
  requisicoes,
  mocks,
  rota,
  servico = false,
  soRequisicoes = servico,
}: {
  t: Textos
  escolha: EscolhaDaGeracao
  onEscolha: (e: EscolhaDaGeracao) => void
  requisicoes: RequisicaoDisponivel[]
  mocks: Mock[]
  rota: ReturnType<typeof useRotaInicial>
  /** Destino serviço: só requisições, que o servidor implementa; os mocks a rever somem. */
  servico?: boolean
  /**
   * Só a lista de requisições, sem a dos mocks a rever: o chat de um mock,
   * cujo alvo é a rota dele. Sem ela, vale o destino serviço.
   */
  soRequisicoes?: boolean
}) {
  const g = t.ia.geracao
  const prefixo = useId()
  const [filtro, setFiltro] = useState('')
  const total = totalDeAlvos(escolha)
  const cheio = total >= MAX_ALVOS_DA_GERACAO
  const termo = filtro.trim().toLowerCase()
  // As marcadas ficam sempre à vista, mesmo fora do filtro: some da lista o
  // que não se escolheu, nunca o que vai ser mandado.
  const visiveis = termo
    ? requisicoes.filter(
        (r) => escolha.requestIds.includes(r.id) || r.caminho.toLowerCase().includes(termo),
      )
    : requisicoes
  const idsVisiveis = visiveis.map((r) => r.id)
  const todos = estadoDoSelecionarTodos(escolha, idsVisiveis)
  // Sem nada marcado e sem vaga (o teto cheio de mocks, ou o filtro sem
  // resultado), o clique não faria nada: a caixa fica desligada.
  const todosSemEfeito = todos === 'desmarcada' && !podeMarcarMaisVisiveis(escolha, idsVisiveis)

  return (
    <section className="flex flex-col gap-2" aria-labelledby={`${prefixo}-ia-alvos`}>
      <div className="flex items-baseline justify-between gap-2">
        <h3 id={`${prefixo}-ia-alvos`} className="text-sm font-semibold">
          {g.alvos}
        </h3>
        <span
          className={cn('font-mono text-xs tabular-nums', cheio ? 'text-status-warn' : 'text-muted-foreground')}
          aria-live="polite"
        >
          {g.contagemDeAlvos(total, MAX_ALVOS_DA_GERACAO)}
        </span>
      </div>
      <p className="text-muted-foreground -mt-1 text-xs">
        {servico
          ? escolha.serviceId
            ? t.ia.servico.alvosDicaAjuste
            : t.ia.servico.alvosDica
          : soRequisicoes
            ? t.ia.servico.destinoMocksDica
            : g.alvosDica}
      </p>
      {servico && requisicoes.length > MAX_ALVOS_DA_GERACAO && (
        <p role="note" className="text-muted-foreground text-xs">
          {t.ia.servico.alvosAlemDoTeto(MAX_ALVOS_DA_GERACAO, requisicoes.length)}
        </p>
      )}

      {rota && (rota.procurando || rota.achou === false) && (
        <p className="text-muted-foreground flex items-center gap-1.5 text-xs" role="status">
          {rota.procurando && <Loader2 className="size-3.5 animate-spin" aria-hidden />}
          {rota.procurando ? g.procurandoRota(rota.texto) : g.rotaSemRequisicao(rota.texto)}
        </p>
      )}

      <div className={cn('grid gap-3', !soRequisicoes && 'md:grid-cols-[3fr_2fr]')}>
        <fieldset className="flex min-w-0 flex-col gap-1.5">
          <legend className="text-muted-foreground mb-1 text-xs font-medium">{g.requisicoes}</legend>
          {requisicoes.length > 8 && (
            <Input
              value={filtro}
              onChange={(e) => setFiltro(e.target.value)}
              placeholder={g.filtrar}
              aria-label={g.filtrar}
              className="h-7 text-xs"
            />
          )}
          {requisicoes.length > 0 && (
            <SelecionarTodos
              id={`${prefixo}-ia-alvos-todos`}
              rotulo={g.selecionarTodos}
              estado={todos}
              desligada={todosSemEfeito}
              onAlternar={() => onEscolha(alternarTodos(escolha, idsVisiveis))}
            />
          )}
          {requisicoes.length === 0 ? (
            <p className="text-muted-foreground rounded-md border p-3 text-center text-xs">{g.semRequisicoes}</p>
          ) : (
            <ul className="max-h-56 overflow-y-auto rounded-md border">
              {visiveis.map((r) => {
                const marcado = escolha.requestIds.includes(r.id)
                const idCaixa = `${prefixo}-ia-req-${r.id}`
                return (
                  <li key={r.id} className="flex items-center gap-2 border-b px-2 py-1 text-xs last:border-b-0">
                    <input
                      id={idCaixa}
                      type="checkbox"
                      checked={marcado}
                      disabled={!marcado && cheio}
                      onChange={(e) => onEscolha(alternarAlvo(escolha, 'requestIds', r.id, e.target.checked))}
                      className="accent-primary size-3.5 shrink-0 cursor-pointer"
                    />
                    <label
                      htmlFor={idCaixa}
                      className="flex min-w-0 flex-1 cursor-pointer items-baseline gap-1.5"
                      title={r.caminho}
                    >
                      <MethodBadge method={r.method} className="w-9" />
                      {/* Num nome enorme os dois encolhem, a pasta primeiro: nada vaza da lista. */}
                      {r.pasta && <span className="text-muted-foreground min-w-0 shrink-[3] truncate">{r.pasta}</span>}
                      <span className="min-w-0 truncate font-medium">{r.name}</span>
                    </label>
                  </li>
                )
              })}
            </ul>
          )}
        </fieldset>

        <fieldset className={cn('flex min-w-0 flex-col gap-1.5', soRequisicoes && 'hidden')}>
          <legend className="text-muted-foreground mb-1 text-xs font-medium">{g.mocksARever}</legend>
          {mocks.length === 0 ? (
            <p className="text-muted-foreground rounded-md border p-3 text-center text-xs">{g.semMocksComCodigo}</p>
          ) : (
            <ul className="max-h-56 overflow-y-auto rounded-md border">
              {mocks.map((m) => {
                const marcado = escolha.mockIds.includes(m.id)
                const idCaixa = `${prefixo}-ia-mock-${m.id}`
                return (
                  <li key={m.id} className="flex items-center gap-2 border-b px-2 py-1 text-xs last:border-b-0">
                    <input
                      id={idCaixa}
                      type="checkbox"
                      checked={marcado}
                      disabled={!marcado && cheio}
                      onChange={(e) => onEscolha(alternarAlvo(escolha, 'mockIds', m.id, e.target.checked))}
                      className="accent-primary size-3.5 shrink-0 cursor-pointer"
                    />
                    <label
                      htmlFor={idCaixa}
                      className="flex min-w-0 flex-1 cursor-pointer items-baseline gap-1.5"
                      title={`${m.method} ${m.path}\n${m.name}`}
                    >
                      <MethodBadge method={m.method} className="w-9" />
                      <span className="min-w-0 truncate font-mono">{m.path}</span>
                      <span className="text-muted-foreground min-w-0 shrink-[2] truncate">{m.name}</span>
                    </label>
                  </li>
                )
              })}
            </ul>
          )}
        </fieldset>
      </div>
    </section>
  )
}

/**
 * A caixa "Selecionar todos" do topo da lista de requisições. O estado misto
 * não existe como atributo do HTML — é a propriedade `indeterminate` do
 * input, posta por efeito —, então ele vai também em `aria-checked`, que o
 * desenho no servidor e quem lê a árvore de acessibilidade enxergam.
 */
function SelecionarTodos({
  id,
  rotulo,
  estado,
  desligada,
  onAlternar,
}: {
  id: string
  rotulo: string
  estado: EstadoDoSelecionarTodos
  desligada: boolean
  onAlternar: () => void
}) {
  const caixa = useRef<HTMLInputElement>(null)
  const mista = estado === 'mista'
  useEffect(() => {
    if (caixa.current) caixa.current.indeterminate = mista
  }, [mista])
  return (
    <div className="flex items-center gap-2 px-2 text-xs">
      <input
        ref={caixa}
        id={id}
        type="checkbox"
        checked={estado === 'marcada'}
        aria-checked={mista ? 'mixed' : estado === 'marcada'}
        disabled={desligada}
        onChange={onAlternar}
        className="accent-primary size-3.5 shrink-0 cursor-pointer"
      />
      <label htmlFor={id} className="cursor-pointer font-medium">
        {rotulo}
      </label>
    </div>
  )
}

/**
 * "Vai para: Ollama, neste computador · ≈ 5,1 mil tokens · janela de 16.384
 * tokens" e, se o pedido não couber folgado, o que isso quer dizer. A janela
 * só aparece quando importa: num local, ou quando o pedido a aperta. Tudo vem
 * da prévia do servidor: a tela não conta tokens nem adivinha o destino. Sem
 * provedor na prévia (um servidor antigo), nada.
 */
export function LinhaDoDestino({ t, previa }: { t: Textos; previa: MockGenerationPreview }) {
  const g = t.ia.geracao
  if (!previa.provider) return null
  const nome = NOMES_DOS_PROVEDORES[provedorDe({ provider: previa.provider })]
  const partes = [
    previa.destination
      ? g.vaiPara(nome, previa.destination === 'this-machine' ? g.nestaMaquina : g.pelaInternet)
      : nome,
  ]
  if (previa.estimatedTokens && previa.estimatedTokens > 0) {
    partes.push(g.tokensEstimados(formatarNumero(previa.estimatedTokens, { notation: 'compact', maximumFractionDigits: 1 })))
  }
  const local = previa.provider === 'lmstudio' || previa.provider === 'ollama'
  const janelaImporta = local || previa.fit === 'tight' || previa.fit === 'too-big'
  if (janelaImporta && previa.contextWindow && previa.contextWindow > 0) {
    partes.push(g.janela(formatarNumero(previa.contextWindow)))
  }
  return (
    <>
      <p className="flex items-center gap-1.5">
        {previa.destination === 'this-machine' ? (
          <Server className="text-muted-foreground size-3.5 shrink-0" aria-hidden />
        ) : (
          <Globe className="text-muted-foreground size-3.5 shrink-0" aria-hidden />
        )}
        <span>{partes.join(' · ')}</span>
      </p>
      {previa.fit === 'too-big' && (
        <p className="text-destructive flex items-start gap-1.5">
          <XCircle className="mt-px size-3.5 shrink-0" aria-hidden /> {g.naoCabe}
        </p>
      )}
      {/* Num local, o servidor já põe nos avisos da prévia o que a janela
          apertada ou desconhecida quer dizer, com os números, e PreviaDoEnvio
          o mostra logo abaixo: repetir aqui seria dizer duas vezes. Na nuvem ele não avisa, e uma
          janela desconhecida é larga o bastante para não valer o aviso. */}
      {previa.fit === 'tight' && !local && (
        <p className="text-status-warn flex items-start gap-1.5">
          <AlertTriangle className="mt-px size-3.5 shrink-0" aria-hidden /> {g.cabeJusto}
        </p>
      )}
    </>
  )
}

/** "O que será enviado": para onde vai, o bloco exato, o tamanho e os avisos do servidor. */
export function PreviaDoEnvio({
  t,
  previa,
  alvosBastam = false,
}: {
  t: Textos
  previa: ReturnType<typeof usePrevia>
  /** Já há alvo (ou ele não é preciso, num serviço salvo): só falta o pedido. */
  alvosBastam?: boolean
}) {
  const g = t.ia.geracao
  const idDoTitulo = `${useId()}-ia-previa`
  const avisos = previa.previa ? avisosDaPrevia(previa.previa) : null
  return (
    <section className="flex flex-col gap-2" aria-labelledby={idDoTitulo}>
      <h3 id={idDoTitulo} className="text-sm font-semibold">
        {g.oQueSeraEnviado}
      </h3>
      <div className="flex flex-col gap-2 text-xs">
        {/* A região viva é só a linha de situação: o bloco pode ter 200 KiB, e
            seria lido inteiro a cada prévia refeita. */}
        <div role="status" aria-live="polite">
          {!previa.ligada ? (
            <p className="text-muted-foreground">{alvosBastam ? g.previaSemPedido : g.previaVazia}</p>
          ) : previa.erro ? (
            <p className="text-destructive">{comoFrase(previa.erro)}</p>
          ) : !previa.previa ? (
            <p className="text-muted-foreground flex items-center gap-1.5">
              <Loader2 className="size-3.5 animate-spin" aria-hidden /> {g.previaCarregando}
            </p>
          ) : (
            <>
              <LinhaDoDestino t={t} previa={previa.previa} />
              {avisos?.daJanela && (
                <p className="text-status-warn flex items-start gap-1.5">
                  <AlertTriangle className="mt-px size-3.5 shrink-0" aria-hidden /> {comoFrase(avisos.daJanela)}
                </p>
              )}
              <p className="text-muted-foreground flex items-center gap-1.5">
                {previa.carregando && <Loader2 className="size-3.5 animate-spin" aria-hidden />}
                {g.oQueSeraEnviadoDica(formatarBytes(previa.previa.bytes))}
              </p>
            </>
          )}
        </div>
        {previa.ligada && !previa.erro && previa.previa && (
          <>
            {avisos && avisos.outros.length > 0 && <Avisos t={t} avisos={avisos.outros} />}
            <details className="rounded-md border">
              <summary className="cursor-pointer px-2.5 py-1.5 font-medium">{g.verOBloco}</summary>
              <pre className="bg-muted/40 max-h-80 overflow-auto border-t px-2.5 py-2 font-mono text-[11px] whitespace-pre-wrap">
                {previa.previa.context}
              </pre>
            </details>
          </>
        )}
      </div>
    </section>
  )
}

/**
 * A etapa, os caracteres recebidos e o tempo decorrido. Não é região viva: o
 * relógio muda a cada segundo, e quem anuncia a etapa é a região do diálogo.
 * Esperando um modelo local há mais de 20 s, diz que ele pode levar minutos
 * para começar: sem isso, a carga num computador sem GPU parece travada. Na
 * nuvem a espera também existe (a OpenAI pensa antes de escrever), mas a
 * frase, que é dos modelos locais, não vale.
 */
export function Progresso({
  t,
  estado,
  agora,
  local = false,
  compacto = false,
}: {
  t: Textos
  estado: EstadoDaGeracao
  agora: number
  /** A geração é num provedor local. */
  local?: boolean
  /** Dentro de uma bolha do chat: sem o vão alto do diálogo, e alinhado à esquerda. */
  compacto?: boolean
}) {
  const g = t.ia.geracao
  return (
    <div className={cn('flex flex-col gap-2 text-sm', compacto ? 'items-start' : 'items-center py-10')}>
      <Loader2 className={cn('text-muted-foreground animate-spin', compacto ? 'size-4' : 'size-6')} aria-hidden />
      <p className="font-medium">{g.etapas[estado.etapa]}</p>
      <p className="text-muted-foreground font-mono text-xs tabular-nums">
        {g.decorrido(Math.floor(decorrido(estado, agora) / 1000))}
        {estado.caracteres > 0 && <> · {g.caracteres(formatarNumero(estado.caracteres))}</>}
      </p>
      {local && esperaLonga(estado, agora) && (
        <p className={cn('text-muted-foreground max-w-md text-xs', !compacto && 'text-center')}>{g.esperaLonga}</p>
      )}
    </div>
  )
}

/**
 * O rascunho da geração: cada mock com o código (só leitura), o erro de
 * sintaxe se houver e o "Testar"; o estado inicial proposto; as notas, os
 * avisos e o consumo; e as ações. As marcações e o que já foi gravado são
 * deste rascunho: um ajuste traz outro.
 *
 * Um mock novo cuja rota já tem mock na coleção mostra o conflito e a
 * escolha: substituir o que está lá (o padrão) ou criar outro, que ficaria
 * atrás dele.
 */
export function Rascunho({
  t,
  collectionId,
  resultado,
  seedAtual,
  mocksExistentes,
  converter,
  onAjustar,
  onDescartar,
  onAplicado,
  memoria: memoriaDeFora,
  onMemoria,
  local = false,
}: {
  t: Textos
  collectionId: string
  resultado: MockGenerationResult
  seedAtual: string
  /** Os mocks da coleção, na ordem da lista: os revistos e os que já estão nas rotas. */
  mocksExistentes: Mock[]
  /** O mock de cujo editor a geração abriu: é ele que se converte. */
  converter?: string
  onAjustar: () => void
  onDescartar: () => void
  /** `tudo`: nada ficou por gravar, e o diálogo pode fechar. */
  onAplicado: (tudo: boolean, aplicado: Aplicado) => void
  /**
   * O que já se marcou e gravou, guardado por quem desenha o diálogo: este
   * componente some ao ir para "Ajustar". Sem ela, a memória é só deste desenho.
   */
  memoria?: MemoriaDoRascunho
  onMemoria?: Dispatch<SetStateAction<MemoriaDoRascunho>>
  /** A geração foi num provedor local: o consumo diz que não há custo por token. */
  local?: boolean
}) {
  const g = t.ia.geracao
  const [memoriaLocal, setMemoriaLocal] = useState(() => memoriaDoRascunho(resultado))
  const memoria = memoriaDeFora ?? memoriaLocal
  const mudarMemoria = onMemoria ?? setMemoriaLocal
  const { marcados, aplicados } = memoria
  const [testando, setTestando] = useState<string | null>(null)
  const [incluirEstado, setIncluirEstado] = useState(true)
  const [gravando, setGravando] = useState(false)

  // Um alvo que já ganhou mock nesta conversa revê esse mock, em vez de criar
  // outro; um novo cuja rota já tem mock o substitui, salvo se a pessoa
  // preferir criar outro.
  const comCriados = useMemo(() => comOsCriados(resultado.mocks, memoria.criados), [resultado.mocks, memoria.criados])
  const conflitos = useMemo(
    () => conflitosDoRascunho(comCriados, mocksExistentes, converter, memoria.decisoes),
    [comCriados, mocksExistentes, converter, memoria.decisoes],
  )
  const mocks = useMemo(
    () => comAsSubstituicoes(comCriados, conflitos, memoria.decisoes),
    [comCriados, conflitos, memoria.decisoes],
  )
  const mescla = useMemo(() => mesclarEstadoInicial(seedAtual, resultado.state), [seedAtual, resultado.state])
  // Sem proposta (ou com um objeto vazio), a seção do estado não aparece.
  const temEstado = mescla.invalida || mescla.novas.length > 0 || mescla.existentes.length > 0
  const plano = planoDeAplicacao({ ...resultado, mocks }, marcados, aplicados, mocksExistentes)
  const quantos = plano.criar.length + plano.atualizar.length
  // O "Testar" de um mock do rascunho parte do estado que ficaria valendo se
  // ele fosse criado agora: o atual com as chaves novas, se elas entram.
  const seedDoTeste = incluirEstado && mescla.novas.length > 0 ? mescla.texto : seedAtual
  const nomeDoRevisto = (id: string) => mocksExistentes.find((m) => m.id === id)?.name ?? ''

  const aplicar = async () => {
    setGravando(true)
    const feito = await aplicarRascunho(api, {
      collectionId,
      plano,
      estado: resultado.state,
      incluirEstado,
      aplicados,
      criados: memoria.criados,
    })
    // Só o que foi gravado muda: as marcações que a pessoa mexeu enquanto
    // gravava ficam como ela as deixou.
    mudarMemoria((atual) => ({ ...atual, aplicados: feito.aplicados, criados: feito.criados }))
    setGravando(false)
    if (feito.erroNoEstado !== null) toast.error(g.erroAoGravarEstado, { description: feito.erroNoEstado || undefined })
    if (feito.gravadosAgora > 0) toast.success(g.gravados(feito.gravadosAgora))
    if (feito.falhas.length > 0) toast.error(g.falhasAoGravar(feito.falhas.length), { description: feito.falhas[0] })
    onAplicado(feito.falhas.length === 0, aplicadoDe(feito))
  }

  const decidir = (alvo: string, decisao: DecisaoDoConflito) =>
    mudarMemoria((atual) => {
      const decisoes = new Map(atual.decisoes)
      decisoes.set(alvo, decisao)
      return { ...atual, decisoes }
    })

  return (
    <>
      <p className="text-muted-foreground text-xs">{g.rascunhoDica}</p>

      <ul className="flex flex-col gap-3" aria-label={g.rascunho}>
        {mocks.map((m) => {
          const gravado = aplicados.has(m.target)
          const conflito = gravado ? undefined : conflitos.get(m.target)
          return (
            <MockDoRascunho
              key={m.target}
              t={t}
              mock={m}
              marcado={marcados.has(m.target)}
              gravado={gravado}
              // Num conflito, a frase e a opção já dizem o nome do substituído.
              nomeDoRevisto={m.replaces && !conflito ? nomeDoRevisto(m.replaces) : ''}
              substitui={Boolean(conflito && m.replaces === conflito.substituido.id)}
              conflito={conflito}
              decisao={conflito ? decisaoDoConflito(conflito, memoria.decisoes.get(m.target)) : DECISAO_PADRAO}
              onDecisao={(d) => decidir(m.target, d)}
              onMarcar={(v) =>
                mudarMemoria((atual) => {
                  const novo = new Set(atual.marcados)
                  if (v) novo.add(m.target)
                  else novo.delete(m.target)
                  return { ...atual, marcados: novo }
                })
              }
              testando={testando === m.target}
              onTestar={() => setTestando((atual) => (atual === m.target ? null : m.target))}
              painel={
                testando === m.target ? (
                  <MockTryPanel
                    collectionId={collectionId}
                    code={m.code}
                    method={m.method}
                    path={m.path}
                    seed={seedDoTeste}
                    idPrefixo={`ia-teste-${m.target}`}
                  />
                ) : null
              }
            />
          )
        })}
      </ul>

      {temEstado && (
        <section className="flex flex-col gap-2" aria-labelledby="ia-estado">
          <h3 id="ia-estado" className="text-sm font-semibold">
            {g.estadoInicial}
          </h3>
          {mescla.invalida ? (
            <p className="text-destructive text-xs">{g.estadoInvalido}</p>
          ) : (
            <>
              <pre className="bg-muted/40 max-h-48 overflow-auto rounded-md border px-2.5 py-1.5 font-mono text-[11px] whitespace-pre-wrap">
                {estadoFormatado(resultado.state)}
              </pre>
              {mescla.existentes.length > 0 && (
                <p className="text-muted-foreground text-xs">{g.estadoExistentes(formatarLista(mescla.existentes))}</p>
              )}
              {mescla.novas.length > 0 && (
                <OpcaoDeContexto
                  id="ia-incluir-estado"
                  marcado={incluirEstado}
                  onChange={setIncluirEstado}
                  rotulo={g.incluirEstado(formatarLista(mescla.novas))}
                  dica={t.fluxos.servidorMock.reinicia}
                />
              )}
            </>
          )}
        </section>
      )}

      {resultado.notes.trim() && (
        <section className="flex flex-col gap-1" aria-labelledby="ia-notas">
          <h3 id="ia-notas" className="text-sm font-semibold">
            {g.notas}
          </h3>
          <p className="text-xs whitespace-pre-wrap">{resultado.notes}</p>
        </section>
      )}

      {resultado.warnings.length > 0 && <Avisos t={t} avisos={resultado.warnings} />}

      <Consumo t={t} resultado={resultado} local={local} />

      <div className="bg-background sticky bottom-0 flex flex-wrap items-center justify-end gap-2 border-t pt-3">
        <Button variant="ghost" className="mr-auto" onClick={onDescartar} disabled={gravando}>
          <Trash2 /> {g.descartar}
        </Button>
        <Button variant="outline" onClick={onAjustar} disabled={gravando}>
          <Sparkles /> {g.ajustar}
        </Button>
        <Button onClick={() => void aplicar()} disabled={gravando || quantos === 0}>
          {gravando ? <Loader2 className="animate-spin" /> : <Server />}
          {gravando ? g.gravando : quantos === 0 ? g.nadaMarcado : g.aplicar(plano.criar.length, plano.atualizar.length)}
        </Button>
      </div>
    </>
  )
}

/** Um mock do rascunho: a caixa de criar, a rota, o nome, o conflito de rota, o código e o teste. */
function MockDoRascunho({
  t,
  mock,
  marcado,
  gravado,
  nomeDoRevisto,
  substitui,
  conflito,
  decisao,
  onDecisao,
  onMarcar,
  testando,
  onTestar,
  painel,
}: {
  t: Textos
  mock: GeneratedMock
  marcado: boolean
  gravado: boolean
  nomeDoRevisto: string
  /** O mock vai substituir o que já está na rota (e não rever um mock com código). */
  substitui: boolean
  conflito: ConflitoDeRota | undefined
  decisao: DecisaoDoConflito
  onDecisao: (decisao: DecisaoDoConflito) => void
  onMarcar: (marcado: boolean) => void
  testando: boolean
  onTestar: () => void
  painel: ReactNode
}) {
  const g = t.ia.geracao
  const nome = mock.name || `${mock.method} ${mock.path}`
  const idCaixa = `ia-criar-${mock.target}`
  return (
    <li className={cn('flex flex-col gap-2 rounded-lg border p-3', gravado && 'opacity-60')}>
      <div className="flex flex-wrap items-center gap-2 text-xs">
        <input
          id={idCaixa}
          type="checkbox"
          checked={marcado || gravado}
          disabled={gravado}
          onChange={(e) => onMarcar(e.target.checked)}
          aria-label={g.incluirMock(nome)}
          className="accent-primary size-3.5 shrink-0 cursor-pointer"
        />
        <MethodBadge method={mock.method} />
        <span className="min-w-0 font-mono break-all">{mock.path}</span>
        <label htmlFor={idCaixa} className="min-w-0 flex-1 cursor-pointer truncate font-medium">
          {nome}
        </label>
        <Badge variant={mock.replaces ? 'outline' : 'secondary'}>
          {gravado ? g.gravado : substitui ? g.substitui : mock.replaces ? g.revisto : g.novo}
        </Badge>
        {nomeDoRevisto && <span className="text-muted-foreground max-w-full min-w-0 truncate">{nomeDoRevisto}</span>}
        <Button variant="ghost" size="xs" onClick={onTestar} aria-expanded={testando}>
          <FlaskConical /> {testando ? g.ocultarTeste : g.testar}
        </Button>
      </div>

      {conflito && (
        <ConflitoDaRota t={t} alvo={mock.target} rota={`${mock.method} ${mock.path}`} conflito={conflito} decisao={decisao} onDecisao={onDecisao} />
      )}

      {mock.error && (
        <div className="border-destructive/40 bg-destructive/5 rounded-md border px-2.5 py-1.5 text-xs">
          <p className="text-destructive font-medium">
            {g.erroDeSintaxe}
            {mock.error.line > 0 && ` — ${g.naPosicao(mock.error.line, Math.max(1, mock.error.column))}`}
          </p>
          <p className="font-mono text-[11px] whitespace-pre-wrap">{mock.error.message}</p>
        </div>
      )}

      <div aria-label={g.codigoDe(nome)} role="group">
        <CodeBlock code={mock.code} language="javascript" className="max-h-72" />
      </div>

      {painel}
    </li>
  )
}

/**
 * A rota do mock novo já tem mock: o que há lá, e a escolha. "Substituir"
 * (o padrão) reescreve o mock que está na rota com este código; "Criar
 * outro" grava um mock novo, que fica atrás do que responde hoje.
 */
export function ConflitoDaRota({
  t,
  alvo,
  rota,
  conflito,
  decisao,
  onDecisao,
}: {
  t: Textos
  alvo: string
  rota: string
  conflito: ConflitoDeRota
  decisao: DecisaoDoConflito
  onDecisao: (decisao: DecisaoDoConflito) => void
}) {
  const g = t.ia.geracao
  const nome = conflito.substituido.name || rota
  const opcoes: [DecisaoDoConflito, string, string][] = [
    // Substituir mantém o interruptor: um mock desligado ganha o código e
    // continua sem responder, e isso precisa estar dito, senão o gerado fica
    // escondido do mesmo jeito. Já reescrito por outro mock do rascunho, ele
    // não pode ser substituído de novo: o segundo PUT apagaria o primeiro.
    [
      'substituir',
      g.substituir(nome),
      conflito.ocupado
        ? g.substituirOcupado
        : conflito.substituido.enabled
          ? g.substituirDica
          : g.substituirDesligado,
    ],
    [
      'criarOutro',
      g.criarOutro,
      conflito.responde ? g.criarOutroDica(conflito.responde.name || rota) : g.criarOutroSemLigado,
    ],
  ]
  return (
    <fieldset className="border-status-warn/40 bg-status-warn/10 flex flex-col gap-1.5 rounded-md border px-2.5 py-2 text-xs">
      <legend className="sr-only">{g.conflitoNaRota(nome, conflito.naRota)}</legend>
      <p className="flex items-start gap-1.5" aria-hidden>
        <AlertTriangle className="text-status-warn mt-px size-3.5 shrink-0" />
        <span>{g.conflitoNaRota(nome, conflito.naRota)}</span>
      </p>
      {opcoes.map(([valor, rotulo, dica]) => {
        const id = `ia-conflito-${alvo}-${valor}`
        return (
          <div key={valor} className="flex items-start gap-2 pl-5">
            <input
              id={id}
              type="radio"
              name={`ia-conflito-${alvo}`}
              value={valor}
              checked={decisao === valor}
              disabled={valor === 'substituir' && conflito.ocupado}
              onChange={() => onDecisao(valor)}
              aria-describedby={`${id}-dica`}
              className="accent-primary mt-0.5 size-3.5 shrink-0 cursor-pointer"
            />
            <div className="grid gap-0.5">
              <label htmlFor={id} className="cursor-pointer font-medium">
                {rotulo}
              </label>
              <p id={`${id}-dica`} className="text-muted-foreground">
                {dica}
              </p>
            </div>
          </div>
        )
      })}
    </fieldset>
  )
}
