/**
 * Hooks compartilhados entre o diálogo "Gerar mocks com IA" e o chat da aba IA.
 * Separados dos componentes para preservar o Fast Refresh do Vite.
 */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useWorkspace } from '@/hooks/use-workspace'
import { textos, type Textos } from '@/i18n'
import { api } from '@/lib/api'
import { ErroDaIA, apiIA } from '@/lib/api-ia'
import { apiServicos, servicosIndisponiveis } from '@/lib/api-servicos'
import { pedidoDeGeracao, type AlvoInicial, type EscolhaDaGeracao, type EstadoDaGeracao } from '@/lib/geracao'
import { mensagemDoErro } from '@/lib/geracao-acoes'
import type { AIStatus, MockGenerationPreview, MockGenerationRequest } from '@/lib/ia-types'
import { caminhoDaURL, mesmaRota } from '@/lib/mock-codigo'
import type { ServiceWithStatus } from '@/lib/servicos-types'
import { requisicoesDaArvore, type RequisicaoDisponivel } from '@/lib/tree'
import { mockComCodigo, type Mock, type TreeNode } from '@/lib/types'

/** Máximo de requisições lidas ao procurar a dona de uma rota. */
const MAX_PROCURA_DE_ROTA = 40

const mensagemDe = mensagemDoErro

/**
 * Lê árvore, mocks e seed da coleção pelo id (sem depender da coleção ativa no
 * workspace). Usa o estado do workspace como fallback inicial enquanto carrega.
 */
export function useColecaoDoDialogo(collectionId: string) {
  const ws = useWorkspace()
  const [lidos, setLidos] = useState<{ tree: TreeNode[] | null; mocks: Mock[] | null; seed: string | null }>({
    tree: null,
    mocks: null,
    seed: null,
  })
  const [leitura, setLeitura] = useState(0)

  useEffect(() => {
    let vivo = true
    Promise.all([
      api.collections.tree(collectionId).catch(() => null),
      api.mocks.list(collectionId).catch(() => null),
      api.mockServer
        .get(collectionId)
        .then((s) => s.seed ?? '')
        .catch(() => null),
    ]).then(([tree, mocks, seed]) => {
      if (!vivo) return
      setLidos((atual) => ({
        tree: tree ?? atual.tree,
        mocks: mocks ?? atual.mocks,
        seed: seed ?? atual.seed,
      }))
    })
    return () => {
      vivo = false
    }
  }, [collectionId, ws.tree, ws.mocks, ws.mockServer, leitura])

  const ativa = ws.activeCollectionId === collectionId
  const idsDeRequisicoes = useMemo(
    () => (lidos.tree ? new Set(requisicoesDaArvore(lidos.tree).map((r) => r.id)) : null),
    [lidos.tree],
  )
  const idsDeMocks = useMemo(
    () => (lidos.mocks ? new Set(lidos.mocks.filter((m) => mockComCodigo(m)).map((m) => m.id)) : null),
    [lidos.mocks],
  )
  const mocksDoWorkspace = useMemo(
    () => ws.mocks.filter((m) => m.collectionId === collectionId),
    [ws.mocks, collectionId],
  )
  const reler = useCallback(() => setLeitura((n) => n + 1), [])
  return {
    ativa,
    tree: lidos.tree ?? (ativa && !ws.loadingTree ? ws.tree : []),
    mocks: lidos.mocks ?? mocksDoWorkspace,
    seed:
      ws.mockServer?.collectionId === collectionId ? (ws.mockServer.seed ?? '') : (lidos.seed ?? ''),
    idsDeRequisicoes,
    idsDeMocks,
    reler,
  }
}

/**
 * Lê os serviços da coleção pelo id (sem conteúdo dos arquivos). Retorna lista
 * vazia quando serviços em contêiner não estão disponíveis no servidor.
 */
export function useServicosDoDialogo(collectionId: string, disponiveis: boolean) {
  const ws = useWorkspace()
  const [lista, setLista] = useState<ServiceWithStatus[] | null>(null)
  const [leitura, setLeitura] = useState(0)
  useEffect(() => {
    if (!disponiveis) return
    let vivo = true
    apiServicos
      .list(collectionId)
      .then((l) => vivo && setLista(l))
      .catch((err: unknown) => {
        if (vivo && servicosIndisponiveis(err)) setLista([])
      })
    return () => {
      vivo = false
    }
  }, [collectionId, disponiveis, ws.servicos, leitura])
  const reler = useCallback(() => setLeitura((n) => n + 1), [])
  return { lista: disponiveis ? lista : [], reler }
}

/**
 * Casa a rota de um mock com uma requisição do mesmo método (até
 * `MAX_PROCURA_DE_ROTA` leituras, pois a árvore não traz URLs).
 */
export function useRotaInicial(
  rota: AlvoInicial['rota'],
  requisicoes: RequisicaoDisponivel[],
  marcar: (id: string) => void,
): { procurando: boolean; achou: boolean | null; texto: string } | null {
  const [achou, setAchou] = useState<boolean | null>(null)
  // Executa uma única vez por abertura para não sobrescrever desmarcações manuais.
  const feita = useRef(false)
  const metodo = rota?.method.toUpperCase() ?? ''
  const caminho = rota?.path ?? ''

  useEffect(() => {
    if (!metodo || feita.current || requisicoes.length === 0) return
    const candidatas = requisicoes.filter((r) => r.method.toUpperCase() === metodo).slice(0, MAX_PROCURA_DE_ROTA)
    feita.current = true
    let vivo = true
    let concluida = false
    Promise.all(candidatas.map((r) => api.requests.get(r.id).catch(() => null)))
      .then((lidas) => {
        if (!vivo) return
        concluida = true
        const daRota = lidas.find((r) => r && mesmaRota(caminhoDaURL(r.url), caminho))
        if (daRota) marcar(daRota.id)
        setAchou(Boolean(daRota))
      })
    return () => {
      vivo = false
      // Permite reiniciar se interrompida antes de concluir.
      if (!concluida) feita.current = false
    }
  }, [metodo, caminho, requisicoes, marcar])

  if (!rota) return null
  const semArvore = requisicoes.length === 0
  return {
    procurando: !semArvore && achou === null,
    achou: semArvore ? false : achou,
    texto: `${metodo} ${caminho}`,
  }
}

/**
 * Estado do provedor/modelo de IA em uso. Recarrega ao abrir, via
 * `apiIA.aoMudar`, ou quando o servidor sinaliza `changed` (nesse caso ativa
 * o aviso `mudou` até o próximo envio).
 */
export function useStatusDaIA(t: Textos, ligado = true) {
  const [status, setStatus] = useState<AIStatus | null>(null)
  const [erro, setErro] = useState<string | null>(null)
  const [leitura, setLeitura] = useState(0)
  const [mudou, setMudou] = useState(false)
  useEffect(() => {
    if (!ligado) return
    let vivo = true
    apiIA
      .get()
      .then((s) => {
        if (!vivo) return
        setStatus(s)
        setErro(null)
      })
      .catch((err: unknown) => {
        if (vivo) setErro(mensagemDe(err, t.ia.aba.erroAoCarregar))
      })
    return () => {
      vivo = false
    }
  }, [t, ligado, leitura])
  useEffect(() => (ligado ? apiIA.aoMudar(() => setLeitura((n) => n + 1)) : undefined), [ligado])
  const relerPorMudanca = useCallback(() => {
    setMudou(true)
    setLeitura((n) => n + 1)
  }, [])
  const esquecerMudanca = useCallback(() => setMudou(false), [])
  return { status, erro, mudou, relerPorMudanca, esquecerMudanca }
}

/**
 * Prévia debounced do que será enviado ao provedor. Cancela pedidos anteriores e
 * chama `onMudou` quando o servidor retorna `changed`.
 */
export function usePrevia(
  ligada: boolean,
  collectionId: string,
  escolha: EscolhaDaGeracao,
  pedido: string,
  turnos: EstadoDaGeracao['turnos'],
  idioma: string,
  destino: Pick<MockGenerationRequest, 'provider' | 'model'> | undefined,
  onMudou: () => void,
  consoleDoServico = '',
): { carregando: boolean; previa: MockGenerationPreview | null; erro: string | null; ligada: boolean } {
  // Mantém a prévia anterior visível (marcada como carregando) enquanto refaz.
  const [ultima, setUltima] = useState<{
    de: string
    previa: MockGenerationPreview | null
    erro: string | null
  } | null>(null)
  // Serializa o pedido para comparar por conteúdo e não por referência.
  const chave = JSON.stringify(pedidoDeGeracao(escolha, pedido.trim(), turnos, idioma, destino, consoleDoServico))

  useEffect(() => {
    if (!ligada) return
    const controle = new AbortController()
    const espera = setTimeout(() => {
      apiIA
        .preview(collectionId, JSON.parse(chave), controle.signal)
        .then((p) => setUltima({ de: chave, previa: p, erro: null }))
        .catch((err) => {
          if (err instanceof DOMException && err.name === 'AbortError') return
          setUltima({ de: chave, previa: null, erro: mensagemDe(err, textos().ia.geracao.erroNaPrevia) })
          // Se o destino não mudar após reler, a chave fica igual e não há laço.
          if (err instanceof ErroDaIA && err.kind === 'changed') onMudou()
        })
    }, 400)
    return () => {
      clearTimeout(espera)
      controle.abort()
    }
  }, [ligada, collectionId, chave, onMudou])

  if (!ligada) return { carregando: false, previa: null, erro: null, ligada }
  const carregando = ultima?.de !== chave
  return {
    carregando,
    previa: ultima?.previa ?? null,
    erro: carregando ? null : (ultima?.erro ?? null),
    ligada,
  }
}
