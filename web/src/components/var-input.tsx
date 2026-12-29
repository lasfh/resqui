import { useLayoutEffect, useMemo, useRef, useState } from 'react'
import { useVarSuggest } from '@/components/var-suggest'
import { Input } from '@/components/ui/input'
import { useVariables } from '@/hooks/use-variables'
import { descreverDinamica } from '@/lib/dynamic-vars'
import { cn } from '@/lib/utils'
import {
  REALCE_DINAMICA,
  classificar,
  conjuntoDe,
  dicaDaReferencia,
  segmentar,
  type Trecho,
} from '@/lib/variables'

type InputProps = React.ComponentProps<typeof Input>

/**
 * Input de uma linha com sugestão e realce de `{{variáveis}}` (camada atrás de
 * um input transparente com a mesma métrica). Variáveis secretas nunca exibem
 * o valor no tooltip. Sem provider de variáveis, funciona sem sugestões.
 */
export function VarInput({
  value,
  onChange,
  onKeyDown,
  onMouseMove,
  onMouseLeave,
  onCopy,
  onCut,
  title,
  suggest = true,
  className,
  ...props
}: Omit<InputProps, 'value' | 'onChange'> & {
  value: string
  onChange: (valor: string) => void
  /** Desligue onde `{{var}}` não é resolvido, para não prometer o que não há. */
  suggest?: boolean
}) {
  const { variables, conhecidas, dinamicas } = useVariables()
  const campo = useRef<HTMLInputElement>(null)
  const realce = useRef<HTMLDivElement>(null)
  const sugestao = useVarSuggest({ value, onChange, campo, enabled: suggest })
  const [dica, setDica] = useState<string | null>(null)

  // Sem `{{` não há o que marcar — e é o caso da maioria dos campos.
  const trechos = useMemo(
    () => (suggest && value.includes('{{') ? segmentar(value) : null),
    [suggest, value],
  )
  const comDinamicas = conjuntoDe(dinamicas)

  // Num campo de senha com `{{`, o realce precisa mostrar as referências — é o
  // que a pessoa confere — e esconder o resto. A máscara do navegador não serve:
  // ela troca cada caractere, nome de variável inclusive, por um ponto de
  // largura própria, e o realce por trás deixaria de casar com o cursor. Então
  // o campo passa a texto transparente, e quem mascara é a camada de realce.
  // Sem `{{` fica a máscara nativa, como sempre foi.
  const pedeMascara = props.type === 'password'
  const mascaraNoRealce = pedeMascara && trechos !== null

  const avaliarDica = (e: React.MouseEvent<HTMLInputElement>) => {
    const camada = realce.current
    if (!camada || !trechos) return setDica(null)
    for (const el of camada.querySelectorAll<HTMLElement>('[data-var]')) {
      const r = el.getBoundingClientRect()
      if (e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom) {
        const nome = trechos[Number(el.dataset.var)]?.nome
        if (nome === undefined) break
        return setDica(dicaDaReferencia(nome, variables, comDinamicas, descreverDinamica))
      }
    }
    setDica(null)
  }

  return (
    // A estrutura é sempre esta, com ou sem realce: trocá-la conforme o texto
    // faria o React remontar o input ao surgir o primeiro `{{`, e com ele iria
    // embora o foco no meio da digitação. O className também vem para cá porque
    // é ele que carrega o tamanho e o lugar do campo no layout de fora.
    <div className={cn('relative min-w-0', className)}>
      {trechos ? (
        <div
          ref={realce}
          aria-hidden
          className={cn(
            'pointer-events-none absolute inset-0 flex items-center overflow-hidden',
            'rounded-md border border-transparent px-3 py-1 text-sm whitespace-pre',
            className,
          )}
        >
          <span className="min-w-0">
            {trechos.map((trecho, i) => (
              <TrechoRealcado
                key={i}
                indice={i}
                trecho={trecho}
                estado={
                  trecho.nome === undefined
                    ? null
                    : classificar(trecho.nome, conhecidas, comDinamicas)
                }
                mascarar={mascaraNoRealce}
              />
            ))}
          </span>
        </div>
      ) : null}

      <Input
        {...props}
        // Trocar o `type` não remonta o input: o foco e o cursor ficam onde
        // estavam quando o primeiro `{{` aparece no meio de uma senha.
        type={mascaraNoRealce ? 'text' : props.type}
        autoComplete={mascaraNoRealce ? 'off' : props.autoComplete}
        spellCheck={mascaraNoRealce ? false : props.spellCheck}
        ref={campo}
        title={dica ?? title}
        className={cn(className, trechos && 'bg-transparent text-transparent caret-foreground')}
        value={value}
        onChange={(e) => {
          onChange(e.target.value)
          // Depois do onChange: a avaliação lê o valor já novo do campo.
          sugestao.avaliar()
        }}
        onClick={sugestao.avaliar}
        onKeyUp={sugestao.onKeyUp}
        onScroll={(e) => {
          const camada = realce.current
          if (camada) camada.scrollLeft = e.currentTarget.scrollLeft
        }}
        onKeyDown={(e) => {
          sugestao.onKeyDown(e)
          // O balão consome as setas e o Enter; o resto segue para o campo.
          if (!e.defaultPrevented) onKeyDown?.(e)
        }}
        onMouseMove={(e) => {
          avaliarDica(e)
          onMouseMove?.(e)
        }}
        onMouseLeave={(e) => {
          setDica(null)
          onMouseLeave?.(e)
        }}
        // Um campo de senha não deixa copiar o que guarda; o de texto que faz
        // as vezes dele também não.
        onCopy={(e) => {
          if (mascaraNoRealce) e.preventDefault()
          onCopy?.(e)
        }}
        onCut={(e) => {
          if (mascaraNoRealce) e.preventDefault()
          onCut?.(e)
        }}
      />
      {sugestao.popup}
    </div>
  )
}

/** Um pedaço do realce: texto solto (talvez mascarado) ou um `{{marcador}}`. */
function TrechoRealcado({
  trecho,
  indice,
  estado,
  mascarar,
}: {
  trecho: Trecho
  indice: number
  estado: ReturnType<typeof classificar> | null
  mascarar: boolean
}) {
  if (estado === null) {
    return mascarar ? <Mascara texto={trecho.texto} /> : trecho.texto
  }
  if (estado === 'dinamica') {
    return (
      <span data-var={indice} className={REALCE_DINAMICA}>
        {trecho.texto}
      </span>
    )
  }
  return (
    <span data-var={indice} data-token={estado === 'definida' ? 'variable' : 'variable-desconhecida'}>
      {trecho.texto}
    </span>
  )
}

/**
 * Pontos no lugar de um trecho de senha, ocupando a mesma largura que o texto
 * ocuparia no campo — senão as referências depois dele sairiam do lugar em
 * relação ao cursor. A largura é medida na fonte da própria camada (a mesma do
 * campo, ou o realce inteiro estaria desalinhado), e não copiada de um texto
 * escondido: assim a senha não vai parar no documento uma segunda vez.
 *
 * Antes da medida — e onde não há canvas — vale um `ch` por caractere, que é
 * a largura exata numa fonte monoespaçada, a de quase todo campo com variável.
 */
function Mascara({ texto }: { texto: string }) {
  const caixa = useRef<HTMLSpanElement>(null)
  const caracteres = [...texto].length
  useLayoutEffect(() => {
    const el = caixa.current
    if (!el) return
    const estilo = getComputedStyle(el)
    const fonte =
      estilo.font || `${estilo.fontStyle} ${estilo.fontWeight} ${estilo.fontSize} ${estilo.fontFamily}`
    const largura = medirTexto(texto, fonte)
    // Direto no elemento, e não por estado: é medida de layout, e um estado
    // aqui desenharia o campo duas vezes a cada tecla.
    if (largura !== null) el.style.width = `${largura}px`
  }, [texto])
  return (
    <span
      ref={caixa}
      className="inline-block overflow-hidden align-bottom"
      style={{ width: `${caracteres}ch` }}
    >
      {'•'.repeat(caracteres)}
    </span>
  )
}

let contexto2d: CanvasRenderingContext2D | null | undefined

/** Largura, em pixels, de `texto` desenhado na fonte dada; null sem canvas. */
function medirTexto(texto: string, fonte: string): number | null {
  if (contexto2d === undefined) contexto2d = document.createElement('canvas').getContext('2d')
  if (!contexto2d) return null
  contexto2d.font = fonte
  return contexto2d.measureText(texto).width
}
