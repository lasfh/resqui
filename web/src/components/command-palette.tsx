import { useEffect, useMemo, useRef, useState } from 'react'
import { FolderOpen, History, Layers, Plus, Search, Settings, SunMoon, Variable, Workflow } from 'lucide-react'
import { MethodBadge } from '@/components/method-badge'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { useWorkspace } from '@/hooks/use-workspace'
import { useTextos } from '@/i18n'
import {
  achatarArvoreDeRequisicoes,
  agruparItensDaPaleta,
  filtrarItensDaPaleta,
  type ItemDaPaleta,
} from '@/lib/paleta-de-comandos'
import { cn } from '@/lib/utils'

interface CommandPaletteProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onOpenSettings: () => void
  onOpenHistory: () => void
  onOpenVariables: () => void
  onToggleTheme: () => void
  onToggleLayout: () => void
}

/**
 * Paleta de comandos global (Cmd+K / Ctrl+K): navegação rápida por
 * requisições, mocks, coleções, ambientes, fluxos e ações da aplicação.
 */
export function CommandPalette({
  open,
  onOpenChange,
  onOpenSettings,
  onOpenHistory,
  onOpenVariables,
  onToggleTheme,
  onToggleLayout,
}: CommandPaletteProps) {
  const ws = useWorkspace()
  const t = useTextos().nucleo.paleta
  const [consulta, setConsulta] = useState('')
  const [ativo, setAtivo] = useState(0)
  const itemRefs = useRef<(HTMLButtonElement | null)[]>([])

  useEffect(() => {
    if (open) {
      setConsulta('')
      setAtivo(0)
    }
  }, [open])

  const fechar = () => onOpenChange(false)

  const todos = useMemo<ItemDaPaleta[]>(() => {
    const itens: ItemDaPaleta[] = []

    for (const req of achatarArvoreDeRequisicoes(ws.tree)) {
      itens.push({
        id: `req:${req.id}`,
        grupo: 'requisicoes',
        titulo: req.name,
        subtitulo: req.pasta || undefined,
        metodo: req.method,
        executar: () => {
          void ws.openRequest(req.id)
          fechar()
        },
      })
    }

    for (const mock of ws.mocks) {
      itens.push({
        id: `mock:${mock.id}`,
        grupo: 'mocks',
        titulo: mock.name,
        subtitulo: mock.path,
        metodo: mock.method,
        executar: () => {
          ws.openMock(mock)
          fechar()
        },
      })
    }

    for (const col of ws.collections) {
      itens.push({
        id: `col:${col.id}`,
        grupo: 'colecoes',
        titulo: col.name,
        subtitulo: col.id === ws.activeCollectionId ? t.ativa : undefined,
        executar: () => {
          ws.selectCollection(col.id)
          fechar()
        },
      })
    }

    for (const env of ws.environments) {
      itens.push({
        id: `env:${env.id}`,
        grupo: 'ambientes',
        titulo: env.name,
        subtitulo: env.id === ws.activeEnvironmentId ? t.ativo : undefined,
        executar: () => {
          ws.setActiveEnvironmentId(env.id)
          fechar()
        },
      })
    }

    for (const flow of ws.flows) {
      itens.push({
        id: `flow:${flow.id}`,
        grupo: 'fluxos',
        titulo: flow.name,
        subtitulo: t.passos(flow.steps?.length ?? 0),
        executar: () => {
          onOpenSettings()
          fechar()
        },
      })
    }

    if (ws.activeCollectionId) {
      itens.push({
        id: 'acao:nova-req',
        grupo: 'acoes',
        titulo: t.novaRequisicao,
        palavrasChave: 'new request create criar',
        executar: () => {
          ws.openNewRequest(null)
          fechar()
        },
      })
    }
    itens.push(
      {
        id: 'acao:configuracoes',
        grupo: 'acoes',
        titulo: t.configuracoes,
        palavrasChave: 'settings config preferencias',
        executar: () => {
          onOpenSettings()
          fechar()
        },
      },
      {
        id: 'acao:historico',
        grupo: 'acoes',
        titulo: t.historico,
        palavrasChave: 'history',
        executar: () => {
          onOpenHistory()
          fechar()
        },
      },
      {
        id: 'acao:variaveis',
        grupo: 'acoes',
        titulo: t.variaveis,
        palavrasChave: 'variables env',
        executar: () => {
          onOpenVariables()
          fechar()
        },
      },
      {
        id: 'acao:tema',
        grupo: 'acoes',
        titulo: t.alternarTema,
        palavrasChave: 'theme dark light claro escuro',
        executar: () => {
          onToggleTheme()
          fechar()
        },
      },
      {
        id: 'acao:layout',
        grupo: 'acoes',
        titulo: t.alternarLayout,
        palavrasChave: 'split horizontal vertical layout',
        executar: () => {
          onToggleLayout()
          fechar()
        },
      },
    )

    return itens
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ws.tree, ws.mocks, ws.collections, ws.activeCollectionId, ws.environments, ws.activeEnvironmentId, ws.flows, t])

  const filtrados = useMemo(() => filtrarItensDaPaleta(todos, consulta), [todos, consulta])
  const grupos = useMemo(() => agruparItensDaPaleta(filtrados), [filtrados])

  useEffect(() => {
    setAtivo(0)
  }, [consulta])

  useEffect(() => {
    itemRefs.current[ativo]?.scrollIntoView({ block: 'nearest' })
  }, [ativo])

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (filtrados.length === 0) return
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setAtivo((i) => (i + 1) % filtrados.length)
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      setAtivo((i) => (i - 1 + filtrados.length) % filtrados.length)
    } else if (e.key === 'Enter') {
      e.preventDefault()
      filtrados[ativo]?.executar()
    }
  }

  let indiceGlobal = 0

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-lg gap-0 overflow-hidden p-0" onKeyDown={onKeyDown}>
        <DialogHeader className="sr-only">
          <DialogTitle>{t.titulo}</DialogTitle>
          <DialogDescription>{t.placeholder}</DialogDescription>
        </DialogHeader>
        <div className="flex items-center gap-2 border-b px-3 py-2">
          <Search className="text-muted-foreground size-4 shrink-0" aria-hidden />
          <Input
            autoFocus
            value={consulta}
            onChange={(e) => setConsulta(e.target.value)}
            placeholder={t.placeholder}
            aria-label={t.titulo}
            className="h-8 border-0 bg-transparent px-0 text-sm shadow-none focus-visible:ring-0"
          />
        </div>
        <div className="max-h-96 overflow-y-auto p-1.5">
          {filtrados.length === 0 ? (
            <p className="text-muted-foreground py-8 text-center text-sm">{t.vazio}</p>
          ) : (
            grupos.map(({ grupo, itens }) => (
              <div key={grupo} className="mb-1.5 last:mb-0">
                <div className="text-muted-foreground px-2 py-1 text-[10px] font-medium tracking-wide uppercase">
                  {t.grupos[grupo]}
                </div>
                {itens.map((item) => {
                  const idx = indiceGlobal++
                  const selecionado = idx === ativo
                  return (
                    <button
                      key={item.id}
                      ref={(el) => {
                        itemRefs.current[idx] = el
                      }}
                      type="button"
                      onMouseEnter={() => setAtivo(idx)}
                      onClick={item.executar}
                      className={cn(
                        'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs transition-colors',
                        selecionado ? 'bg-accent text-accent-foreground' : 'hover:bg-muted/60',
                      )}
                    >
                      {item.metodo ? (
                        <MethodBadge method={item.metodo} />
                      ) : item.grupo === 'colecoes' ? (
                        <FolderOpen className="text-muted-foreground size-3.5 shrink-0" />
                      ) : item.grupo === 'ambientes' ? (
                        <Layers className="text-muted-foreground size-3.5 shrink-0" />
                      ) : item.grupo === 'fluxos' ? (
                        <Workflow className="text-muted-foreground size-3.5 shrink-0" />
                      ) : item.id === 'acao:nova-req' ? (
                        <Plus className="text-muted-foreground size-3.5 shrink-0" />
                      ) : item.id === 'acao:configuracoes' ? (
                        <Settings className="text-muted-foreground size-3.5 shrink-0" />
                      ) : item.id === 'acao:historico' ? (
                        <History className="text-muted-foreground size-3.5 shrink-0" />
                      ) : item.id === 'acao:variaveis' ? (
                        <Variable className="text-muted-foreground size-3.5 shrink-0" />
                      ) : (
                        <SunMoon className="text-muted-foreground size-3.5 shrink-0" />
                      )}
                      <span className="truncate font-medium">{item.titulo}</span>
                      {item.subtitulo && (
                        <span className="text-muted-foreground ml-auto max-w-[50%] truncate font-mono text-[11px]">
                          {item.subtitulo}
                        </span>
                      )}
                    </button>
                  )
                })}
              </div>
            ))
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
