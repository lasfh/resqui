import { useEffect, useState } from 'react'
import { Download, ExternalLink, RotateCw, Save, ShieldCheck, Sparkles, Trash2, X } from 'lucide-react'
import { CopyButton } from '@/components/copy-button'
import { ServiceApprovalDialog } from '@/components/service-approval'
import { QuadroSemMotor } from '@/components/service-presets'
import { TrustBanner } from '@/components/trust-banner'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { armazemDoChat } from '@/hooks/use-chat-de-ia'
import { useWorkspace } from '@/hooks/use-workspace'
import { reportError } from '@/hooks/workspace/feedback'
import { injetarStatus } from '@/hooks/workspace/use-servico-ao-vivo'
import { formatarDataRelativa, useTextos, type Textos } from '@/i18n'
import { api } from '@/lib/api'
import { apiServicos } from '@/lib/api-servicos'
import { estadoPedeCorrecao } from '@/lib/geracao-servico'
import {
  botoesDoServico,
  comandoDePull,
  dicaDoSelo,
  fraseDoEstado,
  headersDaRequisicaoDoServico,
  mostraDesdeQuando,
  nomeDoStatus,
  ofereceBaixar,
  problemasDoServico,
  servicoAlterado,
  tomDoEstado,
  urlDoServico,
  type TomDoEstado,
} from '@/lib/servicos'
import type { ServicePreset, ServiceStatus } from '@/lib/servicos-types'
import type { ServiceTab } from '@/lib/tabs'
import type { MockServer } from '@/lib/types'
import { cn } from '@/lib/utils'

/** A cor do ponto de cada tom: cinza, âmbar, azul, verde, vermelho. */
const COR_DO_TOM: Record<TomDoEstado, string> = {
  neutro: 'bg-muted-foreground/40',
  aviso: 'bg-status-warn',
  andamento: 'bg-primary animate-pulse',
  ok: 'bg-status-ok',
  erro: 'bg-status-error',
}

/** A cor do texto de cada tom, para a frase do estado. */
const TEXTO_DO_TOM: Record<TomDoEstado, string> = {
  neutro: 'text-muted-foreground',
  aviso: 'text-status-warn',
  andamento: 'text-muted-foreground',
  ok: 'text-status-ok',
  erro: 'text-status-error',
}

/** O ponto de estado: o mesmo na lista da barra lateral, no cabeçalho e nas Configurações. */
export function PontoDoEstado({ state, className }: { state: string; className?: string }) {
  return <span aria-hidden className={cn('size-2 shrink-0 rounded-full', COR_DO_TOM[tomDoEstado(state)], className)} />
}

/**
 * O servidor de mock da coleção do serviço: o da coleção ativa quando é ela
 * (o workspace já o tem), ou lido uma vez quando a aba é de outra coleção.
 */
function useMockDaColecao(collectionId: string): MockServer | null {
  const ws = useWorkspace()
  const daAtiva = ws.mockServer?.collectionId === collectionId ? ws.mockServer : null
  const [outro, setOutro] = useState<MockServer | null>(null)
  useEffect(() => {
    if (daAtiva || !collectionId) return
    let vivo = true
    api.mockServer
      .get(collectionId)
      .then((m) => vivo && setOutro(m))
      .catch(() => {})
    return () => {
      vivo = false
    }
  }, [collectionId, daAtiva])
  return daAtiva ?? outro
}

/**
 * Cabeçalho da aba de serviço: nome, marca de não salvo, interruptor de estado,
 * ações (reiniciar, salvar, excluir), endereço do mock e avisos de ação
 * (aprovação, confiança, imagem ou motor). O estado vem do SSE (`status`) e,
 * antes do primeiro evento, da lista da coleção.
 */
export function ServiceHeader({
  tab,
  status,
  preset,
}: {
  tab: ServiceTab
  status: ServiceStatus | null
  preset: ServicePreset | null
}) {
  const ws = useWorkspace()
  const t = useTextos()
  const c = t.servicos.cabecalho
  const d = tab.draft
  const salvo = tab.saved
  const alterado = servicoAlterado(d, salvo)
  const [ocupado, setOcupado] = useState<'salvar' | 'ligar' | 'reiniciar' | 'baixar' | null>(null)
  const [aprovando, setAprovando] = useState(false)
  const [apagando, setApagando] = useState(false)
  const mock = useMockDaColecao(d.collectionId)
  const colecao = ws.collections.find((col) => col.id === d.collectionId)
  const url = mock?.running ? urlDoServico(mock.url, salvo?.pathPrefix ?? d.pathPrefix) : null

  const estado = status?.state ?? 'stopped'
  const port = salvo?.port ?? d.port
  // A coleção de agente é dita pela faixa "Confiar"; fora da lista carregada
  // não há faixa, e a frase aparece no lugar dela.
  const frase =
    estado === 'untrusted' && !colecao
      ? { texto: t.servicos.frases.naoConfiavel, tom: tomDoEstado(estado) }
      : status &&
        fraseDoEstado(t, status, {
          port,
          memoryMiB: salvo?.memoryMiB ?? d.memoryMiB,
          readyTimeoutSec: salvo?.readyTimeoutSec ?? d.readyTimeoutSec,
          mode: salvo?.mode ?? d.mode,
        })
  // Um serviço novo ainda sem nome não nasce em vermelho.
  const nomeRecusado = d.name.trim() !== '' && problemasDoServico(d).includes('nome')
  // O "ligado" é o do servidor: a cópia salva da aba acompanha a resposta
  // das ações, a releitura depois de um 409 e a lista da coleção
  // (workspace-provider), e o rascunho nunca o muda.
  const ligado = !!salvo?.enabled
  const botoes = botoesDoServico(ligado, status)
  // "Ajustar com IA" só existe no serviço salvo no modo preset: a geração
  // escreve só os arquivos, e imagem, comando e porta vêm da predefinição —
  // nos modos imagem pronta e Dockerfile não haveria de onde tirá-los. Vale o
  // modo salvo, e não o do rascunho: a revisão lê o serviço salvo. Com o
  // serviço em failed ou exited, vira "Corrigir com IA" e abre com o console
  // e o pedido de correção. A IA sem configuração é tratada como no "Gerar
  // mocks com IA": o botão aparece, e o chat diz o que falta.
  const ajustavel = salvo?.mode === 'preset'
  const corrigir = estadoPedeCorrecao(status?.state)

  const agir = async (qual: typeof ocupado, acao: () => Promise<unknown>) => {
    setOcupado(qual)
    try {
      await acao()
    } finally {
      setOcupado(null)
    }
  }

  const ligar = (enabled: boolean) =>
    salvo &&
    void agir('ligar', async () => {
      const novo = await ws.setServiceEnabled(salvo.id, enabled)
      if (novo) injetarStatus(salvo.id, novo)
    })

  const reiniciar = () =>
    salvo &&
    void agir('reiniciar', async () => {
      try {
        const { status: novo } = await apiServicos.restart(salvo.id)
        injetarStatus(salvo.id, novo)
        ws.atualizarStatusDoServico(novo)
      } catch (err) {
        reportError(err, c.erroAoReiniciar)
      }
      // A lista (o ponto da barra lateral, as Configurações) relê depois de
      // cada ação, inclusive da que falhou: o servidor é quem sabe.
      void ws.reloadServicos()
    })

  const baixar = () =>
    salvo &&
    void agir('baixar', async () => {
      try {
        const { status: novo } = await apiServicos.pull(salvo.id)
        injetarStatus(salvo.id, novo)
        ws.atualizarStatusDoServico(novo)
      } catch (err) {
        reportError(err, t.servicos.imagem.erroAoBaixar)
      }
      void ws.reloadServicos()
    })

  const cancelarDownload = () =>
    salvo &&
    void apiServicos
      .cancelPull(salvo.id)
      .then(({ status: novo }) => {
        injetarStatus(salvo.id, novo)
        ws.atualizarStatusDoServico(novo)
      })
      .catch((err: unknown) => reportError(err, t.servicos.imagem.erroAoCancelar))
      .finally(() => void ws.reloadServicos())

  const abrirRequisicao = () => {
    if (!url || !salvo) return
    ws.openDraft(
      {
        name: t.nucleo.nomesPadrao.testarMock(salvo.name),
        method: 'GET',
        url,
        // Só liga X-Resqui-Mock quando há um mock GET na rota inicial do serviço.
        headers: headersDaRequisicaoDoServico(salvo, ws.mocks),
      },
      null,
      salvo.collectionId,
    )
  }

  return (
    <div className="flex shrink-0 flex-col gap-2 border-b p-3">
      <div className="flex flex-wrap items-center gap-2">
        <Input
          value={d.name}
          onChange={(e) => ws.updateServiceDraft(tab.id, { name: e.target.value })}
          placeholder={c.placeholderNome}
          aria-label={c.nome}
          aria-invalid={nomeRecusado || undefined}
          spellCheck={false}
          className="h-7 w-56 max-w-full border-0 bg-transparent px-1 font-mono text-sm font-medium shadow-none focus-visible:ring-1"
        />
        {alterado && (
          <Badge variant="secondary" className="shrink-0 text-[10px]">
            {c.naoSalvo}
          </Badge>
        )}
        {salvo && (
          <div className="flex shrink-0 items-center gap-1.5">
            <Switch
              checked={ligado}
              // Ligar pede a aprovação e a confiança na coleção (o servidor
              // recusa sem elas); desligar vale sempre.
              disabled={ocupado !== null || !salvo.approved || (!ligado && estado === 'untrusted')}
              onCheckedChange={(v) => ligar(v)}
              aria-label={ligado ? c.desligarDica : c.ligarDica}
              title={ligado ? c.desligarDica : c.ligarDica}
            />
            <SeloDoEstado t={t} status={status} dica={status ? dicaDoSelo(t, status, { port }) : undefined} />
          </div>
        )}

        <div className="ml-auto flex flex-wrap items-center gap-2">
          {salvo && botoes.reiniciar && (
            <Button variant="outline" size="xs" onClick={reiniciar} disabled={ocupado !== null}>
              <RotateCw className={ocupado === 'reiniciar' ? 'animate-spin' : undefined} /> {c.reiniciar}
            </Button>
          )}
          {salvo && ajustavel && (
            <Button
              variant="outline"
              size="xs"
              onClick={() => {
                // O chat mora no painel IA da própria aba: o botão o traz à
                // frente com o foco no campo; o "Corrigir" liga o console e
                // deixa o pedido escrito, se o campo estiver vazio.
                ws.setServiceTab(tab.id, { painel: 'ia' })
                armazemDoChat.pedirFoco(tab.id, corrigir ? { pedido: t.ia.servico.pedidoCorrigir, console: true } : {})
              }}
              title={corrigir ? c.corrigirComIADica : c.ajustarComIADica}
            >
              <Sparkles /> {corrigir ? c.corrigirComIA : c.ajustarComIA}
            </Button>
          )}
          <Button
            size="xs"
            onClick={() => void agir('salvar', () => ws.saveService(tab.id))}
            disabled={!alterado || ocupado === 'salvar'}
            title={c.salvarDica}
          >
            <Save /> {ocupado === 'salvar' ? t.comum.mensagens.salvando : t.comum.acoes.salvar}
          </Button>
          {salvo && (
            <Button
              variant="ghost"
              size="icon-xs"
              aria-label={c.apagar}
              title={c.apagar}
              onClick={() => setApagando(true)}
              className="text-muted-foreground hover:text-destructive"
            >
              <Trash2 className="size-3.5" />
            </Button>
          )}
        </div>
      </div>

      {nomeRecusado && <p className="text-destructive text-xs">{t.servicos.config.problemas.nome}</p>}

      {!salvo && <p className="text-muted-foreground text-xs">{c.salveAntes}</p>}

      {frase && (
        <p className={cn('text-xs', TEXTO_DO_TOM[frase.tom])} role="status">
          {frase.texto}
        </p>
      )}

      {status?.emulated && (
        <p className="text-status-warn text-xs">{t.servicos.frases.avisoEmulada(status?.image || d.image)}</p>
      )}

      {salvo && (status || !salvo.approved) && (
        <AcoesDoEstado
          t={t}
          // Antes do primeiro estado, o importado já pede a revisão: é o que a
          // pessoa precisa fazer, e não depende do contêiner.
          status={status ?? { serviceId: salvo.id, state: 'needs-approval', since: '' }}
          tamanhoMB={preset && status?.image === preset.image ? preset.imageSizeMB : 0}
          ocupado={ocupado}
          onAprovar={() => setAprovando(true)}
          onBaixar={baixar}
          onCancelarDownload={cancelarDownload}
          onTentarDeNovo={() => ligar(true)}
        />
      )}
      {estado === 'untrusted' && colecao && (
        <TrustBanner
          nome={colecao.name}
          aviso={t.servicos.frases.naoConfiavel}
          onTrust={() => ws.trustCollection(colecao.id)}
          compacto
        />
      )}

      {salvo && (
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <span className="text-muted-foreground">{c.endereco}</span>
          {url ? (
            <>
              <code className="bg-muted max-w-full truncate rounded px-1.5 py-0.5 font-mono text-[11px]">{url}</code>
              <CopyButton text={url} variant="ghost" />
              <Button variant="ghost" size="xs" onClick={abrirRequisicao} title={c.abrirRequisicaoDica}>
                <ExternalLink /> {c.abrirRequisicao}
              </Button>
            </>
          ) : (
            <>
              <span className="text-muted-foreground">{c.ligueOMock}</span>
              {mock && !mock.running && d.collectionId === ws.activeCollectionId && (
                <Button variant="outline" size="xs" onClick={() => void ws.applyMockServer({ enabled: true })}>
                  {c.ligarMock}
                </Button>
              )}
            </>
          )}
        </div>
      )}

      {salvo && (
        <ServiceApprovalDialog servico={salvo} open={aprovando} onOpenChange={setAprovando} />
      )}
      <AlertDialog open={apagando} onOpenChange={setApagando}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{c.apagarTitulo(salvo?.name ?? d.name)}</AlertDialogTitle>
            <AlertDialogDescription>{c.apagarTexto}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t.comum.acoes.cancelar}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => {
                if (!salvo) return
                void ws.deleteService(salvo.id)
              }}
            >
              {t.comum.acoes.excluir}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}

/** O selo do estado: o ponto, o nome e, fora dos neutros, há quanto tempo está assim. */
export function SeloDoEstado({ t, status, dica }: { t: Textos; status: ServiceStatus | null; dica?: string }) {
  const estado = status?.state ?? 'stopped'
  const desde = status?.since && mostraDesdeQuando(estado) ? formatarDataRelativa(status.since) : ''
  return (
    <span title={dica} className="bg-muted/60 flex shrink-0 items-center gap-1.5 rounded-full px-2 py-0.5 text-[11px]">
      <PontoDoEstado state={estado} />
      {/* Só o nome é anunciado: o tempo ao lado muda sozinho. */}
      <span role="status">{nomeDoStatus(t, status)}</span>
      {desde && <span className="text-muted-foreground">· {desde}</span>}
    </span>
  )
}

/**
 * O que fazer no estado em que o serviço está: aprovar o importado, baixar
 * a imagem (ou cancelar o download), o `docker pull` para o terminal quando o
 * registro pede login, e o quadro sem motor. Desenhado só pelas props: o
 * teste passa por aqui.
 */
export function AcoesDoEstado({
  t,
  status,
  tamanhoMB,
  ocupado,
  onAprovar,
  onBaixar,
  onCancelarDownload,
  onTentarDeNovo,
}: {
  t: Textos
  status: ServiceStatus
  tamanhoMB: number
  ocupado: string | null
  onAprovar: () => void
  onBaixar: () => void
  onCancelarDownload: () => void
  onTentarDeNovo: () => void
}) {
  const im = t.servicos.imagem
  if (status.state === 'needs-approval') {
    return (
      <Button size="xs" className="w-fit" onClick={onAprovar}>
        <ShieldCheck /> {t.servicos.cabecalho.revisar}
      </Button>
    )
  }
  if (status.state === 'no-engine') {
    return <QuadroSemMotor t={t} motor={status} verificando={ocupado === 'ligar'} onVerificar={onTentarDeNovo} />
  }
  if (status.state === 'pulling') {
    return (
      <Button variant="outline" size="xs" className="w-fit" onClick={onCancelarDownload}>
        <X /> {im.cancelar}
      </Button>
    )
  }
  if (status.state === 'needs-image' && status.reason === 'pull-auth' && status.image) {
    const comando = comandoDePull(status.image, status.engine)
    return (
      <div className="flex flex-wrap items-center gap-2 text-xs">
        <code className="bg-muted rounded px-1.5 py-0.5 font-mono text-[11px]">{comando}</code>
        <CopyButton text={comando} variant="ghost" />
        <Button variant="outline" size="xs" onClick={onTentarDeNovo} disabled={ocupado !== null}>
          {im.jaBaixei}
        </Button>
      </div>
    )
  }
  if (ofereceBaixar(status)) {
    return (
      <Button size="xs" className="w-fit" onClick={onBaixar} disabled={ocupado !== null}>
        <Download /> {im.baixar(tamanhoMB)}
      </Button>
    )
  }
  return null
}
