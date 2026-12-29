import { useEffect, useMemo, useReducer, useRef, useState } from 'react'
import { AlertTriangle, CheckCircle2, Download, Play, RotateCcw, Settings2, Square } from 'lucide-react'
import { toast } from 'sonner'
import { RunnerConfig } from '@/components/runner-config'
import { RunnerProgress, RunnerResults, type RenderizadoresDaRodada } from '@/components/runner-results'
import { RunnerSummary } from '@/components/runner-summary'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useTextos } from '@/i18n'
import { ApiError } from '@/lib/api'
import { nomeSeguro } from '@/lib/api-portable'
import { runCollection } from '@/lib/api-runner'
import { comoFrase } from '@/lib/format'
import {
  ESTADO_INICIAL,
  configuracaoInicial,
  montarPedido,
  problemaDaConfiguracao,
  reduzirRodada,
  relatorioDaRodada,
  resumoDaRodada,
  selecionadas,
  variaveisAlteradas,
  type ConfiguracaoDaRodada,
  type EstadoDaRodada,
} from '@/lib/runner-state'
import { pastasDaArvore, requisicoesDoEscopo } from '@/lib/tree'
import type { TreeNode } from '@/lib/types'
import { cn } from '@/lib/utils'

export interface RunnerDialogProps extends RenderizadoresDaRodada {
  open: boolean
  onOpenChange: (open: boolean) => void
  collection: { id: string; name: string }
  /** Abre já com esta pasta como escopo; nulo ou ausente, a coleção inteira. */
  folderId?: string | null
  /** A árvore da coleção, para listar as requisições na ordem da tela. */
  tree: TreeNode[]
  environments: { id: string; name: string }[]
  /** O ambiente que vem escolhido; você pode trocar só para esta rodada. */
  environmentId?: string | null
  /**
   * Chamado quando a rodada termina — concluída, parada ou com erro. Com
   * `variaveisAlteradas`, recarregue coleção, ambientes e globais: os scripts
   * mudaram valores e você pediu para mantê-los. Cada requisição também entra
   * no histórico.
   */
  onFinished?: (r: { variaveisAlteradas: boolean }) => void
}

type Vista = 'configurar' | 'resultado'
type AbaDoResultado = 'requisicoes' | 'resumo'
/**
 * Uma falha sem frase do servidor: a faixa escreve a de reserva no idioma de
 * cada desenho, e não no da hora em que a rodada falhou.
 */
type FalhaSemMensagem = 'cortada' | 'naoRodou' | null

/**
 * A rodada de coleção: configurar, acompanhar ao vivo e ler o resumo.
 *
 * É um diálogo grande, e não uma aba: uma aba do resqui é sempre uma
 * requisição, e a rodada não tem nada para editar lado a lado com uma
 * resposta. Tem estado próprio e fala com a API por conta própria — é dona de
 * um fluxo inteiro —, mas não lê o workspace: tudo o que precisa dele chega
 * por propriedade.
 *
 * Fechar o diálogo com a rodada em curso a para: a conexão fecha, e é isso
 * que cancela a rodada no servidor.
 */
export function RunnerDialog({
  open,
  onOpenChange,
  collection,
  folderId = null,
  tree,
  environments,
  environmentId = null,
  onFinished,
  renderTests,
  renderConsole,
  renderResponse,
}: RunnerDialogProps) {
  const t = useTextos()
  const [config, setConfig] = useState<ConfiguracaoDaRodada>(() =>
    configuracaoInicial(requisicoesDoEscopo(tree, folderId).map((r) => r.id), folderId, environmentId),
  )
  const [estado, despachar] = useReducer(reduzirRodada, ESTADO_INICIAL)
  const [vista, setVista] = useState<Vista>('configurar')
  const [aba, setAba] = useState<AbaDoResultado>('requisicoes')
  // A pasta da última rodada: o título dos resultados é o dela, mesmo que o
  // escopo tenha mudado depois em Configurar.
  const [pastaDaRodada, setPastaDaRodada] = useState<string | null>(null)
  const [falhaSemMensagem, setFalhaSemMensagem] = useState<FalhaSemMensagem>(null)
  const controle = useRef<AbortController | null>(null)
  // A configuração com que a rodada em curso começou: a tela pode mudar
  // depois, e o relato do fim é sobre a que rodou.
  const usada = useRef<ConfiguracaoDaRodada | null>(null)

  // Reabrir o diálogo (ou abri-lo para outra pasta) começa uma configuração
  // nova. Ajuste durante o desenho, e não num efeito, para não haver um
  // quadro com a configuração da abertura anterior.
  const chave = `${open}:${collection.id}:${folderId ?? ''}`
  const [chaveAnterior, setChaveAnterior] = useState(chave)
  if (chave !== chaveAnterior) {
    setChaveAnterior(chave)
    if (open && estado.fase !== 'rodando') {
      setConfig(
        configuracaoInicial(
          requisicoesDoEscopo(tree, folderId).map((r) => r.id),
          folderId,
          environmentId,
        ),
      )
      despachar({ tipo: 'limpar' })
      setVista('configurar')
      setAba('requisicoes')
    }
  }

  const pastas = useMemo(() => pastasDaArvore(tree), [tree])
  const disponiveis = useMemo(
    () => requisicoesDoEscopo(tree, config.folderId),
    [tree, config.folderId],
  )
  const planoPadrao = useMemo(() => disponiveis.map((r) => r.id), [disponiveis])

  // A árvore pode mudar com o diálogo aberto: some o que foi apagado, e o que
  // foi criado entra no fim, marcado.
  const ordem = useMemo(() => {
    const existe = new Set(planoPadrao)
    const mantidas = config.ordem.filter((id) => existe.has(id))
    const vistas = new Set(mantidas)
    return [...mantidas, ...planoPadrao.filter((id) => !vistas.has(id))]
  }, [config.ordem, planoPadrao])
  const emVigor = useMemo(() => ({ ...config, ordem }), [config, ordem])

  const rodando = estado.fase === 'rodando'
  const problema = problemaDaConfiguracao(emVigor)
  const quantas = selecionadas(emVigor).length
  // A rodada acabou sem nenhuma requisição — recusada antes de começar, ou
  // parada antes da primeira resposta. A faixa diz o que houve; a barra, as
  // contas em zero e o resumo diriam que deu tudo certo.
  const semResultados = !rodando && estado.resultados.length === 0

  // Desmontar com a rodada em curso fecha a conexão.
  useEffect(() => () => controle.current?.abort(), [])

  // O fim da rodada, seja qual for: avisa quem hospeda e mostra o resumo.
  const faseAnterior = useRef(estado.fase)
  useEffect(() => {
    const antes = faseAnterior.current
    faseAnterior.current = estado.fase
    if (antes !== 'rodando' || estado.fase === 'rodando') return
    setAba('resumo')
    onFinished?.({ variaveisAlteradas: variaveisAlteradas(estado, usada.current?.manterVariaveis ?? false) })
  }, [estado, onFinished])

  const rodar = async () => {
    if (problema) {
      toast.error(problema)
      return
    }
    const pedido = montarPedido(emVigor, planoPadrao)
    const controlador = new AbortController()
    controle.current?.abort()
    controle.current = controlador
    usada.current = emVigor

    despachar({ tipo: 'iniciar', em: Date.now() })
    setFalhaSemMensagem(null)
    setPastaDaRodada(emVigor.folderId)
    setVista('resultado')
    setAba('requisicoes')
    try {
      const desfecho = await runCollection(collection.id, pedido, {
        signal: controlador.signal,
        onEvent: (evento) => despachar({ tipo: 'evento', evento }),
      })
      if (desfecho === 'parada') despachar({ tipo: 'parar', em: Date.now() })
      else if (desfecho === 'cortada') {
        // A frase vai também para o relatório exportado, no idioma de agora.
        setFalhaSemMensagem('cortada')
        despachar({ tipo: 'falhar', mensagem: t.rodada.dialogo.conexaoTerminou, em: Date.now() })
      }
    } catch (err) {
      if (!(err instanceof ApiError)) setFalhaSemMensagem('naoRodou')
      despachar({
        tipo: 'falhar',
        mensagem: err instanceof ApiError ? err.message : t.rodada.dialogo.naoFoiPossivelRodar,
        em: Date.now(),
      })
    } finally {
      if (controle.current === controlador) controle.current = null
    }
  }

  const parar = () => {
    controle.current?.abort()
    despachar({ tipo: 'parar', em: Date.now() })
  }

  const exportar = () => {
    const ambienteId = usada.current?.environmentId ?? null
    const ambiente = environments.find((a) => a.id === ambienteId) ?? null
    const relatorio = relatorioDaRodada(estado, ambiente && { id: ambiente.id, name: ambiente.name })
    const blob = new Blob([JSON.stringify(relatorio, null, 2)], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${nomeSeguro(collection.name, 'colecao')}.rodada.json`
    a.click()
    // Revogar no mesmo instante do clique cancela o download em alguns
    // navegadores (ver salvarArquivo, em lib/api-portable.ts).
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }

  const fechar = (aberto: boolean) => {
    if (!aberto && rodando) parar()
    onOpenChange(aberto)
  }

  const trocarEscopo = (novo: string | null) =>
    setConfig((atual) => ({
      ...atual,
      folderId: novo,
      ordem: requisicoesDoEscopo(tree, novo).map((r) => r.id),
      desmarcadas: [],
    }))

  const idDaPasta = vista === 'configurar' ? config.folderId : pastaDaRodada
  const pasta = idDaPasta === null ? undefined : pastas.find((p) => p.id === idDaPasta)
  const titulo = pasta
    ? t.rodada.dialogo.tituloDaPasta(pasta.name)
    : collection.name
      ? t.rodada.dialogo.titulo(collection.name)
      : t.rodada.dialogo.tituloSemNome

  // Só com a aba aberta: durante a rodada o estado muda a cada requisição, e
  // a conta local percorre todos os resultados.
  const mostrandoResumo = vista === 'resultado' && aba === 'resumo'
  const fim = useMemo(
    () => (mostrandoResumo ? resumoDaRodada(estado) : null),
    [mostrandoResumo, estado],
  )

  return (
    <Dialog open={open} onOpenChange={fechar}>
      <DialogContent className="flex h-[88vh] max-h-[88vh] flex-col gap-3 sm:max-w-5xl">
        <DialogHeader>
          <DialogTitle>{titulo}</DialogTitle>
          {/* Nos resultados ela já não ajuda a decidir nada: fica só para o leitor de tela. */}
          <DialogDescription className={cn(vista !== 'configurar' && 'sr-only')}>
            {t.rodada.dialogo.descricao}
          </DialogDescription>
        </DialogHeader>

        {vista === 'configurar' ? (
          <RunnerConfig
            config={emVigor}
            onChange={(patch) => setConfig((atual) => ({ ...atual, ...patch }))}
            onEscopo={trocarEscopo}
            requisicoes={disponiveis}
            pastas={pastas}
            ambientes={environments}
            nomeDaColecao={collection.name}
          />
        ) : (
          <div className="flex min-h-0 flex-1 flex-col gap-3">
            {!semResultados && <RunnerProgress estado={estado} />}
            <Situacao estado={estado} falhaSemMensagem={falhaSemMensagem} />
            {!semResultados && (
              <Tabs
                value={aba}
                onValueChange={(v) => setAba(v as AbaDoResultado)}
                className="flex min-h-0 flex-1 flex-col"
              >
                <TabsList>
                  <TabsTrigger value="requisicoes">{t.comum.termos.requisicoes}</TabsTrigger>
                  <TabsTrigger value="resumo">
                    {rodando ? t.rodada.dialogo.abaResumoAteAqui : t.rodada.dialogo.abaResumo}
                  </TabsTrigger>
                </TabsList>
                <TabsContent value="requisicoes" className="flex min-h-0 flex-1 flex-col pt-2">
                  <RunnerResults
                    estado={estado}
                    renderTests={renderTests}
                    renderConsole={renderConsole}
                    renderResponse={renderResponse}
                  />
                </TabsContent>
                <TabsContent value="resumo" className="min-h-0 flex-1 overflow-y-auto pt-2 pr-1">
                  {fim && (
                    <RunnerSummary
                      resumo={fim.resumo}
                      parcial={fim.parcial && !rodando}
                      rodando={rodando}
                    />
                  )}
                </TabsContent>
              </Tabs>
            )}
          </div>
        )}

        <div className="flex flex-wrap items-center justify-end gap-2 border-t pt-3">
          {vista === 'configurar' ? (
            <>
              <div className="mr-auto flex min-w-0 items-center gap-2">
                {estado.fase !== 'ociosa' && (
                  <Button variant="ghost" onClick={() => setVista('resultado')}>
                    {t.rodada.dialogo.verUltima}
                  </Button>
                )}
                {/* Sem requisição nenhuma, a lista já diz: pedir para selecionar uma não ajuda. */}
                {problema && disponiveis.length > 0 && (
                  <p role="alert" className="text-destructive text-xs">
                    {problema}
                  </p>
                )}
              </div>
              <Button variant="outline" onClick={() => fechar(false)}>
                {t.comum.acoes.fechar}
              </Button>
              <Button onClick={() => void rodar()} disabled={Boolean(problema)}>
                <Play />
                {t.rodada.dialogo.rodarRequisicoes(quantas)}
              </Button>
            </>
          ) : (
            <>
              <Button
                variant="ghost"
                onClick={() => setVista('configurar')}
                disabled={rodando}
                className="mr-auto"
              >
                <Settings2 /> {t.rodada.dialogo.configurar}
              </Button>
              {rodando ? (
                <Button variant="destructive" onClick={parar}>
                  <Square /> {t.comum.acoes.parar}
                </Button>
              ) : (
                <>
                  {!semResultados && (
                    <Button variant="outline" onClick={exportar} title={t.rodada.resumo.exportarDica}>
                      <Download /> {t.rodada.resumo.exportar}
                    </Button>
                  )}
                  <Button variant="outline" onClick={() => fechar(false)}>
                    {t.comum.acoes.fechar}
                  </Button>
                  <Button onClick={() => void rodar()}>
                    <RotateCcw /> {t.rodada.resumo.rodarDeNovo}
                  </Button>
                </>
              )}
            </>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}

/** A faixa que diz como a rodada terminou; nada enquanto ela corre. */
function Situacao({
  estado,
  falhaSemMensagem,
}: {
  estado: EstadoDaRodada
  falhaSemMensagem: FalhaSemMensagem
}) {
  const t = useTextos()
  if (estado.fase === 'rodando' || estado.fase === 'ociosa') return null

  if (estado.fase === 'concluida' && !estado.abortada) {
    const falhas = estado.resumo?.failures?.length ?? estado.totais.comFalha
    return (
      <p
        role="status"
        className={cn(
          'flex items-center gap-2 rounded-md px-3 py-2 text-xs',
          falhas > 0 ? 'bg-destructive/10 text-destructive' : 'bg-muted text-foreground',
        )}
      >
        {falhas > 0 ? (
          <AlertTriangle className="size-3.5 shrink-0" />
        ) : (
          <CheckCircle2 className="size-3.5 shrink-0 text-emerald-600 dark:text-emerald-500" />
        )}
        {falhas > 0
          ? t.rodada.situacao.concluidaComFalhas(falhas)
          : t.rodada.situacao.concluidaSemFalhas}
      </p>
    )
  }

  const s = t.rodada.situacao
  // A frase do servidor já é completa ("a rodada parou no primeiro erro: …").
  const causa = estado.erro ? comoFrase(estado.erro) : ''
  const mensagem =
    estado.fase === 'parada'
      ? s.voceParou
      : estado.fase === 'concluida'
        ? causa || s.parouAntesDoFim
        : falhaSemMensagem === 'cortada'
          ? t.rodada.dialogo.conexaoTerminou
          : falhaSemMensagem === 'naoRodou'
            ? t.rodada.dialogo.naoFoiPossivelRodar
            : causa || s.falhou

  return (
    <p
      role="alert"
      className={cn(
        'flex items-center gap-2 rounded-md px-3 py-2 text-xs',
        estado.fase === 'parada' ? 'bg-muted text-foreground' : 'bg-destructive/10 text-destructive',
      )}
    >
      <AlertTriangle className="size-3.5 shrink-0" />
      {mensagem}
    </p>
  )
}
