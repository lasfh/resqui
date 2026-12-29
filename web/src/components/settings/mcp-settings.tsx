import { useEffect, useMemo, useState } from 'react'
import { Check, Copy, Loader2, Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import { Section } from '@/components/settings/section'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { reportError } from '@/hooks/workspace/feedback'
import { useTextos } from '@/i18n'
import { ApiError } from '@/lib/api'
import { apiMCP, montarSnippetMCP, type MCPClientStatus, type MCPSetupStatus } from '@/lib/api-mcp'

function mensagemDe(err: unknown, padrao: string): string {
  return err instanceof ApiError && err.message ? err.message : padrao
}

function ordenarClientes(clientes: MCPClientStatus[]): MCPClientStatus[] {
  return [...clientes].sort((a, b) => {
    const peso = (c: MCPClientStatus) => (c.configured ? 2 : c.detected ? 1 : 0)
    const dif = peso(b) - peso(a)
    if (dif !== 0) return dif
    return a.name.localeCompare(b.name)
  })
}

/**
 * Aba "MCP" nas configurações: detecta os aplicativos de IA instalados no
 * computador e permite configurar, atualizar ou remover o servidor MCP do
 * Resqui sem gravar segredos nos arquivos externos.
 */
export function MCPSettings() {
  const t = useTextos()
  const l = t.configuracoes.mcp
  const [estado, setEstado] = useState<MCPSetupStatus | null>(null)
  const [erro, setErro] = useState<string | null>(null)
  const [carregando, setCarregando] = useState(true)
  const [somenteLeitura, setSomenteLeitura] = useState(false)
  const [ocupadoId, setOcupadoId] = useState<string | null>(null)
  const [copiado, setCopiado] = useState(false)

  useEffect(() => {
    const ctrl = new AbortController()
    apiMCP
      .list(ctrl.signal)
      .then((res) => {
        setEstado(res)
        setErro(null)
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted) return
        setErro(mensagemDe(err, l.erroAoCarregar))
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setCarregando(false)
      })
    return () => ctrl.abort()
  }, [l.erroAoCarregar])

  const argsAtuais = useMemo(() => {
    if (!estado) return []
    return somenteLeitura ? estado.readOnlyArgs : estado.args
  }, [estado, somenteLeitura])

  const snippet = useMemo(() => {
    if (!estado?.command) return ''
    return montarSnippetMCP(estado.command, argsAtuais)
  }, [estado, argsAtuais])

  const clientesOrdenados = useMemo(
    () => (estado ? ordenarClientes(estado.clients) : []),
    [estado],
  )

  const configurar = async (cliente: MCPClientStatus) => {
    setOcupadoId(cliente.id)
    try {
      const res = await apiMCP.install(cliente.id, somenteLeitura)
      setEstado(res)
      toast.success(l.configuradoSucesso(cliente.name))
    } catch (err) {
      reportError(err, l.erroAoConfigurar(cliente.name))
    } finally {
      setOcupadoId(null)
    }
  }

  const remover = async (cliente: MCPClientStatus) => {
    setOcupadoId(cliente.id)
    try {
      const res = await apiMCP.uninstall(cliente.id)
      setEstado(res)
      toast.success(l.removidoSucesso(cliente.name))
    } catch (err) {
      reportError(err, l.erroAoRemover(cliente.name))
    } finally {
      setOcupadoId(null)
    }
  }

  const copiarSnippet = async () => {
    if (!snippet) return
    try {
      await navigator.clipboard.writeText(snippet)
      setCopiado(true)
      toast.success(l.snippetCopiado)
      setTimeout(() => setCopiado(false), 1500)
    } catch {
      toast.error(l.erroAoCopiar)
    }
  }

  const idSomenteLeitura = 'configuracoes-mcp-somente-leitura'

  return (
    <div className="flex flex-col gap-6 pb-2">
      <Section title={l.servidorTitulo} hint={l.servidorDica} className="bg-card/40 gap-4 rounded-lg border p-4">
        {estado?.command && (
          <div className="bg-muted/40 flex items-center gap-2 rounded-md border px-2.5 py-2">
            <code className="min-w-0 flex-1 truncate font-mono text-xs">
              {[estado.command, ...argsAtuais].join(' ')}
            </code>
          </div>
        )}

        <div className="flex items-center justify-between gap-4 border-t pt-3.5">
          <div className="grid gap-1">
            <Label htmlFor={idSomenteLeitura} className="text-xs font-medium">
              {l.somenteLeitura}
            </Label>
            <p className="text-muted-foreground text-xs">{l.somenteLeituraDica}</p>
          </div>
          <Switch
            id={idSomenteLeitura}
            checked={somenteLeitura}
            disabled={ocupadoId !== null}
            onCheckedChange={setSomenteLeitura}
          />
        </div>

        {estado?.managed && (
          <p className="text-muted-foreground border-t pt-3 text-xs">{l.avisoGerenciado}</p>
        )}
      </Section>

      {estado?.runningInstances && estado.runningInstances.length > 0 && (
        <Section title={l.instanciasTitulo} hint={l.instanciasDica} className="bg-card/40 gap-3 rounded-lg border p-4">
          <ul className="flex flex-col gap-2">
            {estado.runningInstances.map((inst) => (
              <li
                key={inst.id}
                className="bg-background/50 flex flex-col gap-1 rounded-md border px-3 py-2"
              >
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="text-xs font-medium">
                    {inst.kind === 'vscode' ? l.instanciaVSCode : l.instanciaDesktop}
                  </span>
                  <code className="text-muted-foreground font-mono text-[11px]">{inst.id}</code>
                  {inst.current && (
                    <Badge variant="default" className="text-[10px]">
                      {l.instanciaAtual}
                    </Badge>
                  )}
                </div>
                {inst.workspaces && inst.workspaces.length > 0 ? (
                  <div className="flex flex-col gap-0.5">
                    {inst.workspaces.map((ws) => (
                      <p key={ws} className="text-muted-foreground truncate font-mono text-[11px]" title={ws}>
                        {ws}
                      </p>
                    ))}
                  </div>
                ) : (
                  <p className="text-muted-foreground text-[11px]">{l.semWorkspace}</p>
                )}
              </li>
            ))}
          </ul>
        </Section>
      )}

      <Section title={l.clientesTitulo} hint={l.clientesDica} className="bg-card/40 gap-4 rounded-lg border p-4">
        {carregando && (
          <p className="text-muted-foreground flex items-center gap-1.5 text-xs">
            <Loader2 className="size-3.5 animate-spin" aria-hidden /> {t.comum.mensagens.carregando}
          </p>
        )}
        {erro && (
          <p role="alert" className="text-destructive text-xs">
            {erro}
          </p>
        )}
        {!carregando && estado && !estado.available && (
          <p className="text-muted-foreground text-xs">{l.indisponivel}</p>
        )}

        {!carregando && estado && estado.available && (
          <ul className="flex flex-col gap-2">
            {clientesOrdenados.map((cliente) => {
              const emCurso = ocupadoId === cliente.id
              const modoDiferente = cliente.configured && cliente.readOnly !== somenteLeitura
              const precisaAtualizar = cliente.configured && (cliente.outdated || modoDiferente)
              const bloqueadoPorErro = Boolean(cliente.parseError)

              return (
                <li
                  key={cliente.id}
                  className="bg-background/50 flex flex-col gap-2 rounded-md border px-3 py-2.5"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="text-xs font-medium">{cliente.name}</span>
                        {cliente.configured && (
                          <Badge variant="default" className="text-[10px]">
                            {l.statusConfigurado}
                          </Badge>
                        )}
                        {!cliente.configured && cliente.detected && (
                          <Badge variant="secondary" className="text-[10px]">
                            {l.statusDetectado}
                          </Badge>
                        )}
                        {cliente.configured && cliente.readOnly && (
                          <Badge variant="outline" className="text-[10px]">
                            {l.badgeSomenteLeitura}
                          </Badge>
                        )}
                        {cliente.configured && cliente.outdated && (
                          <Badge variant="outline" className="text-[10px] text-amber-500">
                            {l.statusDesatualizado}
                          </Badge>
                        )}
                      </div>
                      <p
                        className="text-muted-foreground mt-0.5 truncate font-mono text-[11px]"
                        title={cliente.configPath}
                      >
                        {cliente.configPath}
                      </p>
                    </div>

                    <div className="flex shrink-0 items-center gap-1.5">
                      {cliente.configured && (
                        <Button
                          size="xs"
                          variant="ghost"
                          disabled={ocupadoId !== null || bloqueadoPorErro}
                          aria-label={l.removerAria(cliente.name)}
                          onClick={() => void remover(cliente)}
                        >
                          {emCurso ? (
                            <Loader2 className="size-3.5 animate-spin" aria-hidden />
                          ) : (
                            <Trash2 className="size-3.5" aria-hidden />
                          )}
                          {l.remover}
                        </Button>
                      )}
                      {(!cliente.configured || precisaAtualizar) && (
                        <Button
                          size="xs"
                          variant={cliente.configured ? 'outline' : 'default'}
                          disabled={ocupadoId !== null || bloqueadoPorErro}
                          onClick={() => void configurar(cliente)}
                        >
                          {emCurso && <Loader2 className="size-3.5 animate-spin" aria-hidden />}
                          {cliente.configured ? l.atualizar : l.configurar}
                        </Button>
                      )}
                    </div>
                  </div>

                  {cliente.parseError && (
                    <p role="alert" className="text-destructive text-[11px]">
                      {l.erroJsonInvalido}
                    </p>
                  )}
                </li>
              )
            })}
          </ul>
        )}

        <p className="text-muted-foreground border-t pt-3 text-xs">{l.dicaReiniciar}</p>
      </Section>

      {snippet && (
        <Section title={l.manualTitulo} hint={l.manualDica} className="bg-card/40 gap-3 rounded-lg border p-4">
          <div className="relative">
            <pre className="bg-muted/40 overflow-x-auto rounded-md border p-3 pr-10 font-mono text-xs">
              {snippet}
            </pre>
            <Button
              size="icon-xs"
              variant="ghost"
              type="button"
              className="absolute top-2 right-2"
              aria-label={l.copiarSnippet}
              title={l.copiarSnippet}
              onClick={() => void copiarSnippet()}
            >
              {copiado ? (
                <Check className="size-3.5 text-emerald-500" aria-hidden />
              ) : (
                <Copy className="size-3.5" aria-hidden />
              )}
            </Button>
          </div>
        </Section>
      )}
    </div>
  )
}
