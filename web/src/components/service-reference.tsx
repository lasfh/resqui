import { BookOpen } from 'lucide-react'
import { useTextos } from '@/i18n'
import { MOCK_HEADER } from '@/lib/types'
import { cn } from '@/lib/utils'

/**
 * Referência do serviço: o que ele é, requisitos do servidor, rede, Dockerfile
 * próprio (construído como num `docker buildx build` comum) e limites. Fechada
 * por padrão para não empurrar a configuração; nomes técnicos ficam em `<code>`.
 */
export function ReferenciaDoServico({
  nome,
  className,
  aberta,
}: {
  /** O nome do serviço, que vai no exemplo do header; sem ele, o de uma predefinição. */
  nome?: string
  className?: string
  aberta?: boolean
}) {
  const t = useTextos()
  const r = t.servicos.referencia
  const codigo = (texto: string) => <code className="font-mono text-[11px]">{texto}</code>
  const titulo = (texto: string) => <h5 className="text-foreground mt-2 font-medium">{texto}</h5>
  return (
    <details className={cn('rounded-md border px-2.5 py-1.5 text-xs', className)} open={aberta}>
      <summary className="flex cursor-pointer items-center gap-1.5 font-medium">
        <BookOpen className="size-3.5" aria-hidden /> {r.titulo}
      </summary>
      <div className="text-muted-foreground flex flex-col gap-1">
        {titulo(r.oQueE)}
        <p>{r.oQueETexto(codigo(`${MOCK_HEADER}: ${nome?.trim() || 'node-1'}`))}</p>
        {titulo(r.precisa)}
        <ul className="flex list-disc flex-col gap-0.5 pl-4">
          <li>{r.escutar(codigo('PORT'), codigo('0.0.0.0'), codigo('127.0.0.1'), codigo('::1'))}</li>
          <li>{r.logs}</li>
          <li>{r.gravar(codigo('/tmp'), codigo('/app'))}</li>
        </ul>
        {titulo(r.resquiFaz)}
        <p>{r.resquiFazTexto(codigo("credentials: 'include'"), codigo('Set-Cookie'))}</p>
        {titulo(r.rede)}
        <p>{r.redeTexto}</p>
        {titulo(r.dockerfile)}
        <p>{r.dockerfileTexto(codigo('docker build'), codigo('RUN'))}</p>
        {titulo(r.limites)}
        <p>{r.limitesTexto}</p>
      </div>
    </details>
  )
}
