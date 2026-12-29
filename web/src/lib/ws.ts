// As extensões vão escritas para o módulo carregar direto no Node, nos testes.
import { temTokenDeSessao, type RunPayload } from './api.ts'
import { apiAuth } from './api-auth.ts'
import { idiomaAtual, textos } from '../i18n/index.ts'
import type { ResponseModel, WSMessage } from './types.ts'

/**
 * Uma sessão de WebSocket, vista pela interface.
 *
 * O navegador não fala com o servidor de destino: fala com o resqui, que abre
 * a conexão de verdade. É o que permite headers próprios (o WebSocket do
 * navegador não deixa escrever nenhum), variáveis resolvidas, autenticação da
 * coleção, certificado autoassinado aceito e a conversa no histórico.
 */
export interface SocketController {
  enviar: (texto: string) => void
  /** Sinaliza half-close do lado do cliente (usado em streaming gRPC). */
  encerrarEnvio: () => void
  /** Encerra a sessão combinando a despedida com o outro lado. */
  fechar: () => void
}

export interface SocketHandlers {
  /** O aperto de mão deu certo; a resposta traz status, headers e conexão. */
  onOpen: (response: ResponseModel) => void
  onMessage: (message: WSMessage) => void
  /** Fim da sessão, com o resumo da conversa e o código de fechamento. */
  onClosed: (response: ResponseModel) => void
  /** Falhou. A resposta vem junto quando o que falhou foi o aperto de mão. */
  onError: (mensagem: string, response?: ResponseModel) => void
}

/** Envelope que o resqui manda pelo socket de controle. */
interface Envelope {
  type: 'open' | 'message' | 'closed' | 'error'
  response?: ResponseModel
  message?: WSMessage
  error?: string
}

/** Endereço do socket de controle, no mesmo host de onde a página veio. */
function enderecoDoControle(ticket?: string): string {
  const url = new URL('api/ws', window.location.href)
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:'
  // No iframe do VS Code não há cookie SameSite=Strict: vai apenas um ticket
  // descartável de uso único, nunca o token de sessão ou o token mestre.
  if (ticket) url.searchParams.set('ticket', ticket)
  // Pelo mesmo motivo o idioma vai como `?lang=`, e não em Accept-Language.
  url.searchParams.set('lang', idiomaAtual())
  return url.toString()
}

export function abrirSocket(payload: RunPayload, handlers: SocketHandlers): SocketController {
  let ws: WebSocket | null = null
  let encerrado = false
  let pendente: AbortController | null = null

  const conectar = (ticket?: string) => {
    if (encerrado) return
    const socket = new WebSocket(enderecoDoControle(ticket))
    ws = socket

    socket.onopen = () => socket.send(JSON.stringify({ type: 'start', ...payload }))

    socket.onmessage = (evento) => {
      let envelope: Envelope
      try {
        envelope = JSON.parse(evento.data as string) as Envelope
      } catch {
        return
      }
      switch (envelope.type) {
        case 'open':
          if (envelope.response) handlers.onOpen(envelope.response)
          break
        case 'message':
          if (envelope.message) handlers.onMessage(envelope.message)
          break
        case 'closed':
          encerrado = true
          if (envelope.response) handlers.onClosed(envelope.response)
          socket.close(1000)
          break
        case 'error':
          encerrado = true
          handlers.onError(envelope.error ?? textos().nucleo.conexao.falhaNoWebSocket, envelope.response)
          break
      }
    }

    socket.onclose = () => {
      // Fechar sem o `closed` significa que o resqui saiu do ar no meio — a
      // sessão com o destino morreu junto, e a tela precisa saber.
      if (!encerrado) {
        encerrado = true
        handlers.onError(textos().nucleo.conexao.conexaoCaiu)
      }
    }
  }

  if (temTokenDeSessao()) {
    const controller = new AbortController()
    pendente = controller
    apiAuth.ticketWebSocket(controller.signal).then(
      ({ ticket }) => {
        pendente = null
        conectar(ticket)
      },
      (err) => {
        pendente = null
        if (encerrado || (err instanceof DOMException && err.name === 'AbortError')) return
        encerrado = true
        handlers.onError(err instanceof Error ? err.message : textos().nucleo.conexao.falhaNoWebSocket)
      },
    )
  } else {
    conectar()
  }

  return {
    enviar: (texto) => {
      if (ws && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: 'send', data: texto }))
    },
    encerrarEnvio: () => {
      if (ws && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: 'end' }))
    },
    fechar: () => {
      if (pendente) {
        encerrado = true
        pendente.abort()
        pendente = null
        return
      }
      if (!ws) {
        encerrado = true
        return
      }
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'close', code: 1000, reason: '' }))
      } else {
        ws.close()
      }
    },
  }
}
