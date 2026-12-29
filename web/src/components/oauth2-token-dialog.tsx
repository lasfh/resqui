import { useEffect, useRef, useState } from 'react'
import { ClipboardPaste, ExternalLink, Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { textos, useTextos } from '@/i18n'
import { ApiError } from '@/lib/api'
import { acompanharLogin, oauthApi } from '@/lib/api-oauth'
import { comoFrase } from '@/lib/format'
import type { Pendencia, TokenInfo } from '@/lib/oauth-types'

/** O login iniciado no navegador que o diálogo acompanha. */
export interface LoginPendente {
  /** A página de login do provedor, já aberta numa aba quando o diálogo abre. */
  authUrl: string
  /** Identifica a autorização pendente no servidor. */
  state: string
  /**
   * Fluxo implícito: o token volta no fragmento da URL (`#access_token=…`), que
   * o navegador não manda ao servidor. O retorno automático não acontece, e o
   * único caminho é colar a URL.
   */
  implicito?: boolean
  /**
   * O login não volta sozinho para o Resqui — é o fluxo implícito, ou a URL de
   * retorno é de outro (a do Postman, por exemplo) —, e a tela já pede a URL em
   * vez de prometer uma espera que não termina.
   */
  colar?: boolean
}

interface OAuth2TokenDialogProps {
  /** O login em andamento; null fecha o diálogo. */
  login: LoginPendente | null
  onClose: () => void
  /** Chamado quando o servidor guardou o token. Ele nunca chega aqui: só o que se sabe dele. */
  onConcluido: (token: TokenInfo | undefined) => void
}

/**
 * Acompanha o login do OAuth 2.0 que acontece numa aba do navegador.
 *
 * A troca do código pelo token é do servidor, na URL de retorno do resqui;
 * aqui só se consulta, com espera crescente, se ela já aconteceu. Quando a URL
 * de retorno é outra — uma coleção vinda do Postman aponta para o site dele —,
 * ou no fluxo implícito, o retorno não chega ao resqui: a pessoa conclui o
 * login, copia a URL em que o provedor parou e cola aqui.
 */
export function OAuth2TokenDialog({ login, onClose, onConcluido }: OAuth2TokenDialogProps) {
  return (
    <Dialog open={login !== null} onOpenChange={(aberto) => !aberto && onClose()}>
      {/* A `key` recomeça a espera e limpa o campo a cada login novo. */}
      {login && (
        <Acompanhamento key={login.state} login={login} onClose={onClose} onConcluido={onConcluido} />
      )}
    </Dialog>
  )
}

function Acompanhamento({
  login,
  onClose,
  onConcluido,
}: {
  login: LoginPendente
  onClose: () => void
  onConcluido: (token: TokenInfo | undefined) => void
}) {
  const t = useTextos()
  const [esperando, setEsperando] = useState(!login.implicito)
  const [erro, setErro] = useState<string | null>(null)
  const [url, setUrl] = useState('')
  const [colando, setColando] = useState(false)

  const concluir = (r: Pendencia): boolean => {
    if (r.status === 'done') {
      onConcluido(r.token)
      onClose()
      return true
    }
    if (r.status === 'error') setErro(r.error || t.auth.login.provedorRecusou)
    return false
  }
  // A espera, que dura minutos, chama sempre a versão mais nova de `concluir`
  // — com os callbacks de agora, e não os do render em que ela começou — sem
  // precisar recomeçar a cada render.
  const concluirAtual = useRef(concluir)
  useEffect(() => {
    concluirAtual.current = concluir
  })

  useEffect(() => {
    if (login.implicito) return
    const controle = new AbortController()
    acompanharLogin(login.state, { signal: controle.signal })
      .then((r) => {
        if (controle.signal.aborted) return
        setEsperando(false)
        concluirAtual.current(r)
      })
      .catch((err: unknown) => {
        // Fechar o diálogo cancela a espera, e cancelar não é falha.
        if (err instanceof DOMException && err.name === 'AbortError') return
        setEsperando(false)
        // `textos()`, e não o `t` do desenho, para a espera não depender dele.
        setErro(err instanceof ApiError ? err.message : textos().auth.login.naoFoiPossivelAcompanhar)
      })
    return () => controle.abort()
  }, [login.state, login.implicito])

  const colar = async () => {
    setColando(true)
    setErro(null)
    try {
      concluir(await oauthApi.colar(login.state, url.trim()))
    } catch (err) {
      setErro(err instanceof ApiError ? err.message : t.auth.login.naoFoiPossivelConcluir)
    } finally {
      setColando(false)
    }
  }

  return (
    <DialogContent className="sm:max-w-lg">
      <DialogHeader>
        <DialogTitle>{t.auth.login.titulo}</DialogTitle>
        <DialogDescription>
          {login.colar ? t.auth.login.descricaoImplicito : t.auth.login.descricao}
        </DialogDescription>
      </DialogHeader>

      <div className="flex flex-col gap-4">
        <a
          href={login.authUrl}
          target="_blank"
          rel="noopener noreferrer"
          className="text-primary flex w-fit items-center gap-1.5 text-sm underline-offset-4 hover:underline"
        >
          <ExternalLink className="size-3.5" /> {t.auth.login.abrirDeNovo}
        </a>

        {esperando && !login.colar && (
          <p className="text-muted-foreground flex items-center gap-2 text-sm" role="status">
            <Loader2 className="size-4 animate-spin" />
            {t.auth.login.aguardando}
          </p>
        )}

        {erro && (
          <p className="border-destructive/40 bg-destructive/5 text-destructive rounded-md border px-3 py-2 text-sm" role="alert">
            {comoFrase(erro)}
          </p>
        )}

        <form
          className="grid gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            if (url.trim()) void colar()
          }}
        >
          <Label htmlFor="oauth2-url-retorno">
            {login.colar ? t.auth.login.urlDeRetorno : t.auth.login.naoVoltou}
          </Label>
          <div className="flex gap-2">
            <Input
              id="oauth2-url-retorno"
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              placeholder={
                login.implicito
                  ? 'https://…/callback#access_token=…'
                  : 'https://…/callback?code=…&state=…'
              }
              className="flex-1 font-mono text-xs"
              autoComplete="off"
              spellCheck={false}
            />
            <Button type="submit" variant="secondary" disabled={!url.trim() || colando}>
              {colando ? <Loader2 className="animate-spin" /> : <ClipboardPaste />}
              {t.auth.login.concluir}
            </Button>
          </div>
          <p className="text-muted-foreground text-xs">{t.auth.login.usoUnico}</p>
        </form>
      </div>

      <DialogFooter>
        <Button variant="outline" onClick={onClose}>
          {t.comum.acoes.cancelar}
        </Button>
      </DialogFooter>
    </DialogContent>
  )
}
