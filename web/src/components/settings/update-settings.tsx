import { useEffect, useState } from 'react'
import { ArrowUpCircle, CheckCircle2, ExternalLink, Loader2, RefreshCw } from 'lucide-react'
import { toast } from 'sonner'
import { Section } from '@/components/settings/section'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { reportError } from '@/hooks/workspace/feedback'
import { useTextos } from '@/i18n'
import { ApiError } from '@/lib/api'
import {
  aoMudarStatusAtualizacao,
  apiUpdate,
  notificarStatusAtualizacao,
  urlDeReleaseSegura,
  type UpdateStatus,
} from '@/lib/api-update'

function mensagemDe(err: unknown, padrao: string): string {
  return err instanceof ApiError && err.message ? err.message : padrao
}

/**
 * Seção "Atualizações" na aba Geral: controla a verificação automática de
 * novas versões (salva em config.json) e permite checar manualmente.
 */
export function UpdateSettings() {
  const t = useTextos()
  const l = t.configuracoes.atualizacoes
  const [estado, setEstado] = useState<UpdateStatus | null>(null)
  const [erro, setErro] = useState<string | null>(null)
  const [carregando, setCarregando] = useState(true)
  const [salvando, setSalvando] = useState(false)
  const [verificando, setVerificando] = useState(false)

  useEffect(() => {
    const ctrl = new AbortController()
    apiUpdate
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
    const off = aoMudarStatusAtualizacao((res) => {
      setEstado(res)
      setErro(null)
    })
    return () => {
      ctrl.abort()
      off()
    }
  }, [l.erroAoCarregar])

  const alternar = async (enabled: boolean) => {
    setSalvando(true)
    try {
      const res = await apiUpdate.setEnabled(enabled)
      setEstado(res)
      setErro(null)
      notificarStatusAtualizacao(res)
      toast.success(res.enabled ? l.ativado : l.desativado)
    } catch (err) {
      reportError(err, l.erroAoSalvar)
    } finally {
      setSalvando(false)
    }
  }

  const verificarAgora = async () => {
    setVerificando(true)
    try {
      const res = await apiUpdate.checkNow()
      setEstado(res)
      setErro(null)
      notificarStatusAtualizacao(res)
    } catch (err) {
      reportError(err, l.erroAoVerificar)
    } finally {
      setVerificando(false)
    }
  }

  const idSwitch = 'configuracoes-atualizacoes'
  const desabilitado = carregando || salvando || !estado || !estado.available
  const linkRelease = urlDeReleaseSegura(estado?.releaseUrl)

  return (
    <Section title={l.titulo} hint={l.dica} className="bg-card/40 gap-4 rounded-lg border p-4">
      <div className="flex items-center justify-between gap-4 border-t pt-3.5">
        <div className="grid gap-1">
          <Label htmlFor={idSwitch} className="text-xs font-medium">
            {l.verificarAutomaticamente}
          </Label>
          <p className="text-muted-foreground text-xs">{l.verificarAutomaticamenteDica}</p>
        </div>
        <Switch
          id={idSwitch}
          checked={estado?.enabled ?? false}
          disabled={desabilitado}
          onCheckedChange={(v) => void alternar(v)}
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

      {!carregando && estado && (
        <div className="flex flex-wrap items-center justify-between gap-3 border-t pt-3.5">
          <div className="flex min-w-0 flex-col gap-1">
            {estado.currentVersion && (
              <p className="text-muted-foreground text-xs">{l.versaoAtual(estado.currentVersion)}</p>
            )}
            {estado.available && estado.enabled && estado.updateAvailable && estado.latestVersion && (
              <p className="flex items-center gap-1.5 text-xs font-medium text-emerald-500">
                <ArrowUpCircle className="size-3.5 shrink-0" aria-hidden />
                <span>{l.novaVersao(estado.latestVersion)}</span>
              </p>
            )}
            {estado.available &&
              estado.enabled &&
              estado.checkedAt &&
              !estado.updateAvailable &&
              !estado.lastError && (
                <p className="text-muted-foreground flex items-center gap-1.5 text-xs">
                  <CheckCircle2 className="size-3.5 shrink-0" aria-hidden />
                  <span>{l.atualizado}</span>
                </p>
              )}
            {estado.lastError && (
              <p role="alert" className="text-destructive text-xs">
                {estado.lastError}
              </p>
            )}
          </div>

          <div className="flex items-center gap-2">
            {estado.available && estado.enabled && estado.updateAvailable && linkRelease && (
              <Button variant="outline" size="sm" asChild>
                <a href={linkRelease} target="_blank" rel="noopener noreferrer">
                  {l.verRelease}
                  <ExternalLink className="size-3.5" aria-hidden />
                </a>
              </Button>
            )}
            {estado.available && (
              <Button
                variant="outline"
                size="sm"
                type="button"
                disabled={verificando}
                onClick={() => void verificarAgora()}
              >
                {verificando ? (
                  <Loader2 className="size-3.5 animate-spin" aria-hidden />
                ) : (
                  <RefreshCw className="size-3.5" aria-hidden />
                )}
                {verificando ? l.verificando : l.verificarAgora}
              </Button>
            )}
          </div>
        </div>
      )}
    </Section>
  )
}
