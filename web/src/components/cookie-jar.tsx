import { useCallback, useEffect, useState } from 'react'
import { Cookie, Eraser, Trash2 } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { reportError } from '@/hooks/workspace/feedback'
import { formatarDataHora, useTextos } from '@/i18n'
import { api } from '@/lib/api'
import type { JarCookie, ResponseModel } from '@/lib/types'

/**
 * Os cookies que o jar guardou para a coleção.
 *
 * Fica ao lado da lista escrita à mão porque as duas terminam no mesmo header
 * `Cookie` — separá-las em telas diferentes esconderia metade do que vai ser
 * enviado. A lista é da coleção inteira, e não só do endereço desta
 * requisição: um cookie que não está indo é justamente o que se quer olhar.
 */
export function CookieJar({
  collectionId,
  ligado,
  response,
}: {
  collectionId: string
  /** Se o jar vale para esta requisição, já com a herança da coleção aplicada. */
  ligado: boolean
  /** A última resposta da aba; recarrega a lista depois de cada execução. */
  response: ResponseModel | null
}) {
  const t = useTextos()
  const tj = t.resposta.jar
  const [cookies, setCookies] = useState<JarCookie[]>([])

  const recarregar = useCallback(async () => {
    if (!collectionId) return
    try {
      setCookies(await api.cookies.list(collectionId))
    } catch {
      // A lista é informativa: falhar ao buscá-la não atrapalha o envio, e um
      // toast a cada execução seria barulho.
      setCookies([])
    }
  }, [collectionId])

  useEffect(() => {
    void recarregar()
  }, [recarregar, response])

  const remover = async (cookie: JarCookie) => {
    try {
      await api.cookies.remove(collectionId, cookie)
      await recarregar()
    } catch (err) {
      reportError(err, tj.erroAoRemover)
    }
  }

  const limpar = async () => {
    try {
      await api.cookies.clear(collectionId)
      await recarregar()
    } catch (err) {
      reportError(err, tj.erroAoLimpar)
    }
  }

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center gap-2">
        <Cookie className="text-muted-foreground size-3.5" />
        <span className="text-sm font-medium">{tj.guardados}</span>
        {cookies.length > 0 && (
          <Button variant="ghost" size="xs" onClick={() => void limpar()} className="ml-auto">
            <Eraser /> {t.comum.acoes.limpar}
          </Button>
        )}
      </div>

      <p className="text-muted-foreground text-xs">
        {ligado ? tj.explicacaoLigado : tj.explicacaoDesligado}
      </p>

      {cookies.length === 0 ? (
        <p className="text-muted-foreground rounded-lg border px-3 py-4 text-center text-xs">
          {tj.vazio}
        </p>
      ) : (
        <div className="overflow-hidden rounded-lg border">
          {cookies.map((c) => (
            <div
              key={`${c.domain}|${c.path}|${c.name}`}
              className="flex flex-col gap-1 border-b px-3 py-2 last:border-b-0"
            >
              <div className="flex items-start gap-2">
                <span className="w-36 shrink-0 font-mono text-xs break-all">{c.name}</span>
                <span className="text-muted-foreground flex-1 font-mono text-xs break-all">
                  {c.value}
                </span>
                <Button
                  variant="ghost"
                  size="icon-xs"
                  onClick={() => void remover(c)}
                  aria-label={tj.remover(c.name)}
                  title={tj.remover(c.name)}
                  className="text-muted-foreground hover:text-destructive -my-1"
                >
                  <Trash2 />
                </Button>
              </div>
              <Atributos cookie={c} />
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

function Atributos({ cookie }: { cookie: JarCookie }) {
  const t = useTextos().resposta.cookies
  // Os nomes de atributo do protocolo (secure, httpOnly, sameSite) ficam como
  // o Set-Cookie os escreve.
  const itens = [
    `${cookie.hostOnly ? '' : '.'}${cookie.domain}${cookie.path}`,
    cookie.expires ? t.expira(formatarDataHora(cookie.expires)) : t.deSessao,
    ...(cookie.secure ? ['secure'] : []),
    ...(cookie.httpOnly ? ['httpOnly'] : []),
    ...(cookie.sameSite ? [`sameSite ${cookie.sameSite}`] : []),
  ]
  return (
    <div className="flex flex-wrap gap-1">
      {itens.map((i) => (
        <Badge key={i} variant="outline" className="text-[10px] font-normal">
          {i}
        </Badge>
      ))}
    </div>
  )
}
