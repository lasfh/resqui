import { useCallback, useEffect, useState } from 'react'
import { useTextos } from '@/i18n'
import { ApiError } from '@/lib/api'
import { apiServicos, semMotorNaLista } from '@/lib/api-servicos'
import type { MockIsolationStatus } from '@/lib/ia-types'
import type { ServicePreset } from '@/lib/servicos-types'

/** Cache em memória das predefinições de serviço (imutáveis enquanto o servidor roda). */
let predefinicoesLidas: Promise<ServicePreset[]> | null = null

function lerPredefinicoes(): Promise<ServicePreset[]> {
  predefinicoesLidas ??= apiServicos.presets().catch((err: unknown) => {
    // Não guarda falhas para permitir retentativa.
    predefinicoesLidas = null
    throw err
  })
  return predefinicoesLidas
}

/** As predefinições, ou a mensagem de erro de quando não vieram. */
export function usePredefinicoes(): {
  predefinicoes: ServicePreset[] | null
  erro: string | null
  recarregar: () => void
} {
  const t = useTextos()
  const [predefinicoes, setPredefinicoes] = useState<ServicePreset[] | null>(null)
  const [erro, setErro] = useState<string | null>(null)
  const [vez, setVez] = useState(0)
  useEffect(() => {
    let vivo = true
    lerPredefinicoes()
      .then((lidas) => {
        if (!vivo) return
        setPredefinicoes(lidas)
        setErro(null)
      })
      .catch((err: unknown) => {
        if (vivo) setErro(err instanceof ApiError && err.message ? err.message : t.servicos.predefinicoes.erroAoLer)
      })
    return () => {
      vivo = false
    }
  }, [t, vez])
  const recarregar = useCallback(() => {
    setErro(null)
    setVez((v) => v + 1)
  }, [])
  return { predefinicoes, erro, recarregar }
}

/** Normaliza a referência de imagem (remove prefixo `docker.io/`/`library/` e adiciona `:latest`). */
export function referenciaNormal(ref: string): string {
  let r = ref.trim().replace(/^docker\.io\//, '').replace(/^library\//, '')
  const ultimo = r.split('/').pop() ?? ''
  if (!r.includes('@') && !ultimo.includes(':')) r = `${r}:latest`
  return r
}

export type ImagensDoComputador =
  | { tipo: 'lendo' }
  | { tipo: 'lista'; imagens: ReadonlySet<string> }
  | { tipo: 'semMotor'; motor: MockIsolationStatus }
  | { tipo: 'erro'; mensagem: string }

/** Lista imagens locais via `GET /api/services/images` e informa se Docker/Podman está disponível. */
export function useImagensDoComputador(): { imagens: ImagensDoComputador; verificar: () => void } {
  const t = useTextos()
  const [imagens, setImagens] = useState<ImagensDoComputador>({ tipo: 'lendo' })
  const [vez, setVez] = useState(0)
  useEffect(() => {
    let vivo = true
    apiServicos
      .images()
      .then((r) => {
        if (!vivo) return
        setImagens(
          semMotorNaLista(r)
            ? { tipo: 'semMotor', motor: r.engine }
            : { tipo: 'lista', imagens: new Set((r ?? []).map(referenciaNormal)) },
        )
      })
      .catch((err: unknown) => {
        if (vivo) {
          setImagens({
            tipo: 'erro',
            mensagem: err instanceof ApiError && err.message ? err.message : t.servicos.imagem.erroAoVerificar,
          })
        }
      })
    return () => {
      vivo = false
    }
  }, [t, vez])
  const verificar = useCallback(() => {
    setImagens({ tipo: 'lendo' })
    setVez((v) => v + 1)
  }, [])
  return { imagens, verificar }
}

