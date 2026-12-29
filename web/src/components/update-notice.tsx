import { useEffect, useState } from 'react'
import { ArrowUpCircle, ExternalLink, X } from 'lucide-react'
import { useTextos } from '@/i18n'
import {
  aoMudarStatusAtualizacao,
  apiUpdate,
  urlDeReleaseSegura,
  type UpdateStatus,
} from '@/lib/api-update'

const CHAVE_DISPENSADA = 'resqui.update.dismissed'

function lerDispensada(): string {
  try {
    return window.sessionStorage.getItem(CHAVE_DISPENSADA) ?? ''
  } catch {
    return ''
  }
}

/**
 * Aviso discreto exibido no rodapé da barra lateral quando há uma nova versão
 * estável disponível e a verificação automática está ligada.
 */
export function UpdateNotice() {
  const t = useTextos()
  const l = t.configuracoes.atualizacoes
  const [estado, setEstado] = useState<UpdateStatus | null>(null)
  const [dispensada, setDispensada] = useState<string>(lerDispensada)

  useEffect(() => {
    const ctrl = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined

    apiUpdate
      .get(ctrl.signal)
      .then((res) => {
        setEstado(res)
        // A verificação inicial do servidor roda após ~5 s da subida; faz uma
        // segunda leitura para exibir o aviso sem exigir recarregar a página.
        if (res.available && res.enabled && !res.checkedAt) {
          timer = setTimeout(() => {
            apiUpdate
              .get(ctrl.signal)
              .then((proximo) => setEstado(proximo))
              .catch(() => {})
          }, 7000)
        }
      })
      .catch(() => {})

    const off = aoMudarStatusAtualizacao((res) => setEstado(res))
    return () => {
      ctrl.abort()
      if (timer) clearTimeout(timer)
      off()
    }
  }, [])

  if (
    !estado ||
    !estado.available ||
    !estado.enabled ||
    !estado.updateAvailable ||
    !estado.latestVersion ||
    dispensada === estado.latestVersion
  ) {
    return null
  }

  const link = urlDeReleaseSegura(estado.releaseUrl)
  const dispensar = () => {
    const versao = estado.latestVersion ?? ''
    setDispensada(versao)
    try {
      window.sessionStorage.setItem(CHAVE_DISPENSADA, versao)
    } catch {
      // sessionStorage indisponível: mantém apenas em memória.
    }
  }

  return (
    <div
      role="status"
      className="flex items-center gap-1.5 rounded-md border border-emerald-500/30 bg-emerald-500/[0.08] px-2.5 py-1.5 text-[11px] text-emerald-500"
    >
      <ArrowUpCircle className="size-3.5 shrink-0" aria-hidden />
      {link ? (
        <a
          href={link}
          target="_blank"
          rel="noopener noreferrer"
          className="flex min-w-0 flex-1 items-center gap-1 truncate font-medium hover:underline"
          title={l.verRelease}
        >
          <span className="truncate">{l.novaVersao(estado.latestVersion)}</span>
          <ExternalLink className="size-3 shrink-0" aria-hidden />
        </a>
      ) : (
        <span className="min-w-0 flex-1 truncate font-medium">
          {l.novaVersao(estado.latestVersion)}
        </span>
      )}
      <button
        type="button"
        onClick={dispensar}
        aria-label={l.dispensar}
        title={l.dispensar}
        className="hover:bg-emerald-500/15 focus-visible:ring-ring flex size-5 shrink-0 items-center justify-center rounded transition-colors outline-none focus-visible:ring-1"
      >
        <X className="size-3" aria-hidden />
      </button>
    </div>
  )
}
