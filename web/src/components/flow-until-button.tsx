import { ChevronDown, Waypoints } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { useWorkspace, type CaminhoAteAqui } from '@/hooks/use-workspace'
import { useTextos, type Textos } from '@/i18n'
import type { Tab } from '@/lib/tabs'

/**
 * Executa o fluxo até esta requisição, ao lado do Enviar.
 *
 * Uma requisição no meio de um caminho quase nunca funciona sozinha: ela espera
 * o `{{token}}` que o login capturou, ou o id que o passo anterior criou. Sem
 * este botão, abrir a aba dela e apertar Enviar dá um 401 que não é sobre ela —
 * e a saída seria rodar o fluxo inteiro pelo diálogo e voltar aqui.
 *
 * Só aparece quando há algum passo antes: sem preparo a rodar, ele faria o
 * mesmo que o Enviar ao lado.
 */
export function FlowUntilButton({ tab }: { tab: Tab }) {
  const ws = useWorkspace()
  const t = useTextos()
  const caminhos = ws.caminhosAte(tab.id)
  if (caminhos.length === 0) return null

  if (caminhos.length === 1) {
    const caminho = caminhos[0]
    return (
      <Button
        // Contornado: ao lado da URL, a ação principal é o Enviar.
        variant="outline"
        disabled={tab.running}
        onClick={() => void ws.runTabAte(tab.id, caminho)}
        className="min-w-[7rem]"
        title={dica(t, caminho)}
      >
        <Waypoints /> {rotulo(t, caminho.final)}
      </Button>
    )
  }

  // Em mais de um fluxo, o preparo de cada um é diferente: quem escolhe é quem
  // sabe o que está testando. A seta é o que avisa disso antes do clique — sem
  // ela o botão prometeria disparar, e abriria um menu.
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="outline"
          disabled={tab.running}
          className="min-w-[7rem]"
          title={t.fluxos.ateAqui.emVariosFluxos(caminhos.length)}
        >
          <Waypoints /> {rotulo(t, caminhos.every((c) => c.final))}
          <ChevronDown className="size-3.5 opacity-70" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-64">
        <DropdownMenuLabel>{t.fluxos.ateAqui.porQualFluxo}</DropdownMenuLabel>
        {caminhos.map((caminho) => (
          <DropdownMenuItem
            key={caminho.flow.id}
            onSelect={() => void ws.runTabAte(tab.id, caminho)}
            className="flex-col items-start gap-0.5"
          >
            <span className="w-full truncate font-medium">{caminho.flow.name}</span>
            <span className="text-muted-foreground text-xs">{resumo(t, caminho)}</span>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** O que este fluxo faz antes de chegar aqui, para escolher sem abrir o editor. */
function resumo(t: Textos, caminho: CaminhoAteAqui): string {
  return caminho.final
    ? t.fluxos.ateAqui.resumoFluxoInteiro(caminho.anteriores)
    : t.fluxos.ateAqui.resumoAteAqui(caminho.anteriores)
}

/**
 * Sendo esta requisição o último passo, executar "até aqui" é executar o fluxo
 * inteiro — e é isso que o botão precisa dizer, senão promete menos do que faz.
 */
function rotulo(t: Textos, final: boolean): string {
  return final ? t.fluxos.ateAqui.executarFluxo : t.fluxos.ateAqui.executarAteAqui
}

function dica(t: Textos, caminho: CaminhoAteAqui): string {
  return caminho.final
    ? t.fluxos.ateAqui.dicaFluxoInteiro(caminho.flow.name, caminho.anteriores)
    : t.fluxos.ateAqui.dicaAteAqui(caminho.flow.name, caminho.anteriores)
}
