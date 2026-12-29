import { useMemo, useState } from 'react'
import { ChevronRight, Eye, EyeOff, Lock, Pencil, Search } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { SeloDeOrigem } from '@/components/var-suggest-popup'
import { useTextos } from '@/i18n'
import { descreverDinamica } from '@/lib/dynamic-vars'
import type { OrigemVariavel } from '@/lib/types'
import { cn } from '@/lib/utils'
import {
  ORIGENS,
  VALOR_ESCONDIDO,
  classificar,
  conjuntoDe,
  previa,
  quadroDeVariaveis,
  rotuloDaOrigem,
  rotuloDinamica,
  variaveisEmVigor,
  type Definicao,
  type EscoposDeVariaveis,
  type LinhaDoQuadro,
} from '@/lib/variables'

interface VariablesOverviewProps {
  /**
   * As listas de cada escopo, como estão guardadas: globais, coleção, ambiente
   * selecionado e, numa rodada, dados e locais. É a mesma entrada de
   * `variaveisEmVigor`, para o painel e a execução contarem igual.
   */
  escopos: EscoposDeVariaveis
  /**
   * Os nomes que a requisição aberta cita (`referenciasDaRequisicao`). Com
   * eles o painel marca as variáveis usadas, aponta as que faltam e pode
   * mostrar só essas. Ausente, mostra tudo sem marca.
   */
  usadas?: readonly string[]
  /** Os nomes das variáveis dinâmicas, para não acusar `{{$guid}}` de faltar. */
  dinamicas?: readonly string[]
  /**
   * Leva a pessoa para onde a variável se edita — a aba de configurações do
   * escopo dela. Ausente, o painel é só leitura.
   */
  onEditar?: (origem: OrigemVariavel, nome: string) => void
  className?: string
}

const SEM_DINAMICAS: readonly string[] = []

/**
 * O painel "Variáveis em vigor": todas as variáveis de todos os escopos, qual
 * definição vence quando o nome se repete e quais ficam encobertas por ela —
 * a resposta para "por que esta requisição foi com este valor?".
 *
 * Só desenha o que recebe. O valor de uma variável secreta sai mascarado,
 * inclusive dentro da prévia de outra que a cite; revelar é por linha e não
 * sobrevive a fechar o painel.
 */
export function VariablesOverview({
  escopos,
  usadas,
  dinamicas = SEM_DINAMICAS,
  onEditar,
  className,
}: VariablesOverviewProps) {
  const t = useTextos()
  const [filtro, setFiltro] = useState('')
  const [soUsadas, setSoUsadas] = useState(Boolean(usadas?.length))
  const [reveladas, setReveladas] = useState<ReadonlySet<string>>(new Set())

  const quadro = useMemo(() => quadroDeVariaveis(escopos), [escopos])
  const emVigor = useMemo(() => variaveisEmVigor(escopos), [escopos])
  const conhecidas = useMemo(() => new Set(quadro.map((l) => l.name)), [quadro])
  const comDinamicas = conjuntoDe(dinamicas)
  const usadasSet = useMemo(() => new Set(usadas ?? []), [usadas])

  const faltando = (usadas ?? []).filter(
    (nome) => classificar(nome, conhecidas, comDinamicas) === 'indefinida',
  )
  const dinamicasUsadas = (usadas ?? []).filter(
    (nome) => classificar(nome, conhecidas, comDinamicas) === 'dinamica',
  )

  const procurado = filtro.trim().toLowerCase()
  const visiveis = quadro.filter(
    (l) =>
      (!soUsadas || !usadas || usadasSet.has(l.name)) &&
      (procurado === '' || l.name.toLowerCase().includes(procurado)),
  )

  const alternarRevelada = (chave: string) =>
    setReveladas((r) => {
      const proxima = new Set(r)
      if (proxima.has(chave)) proxima.delete(chave)
      else proxima.add(chave)
      return proxima
    })

  return (
    <section aria-label={t.variaveis.quadro.titulo} className={cn('flex min-h-0 flex-col gap-3', className)}>
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-40 flex-1 sm:max-w-56">
          <Search className="text-muted-foreground pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2" />
          <Input
            value={filtro}
            onChange={(e) => setFiltro(e.target.value)}
            placeholder={t.variaveis.quadro.filtrar}
            aria-label={t.variaveis.quadro.rotuloDoFiltro}
            className="h-7 pl-7 text-xs"
          />
        </div>
        {usadas && (
          <div className="flex items-center gap-1.5">
            <Switch id="variaveis-so-usadas" checked={soUsadas} onCheckedChange={setSoUsadas} />
            <Label htmlFor="variaveis-so-usadas" className="text-xs font-normal">
              {t.variaveis.quadro.soDestaRequisicao}
            </Label>
          </div>
        )}
        <span className="text-muted-foreground ml-auto text-xs tabular-nums">
          {t.comum.contagens.variaveis(visiveis.length)}
        </span>
      </div>

      <Precedencia escopos={escopos} />

      {faltando.length > 0 && (
        <div className="border-destructive/40 bg-destructive/5 text-destructive rounded-lg border p-2 text-xs">
          {t.variaveis.quadro.semValor(
            faltando.length,
            <span className="font-medium">{t.variaveis.quadro.semValorTitulo}</span>,
            faltando.map((nome, i) => (
              <span key={nome}>
                {i > 0 && ', '}
                <code className="font-mono">{`{{${nome}}}`}</code>
              </span>
            )),
          )}
        </div>
      )}

      {dinamicasUsadas.length > 0 && (
        <div className="flex flex-col gap-1 rounded-lg border p-2 text-xs">
          <div className="flex items-center gap-1.5">
            <SeloDeOrigem rotulo={rotuloDinamica(t)} />
            <span className="text-muted-foreground">{t.variaveis.quadro.dinamicas}</span>
          </div>
          {dinamicasUsadas.map((nome) => {
            const d = descreverDinamica(nome, t)
            return (
              <div key={nome} className="flex min-w-0 gap-2">
                <code className="shrink-0 font-mono font-medium">{`{{${nome}}}`}</code>
                <span className="text-muted-foreground truncate">
                  {d
                    ? d.exemplo
                      ? t.variaveis.quadro.dinamicaComExemplo(d.descricao, d.exemplo)
                      : d.descricao
                    : t.variaveis.quadro.geradaPeloServidor}
                </span>
              </div>
            )
          })}
        </div>
      )}

      <div className="min-h-0 overflow-auto">
        {visiveis.length === 0 ? (
          <p className="text-muted-foreground p-6 text-center text-sm">
            {quadro.length === 0
              ? t.variaveis.quadro.nenhumaDefinida
              : soUsadas && usadas
                ? t.variaveis.quadro.requisicaoNaoUsa
                : t.variaveis.balao.nenhumaComEsseNome}
          </p>
        ) : (
          <div className="overflow-hidden rounded-lg border">
            {visiveis.map((linha) => (
              <Linha
                key={linha.name}
                linha={linha}
                usada={usadasSet.has(linha.name)}
                marcarUsadas={Boolean(usadas)}
                previaDoValor={(valor) => previa(valor, emVigor)}
                reveladas={reveladas}
                onRevelar={alternarRevelada}
                onEditar={onEditar}
              />
            ))}
          </div>
        )}
      </div>
    </section>
  )
}

/**
 * A régua dos escopos: quem vence quem, da esquerda (mais largo) para a direita.
 * Dados e locais só existem numa rodada ou num fluxo: sem a lista deles, não
 * entram na régua.
 */
function Precedencia({ escopos }: { escopos: EscoposDeVariaveis }) {
  const t = useTextos()
  const origens = ORIGENS.filter(
    (origem) => (origem !== 'dados' || escopos.dados) && (origem !== 'local' || escopos.locais),
  )
  return (
    <div className="text-muted-foreground flex flex-wrap items-center gap-1 text-[11px]">
      {origens.map((origem, i) => (
        <span key={origem} className="flex items-center gap-1">
          {i > 0 && <ChevronRight className="size-3" aria-hidden />}
          <SeloDeOrigem rotulo={rotuloDaOrigem(origem, t)} />
          <span>{rotuloDaOrigem(origem, t).nome}</span>
        </span>
      ))}
      <span className="ml-1">{t.variaveis.quadro.escopoMaisADireitaVence}</span>
    </div>
  )
}

/** Escopos em que uma variável se edita fora de uma execução. */
const EDITAVEL: ReadonlySet<OrigemVariavel> = new Set(['global', 'coleção', 'ambiente'])

function Linha({
  linha,
  usada,
  marcarUsadas,
  previaDoValor,
  reveladas,
  onRevelar,
  onEditar,
}: {
  linha: LinhaDoQuadro
  usada: boolean
  marcarUsadas: boolean
  previaDoValor: (valor: string) => string
  reveladas: ReadonlySet<string>
  onRevelar: (chave: string) => void
  onEditar?: (origem: OrigemVariavel, nome: string) => void
}) {
  const t = useTextos()
  const { name, vencedora, encobertas } = linha
  return (
    <div className="border-b px-2 py-1.5 text-xs last:border-b-0">
      <div className="group flex min-w-0 items-center gap-2">
        {marcarUsadas && (
          <span
            className={cn('size-1.5 shrink-0 rounded-full', usada ? 'bg-primary' : 'bg-transparent')}
            title={usada ? t.variaveis.quadro.usadaNestaRequisicao : undefined}
            aria-label={usada ? t.variaveis.quadro.usadaNestaRequisicao : undefined}
          />
        )}
        <code className="shrink-0 font-mono font-medium">{name}</code>
        <Valor
          def={vencedora}
          chave={`${name}:${vencedora.origin}`}
          previaDoValor={previaDoValor}
          reveladas={reveladas}
          onRevelar={onRevelar}
        />
        <SeloDeOrigem rotulo={rotuloDaOrigem(vencedora.origin, t)} className="ml-auto" />
        {onEditar && EDITAVEL.has(vencedora.origin) && (
          <Button
            size="icon-xs"
            variant="ghost"
            onClick={() => onEditar(vencedora.origin, name)}
            aria-label={t.variaveis.quadro.editar(name, rotuloDaOrigem(vencedora.origin, t).nome.toLowerCase())}
            title={t.variaveis.quadro.editarNasConfiguracoes}
            className="text-muted-foreground shrink-0 opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
          >
            <Pencil className="size-3" />
          </Button>
        )}
      </div>
      {encobertas.map((def) => (
        <div
          key={def.origin}
          className="text-muted-foreground mt-1 flex min-w-0 items-center gap-2 pl-3.5"
        >
          <span className="shrink-0 text-[10px]">{t.variaveis.quadro.encoberta}</span>
          <Valor
            def={def}
            chave={`${name}:${def.origin}`}
            riscado
            reveladas={reveladas}
            onRevelar={onRevelar}
          />
          <SeloDeOrigem rotulo={rotuloDaOrigem(def.origin, t)} className="ml-auto opacity-70" />
          {/* O lugar do lápis da linha de cima, para os selos ficarem na mesma coluna. */}
          {onEditar && EDITAVEL.has(vencedora.origin) && <span className="size-7 shrink-0" aria-hidden />}
        </div>
      ))}
    </div>
  )
}

/**
 * O valor de uma definição. O da vencedora vem com a prévia ao lado quando
 * cita outras variáveis; o de uma encoberta sai riscado, porque não é usado.
 */
function Valor({
  def,
  chave,
  riscado = false,
  previaDoValor,
  reveladas,
  onRevelar,
}: {
  def: Definicao
  chave: string
  riscado?: boolean
  previaDoValor?: (valor: string) => string
  reveladas: ReadonlySet<string>
  onRevelar: (chave: string) => void
}) {
  const t = useTextos()
  const revelada = reveladas.has(chave)
  const escondido = def.secret === true && !revelada
  const resolvido = !escondido && previaDoValor ? previaDoValor(def.value) : def.value
  return (
    <span className="flex min-w-0 items-center gap-1">
      <span
        className={cn('truncate font-mono', riscado && 'line-through')}
        title={escondido ? t.variaveis.quadro.valorSecreto : def.description || def.value || undefined}
      >
        {escondido ? (
          VALOR_ESCONDIDO
        ) : def.value === '' ? (
          <em className="not-italic opacity-60">{t.variaveis.dica.vazio}</em>
        ) : (
          def.value
        )}
      </span>
      {!escondido && resolvido !== def.value && (
        <span className="text-muted-foreground truncate font-mono" title={t.variaveis.quadro.valorResolvido}>
          → {resolvido}
        </span>
      )}
      {def.secret && (
        <>
          <Lock className="text-muted-foreground size-3 shrink-0" aria-label={t.variaveis.quadro.secreta} />
          <Button
            size="icon-xs"
            variant="ghost"
            onClick={() => onRevelar(chave)}
            aria-label={revelada ? t.comum.acoes.ocultarValor : t.comum.acoes.mostrarValor}
            aria-pressed={revelada}
            title={revelada ? t.comum.acoes.ocultarValor : t.comum.acoes.mostrarValor}
            className="text-muted-foreground shrink-0"
          >
            {revelada ? <EyeOff className="size-3" /> : <Eye className="size-3" />}
          </Button>
        </>
      )}
    </span>
  )
}
