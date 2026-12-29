import { useEffect, useRef, useState } from 'react'
import { Check, Eye, EyeOff, Lock, Pencil, Plus, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useTextos } from '@/i18n'
import type { VariavelDinamica } from '@/lib/dynamic-vars'
import type { VariavelEmVigor } from '@/lib/types'
import { cn } from '@/lib/utils'
import { VALOR_ESCONDIDO, rotuloDaOrigem, rotuloDinamica, type RotuloDeOrigem } from '@/lib/variables'

/** Variável sendo criada ou tendo o valor alterado dentro do balão. */
export interface EmEdicao {
  name: string
  value: string
  /**
   * A variável é secreta: o campo de edição abre mascarado, e só mostra o
   * valor se a pessoa pedir. O lápis não pode ser o jeito de ler uma senha
   * numa tela compartilhada.
   */
  secret?: boolean
}

export interface PosicaoDoBalao {
  left: number
  top: number
  width: number
}

/**
 * Um item da lista: uma variável em vigor, de algum escopo, ou uma variável
 * dinâmica — que não está em escopo nenhum e só aparece depois de `{{$`.
 */
export type Sugestao =
  | { tipo: 'variavel'; variavel: VariavelEmVigor }
  | { tipo: 'dinamica'; dinamica: VariavelDinamica }


interface VarPopupProps {
  posicao: PosicaoDoBalao
  /** O que casa com o que já foi digitado depois do `{{`, na ordem da lista. */
  sugestoes: Sugestao[]
  /** O que foi digitado depois do `{{`, para filtrar e para oferecer criar. */
  termo: string
  /** Se já existe variável com exatamente esse nome. */
  exata: boolean
  indice: number
  onIndice: (i: number) => void
  onEscolher: (nome: string) => void
  edicao: EmEdicao | null
  onEdicao: (e: EmEdicao | null) => void
  onSalvar: () => void
  /** Onde a variável em edição vai parar, para o balão poder dizer. */
  destino: string
  /** Não há variável nenhuma em vigor, de escopo nenhum. */
  vazio: boolean
  /**
   * Se dá para criar e alterar variáveis daqui. Desligado onde não há onde
   * gravá-las: o balão então só lista, sem lápis nem "Criar".
   */
  editavel?: boolean
  ref?: React.Ref<HTMLDivElement>
}

/** O balão de sugestão. Só desenha: quem decide o que mostrar é o hook. */
export function VarPopup({
  posicao,
  sugestoes,
  termo,
  exata,
  indice,
  onIndice,
  onEscolher,
  edicao,
  onEdicao,
  onSalvar,
  destino,
  vazio,
  editavel = true,
  ref,
}: VarPopupProps) {
  const t = useTextos()
  const lista = useRef<HTMLDivElement>(null)

  // Com as 118 dinâmicas na lista, as setas levam o item ativo para fora da
  // área visível: ela acompanha.
  useEffect(() => {
    lista.current
      ?.querySelector<HTMLElement>('[data-ativa="true"]')
      ?.scrollIntoView({ block: 'nearest' })
  }, [indice, sugestoes.length])

  const primeiraDinamica = sugestoes.findIndex((s) => s.tipo === 'dinamica')
  const criar = termo.trim()

  return (
    <div
      ref={ref}
      style={{ left: posicao.left, top: posicao.top, width: posicao.width }}
      className="bg-popover text-popover-foreground fixed z-50 overflow-hidden rounded-md border shadow-md"
    >
      {edicao ? (
        <Editor
          // A chave zera o "mostrar valor" ao trocar de variável.
          key={edicao.name}
          edicao={edicao}
          onEdicao={onEdicao}
          onSalvar={onSalvar}
          destino={destino}
        />
      ) : (
        <>
          <div ref={lista} className="max-h-56 overflow-y-auto">
            {sugestoes.length === 0 ? (
              <p className="text-muted-foreground px-2 py-3 text-center text-xs">
                {vazio && !criar.startsWith('$') ? t.variaveis.balao.vazio : t.variaveis.balao.nenhumaComEsseNome}
              </p>
            ) : (
              sugestoes.map((s, i) => (
                <div key={s.tipo === 'variavel' ? `v:${s.variavel.name}` : `d:${s.dinamica.name}`}>
                  {i === primeiraDinamica && (
                    <div className="text-muted-foreground bg-muted/50 border-y px-2 py-1 text-[10px] font-medium tracking-wide uppercase">
                      {t.variaveis.balao.cabecalhoDinamicas}
                    </div>
                  )}
                  {s.tipo === 'variavel' ? (
                    <LinhaDeVariavel
                      variavel={s.variavel}
                      ativa={i === indice}
                      onEscolher={() => onEscolher(s.variavel.name)}
                      onEditar={
                        editavel && podeEditar(s.variavel)
                          ? () =>
                              onEdicao({
                                name: s.variavel.name,
                                value: s.variavel.value,
                                ...(s.variavel.secret ? { secret: true } : {}),
                              })
                          : undefined
                      }
                      onEntrar={() => onIndice(i)}
                    />
                  ) : (
                    <LinhaDeDinamica
                      dinamica={s.dinamica}
                      ativa={i === indice}
                      onEscolher={() => onEscolher(s.dinamica.name)}
                      onEntrar={() => onIndice(i)}
                    />
                  )}
                </div>
              ))
            )}
          </div>
          {editavel && criar !== '' && !exata && (
            <button
              type="button"
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => onEdicao({ name: criar, value: '' })}
              className="hover:bg-accent flex w-full items-center gap-1.5 border-t px-2 py-1.5 text-left text-xs"
            >
              <Plus className="size-3" />
              {t.variaveis.balao.criar(<code className="font-mono font-medium">{`{{${criar}}}`}</code>)}
            </button>
          )}
        </>
      )}
    </div>
  )
}

/**
 * Dados da iteração e variáveis locais só existem durante uma execução: não
 * há onde gravá-las daqui, e o lápis prometeria o que não acontece.
 */
function podeEditar(v: VariavelEmVigor): boolean {
  return v.origin !== 'dados' && v.origin !== 'local'
}

function Editor({
  edicao,
  onEdicao,
  onSalvar,
  destino,
}: {
  edicao: EmEdicao
  onEdicao: (e: EmEdicao | null) => void
  onSalvar: () => void
  destino: string
}) {
  const t = useTextos()
  const [mostrar, setMostrar] = useState(false)
  const mascarado = edicao.secret === true && !mostrar
  return (
    <div className="flex flex-col gap-2 p-2">
      <div className="flex items-center gap-1 text-xs">
        {t.variaveis.balao.valorDe(<code className="font-mono font-medium">{`{{${edicao.name}}}`}</code>)}
        {edicao.secret && (
          <span className="text-muted-foreground inline-flex items-center gap-0.5 text-[10px]">
            <Lock className="size-3" /> {t.variaveis.balao.secreta}
          </span>
        )}
      </div>
      <div className="flex items-center gap-1.5">
        <Input
          autoFocus
          type={mascarado ? 'password' : 'text'}
          autoComplete="off"
          aria-label={t.variaveis.balao.rotuloDoValor(edicao.name)}
          value={edicao.value}
          onChange={(e) => onEdicao({ ...edicao, value: e.target.value })}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              onSalvar()
            }
            if (e.key === 'Escape') {
              e.preventDefault()
              onEdicao(null)
            }
          }}
          className="h-7 font-mono text-xs"
        />
        {edicao.secret && (
          <Button
            size="icon-xs"
            variant="ghost"
            onClick={() => setMostrar((m) => !m)}
            aria-label={mostrar ? t.comum.acoes.ocultarValor : t.comum.acoes.mostrarValor}
            aria-pressed={mostrar}
            title={mostrar ? t.comum.acoes.ocultarValor : t.comum.acoes.mostrarValor}
          >
            {mostrar ? <EyeOff /> : <Eye />}
          </Button>
        )}
        <Button size="icon-xs" onClick={onSalvar} aria-label={t.variaveis.balao.salvarVariavel} title={t.variaveis.balao.salvarVariavel}>
          <Check />
        </Button>
        <Button
          size="icon-xs"
          variant="ghost"
          onClick={() => onEdicao(null)}
          aria-label={t.comum.acoes.cancelar}
          title={t.comum.acoes.cancelar}
        >
          <X />
        </Button>
      </div>
      <p className="text-muted-foreground text-[11px]">{destino}</p>
    </div>
  )
}

/** O selo do escopo: sigla com a cor dele, e o nome por extenso na dica. */
export function SeloDeOrigem({ rotulo, className }: { rotulo: RotuloDeOrigem; className?: string }) {
  return (
    <span
      title={rotulo.dica}
      className={cn('shrink-0 rounded px-1 font-mono text-[10px] leading-4', rotulo.cor, className)}
    >
      {rotulo.sigla}
    </span>
  )
}

function LinhaDeVariavel({
  variavel,
  ativa,
  onEscolher,
  onEditar,
  onEntrar,
}: {
  variavel: VariavelEmVigor
  ativa: boolean
  onEscolher: () => void
  /** Ausente, a linha não oferece o lápis. */
  onEditar?: () => void
  onEntrar: () => void
}) {
  const t = useTextos()
  return (
    <div
      onMouseEnter={onEntrar}
      data-ativa={ativa}
      className={cn('group flex items-center gap-1.5 px-2 py-1.5 text-xs', ativa && 'bg-accent')}
    >
      <button
        type="button"
        // preventDefault no mousedown mantém o foco no campo: sem isso o balão
        // fecharia antes de o clique chegar.
        onMouseDown={(e) => e.preventDefault()}
        onClick={onEscolher}
        className="flex min-w-0 flex-1 items-center gap-2 text-left outline-none"
      >
        <span className="shrink-0 font-mono font-medium">{variavel.name}</span>
        <span className="text-muted-foreground truncate font-mono">
          {/* Um segredo não é escrito por extenso numa lista que abre sozinha
              enquanto se digita, com a tela talvez compartilhada. */}
          {variavel.secret ? VALOR_ESCONDIDO : variavel.value || '—'}
        </span>
      </button>
      <SeloDeOrigem rotulo={rotuloDaOrigem(variavel.origin, t)} />
      {onEditar && (
        <Button
          size="icon-xs"
          variant="ghost"
          onMouseDown={(e) => e.preventDefault()}
          onClick={onEditar}
          aria-label={t.variaveis.balao.editar(variavel.name)}
          title={t.variaveis.balao.editar(variavel.name)}
          className="text-muted-foreground shrink-0 opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
        >
          <Pencil className="size-3" />
        </Button>
      )}
    </div>
  )
}

function LinhaDeDinamica({
  dinamica,
  ativa,
  onEscolher,
  onEntrar,
}: {
  dinamica: VariavelDinamica
  ativa: boolean
  onEscolher: () => void
  onEntrar: () => void
}) {
  const t = useTextos()
  return (
    <div
      onMouseEnter={onEntrar}
      data-ativa={ativa}
      className={cn('flex items-start gap-1.5 px-2 py-1.5 text-xs', ativa && 'bg-accent')}
    >
      <button
        type="button"
        onMouseDown={(e) => e.preventDefault()}
        onClick={onEscolher}
        className="flex min-w-0 flex-1 flex-col text-left outline-none"
      >
        <span className="font-mono font-medium">{dinamica.name}</span>
        <span className="text-muted-foreground truncate text-[11px]">
          {dinamica.descricao}
          {dinamica.exemplo && t.variaveis.balao.exemplo(<span className="font-mono">{dinamica.exemplo}</span>)}
        </span>
      </button>
      <SeloDeOrigem rotulo={rotuloDinamica(t)} className="mt-0.5" />
    </div>
  )
}
