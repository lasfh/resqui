import { useMemo, useState } from 'react'
import { Activity, Check, Copy, Server, SlidersHorizontal } from 'lucide-react'
import { MockInspectorDialog } from '@/components/mock-inspector-dialog'
import { UpdateNotice } from '@/components/update-notice'
import { Switch } from '@/components/ui/switch'
import { useWorkspace } from '@/hooks/use-workspace'
import { useTextos } from '@/i18n'
import { pedirConfiguracoes } from '@/lib/abrir-configuracoes'
import type { TreeNode } from '@/lib/types'
import { cn } from '@/lib/utils'

/** Quantas requisições a árvore tem, contando as de dentro das pastas. */
function contarRequisicoes(nodes: TreeNode[]): number {
  return nodes.reduce(
    (total, node) =>
      total + (node.type === 'request' ? 1 : 0) + (node.children ? contarRequisicoes(node.children) : 0),
    0,
  )
}

/**
 * Rodapé da barra lateral: o estado do servidor mock, com o interruptor, o
 * tamanho da coleção aberta e o atalho para as configurações do mock. Fica
 * aqui porque é informação de contexto — dá para olhar de canto de olho sem
 * abrir as configurações.
 */
export function SidebarFooter() {
  const ws = useWorkspace()
  const t = useTextos()
  const [copiado, setCopiado] = useState(false)
  const [aplicando, setAplicando] = useState(false)
  const [inspetorAberto, setInspetorAberto] = useState(false)

  const requisicoes = useMemo(() => contarRequisicoes(ws.tree), [ws.tree])
  const servidor = ws.mockServer
  const ligados = ws.mocks.filter((m) => m.enabled).length
  // Numa barra estreita a linha é cortada: a dica a traz inteira.
  const contagem = [
    `${t.comum.contagens.requisicoes(requisicoes)} · ${t.comum.contagens.mocks(ws.mocks.length)}`,
    ligados !== ws.mocks.length && t.nucleo.rodape.servindo(ligados),
  ]
    .filter(Boolean)
    .join(' ')

  const alternar = async (enabled: boolean) => {
    setAplicando(true)
    await ws.applyMockServer({ enabled })
    setAplicando(false)
  }

  const copiar = () => {
    if (!servidor?.url) return
    void navigator.clipboard.writeText(servidor.url).then(() => {
      setCopiado(true)
      setTimeout(() => setCopiado(false), 1500)
    })
  }

  return (
    <div className="border-border/70 bg-muted/20 text-muted-foreground flex flex-col gap-2 border-t px-2.5 py-2.5 text-[11px]">
      <UpdateNotice />
      <div
        className={cn(
          'flex items-center gap-2 rounded-md border px-2.5 py-1.5 transition-colors',
          servidor?.running
            ? 'border-emerald-500/25 bg-emerald-500/[0.05]'
            : 'border-border/60 bg-background/40',
        )}
      >
        <div
          aria-hidden
          className={cn(
            'relative flex size-5 shrink-0 items-center justify-center rounded-sm',
            servidor?.running
              ? 'bg-emerald-500/15 text-emerald-500'
              : 'bg-muted text-muted-foreground',
          )}
        >
          <Server className="size-3" />
          <span
            className={cn(
              'ring-background absolute -right-0.5 -bottom-0.5 size-1.5 rounded-full ring-2',
              servidor?.running ? 'bg-emerald-500' : 'bg-muted-foreground/40',
            )}
          />
        </div>
        {servidor?.running ? (
          <button
            type="button"
            onClick={copiar}
            title={t.nucleo.rodape.cliqueParaCopiar(servidor.url)}
            className="group text-foreground/90 hover:bg-accent/70 hover:text-foreground focus-visible:ring-ring -mx-1 flex min-w-0 flex-1 items-center gap-1.5 rounded px-1.5 py-0.5 font-mono text-[11px] transition-colors outline-none focus-visible:ring-1"
          >
            <span className="truncate">{servidor.url.replace(/^https?:\/\//, '')}</span>
            {copiado ? (
              <Check className="size-3 shrink-0 text-emerald-500" />
            ) : (
              <Copy className="text-muted-foreground/60 group-hover:text-foreground size-3 shrink-0 transition-colors" />
            )}
          </button>
        ) : (
          // Numa barra estreita o texto é cortado, como a contagem abaixo.
          <span
            className="text-muted-foreground min-w-0 flex-1 truncate"
            title={t.nucleo.rodape.mockDesligado}
          >
            {t.nucleo.rodape.mockDesligado}
          </span>
        )}
        <Switch
          checked={servidor?.enabled ?? false}
          disabled={aplicando || !ws.activeCollectionId}
          onCheckedChange={(v) => void alternar(v)}
          aria-label={
            servidor?.enabled ? t.nucleo.rodape.desligarServidorMock : t.nucleo.rodape.ligarServidorMock
          }
          className="ml-auto origin-right scale-[0.8]"
        />
      </div>

      <div className="flex items-center justify-between gap-2 px-0.5">
        {ws.activeCollectionId && (
          <div className="text-muted-foreground/85 min-w-0 truncate tabular-nums" title={contagem}>
            {contagem}
          </div>
        )}
        <div className="ml-auto flex shrink-0 items-center gap-0.5">
          <button
            type="button"
            disabled={!ws.activeCollectionId}
            onClick={() => setInspetorAberto(true)}
            title={t.nucleo.rodape.abrirInspetor}
            aria-label={t.nucleo.rodape.abrirInspetor}
            className="hover:bg-accent/70 hover:text-foreground focus-visible:ring-ring flex size-6 shrink-0 items-center justify-center rounded transition-colors outline-none focus-visible:ring-1 disabled:pointer-events-none disabled:opacity-40"
          >
            <Activity className="size-3.5" aria-hidden />
          </button>
          <button
            type="button"
            onClick={() => pedirConfiguracoes('mock')}
            title={t.nucleo.rodape.configurarMock}
            aria-label={t.nucleo.rodape.configurarMock}
            className="hover:bg-accent/70 hover:text-foreground focus-visible:ring-ring flex size-6 shrink-0 items-center justify-center rounded transition-colors outline-none focus-visible:ring-1"
          >
            <SlidersHorizontal className="size-3.5" aria-hidden />
          </button>
        </div>
      </div>

      <MockInspectorDialog
        open={inspetorAberto}
        onOpenChange={setInspetorAberto}
        collectionId={ws.activeCollectionId}
        mockUrl={servidor?.url}
        mockRunning={servidor?.running}
      />
    </div>
  )
}
