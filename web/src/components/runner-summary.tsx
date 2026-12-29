import { Download, RotateCcw } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { formatarDuracao, formatarBytes, useTextos, type Textos } from '@/i18n'
import type { RunCount, RunFailure, RunFailureSource, RunSummary } from '@/lib/runner-types'
import { cn } from '@/lib/utils'

/** Quantas falhas a tela lista; o arquivo exportado leva todas. */
const MAX_FALHAS_NA_TELA = 200

// A função, e não o texto: a tabela é avaliada uma vez, e o rótulo acompanha
// a troca de idioma.
const ROTULO_DA_ORIGEM: Record<RunFailureSource, (t: Textos) => string> = {
  assertion: (t) => t.rodada.resumo.origemAssercao,
  script: (t) => t.rodada.resumo.origemScript,
  request: (t) => t.rodada.resumo.origemRequisicao,
}

export interface RunnerSummaryProps {
  resumo: RunSummary
  /**
   * O resumo foi contado pela tela, porque o do servidor não chegou — a rodada
   * que você parou, ou que perdeu a conexão. A tabela avisa.
   */
  parcial?: boolean
  /** Baixa o resultado em JSON. Ausente, o botão some. */
  onExportar?: () => void
  /** Roda de novo com a mesma configuração. Ausente, o botão some. */
  onRodarDeNovo?: () => void
  /** Uma rodada está em curso: os botões ficam desligados, e a duração, que só existe no fim, não aparece. */
  rodando?: boolean
}

/**
 * O fim de uma rodada no molde do Newman: a tabela de executados e falhos por
 * iterações, requisições, scripts e asserções, os tempos de resposta e a
 * lista de falhas na ordem em que aconteceram. Quem já leu a saída do Newman
 * num CI reconhece os números; os rótulos estão no idioma da interface.
 */
export function RunnerSummary({
  resumo,
  parcial = false,
  onExportar,
  onRodarDeNovo,
  rodando = false,
}: RunnerSummaryProps) {
  const t = useTextos()
  const r = t.rodada.resumo
  const linhas: { chave: string; rotulo: string; conta: RunCount; extra?: string }[] = [
    { chave: 'iterations', rotulo: r.iteracoes, conta: resumo.iterations },
    { chave: 'requests', rotulo: t.comum.termos.requisicoes, conta: resumo.requests },
    { chave: 'testScripts', rotulo: r.scriptsDeTeste, conta: resumo.testScripts },
    { chave: 'prerequestScripts', rotulo: r.scriptsDePreRequisicao, conta: resumo.prerequestScripts },
    {
      chave: 'assertions',
      rotulo: r.assercoes,
      conta: resumo.assertions,
      extra: resumo.assertions.skipped > 0 ? r.puladas(resumo.assertions.skipped) : undefined,
    },
  ]
  const falhas = resumo.failures ?? []

  return (
    <div className="flex flex-col gap-4">
      {(onExportar || onRodarDeNovo) && (
        <div className="flex flex-wrap items-center gap-2">
          {onRodarDeNovo && (
            <Button size="sm" onClick={onRodarDeNovo} disabled={rodando}>
              <RotateCcw /> {r.rodarDeNovo}
            </Button>
          )}
          {onExportar && (
            <Button
              size="sm"
              variant="outline"
              onClick={onExportar}
              disabled={rodando}
              title={r.exportarDica}
            >
              <Download /> {r.exportar}
            </Button>
          )}
        </div>
      )}

      {parcial && (
        <p className="text-muted-foreground rounded-md border border-dashed px-3 py-2 text-xs">
          {r.parcial}
        </p>
      )}

      <div className="overflow-hidden rounded-lg border">
        <table className="w-full text-xs">
          <caption className="sr-only">{r.legenda}</caption>
          <thead className="bg-muted/40 text-muted-foreground">
            <tr>
              <th scope="col" className="px-3 py-1.5 text-left font-medium">
                <span className="sr-only">{r.item}</span>
              </th>
              <th scope="col" className="px-3 py-1.5 text-right font-medium">
                {r.executados}
              </th>
              <th scope="col" className="px-3 py-1.5 text-right font-medium">
                {r.falharam}
              </th>
            </tr>
          </thead>
          <tbody>
            {linhas.map(({ chave, rotulo, conta, extra }) => (
              <tr key={chave} className="border-t">
                <th
                  scope="row"
                  className={cn(
                    'px-3 py-1.5 text-left font-medium',
                    // Verde só para o que foi executado: zero de zero não passou em nada.
                    conta.failed > 0
                      ? 'text-status-error'
                      : conta.total > 0
                        ? 'text-status-ok'
                        : 'text-muted-foreground',
                  )}
                >
                  {rotulo}
                  {extra && (
                    <span className="text-muted-foreground ml-2 font-normal">({extra})</span>
                  )}
                </th>
                <td className="px-3 py-1.5 text-right font-mono tabular-nums">{conta.total}</td>
                <td
                  className={cn(
                    'px-3 py-1.5 text-right font-mono tabular-nums',
                    conta.failed > 0 && 'text-status-error font-semibold',
                  )}
                >
                  {conta.failed}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        <dl className="text-muted-foreground grid gap-1 border-t px-3 py-2 text-xs sm:grid-cols-[auto_1fr] sm:gap-x-4">
          {!rodando && (
            <>
              <dt>{r.duracaoTotal}</dt>
              <dd className="text-foreground font-mono">{formatarDuracao(resumo.durationMs)}</dd>
            </>
          )}
          <dt>{r.dadosRecebidos}</dt>
          <dd className="text-foreground font-mono">
            {formatarBytes(resumo.bytesReceived)}{' '}
            <span className="text-muted-foreground">{r.aproximado}</span>
          </dd>
          {/* Sem nenhuma resposta (todas falharam no envio) não há tempo a resumir. */}
          {resumo.responseMaxMs > 0 && (
            <>
              <dt>{r.tempoMedio}</dt>
              <dd className="text-foreground font-mono">
                {formatarDuracao(resumo.responseAverageMs)}{' '}
                <span className="text-muted-foreground">
                  {r.dispersao(
                    formatarDuracao(resumo.responseMinMs),
                    formatarDuracao(resumo.responseMaxMs),
                    formatarDuracao(resumo.responseSdMs),
                  )}
                </span>
              </dd>
            </>
          )}
        </dl>
      </div>

      {falhas.length > 0 ? (
        <section aria-labelledby="rodada-falhas" className="flex flex-col gap-2">
          <h3 id="rodada-falhas" className="text-sm font-medium">
            {r.falhas} <span className="text-muted-foreground font-normal">({falhas.length})</span>
          </h3>
          <ol className="overflow-hidden rounded-lg border">
            {falhas.slice(0, MAX_FALHAS_NA_TELA).map((f, i) => (
              <LinhaDeFalha key={i} falha={f} numero={i + 1} />
            ))}
          </ol>
          {falhas.length > MAX_FALHAS_NA_TELA && (
            <p className="text-muted-foreground text-xs">
              {r.maisFalhas(falhas.length - MAX_FALHAS_NA_TELA)}
            </p>
          )}
        </section>
      ) : (
        // Na rodada inteira, a faixa do topo já diz "sem falhas"; na que parou no
        // meio, ela só diz que parou.
        parcial && <p className="text-muted-foreground text-sm">{r.nenhumaFalha}</p>
      )}
    </div>
  )
}

/** Uma falha: número, origem, onde aconteceu e a mensagem. */
function LinhaDeFalha({ falha, numero }: { falha: RunFailure; numero: number }) {
  const t = useTextos()
  // A origem vem do servidor: uma que a tela não conhece aparece como veio.
  const origem = Object.hasOwn(ROTULO_DA_ORIGEM, falha.source)
    ? ROTULO_DA_ORIGEM[falha.source](t)
    : falha.source
  return (
    <li className="flex gap-3 border-b px-3 py-2 text-xs last:border-b-0">
      <span className="text-status-error w-6 shrink-0 text-right font-mono tabular-nums">
        {numero}.
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
          <span className="bg-muted-foreground/15 rounded px-1 text-[10px] font-medium uppercase">
            {origem}
          </span>
          <span className="font-medium">{falha.item?.name}</span>
          <span className="text-muted-foreground">{t.rodada.resumo.iteracao(falha.iteration + 1)}</span>
        </div>
        {falha.test && <span className="text-muted-foreground">{falha.test}</span>}
        {falha.message && (
          <span className="text-destructive font-mono break-words whitespace-pre-wrap">
            {falha.message}
          </span>
        )}
      </div>
    </li>
  )
}
