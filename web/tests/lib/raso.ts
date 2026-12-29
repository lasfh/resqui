// Desenho raso de componentes sem DOM (despachante de hooks em memória).
// Permite acionar manipuladores (`onClick`, etc.) descartados pelo SSR.
// `desenhar` preserva o estado; `efeitos` executa e limpa; `desmontar` limpa tudo.
import * as React from 'react'

type Elemento = React.ReactElement<Record<string, unknown>>

interface Internos {
  H: unknown
}

const internos = (React as unknown as Record<string, Internos>)
  .__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE

function depsMudaram(antes: readonly unknown[] | undefined, agora: readonly unknown[] | undefined): boolean {
  if (!antes || !agora) return true
  return antes.length !== agora.length || antes.some((d, i) => !Object.is(d, agora[i]))
}

export interface Instancia<P> {
  /** Desenha (ou desenha de novo) com estas props; devolve a árvore. */
  desenhar(props: P): unknown
  /** Roda os efeitos pendentes do último desenho, limpando os anteriores. */
  efeitos(): void
  /** Roda as limpezas de todos os efeitos. */
  desmontar(): void
  /** Quantas vezes um setState foi chamado depois do último desenho. */
  readonly mudancas: number
}

/** Como montar. */
export interface OpcoesDaMontagem {
  /**
   * Roda duas vezes cada função passada a um setState, como o StrictMode do
   * React em desenvolvimento, e fica com a segunda: um atualizador que não é
   * puro (conta um contador, lê algo que ele mesmo muda) dá outro resultado.
   */
  estrito?: boolean
}

/**
 * Monta `componente` com os valores de contexto dados (o objeto de contexto →
 * o valor). Contexto não listado vale o padrão dele.
 */
export function montar<P>(
  componente: (props: P) => unknown,
  contextos: ReadonlyMap<unknown, unknown> = new Map(),
  { estrito = false }: OpcoesDaMontagem = {},
): Instancia<P> {
  const slots: unknown[] = []
  let indice = 0
  let desenhando = false
  let sujoNoDesenho = false
  let mudancas = 0
  // Os efeitos esperando `efeitos()`, pelo índice do hook; e os que o desenho
  // em curso agendou, que só valem se ele chegar ao fim (um setState durante
  // o desenho o refaz, e o React descarta o que a passada anterior agendou).
  const pendentes = new Map<number, () => void | (() => void)>()
  let agendados: { i: number; efeito: () => void | (() => void); deps?: readonly unknown[] }[] = []
  const limpezas = new Map<number, () => void>()

  const proximo = <T>(inicial: () => T): { i: number; slot: T } => {
    const i = indice++
    if (!(i in slots)) slots[i] = inicial()
    return { i, slot: slots[i] as T }
  }

  const efeito = (fn: () => void | (() => void), deps?: readonly unknown[]) => {
    const { i, slot } = proximo<{ deps?: readonly unknown[]; novo: boolean }>(() => ({ novo: true }))
    if (slot.novo || depsMudaram(slot.deps, deps)) agendados.push({ i, efeito: fn, deps })
  }

  const contexto = (ctx: unknown) =>
    contextos.has(ctx) ? contextos.get(ctx) : (ctx as { _currentValue?: unknown })._currentValue

  const despachante = {
    readContext: contexto,
    useContext: contexto,
    use: contexto,
    useState<T>(inicial: T | (() => T)) {
      const { i } = proximo<{ valor: T }>(() => ({
        valor: typeof inicial === 'function' ? (inicial as () => T)() : inicial,
      }))
      const caixa = slots[i] as { valor: T; set?: (v: T | ((a: T) => T)) => void }
      caixa.set ??= (v) => {
        if (estrito && typeof v === 'function') (v as (a: T) => T)(caixa.valor)
        const novo = typeof v === 'function' ? (v as (a: T) => T)(caixa.valor) : v
        if (Object.is(novo, caixa.valor)) return
        caixa.valor = novo
        if (desenhando) sujoNoDesenho = true
        else mudancas++
      }
      return [caixa.valor, caixa.set]
    },
    useReducer<S, A>(reducer: (s: S, a: A) => S, inicial: S) {
      const [valor, set] = despachante.useState<S>(inicial)
      return [valor, (a: A) => (set as (f: (s: S) => S) => void)((s) => reducer(s, a))]
    },
    useRef<T>(inicial: T) {
      return proximo(() => ({ current: inicial })).slot
    },
    useMemo<T>(criar: () => T, deps?: readonly unknown[]) {
      const { i, slot } = proximo<{ deps?: readonly unknown[]; valor?: T; feito: boolean }>(() => ({ feito: false }))
      if (!slot.feito || depsMudaram(slot.deps, deps)) slots[i] = { deps, valor: criar(), feito: true }
      return (slots[i] as { valor: T }).valor
    },
    useCallback<T>(fn: T, deps?: readonly unknown[]) {
      return despachante.useMemo(() => fn, deps)
    },
    useEffect: efeito,
    useLayoutEffect: efeito,
    useInsertionEffect: efeito,
    useImperativeHandle() {},
    useDebugValue() {},
    useId() {
      return `:r${proximo(() => indice).slot}:`
    },
    useSyncExternalStore<T>(_assinar: unknown, ler: () => T) {
      return ler()
    },
    useTransition() {
      return [false, (fn: () => void) => fn()]
    },
    useDeferredValue<T>(v: T) {
      return v
    },
  }

  const desenharUmaVez = (props: P) => {
    const antes = internos.H
    internos.H = despachante
    indice = 0
    desenhando = true
    try {
      return componente(props)
    } finally {
      desenhando = false
      internos.H = antes
    }
  }

  return {
    desenhar(props: P) {
      mudancas = 0
      // Um setState durante o desenho (estado ajustado pelas props) redesenha
      // na hora, como o React faz.
      for (let volta = 0; ; volta++) {
        sujoNoDesenho = false
        agendados = []
        const arvore = desenharUmaVez(props)
        if (!sujoNoDesenho) {
          // O desenho chegou ao fim: o que ele agendou vale, e as
          // dependências dele passam a ser as comparadas no próximo.
          for (const { i, efeito: fn, deps } of agendados) {
            slots[i] = { deps, novo: false }
            pendentes.set(i, fn)
          }
          return arvore
        }
        if (volta > 20) throw new Error('setState durante o desenho sem parar')
      }
    },
    efeitos() {
      const agora = [...pendentes].map(([i, efeito]) => ({ i, efeito }))
      pendentes.clear()
      for (const { i, efeito: fn } of agora) {
        limpezas.get(i)?.()
        limpezas.delete(i)
        const limpar = fn()
        if (typeof limpar === 'function') limpezas.set(i, limpar)
      }
    },
    desmontar() {
      for (const limpar of limpezas.values()) limpar()
      limpezas.clear()
    },
    get mudancas() {
      return mudancas
    },
  }
}

// --- procurar na árvore ---

function ehElemento(no: unknown): no is Elemento {
  return React.isValidElement(no)
}

/** Os filhos de um nó, achatados (arrays e fragmentos abertos). */
function filhos(no: unknown): unknown[] {
  if (Array.isArray(no)) return no.flatMap(filhos)
  if (!ehElemento(no)) return [no]
  return [no]
}

/** Todos os elementos da árvore, em profundidade, na ordem em que aparecem. */
export function elementos(arvore: unknown): Elemento[] {
  const saida: Elemento[] = []
  const visitar = (no: unknown) => {
    for (const f of filhos(no)) {
      if (!ehElemento(f)) continue
      saida.push(f)
      visitar(f.props.children)
    }
  }
  visitar(arvore)
  return saida
}

/** O texto que um elemento leva nos filhos (sem desenhar componentes). */
export function textoDe(no: unknown): string {
  if (no === null || no === undefined || typeof no === 'boolean') return ''
  if (typeof no === 'string' || typeof no === 'number') return String(no)
  if (Array.isArray(no)) return no.map(textoDe).join('')
  if (ehElemento(no)) return textoDe(no.props.children)
  return ''
}

/** O primeiro elemento que satisfaz `cond`; falha o teste se não houver. */
export function achar(arvore: unknown, cond: (e: Elemento) => boolean, oQue = 'elemento'): Elemento {
  const achado = elementos(arvore).find(cond)
  if (!achado) throw new Error(`não achei ${oQue}`)
  return achado
}

/** O elemento cujo texto, aparado, é exatamente `rotulo` (o botão "Salvar", e não "Salvar e abrir requisição"). */
export function comTexto(arvore: unknown, rotulo: string): Elemento {
  return achar(arvore, (e) => textoDe(e).trim() === rotulo && typeof e.props.onClick === 'function', `"${rotulo}"`)
}

/** O elemento de um componente pelo nome da função dele (RespostaFixa, ItensDaLista…). */
export function doComponente(arvore: unknown, nome: string): Elemento {
  return achar(arvore, (e) => typeof e.type === 'function' && (e.type as { name?: string }).name === nome, nome)
}
