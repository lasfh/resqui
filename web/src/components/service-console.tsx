import { memo, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { ArrowDown, Eraser, Loader2, RefreshCw } from 'lucide-react'
import { CopyButton } from '@/components/copy-button'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { limparConsoleAoVivo, reconectarServico, type ServicoAoVivo } from '@/hooks/workspace/use-servico-ao-vivo'
import { useTextos } from '@/i18n'
import {
  FONTES_DO_CONSOLE,
  consoleComoTexto,
  contarPorFonte,
  filtrarLinhas,
  horaDaLinha,
} from '@/lib/console-do-servico'
import type { ServiceLogLine, ServiceLogSource } from '@/lib/servicos-types'
import { cn } from '@/lib/utils'

/**
 * Quantas linhas se desenham no fim: o console guarda até 5000, e desenhar
 * todas a cada rajada travaria o painel. É o fim que se lê ao vivo; o que
 * ficou para trás sai inteiro no "Copiar".
 */
const LINHAS_DESENHADAS = 1000

/** A cor do rótulo de cada fonte, pelas famílias de `.event-label`. */
const COR_DA_FONTE: Record<ServiceLogSource, string | undefined> = {
  stdout: undefined,
  stderr: 'error',
  resqui: 'message',
  request: 'done',
}

/**
 * Console ao vivo de um serviço via SSE (saída padrão/erro, passos do Resqui e
 * pedidos encaminhados), com filtro por texto/fonte, cópia e rolagem automática.
 * É `memo` e lê `vivo` (dividido com o cabeçalho) para não redesenhar a cada
 * tecla no editor ao lado.
 */
export const ServiceConsole = memo(function ServiceConsole({
  serviceId,
  vivo,
}: {
  serviceId: string | null
  vivo: ServicoAoVivo
}) {
  const t = useTextos()
  const c = t.servicos.console
  const linhas = vivo.console.linhas
  const [fontes, setFontes] = useState<ReadonlySet<ServiceLogSource>>(() => new Set(FONTES_DO_CONSOLE))
  const [filtro, setFiltro] = useState('')
  const [seguir, setSeguir] = useState(true)
  const lista = useRef<HTMLDivElement>(null)

  const contagem = useMemo(() => contarPorFonte(linhas), [linhas])
  const filtradas = useMemo(() => filtrarLinhas(linhas, fontes, filtro), [linhas, fontes, filtro])
  const visiveis = filtradas.length > LINHAS_DESENHADAS ? filtradas.slice(-LINHAS_DESENHADAS) : filtradas

  // Gruda no fim: a linha nova aparece sem ninguém rolar. Quem subiu para ler
  // solta a cola (`aoRolar`), e o botão "Acompanhar o fim" a devolve.
  useLayoutEffect(() => {
    const el = lista.current
    if (seguir && el) el.scrollTop = el.scrollHeight
  }, [visiveis, seguir])

  const aoRolar = () => {
    const el = lista.current
    if (!el) return
    const noFim = el.scrollHeight - el.scrollTop - el.clientHeight < 24
    if (noFim !== seguir) setSeguir(noFim)
  }

  const alternar = (fonte: ServiceLogSource) =>
    setFontes((atual) => {
      const proximo = new Set(atual)
      if (proximo.has(fonte)) proximo.delete(fonte)
      else proximo.add(fonte)
      return proximo
    })

  return (
    <div className="flex h-full min-h-0 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <div role="group" aria-label={c.filtrarAria} className="bg-muted/60 flex items-center gap-1 rounded-md p-0.5">
          {FONTES_DO_CONSOLE.map((fonte) => (
            <button
              key={fonte}
              type="button"
              onClick={() => alternar(fonte)}
              aria-pressed={fontes.has(fonte)}
              title={c.fontesDica[fonte]}
              className={botaoDoFiltro(fontes.has(fonte))}
            >
              {c.fontes[fonte]}
              <span className="ml-1 font-mono text-[10px] tabular-nums opacity-70">{contagem[fonte]}</span>
            </button>
          ))}
        </div>
        <Input
          value={filtro}
          onChange={(e) => setFiltro(e.target.value)}
          placeholder={c.filtrar}
          aria-label={c.filtrar}
          className="h-7 w-40 min-w-0 flex-1 text-xs"
        />
        <div className="ml-auto flex items-center gap-1">
          {!seguir && (
            <Button variant="ghost" size="xs" onClick={() => setSeguir(true)}>
              <ArrowDown /> {c.seguir}
            </Button>
          )}
          <Button
            variant="ghost"
            size="xs"
            onClick={() => serviceId && limparConsoleAoVivo(serviceId)}
            disabled={!serviceId || linhas.length === 0}
          >
            <Eraser /> {c.limpar}
          </Button>
          <CopyButton text={() => consoleComoTexto(filtradas)} variant="ghost" label={t.comum.acoes.copiarTudo} />
        </div>
      </div>

      {serviceId && vivo.desistiu ? (
        // A ligação parou de tentar: dizer isso, sem o círculo girando, e
        // deixar a pessoa pedir outra tentativa.
        <div className="text-status-warn flex flex-wrap items-center gap-2 text-xs" role="status">
          <span>{c.desistiu(c.porqueDesistiu[vivo.desistiu])}</span>
          <Button variant="outline" size="xs" onClick={() => reconectarServico(serviceId)}>
            <RefreshCw /> {c.tentarDeNovo}
          </Button>
        </div>
      ) : (
        serviceId &&
        !vivo.conectado && (
          <p className="text-muted-foreground flex items-center gap-1.5 text-xs" role="status">
            <Loader2 className="size-3.5 animate-spin" aria-hidden /> {c.reconectando}
          </p>
        )
      )}
      {vivo.console.descartadas > 0 && (
        <p className="text-status-warn text-xs">{c.descartadas(vivo.console.descartadas)}</p>
      )}

      {linhas.length === 0 ? (
        <p className="text-muted-foreground p-4 text-center text-sm">{c.vazio}</p>
      ) : filtradas.length === 0 ? (
        <p className="text-muted-foreground p-4 text-center text-sm">{c.nenhumaNoFiltro}</p>
      ) : (
        <div
          ref={lista}
          onScroll={aoRolar}
          role="log"
          aria-label={c.aria}
          aria-live="off"
          className="min-h-0 flex-1 overflow-y-auto rounded-lg border"
        >
          {visiveis.map((linha) => (
            <Linha key={linha.seq} linha={linha} />
          ))}
        </div>
      )}
    </div>
  )
})

/** As classes de um botão do filtro, ligado ou não (o mesmo controle do console dos scripts). */
function botaoDoFiltro(ligado: boolean): string {
  return cn(
    'focus-visible:ring-ring/40 rounded px-2 py-1 font-mono text-xs transition-colors outline-none focus-visible:ring-[3px]',
    ligado ? 'bg-background font-medium shadow-xs' : 'text-muted-foreground hover:text-foreground',
  )
}

/** Uma linha do console; não muda depois de chegar, então só as novas são montadas. */
const Linha = memo(function Linha({ linha }: { linha: ServiceLogLine }) {
  const t = useTextos().servicos.console
  return (
    <div className="even:bg-muted/25 grid grid-cols-[4rem_5.5rem_1fr] gap-x-2 border-b px-2 py-1 last:border-b-0">
      <span className="text-muted-foreground mt-0.5 font-mono text-[10px] tabular-nums">{horaDaLinha(linha.t)}</span>
      <span
        data-kind={COR_DA_FONTE[linha.src]}
        className="event-label mt-0.5 truncate rounded px-1.5 py-0.5 text-center font-mono text-[10px] font-medium"
      >
        {t.fontes[linha.src]}
      </span>
      <pre
        className={cn(
          'min-w-0 overflow-x-auto font-mono text-xs break-words whitespace-pre-wrap',
          linha.src === 'stderr' && 'text-status-error',
          linha.src === 'resqui' && 'text-muted-foreground',
        )}
      >
        {linha.text}
      </pre>
    </div>
  )
})
