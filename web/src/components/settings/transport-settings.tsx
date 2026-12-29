import { useEffect, useState } from 'react'
import { Loader2, Plus, Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import { Section } from '@/components/settings/section'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { reportError } from '@/hooks/workspace/feedback'
import { useTextos } from '@/i18n'
import { ApiError } from '@/lib/api'
import { apiNetwork, type ClientCertRule, type TransportSettings } from '@/lib/api-network'

function mensagemDe(err: unknown, padrao: string): string {
  return err instanceof ApiError && err.message ? err.message : padrao
}

/**
 * Seção "Proxy e certificados (TLS / mTLS)" na aba Geral: grava no config.json
 * os padrões globais de proxy HTTP/HTTPS/SOCKS5, CA customizada e certificados
 * de cliente por host.
 */
export function TransportSettings() {
  const t = useTextos().configuracoes.transporte
  const carregandoTexto = useTextos().comum.mensagens.carregando
  const [cfg, setCfg] = useState<TransportSettings>({
    proxyUrl: '',
    noProxy: '',
    extraCaFile: '',
    clientCerts: [],
  })
  const [carregando, setCarregando] = useState(true)
  const [salvando, setSalvando] = useState(false)
  const [erro, setErro] = useState<string | null>(null)

  useEffect(() => {
    const ctrl = new AbortController()
    apiNetwork
      .getTransport(ctrl.signal)
      .then((res) => {
        setCfg({
          proxyUrl: res.proxyUrl ?? '',
          noProxy: res.noProxy ?? '',
          extraCaFile: res.extraCaFile ?? '',
          clientCerts: res.clientCerts ?? [],
        })
        setErro(null)
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted) return
        setErro(mensagemDe(err, t.erroAoCarregar))
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setCarregando(false)
      })
    return () => ctrl.abort()
  }, [t.erroAoCarregar])

  const atualizarRegra = (idx: number, patch: Partial<ClientCertRule>) => {
    setCfg((atual) => ({
      ...atual,
      clientCerts: (atual.clientCerts ?? []).map((r, i) => (i === idx ? { ...r, ...patch } : r)),
    }))
  }

  const adicionarRegra = () => {
    setCfg((atual) => ({
      ...atual,
      clientCerts: [...(atual.clientCerts ?? []), { host: '', certFile: '', keyFile: '', passphrase: '' }],
    }))
  }

  const removerRegra = (idx: number) => {
    setCfg((atual) => ({
      ...atual,
      clientCerts: (atual.clientCerts ?? []).filter((_, i) => i !== idx),
    }))
  }

  const salvar = async () => {
    setSalvando(true)
    setErro(null)
    try {
      const payload: TransportSettings = {
        proxyUrl: cfg.proxyUrl?.trim() || undefined,
        noProxy: cfg.noProxy?.trim() || undefined,
        extraCaFile: cfg.extraCaFile?.trim() || undefined,
        clientCerts: (cfg.clientCerts ?? [])
          .filter((r) => r.host.trim() || r.certFile.trim() || r.keyFile.trim())
          .map((r) => ({
            host: r.host.trim(),
            certFile: r.certFile.trim(),
            keyFile: r.keyFile.trim(),
            ...(r.passphrase ? { passphrase: r.passphrase } : {}),
          })),
      }
      const salvo = await apiNetwork.updateTransport(payload)
      setCfg({
        proxyUrl: salvo.proxyUrl ?? '',
        noProxy: salvo.noProxy ?? '',
        extraCaFile: salvo.extraCaFile ?? '',
        clientCerts: salvo.clientCerts ?? [],
      })
      toast.success(t.salvo)
    } catch (err) {
      setErro(mensagemDe(err, t.erroAoSalvar))
      reportError(err, t.erroAoSalvar)
    } finally {
      setSalvando(false)
    }
  }

  const certs = cfg.clientCerts ?? []

  return (
    <Section title={t.titulo} hint={t.dica} className="bg-card/40 gap-4 rounded-lg border p-4">
      {carregando ? (
        <p className="text-muted-foreground flex items-center gap-1.5 border-t pt-4 text-xs">
          <Loader2 className="size-3.5 animate-spin" aria-hidden /> {carregandoTexto}
        </p>
      ) : (
        <div className="flex flex-col gap-4 border-t pt-4">
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div className="grid gap-1.5">
              <Label htmlFor="transporte-proxy-url" className="text-xs font-medium">
                {t.proxyUrl}
              </Label>
              <Input
                id="transporte-proxy-url"
                value={cfg.proxyUrl ?? ''}
                placeholder={t.proxyPlaceholder}
                onChange={(e) => setCfg((atual) => ({ ...atual, proxyUrl: e.target.value }))}
                className="h-9 font-mono text-xs"
              />
            </div>

            <div className="grid gap-1.5">
              <Label htmlFor="transporte-no-proxy" className="text-xs font-medium">
                {t.noProxy}
              </Label>
              <Input
                id="transporte-no-proxy"
                value={cfg.noProxy ?? ''}
                placeholder={t.noProxyPlaceholder}
                onChange={(e) => setCfg((atual) => ({ ...atual, noProxy: e.target.value }))}
                className="h-9 font-mono text-xs"
              />
            </div>
          </div>

          <div className="grid gap-1.5">
            <Label htmlFor="transporte-extra-ca" className="text-xs font-medium">
              {t.extraCa}
            </Label>
            <Input
              id="transporte-extra-ca"
              value={cfg.extraCaFile ?? ''}
              placeholder={t.extraCaPlaceholder}
              onChange={(e) => setCfg((atual) => ({ ...atual, extraCaFile: e.target.value }))}
              className="h-9 font-mono text-xs"
            />
          </div>

          <div className="flex flex-col gap-3 border-t pt-4">
            <div className="flex items-center justify-between gap-2">
              <div className="grid gap-0.5">
                <span className="text-xs font-medium">{t.certificadosCliente}</span>
                <span className="text-muted-foreground text-[11px]">{t.certificadosDica}</span>
              </div>
              <Button type="button" variant="outline" size="xs" onClick={adicionarRegra}>
                <Plus /> {t.adicionarCert}
              </Button>
            </div>

            {certs.length > 0 && (
              <div className="flex flex-col gap-2.5">
                {certs.map((rule, idx) => (
                  <div key={idx} className="bg-muted/30 flex flex-col gap-2.5 rounded-md border p-3">
                    <div className="flex items-center gap-2">
                      <Input
                        value={rule.host}
                        placeholder={t.hostPlaceholder}
                        aria-label={t.host}
                        onChange={(e) => atualizarRegra(idx, { host: e.target.value })}
                        className="h-8 flex-1 font-mono text-xs"
                      />
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-xs"
                        aria-label={t.removerCert}
                        title={t.removerCert}
                        onClick={() => removerRegra(idx)}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    </div>
                    <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                      <Input
                        value={rule.certFile}
                        placeholder={t.certPlaceholder}
                        aria-label={t.certFile}
                        onChange={(e) => atualizarRegra(idx, { certFile: e.target.value })}
                        className="h-8 font-mono text-xs"
                      />
                      <Input
                        value={rule.keyFile}
                        placeholder={t.keyPlaceholder}
                        aria-label={t.keyFile}
                        onChange={(e) => atualizarRegra(idx, { keyFile: e.target.value })}
                        className="h-8 font-mono text-xs"
                      />
                    </div>
                    <Input
                      type="password"
                      value={rule.passphrase ?? ''}
                      placeholder={t.passphrasePlaceholder}
                      aria-label={t.passphrase}
                      onChange={(e) => atualizarRegra(idx, { passphrase: e.target.value })}
                      className="h-8 font-mono text-xs"
                    />
                  </div>
                ))}
              </div>
            )}
          </div>

          {erro && (
            <p role="alert" className="text-destructive text-xs">
              {erro}
            </p>
          )}

          <div className="flex justify-end border-t pt-4">
            <Button type="button" size="sm" disabled={salvando} onClick={() => void salvar()}>
              {salvando && <Loader2 className="size-3.5 animate-spin" aria-hidden />}
              {t.salvar}
            </Button>
          </div>
        </div>
      )}
    </Section>
  )
}
