import { useId } from 'react'
import { Input } from '@/components/ui/input'
import { VarInput } from '@/components/var-input'
import { useTextos } from '@/i18n'
import type { KeyValue } from '@/lib/types'
import { cn } from '@/lib/utils'

interface PathVarsEditorProps {
  /** As variáveis de caminho da requisição, já de acordo com a URL (`pathVarsDaURL`). */
  items: KeyValue[]
  onChange: (items: KeyValue[]) => void
  className?: string
}

/**
 * A tabela das variáveis de caminho, dentro da aba Params, logo abaixo da
 * query — é onde o Postman as mostra.
 *
 * Diferente da query, as chaves aqui não se editam: elas vêm dos `:nome` da
 * URL, e a URL é a única fonte delas. Por isso não há adicionar, remover nem
 * desligar — mudar uma chave é mudar a URL. Só valor e descrição são da
 * pessoa. Sem variável nenhuma no caminho a tabela não aparece.
 */
export function PathVarsEditor({ items, onChange, className }: PathVarsEditorProps) {
  const titulo = useId()
  const t = useTextos()
  if (items.length === 0) return null

  // Editar o valor liga a linha: sem interruptor na tela, uma linha desligada
  // (vinda de uma importação) ficaria sem efeito sem ninguém saber por quê.
  const update = (index: number, patch: Partial<KeyValue>) =>
    onChange(items.map((item, i) => (i === index ? { ...item, ...patch, enabled: true } : item)))

  return (
    <section aria-labelledby={titulo} className={cn('flex flex-col gap-2', className)}>
      <div className="flex items-baseline justify-between gap-2 px-1">
        <h3 id={titulo} className="text-xs font-medium">
          {t.requisicao.pathVars.titulo}
        </h3>
        <span className="text-muted-foreground text-[11px]">
          {t.requisicao.pathVars.origem(
            <code className="font-mono">{t.requisicao.pathVars.exemploNome}</code>,
          )}
        </span>
      </div>

      <div className="overflow-hidden rounded-lg border" role="table" aria-labelledby={titulo}>
        <div
          role="row"
          className="text-muted-foreground bg-muted/50 grid grid-cols-[minmax(6rem,0.8fr)_1.4fr_1fr] items-center gap-2 border-b px-2 py-1.5 text-xs font-medium"
        >
          <span role="columnheader">{t.comum.campos.chave}</span>
          <span role="columnheader">{t.comum.campos.valor}</span>
          <span role="columnheader">{t.comum.campos.descricao}</span>
        </div>

        {items.map((item, index) => (
          <div
            key={item.key}
            role="row"
            className="grid grid-cols-[minmax(6rem,0.8fr)_1.4fr_1fr] items-center gap-2 border-b px-2 py-1.5 last:border-b-0"
          >
            <span
              role="cell"
              className={cn(
                'truncate px-3 font-mono text-xs',
                !item.enabled && 'text-muted-foreground line-through',
              )}
              title={item.enabled ? `:${item.key}` : t.requisicao.pathVars.desligada(item.key)}
            >
              {item.key}
            </span>
            <div role="cell" className="min-w-0">
              <VarInput
                value={item.value}
                onChange={(value) => update(index, { value })}
                placeholder={t.comum.campos.valor}
                aria-label={t.requisicao.pathVars.valorDe(item.key)}
                className="h-8 border-0 font-mono text-xs shadow-none focus-visible:ring-1"
              />
            </div>
            <div role="cell" className="min-w-0">
              <Input
                value={item.description ?? ''}
                onChange={(e) => update(index, { description: e.target.value })}
                placeholder={t.comum.campos.descricao}
                aria-label={t.requisicao.pathVars.descricaoDe(item.key)}
                className="h-8 border-0 text-xs shadow-none focus-visible:ring-1"
              />
            </div>
          </div>
        ))}
      </div>
    </section>
  )
}
