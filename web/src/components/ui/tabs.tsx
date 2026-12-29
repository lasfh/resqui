import * as TabsPrimitive from '@radix-ui/react-tabs'
import type * as React from 'react'
import { cn } from '@/lib/utils'

function Tabs({ className, ...props }: React.ComponentProps<typeof TabsPrimitive.Root>) {
  return <TabsPrimitive.Root data-slot="tabs" className={cn('flex flex-col gap-2', className)} {...props} />
}

/**
 * Lista de abas com rolagem horizontal quando não cabe no painel. A barra de
 * rolagem fica oculta para não consumir altura. Quem aplicar margem horizontal
 * precisa descontá-la da largura máxima (`max-w-[calc(100%-…)]`).
 */
function TabsList({
  className,
  onClick,
  ...props
}: React.ComponentProps<typeof TabsPrimitive.List>) {
  return (
    <TabsPrimitive.List
      data-slot="tabs-list"
      className={cn(
        // shrink-0: numa coluna flex com conteúdo alto (um diálogo que rola), a
        // lista cedia altura e os gatilhos ficavam espremidos.
        'bg-muted text-muted-foreground inline-flex h-9 w-fit max-w-full shrink-0 items-center justify-start rounded-lg p-[3px]',
        // O recuo de rolagem repete o da lista: trazido para a vista, o gatilho
        // para a 3px da borda, e não colado nela.
        'scroll-px-[3px] overflow-x-auto overflow-y-hidden [scrollbar-width:none] [&::-webkit-scrollbar]:hidden',
        className,
      )}
      onClick={(e) => {
        onClick?.(e)
        const gatilho = (e.target as HTMLElement).closest('[role="tab"]')
        gatilho?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
      }}
      {...props}
    />
  )
}

function TabsTrigger({ className, ...props }: React.ComponentProps<typeof TabsPrimitive.Trigger>) {
  return (
    <TabsPrimitive.Trigger
      data-slot="tabs-trigger"
      className={cn(
        "data-[state=active]:bg-background data-[state=active]:text-foreground inline-flex h-[calc(100%-1px)] flex-1 items-center justify-center gap-1.5 rounded-md border border-transparent px-2.5 py-1 text-sm font-medium whitespace-nowrap transition-[color,box-shadow] data-[state=active]:shadow-sm disabled:pointer-events-none disabled:opacity-50 focus-visible:ring-[3px] focus-visible:ring-ring/40 outline-none [&_svg]:pointer-events-none [&_svg:not([class*='size-'])]:size-4",
        className,
      )}
      {...props}
    />
  )
}

function TabsContent({ className, ...props }: React.ComponentProps<typeof TabsPrimitive.Content>) {
  return (
    <TabsPrimitive.Content
      data-slot="tabs-content"
      className={cn('flex-1 outline-none', className)}
      {...props}
    />
  )
}

export { Tabs, TabsContent, TabsList, TabsTrigger }
