import { memo, useEffect, useRef, useState } from 'react'
import { ArrowDown, ArrowDownLeft, ArrowUpRight, Send } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { formatarNumero, useTextos } from '@/i18n'
import { formatBytes, formatDuration, prettyJson } from '@/lib/format'
import type { WSMessage } from '@/lib/types'

/**
 * A conversa de uma sessão de WebSocket, com o campo de escrita embaixo.
 *
 * Os dois lados ficam na mesma lista, em ordem de acontecimento: num socket
 * não há pergunta e resposta emparelhadas, e separar em duas colunas faria
 * perder justamente a ordem, que é o que se quer entender.
 */
export function WSMessages({
  messages,
  connected,
  total,
  onSend,
  onEndStream,
  canSend = true,
}: {
  messages: WSMessage[]
  /** Sessão de pé: só então dá para escrever. */
  connected: boolean
  /** A conversa inteira, inclusive o que já saiu da lista. */
  total: number
  /** Ausente, a conversa é só para ler e o campo de escrita não aparece. */
  onSend?: (texto: string) => void
  /** Callback opcional de half-close (ex.: streaming gRPC). */
  onEndStream?: () => void
  /** Desabilita a área de envio em fluxos apenas do servidor (server streaming). */
  canSend?: boolean
}) {
  const t = useTextos()
  const caixa = useRef<HTMLDivElement>(null)
  const [seguindo, setSeguindo] = useState(true)
  const [rascunho, setRascunho] = useState('')
  const [estadoEnvio, setEstadoEnvio] = useState({ conectado: connected, encerrado: false })
  if (estadoEnvio.conectado !== connected) {
    setEstadoEnvio({ conectado: connected, encerrado: false })
  }
  const envioEncerrado = estadoEnvio.encerrado

  useEffect(() => {
    const el = caixa.current
    if (el && seguindo) el.scrollTop = el.scrollHeight
  }, [messages, seguindo])

  // Quem decide se ainda estamos no fim é a rolagem de quem lê, e não a medida
  // depois de inserir: um lote grande nasce longe do fim e desligaria sozinho.
  const aoRolar = () => {
    const el = caixa.current
    if (el) setSeguindo(el.scrollHeight - el.scrollTop - el.clientHeight < 40)
  }

  const enviar = () => {
    const texto = rascunho
    if (!texto || !connected || envioEncerrado || !onSend) return
    onSend(texto)
    setRascunho('')
    setSeguindo(true)
  }

  const escondidas = total - messages.length

  return (
    <div className="flex h-full min-h-0 flex-col gap-2">
      {escondidas > 0 && (
        <p className="text-muted-foreground shrink-0 text-xs">
          {t.resposta.mensagens.escondidas(formatarNumero(messages.length), formatarNumero(total))}
        </p>
      )}

      <div className="relative min-h-0 flex-1">
        <div
          ref={caixa}
          onScroll={aoRolar}
          className="h-full min-h-0 overflow-y-auto rounded-lg border"
        >
          {messages.length === 0 ? (
            <p className="text-muted-foreground p-6 text-center text-sm">
              {connected ? t.resposta.mensagens.conectado : t.resposta.mensagens.nenhuma}
            </p>
          ) : (
            messages.map((m) => <Mensagem key={m.index} message={m} />)
          )}
        </div>

        {connected && !seguindo && (
          <Button
            size="xs"
            onClick={() => {
              const el = caixa.current
              if (el) el.scrollTop = el.scrollHeight
              setSeguindo(true)
            }}
            className="absolute bottom-3 left-1/2 -translate-x-1/2 shadow-md"
          >
            <ArrowDown /> {t.resposta.acompanharOFim}
          </Button>
        )}
      </div>

      {onSend && canSend && (
        <div className="border-input bg-background focus-within:border-ring focus-within:ring-ring/50 flex shrink-0 items-center gap-2 rounded-lg border p-1.5 shadow-xs transition-[color,box-shadow] focus-within:ring-[3px] has-[textarea:disabled]:opacity-60">
          <textarea
            value={rascunho}
            onChange={(e) => setRascunho(e.target.value)}
            onKeyDown={(e) => {
              // Enter manda, como num chat; Shift+Enter quebra linha, porque um
              // JSON de várias linhas é o que mais se manda por aqui.
              if (e.key === 'Enter' && !e.shiftKey) {
                e.preventDefault()
                enviar()
              }
            }}
            disabled={!connected || envioEncerrado}
            rows={1}
            placeholder={
              !connected
                ? t.resposta.mensagens.encerrada
                : envioEncerrado
                  ? t.resposta.mensagens.envioFinalizado
                  : t.resposta.mensagens.escrever
            }
            spellCheck={false}
            className="placeholder:text-muted-foreground max-h-40 min-h-8 flex-1 resize-y bg-transparent px-2 py-[7px] font-mono text-xs leading-[18px] [field-sizing:content] focus:outline-none disabled:cursor-not-allowed"
          />
          <div className="flex shrink-0 items-center gap-1.5 self-end">
            {onEndStream && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => {
                  onEndStream()
                  setEstadoEnvio({ conectado: connected, encerrado: true })
                }}
                disabled={!connected || envioEncerrado}
              >
                {t.resposta.mensagens.finalizarEnvio}
              </Button>
            )}
            <Button size="sm" onClick={enviar} disabled={!connected || envioEncerrado || !rascunho}>
              <Send /> {t.comum.acoes.enviar}
            </Button>
          </div>
        </div>
      )}
    </div>
  )
}

/** Memorizada: numa conversa movimentada só as linhas novas precisam montar. */
const Mensagem = memo(function Mensagem({ message }: { message: WSMessage }) {
  const t = useTextos().resposta.mensagens
  const saiu = message.direction === 'out'

  return (
    <div className="grid grid-cols-[5.5rem_1fr] gap-x-3 border-b px-3 py-1.5 last:border-b-0 even:bg-muted/25">
      <span
        data-kind={message.direction}
        className="event-label mt-0.5 flex items-center justify-center gap-1 rounded px-1.5 py-0.5 font-mono text-[10px] font-medium"
      >
        {saiu ? <ArrowUpRight className="size-3" /> : <ArrowDownLeft className="size-3" />}
        {saiu ? t.enviada : t.recebida}
      </span>

      <div className="flex min-w-0 items-baseline gap-2">
        <span className="text-muted-foreground font-mono text-[10px] tabular-nums">
          #{message.index}
        </span>
        {message.binary && (
          <span className="text-muted-foreground font-mono text-[10px]">{t.binaria}</span>
        )}
        <span className="text-muted-foreground ml-auto shrink-0 font-mono text-[10px] tabular-nums">
          {formatBytes(message.size)} · {formatDuration(message.elapsedMs)}
        </span>
      </div>

      <pre className="col-start-2 overflow-x-auto font-mono text-xs whitespace-pre-wrap">
        {formatarConteudo(message)}
      </pre>
    </div>
  )
})

/** JSON sai indentado; binário fica como veio, em base64. */
function formatarConteudo(m: WSMessage): string {
  if (m.binary) return m.data
  const cortado = m.data.trimStart()
  if (cortado.startsWith('{') || cortado.startsWith('[')) return prettyJson(m.data)
  return m.data
}
