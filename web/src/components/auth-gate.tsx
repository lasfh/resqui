import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { KeyRound } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useTextos } from '@/i18n'
import { aoPerderSessao, ApiError, definirTokenDeSessao } from '@/lib/api'
import { apiAuth } from '@/lib/api-auth'
import { incorporacao } from '@/lib/incorporacao'

type Estado = 'verificando' | 'autenticado' | 'bloqueado' | 'erro'

const ESPERA_DO_HOST_MS = 3000

/**
 * Portão de autenticação que envolve a aplicação antes de carregar coleções e
 * workspaces:
 * - No navegador: valida o cookie HttpOnly via GET /api/auth/status; se não
 *   houver sessão, exibe a tela de desbloqueio (POST /api/auth/session).
 * - Na aba do VS Code (iframe): avisa `ready`, aguarda a sessão efêmera via
 *   `postMessage` (`auth`) e a mantém apenas em memória privada de módulo.
 */
export function AuthGate({ children }: { children: ReactNode }) {
  const t = useTextos().nucleo.desbloqueio
  const [estado, setEstado] = useState<Estado>('verificando')
  const [token, setToken] = useState('')
  const [enviando, setEnviando] = useState(false)
  const [erro, setErro] = useState('')

  const verificarSessao = useCallback(async (signal?: AbortSignal) => {
    setEstado('verificando')
    setErro('')
    try {
      const s = await apiAuth.status(signal)
      if (signal?.aborted) return
      setEstado(s.authenticated ? 'autenticado' : 'bloqueado')
    } catch (err) {
      if (signal?.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      setEstado('erro')
    }
  }, [])

  useEffect(() => {
    const controller = new AbortController()
    const desligarPerda = aoPerderSessao(() => {
      setErro('')
      setEstado('bloqueado')
    })

    const inc = incorporacao()
    if (inc.ativa) {
      let autenticadoPeloHost = false
      const desligarAuth = inc.aoAutenticar((sessao) => {
        autenticadoPeloHost = true
        definirTokenDeSessao(sessao)
        setErro('')
        setEstado('autenticado')
      })
      // Avisa o hospedeiro antes de consultar a API para que o token de sessão
      // chegue imediatamente em paralelo com a verificação de -no-token.
      inc.avisarPronto()
      const timer = window.setTimeout(() => {
        if (!autenticadoPeloHost) {
          setEstado((atual) => (atual === 'verificando' ? 'bloqueado' : atual))
        }
      }, ESPERA_DO_HOST_MS)

      apiAuth
        .status(controller.signal)
        .then((s) => {
          if (controller.signal.aborted || autenticadoPeloHost) return
          if (s.authenticated) {
            window.clearTimeout(timer)
            setEstado('autenticado')
          }
        })
        .catch(() => {
          // Na moldura o token ainda pode chegar pelo postMessage antes do prazo.
        })

      return () => {
        controller.abort()
        window.clearTimeout(timer)
        desligarAuth()
        desligarPerda()
      }
    }

    void verificarSessao(controller.signal)
    return () => {
      controller.abort()
      desligarPerda()
    }
  }, [verificarSessao])

  const aoEnviar = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const valor = token.trim()
    if (!valor) {
      setErro(t.tokenObrigatorio)
      return
    }
    setEnviando(true)
    setErro('')
    try {
      await apiAuth.entrar(valor)
      setToken('')
      setEstado('autenticado')
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setErro(t.tokenInvalido)
      } else if (err instanceof ApiError) {
        setErro(err.message)
      } else {
        setErro(t.falhaConexao)
      }
    } finally {
      setEnviando(false)
    }
  }

  if (estado === 'autenticado') {
    return <>{children}</>
  }

  if (estado === 'verificando') {
    return (
      <main className="bg-background text-muted-foreground flex min-h-dvh items-center justify-center p-6 text-sm">
        <p role="status">{t.verificando}</p>
      </main>
    )
  }

  if (estado === 'erro') {
    return (
      <main className="bg-background text-foreground flex min-h-dvh items-center justify-center p-6">
        <div className="bg-card flex w-full max-w-sm flex-col gap-4 rounded-lg border p-6 text-center shadow-xs">
          <p className="text-muted-foreground text-sm">{t.falhaConexao}</p>
          <Button type="button" onClick={() => void verificarSessao()}>
            {t.tentarNovamente}
          </Button>
        </div>
      </main>
    )
  }

  return (
    <main className="bg-background text-foreground flex min-h-dvh items-center justify-center p-6">
      <form
        onSubmit={(e) => void aoEnviar(e)}
        className="bg-card flex w-full max-w-sm flex-col gap-4 rounded-lg border p-6 shadow-xs"
      >
        <div className="flex items-center gap-2">
          <KeyRound className="text-muted-foreground size-5 shrink-0" aria-hidden="true" />
          <h1 className="text-lg font-semibold">{t.titulo}</h1>
        </div>
        <p className="text-muted-foreground text-sm">{t.descricao}</p>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="resqui-token-input">{t.campo}</Label>
          <Input
            id="resqui-token-input"
            type="password"
            autoComplete="off"
            spellCheck={false}
            autoFocus
            value={token}
            placeholder={t.placeholder}
            onChange={(e) => setToken(e.target.value)}
            disabled={enviando}
          />
        </div>
        {erro && (
          <p role="alert" className="text-destructive text-sm">
            {erro}
          </p>
        )}
        <Button type="submit" disabled={enviando}>
          {enviando ? t.entrando : t.entrar}
        </Button>
      </form>
    </main>
  )
}
