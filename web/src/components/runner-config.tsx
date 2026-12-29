import { useMemo, useRef, useState, type ReactNode } from 'react'
import { ArrowDown, ArrowUp, FileSpreadsheet, ListRestart, X } from 'lucide-react'
import { MethodBadge } from '@/components/method-badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { formatarBytes, useTextos, type Textos } from '@/i18n'
import {
  LIMITE_DO_ENVIO,
  cabeNoEnvio,
  formatoDoArquivo,
  lerArquivoDeDados,
  previaDosDados,
} from '@/lib/data-file'
import {
  MAX_ATRASO_MS,
  MAX_ITERACOES,
  moverNaOrdem,
  type ConfiguracaoDaRodada,
} from '@/lib/runner-state'
import type { PastaDisponivel, RequisicaoDisponivel } from '@/lib/tree'
import { cn } from '@/lib/utils'

/** O valor do seletor para "coleção inteira" e "sem ambiente": o Radix não aceita vazio. */
const NENHUM = '__nenhum__'
/** Linhas da prévia do arquivo de dados. */
const LINHAS_DA_PREVIA = 5
/**
 * As setas de reordenar aparecem com o mouse ou o foco na linha. A desligada
 * precisa ser escondida à parte: o `disabled:opacity-50` do botão venceria.
 */
const SETA =
  'opacity-0 group-focus-within:opacity-100 group-hover:opacity-100 focus-visible:opacity-100 disabled:opacity-0 group-hover:disabled:opacity-30'

export interface RunnerConfigProps {
  config: ConfiguracaoDaRodada
  onChange: (patch: Partial<ConfiguracaoDaRodada>) => void
  /**
   * Troca o escopo. É um callback à parte porque a lista de requisições muda
   * junto, e quem a monta a partir da árvore é quem hospeda.
   */
  onEscopo: (folderId: string | null) => void
  /** As requisições do escopo, na ordem da tela; `config.ordem` as reordena. */
  requisicoes: RequisicaoDisponivel[]
  pastas: PastaDisponivel[]
  ambientes: { id: string; name: string }[]
  nomeDaColecao: string
}

/**
 * A configuração de uma rodada: escopo, ambiente, iterações, atraso, arquivo
 * de dados, as quatro chaves e a lista das requisições, que você marca e
 * reordena só para esta rodada — nada disso muda a coleção.
 */
export function RunnerConfig({
  config,
  onChange,
  onEscopo,
  requisicoes,
  pastas,
  ambientes,
  nomeDaColecao,
}: RunnerConfigProps) {
  const t = useTextos()
  const c = t.rodada.configuracao
  return (
    <div className="grid min-h-0 flex-1 gap-4 md:grid-cols-[minmax(16rem,20rem)_1fr]">
      <div className="flex min-h-0 flex-col gap-4 overflow-y-auto pr-1">
        <Campo id="rodada-escopo" rotulo={c.oQueRodar}>
          <Select
            value={config.folderId ?? NENHUM}
            onValueChange={(v) => onEscopo(v === NENHUM ? null : v)}
          >
            <SelectTrigger id="rodada-escopo" size="sm" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={NENHUM}>{c.colecaoInteira(nomeDaColecao)}</SelectItem>
              {pastas.map((p) => (
                <SelectItem key={p.id} value={p.id} disabled={p.requisicoes === 0}>
                  {/* O caminho inteiro, e não o nome recuado: o texto do item é o
                      que aparece no gatilho, e lá o recuo não diria nada. */}
                  <span className="truncate">{p.caminho}</span>
                  <span
                    className="text-muted-foreground text-xs tabular-nums"
                    title={t.comum.contagens.requisicoes(p.requisicoes)}
                  >
                    {p.requisicoes}
                  </span>
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Campo>

        <Campo id="rodada-ambiente" rotulo={t.comum.termos.ambiente}>
          <Select
            value={config.environmentId ?? NENHUM}
            onValueChange={(v) => onChange({ environmentId: v === NENHUM ? null : v })}
          >
            <SelectTrigger id="rodada-ambiente" size="sm" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={NENHUM}>{t.comum.termos.semAmbiente}</SelectItem>
              {ambientes.map((a) => (
                <SelectItem key={a.id} value={a.id}>
                  {a.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Campo>

        <div className="grid grid-cols-2 gap-3">
          <Campo
            id="rodada-iteracoes"
            rotulo={c.iteracoes}
            dica={
              // Um CSV só com o cabeçalho não tem última linha para repetir.
              config.dados && config.dados.linhas > 0 && config.iteracoes > config.dados.linhas
                ? c.iteracoesAlemDasLinhas
                : c.iteracoesDica
            }
          >
            <Input
              id="rodada-iteracoes"
              type="number"
              inputMode="numeric"
              min={1}
              max={MAX_ITERACOES}
              step={1}
              value={Number.isNaN(config.iteracoes) ? '' : config.iteracoes}
              onChange={(e) => onChange({ iteracoes: e.target.valueAsNumber })}
              className="h-8 text-sm"
            />
          </Campo>
          <Campo
            id="rodada-atraso"
            rotulo={c.atraso}
            dica={c.atrasoDica}
          >
            <Input
              id="rodada-atraso"
              type="number"
              inputMode="numeric"
              min={0}
              max={MAX_ATRASO_MS}
              step={100}
              value={Number.isNaN(config.atrasoMs) ? '' : config.atrasoMs}
              onChange={(e) => onChange({ atrasoMs: e.target.valueAsNumber })}
              className="h-8 text-sm"
            />
          </Campo>
        </div>

        <ArquivoDeDados config={config} onChange={onChange} />

        <div className="flex flex-col gap-3 rounded-lg border p-3">
          <Chave
            id="rodada-parar-erro"
            rotulo={c.pararNoErro}
            dica={c.pararNoErroDica}
            checked={config.pararNoErro}
            onCheckedChange={(pararNoErro) => onChange({ pararNoErro })}
          />
          <Chave
            id="rodada-parar-falha"
            rotulo={c.pararNaFalha}
            dica={c.pararNaFalhaDica}
            checked={config.pararNaFalha}
            onCheckedChange={(pararNaFalha) => onChange({ pararNaFalha })}
          />
          <Chave
            id="rodada-manter"
            rotulo={c.manterVariaveis}
            dica={c.manterVariaveisDica}
            checked={config.manterVariaveis}
            onCheckedChange={(manterVariaveis) => onChange({ manterVariaveis })}
          />
          <Chave
            id="rodada-guardar"
            rotulo={c.guardarRespostas}
            dica={c.guardarRespostasDica}
            checked={config.guardarRespostas}
            onCheckedChange={(guardarRespostas) => onChange({ guardarRespostas })}
          />
        </div>
      </div>

      <ListaDeRequisicoes config={config} onChange={onChange} requisicoes={requisicoes} />
    </div>
  )
}

function Campo({
  id,
  rotulo,
  dica,
  children,
}: {
  id: string
  rotulo: string
  dica?: string
  children: ReactNode
}) {
  return (
    <div className="grid content-start gap-1.5">
      <Label htmlFor={id} className="text-xs">
        {rotulo}
      </Label>
      {children}
      {dica && <p className="text-muted-foreground text-[11px] leading-snug">{dica}</p>}
    </div>
  )
}

function Chave({
  id,
  rotulo,
  dica,
  checked,
  onCheckedChange,
}: {
  id: string
  rotulo: string
  dica: string
  checked: boolean
  onCheckedChange: (ligado: boolean) => void
}) {
  return (
    <div className="flex items-start gap-2.5">
      <Switch
        id={id}
        checked={checked}
        onCheckedChange={onCheckedChange}
        aria-describedby={`${id}-dica`}
        className="mt-0.5"
      />
      <div className="grid gap-0.5">
        <Label htmlFor={id} className="text-xs">
          {rotulo}
        </Label>
        <p id={`${id}-dica`} className="text-muted-foreground text-[11px] leading-snug">
          {dica}
        </p>
      </div>
    </div>
  )
}

/**
 * O arquivo de dados: escolher, ver a prévia, tirar. O arquivo é lido aqui,
 * no navegador, e vai como texto no corpo do pedido — por isso o teto é o do
 * corpo de um pedido, e não o do envio de arquivos.
 */
function ArquivoDeDados({
  config,
  onChange,
}: {
  config: ConfiguracaoDaRodada
  onChange: (patch: Partial<ConfiguracaoDaRodada>) => void
}) {
  const t = useTextos()
  const entrada = useRef<HTMLInputElement>(null)
  const [lendo, setLendo] = useState(false)
  // A função, e não a frase: o problema é escrito no idioma de cada desenho.
  const [problema, setProblema] = useState<((t: Textos) => string) | null>(null)
  const dados = config.dados

  // A prévia traz o erro já escrito, no idioma da hora em que foi feita: por
  // isso o idioma entra na memória, e trocar de idioma a refaz.
  const previa = useMemo(
    () => (dados ? previaDosDados(dados.conteudo, dados.formato, LINHAS_DA_PREVIA, t) : null),
    [dados, t],
  )
  const textoDoProblema = useMemo(() => (problema ? problema(t) : null), [problema, t])

  const escolher = async (arquivo: File) => {
    setLendo(true)
    setProblema(null)
    try {
      const conteudo = await lerArquivoDeDados(arquivo)
      if (!cabeNoEnvio(conteudo)) {
        setProblema(() => (t: Textos) => t.rodada.dados.passaDoLimite(formatarBytes(LIMITE_DO_ENVIO)))
        return
      }
      const formato = formatoDoArquivo(arquivo.name, conteudo)
      const lido = previaDosDados(conteudo, formato, 0)
      if (lido.erro) {
        // A frase sai da leitura; trocar de idioma lê de novo (só então: o
        // texto do problema fica na memória enquanto o idioma não muda).
        setProblema(() => (t: Textos) => previaDosDados(conteudo, formato, 0, t).erro ?? '')
        return
      }
      onChange({
        dados: { nome: arquivo.name, formato, conteudo, linhas: lido.total },
        // Como no Postman: o arquivo diz quantas iterações há. Você ainda pode
        // mudar depois; acima das linhas, a última se repete.
        iteracoes: Math.max(1, lido.total),
      })
    } catch {
      setProblema(() => (t: Textos) => t.comum.erros.naoFoiPossivelLerArquivo)
    } finally {
      setLendo(false)
      // Permite escolher de novo o mesmo arquivo depois de editá-lo.
      if (entrada.current) entrada.current.value = ''
    }
  }

  return (
    <div className="grid gap-1.5">
      <span id="rodada-dados-rotulo" className="text-xs font-medium">
        {t.rodada.dados.rotulo}
      </span>
      <input
        ref={entrada}
        type="file"
        accept=".csv,.json,text/csv,application/json"
        className="hidden"
        aria-labelledby="rodada-dados-rotulo"
        onChange={(e) => {
          const escolhido = e.target.files?.[0]
          if (escolhido) void escolher(escolhido)
        }}
      />
      {dados ? (
        <div className="flex min-w-0 items-center gap-1.5 rounded-md border px-2 py-1 text-xs">
          <FileSpreadsheet className="text-muted-foreground size-3.5 shrink-0" />
          <span className="min-w-0 flex-1 truncate font-mono" title={dados.nome}>
            {dados.nome}
          </span>
          <span className="text-muted-foreground shrink-0 uppercase">{dados.formato}</span>
          <Button
            variant="ghost"
            size="icon-xs"
            aria-label={t.rodada.dados.tirar}
            title={t.rodada.dados.tirar}
            onClick={() => {
              onChange({ dados: null })
              setProblema(null)
            }}
          >
            <X className="size-3.5" />
          </Button>
        </div>
      ) : (
        <Button
          variant="outline"
          size="xs"
          className="justify-start"
          onClick={() => entrada.current?.click()}
          disabled={lendo}
        >
          <FileSpreadsheet /> {lendo ? t.rodada.dados.lendo : t.rodada.dados.escolher}
        </Button>
      )}
      {textoDoProblema && (
        <p role="alert" className="text-destructive text-[11px] leading-snug">
          {textoDoProblema}
        </p>
      )}
      {!dados && !problema && (
        <p className="text-muted-foreground text-[11px] leading-snug">{t.rodada.dados.dica}</p>
      )}
      {previa && <PreviaDosDados previa={previa} />}
    </div>
  )
}

function PreviaDosDados({ previa }: { previa: ReturnType<typeof previaDosDados> }) {
  const t = useTextos()
  if (previa.erro) return <p className="text-destructive text-[11px]">{previa.erro}</p>
  return (
    <div className="flex flex-col gap-1">
      <p className="text-muted-foreground text-[11px]">
        {previa.total > previa.linhas.length
          ? t.rodada.dados.previaParcial(previa.total, previa.colunas.length, previa.linhas.length)
          : t.rodada.dados.previa(previa.total, previa.colunas.length)}
      </p>
      <div className="max-h-40 overflow-auto rounded-md border">
        <table className="w-full font-mono text-[11px]">
          <caption className="sr-only">{t.rodada.dados.previaLegenda}</caption>
          <thead className="bg-muted/40 sticky top-0">
            <tr>
              {previa.colunas.map((c, i) => (
                <th key={i} scope="col" className="px-2 py-1 text-left font-medium whitespace-nowrap">
                  {c}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {previa.linhas.map((linha, i) => (
              <tr key={i} className="border-t">
                {linha.map((celula, j) => (
                  <td
                    key={j}
                    className="text-muted-foreground max-w-40 truncate px-2 py-1 whitespace-nowrap"
                    title={celula}
                  >
                    {celula}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}

/**
 * A lista das requisições na ordem em que vão rodar, com caixa de marcar e os
 * botões de subir e descer. A ordem e as marcas valem só para esta rodada.
 */
function ListaDeRequisicoes({
  config,
  onChange,
  requisicoes,
}: {
  config: ConfiguracaoDaRodada
  onChange: (patch: Partial<ConfiguracaoDaRodada>) => void
  requisicoes: RequisicaoDisponivel[]
}) {
  const t = useTextos()
  const l = t.rodada.lista
  const porId = useMemo(() => new Map(requisicoes.map((r) => [r.id, r])), [requisicoes])
  const fora = useMemo(() => new Set(config.desmarcadas), [config.desmarcadas])
  const marcadas = config.ordem.length - config.ordem.filter((id) => fora.has(id)).length
  const reordenada =
    config.ordem.length === requisicoes.length &&
    config.ordem.some((id, i) => id !== requisicoes[i].id)

  const marcar = (id: string, ligado: boolean) =>
    onChange({
      desmarcadas: ligado ? config.desmarcadas.filter((d) => d !== id) : [...config.desmarcadas, id],
    })

  return (
    <div className="flex min-h-0 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <h3 id="rodada-requisicoes" className="text-sm font-medium">
          {t.comum.termos.requisicoes}
        </h3>
        {config.ordem.length > 0 && (
          <>
            <span className="text-muted-foreground text-xs tabular-nums">
              {l.marcadas(marcadas, config.ordem.length)}
            </span>
            <div className="ml-auto flex items-center gap-1">
              <Button
                variant="ghost"
                size="xs"
                onClick={() => onChange({ desmarcadas: [] })}
                disabled={config.desmarcadas.length === 0}
              >
                {l.marcarTodas}
              </Button>
              <Button
                variant="ghost"
                size="xs"
                onClick={() => onChange({ desmarcadas: config.ordem.slice() })}
                disabled={marcadas === 0}
              >
                {l.desmarcarTodas}
              </Button>
              <Button
                variant="ghost"
                size="xs"
                onClick={() => onChange({ ordem: requisicoes.map((r) => r.id) })}
                disabled={!reordenada}
                title={l.ordemDaColecaoDica}
              >
                <ListRestart /> {l.ordemDaColecao}
              </Button>
            </div>
          </>
        )}
      </div>

      {config.ordem.length === 0 ? (
        <p className="text-muted-foreground rounded-lg border p-6 text-center text-sm">
          {l.vazia}
        </p>
      ) : (
        <ol
          aria-labelledby="rodada-requisicoes"
          className="min-h-0 flex-1 overflow-y-auto rounded-lg border"
        >
          {config.ordem.map((id, i) => {
            const req = porId.get(id)
            if (!req) return null
            const marcada = !fora.has(id)
            const idCaixa = `rodada-req-${i}`
            return (
              <li
                key={id}
                className={cn(
                  'group flex items-center gap-2 border-b px-2.5 py-1 text-xs last:border-b-0',
                  !marcada && 'opacity-55',
                )}
              >
                <input
                  id={idCaixa}
                  type="checkbox"
                  checked={marcada}
                  onChange={(e) => marcar(id, e.target.checked)}
                  className="accent-primary size-3.5 shrink-0 cursor-pointer"
                />
                <span className="text-muted-foreground w-6 shrink-0 text-right font-mono tabular-nums">
                  {i + 1}
                </span>
                <label
                  htmlFor={idCaixa}
                  className="flex min-w-0 flex-1 cursor-pointer items-baseline gap-1.5"
                  title={req.caminho}
                >
                  <MethodBadge method={req.method} className="w-9" />
                  {req.pasta && (
                    <span className="text-muted-foreground min-w-0 shrink truncate">{req.pasta}</span>
                  )}
                  <span className="shrink-0 truncate font-medium">{req.name}</span>
                </label>
                <Button
                  variant="ghost"
                  size="icon-xs"
                  aria-label={l.subir(req.name)}
                  title={l.subir(req.name)}
                  disabled={i === 0}
                  onClick={() => onChange({ ordem: moverNaOrdem(config.ordem, i, -1) })}
                  className={SETA}
                >
                  <ArrowUp className="size-3.5" />
                </Button>
                <Button
                  variant="ghost"
                  size="icon-xs"
                  aria-label={l.descer(req.name)}
                  title={l.descer(req.name)}
                  disabled={i === config.ordem.length - 1}
                  onClick={() => onChange({ ordem: moverNaOrdem(config.ordem, i, 1) })}
                  className={SETA}
                >
                  <ArrowDown className="size-3.5" />
                </Button>
              </li>
            )
          })}
        </ol>
      )}
    </div>
  )
}
