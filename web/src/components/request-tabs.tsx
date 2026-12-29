import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Container, Plus, Server, X } from 'lucide-react'
import { MethodBadge } from '@/components/method-badge'
import { Button } from '@/components/ui/button'
import { useTabs, useWorkspace } from '@/hooks/use-workspace'
import { useTextos } from '@/i18n'
import {
  destinoDoArraste,
  dicaDaAba,
  marcaDeAlterada,
  metodoDaAba,
  mostrarColecoes,
  rotuloDaAba,
  type AlvoDoArraste,
} from '@/lib/barra-de-abas'
import { colecaoDaAba, ehAbaDeMock, ehAbaDeServico } from '@/lib/tabs'
import { colecaoSomenteLeitura } from '@/lib/types'
import { cn } from '@/lib/utils'

/**
 * Barra de abas (requisições, mocks e serviços na ordem do usuário), com
 * reordenação por arraste e teclado. Os índices são sempre os da lista inteira.
 */
export function RequestTabs() {
  const ws = useWorkspace()
  const t = useTextos()
  const { abas, abaAtiva } = useTabs()
  const mostrarColecao = useMemo(() => mostrarColecoes(abas), [abas])
  const [arrastando, setArrastando] = useState<string | null>(null)
  const [alvo, setAlvo] = useState<AlvoDoArraste | null>(null)
  const barra = useRef<HTMLDivElement>(null)

  /**
   * Traz a aba ativa para a vista dentro da barra, que rola de lado
   * (`overflow-x-auto`). `nearest` não rola a página na vertical nem mexe numa
   * aba que já está à vista, e rolar não leva o foco: quem digita no editor
   * continua lá.
   */
  const mostrarAtiva = useCallback(() => {
    barra.current
      ?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')
      ?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [])

  // Quando a ativa muda — o id, e não o objeto, que muda a cada tecla no
  // rascunho —: uma aba aberta além da borda, ou ativada pela lista de mocks,
  // pela árvore ou por Alt+W, ficaria escondida. Fechar OUTRA aba não passa
  // por aqui: quem rolou a barra para fechar abas antigas com o mouse não é
  // levado de volta à ativa a cada uma. Reordenar também não: o foco que
  // acompanha a aba movida a traz para a vista (`moverPorTeclado`).
  //
  // O rótulo também conta: renomear (pela árvore, por exemplo) alarga a aba, e
  // o fim do nome e o X sairiam da vista. Escrever no resto do rascunho não.
  const idDaAtiva = abaAtiva?.id ?? null
  const rotuloDaAtiva = abaAtiva && rotuloDaAba(abaAtiva, t)
  useEffect(() => {
    if (idDaAtiva !== null) mostrarAtiva()
  }, [idDaAtiva, rotuloDaAtiva, mostrarAtiva])

  // E quando a barra muda de tamanho: estreitar a janela (ou o painel do
  // editor que hospeda o Resqui) empurraria a ativa para fora da parte à
  // vista. Enquanto as abas cabem, a barra tem a largura delas e muda a cada
  // aba; aí tudo já está à vista, e `nearest` não mexe em nada.
  useEffect(() => {
    const elemento = barra.current
    if (!elemento || typeof ResizeObserver === 'undefined') return
    const observador = new ResizeObserver(() => mostrarAtiva())
    observador.observe(elemento)
    return () => observador.disconnect()
  }, [mostrarAtiva])

  const encerrarArraste = () => {
    setArrastando(null)
    setAlvo(null)
  }

  /** Converte a posição do cursor no índice final dentro da lista. */
  const soltar = () => {
    if (!arrastando || !alvo) return encerrarArraste()

    const para = destinoDoArraste(
      abas.map((aba) => aba.id),
      arrastando,
      alvo,
    )
    if (para !== null) ws.moveTab(arrastando, para)
    encerrarArraste()
  }

  /**
   * Fecha a aba pelo X. Pelo teclado (Enter ou Espaço no X, que é alcançável
   * por Tab), o foco passa para a aba que ficou no lugar — a vizinha da
   * direita, ou a última —, senão sumiria junto com o X e o próximo Tab
   * recomeçaria do topo da página. Pelo mouse o foco não é de ninguém.
   */
  const fecharPeloX = (tabId: string, indice: number, peloTeclado: boolean) => {
    ws.closeTab(tabId)
    if (!peloTeclado) return
    requestAnimationFrame(() => {
      const ficaram = barra.current?.querySelectorAll<HTMLElement>('[role="tab"]')
      if (ficaram?.length) ficaram[Math.min(indice, ficaram.length - 1)]?.focus()
    })
  }

  /** Move a aba ativa uma posição, para uso com o teclado. */
  const moverPorTeclado = (tabId: string, direcao: -1 | 1) => {
    const de = abas.findIndex((aba) => aba.id === tabId)
    if (de === -1) return
    ws.moveTab(tabId, de + direcao)
    // O foco acompanha a aba movida, senão o próximo atalho agiria em outra.
    // Focar não rola a barra — a aba já tinha o foco e só mudou de lugar —,
    // e na borda da parte à vista ela sairia dela: é trazida de volta.
    requestAnimationFrame(() => {
      const movida = barra.current?.querySelectorAll<HTMLElement>('[role="tab"]')[
        Math.max(0, Math.min(abas.length - 1, de + direcao))
      ]
      movida?.focus()
      movida?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
    })
  }

  return (
    <div className="flex min-w-0 items-center gap-1">
      <div
        ref={barra}
        role="tablist"
        aria-label={t.navegacao.abas.abertas}
        className="flex min-w-0 items-center gap-1 overflow-x-auto"
        onDragOver={(e) => arrastando && e.preventDefault()}
        onDrop={(e) => {
          e.preventDefault()
          soltar()
        }}
      >
        {abas.map((tab, indice) => {
          const active = tab.id === abaAtiva?.id
          const daColecao = ws.collections.find((c) => c.id === colecaoDaAba(tab))
          const colecao = mostrarColecao ? daColecao?.name : undefined
          const rotulo = rotuloDaAba(tab, t)
          const marca = marcaDeAlterada(tab, t, colecaoSomenteLeitura(daColecao))
          const marcaAntes = alvo?.indice === indice && !alvo.depois
          const marcaDepois = alvo?.indice === indice && alvo.depois

          return (
            <div key={tab.id} className="relative flex shrink-0 items-center">
              {marcaAntes && <MarcaDeSolta />}

              <div
                role="tab"
                aria-selected={active}
                tabIndex={0}
                draggable
                onDragStart={(e) => {
                  e.dataTransfer.effectAllowed = 'move'
                  // Alguns navegadores exigem dados no dataTransfer para iniciar.
                  e.dataTransfer.setData('text/plain', tab.id)
                  setArrastando(tab.id)
                }}
                onDragEnd={encerrarArraste}
                onDragOver={(e) => {
                  if (!arrastando) return
                  e.preventDefault()
                  e.dataTransfer.dropEffect = 'move'
                  const caixa = e.currentTarget.getBoundingClientRect()
                  setAlvo({ indice, depois: e.clientX > caixa.left + caixa.width / 2 })
                }}
                onDrop={(e) => {
                  e.preventDefault()
                  e.stopPropagation()
                  soltar()
                }}
                onClick={() => ws.setActiveTabId(tab.id)}
                onKeyDown={(e) => {
                  // Enter e Espaço que sobem do X são dele: tomá-los aqui (com o
                  // preventDefault) cancelaria o clique, e a aba seria ativada
                  // em vez de fechada.
                  if ((e.key === 'Enter' || e.key === ' ') && e.target === e.currentTarget) {
                    e.preventDefault()
                    ws.setActiveTabId(tab.id)
                    return
                  }
                  // Alt + setas reordena; as setas sozinhas seguem rolando a barra.
                  if (e.altKey && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) {
                    e.preventDefault()
                    moverPorTeclado(tab.id, e.key === 'ArrowLeft' ? -1 : 1)
                  }
                }}
                title={dicaDaAba(tab, t, colecao)}
                className={cn(
                  'group flex h-8 cursor-grab items-center gap-1.5 rounded-md border px-2 text-xs outline-none active:cursor-grabbing',
                  // Com o nome da coleção na frente, a aba precisa de mais espaço.
                  colecao ? 'max-w-72' : 'max-w-56',
                  'hover:bg-accent/60 focus-visible:ring-ring/50 focus-visible:ring-2',
                  active ? 'bg-background border-border shadow-xs' : 'border-transparent',
                  arrastando === tab.id && 'opacity-40',
                )}
              >
                {ehAbaDeServico(tab) ? (
                  // O serviço não tem verbo: o ícone dele ocupa o lugar do selo,
                  // com o nome para quem ouve.
                  <span
                    role="img"
                    aria-label={t.servicos.abas.servico}
                    className="text-muted-foreground flex shrink-0 items-center"
                  >
                    <Container className="size-3.5" />
                  </span>
                ) : (
                  <MethodBadge method={metodoDaAba(tab)} />
                )}
                {ehAbaDeMock(tab) && (
                  // O ícone diz "mock" a quem vê; o nome, a quem ouve. Vem logo
                  // depois do selo para o leitor de tela anunciar "GET Mock …".
                  <span
                    role="img"
                    aria-label={t.navegacao.abas.mock}
                    className="text-muted-foreground flex shrink-0 items-center"
                  >
                    <Server className="size-3" />
                  </span>
                )}
                {colecao && (
                  // Largura limitada para que um nome longo de coleção não
                  // esconda o nome da requisição, que é o que se procura.
                  <span className="text-muted-foreground max-w-24 shrink-0 truncate">
                    {colecao} /
                  </span>
                )}
                <span className={cn('truncate', active && 'font-medium')}>{rotulo}</span>
                {marca && (
                  <span className="bg-primary size-1.5 shrink-0 rounded-full" aria-label={marca} />
                )}
                <Button
                  variant="ghost"
                  size="icon-xs"
                  aria-label={t.navegacao.abas.fechar(rotulo)}
                  title={t.navegacao.abas.fecharComAtalho}
                  onClick={(e) => {
                    e.stopPropagation()
                    // `detail` 0: o clique veio do teclado, e não do mouse.
                    fecharPeloX(tab.id, indice, e.detail === 0)
                  }}
                  className={cn(
                    'text-muted-foreground size-4 shrink-0 focus-visible:opacity-100',
                    !active && 'opacity-0 group-hover:opacity-100',
                  )}
                >
                  <X className="size-3" />
                </Button>
              </div>

              {marcaDepois && <MarcaDeSolta />}
            </div>
          )
        })}
      </div>

      {/* Fora da lista que rola: com muitas abas, ele continua à vista. */}
      <Button
        variant="ghost"
        size="icon-sm"
        onClick={() => ws.openNewRequest(null)}
        disabled={!ws.activeCollectionId}
        aria-label={t.navegacao.novaRequisicao}
        title={t.navegacao.novaRequisicao}
        className="shrink-0"
      >
        <Plus className="size-4" />
      </Button>
    </div>
  )
}

/** Linha vertical que mostra onde a aba arrastada vai parar. */
function MarcaDeSolta() {
  return <span aria-hidden className="bg-primary mx-0.5 h-6 w-0.5 shrink-0 rounded-full" />
}
