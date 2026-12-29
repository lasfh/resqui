import { useState } from 'react'
import { Markdown } from '@/components/markdown'
import { Textarea } from '@/components/ui/textarea'
import { useTextos, type Textos } from '@/i18n'
import { cn } from '@/lib/utils'

interface RequestDocsProps {
  /** A descrição da requisição (`draft.description`), em Markdown. */
  value: string
  onChange: (value: string) => void
  /**
   * Só a prévia, sem edição: a descrição de uma requisição de coleção
   * sincronizada vem do arquivo de origem.
   */
  somenteLeitura?: boolean
  className?: string
}

type Modo = 'editar' | 'previa'

// Funções, e não o texto: a tabela é avaliada uma vez, e o rótulo tem de
// acompanhar a troca de idioma.
const ROTULO: Record<Modo, (t: Textos) => string> = {
  editar: (t) => t.comum.acoes.editar,
  previa: (t) => t.requisicao.docs.previa,
}

/**
 * A aba Docs: a descrição da requisição, escrita em Markdown — o que ela faz,
 * o que cada parâmetro espera, os erros que devolve. É o mesmo texto que o
 * Postman guarda e que a documentação gerada mostra.
 *
 * Abre na prévia quando já há texto, porque quem chega numa requisição
 * documentada quer ler, e na edição quando não há, porque não há o que ler.
 * A prévia passa pelo mesmo `Markdown` das descrições de coleção e pasta, que
 * monta elementos React e não interpreta HTML embutido: uma descrição
 * importada não injeta marcação na tela.
 */
export function RequestDocs({ value, onChange, somenteLeitura = false, className }: RequestDocsProps) {
  const t = useTextos()
  const d = t.requisicao.docs
  const [escolhido, setModo] = useState<Modo>(value.trim() === '' ? 'editar' : 'previa')
  const modo: Modo = somenteLeitura ? 'previa' : escolhido
  const vazio = value.trim() === ''

  return (
    <div className={cn('flex h-full min-h-0 flex-col gap-2', className)}>
      {!somenteLeitura && (
        <div className="flex items-center justify-between gap-2">
          <div
            role="group"
            aria-label={d.modo}
            className="bg-muted/60 flex items-center gap-1 rounded-md p-0.5"
          >
            {(Object.keys(ROTULO) as Modo[]).map((m) => (
              <button
                key={m}
                type="button"
                onClick={() => setModo(m)}
                aria-pressed={modo === m}
                className={cn(
                  'rounded px-2.5 py-1 text-xs transition-colors',
                  'focus-visible:ring-ring/40 outline-none focus-visible:ring-[3px]',
                  modo === m
                    ? 'bg-background font-medium shadow-xs'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                {ROTULO[m](t)}
              </button>
            ))}
          </div>
          {modo === 'editar' && (
            <span className="text-muted-foreground text-[11px]">{d.dicaMarkdown}</span>
          )}
        </div>
      )}

      {modo === 'editar' ? (
        <Textarea
          value={value}
          onChange={(e) => onChange(e.target.value)}
          aria-label={d.descricaoRotulo}
          placeholder={d.descricaoPlaceholder}
          spellCheck
          className="min-h-40 flex-1 resize-none font-mono text-xs leading-relaxed"
        />
      ) : (
        <div
          role="region"
          aria-label={d.previaRotulo}
          className="min-h-40 flex-1 overflow-y-auto rounded-md border px-4 py-3"
        >
          {vazio ? (
            <p className="text-muted-foreground py-6 text-center text-sm">
              {/* Só leitura é a descrição do arquivo: não há Editar a sugerir. */}
              {somenteLeitura ? t.nucleo.sincronizada.semDescricao : d.semDescricao}
            </p>
          ) : (
            <Markdown source={value} />
          )}
        </div>
      )}
    </div>
  )
}
