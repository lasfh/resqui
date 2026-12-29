import { useCallback, useEffect, useRef, useState } from 'react'
import { AlertTriangle, KeyRound, Loader2, RefreshCw, Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import { AvisoDeFaltantes, CamposDaTabela } from '@/components/auth/campos'
import type { CamposDeAuthProps, ContextoDeAuth } from '@/components/auth/types'
import { CopyButton } from '@/components/copy-button'
import { OAuth2TokenDialog, type LoginPendente } from '@/components/oauth2-token-dialog'
import { Button } from '@/components/ui/button'
import { useVariables } from '@/hooks/use-variables'
import { textos, useTextos } from '@/i18n'
import { ApiError } from '@/lib/api'
import {
  descreverValidade,
  loginVoltaSozinho,
  oauthApi,
  pedeNavegador,
  voltaAoResqui,
} from '@/lib/api-oauth'
import {
  SECAO_OAUTH2_OBTER,
  SECAO_OAUTH2_USO,
  camposFaltando,
  grantComNavegador,
  grantDe,
} from '@/lib/auth-fields'
import { authParam } from '@/lib/auth-params'
import { comoFrase } from '@/lib/format'
import { abrirEmOutraJanela } from '@/lib/incorporacao'
import type { EstadoDoToken, PedidoDeToken } from '@/lib/oauth-types'
import type { Auth } from '@/lib/types'
import { consultaDe, expandir, previa } from '@/lib/variables'

/**
 * OAuth 2.0: o único tipo com formulário próprio, porque além dos campos (que
 * vêm da tabela, como os dos outros) tem o bloco do token — pedir, acompanhar
 * o login no navegador, remover.
 *
 * O token nunca aparece aqui. O servidor o guarda fora da autenticação da
 * requisição (não viaja na exportação, não volta num GET), e a tela só sabe se
 * há um, de que tipo e até quando vale.
 */
export function OAuth2Fields({ auth, onChange, idPrefix, contexto }: CamposDeAuthProps) {
  const t = useTextos()
  const grant = grantDe(auth)
  const manual = authParam(auth, 'accessToken') !== ''

  return (
    <div className="flex max-w-xl flex-col gap-6">
      <Secao titulo={t.auth.oauth2.secaoObter}>
        <CamposDaTabela
          auth={auth}
          onChange={onChange}
          idPrefix={idPrefix}
          contexto={contexto}
          secao={SECAO_OAUTH2_OBTER}
          aviso={false}
        />
        {grant === 'implicit' && (
          <Nota>{t.auth.oauth2.notaImplicito}</Nota>
        )}
        {grant === 'password_credentials' && (
          <Nota>{t.auth.oauth2.notaSenha}</Nota>
        )}
        <AvisoDeFaltantes auth={auth} secao={SECAO_OAUTH2_OBTER} />
      </Secao>

      {/* Com o token manual preenchido não há token a obter nem a guardar. */}
      {!manual && (
        <Secao titulo="Token">
          <BlocoDoToken auth={auth} contexto={contexto} />
        </Secao>
      )}

      <Secao titulo={t.auth.oauth2.secaoUso}>
        <CamposDaTabela
          auth={auth}
          onChange={onChange}
          idPrefix={idPrefix}
          contexto={contexto}
          secao={SECAO_OAUTH2_USO}
        />
        {authParam(auth, 'addTokenTo') === 'queryParams' && (
          <Nota>{t.auth.oauth2.notaTokenNaUrl}</Nota>
        )}
      </Secao>
    </div>
  )
}

/** Quanto esperar depois da última tecla para perguntar ao servidor pelo token. */
const ESPERA_DO_STATUS_MS = 500

/**
 * O estado do token para a configuração em edição, e as ações sobre ele. A
 * chave do token guardado é calculada pelo servidor a partir da configuração
 * resolvida: mudar o client ID ou o escopo é olhar para outro token, e por isso
 * o estado é perguntado de novo a cada mudança (com uma pausa, para não
 * perguntar a cada tecla).
 */
function BlocoDoToken({ auth, contexto }: { auth: Auth; contexto: ContextoDeAuth }) {
  const t = useTextos()
  const { variables } = useVariables()
  const [estado, setEstado] = useState<EstadoDoToken | null>(null)
  const [erro, setErro] = useState<string | null>(null)
  const [ocupado, setOcupado] = useState<'obter' | 'esquecer' | null>(null)
  const [login, setLogin] = useState<LoginPendente | null>(null)
  // Uma resposta que chega depois de outra pedida mais tarde é descartada: a
  // configuração já mudou, e ela descreveria o token de antes.
  const ultimaConsulta = useRef(0)

  const { collectionId, environmentId } = contexto
  const chave = JSON.stringify(auth)

  const consultar = useCallback(async () => {
    const pedido: PedidoDeToken = { auth: JSON.parse(chave) as Auth, collectionId, environmentId }
    const numero = ++ultimaConsulta.current
    try {
      const r = await oauthApi.status(pedido)
      if (numero !== ultimaConsulta.current) return
      setEstado(r)
      setErro(null)
    } catch (err) {
      if (numero !== ultimaConsulta.current) return
      setEstado(null)
      // `textos()`, e não o `t` do desenho: com ele nas dependências, trocar o
      // idioma perguntaria ao servidor pelo token de novo.
      setErro(err instanceof ApiError ? err.message : textos().auth.oauth2.naoFoiPossivelConsultar)
    }
  }, [chave, collectionId, environmentId])

  useEffect(() => {
    const id = setTimeout(() => void consultar(), ESPERA_DO_STATUS_MS)
    return () => clearTimeout(id)
  }, [consultar])

  const pedido = (): PedidoDeToken => ({ auth, collectionId, environmentId })
  const faltando = camposFaltando(auth).length > 0

  const obter = async () => {
    setOcupado('obter')
    setErro(null)
    try {
      const r = await oauthApi.obter(pedido(), Boolean(estado?.cached))
      if (pedeNavegador(r)) {
        // A aba sai daqui, ainda dentro do clique, para o bloqueador de janelas
        // não a barrar; o diálogo traz o link de novo para quando barrar.
        // Dentro da aba do editor, quem abre é o editor, no navegador de verdade.
        abrirEmOutraJanela(r.authUrl)
        const implicito = grantDe(auth) === 'implicit'
        setLogin({
          authUrl: r.authUrl,
          state: r.state,
          implicito,
          colar: implicito || !loginVoltaSozinho(r.authUrl, estado?.redirectUri),
        })
      } else {
        await consultar()
      }
    } catch (err) {
      setErro(err instanceof ApiError ? err.message : t.auth.oauth2.naoFoiPossivelObter)
    } finally {
      setOcupado(null)
    }
  }

  const esquecer = async () => {
    setOcupado('esquecer')
    setErro(null)
    try {
      await oauthApi.esquecer(pedido())
      await consultar()
    } catch (err) {
      setErro(err instanceof ApiError ? err.message : t.auth.oauth2.naoFoiPossivelEsquecer)
    } finally {
      setOcupado(null)
    }
  }

  const token = estado?.token
  const validade = token ? descreverValidade(token, undefined, t) : null
  const interativo = estado?.interactive ?? grantComNavegador(grantDe(auth))
  // A URL de retorno da configuração como vai ao provedor. A que cita variável
  // sem valor não se sabe para onde aponta, e então não se afirma nada.
  const retornoProprio = authParam(auth, 'redirect_uri')
  const retornoResolvido = expandir(retornoProprio, consultaDe(variables, { mascararSegredos: false }))
  const retornoDeOutro =
    interativo &&
    estado &&
    retornoResolvido !== '' &&
    !retornoResolvido.includes('{{') &&
    !voltaAoResqui(retornoResolvido, estado.redirectUri)

  return (
    <div className="flex flex-col gap-3">
      <div className="rounded-lg border p-3" aria-live="polite">
        {estado === null && !erro ? (
          <p className="text-muted-foreground flex items-center gap-2 text-sm">
            <Loader2 className="size-3.5 animate-spin" /> {t.auth.oauth2.consultando}
          </p>
        ) : estado?.cached && token ? (
          <div className="flex flex-col gap-1 text-sm">
            <p className="flex items-center gap-2 font-medium">
              <KeyRound className="text-status-ok size-4" />
              {t.auth.oauth2.tokenGuardado}
              <span className="text-muted-foreground font-mono text-xs font-normal">
                {token.tokenType}
              </span>
            </p>
            <p className={validade?.vencido ? 'text-status-warn text-xs' : 'text-muted-foreground text-xs'}>
              {validade?.texto}{' '}
              {token.hasRefreshToken
                ? validade?.vencido
                  ? t.auth.oauth2.renovadoNaProxima
                  : t.auth.oauth2.renovavel
                : validade?.vencido
                  ? // Sem navegador no meio, o servidor pede outro sozinho ao enviar.
                    interativo
                    ? t.auth.oauth2.semRefreshToken
                    : t.auth.oauth2.renovadoNaProxima
                  : ''}
            </p>
            {token.scope && (
              <p className="text-muted-foreground text-xs">
                {t.auth.oauth2.escopos(<span className="font-mono">{token.scope}</span>)}
              </p>
            )}
          </div>
        ) : estado ? (
          <p className="text-muted-foreground text-sm">
            {t.auth.oauth2.nenhumTokenGuardado}{' '}
            {interativo ? t.auth.oauth2.obterAbreLogin : t.auth.oauth2.pedeSozinho}
          </p>
        ) : null}
        {erro && (
          <p className="text-destructive mt-1 text-sm" role="alert">
            {comoFrase(erro)}
          </p>
        )}
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <Button
          size="sm"
          onClick={() => void obter()}
          disabled={ocupado !== null || faltando}
          title={faltando ? t.auth.oauth2.preenchaAntes : undefined}
        >
          {ocupado === 'obter' ? <Loader2 className="animate-spin" /> : <RefreshCw />}
          {estado?.cached ? t.auth.oauth2.obterNovoToken : t.auth.oauth2.obterToken}
        </Button>
        {estado?.cached && (
          <Button
            size="sm"
            variant="outline"
            onClick={() => void esquecer()}
            disabled={ocupado !== null}
          >
            {ocupado === 'esquecer' ? <Loader2 className="animate-spin" /> : <Trash2 />}
            {t.auth.oauth2.esquecerToken}
          </Button>
        )}
      </div>

      {interativo && estado?.redirectUri && (
        <div className="grid gap-1.5">
          <p className="text-xs font-medium">{t.auth.oauth2.urlParaCadastrar}</p>
          <div className="flex items-center gap-2">
            <code className="bg-muted min-w-0 flex-1 truncate rounded px-2 py-1 font-mono text-xs">
              {estado.redirectUri}
            </code>
            <CopyButton text={estado.redirectUri} />
          </div>
          {retornoDeOutro && (
            <Nota>{t.auth.oauth2.retornoDeOutro(previa(retornoProprio, variables))}</Nota>
          )}
        </div>
      )}

      <OAuth2TokenDialog
        login={login}
        onClose={() => setLogin(null)}
        onConcluido={() => {
          toast.success(t.auth.oauth2.loginConcluido)
          void consultar()
        }}
      />
    </div>
  )
}

function Secao({ titulo, children }: { titulo: string; children: React.ReactNode }) {
  return (
    <section className="flex flex-col gap-3">
      <h3 className="text-muted-foreground text-xs font-medium tracking-wide uppercase">{titulo}</h3>
      {children}
    </section>
  )
}

function Nota({ children }: { children: React.ReactNode }) {
  return (
    <p className="text-muted-foreground flex items-start gap-1.5 text-xs">
      <AlertTriangle className="text-status-warn mt-px size-3.5 shrink-0" />
      <span>{children}</span>
    </p>
  )
}
