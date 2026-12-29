import { cn } from '@/lib/utils'

/**
 * Um bloco de uma aba de configurações: título, a ação que vale para o bloco
 * inteiro, uma linha explicando para que ele serve e o conteúdo. É o que dá a
 * todas as abas a mesma cara sem cada uma repetir as classes.
 */
export function Section({
  title,
  hint,
  action,
  children,
  className,
}: {
  title: string
  hint?: string
  action?: React.ReactNode
  children: React.ReactNode
  className?: string
}) {
  return (
    <section className={cn('flex flex-col gap-2', className)}>
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">{title}</h3>
        {action}
      </div>
      {hint && <p className="text-muted-foreground text-xs">{hint}</p>}
      {children}
    </section>
  )
}
