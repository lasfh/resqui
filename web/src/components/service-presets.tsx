import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Boxes, ExternalLink, FileCode2, Loader2, Package, RefreshCw, ServerCog, Sparkles } from 'lucide-react'
import { ReferenciaDoServico } from '@/components/service-reference'
import { Button } from '@/components/ui/button'
import { armazemDoChat } from '@/hooks/use-chat-de-ia'
import { useWorkspace } from '@/hooks/use-workspace'
import { useTextos, type Textos } from '@/i18n'
import { referenciaNormal, useImagensDoComputador, usePredefinicoes } from '@/hooks/workspace/use-predefinicoes'
import type { MockIsolationStatus } from '@/lib/ia-types'
import { apiServicos } from '@/lib/api-servicos'
import { motivoDoIsolamento, motorConhecido } from '@/lib/mock-codigo'
import {
  arquivoInicial,
  ocupadosDe,
  servicoDaPredefinicao,
  servicoDeDockerfile,
  servicoDeImagem,
  type OcupadosNaColecao,
} from '@/lib/servicos'
import type { MockService, ServicePreset } from '@/lib/servicos-types'
import type { ServiceTab } from '@/lib/tabs'
import { cn } from '@/lib/utils'

/** Por onde o serviço novo começa: uma predefinição, uma imagem pronta ou um Dockerfile. */
type Escolha = { tipo: 'predefinicao'; preset: ServicePreset } | { tipo: 'imagem' } | { tipo: 'dockerfile' }

/**
 * Tela inicial de um serviço novo: cartões de predefinições (que salvam na hora,
 * aprovadas e ligadas), mais "Imagem pronta" e "Dockerfile próprio" (que abrem
 * o editor). Sem motor de contêiner os cartões continuam para permitir edição.
 */
export function ServicePresets({ tab }: { tab: ServiceTab }) {
  const ws = useWorkspace()
  const t = useTextos()
  const p = t.servicos.predefinicoes
  const { predefinicoes, erro, recarregar } = usePredefinicoes()
  const { imagens, verificar } = useImagensDoComputador()
  const [criando, setCriando] = useState<MockService | null>(null)
  const salvando = useRef(false)

  // Já escolhendo (lendo os nomes da coleção): o segundo clique não cria outro.
  const [escolhendo, setEscolhendo] = useState(false)

  /**
   * Os nomes e prefixos da coleção DA ABA, lidos na hora. A lista do
   * workspace é a da coleção ativa, e a pessoa pode ter trocado de coleção
   * com a aba aberta: com ela, o cartão escolheria `node-1` em `/` já usados
   * na coleção da aba, e a criação "na hora" voltaria 409. Sem a leitura (o
   * servidor caiu), a lista do workspace, se for da mesma coleção.
   */
  const ocupadosDaAba = async (collectionId: string): Promise<OcupadosNaColecao> => {
    try {
      return ocupadosDe((await apiServicos.list(collectionId)).map((s) => s.service))
    } catch {
      return ocupadosDe(ws.servicosDaColecao === collectionId ? ws.servicos.map((s) => s.service) : [])
    }
  }

  const escolher = async (escolha: Escolha) => {
    if (escolhendo) return
    const collectionId = tab.draft.collectionId
    setEscolhendo(true)
    const ocupados = await ocupadosDaAba(collectionId).finally(() => setEscolhendo(false))
    const nomeBase = t.servicos.workspace.nomeNovo
    const node = predefinicoes?.find((x) => x.id === 'node') ?? null
    const servico =
      escolha.tipo === 'predefinicao'
        ? servicoDaPredefinicao(escolha.preset, collectionId, ocupados)
        : escolha.tipo === 'imagem'
          ? servicoDeImagem(collectionId, ocupados, nomeBase)
          : servicoDeDockerfile(collectionId, ocupados, nomeBase, node)
    ws.updateServiceDraft(tab.id, servico)
    if (escolha.tipo !== 'predefinicao') {
      // Imagem pronta e Dockerfile: a pessoa escreve antes de salvar.
      // O Dockerfile já abre no editor: é o que a pessoa vai escrever.
      ws.setServiceTab(tab.id, { escolhendo: false, painel: 'config', arquivo: arquivoInicial(servico) })
      return
    }
    setCriando(servico)
  }

  // Salva depois de o rascunho escolhido chegar à aba: o Salvar lê o
  // rascunho da aba na hora, e não o que este componente tem na mão.
  useEffect(() => {
    if (!criando || salvando.current || tab.draft.name !== criando.name || tab.draft.image !== criando.image) return
    salvando.current = true
    void ws.saveService(tab.id).then((salvo) => {
      salvando.current = false
      setCriando(null)
      // Recusado (o nome ou o prefixo já é de outro, o servidor caiu): o
      // rascunho fica no editor, para a pessoa ajustar e salvar.
      if (!salvo) ws.setServiceTab(tab.id, { escolhendo: false })
    })
  }, [criando, tab.draft, tab.id, ws])

  const ocupado = criando !== null || escolhendo

  /**
   * "Gerar com IA": o chat ocupa esta aba no lugar dos cartões, com a
   * linguagem Automática e nenhuma requisição marcada (a pessoa escolhe, ou
   * usa o "Selecionar todos"). Criado o serviço, a aba vira a dele.
   */
  const gerarComIA = () => {
    ws.setServiceTab(tab.id, { comIA: true })
    armazemDoChat.pedirFoco(tab.id)
  }

  return (
    <div className="flex h-full min-h-0 flex-col gap-4 overflow-y-auto p-4">
      <div className="flex flex-col gap-1">
        <h2 className="text-base font-semibold">{p.titulo}</h2>
        <p className="text-muted-foreground text-sm">{p.texto}</p>
      </div>

      {imagens.tipo === 'semMotor' && (
        <QuadroSemMotor t={t} motor={imagens.motor} verificando={false} onVerificar={verificar} />
      )}
      {imagens.tipo === 'lendo' && predefinicoes && (
        <p className="text-muted-foreground flex items-center gap-1.5 text-xs" role="status">
          <Loader2 className="size-3.5 animate-spin" aria-hidden /> {t.servicos.semMotor.verificando}
        </p>
      )}

      {erro ? (
        <div className="flex flex-col items-start gap-2">
          <p role="alert" className="text-destructive text-sm">
            {erro}
          </p>
          <Button variant="outline" size="sm" onClick={recarregar}>
            <RefreshCw /> {p.tentarDeNovo}
          </Button>
        </div>
      ) : !predefinicoes ? (
        <p className="text-muted-foreground flex items-center gap-1.5 text-sm">
          <Loader2 className="size-4 animate-spin" aria-hidden /> {t.comum.mensagens.carregando}
        </p>
      ) : (
        <div className="grid grid-cols-[repeat(auto-fill,minmax(13rem,1fr))] gap-2">
          {predefinicoes.map((preset) => (
            <CartaoDaPredefinicao
              key={preset.id}
              t={t}
              preset={preset}
              noComputador={imagens.tipo === 'lista' ? imagens.imagens.has(referenciaNormal(preset.image)) : null}
              desligado={ocupado}
              onEscolher={() => void escolher({ tipo: 'predefinicao', preset })}
            />
          ))}
          <Cartao
            icone={<Boxes className="size-4" aria-hidden />}
            titulo={p.imagemPronta}
            texto={p.imagemProntaDica}
            desligado={ocupado}
            onEscolher={() => void escolher({ tipo: 'imagem' })}
          />
          <Cartao
            icone={<FileCode2 className="size-4" aria-hidden />}
            titulo={p.dockerfile}
            texto={p.dockerfileDica}
            desligado={ocupado}
            onEscolher={() => void escolher({ tipo: 'dockerfile' })}
          />
          <Cartao
            icone={<Sparkles className="size-4" aria-hidden />}
            titulo={t.ia.servico.cartao}
            texto={t.ia.servico.cartaoDica}
            desligado={ocupado}
            onEscolher={gerarComIA}
          />
        </div>
      )}

      {ocupado && (
        <p className="text-muted-foreground flex items-center gap-1.5 text-sm" role="status">
          <Loader2 className="size-4 animate-spin" aria-hidden /> {p.criando}
        </p>
      )}

      <div className="text-muted-foreground flex flex-col gap-1 text-xs">
        <p>{p.exemplo}</p>
        <p>{p.imagemSeraBaixada}</p>
      </div>
      <ReferenciaDoServico />
    </div>
  )
}

/** O cartão de uma predefinição: o nome, a imagem e se ela já está no computador ou quanto baixar. */
export function CartaoDaPredefinicao({
  t,
  preset,
  noComputador,
  desligado,
  onEscolher,
}: {
  t: Textos
  preset: ServicePreset
  /** null: ainda não se sabe (lendo, ou sem motor). */
  noComputador: boolean | null
  desligado?: boolean
  onEscolher: () => void
}) {
  const p = t.servicos.predefinicoes
  return (
    <Cartao
      icone={<Package className="size-4" aria-hidden />}
      titulo={preset.name}
      rotulo={p.escolher(preset.name)}
      texto={<code className="font-mono text-[11px]">{preset.image}</code>}
      selo={
        noComputador === null ? null : noComputador ? (
          <span className="text-status-ok">{p.noComputador}</span>
        ) : (
          <span>{p.baixar(preset.imageSizeMB)}</span>
        )
      }
      desligado={desligado}
      onEscolher={onEscolher}
    />
  )
}

function Cartao({
  icone,
  titulo,
  rotulo,
  texto,
  selo,
  desligado,
  onEscolher,
}: {
  icone: ReactNode
  titulo: string
  rotulo?: string
  texto: ReactNode
  selo?: ReactNode
  desligado?: boolean
  onEscolher: () => void
}) {
  return (
    <button
      type="button"
      onClick={onEscolher}
      disabled={desligado}
      aria-label={rotulo}
      className={cn(
        'hover:bg-accent/60 flex flex-col items-start gap-1 rounded-lg border p-3 text-left transition-colors',
        'focus-visible:ring-ring/50 outline-none focus-visible:ring-2 disabled:opacity-50',
      )}
    >
      <span className="flex items-center gap-1.5 text-sm font-medium">
        {icone}
        {titulo}
      </span>
      <span className="text-muted-foreground text-xs">{texto}</span>
      {selo && <span className="text-muted-foreground text-[11px]">{selo}</span>}
    </button>
  )
}

/**
 * Quadro "sem motor": mostra o motivo e "Verificar de novo". Os links de
 * instalação do Docker Desktop e do Podman só aparecem quando nenhum foi achado.
 */
export function QuadroSemMotor({
  t,
  motor,
  verificando,
  onVerificar,
  className,
}: {
  t: Textos
  motor: MockIsolationStatus | { engine?: string; reason?: string; detail?: string }
  verificando: boolean
  onVerificar: () => void
  className?: string
}) {
  const s = t.servicos.semMotor
  const nome = motorConhecido(motor.engine)
  const naoAchado = motor.reason === 'no-engine' || (!motor.reason && !nome)
  return (
    <div className={cn('border-status-warn/40 bg-status-warn/5 flex flex-col gap-2 rounded-lg border p-3 text-sm', className)}>
      <div className="flex items-start gap-2">
        <p className="flex min-w-0 flex-1 items-start gap-1.5 font-medium">
          <ServerCog className="text-status-warn mt-0.5 size-4 shrink-0" aria-hidden />
          <span className="min-w-0">
            {motor.reason && !naoAchado ? s.agora(motivoDoIsolamento(t, motor)) : s.titulo}
          </span>
        </p>
        <Button variant="outline" size="xs" onClick={onVerificar} disabled={verificando} className="shrink-0">
          <RefreshCw className={verificando ? 'animate-spin' : undefined} />{' '}
          {verificando ? s.verificando : s.verificarDeNovo}
        </Button>
      </div>
      {!motor.reason && nome && <p className="text-xs">{s.motorPronto(nome)}</p>}
      {naoAchado && (
        <div className="flex flex-wrap items-center gap-2">
          <a
            href="https://docs.docker.com/desktop/"
            target="_blank"
            rel="noreferrer noopener"
            className="text-primary inline-flex items-center gap-1 text-xs hover:underline"
          >
            {s.instalarDocker} <ExternalLink className="size-3" aria-hidden />
          </a>
          <a
            href="https://podman.io/docs/installation"
            target="_blank"
            rel="noreferrer noopener"
            className="text-primary inline-flex items-center gap-1 text-xs hover:underline"
          >
            {s.instalarPodman} <ExternalLink className="size-3" aria-hidden />
          </a>
        </div>
      )}
      <p className="text-muted-foreground text-xs">
        {s.mocksNaoPrecisam} {s.podeEditar}
      </p>
    </div>
  )
}
