import { del, post, request } from './api.ts'

export interface EstadoDeAutenticacao {
  authRequired: boolean
  authenticated: boolean
}

export interface TicketWebSocket {
  ticket: string
}

/** Cliente das rotas de sessão da interface e ticket de uso único do WebSocket. */
export const apiAuth = {
  status: (signal?: AbortSignal) => request<EstadoDeAutenticacao>('/auth/status', { signal }),
  entrar: (token: string) =>
    post<{ authenticated: boolean }>('/auth/session', { token, mode: 'cookie' }),
  sair: () => del('/auth/session'),
  ticketWebSocket: (signal?: AbortSignal) =>
    request<TicketWebSocket>('/ws/ticket', { method: 'POST', signal }),
}
