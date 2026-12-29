import { memo, useMemo } from 'react'
import type { ErroDaLinha, Janela } from '@/components/code-editor-janela'
import { realcarVariaveis, type Token } from '@/lib/highlight'
import type { GrupoDeLinhas, LinhaRealcada } from '@/lib/highlight-linhas'
import { cn } from '@/lib/utils'

/**
 * A métrica do texto, dividida pelas duas camadas do editor. O campo onde se
 * digita e o texto colorido atrás dele só coincidem caractere a caractere se
 * tiverem exatamente a mesma fonte, o mesmo tamanho, a mesma entrelinha e a
 * mesma largura de tabulação.
 */
export const METRICA = 'font-mono text-xs leading-relaxed [tab-size:4]'

/**
 * A entrelinha de `leading-relaxed`, em múltiplos do tamanho da fonte. Só é
 * usada para supor a altura do que não está desenhado enquanto a linha ainda
 * não foi medida; precisa acompanhar a classe de METRICA.
 */
const ENTRELINHA = 1.625

/** Quantas linhas vazias a sonda de medida tem; medir várias dilui o arredondamento. */
export const LINHAS_DA_SONDA = 10

/**
 * O fundo de uma linha com erro. É uma cor opaca, e não o vermelho com
 * transparência, porque a calha também o usa e precisa esconder o texto que
 * passa por baixo dela na rolagem horizontal.
 */
const FUNDO_DE_ERRO = 'bg-[color-mix(in_oklab,var(--destructive)_12%,var(--background))]'

const MARCA_DE_ERRO = 'underline decoration-destructive decoration-wavy underline-offset-2'

/** Um pedaço de token: texto solto quando não tem cor, senão o `<span>` do tema. */
function pedaco(token: Token, key: string | number, texto = token.text, marca = false) {
  if (texto === '') return null
  if (token.type === 'plain' && !marca) return texto
  return (
    <span
      key={key}
      data-token={token.type === 'plain' ? undefined : token.type}
      className={marca ? MARCA_DE_ERRO : undefined}
    >
      {texto}
    </span>
  )
}

/**
 * Desenha os tokens sublinhando a palavra que começa na coluna do erro (a
 * partir de 0). Uma coluna além do fim da linha — o erro de "esperava mais
 * alguma coisa aqui" — ganha uma marca depois do último caractere.
 */
function desenharComMarca(tokens: Token[], coluna: number) {
  const nos: React.ReactNode[] = []
  let base = 0
  let marcou = false
  tokens.forEach((token, i) => {
    const fim = base + token.text.length
    if (marcou || coluna >= fim) {
      nos.push(pedaco(token, i))
    } else {
      const de = coluna - base
      const palavra = /^[\p{L}\p{N}_$]+/u.exec(token.text.slice(de))?.[0]
      // Sem palavra ali, marca-se um caractere — inteiro, mesmo que ele ocupe
      // duas posições do texto.
      const ate = de + (palavra?.length ?? String.fromCodePoint(token.text.codePointAt(de) ?? 32).length)
      nos.push(
        pedaco(token, `${i}a`, token.text.slice(0, de)),
        pedaco(token, `${i}m`, token.text.slice(de, ate), true),
        pedaco(token, `${i}d`, token.text.slice(ate)),
      )
      marcou = true
    }
    base = fim
  })
  if (!marcou) {
    nos.push(
      <span key="fim" className={MARCA_DE_ERRO}>
        {' '}
      </span>,
    )
  }
  return nos
}

interface LinhaProps {
  linha: LinhaRealcada
  /** Os nomes de variável com valor; null onde `{{variável}}` não é marcada. */
  conhecidas: ReadonlySet<string> | null
  /** As variáveis dinâmicas (`$guid`), pintadas com cor própria. */
  dinamicas: ReadonlySet<string> | null
  numerada: boolean
  quebra: boolean
  erro: ErroDaLinha | undefined
}

/**
 * Uma linha da camada de realce.
 *
 * É memoizada, e a comparação é o que segura o custo por tecla: o realçador
 * devolve o mesmo objeto para toda linha que não mudou, então uma tecla
 * redesenha uma linha, e não o arquivo. O número não é propriedade dela — vem
 * de um contador de CSS —, senão inserir uma linha no topo renumeraria, e
 * redesenharia, todas as de baixo.
 */
const Linha = memo(function Linha({
  linha,
  conhecidas,
  dinamicas,
  numerada,
  quebra,
  erro,
}: LinhaProps) {
  // As variáveis são marcadas por cima: `{{nome}}` continua sendo variável
  // dentro de uma string JSON, onde o tokenizador da linguagem não a vê.
  const tokens = useMemo(
    () => (conhecidas ? realcarVariaveis(linha.tokens, conhecidas, dinamicas) : linha.tokens),
    [linha, conhecidas, dinamicas],
  )
  const conteudo = (
    <>
      {erro?.coluna ? desenharComMarca(tokens, erro.coluna - 1) : tokens.map((t, i) => pedaco(t, i))}
      {/* A quebra dá altura à linha vazia e não acrescenta nada às outras. */}
      {'\n'}
    </>
  )

  // O caso de sempre — corpo de requisição, com quebra e sem números — fica
  // com um elemento só por linha.
  if (quebra && !numerada) {
    return <div className={cn('w-[var(--util,auto)] px-3', erro && FUNDO_DE_ERRO)}>{conteudo}</div>
  }

  return (
    <div
      className={cn(
        'relative',
        numerada && 'pl-[var(--calha)] [counter-increment:linha]',
        erro && FUNDO_DE_ERRO,
      )}
    >
      {numerada && (
        <span
          // A calha fica fora do campo de texto, então pode receber o mouse:
          // é onde a mensagem do erro aparece como dica.
          title={erro?.mensagem}
          className={cn(
            'bg-background absolute inset-y-0 left-0 z-10 w-[var(--calha)] pr-2 text-right before:content-[counter(linha)]',
            erro
              ? cn('text-destructive pointer-events-auto font-medium', FUNDO_DE_ERRO)
              : 'text-muted-foreground/70',
          )}
        />
      )}
      <div
        className={cn(
          'px-3',
          // Com quebra, a largura é a do campo de texto, medida. Sem quebra, a
          // rolagem horizontal do campo é repetida aqui por um deslocamento, e
          // só no texto: o número fica onde está.
          quebra ? 'w-[var(--util,auto)]' : '[transform:translateX(var(--tx,0px))]',
        )}
      >
        {conteudo}
      </div>
    </div>
  )
}, mesmaLinha)

function mesmaLinha(a: LinhaProps, b: LinhaProps): boolean {
  return (
    a.linha === b.linha &&
    a.conhecidas === b.conhecidas &&
    a.dinamicas === b.dinamicas &&
    a.numerada === b.numerada &&
    a.quebra === b.quebra &&
    a.erro?.coluna === b.erro?.coluna &&
    a.erro?.mensagem === b.erro?.mensagem
  )
}

/** Os erros que caem num grupo: a posição da linha dentro dele e o erro. */
type ErrosDoGrupo = readonly (readonly [posicao: number, erro: ErroDaLinha])[]

interface GrupoProps {
  linhas: LinhaRealcada[]
  conhecidas: ReadonlySet<string> | null
  dinamicas: ReadonlySet<string> | null
  numerada: boolean
  quebra: boolean
  erros: ErrosDoGrupo | undefined
}

/**
 * Um grupo de linhas vizinhas, numa caixa só. Serve a dois que fazem a mesma
 * economia: o React pula de uma vez todas as linhas de um trecho que não
 * mudou, e o navegador, quando uma linha muda de altura, reposiciona algumas
 * dezenas de caixas em vez de milhares de linhas.
 *
 * O grupo não sabe em que linha do texto começa, de propósito: se soubesse,
 * inserir uma linha no topo mudaria essa propriedade em todos os de baixo.
 */
const Grupo = memo(function Grupo({
  linhas,
  conhecidas,
  dinamicas,
  numerada,
  quebra,
  erros,
}: GrupoProps) {
  return (
    <div>
      {linhas.map((linha, i) => (
        <Linha
          key={linha.id}
          linha={linha}
          conhecidas={conhecidas}
          dinamicas={dinamicas}
          numerada={numerada}
          quebra={quebra}
          erro={erros?.find(([posicao]) => posicao === i)?.[1]}
        />
      ))}
    </div>
  )
}, mesmoGrupo)

function mesmoGrupo(a: GrupoProps, b: GrupoProps): boolean {
  if (
    a.linhas !== b.linhas ||
    a.conhecidas !== b.conhecidas ||
    a.dinamicas !== b.dinamicas ||
    a.numerada !== b.numerada ||
    a.quebra !== b.quebra ||
    a.erros?.length !== b.erros?.length
  ) {
    return false
  }
  return (a.erros ?? []).every(([posicao, erro], i) => {
    const [outraPosicao, outro] = b.erros?.[i] ?? []
    return (
      posicao === outraPosicao && erro.coluna === outro?.coluna && erro.mensagem === outro?.mensagem
    )
  })
}

interface CamadaDeRealceProps {
  linhas: LinhaRealcada[]
  /**
   * As mesmas linhas repartidas em grupos, quando o texto é desenhado inteiro;
   * null quando só a janela é desenhada.
   */
  grupos: GrupoDeLinhas[] | null
  /** As linhas a desenhar; o resto vira espaço em branco da altura certa. */
  janela: Janela
  /** Altura medida de uma linha, em pixels; null antes da primeira medida. */
  alturaDaLinha: number | null
  conhecidas: ReadonlySet<string> | null
  /** As variáveis dinâmicas; só valem onde `conhecidas` não é null. */
  dinamicas: ReadonlySet<string> | null
  numerada: boolean
  quebra: boolean
  /** Erros por número de linha, a partir de 1. */
  erros: ReadonlyMap<number, ErroDaLinha>
  /** O bloco que o editor desloca para acompanhar a rolagem do campo. */
  bloco: React.Ref<HTMLDivElement>
  /** O elemento usado para medir a altura de uma linha. */
  sonda: React.Ref<HTMLDivElement>
}

/**
 * A camada de trás do editor: o texto colorido, a calha dos números e as
 * marcas de erro. Não recebe eventos nem aparece para leitores de tela — quem
 * edita e quem é lido é o campo de texto que fica por cima.
 *
 * Ela não rola: é um recorte, e o editor desloca o bloco de dentro na medida
 * da rolagem do campo. Assim as linhas fora da janela não precisam existir —
 * dois espaçadores guardam o lugar delas.
 */
export const CamadaDeRealce = memo(function CamadaDeRealce({
  linhas,
  grupos,
  janela,
  alturaDaLinha,
  conhecidas,
  dinamicas,
  numerada,
  quebra,
  erros,
  bloco,
  sonda,
}: CamadaDeRealceProps) {
  const altura = (quantas: number) =>
    quantas <= 0 ? 0 : alturaDaLinha ? quantas * alturaDaLinha : `${quantas * ENTRELINHA}em`

  const visiveis: React.ReactNode[] = []
  if (grupos) {
    let inicio = 0
    for (const grupo of grupos) {
      // Quase nunca há erro, e quando há são poucos: só o grupo onde um deles
      // cai recebe alguma coisa, e os outros continuam iguais ao que eram.
      let doGrupo: [number, ErroDaLinha][] | undefined
      for (const [linha, erro] of erros) {
        const posicao = linha - 1 - inicio
        if (posicao >= 0 && posicao < grupo.linhas.length) (doGrupo ??= []).push([posicao, erro])
      }
      visiveis.push(
        <Grupo
          key={grupo.id}
          linhas={grupo.linhas}
          conhecidas={conhecidas}
          dinamicas={dinamicas}
          numerada={numerada}
          quebra={quebra}
          erros={doGrupo}
        />,
      )
      inicio += grupo.linhas.length
    }
  } else {
    for (let i = janela.inicio; i < janela.fim; i++) {
      const linha = linhas[i]
      visiveis.push(
        <Linha
          key={linha.id}
          linha={linha}
          conhecidas={conhecidas}
          dinamicas={dinamicas}
          numerada={numerada}
          quebra={quebra}
          erro={erros.get(i + 1)}
        />,
      )
    }
  }

  return (
    <div
      aria-hidden
      className={cn(
        METRICA,
        'pointer-events-none min-h-0 flex-1 overflow-hidden select-none',
        quebra ? 'break-words whitespace-pre-wrap' : 'whitespace-pre',
      )}
    >
      <div
        ref={bloco}
        // O contador começa no número da linha anterior à primeira desenhada.
        style={{ '--primeira': janela.inicio } as React.CSSProperties}
        className="relative py-3 [counter-reset:linha_var(--primeira)]"
      >
        <div ref={sonda} className="invisible absolute top-0 left-0 whitespace-pre">
          {'\n'.repeat(LINHAS_DA_SONDA)}
        </div>
        <div style={{ height: altura(janela.inicio) }} />
        {visiveis}
        <div style={{ height: altura(linhas.length - janela.fim) }} />
      </div>
    </div>
  )
})
