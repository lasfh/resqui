import { memo, useEffect, useRef, useState } from 'react'
import { ArrowDown } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { formatarNumero, useTextos } from '@/i18n'
import { formatDuration, prettyJson } from '@/lib/format'
import type { SSEEvent } from '@/lib/types'
import { cn } from '@/lib/utils'

/** Tipos de evento que ganham cor própria no rótulo. */
type TipoEvento = 'ping' | 'message' | 'error' | 'done' | 'custom'

/** Nomes que, por convenção, encerram um fluxo. */
const NOMES_DE_FIM = ['done', 'end', 'complete', 'completed', 'close', 'closed', 'finish']

/**
 * Classifica o evento para o rótulo. O nome vem do servidor e pode ser
 * qualquer coisa; só o `message` (evento sem nome, o padrão do protocolo), o
 * ping e os nomes de erro e de fim ganham tratamento próprio.
 */
function rotuloDe(e: SSEEvent): { texto: string; tipo: TipoEvento } {
  if (e.comment !== undefined && e.comment !== null) return { texto: 'ping', tipo: 'ping' }

  const nome = (e.event ?? '').trim()
  if (!nome) return { texto: 'message', tipo: 'message' }

  const minusculo = nome.toLowerCase()
  if (minusculo.includes('error') || minusculo.includes('erro') || minusculo.includes('fail')) {
    return { texto: nome, tipo: 'error' }
  }
  if (NOMES_DE_FIM.includes(minusculo)) return { texto: nome, tipo: 'done' }
  return { texto: nome, tipo: 'custom' }
}

/**
 * Os eventos de uma resposta em fluxo, do primeiro ao último.
 *
 * A ordem é a de chegada, e não a inversa: um fluxo se lê como um log, e virar
 * a lista faria a rolagem pular para trás a cada evento novo. Enquanto o fluxo
 * corre, a lista acompanha o fim; subir para ler algo desliga o acompanhamento
 * e mostra o botão de voltar, porque puxar a tela de volta no meio de uma
 * leitura é pior do que ficar para trás.
 */
export function SSEEvents({
  events,
  running,
  total,
}: {
  events: SSEEvent[]
  running: boolean
  /** Tudo que chegou, inclusive o que já saiu da lista. */
  total: number
}) {
  const t = useTextos().resposta
  const caixa = useRef<HTMLDivElement>(null)
  const [seguindo, setSeguindo] = useState(true)

  useEffect(() => {
    const el = caixa.current
    if (!el) return
    if (seguindo) el.scrollTop = el.scrollHeight
  }, [events, seguindo])

  /**
   * Quem decide se ainda estamos no fim é a rolagem do leitor, e não a medida
   * depois de inserir os eventos: um lote grande nasce longe do fim e
   * desligaria o acompanhamento sozinho, que é o que travava a lista no topo.
   */
  const aoRolar = () => {
    const el = caixa.current
    if (el) setSeguindo(el.scrollHeight - el.scrollTop - el.clientHeight < 40)
  }

  const irParaOFim = () => {
    const el = caixa.current
    if (el) el.scrollTop = el.scrollHeight
    setSeguindo(true)
  }

  if (events.length === 0) {
    return (
      <p className="text-muted-foreground p-6 text-center text-sm">
        {running ? t.eventos.esperando : t.eventos.nenhum}
      </p>
    )
  }

  const escondidos = total - events.length

  return (
    <div className="relative flex h-full min-h-0 flex-col gap-2">
      {escondidos > 0 && (
        <p className="text-muted-foreground shrink-0 text-xs">
          {t.eventos.escondidos(formatarNumero(events.length), formatarNumero(total))}
        </p>
      )}

      <div
        ref={caixa}
        onScroll={aoRolar}
        className="min-h-0 flex-1 overflow-y-auto rounded-lg border"
      >
        {events.map((e) => (
          <Evento key={e.index} event={e} />
        ))}
      </div>

      {/* Só aparece quando há o que perder de vista: fluxo correndo e leitor
          fora do fim. Parado, ficar para trás não custa nada. */}
      {running && !seguindo && (
        <Button
          size="xs"
          onClick={irParaOFim}
          className="absolute bottom-3 left-1/2 -translate-x-1/2 shadow-md"
        >
          <ArrowDown /> {t.acompanharOFim}
        </Button>
      )}
    </div>
  )
}

/**
 * Memorizado de propósito: num fluxo rápido a lista repinta dez vezes por
 * segundo, e cada evento já chegou pronto — só as linhas novas precisam ser
 * montadas de novo.
 */
const Evento = memo(function Evento({ event }: { event: SSEEvent }) {
  const t = useTextos()
  const { texto, tipo } = rotuloDe(event)
  const ping = tipo === 'ping'
  const conteudo = ping ? (event.comment ?? '') : formatarDado(event.data ?? '')

  return (
    <div className="grid grid-cols-[5.5rem_1fr] gap-x-3 border-b px-3 py-1.5 last:border-b-0 even:bg-muted/25">
      <span
        data-kind={tipo}
        className="event-label mt-0.5 truncate rounded px-1.5 py-0.5 text-center font-mono text-[10px] font-medium"
        title={texto}
      >
        {texto}
      </span>

      <div className="flex min-w-0 items-baseline gap-2">
        <span className="text-muted-foreground font-mono text-[10px] tabular-nums">
          #{event.index}
        </span>
        {event.id && (
          <span className="text-muted-foreground truncate font-mono text-[10px]">
            {/* texto-fixo: id e retry são os nomes dos campos do protocolo SSE */}
            id {event.id}
          </span>
        )}
        {event.retry ? (
          <span className="text-muted-foreground font-mono text-[10px]">
            {/* texto-fixo: id e retry são os nomes dos campos do protocolo SSE */}
            retry {event.retry} ms
          </span>
        ) : null}
        <span className="text-muted-foreground ml-auto shrink-0 font-mono text-[10px] tabular-nums">
          {formatDuration(event.elapsedMs)}
        </span>
      </div>

      {/* O conteúdo alinha com o resto da linha, e não sob o rótulo: assim as
          mensagens formam uma coluna só, que é como se lê um log correndo. */}
      <pre
        className={cn(
          'col-start-2 overflow-x-auto font-mono text-xs whitespace-pre-wrap',
          ping && 'text-muted-foreground',
          !conteudo && 'text-muted-foreground/60 italic',
        )}
      >
        {conteudo || t.resposta.eventos.semConteudo}
      </pre>
    </div>
  )
})

/** JSON de um evento sai indentado; o resto vai como veio. */
function formatarDado(data: string): string {
  const cortado = data.trimStart()
  if (cortado.startsWith('{') || cortado.startsWith('[')) return prettyJson(data)
  return data
}
