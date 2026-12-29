import { useEffect, useId, useMemo, useState } from 'react'
import { toast } from 'sonner'
import { AlertTriangle, Container, Download, ExternalLink, Loader2, Play, Sparkles, Trash2 } from 'lucide-react'
import { CodeBlock } from '@/components/code-block'
import { PontoDoEstado } from '@/components/service-header'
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
import { useWorkspace } from '@/hooks/use-workspace'
import { reportError } from '@/hooks/workspace/feedback'
import { injetarStatus, useServicoAoVivo } from '@/hooks/workspace/use-servico-ao-vivo'
import { formatarDuracao, formatarNumero, type Textos } from '@/i18n'
import { apiServicos } from '@/lib/api-servicos'
import { diffDeLinhas, type DiffDeLinhas } from '@/lib/diff-de-linhas'
import { comoFrase } from '@/lib/format'
import type { Language } from '@/lib/highlight'
import { aplicarServico, mensagemDoErro, type FimDoServicoGerado } from '@/lib/geracao-acoes'
import {
  arquivoEmDestaque,
  estadoPedeCorrecao,
  marcasDosArquivos,
  rascunhoMuda,
  type ArquivoDoRascunho,
  type MarcaDoArquivo,
} from '@/lib/geracao-servico'
import type { GeneratedService, MockGenerationResult } from '@/lib/ia-types'
import {
  linguagemDoArquivo,
  nomeDoStatus,
  nomeLivre,
  ofereceBaixar,
  prefixoLivre,
  servicoAlterado,
  type OcupadosNaColecao,
} from '@/lib/servicos'
import type { MockService, ServicePreset } from '@/lib/servicos-types'
import { idDaAbaDeServico } from '@/lib/tabs'
import { cn } from '@/lib/utils'

/** O que já se gravou deste rascunho: o serviço criado ou atualizado. */
export type GravadoDoRascunho = Extract<FimDoServicoGerado, { tipo: 'criado' | 'atualizado' }>

/**
 * Prévia somente leitura de um serviço gerado por IA (arquivos, diff, notas,
 * avisos e consumo) com ações para criar/atualizar, ajustar ou descartar.
 * Todo texto vindo do modelo é renderizado como texto puro, nunca como HTML.
 */
export function RascunhoDoServico({
  t,
  collectionId,
  resultado,
  gerado,
  predefinicoes,
  ocupados,
  alvos,
  local = false,
  gravado,
  onGravado,
  onAjustar,
  onDescartar,
  onCorrigir,
  noChat = false,
}: {
  t: Textos
  collectionId: string
  resultado: MockGenerationResult
  gerado: GeneratedService
  predefinicoes: ServicePreset[] | null
  /** Os nomes e prefixos da coleção: o cabeçalho de um serviço novo diz os que serão usados. */
  ocupados: OcupadosNaColecao | null
  /** As requisições marcadas na geração deste rascunho: vão gravadas no serviço (`aiTargets`). */
  alvos: readonly string[]
  local?: boolean
  /** Este rascunho já foi gravado: o que ficou. */
  gravado: GravadoDoRascunho | null
  onGravado: (feito: GravadoDoRascunho) => void
  /** Sem ele, não há "Ajustar": no chat, o ajuste é o próprio campo do pedido. */
  onAjustar?: () => void
  onDescartar: () => void
  /** O "Corrigir com IA" da linha de estado, quando o serviço gravado falha. */
  onCorrigir: () => void
  /** Dentro da resposta do chat: gravar não mostra aviso, porque a resposta já diz "aplicada". */
  noChat?: boolean
}) {
  const ws = useWorkspace()
  const s = t.ia.servico
  const prefixo = useId()
  const revisao = gerado.serviceId !== ''
  const atual = useServicoSalvo(revisao ? gerado.serviceId : null)
  const [gravando, setGravando] = useState(false)
  const [erro, setErro] = useState<string | null>(null)
  // A confirmação da aba com mudanças não salvas: o "Atualizar" espera a resposta.
  const [confirmacao, setConfirmacao] = useState<{ nome: string; responder: (ok: boolean) => void } | null>(null)

  const arquivos = useMemo(
    () => marcasDosArquivos(revisao ? (atual.servico?.files ?? null) : null, gerado),
    [revisao, atual.servico, gerado],
  )
  const preset = predefinicoes?.find((p) => p.id === (atual.servico?.preset ?? gerado.preset)) ?? null
  const linguagem = preset?.name ?? (atual.servico?.preset || gerado.preset)
  const [escolhido, setEscolhido] = useState<string | null>(null)
  const caminho = escolhido && arquivos.some((a) => a.path === escolhido) ? escolhido : arquivoEmDestaque(arquivos)
  const arquivo = arquivos.find((a) => a.path === caminho) ?? null

  const muda = rascunhoMuda(arquivos)
  const lendo = revisao && atual.lendo
  const podeGravar = !gravado && !gravando && !lendo && (revisao ? !!atual.servico && muda : arquivos.length > 0)

  const gravar = async () => {
    setGravando(true)
    setErro(null)
    const fim = await aplicarServico(apiServicos, {
      collectionId,
      gerado,
      preset: predefinicoes?.find((p) => p.id === gerado.preset) ?? null,
      alvos,
      confirmar: (salvo) => {
        // A aba aberta deste serviço, com edição que o salvo não tem: os
        // arquivos gerados vão por cima, e ela passa a mostrar o resultado.
        const rascunho = ws.serviceDraftOf(idDaAbaDeServico(salvo.id))
        if (!rascunho || !servicoAlterado(rascunho, salvo)) return true
        return new Promise<boolean>((responder) => setConfirmacao({ nome: salvo.name, responder }))
      },
    })
    setGravando(false)
    if (fim.tipo === 'erro') {
      setErro(fim.mensagem)
      return
    }
    if (fim.tipo === 'desistiu') return
    // No chat a resposta passa a dizer "aplicada" e mostra o estado do
    // serviço: o aviso de sucesso só cobriria o campo do pedido e o botão de
    // enviar.
    if (!noChat) toast.success(fim.tipo === 'criado' ? s.criado(fim.servico.name) : s.atualizado(fim.servico.name))
    onGravado(fim)
  }

  const responder = (ok: boolean) => {
    confirmacao?.responder(ok)
    setConfirmacao(null)
  }

  const cabecalho = revisao
    ? s.cabecalhoRevisao(atual.servico?.name ?? gravado?.servico.name ?? '')
    : gravado
      ? s.cabecalhoNovo(linguagem, gravado.servico.name, gravado.servico.pathPrefix)
      : ocupados
        ? cabecalhoDoNovo(t, linguagem, gerado.name || gerado.preset, ocupados)
        : linguagem

  return (
    <>
      {/* Depois de criar ou atualizar, "nada foi salvo ainda" já não vale. */}
      {!gravado && (
        <p className="text-muted-foreground text-xs">{revisao ? s.rascunhoDicaRevisao : s.rascunhoDica}</p>
      )}

      <section className="flex flex-col gap-2" aria-labelledby={`${prefixo}-ia-servico-rascunho`}>
        <h3 id={`${prefixo}-ia-servico-rascunho`} className="flex flex-wrap items-center gap-2 text-sm font-semibold">
          <Container className="size-4 shrink-0" aria-hidden />
          <span className="min-w-0 break-all">{cabecalho}</span>
          {gravado && <Badge variant="secondary">{s.gravado}</Badge>}
        </h3>

        {revisao && atual.erro !== null && (
          <p className="text-destructive text-xs">{comoFrase(atual.erro) || s.erroAoLerAtual}</p>
        )}
        {lendo ? (
          <p className="text-muted-foreground flex items-center gap-1.5 text-xs" role="status">
            <Loader2 className="size-3.5 animate-spin" aria-hidden /> {t.ia.servico.lendoServico}
          </p>
        ) : arquivos.length === 0 ? (
          <p className="text-muted-foreground rounded-md border p-3 text-center text-xs">{s.semArquivos}</p>
        ) : (
          // Lado a lado quando a área é larga, pela largura dela e não da
          // janela: o mesmo rascunho vai no diálogo e no painel IA, que pode
          // ser estreito (arranjo "ao lado").
          <div className="@container">
            <div className="grid min-h-0 gap-3 @xl:grid-cols-[14rem_1fr]">
              <ListaDeArquivos t={t} arquivos={arquivos} escolhido={caminho} onEscolher={setEscolhido} />
              {arquivo && <ArquivoEscolhido key={arquivo.path} t={t} arquivo={arquivo} />}
            </div>
          </div>
        )}
        {revisao && !lendo && atual.servico && !muda && arquivos.length > 0 && (
          <p className="text-muted-foreground text-xs">{s.semMudanca}</p>
        )}
      </section>

      {erro && (
        <p
          role="alert"
          className="border-destructive/40 bg-destructive/5 text-destructive flex items-start gap-1.5 rounded-md border px-2.5 py-2 text-xs"
        >
          <AlertTriangle className="mt-px size-3.5 shrink-0" aria-hidden />
          <span className="whitespace-pre-wrap">{comoFrase(erro)}</span>
        </p>
      )}

      {gravado && (
        <EstadoDoServicoGerado t={t} serviceId={gravado.servico.id} collectionId={collectionId} onCorrigir={onCorrigir} />
      )}

      {resultado.notes.trim() && (
        <section className="flex flex-col gap-1" aria-labelledby={`${prefixo}-ia-servico-notas`}>
          <h3 id={`${prefixo}-ia-servico-notas`} className="text-sm font-semibold">
            {t.ia.geracao.notas}
          </h3>
          <p className="text-xs whitespace-pre-wrap">{resultado.notes}</p>
        </section>
      )}

      {resultado.warnings.length > 0 && <Avisos t={t} avisos={resultado.warnings} />}

      <Consumo t={t} resultado={resultado} local={local} />

      {/* Os botões grudam no pé da área que rola, enquanto o rascunho passa por
          ele: no chat, só dentro da resposta, sem cobrir as de baixo. */}
      <div
        className={cn(
          'bg-background sticky bottom-0 flex flex-wrap items-center justify-end gap-2 border-t',
          noChat ? 'py-2' : 'pt-3',
        )}
      >
        <Button variant="ghost" className="mr-auto" onClick={onDescartar} disabled={gravando}>
          <Trash2 /> {t.ia.geracao.descartar}
        </Button>
        {onAjustar && (
          <Button variant="outline" onClick={onAjustar} disabled={gravando}>
            <Sparkles /> {t.ia.geracao.ajustar}
          </Button>
        )}
        {!gravado && (
          <Button onClick={() => void gravar()} disabled={!podeGravar}>
            {gravando ? <Loader2 className="animate-spin" /> : <Container />}
            {gravando ? s.gravando : revisao ? s.atualizar : s.criar}
          </Button>
        )}
      </div>

      {/* Dentro do conteúdo do diálogo, como as outras confirmações: o Esc e
          o clique fora fecham só ela. Fechar sem escolher é desistir. */}
      <AlertDialog open={confirmacao !== null} onOpenChange={(aberto) => !aberto && responder(false)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{s.abaSujaTitulo(confirmacao?.nome ?? '')}</AlertDialogTitle>
            <AlertDialogDescription>{s.abaSujaTexto}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel onClick={() => responder(false)}>{t.comum.acoes.cancelar}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => responder(true)}
            >
              {s.atualizarMesmoAssim}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}

/**
 * O nome e o prefixo que "Criar serviço" vai usar, calculados como
 * `servicoGerado` os calcula — o servidor só os confirma ao gravar.
 */
function cabecalhoDoNovo(t: Textos, linguagem: string, base: string, ocupados: OcupadosNaColecao): string {
  const nome = nomeLivre(base, ocupados.nomes)
  return t.ia.servico.cabecalhoNovo(linguagem, nome, prefixoLivre(nome, ocupados.prefixos))
}

/** O serviço salvo, lido inteiro (com os arquivos) para as marcas e as diferenças da revisão. */
function useServicoSalvo(serviceId: string | null): { lendo: boolean; servico: MockService | null; erro: string | null } {
  const [lido, setLido] = useState<{ de: string; servico: MockService | null; erro: string | null } | null>(null)
  useEffect(() => {
    if (!serviceId) return
    let vivo = true
    apiServicos
      .get(serviceId)
      .then((r) => vivo && setLido({ de: serviceId, servico: r.service, erro: null }))
      .catch((err: unknown) => {
        if (vivo) setLido({ de: serviceId, servico: null, erro: mensagemDoErro(err, '') })
      })
    return () => {
      vivo = false
    }
  }, [serviceId])
  if (!serviceId) return { lendo: false, servico: null, erro: null }
  if (lido?.de !== serviceId) return { lendo: true, servico: null, erro: null }
  // Falhou sem mensagem do servidor: texto vazio, e quem desenha põe a da tela.
  return { lendo: false, servico: lido.servico, erro: lido.servico ? null : (lido.erro ?? '') }
}

const COR_DA_MARCA: Record<MarcaDoArquivo, string> = {
  novo: 'text-status-ok',
  alterado: 'text-status-warn',
  removido: 'text-destructive',
  igual: 'text-muted-foreground',
}

/** A lista de arquivos do rascunho, com a marca de cada um. */
function ListaDeArquivos({
  t,
  arquivos,
  escolhido,
  onEscolher,
}: {
  t: Textos
  arquivos: ArquivoDoRascunho[]
  escolhido: string | null
  onEscolher: (caminho: string) => void
}) {
  const s = t.ia.servico
  return (
    <nav aria-label={s.arquivos} className="min-w-0">
      <ul className="max-h-80 overflow-y-auto rounded-md border">
        {arquivos.map((a) => (
          <li key={a.path} className="border-b last:border-b-0">
            <button
              type="button"
              onClick={() => onEscolher(a.path)}
              aria-current={a.path === escolhido || undefined}
              className={cn(
                'hover:bg-accent/60 flex w-full items-baseline gap-2 px-2 py-1 text-left text-xs',
                a.path === escolhido && 'bg-accent',
              )}
            >
              <span className={cn('min-w-0 flex-1 truncate font-mono', a.marca === 'removido' && 'line-through')} title={a.path}>
                {a.path}
              </span>
              <span className={cn('shrink-0 text-[11px]', COR_DA_MARCA[a.marca])}>{s.marcas[a.marca]}</span>
            </button>
          </li>
        ))}
      </ul>
    </nav>
  )
}

/**
 * O arquivo escolhido: o conteúdo que fica, só leitura, com a cor da
 * linguagem pela extensão; no alterado, "Ver diferenças" (ligado de início)
 * troca o conteúdo pelas linhas que entram e saem. O chat o usa também para o
 * código de um mock ajustado, com a linguagem e o rótulo dele.
 */
export function ArquivoEscolhido({
  t,
  arquivo,
  linguagem,
  rotulo,
}: {
  t: Textos
  arquivo: ArquivoDoRascunho
  /** A linguagem do realce; sem ela, a da extensão do caminho. */
  linguagem?: Language
  /** O nome do grupo para o leitor de tela; sem ele, "Conteúdo de <caminho>". */
  rotulo?: string
}) {
  const s = t.ia.servico
  const [verDiff, setVerDiff] = useState(arquivo.marca === 'alterado')
  const diff = useMemo(
    () => (verDiff && arquivo.marca === 'alterado' ? diffDeLinhas(arquivo.antes, arquivo.depois) : null),
    [verDiff, arquivo],
  )
  // Um id por arquivo desenhado: no chat pode haver mais de um na tela.
  const idCaixa = `ia-ver-diff-${useId()}`
  return (
    <div className="flex min-w-0 flex-col gap-2" role="group" aria-label={rotulo ?? s.conteudoDe(arquivo.path)}>
      {arquivo.marca === 'alterado' && (
        <div className="flex items-center gap-2 text-xs">
          <input
            id={idCaixa}
            type="checkbox"
            checked={verDiff}
            onChange={(e) => setVerDiff(e.target.checked)}
            className="accent-primary size-3.5 shrink-0 cursor-pointer"
          />
          <label htmlFor={idCaixa} className="cursor-pointer">
            {s.verDiferencas}
          </label>
          {diff && !diff.grandeDemais && (
            <span className="text-muted-foreground ml-auto">
              {/* O diff não conta a quebra do fim do arquivo como linha: sem
                  nada a entrar nem a sair, é só ela que muda. */}
              {diff.mais === 0 && diff.menos === 0 ? s.soQuebraFinal : s.resumoDoDiff(diff.mais, diff.menos)}
            </span>
          )}
        </div>
      )}
      {arquivo.marca === 'removido' && <p className="text-muted-foreground text-xs">{s.arquivoRemovido}</p>}
      {diff && !diff.grandeDemais ? (
        <Diferencas t={t} diff={diff} />
      ) : (
        <>
          {diff?.grandeDemais && <p className="text-muted-foreground text-xs">{s.grandeDemais}</p>}
          <CodeBlock
            code={arquivo.marca === 'removido' ? arquivo.antes : arquivo.depois}
            language={linguagem ?? linguagemDoArquivo(arquivo.path)}
            className={cn('max-h-96', arquivo.marca === 'removido' && 'opacity-60')}
          />
        </>
      )}
    </div>
  )
}

/** As diferenças de um arquivo: `-` e `+` com o contexto, e os trechos iguais recolhidos numa linha. */
export function Diferencas({ t, diff }: { t: Textos; diff: Extract<DiffDeLinhas, { grandeDemais: false }> }) {
  return (
    <pre className="bg-muted/40 max-h-96 overflow-auto rounded-lg border py-2 font-mono text-xs leading-relaxed">
      {diff.trechos.map((trecho, i) =>
        trecho.tipo === 'recolhido' ? (
          <div key={i} className="text-muted-foreground bg-muted/60 px-3 py-0.5 text-[11px] italic">
            {t.ia.servico.linhasIguais(trecho.quantas)}
          </div>
        ) : (
          trecho.linhas.map((l, j) => (
            <div
              key={`${i}-${j}`}
              className={cn(
                'px-3 whitespace-pre-wrap',
                l.tipo === 'mais' && 'bg-status-ok/10',
                l.tipo === 'menos' && 'bg-destructive/10',
              )}
            >
              <span aria-hidden className="text-muted-foreground mr-2 inline-block w-3 select-none">
                {l.tipo === 'mais' ? '+' : l.tipo === 'menos' ? '-' : ' '}
              </span>
              {l.texto}
            </div>
          ))
        ),
      )}
    </pre>
  )
}

/**
 * O estado ao vivo do serviço gravado pela geração, pela mesma ligação SSE da
 * aba dele: o ponto e o nome do estado; "Ligar o servidor mock" quando ele
 * espera a porta, "Baixar a imagem" quando ela falta, "Corrigir com IA"
 * quando ele falha, e "Abrir serviço". Sem Docker nem Podman, a mensagem crua
 * da conexão não aparece: o nome do estado já diz o que falta.
 */
export function EstadoDoServicoGerado({
  t,
  serviceId,
  collectionId,
  onCorrigir,
  semAbrirAba = false,
}: {
  t: Textos
  serviceId: string
  collectionId: string
  onCorrigir?: () => void
  /** No chat da própria aba do serviço, "Abrir serviço" não leva a lugar nenhum. */
  semAbrirAba?: boolean
}) {
  const ws = useWorkspace()
  const s = t.ia.servico
  const vivo = useServicoAoVivo(serviceId)
  const status = vivo.console.status ?? ws.servicos.find((x) => x.service.id === serviceId)?.status ?? null
  const detalhe = status?.state === 'no-engine' ? '' : (status?.detail ?? '')
  const [baixando, setBaixando] = useState(false)
  // O mock só se liga pela coleção ativa: é ela que o workspace controla.
  const daAtiva = ws.activeCollectionId === collectionId
  const mockDesligado =
    daAtiva && (status?.reason === 'port-off' || (ws.mockServer?.collectionId === collectionId && !ws.mockServer.running))

  const baixar = () => {
    setBaixando(true)
    apiServicos
      .pull(serviceId)
      .then(({ status: novo }) => {
        injetarStatus(serviceId, novo)
        ws.atualizarStatusDoServico(novo)
      })
      .catch((err: unknown) => reportError(err, t.servicos.imagem.erroAoBaixar))
      .finally(() => {
        setBaixando(false)
        void ws.reloadServicos()
      })
  }

  return (
    <div className="flex flex-wrap items-center gap-2 rounded-md border px-2.5 py-2 text-xs" role="status" aria-live="polite">
      <PontoDoEstado state={status?.state ?? 'stopped'} />
      <span className="font-medium">{nomeDoStatus(t, status)}</span>
      {detalhe && <span className="text-muted-foreground min-w-0 truncate" title={detalhe}>{detalhe}</span>}
      <span className="ml-auto flex flex-wrap gap-2">
        {mockDesligado && (
          <Button variant="outline" size="xs" onClick={() => void ws.applyMockServer({ enabled: true })}>
            <Play /> {s.ligarMock}
          </Button>
        )}
        {status && ofereceBaixar(status) && (
          <Button variant="outline" size="xs" onClick={baixar} disabled={baixando}>
            {baixando ? <Loader2 className="animate-spin" /> : <Download />} {s.baixarImagem}
          </Button>
        )}
        {onCorrigir && estadoPedeCorrecao(status?.state) && (
          <Button size="xs" onClick={onCorrigir}>
            <Sparkles /> {s.corrigirComErro}
          </Button>
        )}
        {!semAbrirAba && (
          <Button variant="ghost" size="xs" onClick={() => void ws.openService(serviceId)}>
            <ExternalLink /> {s.abrirAba}
          </Button>
        )}
      </span>
    </div>
  )
}

/** Até quantos avisos ficam à vista; passando disso, a lista vem recolhida. */
const AVISOS_A_VISTA = 3

/**
 * Avisos do servidor (no idioma do pedido), como lista. São até dois por
 * requisição: muitos vêm recolhidos, só com a contagem, para não empurrar o
 * resto da tela. `recolhido` recolhe sempre (as respostas antigas do chat).
 */
export function Avisos({ t, avisos, recolhido = false }: { t: Textos; avisos: string[]; recolhido?: boolean }) {
  const g = t.ia.geracao
  const lista = (
    <ul className="flex list-disc flex-col gap-0.5 pl-4">
      {avisos.map((aviso, i) => (
        <li key={i}>{comoFrase(aviso)}</li>
      ))}
    </ul>
  )
  if (recolhido || avisos.length > AVISOS_A_VISTA) {
    return (
      <details className="border-status-warn/40 bg-status-warn/10 rounded-md border px-2.5 py-2 text-xs">
        <summary className="cursor-pointer font-medium">{g.avisosContagem(avisos.length)}</summary>
        <div className="pt-1">{lista}</div>
      </details>
    )
  }
  return (
    <div className="border-status-warn/40 bg-status-warn/10 flex flex-col gap-1 rounded-md border px-2.5 py-2 text-xs">
      <span className="font-medium">{g.avisos}</span>
      {lista}
    </div>
  )
}

/**
 * Os tokens, "sem custo por token" (num local), o modelo e a duração da
 * geração. A entrada é a total: os tokens novos mais os lidos e os gravados no
 * cache, que o servidor manda separados. O detalhe fica na dica do mouse.
 */
export function Consumo({ t, resultado, local }: { t: Textos; resultado: MockGenerationResult; local: boolean }) {
  const g = t.ia.geracao
  const { inputTokens: novos, outputTokens, cacheReadTokens: lidos, cacheCreationTokens: gravados } = resultado.usage
  return (
    <p
      className="text-muted-foreground text-xs"
      title={
        lidos > 0 || gravados > 0
          ? g.tokensDoCache(formatarNumero(novos), formatarNumero(lidos), formatarNumero(gravados))
          : undefined
      }
    >
      <span className="font-medium">{g.consumo}: </span>
      {g.tokens(formatarNumero(novos + lidos + gravados), formatarNumero(outputTokens))}
      {local && (
        <>
          {' · '}
          {g.semCustoPorToken}
        </>
      )}
      {' · '}
      {g.modeloEDuracao(resultado.model, formatarDuracao(resultado.durationMs))}
    </p>
  )
}
