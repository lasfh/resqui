import { Languages } from 'lucide-react'
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { cn } from '@/lib/utils'
import { definirIdioma, IDIOMAS, useIdioma, useTextos, type Idioma } from './index.ts'

// Cada opção define `lang` próprio para leitores de tela pronunciarem o nome corretamente.

/** Seletor completo com o nome de cada idioma na própria língua. */
export function SeletorDeIdioma({ id }: { id?: string }) {
  const idioma = useIdioma()
  const t = useTextos()
  const atual = IDIOMAS.find((i) => i.valor === idioma)
  return (
    <Select value={idioma} onValueChange={(v) => definirIdioma(v as Idioma)}>
      <SelectTrigger id={id} size="sm" className="w-56" aria-label={t.comum.preferencias.idioma}>
        {/* Renderiza o rótulo direto para aparecer já no primeiro paint antes de o menu existir. */}
        <SelectValue lang={idioma}>{atual?.rotulo}</SelectValue>
      </SelectTrigger>
      <SelectContent>
        {IDIOMAS.map((i) => (
          <SelectItem key={i.valor} value={i.valor} lang={i.valor}>
            {i.rotulo}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

/** Atalho discreto no rodapé da barra lateral com código do idioma e menu de troca. */
export function AtalhoDeIdioma({ className }: { className?: string }) {
  const idioma = useIdioma()
  const t = useTextos()
  const atual = IDIOMAS.find((i) => i.valor === idioma)
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          title={t.comum.preferencias.idiomaAtual(atual?.rotulo ?? idioma)}
          aria-label={t.comum.preferencias.trocarIdioma}
          className={cn(
            'hover:text-foreground focus-visible:ring-ring flex shrink-0 items-center gap-1 rounded-sm outline-none focus-visible:ring-1',
            className,
          )}
        >
          <Languages className="size-3" />
          <span className="font-mono uppercase">{idioma.slice(0, 2)}</span>
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" side="top">
        {IDIOMAS.map((i) => (
          <DropdownMenuCheckboxItem
            key={i.valor}
            lang={i.valor}
            checked={i.valor === idioma}
            onCheckedChange={() => definirIdioma(i.valor)}
          >
            {i.rotulo}
          </DropdownMenuCheckboxItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
