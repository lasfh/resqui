import { useMemo } from 'react'
import { highlight, type Language, type Token } from '@/lib/highlight'
import { cn } from '@/lib/utils'

/** Renderiza os tokens; texto sem realce sai como um nó só. */
export function Tokens({ tokens }: { tokens: Token[] }) {
  return (
    <>
      {tokens.map((token, i) =>
        token.type === 'plain' ? (
          token.text
        ) : (
          <span key={i} data-token={token.type}>
            {token.text}
          </span>
        ),
      )}
    </>
  )
}

interface CodeBlockProps {
  code: string
  language: Language
  className?: string
}

/** Bloco de código somente leitura com realce de sintaxe. */
export function CodeBlock({ code, language, className }: CodeBlockProps) {
  const tokens = useMemo(() => highlight(code, language), [code, language])
  return (
    <pre
      className={cn(
        'bg-muted/40 overflow-auto rounded-lg border p-3 font-mono text-xs leading-relaxed',
        className,
      )}
    >
      <Tokens tokens={tokens} />
    </pre>
  )
}
