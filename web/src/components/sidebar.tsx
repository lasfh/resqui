import { memo, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  CornerLeftUp,
  Download,
  FilePlus2,
  FolderPlus,
  Import,
  Info,
  MoreHorizontal,
  Pencil,
  Play,
  Plus,
  Search,
  Settings2,
  Trash2,
} from 'lucide-react'
import { CodegenDialog } from '@/components/codegen-dialog'
import { DescriptionDialog } from '@/components/description-dialog'
import { ExportDialog, type AlvoDaExportacao } from '@/components/export-dialog'
import { FlowList } from '@/components/flow-list'
import { FolderDialog, type FolderPatch } from '@/components/folder-dialog'
import { ImportDialog } from '@/components/import-dialog'
import { Logo } from '@/components/logo'
import { MockGenerateDialog } from '@/components/mock-generate-dialog'
import { MockList } from '@/components/mock-list'
import { RunnerDialog } from '@/components/runner-dialog'
import { ScriptConsole } from '@/components/script-console'
import { ScriptsEditor, type ScriptsEditorProps } from '@/components/scripts-editor'
import { SidebarFooter } from '@/components/sidebar-footer'
import { PromptDialog } from '@/components/prompt-dialog'
import { TestResults } from '@/components/test-results'
import { TreeItem } from '@/components/tree-item'
import { SeloSincronizada, SyncBanner } from '@/components/sync-banner'
import { TrustBanner } from '@/components/trust-banner'
import { Button } from '@/components/ui/button'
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
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { api } from '@/lib/api'
import { markdownParaTexto } from '@/lib/format'
import { aoPedirGeracao, type AbrirGeracao, type PedidoDeGeracao } from '@/lib/abrir-geracao'
import { cadeiaDePastas } from '@/lib/heranca'
import { errosDoScriptDoDono } from '@/lib/resposta-da-aba'
import { useTabs, useWorkspace } from '@/hooks/use-workspace'
import { useTextos, type Textos } from '@/i18n'
import { reportError } from '@/hooks/workspace/feedback'
import { useHerancaDeAuth } from '@/hooks/workspace/use-heranca'
import type { Importado } from '@/lib/portable-types'
import {
  colecaoConfiavel,
  colecaoSomenteLeitura,
  type ConsoleEntry,
  type Folder,
  type RequestModel,
  type ScriptReport,
  type TestResult,
  type TreeNode,
} from '@/lib/types'
import { cn } from '@/lib/utils'

// As peças da rodada que vêm de outras partes da interface. Fora do
// componente, para serem estáveis: as linhas do resultado são memoizadas, e
// uma função nova a cada desenho as redesenharia todas.
const renderTestesDaRodada = (tests: TestResult[], script?: ScriptReport) => (
  <TestResults tests={tests} script={script} />
)
const renderConsoleDaRodada = (entries: ConsoleEntry[]) => <ScriptConsole entries={entries} />

/** A pasta cujas configurações estão abertas; `folder` é nulo enquanto ela carrega. */
interface PastaAberta {
  node: TreeNode
  folder: Folder | null
}

/**
 * O que se vai excluir, copiado na hora do clique: a confirmação continua
 * dizendo a mesma coisa enquanto fecha, com o item já fora da árvore.
 */
interface AlvoDaExclusao {
  tipo: 'colecao' | 'pasta' | 'requisicao'
  id: string
  nome: string
  /** O arquivo de origem, numa coleção sincronizada. */
  arquivo?: string
}

/** As listas que a barra lateral alterna, na ordem em que aparecem. */
const VISOES = ['requisicoes', 'fluxos', 'mocks'] as const
type Visao = (typeof VISOES)[number]

// Guarda a função, e não o texto: o rótulo acompanha a troca de idioma.
const ROTULO_DA_VISAO: Record<Visao, (t: Textos) => string> = {
  requisicoes: (t) => t.comum.termos.requisicoes,
  fluxos: (t) => t.comum.termos.fluxos,
  mocks: (t) => t.navegacao.barraLateral.mocks,
}

/** Filtra a árvore mantendo pastas cujo conteúdo casa com a busca. */
function filterTree(nodes: TreeNode[], term: string): TreeNode[] {
  if (!term) return nodes
  const lower = term.toLowerCase()
  const walk = (list: TreeNode[]): TreeNode[] =>
    list.flatMap((node) => {
      const matches = node.name.toLowerCase().includes(lower)
      const children = node.children ? walk(node.children) : []
      if (matches || children.length > 0) return [{ ...node, children }]
      return []
    })
  return walk(nodes)
}

/** Ids de todas as pastas, para expandir tudo durante uma busca. */
function allFolderIds(nodes: TreeNode[], acc = new Set<string>()): Set<string> {
  for (const node of nodes) {
    if (node.type === 'folder') {
      acc.add(node.id)
      if (node.children) allFolderIds(node.children, acc)
    }
  }
  return acc
}

/** Quais dos ids procurados esta árvore contém. */
function presentesNaArvore(
  nodes: TreeNode[],
  alvos: Set<string>,
  acc = new Set<string>(),
): Set<string> {
  for (const node of nodes) {
    if (alvos.has(node.id)) acc.add(node.id)
    if (node.children?.length) presentesNaArvore(node.children, alvos, acc)
  }
  return acc
}

/**
 * Marca em `acc` toda pasta que contém, em qualquer nível, um dos ids
 * procurados. Devolve se este nível teve alguma ocorrência, que é como o pai
 * descobre que também precisa abrir.
 */
function pastasAte(nodes: TreeNode[], alvos: Set<string>, acc: Set<string>): boolean {
  let achou = false
  for (const node of nodes) {
    if (alvos.has(node.id)) achou = true
    if (node.type === 'folder' && node.children?.length) {
      if (pastasAte(node.children, alvos, acc)) {
        acc.add(node.id)
        achou = true
      }
    }
  }
  return achou
}

/**
 * O editor de scripts da pasta aberta em "Configurar pasta…", com a linha do
 * erro quando a última execução da aba da frente quebrou num script desta
 * pasta. Componente à parte porque lê as abas, que mudam a cada tecla: assim só
 * ele se redesenha, e não a árvore. A resposta traz só o nível e o NOME do
 * dono do script, então o erro só vale se a requisição da aba está dentro
 * desta pasta.
 */
function ScriptsDaPastaAberta({
  pastaId,
  nome,
  ...props
}: Pick<ScriptsEditorProps, 'value' | 'onChange' | 'idPrefix'> & {
  pastaId: string | null
  nome: string | null
}) {
  const { activeTab } = useTabs()
  const { tree, activeCollectionId } = useWorkspace()
  const response = activeTab?.response
  const collectionId = activeTab?.draft.collectionId
  const folderId = activeTab?.draft.folderId
  const t = useTextos()
  const erros = useMemo(() => {
    if (!pastaId || nome === null || collectionId !== activeCollectionId) return undefined
    if (!cadeiaDePastas(tree, folderId)?.includes(pastaId)) return undefined
    return errosDoScriptDoDono(response, 'folder', nome, t)
  }, [pastaId, nome, response, collectionId, folderId, activeCollectionId, tree, t])
  return <ScriptsEditor {...props} nivel="folder" erros={erros} />
}

/**
 * A barra lateral. Das abas ela só precisa saber quais requisições estão
 * abertas e qual está na frente — e as abas mudam a cada tecla digitada num
 * rascunho. Esta casca reduz as abas a esses dois dados, e o conteúdo, que é a
 * árvore inteira, só é redesenhado quando um deles muda.
 */
export function Sidebar({ onOpenSettings }: { onOpenSettings: () => void }) {
  const { tabs, activeTab } = useTabs()
  // A chave em texto evita refazer a conta a cada tecla digitada num rascunho:
  // o que importa é quais requisições estão abertas, não o conteúdo delas.
  const idsAbertos = useMemo(() => tabs.map((t) => t.id).join('\n'), [tabs])

  return (
    <SidebarContent
      onOpenSettings={onOpenSettings}
      idsAbertos={idsAbertos}
      activeRequestId={activeTab?.saved?.id ?? null}
    />
  )
}

const SidebarContent = memo(function SidebarContent({
  onOpenSettings,
  idsAbertos,
  activeRequestId,
}: {
  onOpenSettings: () => void
  /** Os ids das abas abertas, um por linha. */
  idsAbertos: string
  /** A requisição salva que está na aba da frente, para marcá-la na árvore. */
  activeRequestId: string | null
}) {
  const ws = useWorkspace()
  const t = useTextos()
  // Em variável, para as ações dos menus enxergarem a coleção já conferida.
  const colecaoAtiva = ws.activeCollection
  // Coleção sincronizada com um arquivo: o que veio dele não se cria, renomeia,
  // move nem apaga por aqui. As ações somem, e a faixa diz por quê.
  const somenteLeitura = colecaoSomenteLeitura(colecaoAtiva)
  // O gatilho do seletor de coleções: o alvo do foco depois de desvincular.
  const seletorDeColecoes = useRef<HTMLButtonElement>(null)
  const [search, setSearch] = useState('')
  // Requisições, fluxos e mocks são coisas diferentes: o que você manda, o
  // caminho que elas formam e o que alguém recebe. Cada uma tem a sua lista, e
  // a barra alterna entre elas em vez de misturá-las numa árvore só.
  const [visao, setVisao] = useState<Visao>('requisicoes')
  const [expanded, setExpanded] = useState<Set<string>>(new Set())
  const [dragging, setDraggingState] = useState<TreeNode | null>(null)
  const [rootDropActive, setRootDropActive] = useState(false)
  const [rootBannerActive, setRootBannerActive] = useState(false)
  const setDragging = useCallback((node: TreeNode | null) => {
    setDraggingState(node)
    if (node === null) {
      setRootDropActive(false)
      setRootBannerActive(false)
    }
  }, [])

  const [newCollectionOpen, setNewCollectionOpen] = useState(false)
  const [folderPrompt, setFolderPrompt] = useState<{ parentId: string | null } | null>(null)
  const [renaming, setRenaming] = useState<TreeNode | null>(null)
  const [renamingCollection, setRenamingCollection] = useState(false)
  // Qual descrição está aberta: a da coleção ativa ou a de uma pasta da árvore.
  const [descricao, setDescricao] = useState<
    { kind: 'collection' } | { kind: 'folder'; node: TreeNode } | null
  >(null)
  // O rascunho é lido no clique e guardado: `draftOf` não avisa quando muda, e
  // o código gerado é o do que estava na tela quando se pediu.
  const [codigo, setCodigo] = useState<{
    name: string
    requestId: string
    draft: RequestModel | null
  } | null>(null)
  const [importOpen, setImportOpen] = useState(false)
  const [exportAlvo, setExportAlvo] = useState<AlvoDaExportacao | null>(null)
  const [pasta, setPasta] = useState<PastaAberta | null>(null)
  // A rodada aberta: a coleção inteira (folderId nulo) ou uma pasta.
  const [rodada, setRodada] = useState<{ folderId: string | null } | null>(null)
  // O alvo fica depois de fechar: o diálogo ainda o mostra enquanto some.
  const [exclusao, setExclusao] = useState<{ aberta: boolean; alvo: AlvoDaExclusao | null }>({
    aberta: false,
    alvo: null,
  })
  const pedirExclusao = (alvo: AlvoDaExclusao) => setExclusao({ aberta: true, alvo })
  // "Gerar mocks com IA", aberto do menu de uma requisição na árvore, ou
  // pedido de fora pelo canal de lib/abrir-geracao.ts — o botão da lista de
  // mocks e o editor de um mock, que mora numa aba. Guarda a coleção em que
  // abriu: se a ativa mudar com o diálogo aberto, ele continua gravando nela.
  const [geracao, setGeracao] = useState<PedidoDeGeracao | null>(null)

  const abrirGeracao: AbrirGeracao = useCallback(
    (collectionId, alvo, aoAplicar) => setGeracao({ collectionId, alvo, aoAplicar }),
    [],
  )
  useEffect(() => aoPedirGeracao(setGeracao), [])
  const { reloadMocks, reloadMockServer } = ws

  const filtered = useMemo(() => filterTree(ws.tree, search), [ws.tree, search])
  // Durante a busca todas as pastas ficam abertas para revelar os resultados.
  const effectiveExpanded = useMemo(
    () => (search ? allFolderIds(filtered) : expanded),
    [search, filtered, expanded],
  )

  const abertos = useMemo(
    () => new Set(idsAbertos.split('\n').filter(Boolean)),
    [idsAbertos],
  )

  /**
   * Requisições já reveladas na árvore. Sem essa memória, fechar uma pasta à
   * mão duraria até a próxima aba abrir em qualquer lugar: o efeito recalcularia
   * as pastas de todas as abas e a abriria de novo.
   */
  const jaRevelados = useRef(new Set<string>())

  /**
   * Abre as pastas que guardam requisições com aba aberta — no carregamento,
   * quando as abas são restauradas, e a cada aba nova. Só acrescenta, e só
   * pelas requisições ainda não reveladas: depois disso a pasta pode ser
   * fechada à mão e assim continua.
   */
  useEffect(() => {
    // Uma aba de outra coleção não está nesta árvore: fica para quando estiver.
    const novos = new Set(
      [...presentesNaArvore(ws.tree, abertos)].filter((id) => !jaRevelados.current.has(id)),
    )
    if (novos.size === 0) return
    for (const id of novos) jaRevelados.current.add(id)

    const revelar = new Set<string>()
    pastasAte(ws.tree, novos, revelar)
    setExpanded((prev) => {
      const faltando = [...revelar].filter((id) => !prev.has(id))
      // Devolver o mesmo Set corta o ciclo de renderização quando nada mudou.
      return faltando.length === 0 ? prev : new Set([...prev, ...faltando])
    })
  }, [ws.tree, abertos])

  const toggle = (id: string) =>
    setExpanded((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })

  const abrirPasta = (node: TreeNode) => {
    // O diálogo abre antes, com a espera no lugar do formulário: a árvore não
    // traz headers, autenticação nem scripts da pasta.
    setPasta({ node, folder: null })
    api.folders
      .get(node.id)
      .then((folder) => setPasta((atual) => (atual?.node.id === node.id ? { node, folder } : atual)))
      .catch((err: unknown) => {
        setPasta(null)
        reportError(err, t.navegacao.barraLateral.naoFoiPossivelAbrirPasta)
      })
  }

  // Rejeita no erro, de propósito: o diálogo da pasta fica aberto e mostra a
  // mensagem do servidor, em vez de fechar como se tivesse gravado.
  const salvarPasta = async (id: string, patch: FolderPatch) => {
    await api.folders.update(id, patch)
    await ws.reloadTree()
  }

  // A herança da pasta aberta vem das pastas acima dela e da coleção.
  const herancaDaPasta = useHerancaDeAuth(
    pasta ? ws.activeCollectionId : null,
    pasta?.node.parentId ?? null,
  )

  const aoImportar = async (importado: Importado) => {
    if (importado.tipo === 'colecao') {
      // Sem toast: o que entrou e os avisos ficam no diálogo, que só fecha
      // quando a pessoa quer, e dá para lê-los e copiá-los.
      await ws.reloadCollections()
      ws.selectCollection(importado.result.collection.id)
    } else if (importado.tipo === 'ambiente') {
      if (importado.collectionId === ws.activeCollectionId) await ws.reloadEnvironments()
    } else {
      ws.applyGlobals(importado.result.globals.variables ?? [])
    }
  }

  const { reloadCollections, reloadEnvironments, reloadGlobals } = ws
  const aoTerminarRodada = useCallback(
    ({ variaveisAlteradas }: { variaveisAlteradas: boolean }) => {
      // Só com "manter valores" ligado a rodada grava variáveis; sem isso, o
      // que está em memória continua valendo.
      if (!variaveisAlteradas) return
      void reloadCollections()
      void reloadEnvironments()
      void reloadGlobals()
    },
    [reloadCollections, reloadEnvironments, reloadGlobals],
  )

  // A coleção sincronizada é cópia de um arquivo do projeto: a confirmação diz
  // que o arquivo fica.
  const alvoDaExclusao = exclusao.alvo
  const consequenciaDaExclusao =
    alvoDaExclusao &&
    (alvoDaExclusao.arquivo
      ? t.nucleo.sincronizada.excluirDescricao(alvoDaExclusao.arquivo)
      : t.navegacao.exclusao[alvoDaExclusao.tipo])

  return (
    <aside className="bg-sidebar text-sidebar-foreground flex h-full w-full flex-col border-r">
      <div className="flex h-11 shrink-0 items-center gap-2 border-b px-3">
        <Logo className="text-primary size-5 shrink-0" />
        <h1 className="text-[15px] font-semibold tracking-tight">Resqui</h1>
        <Button
          variant="ghost"
          size="icon-xs"
          className="ml-auto"
          onClick={onOpenSettings}
          aria-label={t.comum.termos.configuracoes}
          title={t.comum.termos.configuracoes}
        >
          <Settings2 className="size-4" />
        </Button>
      </div>

      <div className="flex flex-col gap-2 border-b p-2">
        <div className="flex items-center gap-1.5">
          <Select
            value={ws.activeCollectionId ?? ''}
            onValueChange={(v) => ws.selectCollection(v)}
            disabled={ws.collections.length === 0}
          >
            {/* @container: o selo de coleção sincronizada encolhe para o ícone
                enquanto o seletor não é bem largo (SeloSincronizada). */}
            <SelectTrigger ref={seletorDeColecoes} size="sm" className="@container min-w-0 flex-1">
              <SelectValue placeholder={t.navegacao.barraLateral.nenhumaColecao} />
            </SelectTrigger>
            <SelectContent>
              {ws.collections.map((c) => (
                <SelectItem key={c.id} value={c.id}>
                  <span className="truncate">{c.name}</span>
                  {c.source && <SeloSincronizada arquivo={c.source.path} className="ml-1.5" />}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                variant="outline"
                size="icon-sm"
                aria-label={t.navegacao.barraLateral.acoesDaColecao}
                title={t.navegacao.barraLateral.acoesDaColecao}
              >
                <MoreHorizontal className="size-4" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={() => setNewCollectionOpen(true)}>
                <Plus /> {t.navegacao.barraLateral.novaColecao}
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => setImportOpen(true)}>
                <Import /> {t.comum.acoes.importarReticencias}
              </DropdownMenuItem>
              {colecaoAtiva && (
                <>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem onSelect={() => setRodada({ folderId: null })}>
                    <Play /> {t.navegacao.barraLateral.executarColecao}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    onSelect={() =>
                      setExportAlvo({
                        tipo: 'colecao',
                        id: colecaoAtiva.id,
                        nome: colecaoAtiva.name,
                        environments: ws.environments,
                      })
                    }
                  >
                    <Download /> {t.comum.acoes.exportarReticencias}
                  </DropdownMenuItem>
                  {!somenteLeitura && (
                    <DropdownMenuItem onSelect={() => setRenamingCollection(true)}>
                      <Pencil /> {t.navegacao.barraLateral.renomearColecao}
                    </DropdownMenuItem>
                  )}
                  <DropdownMenuItem onSelect={() => setDescricao({ kind: 'collection' })}>
                    <Info /> {t.navegacao.barraLateral.descricaoDaColecao}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    variant="destructive"
                    onSelect={() =>
                      pedirExclusao({
                        tipo: 'colecao',
                        id: colecaoAtiva.id,
                        nome: colecaoAtiva.name,
                        arquivo: colecaoAtiva.source?.path,
                      })
                    }
                  >
                    <Trash2 /> {t.navegacao.barraLateral.excluirColecao}
                  </DropdownMenuItem>
                </>
              )}
            </DropdownMenuContent>
          </DropdownMenu>
        </div>

        {colecaoAtiva && !colecaoConfiavel(colecaoAtiva) && (
          <TrustBanner
            nome={colecaoAtiva.name}
            onTrust={() => ws.trustCollection(colecaoAtiva.id)}
          />
        )}

        {colecaoAtiva?.source && (
          <SyncBanner
            nome={colecaoAtiva.name}
            arquivo={colecaoAtiva.source.path}
            onUnlink={() => ws.unlinkCollection(colecaoAtiva.id)}
            // A faixa some com a coleção desvinculada, e o foco que estava no
            // botão dela iria para o <body>: vai para o seletor de coleções.
            onDesvinculada={() => seletorDeColecoes.current?.focus()}
          />
        )}

        {ws.activeCollection?.description && (
          <button
            type="button"
            onClick={() => setDescricao({ kind: 'collection' })}
            title={t.navegacao.barraLateral.verDescricaoDaColecao}
            className="text-muted-foreground hover:text-foreground hover:bg-accent/60 flex items-start gap-1.5 rounded-md px-1.5 py-1 text-left text-xs transition-colors"
          >
            <Info className="mt-px size-3.5 shrink-0" />
            <span className="line-clamp-2">
              {markdownParaTexto(ws.activeCollection.description)}
            </span>
          </button>
        )}

        {ws.activeCollectionId && (
          <div className="bg-muted/60 flex items-center gap-1 rounded-md p-0.5">
            {VISOES.map((v) => (
              <button
                key={v}
                type="button"
                onClick={() => setVisao(v)}
                aria-pressed={visao === v}
                title={ROTULO_DA_VISAO[v](t)}
                className={cn(
                  // flex-auto: cada uma parte da largura do próprio texto, e só a
                  // sobra é dividida. min-w-0 + truncate: numa barra ainda mais
                  // estreita as três cabem, cortadas, em vez de "Mocks" sair dela.
                  'min-w-0 flex-auto truncate rounded px-1.5 py-1 text-xs transition-colors',
                  visao === v
                    ? 'bg-background shadow-xs font-medium'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                {ROTULO_DA_VISAO[v](t)}
              </button>
            ))}
          </div>
        )}

        {ws.activeCollectionId && visao === 'requisicoes' && (
          <>
            {!somenteLeitura && (
              <div className="flex items-center gap-1.5">
                <Button
                  variant="outline"
                  size="xs"
                  className="flex-1"
                  onClick={() => ws.openNewRequest(null)}
                  aria-label={t.navegacao.novaRequisicao}
                  title={t.navegacao.novaRequisicao}
                >
                  <FilePlus2 className="size-3.5" /> {t.comum.termos.requisicao}
                </Button>
                <Button
                  variant="outline"
                  size="xs"
                  className="flex-1"
                  onClick={() => setFolderPrompt({ parentId: null })}
                  aria-label={t.navegacao.dialogos.novaPasta}
                  title={t.navegacao.dialogos.novaPasta}
                >
                  <FolderPlus className="size-3.5" /> {t.comum.termos.pasta}
                </Button>
              </div>
            )}

            <div className="relative">
              <Search className="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2" />
              <Input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={t.comum.acoes.buscar}
                className="h-8 pl-8 text-xs"
              />
            </div>
          </>
        )}
      </div>

      {ws.activeCollectionId && visao === 'fluxos' && <FlowList collectionId={ws.activeCollectionId} />}
      {ws.activeCollectionId && visao === 'mocks' && (
        <MockList collectionId={ws.activeCollectionId} />
      )}

      <div
        role="tree"
        aria-label={t.navegacao.barraLateral.conteudoDaColecao}
        hidden={visao !== 'requisicoes' && ws.activeCollectionId !== null}
        onDragOver={(e) => {
          if (!dragging || somenteLeitura) return
          e.preventDefault()
          e.dataTransfer.dropEffect = 'move'
          setRootDropActive(true)
        }}
        onDragLeave={(e) => {
          if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
            setRootDropActive(false)
          }
        }}
        onDrop={(e) => {
          e.preventDefault()
          setRootDropActive(false)
          setRootBannerActive(false)
          if (dragging && !somenteLeitura) {
            const jaUltimoNaRaiz =
              dragging.parentId === null && ws.tree.at(-1)?.id === dragging.id
            if (!jaUltimoNaRaiz) {
              void ws.moveNode(dragging, null, ws.tree.length + 1)
            }
          }
          setDragging(null)
        }}
        className={cnRootDrop(rootDropActive)}
      >
        {!somenteLeitura && dragging !== null && dragging.parentId !== null && (
          <div
            onDragOver={(e) => {
              e.preventDefault()
              e.stopPropagation()
              e.dataTransfer.dropEffect = 'move'
              setRootDropActive(false)
              setRootBannerActive(true)
            }}
            onDragLeave={(e) => {
              if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
                setRootBannerActive(false)
              }
            }}
            onDrop={(e) => {
              e.preventDefault()
              e.stopPropagation()
              setRootDropActive(false)
              setRootBannerActive(false)
              void ws.moveNode(dragging, null, 1)
              setDragging(null)
            }}
            className={cn(
              'sticky top-0 z-20 mb-1.5 flex items-center justify-center gap-1.5 rounded-md border border-dashed px-2 py-1.5 text-xs font-medium transition-colors',
              rootBannerActive
                ? 'border-primary bg-primary/15 text-primary'
                : 'border-muted-foreground/40 bg-background/95 text-muted-foreground',
            )}
          >
            <CornerLeftUp className="size-3.5 shrink-0" aria-hidden />
            <span className="truncate">{t.navegacao.arvore.soltarNaRaiz}</span>
          </div>
        )}
        {!ws.activeCollectionId ? (
          <EmptyState
            title={t.navegacao.barraLateral.semColecaoTitulo}
            hint={t.navegacao.barraLateral.semColecaoDica}
            action={
              <>
                <Button size="sm" onClick={() => setNewCollectionOpen(true)}>
                  <Plus /> {t.navegacao.barraLateral.novaColecao}
                </Button>
                <Button size="sm" variant="ghost" onClick={() => setImportOpen(true)}>
                  <Import /> {t.comum.acoes.importarReticencias}
                </Button>
              </>
            }
          />
        ) : ws.loadingTree && ws.tree.length === 0 ? (
          <p className="text-muted-foreground p-4 text-center text-sm">{t.comum.mensagens.carregando}</p>
        ) : filtered.length === 0 ? (
          <EmptyState
            title={search ? t.navegacao.barraLateral.nadaEncontrado : t.navegacao.barraLateral.colecaoVazia}
            hint={
              search
                ? undefined
                : somenteLeitura
                  ? // Criar está escondido: o que falta está no arquivo.
                    t.nucleo.sincronizada.semOperacoes
                  : t.navegacao.barraLateral.colecaoVaziaDica
            }
          />
        ) : (
          filtered.map((node) => (
            <TreeItem
              key={node.id}
              node={node}
              depth={0}
              fullTree={ws.tree}
              emBusca={Boolean(search)}
              activeRequestId={activeRequestId}
              somenteLeitura={somenteLeitura}
              expanded={effectiveExpanded}
              onToggle={toggle}
              dragging={dragging}
              setDragging={setDragging}
              onOpenRequest={(id) => void ws.openRequest(id)}
              onNewRequest={(folderId) => ws.openNewRequest(folderId)}
              onNewFolder={(parentId) => setFolderPrompt({ parentId })}
              onRename={(n) => setRenaming(n)}
              onDescription={(n) => setDescricao({ kind: 'folder', node: n })}
              onDelete={(n) =>
                pedirExclusao({ tipo: n.type === 'folder' ? 'pasta' : 'requisicao', id: n.id, nome: n.name })
              }
              onDuplicate={(id) => void ws.duplicateRequest(id)}
              onGenerateCode={(n) =>
                setCodigo({ name: n.name, requestId: n.id, draft: ws.draftOf(n.id) ?? null })
              }
              onGenerateMock={(n) => {
                if (ws.activeCollectionId) abrirGeracao(ws.activeCollectionId, { requestIds: [n.id] })
              }}
              onFolderSettings={abrirPasta}
              onRunFolder={(id) => setRodada({ folderId: id })}
              onMove={(n, target, pos) => void ws.moveNode(n, target, pos)}
            />
          ))
        )}
      </div>

      <SidebarFooter />

      <PromptDialog
        open={newCollectionOpen}
        onOpenChange={setNewCollectionOpen}
        title={t.navegacao.barraLateral.novaColecao}
        label={t.comum.campos.nome}
        confirmLabel={t.comum.acoes.criar}
        onConfirm={(name) => void ws.createCollection(name)}
      />

      <PromptDialog
        open={folderPrompt !== null}
        onOpenChange={(open) => !open && setFolderPrompt(null)}
        title={t.navegacao.dialogos.novaPasta}
        label={t.comum.campos.nome}
        confirmLabel={t.comum.acoes.criar}
        onConfirm={(name) => void ws.createFolder(folderPrompt?.parentId ?? null, name)}
      />

      <PromptDialog
        open={renaming !== null}
        onOpenChange={(open) => !open && setRenaming(null)}
        title={
          renaming?.type === 'folder'
            ? t.navegacao.dialogos.renomearPasta
            : t.navegacao.dialogos.renomearRequisicao
        }
        label={t.comum.campos.nome}
        initialValue={renaming?.name ?? ''}
        onConfirm={(name) => {
          if (!renaming) return
          if (renaming.type === 'folder') void ws.renameFolder(renaming.id, name)
          else void ws.renameRequest(renaming.id, name)
        }}
      />

      <PromptDialog
        open={renamingCollection}
        onOpenChange={setRenamingCollection}
        title={t.navegacao.barraLateral.renomearColecao}
        label={t.comum.campos.nome}
        initialValue={ws.activeCollection?.name ?? ''}
        onConfirm={(name) => {
          if (ws.activeCollectionId) void ws.renameCollection(ws.activeCollectionId, name)
        }}
      />

      <CodegenDialog
        open={codigo !== null}
        onOpenChange={(open) => !open && setCodigo(null)}
        name={codigo?.name ?? ''}
        requestId={codigo?.requestId ?? null}
        draft={codigo?.draft ?? null}
        environments={ws.environments}
        environmentId={ws.activeEnvironmentId}
      />

      <ImportDialog
        open={importOpen}
        onOpenChange={setImportOpen}
        collections={ws.collections}
        collectionId={ws.activeCollectionId}
        onImported={(i) => void aoImportar(i)}
        onDraft={(request) => {
          // Sem coleção não há onde abrir o rascunho. O erro volta para o
          // diálogo, que marca o item como não importado em vez de dizer que
          // abriu uma aba que não existe.
          if (ws.openDraft(request) === null) {
            throw new Error(t.nucleo.workspace.crieOuSelecioneColecao)
          }
        }}
      />

      <ExportDialog
        open={exportAlvo !== null}
        onOpenChange={(open) => !open && setExportAlvo(null)}
        alvo={exportAlvo}
      />

      <FolderDialog
        // A chave recomeça o rascunho a cada pasta aberta e quando ela chega
        // do servidor: o formulário nasce do que o GET devolveu.
        key={pasta ? `${pasta.node.id}:${pasta.folder ? 'pronta' : 'carregando'}` : 'fechado'}
        open={pasta !== null}
        onOpenChange={(open) => !open && setPasta(null)}
        folder={pasta?.folder ?? null}
        heranca={herancaDaPasta}
        environmentId={ws.activeEnvironmentId ?? undefined}
        onSave={(patch) => (pasta ? salvarPasta(pasta.node.id, patch) : undefined)}
        scripts={(p) => (
          // O editor de scripts ocupa a altura do pai: sem uma altura aqui ele
          // sumiria dentro do diálogo.
          <div className="h-[26rem] min-h-0">
            <ScriptsDaPastaAberta
              pastaId={pasta?.node.id ?? null}
              nome={pasta?.folder?.name ?? null}
              value={p.value}
              onChange={p.onChange}
              idPrefix={p.idPrefix}
            />
          </div>
        )}
      />

      {ws.activeCollectionId && ws.activeCollection && (
        <RunnerDialog
          open={rodada !== null}
          onOpenChange={(open) => {
            if (!open) setRodada(null)
          }}
          collection={{ id: ws.activeCollectionId, name: ws.activeCollection.name }}
          folderId={rodada?.folderId ?? null}
          tree={ws.tree}
          environments={ws.environments}
          environmentId={ws.activeEnvironmentId}
          onFinished={aoTerminarRodada}
          renderTests={renderTestesDaRodada}
          renderConsole={renderConsoleDaRodada}
        />
      )}

      <DescriptionDialog
        open={descricao !== null}
        onOpenChange={(open) => !open && setDescricao(null)}
        title={
          descricao?.kind === 'folder'
            ? t.navegacao.descricao.titulo(descricao.node.name)
            : t.navegacao.descricao.titulo(ws.activeCollection?.name ?? '')
        }
        hint={somenteLeitura ? t.nucleo.sincronizada.acaoBloqueada : undefined}
        value={
          (descricao?.kind === 'folder'
            ? descricao.node.description
            : ws.activeCollection?.description) ?? ''
        }
        // A descrição de uma coleção sincronizada (e das pastas dela) vem do
        // arquivo: dá para ler, não para editar.
        somenteLeitura={somenteLeitura}
        onSave={(texto) => {
          if (descricao?.kind === 'folder') void ws.setFolderDescription(descricao.node.id, texto)
          else if (ws.activeCollectionId) void ws.setCollectionDescription(ws.activeCollectionId, texto)
        }}
      />

      {geracao && (
        <MockGenerateDialog
          open
          onOpenChange={(aberto) => !aberto && setGeracao(null)}
          collectionId={geracao.collectionId}
          inicial={geracao.alvo}
          onAplicado={(aplicado) => {
            void reloadMocks()
            void reloadMockServer()
            geracao.aoAplicar?.(aplicado)
          }}
        />
      )}

      <AlertDialog
        open={exclusao.aberta}
        onOpenChange={(aberta) => setExclusao((atual) => ({ ...atual, aberta }))}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {alvoDaExclusao && t.navegacao.exclusao.titulo(alvoDaExclusao.tipo, alvoDaExclusao.nome)}
            </AlertDialogTitle>
            <AlertDialogDescription>{consequenciaDaExclusao}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t.comum.acoes.cancelar}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => {
                // O diálogo se fecha sozinho no clique.
                if (!alvoDaExclusao) return
                const { tipo, id } = alvoDaExclusao
                if (tipo === 'colecao') void ws.deleteCollection(id)
                else if (tipo === 'pasta') void ws.deleteFolder(id)
                else void ws.deleteRequest(id)
              }}
            >
              {t.comum.acoes.excluir}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </aside>
  )
})

function cnRootDrop(active: boolean) {
  return `flex-1 overflow-y-auto p-1.5 ${active ? 'bg-primary/5 ring-primary/30 ring-1 ring-inset' : ''}`
}

function EmptyState({
  title,
  hint,
  action,
}: {
  title: string
  hint?: string
  action?: React.ReactNode
}) {
  return (
    <div className="flex flex-col items-center gap-2 px-4 py-10 text-center">
      <p className="text-sm font-medium">{title}</p>
      {hint && <p className="text-muted-foreground text-xs">{hint}</p>}
      {action}
    </div>
  )
}
