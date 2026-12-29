import ReactMarkdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { cn } from '@/lib/utils'

/**
 * Cada elemento é mapeado para as classes do resqui em vez de vir com folha de
 * estilo própria: a descrição precisa parecer parte da interface, e funcionar
 * nos dois temas, sem CSS de terceiros.
 *
 * HTML embutido no Markdown não é interpretado — o `react-markdown` só o faz
 * com plugin, e não há nenhum aqui —, então uma descrição importada não
 * consegue injetar marcação na tela.
 */
const componentes: Components = {
  h1: ({ children }) => <h1 className="mt-4 text-base font-semibold first:mt-0">{children}</h1>,
  h2: ({ children }) => <h2 className="mt-4 text-sm font-semibold first:mt-0">{children}</h2>,
  h3: ({ children }) => <h3 className="mt-3 text-sm font-semibold first:mt-0">{children}</h3>,
  h4: ({ children }) => (
    <h4 className="text-muted-foreground mt-3 text-xs font-semibold tracking-wide uppercase first:mt-0">
      {children}
    </h4>
  ),
  p: ({ children }) => <p className="text-sm leading-relaxed">{children}</p>,
  ul: ({ children }) => <ul className="list-disc space-y-1 pl-5 text-sm">{children}</ul>,
  ol: ({ children }) => <ol className="list-decimal space-y-1 pl-5 text-sm">{children}</ol>,
  li: ({ children }) => <li className="leading-relaxed">{children}</li>,
  strong: ({ children }) => <strong className="font-semibold">{children}</strong>,
  em: ({ children }) => <em className="italic">{children}</em>,
  del: ({ children }) => <del className="text-muted-foreground">{children}</del>,
  hr: () => <hr className="my-1" />,
  blockquote: ({ children }) => (
    <blockquote className="border-muted-foreground/30 text-muted-foreground border-l-2 pl-3">
      {children}
    </blockquote>
  ),
  a: ({ href, children }) => (
    <a
      href={href}
      // Descrição importada vem de fora: abrir noutra aba não perde o que está
      // aberto aqui, e o `noreferrer` não conta ao destino de onde veio.
      target="_blank"
      rel="noreferrer noopener"
      className="text-primary underline underline-offset-2"
    >
      {children}
    </a>
  ),
  code: ({ className, children }) => {
    // Sem `language-*` é código no meio da frase; com, é bloco cercado, que o
    // `pre` abaixo já embrulha.
    const emBloco = /\blanguage-/.test(className ?? '')
    if (emBloco) return <code className="font-mono text-xs leading-relaxed">{children}</code>
    return (
      <code className="bg-muted rounded px-1 py-0.5 font-mono text-[0.85em]">{children}</code>
    )
  },
  pre: ({ children }) => (
    <pre className="bg-muted/40 overflow-x-auto rounded-lg border p-3 font-mono text-xs leading-relaxed">
      {children}
    </pre>
  ),
  table: ({ children }) => (
    <div className="overflow-x-auto rounded-md border">
      <table className="w-full text-xs">{children}</table>
    </div>
  ),
  thead: ({ children }) => <thead className="bg-muted/50">{children}</thead>,
  tr: ({ children }) => <tr className="border-b last:border-b-0">{children}</tr>,
  th: ({ children, style }) => (
    <th style={style} className="px-2 py-1.5 text-left font-semibold">
      {children}
    </th>
  ),
  td: ({ children, style }) => (
    <td style={style} className="px-2 py-1.5 align-top">
      {children}
    </td>
  ),
  img: ({ src, alt }) => (
    <img src={typeof src === 'string' ? src : undefined} alt={alt} className="rounded-md" />
  ),
}

/** Descrição em Markdown renderizada com a tipografia da interface. */
export function Markdown({ source, className }: { source: string; className?: string }) {
  return (
    <div className={cn('flex flex-col gap-3 [&_ul_ul]:mt-1 [&_ol_ol]:mt-1', className)}>
      <ReactMarkdown remarkPlugins={[remarkGfm]} components={componentes}>
        {source}
      </ReactMarkdown>
    </div>
  )
}
