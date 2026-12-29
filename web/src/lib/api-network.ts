import { put, request } from './api.ts'

export interface NetworkAccessStatus {
  allowLAN: boolean
  available: boolean
  managed: boolean
  addresses: string[]
}

/** Formata o endereço LAN com o protocolo e a porta da janela atual. */
export function urlDeRedeLocal(ip: string, locationLike?: Pick<Location, 'protocol' | 'port'>): string {
  const loc = locationLike ?? (typeof window !== 'undefined' ? window.location : undefined)
  const protocolo = loc?.protocol || 'http:'
  const porta = loc?.port ? `:${loc.port}` : ''
  const host = ip.includes(':') && !ip.startsWith('[') ? `[${ip}]` : ip
  return `${protocolo}//${host}${porta}`
}

export interface ClientCertRule {
  host: string
  certFile: string
  keyFile: string
  passphrase?: string
}

export interface TransportSettings {
  proxyUrl?: string
  noProxy?: string
  extraCaFile?: string
  clientCerts?: ClientCertRule[]
}

/** Cliente das rotas de exposição na rede local e transporte (GET/PUT /api/network*). */
export const apiNetwork = {
  get: (signal?: AbortSignal) => request<NetworkAccessStatus>('/network', { signal }),
  update: (allowLAN: boolean) => put<NetworkAccessStatus>('/network', { allowLAN }),
  getTransport: (signal?: AbortSignal) => request<TransportSettings>('/network/transport', { signal }),
  updateTransport: (cfg: TransportSettings) => put<TransportSettings>('/network/transport', cfg),
}
