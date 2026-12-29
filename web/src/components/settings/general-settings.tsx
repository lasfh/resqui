import { Moon, Sun } from 'lucide-react'
import { NetworkSettings } from '@/components/settings/network-settings'
import { TransportSettings } from '@/components/settings/transport-settings'
import { UpdateSettings } from '@/components/settings/update-settings'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { useTheme, type Theme } from '@/hooks/use-theme'
import { useTextos } from '@/i18n'
import { SeletorDeIdioma } from '@/i18n/seletor'

/**
 * Aba "Geral": o que vale para a aplicação inteira e não é de coleção nenhuma:
 * o idioma, o tema claro/escuro, a exposição opcional na rede local e as
 * configurações globais de proxy/TLS/mTLS.
 */
export function GeneralSettings() {
  const t = useTextos()
  const { theme, setTheme } = useTheme()
  const rotuloDoTema =
    theme === 'dark' ? t.comum.preferencias.temaEscuro : t.comum.preferencias.temaClaro

  return (
    <div className="flex flex-col gap-6">
      <section className="bg-card/40 flex flex-wrap items-center justify-between gap-4 rounded-lg border p-4">
        <h3 className="text-sm font-semibold">{t.comum.preferencias.idioma}</h3>
        <SeletorDeIdioma id="configuracoes-idioma" />
      </section>
      <section className="bg-card/40 flex flex-wrap items-center justify-between gap-4 rounded-lg border p-4">
        <h3 className="text-sm font-semibold">{t.comum.preferencias.tema}</h3>
        <Select value={theme} onValueChange={(v) => setTheme(v as Theme)}>
          <SelectTrigger
            id="configuracoes-tema"
            size="sm"
            className="w-56"
            aria-label={t.comum.preferencias.tema}
          >
            <SelectValue>
              <span className="flex items-center gap-2">
                {theme === 'dark' ? <Moon className="size-3.5" aria-hidden /> : <Sun className="size-3.5" aria-hidden />}
                {rotuloDoTema}
              </span>
            </SelectValue>
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="light">
              <Sun className="size-3.5" aria-hidden />
              {t.comum.preferencias.temaClaro}
            </SelectItem>
            <SelectItem value="dark">
              <Moon className="size-3.5" aria-hidden />
              {t.comum.preferencias.temaEscuro}
            </SelectItem>
          </SelectContent>
        </Select>
      </section>
      <NetworkSettings />
      <UpdateSettings />
      <TransportSettings />
    </div>
  )
}
