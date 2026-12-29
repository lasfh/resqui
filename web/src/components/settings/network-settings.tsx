import { useEffect, useState } from 'react'
import { Copy, Loader2 } from 'lucide-react'
import { toast } from 'sonner'
import { Section } from '@/components/settings/section'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { reportError } from '@/hooks/workspace/feedback'
import { useTextos, type Textos } from '@/i18n'
import { ApiError } from '@/lib/api'
import { apiNetwork, urlDeRedeLocal, type NetworkAccessStatus } from '@/lib/api-network'

function mensagemDe(err: unknown, padrao: string): string {
  return err instanceof ApiError && err.message ? err.message : padrao
}

/**
 * Seção "Rede local" na aba Geral: controla dinamicamente se o Resqui e seus
 * mocks respondem além de localhost (apenas em IPs privados da LAN).
 */
export function NetworkSettings() {
  const t = useTextos()
  const l = t.configuracoes.redeLocal
  const [estado, setEstado] = useState<NetworkAccessStatus | null>(null)
  const [erro, setErro] = useState<string | null>(null)
  const [carregando, setCarregando] = useState(true)
  const [salvando, setSalvando] = useState(false)

  useEffect(() => {
    const ctrl = new AbortController()
    apiNetwork
      .get(ctrl.signal)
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

  const alternar = async (allowLAN: boolean) => {
    setSalvando(true)
    try {
      const res = await apiNetwork.update(allowLAN)
      setEstado(res)
      setErro(null)
      toast.success(res.allowLAN ? l.ativado : l.desativado)
    } catch (err) {
      reportError(err, l.erroAoSalvar)
    } finally {
      setSalvando(false)
    }
  }

  const copiar = async (url: string) => {
    try {
      await navigator.clipboard.writeText(url)
      toast.success(l.copiado)
    } catch {
      toast.error(l.erroAoCopiar)
    }
  }

  return (
    <SecaoDeRedeLocal
      t={t}
      estado={estado}
      erro={erro}
      carregando={carregando}
      salvando={salvando}
      onAlternar={(v) => void alternar(v)}
      onCopiar={(url) => void copiar(url)}
    />
  )
}

export function SecaoDeRedeLocal({
  t,
  estado,
  erro,
  carregando,
  salvando,
  onAlternar,
  onCopiar,
}: {
  t: Textos
  estado: NetworkAccessStatus | null
  erro: string | null
  carregando: boolean
  salvando: boolean
  onAlternar: (allowLAN: boolean) => void
  onCopiar: (url: string) => void
}) {
  const l = t.configuracoes.redeLocal
  const desabilitado = carregando || salvando || !estado || !estado.available
  const idSwitch = 'configuracoes-rede-local'

  return (
    <Section title={l.titulo} hint={l.dica} className="bg-card/40 gap-4 rounded-lg border p-4">
      <div className="flex items-center justify-between gap-4 border-t pt-3.5">
        <div className="grid gap-1">
          <Label htmlFor={idSwitch} className="text-xs font-medium">
            {l.liberar}
          </Label>
          <p className="text-muted-foreground text-xs">{l.liberarDica}</p>
        </div>
        <Switch
          id={idSwitch}
          checked={estado?.allowLAN ?? false}
          disabled={desabilitado}
          onCheckedChange={onAlternar}
        />
      </div>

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
      {!carregando && estado && estado.managed && (
        <p className="text-muted-foreground text-xs">{l.gerenciado}</p>
      )}
      {!carregando && estado && !estado.managed && !estado.available && (
        <p className="text-muted-foreground text-xs">{l.indisponivel}</p>
      )}
      {estado && estado.allowLAN && (
        <div className="flex flex-col gap-2 border-t pt-3.5">
          <p className="text-muted-foreground text-xs font-medium">{l.enderecos}</p>
          {estado.addresses.length === 0 ? (
            <p className="text-muted-foreground text-xs">{l.semEnderecos}</p>
          ) : (
            <ul className="flex flex-col gap-1">
              {estado.addresses.map((ip) => {
                const url = urlDeRedeLocal(ip)
                return (
                  <li
                    key={ip}
                    className="bg-muted/40 flex items-center justify-between gap-2 rounded-md border px-2.5 py-1.5"
                  >
                    <code className="truncate text-xs">{url}</code>
                    <Button
                      variant="ghost"
                      size="icon-xs"
                      type="button"
                      aria-label={l.copiar}
                      title={l.copiar}
                      onClick={() => onCopiar(url)}
                    >
                      <Copy className="size-3.5" aria-hidden />
                    </Button>
                  </li>
                )
              })}
            </ul>
          )}
        </div>
      )}
    </Section>
  )
}
