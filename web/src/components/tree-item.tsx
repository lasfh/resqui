import { useId, useState } from 'react'
import {
  ArrowDown,
  ArrowUp,
  ChevronRight,
  CodeXml,
  Copy,
  CornerLeftUp,
  FilePlus2,
  FolderPlus,
  Info,
  MoreHorizontal,
  Pencil,
  Play,
  SlidersHorizontal,
  Sparkles,
  Trash2,
} from 'lucide-react'
import { MethodBadge } from '@/components/method-badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { useTextos } from '@/i18n'
import { markdownParaTexto } from '@/lib/format'
import {
  acoesDaRequisicao,
  calcularDestinoDoMovimento,
  destinoDoDeslocamento,
  destinoParaRaiz,
  podeSoltarNo,
  zonaDeSoltura,
  type ZonaDeSoltura,
} from '@/lib/tree'
import type { TreeNode } from '@/lib/types'
import { cn } from '@/lib/utils'

export interface TreeItemHandlers {
  onOpenRequest: (id: string) => void
  onNewRequest: (folderId: string | null) => void
  onNewFolder: (parentId: string | null) => void
  onRename: (node: TreeNode) => void
  /** Abre a descrição da pasta para leitura e edição. */
  onDescription: (node: TreeNode) => void
  onDelete: (node: TreeNode) => void
  onDuplicate: (id: string) => void
  /** Gera o código equivalente à requisição, para rodar fora do resqui. */
  onGenerateCode: (node: TreeNode) => void
  /**
   * Abre "Gerar mocks com IA" com a requisição marcada. Vale também numa
   * coleção sincronizada: as requisições vêm do arquivo, mas os mocks são da
   * pessoa. Sem ela, o item não aparece.
   */
  onGenerateMock?: (node: TreeNode) => void
  /** Abre as configurações da pasta: headers, autenticação e scripts. */
  onFolderSettings: (node: TreeNode) => void
  /** Abre a rodada de coleção com a pasta como escopo. */
  onRunFolder: (folderId: string) => void
  onMove: (node: TreeNode, targetFolderId: string | null, position: number) => void
}

/** Se a pasta tem alguma requisição, em qualquer profundidade: só então rodá-la faz algo. */
function temRequisicao(node: TreeNode): boolean {
  return (node.children ?? []).some((c) => c.type === 'request' || temRequisicao(c))
}

interface TreeItemProps extends TreeItemHandlers {
  node: TreeNode
  depth: number
  /** Árvore completa da coleção, usada para calcular posições reais mesmo em busca. */
  fullTree?: TreeNode[]
  /** Indica se há filtro de busca ativo (oculta ações de deslocamento entre irmãos filtrados). */
  emBusca?: boolean
  activeRequestId: string | null
  /**
   * A coleção é sincronizada com um arquivo: pastas e requisições vêm dele, e
   * aqui não se criam, renomeiam, duplicam, movem nem apagam. Abrir, gerar
   * código, gerar mock com IA, ler a descrição e executar a pasta continuam.
   */
  somenteLeitura?: boolean
  expanded: Set<string>
  onToggle: (id: string) => void
  /** Nó sendo arrastado no momento, compartilhado por toda a árvore. */
  dragging: TreeNode | null
  setDragging: (node: TreeNode | null) => void
}

/** Quanto da descrição cabe num tooltip do sistema sem virar um paredão. */
const LIMITE_DO_TOOLTIP = 300

function resumo(texto: string) {
  const limpo = markdownParaTexto(texto)
  return limpo.length > LIMITE_DO_TOOLTIP ? `${limpo.slice(0, LIMITE_DO_TOOLTIP)}…` : limpo
}

/** Linha da árvore: pasta expansível ou requisição. */
export function TreeItem({
  node,
  depth,
  fullTree = [],
  emBusca = false,
  activeRequestId,
  somenteLeitura = false,
  expanded,
  onToggle,
  dragging,
  setDragging,
  ...handlers
}: TreeItemProps) {
  const t = useTextos()
  const [dropZone, setDropZone] = useState<ZonaDeSoltura | null>(null)
  // O motivo de o menu ter menos ações numa coleção sincronizada: num menu, o
  // leitor de tela só anda pelos itens, e um texto solto nunca é lido. Ligado
  // ao menu como descrição, ele é anunciado ao abrir.
  const idDoMotivo = useId()
  const isFolder = node.type === 'folder'
  const isOpen = expanded.has(node.id)
  const isActive = node.type === 'request' && node.id === activeRequestId
  const isDraggingThis = dragging?.id === node.id

  const moverCima = !somenteLeitura && !emBusca ? destinoDoDeslocamento(fullTree, node, -1) : null
  const moverBaixo = !somenteLeitura && !emBusca ? destinoDoDeslocamento(fullTree, node, 1) : null
  const moverRaiz = !somenteLeitura ? destinoParaRaiz(fullTree, node, false) : null
  const temAcoesDeOrdem = moverCima !== null || moverBaixo !== null || moverRaiz !== null

  const calcularZona = (e: React.DragEvent<HTMLDivElement>): ZonaDeSoltura => {
    const rect = e.currentTarget.getBoundingClientRect()
    const ratioY = rect.height > 0 ? (e.clientY - rect.top) / rect.height : 0.5
    return zonaDeSoltura(isFolder, ratioY)
  }

  const handleDrop = (e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault()
    e.stopPropagation()
    const zona = dropZone ?? calcularZona(e)
    setDropZone(null)
    if (!somenteLeitura && dragging) {
      const destino = calcularDestinoDoMovimento(fullTree, dragging, node, zona)
      if (destino) {
        handlers.onMove(dragging, destino.targetFolderId, destino.position)
        if (zona === 'inside' && isFolder && !isOpen) {
          onToggle(node.id)
        }
      }
    }
    setDragging(null)
  }

  return (
    <div>
      <div
        role="treeitem"
        aria-expanded={isFolder ? isOpen : undefined}
        aria-selected={isActive}
        tabIndex={0}
        draggable={!somenteLeitura}
        onDragStart={(e) => {
          if (somenteLeitura) return
          e.stopPropagation()
          e.dataTransfer.effectAllowed = 'move'
          setDragging(node)
        }}
        onDragEnd={() => {
          setDragging(null)
          setDropZone(null)
        }}
        onDragOver={(e) => {
          if (somenteLeitura || !podeSoltarNo(dragging, node) || !dragging) return
          const zona = calcularZona(e)
          if (!calcularDestinoDoMovimento(fullTree, dragging, node, zona)) {
            setDropZone(null)
            return
          }
          e.preventDefault()
          e.stopPropagation()
          e.dataTransfer.dropEffect = 'move'
          if (dropZone !== zona) setDropZone(zona)
        }}
        onDragLeave={(e) => {
          if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
            setDropZone(null)
          }
        }}
        onDrop={handleDrop}
        onClick={() => (isFolder ? onToggle(node.id) : handlers.onOpenRequest(node.id))}
        onKeyDown={(e) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault()
            if (isFolder) onToggle(node.id)
            else handlers.onOpenRequest(node.id)
          }
        }}
        style={{ paddingLeft: `${depth * 12 + 6}px` }}
        className={cn(
          'group relative flex h-7 cursor-pointer items-center gap-1.5 rounded-md pr-1 text-sm outline-none',
          'hover:bg-accent/60 focus-visible:ring-ring/50 focus-visible:ring-2',
          isActive && 'bg-accent text-accent-foreground font-medium',
          isDraggingThis && 'opacity-50',
          dropZone === 'inside' && 'bg-primary/15 ring-primary/50 ring-1',
        )}
      >
        {dropZone === 'before' && (
          <span
            aria-hidden
            className="bg-primary pointer-events-none absolute inset-x-1 top-0 z-10 h-0.5 rounded-full"
          />
        )}
        {dropZone === 'after' && (
          <span
            aria-hidden
            className="bg-primary pointer-events-none absolute inset-x-1 bottom-0 z-10 h-0.5 rounded-full"
          />
        )}
        {isFolder ? (
          <ChevronRight
            className={cn('text-muted-foreground size-3.5 shrink-0 transition-transform', isOpen && 'rotate-90')}
          />
        ) : (
          <span className="w-3.5 shrink-0" />
        )}

        {isFolder ? (
          <span className="truncate">{node.name}</span>
        ) : (
          <>
            <MethodBadge method={node.method ?? 'GET'} className="w-9 text-right" />
            <span className="truncate">{node.name}</span>
          </>
        )}

        {isFolder && node.description && (
          <Button
            variant="ghost"
            size="icon-xs"
            onClick={(e) => {
              e.stopPropagation()
              handlers.onDescription(node)
            }}
            aria-label={t.navegacao.arvore.descricaoDe(node.name)}
            title={resumo(node.description)}
            className="text-muted-foreground hover:text-foreground ml-auto size-5 shrink-0"
          >
            <Info className="size-3.5" />
          </Button>
        )}

        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="ghost"
              size="icon-xs"
              onClick={(e) => e.stopPropagation()}
              aria-label={t.navegacao.arvore.acoesDe(node.name)}
              title={t.navegacao.arvore.acoesDe(node.name)}
              className={cn(
                'text-muted-foreground size-5 opacity-0 group-hover:opacity-100 focus-visible:opacity-100 data-[state=open]:opacity-100',
                !(isFolder && node.description) && 'ml-auto',
              )}
            >
              <MoreHorizontal className="size-3.5" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent
            align="end"
            onClick={(e) => e.stopPropagation()}
            aria-describedby={somenteLeitura ? idDoMotivo : undefined}
          >
            {isFolder && !somenteLeitura && (
              <>
                <DropdownMenuItem onSelect={() => handlers.onNewRequest(node.id)}>
                  <FilePlus2 /> {t.navegacao.novaRequisicao}
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={() => handlers.onNewFolder(node.id)}>
                  <FolderPlus /> {t.navegacao.arvore.novaSubpasta}
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem onSelect={() => handlers.onFolderSettings(node)}>
                  <SlidersHorizontal /> {t.navegacao.arvore.configurarPasta}
                </DropdownMenuItem>
              </>
            )}
            {isFolder && temRequisicao(node) && (
              <DropdownMenuItem onSelect={() => handlers.onRunFolder(node.id)}>
                <Play /> {t.navegacao.arvore.executarPasta}
              </DropdownMenuItem>
            )}
            {isFolder && !somenteLeitura && <DropdownMenuSeparator />}
            {!isFolder &&
              acoesDaRequisicao(somenteLeitura, Boolean(handlers.onGenerateMock)).map((acao) =>
                acao === 'duplicar' ? (
                  <DropdownMenuItem key={acao} onSelect={() => handlers.onDuplicate(node.id)}>
                    <Copy /> {t.comum.acoes.duplicar}
                  </DropdownMenuItem>
                ) : acao === 'gerarCodigo' ? (
                  <DropdownMenuItem key={acao} onSelect={() => handlers.onGenerateCode(node)}>
                    <CodeXml /> {t.navegacao.arvore.gerarCodigo}
                  </DropdownMenuItem>
                ) : (
                  <DropdownMenuItem key={acao} onSelect={() => handlers.onGenerateMock?.(node)}>
                    <Sparkles /> {t.navegacao.arvore.gerarMockComIA}
                  </DropdownMenuItem>
                ),
              )}
            {temAcoesDeOrdem && (
              <>
                <DropdownMenuSeparator />
                {moverCima && (
                  <DropdownMenuItem
                    onSelect={() => handlers.onMove(node, moverCima.targetFolderId, moverCima.position)}
                  >
                    <ArrowUp /> {t.navegacao.arvore.moverParaCima}
                  </DropdownMenuItem>
                )}
                {moverBaixo && (
                  <DropdownMenuItem
                    onSelect={() => handlers.onMove(node, moverBaixo.targetFolderId, moverBaixo.position)}
                  >
                    <ArrowDown /> {t.navegacao.arvore.moverParaBaixo}
                  </DropdownMenuItem>
                )}
                {moverRaiz && (
                  <DropdownMenuItem
                    onSelect={() => handlers.onMove(node, moverRaiz.targetFolderId, moverRaiz.position)}
                  >
                    <CornerLeftUp /> {t.navegacao.arvore.moverParaRaiz}
                  </DropdownMenuItem>
                )}
              </>
            )}
            {!somenteLeitura && (
              <DropdownMenuItem onSelect={() => handlers.onRename(node)}>
                <Pencil /> {t.comum.acoes.renomear}
              </DropdownMenuItem>
            )}
            {/* Só onde não há "Configurar pasta…", que também a edita. */}
            {isFolder && somenteLeitura && (
              <DropdownMenuItem onSelect={() => handlers.onDescription(node)}>
                <Info /> {t.comum.campos.descricao}
              </DropdownMenuItem>
            )}
            {!somenteLeitura && (
              <DropdownMenuItem variant="destructive" onSelect={() => handlers.onDelete(node)}>
                <Trash2 /> {t.comum.acoes.excluir}
              </DropdownMenuItem>
            )}
            {somenteLeitura && (
              <>
                <DropdownMenuSeparator />
                <p
                  id={idDoMotivo}
                  role="none"
                  className="text-muted-foreground max-w-56 px-2 py-1.5 text-[11px] leading-snug"
                >
                  {t.nucleo.sincronizada.acaoBloqueada}
                </p>
              </>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>

      {isFolder && isOpen && (
        <div role="group">
          {node.children?.length ? (
            node.children.map((child) => (
              <TreeItem
                key={child.id}
                node={child}
                depth={depth + 1}
                fullTree={fullTree}
                emBusca={emBusca}
                activeRequestId={activeRequestId}
                somenteLeitura={somenteLeitura}
                expanded={expanded}
                onToggle={onToggle}
                dragging={dragging}
                setDragging={setDragging}
                {...handlers}
              />
            ))
          ) : (
            <p
              className="text-muted-foreground py-1 text-xs italic"
              style={{ paddingLeft: `${(depth + 1) * 12 + 24}px` }}
            >
              {t.navegacao.arvore.pastaVazia}
            </p>
          )}
        </div>
      )}
    </div>
  )
}
