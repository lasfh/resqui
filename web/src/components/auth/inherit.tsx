import { Info } from 'lucide-react'
import type { CamposDeAuthProps } from '@/components/auth/types'
import { useTextos } from '@/i18n'
import { descreverHeranca } from '@/lib/auth-fields'

/**
 * "Herdar" não tem campo nenhum: só diz de onde a autenticação vai sair, para
 * a seção não parecer vazia por engano. Quem montou o editor diz quem é o
 * dono da autenticação herdada (`contexto.heranca`); sem essa informação, o
 * texto fica genérico em vez de arriscar um nome errado.
 */
export function InheritFields({ contexto }: CamposDeAuthProps) {
  const t = useTextos()
  const texto =
    contexto.heranca === undefined ? t.auth.heranca.generica : descreverHeranca(contexto.heranca, t)
  return (
    <p className="text-muted-foreground flex items-start gap-1.5 text-sm">
      <Info className="mt-0.5 size-3.5 shrink-0" />
      <span>{texto}</span>
    </p>
  )
}
