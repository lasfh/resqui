import { useId, useState } from 'react'
import { ArrowDown, ArrowUp, MoreHorizontal, Plus, Trash2 } from 'lucide-react'
import { MethodBadge } from '@/components/method-badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { useTextos } from '@/i18n'
import type { RequisicaoDisponivel } from '@/lib/tree'
import {
  CAPTURE_SOURCES,
  novoPassoLocal,
  type CaptureSource,
  type FlowCapture,
  type FlowStep,
} from '@/lib/types'
import { cn } from '@/lib/utils'

/**
 * Edita os passos de um fluxo: qual requisição roda, em que ordem e o que se
 * guarda da resposta de cada uma para os passos seguintes usarem.
 */
export function FlowStepsEditor({
  steps,
  onChange,
  requisicoes,
}: {
  steps: FlowStep[]
  onChange: (steps: FlowStep[]) => void
  requisicoes: RequisicaoDisponivel[]
}) {
  const t = useTextos()
  const atualizar = (index: number, patch: Partial<FlowStep>) =>
    onChange(steps.map((p, i) => (i === index ? { ...p, ...patch } : p)))

  const remover = (index: number) => onChange(steps.filter((_, i) => i !== index))

  const mover = (index: number, direcao: -1 | 1) => {
    const destino = index + direcao
    if (destino < 0 || destino >= steps.length) return
    const copia = [...steps]
    ;[copia[index], copia[destino]] = [copia[destino], copia[index]]
    onChange(copia)
  }

  const acrescentar = () =>
    onChange([...steps, { id: novoPassoLocal(), requestId: requisicoes[0]?.id ?? '', captures: [] }])

  if (requisicoes.length === 0) {
    return (
      <p className="text-muted-foreground px-3 py-8 text-center text-sm">
        {t.fluxos.passos.colecaoSemRequisicoes}
      </p>
    )
  }

  return (
    <div className="flex flex-col gap-3">
      {steps.length === 0 && (
        <p className="text-muted-foreground px-3 py-6 text-center text-sm">
          {t.fluxos.passos.nenhumPasso}
        </p>
      )}

      {steps.map((passo, index) => (
        <Passo
          // A `key` é a do passo, e não a posição: reordenar leva junto o que
          // estava aberto.
          key={passo.id}
          passo={passo}
          numero={index + 1}
          total={steps.length}
          requisicoes={requisicoes}
          onChange={(patch) => atualizar(index, patch)}
          onMover={(direcao) => mover(index, direcao)}
          onRemover={() => remover(index)}
        />
      ))}

      <Button variant="outline" size="sm" onClick={acrescentar} className="self-start">
        <Plus /> {t.fluxos.passos.novoPasso}
      </Button>
    </div>
  )
}

/** O que foge do padrão num passo e, por isso, não pode ficar escondido. */
function temOpcaoMudada(passo: FlowStep): boolean {
  return Boolean(passo.disabled || passo.continueOnError || (passo.delayMs ?? 0) > 0)
}

/**
 * Um passo: a requisição, o apelido e o que se captura da resposta. Ativo,
 * seguir se falhar e a espera ficam em "Mais opções", que já nasce aberto
 * quando algum deles não está no padrão.
 */
function Passo({
  passo,
  numero,
  total,
  requisicoes,
  onChange,
  onMover,
  onRemover,
}: {
  passo: FlowStep
  numero: number
  total: number
  requisicoes: RequisicaoDisponivel[]
  onChange: (patch: Partial<FlowStep>) => void
  onMover: (direcao: -1 | 1) => void
  onRemover: () => void
}) {
  const t = useTextos()
  const p = t.fluxos.passos
  const [opcoes, setOpcoes] = useState(() => temOpcaoMudada(passo))
  const idOpcoes = useId()
  const escolhida = requisicoes.find((r) => r.id === passo.requestId)

  return (
    <div className={cn('rounded-lg border p-2.5', passo.disabled && 'bg-muted/30 opacity-70')}>
      <div className="flex items-center gap-2">
        <span className="text-muted-foreground w-5 shrink-0 text-center font-mono text-xs">
          {numero}
        </span>
        <Select value={passo.requestId} onValueChange={(requestId) => onChange({ requestId })}>
          <SelectTrigger
            size="sm"
            className="min-w-0 flex-1"
            title={escolhida?.caminho ?? p.escolhaARequisicao}
          >
            {/* O conteúdo do gatilho é escrito aqui, e não copiado do
                item escolhido, para poder encolher: numa linha estreita
                quem cede é a pasta, e o nome da requisição fica. */}
            <SelectValue placeholder={p.escolhaARequisicao}>
              {escolhida ? (
                <NomeDaRequisicao req={escolhida} />
              ) : (
                // O passo aponta para uma requisição que não está mais na
                // coleção. Sem isto o campo ficaria em branco, e o motivo
                // só apareceria ao executar o fluxo.
                <span className="text-destructive truncate">{p.requisicaoRemovida}</span>
              )}
            </SelectValue>
          </SelectTrigger>
          <SelectContent className="max-w-[min(32rem,var(--radix-select-content-available-width))]">
            {requisicoes.map((req) => (
              <SelectItem key={req.id} value={req.id}>
                <NomeDaRequisicao req={req} />
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Input
          value={passo.name ?? ''}
          onChange={(e) => onChange({ name: e.target.value })}
          placeholder={p.apelido}
          title={p.dicaApelido}
          className="h-8 w-32 shrink-0 text-xs"
        />
        <Button
          variant="ghost"
          size="icon-xs"
          aria-label={p.subir(numero)}
          title={p.subir(numero)}
          disabled={numero === 1}
          onClick={() => onMover(-1)}
        >
          <ArrowUp className="size-3.5" />
        </Button>
        <Button
          variant="ghost"
          size="icon-xs"
          aria-label={p.descer(numero)}
          title={p.descer(numero)}
          disabled={numero === total}
          onClick={() => onMover(1)}
        >
          <ArrowDown className="size-3.5" />
        </Button>
        <Button
          variant="ghost"
          size="icon-xs"
          aria-label={t.comum.acoes.maisOpcoes}
          title={t.comum.acoes.maisOpcoes}
          aria-expanded={opcoes}
          aria-controls={opcoes ? idOpcoes : undefined}
          onClick={() => setOpcoes((aberto) => !aberto)}
          className={cn(opcoes && 'bg-accent text-accent-foreground')}
        >
          <MoreHorizontal className="size-3.5" />
        </Button>
        <Button
          variant="ghost"
          size="icon-xs"
          aria-label={p.remover(numero)}
          title={p.remover(numero)}
          onClick={onRemover}
          className="text-muted-foreground hover:text-destructive"
        >
          <Trash2 className="size-3.5" />
        </Button>
      </div>

      <CapturasDoPasso
        capturas={passo.captures ?? []}
        onChange={(captures) => onChange({ captures })}
      />

      {opcoes && (
        <div
          id={idOpcoes}
          className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-2 border-t pt-2 text-xs"
        >
          <label className="flex items-center gap-1.5">
            <Switch
              checked={!passo.disabled}
              onCheckedChange={(ligado) => onChange({ disabled: !ligado })}
            />
            <span className="text-muted-foreground">{p.ativo}</span>
          </label>
          <label className="flex items-center gap-1.5">
            <Switch
              checked={passo.continueOnError ?? false}
              onCheckedChange={(continueOnError) => onChange({ continueOnError })}
            />
            <span className="text-muted-foreground">{p.seguirMesmoSeFalhar}</span>
          </label>
          <label className="text-muted-foreground ml-auto flex items-center gap-1.5">
            {p.esperarAntes}
            <Input
              type="number"
              min={0}
              max={60000}
              value={passo.delayMs ?? 0}
              onChange={(e) => onChange({ delayMs: Math.max(0, Number(e.target.value) || 0) })}
              className="h-7 w-20 text-xs"
            />
            ms
          </label>
        </div>
      )}
    </div>
  )
}

/**
 * O nome de uma requisição na lista e no gatilho: método, a pasta em cinza e o
 * nome. Os dois textos encolhem, e como a pasta costuma ser a parte comprida é
 * ela que perde primeiro — o nome é o que identifica o passo.
 */
function NomeDaRequisicao({ req }: { req: RequisicaoDisponivel }) {
  return (
    <span className="flex min-w-0 items-center gap-2">
      <MethodBadge method={req.method} />
      <span className="flex min-w-0 items-baseline">
        {req.pasta && <span className="text-muted-foreground truncate">{req.pasta}</span>}
        <span className="truncate">{req.name}</span>
      </span>
    </span>
  )
}

/** As capturas de um passo: o que da resposta dele vira variável. */
function CapturasDoPasso({
  capturas,
  onChange,
}: {
  capturas: FlowCapture[]
  onChange: (capturas: FlowCapture[]) => void
}) {
  const t = useTextos()
  const atualizar = (index: number, patch: Partial<FlowCapture>) =>
    onChange(capturas.map((c, i) => (i === index ? { ...c, ...patch } : c)))

  return (
    <div className="mt-2 flex flex-col gap-1.5 pl-7">
      {capturas.map((captura, index) => (
        <div key={index} className="flex items-center gap-1.5">
          <span className="text-muted-foreground shrink-0 font-mono text-xs">{'{{'}</span>
          <Input
            value={captura.var}
            onChange={(e) => atualizar(index, { var: e.target.value })}
            placeholder={t.fluxos.capturas.placeholderVariavel}
            className="h-8 w-36 font-mono text-xs"
            aria-label={t.fluxos.capturas.nomeDaVariavel}
          />
          <span className="text-muted-foreground shrink-0 font-mono text-xs">{'}}'}</span>
          <span className="text-muted-foreground shrink-0 text-xs">{t.fluxos.capturas.de}</span>
          <Select
            value={captura.from}
            onValueChange={(from) => atualizar(index, { from: from as CaptureSource })}
          >
            <SelectTrigger size="sm" className="w-28 shrink-0">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {CAPTURE_SOURCES.map((origem) => (
                <SelectItem key={origem} value={origem}>
                  {t.fluxos.capturas.origens[origem]}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {/* O status é a resposta inteira: não há caminho nem parâmetro nele. O
              que já estava digitado fica no passo, para quem volta de origem. */}
          {captura.from !== 'status' && (
            <>
              <Input
                value={captura.path ?? ''}
                onChange={(e) => atualizar(index, { path: e.target.value })}
                placeholder={t.fluxos.capturas.exemplosDeCaminho[captura.from]}
                title={t.fluxos.capturas.caminhoACapturar}
                className="h-8 min-w-0 flex-1 font-mono text-xs"
                aria-label={t.fluxos.capturas.caminhoACapturar}
              />
              {/* Segundo estágio: o valor achado é uma URL, e o que se quer é um
                  parâmetro dela — o `code` do `redirect` de um OAuth. */}
              <span className="text-muted-foreground shrink-0 font-mono text-xs">?</span>
              <Input
                value={captura.queryParam ?? ''}
                onChange={(e) => atualizar(index, { queryParam: e.target.value })}
                placeholder={t.fluxos.capturas.placeholderParametro}
                title={t.fluxos.capturas.dicaParametro}
                className="h-8 w-24 shrink-0 font-mono text-xs"
                aria-label={t.fluxos.capturas.parametroDaUrl}
              />
            </>
          )}
          <Button
            variant="ghost"
            size="icon-xs"
            aria-label={t.fluxos.capturas.remover}
            title={t.fluxos.capturas.remover}
            onClick={() => onChange(capturas.filter((_, i) => i !== index))}
            className="text-muted-foreground hover:text-destructive ml-auto"
          >
            <Trash2 className="size-3.5" />
          </Button>
        </div>
      ))}

      <Button
        variant="ghost"
        size="xs"
        onClick={() => onChange([...capturas, { var: '', from: 'body', path: '' }])}
        className="text-muted-foreground self-start"
      >
        <Plus className="size-3" /> {t.fluxos.capturas.capturarDaResposta}
      </Button>
    </div>
  )
}
