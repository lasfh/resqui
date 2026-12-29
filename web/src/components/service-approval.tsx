import { useEffect, useState, type ReactNode } from 'react'
import { RefreshCw, ShieldAlert } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { useWorkspace } from '@/hooks/use-workspace'
import { useTextos, type Textos } from '@/i18n'
import { apiServicos } from '@/lib/api-servicos'
import { usePredefinicoes } from '@/hooks/workspace/use-predefinicoes'
import {
  aprovacaoEsperaAsPredefinicoes,
  arquivosEmOrdem,
  comandoParaMostrar,
  construcaoTemInternet,
  imagensDoDockerfile,
  instalacaoEfetiva,
  MANIFESTOS_DAS_PREDEFINICOES,
  porqueDaRedeDaConstrucao,
  precisaConstruir,
} from '@/lib/servicos'
import { semMotorParaImagem, type MockService, type ServiceImageInfo, type ServicePreset } from '@/lib/servicos-types'

/**
 * Diálogo de aprovação de um serviço importado: antes do primeiro "ligar", exibe
 * imagem (e se precisa baixar), comando, construção (Dockerfile ou instalação),
 * rede efetiva da construção, usuário (quando informado), nomes das variáveis e
 * arquivos. Importação e MCP nunca aprovam.
 */
export function ServiceApprovalDialog({
  servico,
  open,
  onOpenChange,
}: {
  servico: MockService
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const ws = useWorkspace()
  const t = useTextos()
  const a = t.servicos.aprovacao
  // A resposta guarda a imagem de que fala: a de outro serviço (ou de antes
  // de a imagem mudar) não vale para esta.
  const [lida, setLida] = useState<{ image: string; info: ServiceImageInfo | null } | null>(null)
  const [aprovando, setAprovando] = useState(false)
  const { predefinicoes, erro: erroDasPredefinicoes, recarregar } = usePredefinicoes()
  // undefined: a lista ainda não chegou (lendo, ou a leitura falhou); null: chegou, e não tem esta.
  const preset = predefinicoes ? (predefinicoes.find((p) => p.id === servico.preset) ?? null) : undefined
  // O que o Docker diz: presente ou não. A de outra arquitetura roda emulada.
  const info = lida?.image === servico.image ? lida.info : null
  const presente = info ? info.present : null
  // No modo preset, o que a construção faz depende da predefinição: enquanto
  // ela não chega, o diálogo não sabe o que a pessoa estaria aprovando, e o
  // Aprovar espera. Se a leitura falhar, o diálogo mostra o lado seguro e o
  // Aprovar volta (a pessoa pode tentar ler de novo).
  const conferindo = aprovacaoEsperaAsPredefinicoes(servico, predefinicoes, erroDasPredefinicoes)

  // Se a imagem já está no computador: aprovar uma que precisa ser baixada é
  // aprovar também o download, e a pessoa tem de ver isso.
  useEffect(() => {
    if (!open || servico.mode === 'dockerfile' || !servico.image) return
    let vivo = true
    const image = servico.image
    apiServicos
      .image(image)
      .then((r) => vivo && setLida({ image, info: semMotorParaImagem(r) ? null : r }))
      .catch(() => vivo && setLida({ image, info: null }))
    return () => {
      vivo = false
    }
  }, [open, servico.image, servico.mode])

  // No modo Dockerfile, as imagens que ele usa, só para informar: a construção
  // é um `docker buildx build` comum, que baixa a que não está aqui. Aprovar a
  // construção é aprovar também esses downloads.
  const dockerfile =
    servico.mode === 'dockerfile'
      ? ((servico.files ?? []).find((f) => f.path === (servico.dockerfile || 'Dockerfile'))?.content ?? '')
      : ''
  const [presencas, setPresencas] = useState<Record<string, boolean | null>>({})
  useEffect(() => {
    if (!open || !dockerfile) return
    let vivo = true
    for (const ref of imagensDoDockerfile(dockerfile).slice(0, 8)) {
      apiServicos
        .image(ref)
        .then((r) => vivo && setPresencas((p) => ({ ...p, [ref]: semMotorParaImagem(r) ? null : r.present })))
        .catch(() => vivo && setPresencas((p) => ({ ...p, [ref]: null })))
    }
    return () => {
      vivo = false
    }
  }, [open, dockerfile])

  const aprovar = async () => {
    setAprovando(true)
    try {
      const status = await ws.approveService(servico.id)
      if (status) onOpenChange(false)
    } finally {
      setAprovando(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-1.5">
            <ShieldAlert className="text-status-warn size-4" aria-hidden /> {a.titulo}
          </DialogTitle>
          <DialogDescription>{a.texto}</DialogDescription>
        </DialogHeader>
        <ConteudoDaAprovacao
          t={t}
          servico={servico}
          imagemPresente={presente}
          presencas={presencas}
          preset={preset}
          erroDaPredefinicao={erroDasPredefinicoes}
          onTentarDeNovo={recarregar}
        />
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t.comum.acoes.cancelar}
          </Button>
          <Button onClick={() => void aprovar()} disabled={aprovando || conferindo}>
            {aprovando ? a.aprovando : a.aprovarELigar}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

/**
 * O que o diálogo mostra, desenhado só a partir do serviço: o teste desenha
 * esta parte (o diálogo mora num portal que o desenho em texto não alcança).
 * Nenhum valor de variável aparece — só os nomes —, e o aviso de rede vem
 * quando a construção tem internet.
 */
export function ConteudoDaAprovacao({
  t,
  servico,
  imagemPresente,
  preset,
  presencas,
  erroDaPredefinicao,
  onTentarDeNovo,
}: {
  t: Textos
  servico: MockService
  /** null: não se sabe (lendo, ou sem motor). */
  imagemPresente: boolean | null
  /**
   * A predefinição do serviço: diz o comando e a instalação que ela põe.
   * null: a lista chegou e não tem esta; ausente: a lista ainda não chegou
   * (lendo, ou `erroDaPredefinicao`).
   */
  preset?: ServicePreset | null
  /** Modo Dockerfile: se cada imagem que ele usa está no computador (null: não se sabe). */
  presencas?: Readonly<Record<string, boolean | null>>
  /** Por que a lista das predefinições não veio; com ele, o diálogo mostra o lado seguro. */
  erroDaPredefinicao?: string | null
  /** Lê a lista de novo (o "Tentar de novo" de quando ela não veio). */
  onTentarDeNovo?: () => void
}) {
  const a = t.servicos.aprovacao
  // whitespace-pre-wrap: uma quebra de linha dentro de um argumento aparece
  // como quebra, e não como um espaço — é o texto do que a pessoa aprova.
  const codigo = (texto: string) => <code className="font-mono text-[11px] break-all whitespace-pre-wrap">{texto}</code>
  // No modo preset, a construção depende da predefinição: o diálogo diz o que
  // roda de verdade (comando padrão e instalação quando há manifesto).
  const daPredefinicao = servico.mode === 'preset' && preset?.id === servico.preset ? preset : null
  // Sem a lista das predefinições, "Construção nenhuma" seria falso para um
  // serviço com manifesto; assume-se o lado seguro (qualquer manifesto conhecido).
  const semPredefinicao = servico.mode === 'preset' && preset === undefined
  const lendoPredefinicao = semPredefinicao && !erroDaPredefinicao
  const manifestos = semPredefinicao ? { manifests: [...MANIFESTOS_DAS_PREDEFINICOES] } : daPredefinicao
  const caminhos = new Set((servico.files ?? []).map((f) => f.path))
  const manifestoPossivel = semPredefinicao ? MANIFESTOS_DAS_PREDEFINICOES.find((m) => caminhos.has(m)) : undefined
  const comando = servico.command?.length ? (
    codigo(comandoParaMostrar(servico.command))
  ) : daPredefinicao?.command?.length ? (
    <span className="flex flex-wrap items-center gap-1.5">
      {codigo(comandoParaMostrar(daPredefinicao.command))}
      <span className="text-muted-foreground">({a.comandoPadraoPredefinicao})</span>
    </span>
  ) : servico.mode === 'preset' ? (
    a.comandoPadraoPredefinicao
  ) : (
    a.comandoPadraoImagem
  )
  // A construção como o servidor a decide (NeedsBuild e `instalacao` do
  // gerente): o Dockerfile; ou, na predefinição com o manifesto principal
  // entre os arquivos, a instalação escrita ou a dela (npm ci com a trava).
  // Sem a predefinição lida, a instalação escrita (o lado seguro: ela pode
  // rodar), o "conferindo" enquanto a lista chega, e o que a predefinição
  // pode fazer quando a lista não veio.
  const instalacao = instalacaoEfetiva(servico, daPredefinicao)
  // A rede efetiva da construção, e não o campo: a automática decide pelos
  // arquivos, e é a decisão que a pessoa aprova. Sem a lista, pelos
  // manifestos de todas as predefinições.
  const redeDaConstrucao = construcaoTemInternet(servico, manifestos)
  const construcao: ReactNode =
    servico.mode === 'dockerfile'
      ? a.construcaoDockerfile(servico.dockerfile || 'Dockerfile')
      : daPredefinicao
        ? precisaConstruir(servico, daPredefinicao) && instalacao.length
          ? a.construcaoInstalacao(comandoParaMostrar(instalacao))
          : a.semConstrucao
        : servico.mode === 'preset' && servico.install?.length
          ? a.construcaoInstalacao(comandoParaMostrar(servico.install))
          : lendoPredefinicao
            ? a.conferindoPredefinicao
            : manifestoPossivel
              ? a.construcaoPossivel(manifestoPossivel, redeDaConstrucao.internet)
              : a.semConstrucao
  // O usuário só aparece quando foi escrito: vazio, vale o da imagem, como
  // num docker run.
  const usuario = servico.user?.trim() ?? ''
  const dockerfile =
    servico.mode === 'dockerfile'
      ? ((servico.files ?? []).find((f) => f.path === (servico.dockerfile || 'Dockerfile'))?.content ?? '')
      : ''
  const bases = dockerfile ? imagensDoDockerfile(dockerfile) : []
  const nomes = (servico.env ?? []).map((e) => e.name).filter(Boolean)
  const arquivos = arquivosEmOrdem(servico.files ?? [])
  const comInternet = redeDaConstrucao.internet
  const linha = (rotulo: string, valor: ReactNode) => (
    <div className="grid grid-cols-[9rem_1fr] gap-2 text-xs">
      <dt className="text-muted-foreground">{rotulo}</dt>
      <dd className="min-w-0">{valor}</dd>
    </div>
  )
  return (
    <div className="flex max-h-[55vh] flex-col gap-3 overflow-y-auto">
      <dl className="flex flex-col gap-1.5">
        {servico.mode !== 'dockerfile' &&
          linha(
            a.imagem,
            <span className="flex flex-wrap items-center gap-1.5">
              {codigo(servico.image)}
              {imagemPresente !== null && (
                <span className={imagemPresente ? 'text-status-ok' : 'text-status-warn'}>
                  {imagemPresente ? a.noComputador : a.precisaBaixar}
                </span>
              )}
            </span>,
          )}
        {bases.length > 0 &&
          linha(
            a.imagensDoDockerfile,
            <ul className="flex flex-col gap-0.5">
              {bases.map((ref) => {
                const p = presencas?.[ref]
                return (
                  <li key={ref} className="flex flex-wrap items-center gap-1.5">
                    {codigo(ref)}
                    {p !== undefined && p !== null && (
                      <span className={p ? 'text-status-ok' : 'text-status-warn'}>
                        {p ? a.noComputador : a.baixadaNaConstrucao}
                      </span>
                    )}
                  </li>
                )
              })}
            </ul>,
          )}
        {linha(a.comando, comando)}
        {linha(a.construcao, construcao)}
        {linha(
          a.redeConstrucao,
          <span>
            {redeDaConstrucao.internet ? a.internet : a.semRede}{' '}
            <span className="text-muted-foreground">({porqueDaRedeDaConstrucao(t, redeDaConstrucao)})</span>
          </span>,
        )}
        {usuario && linha(a.usuario, codigo(usuario))}
        {linha(
          a.variaveis,
          nomes.length > 0 ? <span className="font-mono text-[11px]">{nomes.join(', ')}</span> : a.semVariaveis,
        )}
        {linha(
          a.arquivos(arquivos.length),
          arquivos.length > 0 && (
            <ul className="font-mono text-[11px]">
              {arquivos.map((f) => (
                <li key={f.path} className="truncate">
                  {f.path}
                </li>
              ))}
            </ul>
          ),
        )}
      </dl>
      {comInternet && <p className="text-status-warn text-xs">{t.servicos.frases.avisoRede}</p>}
      {semPredefinicao && erroDaPredefinicao && (
        <div className="text-status-warn flex flex-wrap items-center gap-2 text-xs" role="alert">
          <span>
            {erroDaPredefinicao} {a.predefinicaoNaoLida}
          </span>
          {onTentarDeNovo && (
            <Button variant="outline" size="sm" onClick={onTentarDeNovo}>
              <RefreshCw /> {t.comum.acoes.tentarDeNovo}
            </Button>
          )}
        </div>
      )}
    </div>
  )
}
