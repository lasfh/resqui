import { request } from './api.ts'
import type { GRPCReflectResponse, RequestModel } from './types'

export interface GRPCReflectPayload {
  request: Partial<RequestModel>
  collectionId?: string
  environmentId?: string
}

export const apiGRPC = {
  /** Descobre serviços e métodos gRPC via Server Reflection ou arquivos .proto anexados. */
  reflect: (payload: GRPCReflectPayload, signal?: AbortSignal) =>
    request<GRPCReflectResponse>('/grpc/reflect', {
      method: 'POST',
      body: JSON.stringify(payload),
      signal,
    }),
}
