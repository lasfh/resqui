import { useEffect, useState } from 'react'
import { Check, Copy, RefreshCw } from 'lucide-react'
import { MethodBadge } from '@/components/method-badge'
import { PontoDoEstado } from '@/components/service-header'
import { MockStateSettings } from '@/components/settings/mock-state-settings'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { useWorkspace } from '@/hooks/use-workspace'
import { useReleituraDosServicos } from '@/hooks/workspace/use-servicos'
import { useTextos } from '@/i18n'
import { nomeDoStatus, releituraNecessaria, statusEfetivo } from '@/lib/servicos'
import type { MockServiceSummary } from '@/lib/servicos-types'
import { mockComCodigo, type MockServer } from '@/lib/types'

/**
 * Aba "Mock": liga o servidor mock da coleção ativa e mostra os serviços em
 * contêiner e o estado (inicial e atual) dos mocks com código.
 */
export function MockSettings() {
  const ws = useWorkspace()
  const t = useTextos()
  const mock = ws.mockServer
  const [porta, setPorta] = useState(String(mock?.port ?? ''))
  const [proxyUrl, setProxyUrl] = useState(mock?.proxyUrl ?? '')
  const [proxyErro, setProxyErro] = useState<string | null>(null)
  const [salvando, setSalvando] = useState(false)
  const [copiado, setCopiado] = useState(false)

  const carregar = ws.reloadMockServer

  // Cada coleção tem a sua porta, então trocar de coleção troca o que o campo
  // mostra. Sem isso ele continuaria exibindo a porta da coleção anterior.
  useEffect(() => setPorta(String(mock?.port ?? '')), [mock?.collectionId, mock?.port])
  useEffect(() => {
    setProxyUrl(mock?.proxyUrl ?? '')
    setProxyErro(null)
  }, [mock?.collectionId, mock?.proxyUrl])

  const aplicar = async (
    patch: Partial<Pick<MockServer, 'enabled' | 'port' | 'proxyEnabled' | 'proxyUrl'>>,
  ) => {
    setSalvando(true)
    await ws.applyMockServer(patch)
    setSalvando(false)
  }

  const validarProxy = (raw: string): boolean => {
    const trimmed = raw.trim()
    if (!trimmed) return true
    try {
      const u = new URL(trimmed)
      return (u.protocol === 'http:' || u.protocol === 'https:') && Boolean(u.host)
    } catch {
      return false
    }
  }

  if (!mock) {
    return (
      <div className="flex flex-col gap-4">
        <p className="text-muted-foreground py-8 text-center text-sm">
          {ws.activeCollectionId
            ? t.comum.mensagens.carregando
            : t.fluxos.servidorMock.abraUmaColecao}
        </p>
      </div>
    )
  }

  // O estado só serve aos mocks com código: sem nenhum, e sem um estado
  // inicial salvo, ele fica recolhido, à mão de quem for escrever o primeiro.
  const usaEstado = ws.mocks.some(mockComCodigo) || Boolean(mock.seed?.trim())
  const estado = <MockStateSettings mock={mock} onSalvo={() => void carregar()} />

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-3 rounded-lg border p-3">
        <div className="flex items-start justify-between gap-4">
          <div className="grid gap-1">
            <Label htmlFor="mock-servidor">{t.fluxos.servidorMock.titulo}</Label>
            <span className="text-muted-foreground text-xs">{t.fluxos.servidorMock.explicacao}</span>
            {mock.enabled && !mock.running && (
              <span className="text-status-warn text-xs">{t.fluxos.servidorMock.desligado}</span>
            )}
          </div>
          <Switch
            id="mock-servidor"
            checked={mock.enabled}
            disabled={salvando}
            onCheckedChange={(enabled) => void aplicar({ enabled })}
          />
        </div>

        <div className="flex items-end gap-2">
          <div className="grid shrink-0 gap-2">
            <Label htmlFor="mock-port">{t.fluxos.servidorMock.porta}</Label>
            <Input
              id="mock-port"
              type="number"
              min={1}
              max={65535}
              value={porta}
              onChange={(e) => setPorta(e.target.value)}
              onBlur={() => {
                const n = Number(porta)
                if (n === mock.port || !Number.isInteger(n) || n < 1 || n > 65535) {
                  setPorta(String(mock.port))
                  return
                }
                void aplicar({ port: n })
              }}
              className="h-8 w-28"
            />
          </div>

          {mock.running && (
            <>
              <code className="bg-muted h-8 flex-1 truncate rounded-md px-2 font-mono text-xs leading-8">
                {mock.url}
              </code>
              <Button
                variant="outline"
                size="sm"
                onClick={() => {
                  void navigator.clipboard.writeText(mock.url).then(() => {
                    setCopiado(true)
                    setTimeout(() => setCopiado(false), 1500)
                  })
                }}
              >
                {copiado ? <Check /> : <Copy />} {copiado ? t.comum.acoes.copiado : t.comum.acoes.copiar}
              </Button>
            </>
          )}
        </div>
      </div>

      <div className="flex flex-col gap-3 rounded-lg border p-3">
        <div className="flex items-start justify-between gap-4">
          <div className="grid gap-1">
            <Label htmlFor="mock-proxy-enabled">{t.fluxos.servidorMock.proxyFallback.titulo}</Label>
            <span className="text-muted-foreground text-xs">
              {t.fluxos.servidorMock.proxyFallback.dica}
            </span>
          </div>
          <Switch
            id="mock-proxy-enabled"
            checked={Boolean(mock.proxyEnabled)}
            disabled={salvando || (!mock.proxyEnabled && !proxyUrl.trim())}
            onCheckedChange={(proxyEnabled) => {
              if (proxyEnabled && !validarProxy(proxyUrl)) {
                setProxyErro(t.fluxos.servidorMock.proxyFallback.erroUrl)
                return
              }
              setProxyErro(null)
              void aplicar({ proxyEnabled, proxyUrl: proxyUrl.trim() })
            }}
          />
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="mock-proxy-url">{t.fluxos.servidorMock.proxyFallback.url}</Label>
          <Input
            id="mock-proxy-url"
            value={proxyUrl}
            placeholder={t.fluxos.servidorMock.proxyFallback.placeholder}
            onChange={(e) => {
              setProxyUrl(e.target.value)
              setProxyErro(null)
            }}
            onBlur={() => {
              const trimmed = proxyUrl.trim()
              if (trimmed === (mock.proxyUrl ?? '')) return
              if (!validarProxy(trimmed)) {
                setProxyErro(t.fluxos.servidorMock.proxyFallback.erroUrl)
                return
              }
              setProxyErro(null)
              void aplicar({ proxyUrl: trimmed, ...(trimmed === '' ? { proxyEnabled: false } : {}) })
            }}
            className="h-8 font-mono text-xs"
          />
          {proxyErro && (
            <span role="alert" className="text-destructive text-xs">
              {proxyErro}
            </span>
          )}
        </div>
      </div>

      <section className="flex flex-col gap-2">
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-sm font-semibold">{t.fluxos.servidorMock.rotasServidas}</h3>
          <Button
            variant="ghost"
            size="icon-xs"
            aria-label={t.comum.acoes.atualizar}
            title={t.comum.acoes.atualizar}
            onClick={() => void carregar()}
          >
            <RefreshCw />
          </Button>
        </div>
        {mock.routes.length === 0 ? (
          <p className="text-muted-foreground px-1 py-4 text-center text-sm">
            {t.fluxos.servidorMock.nenhumaRota}
          </p>
        ) : (
          <div className="overflow-hidden rounded-lg border">
            {mock.routes.map((rota) => (
              <div
                key={`${rota.method} ${rota.path}`}
                className="flex items-center gap-2 border-b px-2 py-1.5 text-xs last:border-b-0"
              >
                <MethodBadge method={rota.method} />
                <code className="flex-1 truncate font-mono">{rota.path}</code>
                <span className="text-muted-foreground truncate">{rota.names[0]}</span>
                {rota.names.length > 1 && (
                  <span className="text-muted-foreground shrink-0 font-mono text-[10px]">
                    {t.comum.contagens.mocks(rota.names.length)}
                  </span>
                )}
              </div>
            ))}
          </div>
        )}
        {mock.routes.some((rota) => rota.names.length > 1) && (
          <p className="text-muted-foreground text-xs">
            {t.fluxos.servidorMock.ajudaRotas(<code className="font-mono">X-Resqui-Mock</code>)}
          </p>
        )}
      </section>

      {ws.servicosDisponiveis && (
        <ServicosDaColecao
          // A lista dos serviços da coleção, que é relida (ações, a cada 3 s
          // aqui com o mock ligado); o resumo do GET do mock é de quando ele
          // foi lido, e fica só para antes de a lista chegar.
          servicos={
            ws.servicosDaColecao === mock.collectionId || !mock.services
              ? ws.servicos.map(({ service, status }) => ({
                  id: service.id,
                  name: service.name,
                  pathPrefix: service.pathPrefix,
                  status,
                }))
              : mock.services
          }
          mockLigado={mock.running}
        />
      )}

      {usaEstado ? (
        estado
      ) : (
        <details>
          <summary className="cursor-pointer text-sm font-semibold">{t.fluxos.servidorMock.estadoDosMocks}</summary>
          <div className="mt-3 flex flex-col gap-4">{estado}</div>
        </details>
      )}
    </div>
  )
}

/**
 * Os serviços em contêiner atrás desta porta, com o ponto e o nome do estado
 * de cada um; "Abrir" leva à aba do serviço. Vêm da lista dos serviços da
 * coleção, relida a cada 3 s enquanto esta página está aberta e o mock ligado
 * (antes de ela chegar, do resumo do GET do mock).
 */
function ServicosDaColecao({ servicos, mockLigado }: { servicos: readonly MockServiceSummary[]; mockLigado: boolean }) {
  const ws = useWorkspace()
  useReleituraDosServicos(
    releituraNecessaria(
      mockLigado,
      servicos.map((s) => s.status.state),
    ),
    ws.reloadServicos,
  )
  const t = useTextos()
  const c = t.servicos.configuracoes
  return (
    <section className="flex flex-col gap-2">
      <div className="grid gap-0.5">
        <h3 className="text-sm font-semibold">{c.titulo}</h3>
        <p className="text-muted-foreground text-xs">{c.dica}</p>
      </div>
      {servicos.length === 0 ? (
        <p className="text-muted-foreground px-1 py-2 text-center text-sm">{c.vazio}</p>
      ) : (
        <div className="overflow-hidden rounded-lg border">
          {servicos.map((s) => {
            // O resumo do servidor do mock não traz a aprovação: ela vem da
            // lista dos serviços, para o importado aparecer esperando aprovação.
            const servico = ws.servicos.find((x) => x.service.id === s.id)?.service
            const status = statusEfetivo(servico, s.status) ?? s.status
            const estado = status.state
            return (
              <div key={s.id} className="flex items-center gap-2 border-b px-2 py-1.5 text-xs last:border-b-0">
                <PontoDoEstado state={estado} />
                <span className="min-w-0 truncate font-mono">{s.name}</span>
                <code className="text-muted-foreground truncate font-mono">{s.pathPrefix}</code>
                <span className="text-muted-foreground ml-auto shrink-0">{nomeDoStatus(t, status)}</span>
                <Button variant="ghost" size="xs" onClick={() => void ws.openService(s.id)}>
                  {c.abrir}
                </Button>
              </div>
            )
          })}
        </div>
      )}
    </section>
  )
}
