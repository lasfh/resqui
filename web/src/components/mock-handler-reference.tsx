import type { ReactNode } from 'react'
import { BookOpen } from 'lucide-react'
import { useTextos } from '@/i18n'
import { cn } from '@/lib/utils'

/** Nomes que levam espaço ou vírgula: em `<code>`, iguais nos três idiomas. */
const NOMES = {
  exemploCurto: 'function handle(req, ctx) {\n  return { status: 200, headers: { "X-Total": "1" }, body: { id: req.params.id } }\n}',
  retorno: '{ status, headers, body, delayMs }',
  sse: 'ctx.sse(fn, { headers })',
  websocket: 'ctx.websocket(fn, { protocol, headers })',
  streamSend: 'stream.send({ event, data, id, retry })',
  streamCampos: 'stream.lastEventId, stream.open, stream.id, stream.type, stream.data',
  wsClose: 'ws.close(code, reason)',
  wsCampos: 'ws.protocol, ws.open, ws.id, ws.type, ws.data',
} as const

/**
 * Referência recolhível do manipulador de mock (`req`, `ctx`, retorno, limites
 * do sandbox, SSE, WebSocket e exemplos). Mantém os nomes em `<code>` sem
 * tradução e as descrições no idioma da tela.
 */
export function ReferenciaDoManipulador({ className }: { className?: string }) {
  const t = useTextos()
  const m = t.fluxos.manipulador
  const f = m.fluxo
  const item = (nome: string, texto: ReactNode) => (
    <li key={nome}>
      <code className="font-mono text-[11px]">{nome}</code> — {texto}
    </li>
  )
  const subtitulo = (texto: string) => <h5 className="text-foreground mt-2 font-medium">{texto}</h5>
  const codigo = (texto: string) => (
    <pre className="bg-muted/40 mt-1.5 overflow-x-auto rounded border px-2 py-1.5 font-mono text-[11px]">{texto}</pre>
  )
  return (
    <details className={cn('rounded-md border px-2.5 py-1.5 text-xs', className)}>
      <summary className="flex cursor-pointer items-center gap-1.5 font-medium">
        <BookOpen className="size-3.5" aria-hidden /> {m.titulo}
      </summary>
      {codigo(NOMES.exemploCurto)}
      <ul className="text-muted-foreground mt-2 flex flex-col gap-1.5">
        {item('req.method', m.method)}
        {item('req.path', m.path)}
        {item('req.params', m.params(<code className="font-mono text-[11px]">{'{{id}} → req.params.id'}</code>))}
        {item('req.query', m.query)}
        {item('req.headers', m.headers)}
        {item('req.body', m.body)}
        {item('req.rawBody', m.rawBody)}
        {item('ctx.state', m.state)}
        {item('ctx.fake(...)', m.fake(<code className="font-mono text-[11px]">ctx.fake("randomEmail")</code>))}
        {item('ctx.uuid()', m.uuid)}
        {item('ctx.log(...)', m.log)}
        {item(NOMES.retorno, m.retorno)}
      </ul>
      <p className="text-muted-foreground mt-2">{m.naoExiste}</p>
      <p className="text-muted-foreground mt-1">{m.erros}</p>

      <details className="text-muted-foreground mt-3 border-t pt-2">
        <summary className="text-foreground cursor-pointer font-medium">
          <h4 className="inline">{f.titulo}</h4>
        </summary>
        <p className="mt-1">{f.formas}</p>
        <ul className="mt-1 flex flex-col gap-1.5">
          {item(NOMES.retorno, f.formaObjeto)}
          {item(NOMES.sse, f.formaSse)}
          {item(NOMES.websocket, f.formaWebsocket)}
        </ul>
        <p className="mt-1">{f.antesDoAwait}</p>
        <p className="mt-1">{f.navegadores}</p>

        {subtitulo(f.stream)}
        <ul className="mt-1 flex flex-col gap-1.5">
          {item(NOMES.streamSend, f.streamSend)}
          {item('stream.comment(text)', f.streamComment)}
          {item('stream.close()', f.streamClose)}
          {item('stream.onClose(fn)', f.streamOnClose)}
          {item(NOMES.streamCampos, f.streamCampos)}
        </ul>

        {subtitulo(f.ws)}
        <ul className="mt-1 flex flex-col gap-1.5">
          {item('ws.send(data)', f.wsSend)}
          {item('ws.onMessage(fn)', f.wsOnMessage)}
          {item(NOMES.wsClose, f.wsClose)}
          {item('ws.onClose(fn)', f.wsOnClose)}
          {item(NOMES.wsCampos, f.wsCampos)}
        </ul>
        <p className="mt-1">{f.naoExistem}</p>

        {subtitulo(f.temporizadores)}
        <p className="mt-1">{f.temporizadoresTexto}</p>
        <p className="mt-1">{f.temporizadoresDono}</p>

        {subtitulo(f.broadcast)}
        <ul className="mt-1 flex flex-col gap-1.5">{item('ctx.connections()', f.connections)}</ul>

        {subtitulo(f.limites)}
        <p className="mt-1">{f.limitesTexto}</p>

        <details className="mt-2">
          <summary className="text-foreground cursor-pointer font-medium">
            <h5 className="inline">{f.exemplos}</h5>
          </summary>
          {codigo(f.exemplo1)}
          {codigo(f.exemplo2)}
          {codigo(f.exemplo3)}
          {codigo(f.exemplo4)}
          {codigo(f.exemplo5)}
          {codigo(f.exemplo6)}
        </details>
      </details>
    </details>
  )
}
