import { useState } from 'react'
import { CheckCircle2, ChevronRight, CircleAlert, CircleDashed } from 'lucide-react'
import { CodeBlock } from '@/components/code-block'
import { CopyButton } from '@/components/copy-button'
import { useTextos, type Textos } from '@/i18n'
import {
  comoFrase,
  formatBytes,
  formatDuration,
  isJsonContent,
  prettyJson,
  statusTone,
  statusToneClass,
} from '@/lib/format'
import type { Capture, FlowRun, FlowStepRun } from '@/lib/types'
import { cn } from '@/lib/utils'

/**
 * O relato de um fluxo executado. Mostra os passos na ordem em que rodaram,
 * com o que cada um capturou: é o que responde "de onde veio este token" sem
 * abrir requisição por requisição.
 */
export function FlowRunPanel({ run }: { run: FlowRun }) {
  const t = useTextos()
  const capturadas = Object.entries(run.variables ?? {})

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center gap-2 text-xs">
        <span className="text-muted-foreground">
          {t.fluxos.relato.passosExecutados(
            run.steps.filter((p) => !p.skipped).length,
            run.steps.length,
          )}
        </span>
        <span className="text-muted-foreground ml-auto font-mono">
          {formatDuration(run.durationMs)}
        </span>
      </div>

      {/* A falha de um passo aparece no passo; a faixa é para o erro que não é de nenhum. */}
      {run.error && !run.steps.some((p) => p.error) && (
        <p role="alert" className="bg-destructive/10 text-destructive rounded-md px-3 py-2 text-xs">
          {comoFrase(run.error)}
        </p>
      )}

      <div className="flex flex-col gap-1.5">
        {run.steps.map((passo, i) => (
          <PassoExecutado key={passo.stepId || i} passo={passo} indice={i + 1} />
        ))}
      </div>

      {capturadas.length > 0 && (
        <div className="rounded-lg border p-2.5">
          <p className="text-muted-foreground mb-2 text-xs">
            {t.fluxos.relato.variaveisDoFluxo}
          </p>
          <div className="flex flex-col gap-1">
            {capturadas.map(([nome, valor]) => (
              <ValorCapturado key={nome} nome={nome} valor={valor} />
            ))}
          </div>
        </div>
      )}
    </div>
  )
}

function PassoExecutado({ passo, indice }: { passo: FlowStepRun; indice: number }) {
  const t = useTextos()
  const [aberto, setAberto] = useState(false)
  const resposta = passo.response
  const corpo = resposta?.bodyBase64 ? '' : (resposta?.body ?? '')

  return (
    <div className={cn('rounded-lg border', passo.error && 'border-destructive/40')}>
      <button
        type="button"
        onClick={() => setAberto((v) => !v)}
        disabled={!resposta}
        className="hover:bg-accent/50 flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-xs disabled:cursor-default disabled:hover:bg-transparent"
      >
        {resposta && (
          <ChevronRight className={cn('size-3.5 shrink-0 transition-transform', aberto && 'rotate-90')} />
        )}
        <IconeDoPasso passo={passo} />
        <span className="text-muted-foreground w-4 shrink-0 font-mono">{indice}</span>
        <span className={cn('truncate font-medium', passo.skipped && 'text-muted-foreground')}>
          {passo.name}
        </span>

        {passo.skipped ? (
          <span className="text-muted-foreground ml-auto shrink-0">
            {resposta?.script?.skipped ? t.fluxos.relato.puladoPeloScript : t.fluxos.relato.naoExecutado}
          </span>
        ) : (
          <>
            {(passo.captured?.length ?? 0) > 0 && (
              <span className="text-muted-foreground ml-auto shrink-0 font-mono">
                {passo.captured?.map((c) => `{{${c.var}}}`).join(' ')}
              </span>
            )}
            {resposta && (
              <>
                <span
                  className={cn(
                    (passo.captured?.length ?? 0) > 0 ? 'shrink-0' : 'ml-auto shrink-0',
                    'font-mono font-semibold',
                    statusToneClass[statusTone(resposta.status)],
                  )}
                >
                  {resposta.status || '—'}
                </span>
                <span className="text-muted-foreground shrink-0 font-mono">
                  {formatDuration(resposta.durationMs)}
                </span>
              </>
            )}
          </>
        )}
      </button>

      {passo.error && (
        <p role="alert" className="text-destructive px-2.5 pb-2 pl-9 text-xs">
          {comoFrase(passo.error)}
        </p>
      )}

      {aberto && resposta && (
        <div className="flex flex-col gap-2 border-t p-2.5">
          <p className="text-muted-foreground font-mono text-[11px] break-all">
            {resposta.request.method} {resposta.request.url}
          </p>
          {/* Os avisos do transporte (uma codificação que não se decodificou):
              sem eles o corpo abaixo pareceria lixo mandado pelo servidor. */}
          {(resposta.warnings?.length ?? 0) > 0 && (
            <ul role="note" className="text-status-warn flex flex-col gap-0.5 text-xs">
              {resposta.warnings?.map((aviso, i) => (
                <li key={i}>{aviso}</li>
              ))}
            </ul>
          )}
          {(passo.captured?.length ?? 0) > 0 && (
            <div className="flex flex-col gap-1">
              {passo.captured?.map((c) => (
                <ValorCapturado
                  key={c.var}
                  nome={c.var}
                  valor={c.value}
                  origem={origemDaCaptura(c, t)}
                />
              ))}
            </div>
          )}
          {resposta.bodyBase64 ? (
            <p className="text-muted-foreground text-xs">
              {t.fluxos.relato.corpoBinario(formatBytes(resposta.size))}
            </p>
          ) : (
            <CodeBlock
              code={isJsonContent(resposta.contentType) ? prettyJson(corpo) : corpo}
              language={isJsonContent(resposta.contentType) ? 'json' : 'plain'}
              className="max-h-64"
            />
          )}
        </div>
      )}
    </div>
  )
}

/** De onde a variável saiu, na ordem em que foi extraída. */
function origemDaCaptura(c: Capture, t: Textos): string {
  const partes: string[] = [t.fluxos.capturas.origens[c.from]]
  if (c.path) partes.push(c.path)
  if (c.queryParam) partes.push(`?${c.queryParam}`)
  return partes.join(' · ')
}

function IconeDoPasso({ passo }: { passo: FlowStepRun }) {
  if (passo.skipped) return <CircleDashed className="text-muted-foreground size-3.5 shrink-0" />
  if (passo.error) return <CircleAlert className="text-destructive size-3.5 shrink-0" />
  return <CheckCircle2 className="size-3.5 shrink-0 text-emerald-600 dark:text-emerald-500" />
}

/** Uma variável capturada, pronta para ser copiada. */
function ValorCapturado({
  nome,
  valor,
  origem,
}: {
  nome: string
  valor: string
  origem?: string
}) {
  const t = useTextos()
  return (
    <div className="flex items-center gap-2 text-xs">
      <span className="shrink-0 font-mono font-medium">{`{{${nome}}}`}</span>
      {origem && <span className="text-muted-foreground shrink-0">{origem}</span>}
      <span className="text-muted-foreground min-w-0 flex-1 truncate font-mono" title={valor}>
        {valor || t.fluxos.relato.vazio}
      </span>
      <CopyButton text={valor} variant="ghost" size="icon-xs" label="" />
    </div>
  )
}
