import { useRef } from 'react'
import { ArrowLeftRight, ChevronDown, Cpu, Globe, RadioTower, Waypoints, type LucideIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { useTextos } from '@/i18n'
import { PROTOCOLOS, type Protocolo } from '@/lib/protocolo'

/** Os nomes não se traduzem: são os dos próprios protocolos. */
export const NOME_DO_PROTOCOLO: Record<Protocolo, string> = {
  http: 'HTTP',
  graphql: 'GraphQL',
  websocket: 'WebSocket',
  sse: 'SSE',
  grpc: 'gRPC',
}

const ICONE_DO_PROTOCOLO: Record<Protocolo, LucideIcon> = {
  http: Globe,
  graphql: Waypoints,
  websocket: ArrowLeftRight,
  sse: RadioTower,
  grpc: Cpu,
}

/**
 * O protocolo da requisição, ao lado do nome: o ícone e o nome do que ela usa
 * e, no menu, os que o Resqui fala — é onde quem abre uma requisição nova
 * descobre que há WebSocket, GraphQL e SSE além do HTTP.
 *
 * O valor não é guardado em lugar nenhum: vem do que está escrito na
 * requisição (`protocoloDaRequisicao`), e escolher outro é editar a requisição
 * (`aplicarProtocolo`). Por isso o seletor vale também numa requisição salva.
 */
export function ProtocolPicker({
  value,
  onChange,
  focarDepois,
}: {
  value: Protocolo
  onChange: (protocolo: Protocolo) => void
  /** Para onde o foco vai depois de uma troca, em vez de voltar ao seletor. */
  focarDepois?: () => void
}) {
  const t = useTextos()
  const p = t.requisicao.protocolo
  const Icone = ICONE_DO_PROTOCOLO[value]
  // Se o menu fechou por uma troca: só então o foco muda de lugar. Fechado por
  // Esc ou escolhendo o mesmo, ele volta ao seletor, como em todo menu.
  const trocou = useRef(false)

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="outline"
          size="xs"
          aria-label={p.trocar(NOME_DO_PROTOCOLO[value])}
          title={p.rotulo}
          className="text-muted-foreground h-6 shrink-0 gap-1 px-1.5 text-[11px] font-semibold shadow-none has-[>svg]:px-1.5"
        >
          <Icone className="size-3.5" />
          {NOME_DO_PROTOCOLO[value]}
          <ChevronDown className="size-3 opacity-60" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="start"
        className="w-80"
        onCloseAutoFocus={(e) => {
          if (!trocou.current) return
          trocou.current = false
          if (!focarDepois) return
          e.preventDefault()
          focarDepois()
        }}
      >
        <DropdownMenuLabel className="text-muted-foreground text-xs font-normal">
          {p.rotulo}
        </DropdownMenuLabel>
        <DropdownMenuRadioGroup
          value={value}
          onValueChange={(escolhido) => {
            if (escolhido === value) return
            trocou.current = true
            onChange(escolhido as Protocolo)
          }}
        >
          {PROTOCOLOS.map((protocolo) => {
            const IconeDoItem = ICONE_DO_PROTOCOLO[protocolo]
            return (
              <DropdownMenuRadioItem key={protocolo} value={protocolo} className="items-start gap-2.5">
                <IconeDoItem className="text-muted-foreground mt-0.5" />
                <span className="flex min-w-0 flex-col gap-0.5">
                  <span className="font-medium">{NOME_DO_PROTOCOLO[protocolo]}</span>
                  <span className="text-muted-foreground text-xs">{p[protocolo]}</span>
                </span>
              </DropdownMenuRadioItem>
            )
          })}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
