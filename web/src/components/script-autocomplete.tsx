import { useId, useLayoutEffect, useRef, useState } from 'react'
import { aplicarEdicao } from '@/components/code-editor-comandos'
import { useTextos } from '@/i18n'
import { completarMembro, nomeDe, sugestoesPm, type SugestaoPm } from '@/lib/script-snippets'
import type { MembroPm } from '@/lib/scripts-types'
import { cn } from '@/lib/utils'

/** As teclas que a lista consome enquanto está aberta. */
const TECLAS_DA_LISTA = new Set(['ArrowDown', 'ArrowUp', 'Enter', 'Tab', 'Escape'])

/** Quantos itens a lista mostra de uma vez antes de rolar. */
const ALTURA_DA_LISTA = 224
const LARGURA_DA_LISTA = 320

/** Onde desenhar a lista, relativo à moldura do editor. */
interface Posicao {
  left: number
  top: number
}

/**
 * Mede a largura de um caractere na fonte do campo. A fonte é monoespaçada e o
 * editor de scripts não quebra linha, então coluna × largura é a posição.
 */
function larguraDoCaractere(campo: HTMLTextAreaElement): number {
  const estilo = getComputedStyle(campo)
  const contexto = document.createElement('canvas').getContext('2d')
  if (!contexto) return Number.parseFloat(estilo.fontSize) * 0.6
  contexto.font = `${estilo.fontWeight} ${estilo.fontSize} ${estilo.fontFamily}`
  return contexto.measureText('0').width
}

/**
 * A posição logo abaixo do cursor, em coordenadas da moldura. O textarea não
 * diz onde o cursor está na tela; a conta vem da linha e da coluna, da métrica
 * do campo e da rolagem dele.
 */
function posicaoDoCursor(moldura: HTMLElement, campo: HTMLTextAreaElement): Posicao {
  const estilo = getComputedStyle(campo)
  const fonte = Number.parseFloat(estilo.fontSize) || 12
  const entrelinha = Number.parseFloat(estilo.lineHeight) || fonte * 1.625
  const antes = campo.value.slice(0, campo.selectionStart)
  const linha = antes.split('\n').length - 1
  const coluna = antes.length - (antes.lastIndexOf('\n') + 1)

  const rMoldura = moldura.getBoundingClientRect()
  const rCampo = campo.getBoundingClientRect()
  const x =
    rCampo.left -
    rMoldura.left +
    (Number.parseFloat(estilo.paddingLeft) || 0) +
    coluna * larguraDoCaractere(campo) -
    campo.scrollLeft
  const y =
    rCampo.top -
    rMoldura.top +
    (Number.parseFloat(estilo.paddingTop) || 0) +
    (linha + 1) * entrelinha -
    campo.scrollTop

  const left = Math.max(0, Math.min(x, rMoldura.width - LARGURA_DA_LISTA - 4))
  // Sem espaço embaixo, a lista abre em cima da linha.
  const semEspaco = y + ALTURA_DA_LISTA > rMoldura.height
  const top = semEspaco ? Math.max(0, y - entrelinha - ALTURA_DA_LISTA) : y + 2
  return { left, top }
}

/**
 * O autocompletar de `pm.*` do editor de scripts.
 *
 * O editor de código não sabe nada de `pm`, e não precisa: este hook escuta a
 * moldura em volta dele. As teclas chegam à moldura na captura, antes do
 * campo, e é assim que Enter, Tab e as setas escolhem da lista sem o editor
 * recuar ou quebrar linha. A edição é aplicada pelo mesmo caminho das edições
 * do editor (`aplicarEdicao`), para o Ctrl+Z desfazer a escolha.
 *
 * Abre só com digitação — um caractere ou Backspace — depois de `pm.` ou
 * `console.`; seta, clique e rolagem fecham.
 */
export function usePmAutocomplete({
  moldura,
  fase,
  enabled = true,
}: {
  moldura: React.RefObject<HTMLElement | null>
  fase: 'prerequest' | 'test'
  enabled?: boolean
}) {
  const t = useTextos()
  const [sugestao, setSugestao] = useState<SugestaoPm | null>(null)
  const [indice, setIndice] = useState(0)
  const [posicao, setPosicao] = useState<Posicao | null>(null)
  const lista = useRef<HTMLUListElement>(null)
  const base = useId()

  const campo = () => moldura.current?.querySelector('textarea') ?? null
  const fechar = () => setSugestao(null)

  const avaliar = () => {
    const area = campo()
    if (!enabled || !area || area.selectionStart !== area.selectionEnd) return fechar()
    const nova = sugestoesPm(area.value, area.selectionStart, fase)
    if (!nova) return fechar()
    // Só volta ao topo quando o que se digitou muda.
    if (nova.prefixo !== sugestao?.prefixo || nova.inicio !== sugestao?.inicio) setIndice(0)
    setSugestao(nova)
    const m = moldura.current
    if (m) setPosicao(posicaoDoCursor(m, area))
  }

  const escolher = (membro: MembroPm) => {
    const area = campo()
    if (!area) return fechar()
    // Refeita na hora: entre a abertura da lista e a escolha o texto pode ter mudado.
    const atual = sugestoesPm(area.value, area.selectionStart, fase)
    fechar()
    if (!atual) return
    aplicarEdicao(area, completarMembro(area.value, atual, membro))
  }

  // O item escolhido pelas setas fica à vista.
  useLayoutEffect(() => {
    lista.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' })
  }, [indice, sugestao])

  const aberta = sugestao !== null && posicao !== null
  const itens = sugestao?.itens ?? []
  const escolhido = itens[Math.min(indice, itens.length - 1)]

  /** Vai na captura da moldura, antes do teclado do editor. */
  const onKeyDownCapture = (e: React.KeyboardEvent) => {
    if (!aberta || !TECLAS_DA_LISTA.has(e.key) || e.ctrlKey || e.metaKey || e.altKey) return
    e.preventDefault()
    e.stopPropagation()
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      const passo = e.key === 'ArrowDown' ? 1 : -1
      setIndice((i) => (i + passo + itens.length) % itens.length)
    } else if (e.key === 'Escape') {
      fechar()
    } else if (escolhido) {
      escolher(escolhido)
    }
  }

  /** Depois que o caractere entrou no campo, decide se a lista abre, segue ou fecha. */
  const onKeyUp = (e: React.KeyboardEvent) => {
    if (aberta && TECLAS_DA_LISTA.has(e.key)) return
    if ((e.key.length === 1 && !e.ctrlKey && !e.metaKey) || e.key === 'Backspace') avaliar()
    else if (e.key !== 'Shift') fechar()
  }

  const popup =
    sugestao && posicao ? (
      <div
        className="bg-popover text-popover-foreground absolute z-20 flex flex-col overflow-hidden rounded-md border shadow-md"
        style={{ left: posicao.left, top: posicao.top, width: LARGURA_DA_LISTA, maxHeight: ALTURA_DA_LISTA }}
        // Clicar na lista não tira o foco do campo: é nele que se continua digitando.
        onMouseDown={(e) => e.preventDefault()}
      >
        <ul
          ref={lista}
          id={`${base}-lista`}
          role="listbox"
          aria-label={t.scripts.autocompletar.rotulo}
          className="min-h-0 flex-1 overflow-y-auto py-1"
        >
          {itens.map((membro, i) => (
            <li
              key={membro.caminho}
              id={`${base}-${i}`}
              role="option"
              aria-selected={membro === escolhido}
              onClick={() => escolher(membro)}
              onMouseMove={() => setIndice(i)}
              className={cn(
                'flex cursor-pointer items-baseline gap-2 px-2 py-0.5 font-mono text-xs',
                membro === escolhido && 'bg-accent text-accent-foreground',
              )}
            >
              <span className="shrink-0">{nomeDe(membro)}</span>
              {membro.assinatura && (
                <span className="text-muted-foreground min-w-0 truncate">{membro.assinatura}</span>
              )}
            </li>
          ))}
        </ul>
        {escolhido && (
          <p className="text-muted-foreground shrink-0 border-t px-2 py-1 text-[11px]">
            {escolhido.descricao}
          </p>
        )}
      </div>
    ) : null

  // O campo é do editor e não sabe da lista; quem usa leitor de tela fica
  // sabendo por esta região, que repete o item escolhido a cada seta.
  const anuncio = (
    <div role="status" className="sr-only">
      {aberta && escolhido
        ? t.scripts.autocompletar.anuncio(
            itens.length,
            `${nomeDe(escolhido)}${escolhido.assinatura ?? ''}`,
            escolhido.descricao,
          )
        : ''}
    </div>
  )

  return { onKeyDownCapture, onKeyUp, fechar, popup, anuncio, aberta }
}
