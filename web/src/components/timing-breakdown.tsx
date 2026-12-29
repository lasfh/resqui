import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { useTextos } from '@/i18n'
import { formatDuration } from '@/lib/format'
import { fasesDoTempo, temFases, type FaseId } from '@/lib/timings'
import type { Timings } from '@/lib/types'
import { cn } from '@/lib/utils'

interface TimingBreakdownProps {
  /**
   * As fases medidas; ausente ou vazio quando a execução não chegou a conectar,
   * caso em que o TimingButton não abre a cascata.
   */
  timings?: Timings
  /** A duração total da execução (`response.durationMs`). */
  totalMs: number
  /** A conexão já estava aberta (`response.network.reused`). */
  reused?: boolean
  /**
   * A versão de fato usada (`response.network.httpVersion`). No HTTP/3 a
   * conexão e o TLS são um passo só, contado inteiro na conexão: a nota explica
   * o traço no TLS, que sem ela pareceria uma conexão sem criptografia.
   */
  httpVersion?: string
}

/** Uma cor por fase, a mesma nos dois temas: a barra é pequena e só precisa ser distinta. */
const COR: Record<FaseId, string> = {
  dns: 'bg-sky-500',
  connect: 'bg-amber-500',
  tls: 'bg-violet-500',
  firstByte: 'bg-emerald-500',
  download: 'bg-primary',
  outros: 'bg-muted-foreground/40',
}

/**
 * Para onde foi o tempo de uma resposta: uma barra por fase da conexão, em
 * cascata, cada uma começando onde a anterior acabou — é o desenho que deixa
 * ver de relance se o lento foi o DNS, o handshake ou o servidor.
 *
 * Fase ausente fica na lista com um traço, em vez de sumir: "TLS —" numa URL
 * `https` diz que a conexão foi reaproveitada — ou que foi por HTTP/3, onde o
 * TLS já está contado na conexão —, e uma lista que encolhe de uma execução
 * para outra esconde justamente isso. A nota no fim diz qual dos dois foi.
 */
export function TimingBreakdown({ timings, totalMs, reused, httpVersion }: TimingBreakdownProps) {
  const t = useTextos().resposta.tempo
  // Reaproveitada vem antes: sem conexão nova não há fase de conexão a explicar.
  const nota = reused ? t.reaproveitada : httpVersion === 'HTTP/3' ? t.tlsNaConexao : undefined
  const fases = fasesDoTempo(timings, totalMs)

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-baseline justify-between gap-2">
        <span className="text-muted-foreground text-[10px] font-medium tracking-wide uppercase">
          {t.titulo}
        </span>
        <span className="font-mono text-xs tabular-nums">{formatDuration(totalMs)}</span>
      </div>

      <ol className="flex flex-col gap-1.5" aria-label={t.fasesAria}>
        {fases.map((fase) => (
          <li
            key={fase.id}
            className="grid grid-cols-[8.5rem_1fr_3.75rem] items-center gap-2"
            // O que a linha "Outros" é, para quem passa o mouse ou usa leitor de tela.
            title={fase.id === 'outros' ? t.sobreOutros : undefined}
          >
            <span
              className={cn('truncate text-xs', fase.ausente && 'text-muted-foreground')}
            >
              {fase.rotulo}
            </span>
            <span aria-hidden className="bg-muted relative h-2 overflow-hidden rounded-sm">
              {!fase.ausente && (
                <span
                  className={cn('absolute inset-y-0 rounded-sm', COR[fase.id])}
                  style={{
                    left: `${fase.inicio}%`,
                    // Uma fase de microssegundos ainda aparece como um traço.
                    width: `max(${fase.largura}%, 2px)`,
                  }}
                />
              )}
            </span>
            <span
              className={cn(
                'text-right font-mono text-xs tabular-nums',
                fase.ausente && 'text-muted-foreground',
              )}
            >
              {fase.ausente ? (
                <>
                  <span aria-hidden>—</span>
                  <span className="sr-only">{t.naoHouve}</span>
                </>
              ) : (
                formatDuration(fase.ms)
              )}
            </span>
          </li>
        ))}
      </ol>

      {nota && <p className="text-muted-foreground border-t pt-2 text-[11px]">{nota}</p>}
    </div>
  )
}

/**
 * O "tempo" da linha de status da resposta, que abre a cascata ao ser clicado.
 * Sem fases medidas é só o texto de sempre, sem botão: um botão que abre um
 * painel vazio é promessa que não se cumpre.
 */
export function TimingButton({ timings, totalMs, reused, httpVersion }: TimingBreakdownProps) {
  const t = useTextos().resposta
  const valor = formatDuration(totalMs)
  if (!temFases(timings)) {
    return (
      <span className="text-muted-foreground text-xs">
        {t.status.tempo} <span className="text-foreground font-mono tabular-nums">{valor}</span>
      </span>
    )
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="xs"
          className="text-muted-foreground hover:text-foreground -mx-1.5 -my-1 gap-1 px-1.5 text-xs font-normal"
          title={t.tempo.verFases}
        >
          {t.status.tempo}
          <span className="text-foreground font-mono tabular-nums underline decoration-dotted underline-offset-2">
            {valor}
          </span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-96 max-w-[calc(100vw-2rem)] p-3">
        <TimingBreakdown
          timings={timings}
          totalMs={totalMs}
          reused={reused}
          httpVersion={httpVersion}
        />
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
