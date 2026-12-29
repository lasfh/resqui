import { cn } from '@/lib/utils'

/** Rótulo colorido do verbo HTTP, com largura estável na árvore. */
export function MethodBadge({ method, className }: { method: string; className?: string }) {
  const upper = (method || 'GET').toUpperCase()
  return (
    <span
      data-method={upper}
      className={cn(
        'method-color shrink-0 font-mono text-[10px] font-bold tracking-tight tabular-nums',
        className,
      )}
    >
      {upper === 'OPTIONS' ? 'OPTS' : upper === 'DELETE' ? 'DEL' : upper}
    </span>
  )
}
