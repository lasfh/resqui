import { useState } from 'react'
import { Check, Copy } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { useTextos } from '@/i18n'

type ButtonProps = React.ComponentProps<typeof Button>

/**
 * Botão que copia um texto e confirma na própria etiqueta por um instante.
 * `text` pode ser uma função: o texto é montado só no clique — é o caso de
 * um texto caro (as 5000 linhas do console de um serviço), que montado a
 * cada desenho custaria a cada tecla do editor ao lado.
 */
export function CopyButton({
  text,
  // Os padrões são os do painel de resposta, onde o botão fica dentro do
  // conteúdo; num rodapé de diálogo ele vem no tamanho dos vizinhos.
  variant = 'secondary',
  size = 'xs',
  label,
}: {
  text: string | (() => string)
  variant?: ButtonProps['variant']
  size?: ButtonProps['size']
  label?: string
}) {
  const t = useTextos()
  const [copied, setCopied] = useState(false)
  // Com `label=""` o botão fica só com o ícone: aí o nome vai no aria-label e
  // na dica do mouse, que um botão com texto não precisa.
  const soIcone = label === ''
  const nome = copied ? t.comum.acoes.copiado : t.comum.acoes.copiar
  return (
    <Button
      variant={variant}
      size={size}
      aria-label={soIcone ? nome : undefined}
      title={soIcone ? nome : undefined}
      onClick={() => {
        void navigator.clipboard.writeText(typeof text === 'function' ? text() : text).then(() => {
          setCopied(true)
          setTimeout(() => setCopied(false), 1500)
        })
      }}
    >
      {copied ? <Check /> : <Copy />}
      {copied ? t.comum.acoes.copiado : (label ?? t.comum.acoes.copiar)}
    </Button>
  )
}
