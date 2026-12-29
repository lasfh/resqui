import { memo, useMemo, useState } from 'react'
import { CopyButton } from '@/components/copy-button'
import { Button } from '@/components/ui/button'
import { formatarNumero, useTextos } from '@/i18n'
import { formatDuration } from '@/lib/format'
import {
  NIVEIS_DO_CONSOLE,
  consoleComoTexto,
  contarPorNivel,
  filtrarConsole,
  nivelDe,
} from '@/lib/script-results'
import type { NivelDoConsole } from '@/lib/scripts-types'
import type { ConsoleEntry } from '@/lib/types'
import { cn } from '@/lib/utils'

/**
 * Quantas linhas se desenham de uma vez. O servidor guarda no máximo 200 no
 * histórico, mas uma execução ao vivo pode trazer mais, e um laço com
 * `console.log` chega a milhares: desenhar tudo de uma vez travaria o painel
 * por uma lista que ninguém vai ler inteira.
 */
const LOTE = 300

/**
 * A cor do rótulo de cada nível, pelas famílias de `.event-label` que o
 * painel de eventos já usa: erro em vermelho, aviso em âmbar, informação na
 * cor primária; log e depuração ficam neutros.
 */
const COR_DO_NIVEL: Record<NivelDoConsole, string | undefined> = {
  log: undefined,
  info: 'message',
  warn: 'custom',
  error: 'error',
  debug: undefined,
}

/**
 * O console dos scripts de uma execução: cada linha com o nível, a fase e o
 * tempo desde o começo do script, filtro por nível e cópia de tudo o que está
 * filtrado. Só props, como o resto dos resultados de script.
 */
export function ScriptConsole({ entries }: { entries: readonly ConsoleEntry[] | undefined }) {
  const t = useTextos()
  const tc = t.resposta.console
  const linhas = useMemo(() => entries ?? [], [entries])
  const contagem = useMemo(() => contarPorNivel(linhas), [linhas])
  const [ligados, setLigados] = useState<ReadonlySet<NivelDoConsole>>(
    () => new Set(NIVEIS_DO_CONSOLE),
  )
  const [limite, setLimite] = useState(LOTE)

  const filtradas = useMemo(() => filtrarConsole(linhas, ligados), [linhas, ligados])
  const presentes = NIVEIS_DO_CONSOLE.filter((n) => contagem[n] > 0)
  const todosLigados = presentes.every((n) => ligados.has(n))

  const alternar = (nivel: NivelDoConsole) => {
    setLigados((atual) => {
      const proximo = new Set(atual)
      if (proximo.has(nivel)) proximo.delete(nivel)
      else proximo.add(nivel)
      return proximo
    })
    setLimite(LOTE)
  }

  if (linhas.length === 0) {
    return (
      <p className="text-muted-foreground p-6 text-center text-sm">
        {tc.vazio(<code className="font-mono text-xs">console.log(...)</code>)}
      </p>
    )
  }

  const visiveis = filtradas.slice(0, limite)
  const restantes = filtradas.length - visiveis.length

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <div role="group" aria-label={tc.filtrarAria} className="bg-muted/60 flex items-center gap-1 rounded-md p-0.5">
          <button
            type="button"
            onClick={() => {
              setLigados(new Set(NIVEIS_DO_CONSOLE))
              setLimite(LOTE)
            }}
            aria-pressed={todosLigados}
            className={botaoDoFiltro(todosLigados)}
          >
            {tc.todos}
            <span className="ml-1 font-mono text-[10px] tabular-nums opacity-70">{formatarNumero(linhas.length)}</span>
          </button>
          {presentes.map((nivel) => (
            <button
              key={nivel}
              type="button"
              onClick={() => alternar(nivel)}
              aria-pressed={ligados.has(nivel)}
              className={botaoDoFiltro(ligados.has(nivel))}
            >
              {nivel}
              <span className="ml-1 font-mono text-[10px] tabular-nums opacity-70">{formatarNumero(contagem[nivel])}</span>
            </button>
          ))}
        </div>
        <div className="ml-auto">
          <CopyButton text={consoleComoTexto(filtradas)} label={t.comum.acoes.copiarTudo} />
        </div>
      </div>

      {filtradas.length === 0 ? (
        <p className="text-muted-foreground p-4 text-center text-sm">{tc.nenhumaLinha}</p>
      ) : (
        <div role="log" aria-label={tc.aria} className="overflow-hidden rounded-lg border">
          {visiveis.map((linha, i) => (
            <Linha key={i} linha={linha} />
          ))}
        </div>
      )}

      {restantes > 0 && (
        <Button variant="outline" size="xs" className="self-center" onClick={() => setLimite((l) => l + LOTE)}>
          {tc.mostrarMais(formatarNumero(Math.min(restantes, LOTE)), formatarNumero(restantes))}
        </Button>
      )}
    </div>
  )
}

/** As classes de um botão do controle segmentado, ligado ou não. */
function botaoDoFiltro(ligado: boolean): string {
  return cn(
    'focus-visible:ring-ring/40 rounded px-2 py-1 font-mono text-xs transition-colors outline-none focus-visible:ring-[3px]',
    ligado ? 'bg-background font-medium shadow-xs' : 'text-muted-foreground hover:text-foreground',
  )
}

/**
 * Uma linha do console. Memorizada porque as linhas não mudam depois de
 * chegar: trocar o filtro só monta as que passam a aparecer.
 */
const Linha = memo(function Linha({ linha }: { linha: ConsoleEntry }) {
  const t = useTextos().resposta.console
  const nivel = nivelDe(linha)
  return (
    <div className="even:bg-muted/25 grid grid-cols-[3.5rem_1fr] gap-x-3 border-b px-3 py-1.5 last:border-b-0">
      <span
        data-kind={COR_DO_NIVEL[nivel]}
        className="event-label mt-0.5 truncate rounded px-1.5 py-0.5 text-center font-mono text-[10px] font-medium"
      >
        {nivel}
      </span>
      <div className="flex min-w-0 items-start gap-2">
        <pre className="min-w-0 flex-1 overflow-x-auto font-mono text-xs break-words whitespace-pre-wrap">
          {linha.message}
        </pre>
        {linha.phase && (
          <span
            className="text-muted-foreground mt-0.5 shrink-0 text-[10px]"
            title={t.escritaNoScript[linha.phase]}
          >
            {t.faseCurta[linha.phase === 'prerequest' ? 'prerequest' : 'test']}
          </span>
        )}
        <span className="text-muted-foreground mt-0.5 shrink-0 font-mono text-[10px] tabular-nums">
          {formatDuration(linha.elapsedMs ?? 0)}
        </span>
      </div>
    </div>
  )
})

/** O gatilho da aba "Console": o nome e quantas linhas, em vermelho se há erro. */
export function ConsoleTabLabel({ entries }: { entries: readonly ConsoleEntry[] | undefined }) {
  const t = useTextos()
  const total = entries?.length ?? 0
  const comErro = entries?.some((e) => e.level === 'error') ?? false
  return (
    <>
      {t.comum.termos.console}
      {total > 0 && (
        <span
          className={cn(
            'bg-muted-foreground/15 rounded px-1 font-mono text-[10px] tabular-nums',
            comErro && 'bg-status-error/15 text-status-error',
          )}
        >
          {formatarNumero(total)}
        </span>
      )}
    </>
  )
}
