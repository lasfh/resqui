import { useCallback, useEffect, useRef, useState } from 'react'
import { cn } from '@/lib/utils'

interface SplitPaneProps {
  direction: 'horizontal' | 'vertical'
  /** Tamanho inicial do primeiro painel, em porcentagem. */
  defaultSize?: number
  minSize?: number
  maxSize?: number
  /** Chave de persistência; sem ela o tamanho não é lembrado. */
  storageKey?: string
  className?: string
  children: [React.ReactNode, React.ReactNode]
}

function readSize(key: string | undefined, fallback: number): number {
  if (!key) return fallback
  try {
    const saved = Number(localStorage.getItem(key))
    return Number.isFinite(saved) && saved > 0 ? saved : fallback
  } catch {
    return fallback
  }
}

/** Dois painéis com um divisor arrastável, também operável pelo teclado. */
export function SplitPane({
  direction,
  defaultSize = 50,
  minSize = 15,
  maxSize = 85,
  storageKey,
  className,
  children,
}: SplitPaneProps) {
  const [size, setSize] = useState(() => readSize(storageKey, defaultSize))
  const [dragging, setDragging] = useState(false)
  const container = useRef<HTMLDivElement>(null)
  const isHorizontal = direction === 'horizontal'

  const clamp = useCallback(
    (value: number) => Math.min(maxSize, Math.max(minSize, value)),
    [minSize, maxSize],
  )

  useEffect(() => {
    if (!dragging) return

    const onMove = (e: MouseEvent) => {
      const rect = container.current?.getBoundingClientRect()
      if (!rect) return
      const pct = isHorizontal
        ? ((e.clientX - rect.left) / rect.width) * 100
        : ((e.clientY - rect.top) / rect.height) * 100
      setSize(clamp(pct))
    }
    const onUp = () => setDragging(false)

    window.addEventListener('mousemove', onMove)
    window.addEventListener('mouseup', onUp)
    // Evita selecionar texto enquanto arrasta.
    document.body.style.userSelect = 'none'
    document.body.style.cursor = isHorizontal ? 'col-resize' : 'row-resize'
    return () => {
      window.removeEventListener('mousemove', onMove)
      window.removeEventListener('mouseup', onUp)
      document.body.style.userSelect = ''
      document.body.style.cursor = ''
    }
  }, [dragging, isHorizontal, clamp])

  useEffect(() => {
    if (!storageKey) return
    try {
      localStorage.setItem(storageKey, String(size))
    } catch {
      // tamanho não persistido; apenas a próxima sessão volta ao padrão
    }
  }, [size, storageKey])

  return (
    <div
      ref={container}
      className={cn('flex min-h-0 min-w-0', isHorizontal ? 'flex-row' : 'flex-col', className)}
    >
      <div className="min-h-0 min-w-0 overflow-hidden" style={{ flexBasis: `${size}%` }}>
        {children[0]}
      </div>

      <div
        role="separator"
        aria-orientation={isHorizontal ? 'vertical' : 'horizontal'}
        aria-valuenow={Math.round(size)}
        tabIndex={0}
        onMouseDown={() => setDragging(true)}
        onDoubleClick={() => setSize(defaultSize)}
        onKeyDown={(e) => {
          const back = isHorizontal ? 'ArrowLeft' : 'ArrowUp'
          const fwd = isHorizontal ? 'ArrowRight' : 'ArrowDown'
          if (e.key === back) setSize((s) => clamp(s - 2))
          if (e.key === fwd) setSize((s) => clamp(s + 2))
        }}
        className={cn(
          'bg-border hover:bg-primary/50 focus-visible:bg-primary shrink-0 transition-colors outline-none',
          isHorizontal ? 'w-px cursor-col-resize hover:w-1' : 'h-px cursor-row-resize hover:h-1',
          dragging && (isHorizontal ? 'bg-primary w-1' : 'bg-primary h-1'),
        )}
      />

      <div className="min-h-0 min-w-0 flex-1 overflow-hidden">{children[1]}</div>
    </div>
  )
}
