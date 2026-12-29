import { useId, useMemo, useState } from 'react'
import { Search } from 'lucide-react'
import { Input } from '@/components/ui/input'
import { useTextos } from '@/i18n'
import { trechosAgrupados, trechosProntos } from '@/lib/script-snippets'
import type { TrechoPronto } from '@/lib/scripts-types'
import { cn } from '@/lib/utils'

/**
 * O painel de trechos prontos ao lado do editor de scripts: os clássicos do
 * Postman, agrupados e com busca. Um clique insere o trecho no cursor do
 * editor — quem sabe onde fica o cursor é o editor, então o painel só avisa
 * qual foi escolhido.
 *
 * Mostra só os trechos que fazem sentido na fase aberta: um teste da resposta
 * no de pré-requisição falharia sempre, porque lá ainda não há resposta.
 */
export function ScriptSnippets({
  fase,
  onInserir,
  disabled = false,
  className,
}: {
  fase: 'prerequest' | 'test'
  onInserir: (trecho: TrechoPronto) => void
  disabled?: boolean
  className?: string
}) {
  const t = useTextos()
  const [busca, setBusca] = useState('')
  // Os trechos são os do idioma em vigor: trocar o idioma troca título,
  // descrição, grupo e o código inserido — e a busca procura na língua da tela.
  const grupos = useMemo(() => trechosAgrupados(fase, busca, trechosProntos(t)), [fase, busca, t])
  const idDaBusca = useId()

  return (
    <aside aria-label={t.scripts.painel.rotulo} className={cn('flex min-h-0 flex-col gap-2', className)}>
      <div className="relative shrink-0">
        <Search
          aria-hidden
          className="text-muted-foreground pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2"
        />
        <label htmlFor={idDaBusca} className="sr-only">
          {t.scripts.painel.rotuloDaBusca}
        </label>
        <Input
          id={idDaBusca}
          value={busca}
          onChange={(e) => setBusca(e.target.value)}
          placeholder={t.scripts.painel.buscar}
          className="h-7 pl-7 text-xs"
        />
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto pr-1">
        {grupos.length === 0 ? (
          <p className="text-muted-foreground p-4 text-center text-xs">
            {t.scripts.painel.nenhum(busca.trim())}
          </p>
        ) : (
          grupos.map((grupo) => (
            <section key={grupo.categoria} className="mb-3 last:mb-0">
              <h4 className="text-muted-foreground mb-1 px-2 text-[11px] font-medium tracking-wide uppercase">
                {grupo.categoria}
              </h4>
              <ul className="flex flex-col">
                {grupo.trechos.map((trecho) => (
                  <li key={trecho.id}>
                    <button
                      type="button"
                      disabled={disabled}
                      onClick={() => onInserir(trecho)}
                      // A descrição vai na dica e também para o leitor de
                      // tela, que não vê a dica.
                      title={trecho.descricao}
                      aria-description={trecho.descricao}
                      className="hover:bg-accent hover:text-accent-foreground focus-visible:ring-ring/40 w-full rounded-md px-2 py-1 text-left text-xs transition-colors outline-none focus-visible:ring-[3px] disabled:pointer-events-none disabled:opacity-50"
                    >
                      {trecho.titulo}
                    </button>
                  </li>
                ))}
              </ul>
            </section>
          ))
        )}
      </div>
    </aside>
  )
}
