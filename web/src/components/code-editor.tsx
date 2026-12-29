import { useId, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import {
  alternarComentario,
  apagarPar,
  aplicarEdicao,
  desindentar,
  digitarPar,
  indentar,
  linhaEColuna,
  participaDePar,
  posicaoNoTexto,
  quebrarLinha,
  type Edicao,
} from '@/components/code-editor-comandos'
import { ListaDeErros } from '@/components/code-editor-erros'
import {
  calcularJanela,
  deveJanelar,
  errosPorLinha,
  larguraDaCalha,
  primeiraLinhaVisivel,
  type CodeEditorError,
} from '@/components/code-editor-janela'
import { CamadaDeRealce, LINHAS_DA_SONDA, METRICA } from '@/components/code-editor-realce'
import { useVarSuggest } from '@/components/var-suggest'
import { useVariables } from '@/hooks/use-variables'
import { useTextos } from '@/i18n'
import type { Language } from '@/lib/highlight'
import { MARCADOR_DE_COMENTARIO } from '@/lib/highlight-generico'
import { criarRealcador, type GrupoDeLinhas, type LinhaRealcada } from '@/lib/highlight-linhas'
import { cn } from '@/lib/utils'
import { conjuntoDe } from '@/lib/variables'

export type { CodeEditorError }

interface CodeEditorProps {
  value: string
  onChange: (value: string) => void
  language: Language
  placeholder?: string
  className?: string
  /** Liga a sugestão de `{{variáveis}}`; só faz sentido onde elas são resolvidas. */
  suggestVars?: boolean
  /** Mostra a calha com o número de cada linha — é onde um erro "na linha 87" é achado. */
  lineNumbers?: boolean
  /**
   * Quebra as linhas na largura do campo (o padrão, como sempre foi). Desligado,
   * cada linha fica inteira e o campo rola para o lado: é como se lê código, e
   * é o que deixa o editor desenhar só o trecho à vista de um arquivo grande.
   */
  wrap?: boolean
  /**
   * Erros a marcar no texto, com linha e coluna contadas a partir de 1. A
   * linha ganha fundo, a coluna um sublinhado, e as mensagens aparecem numa
   * lista embaixo do campo, de onde se pula para o lugar de cada uma.
   */
  errors?: readonly CodeEditorError[]
  /**
   * Fecha sozinho parênteses, colchetes, chaves e aspas. Ligado por padrão em
   * tudo o que não é texto puro, onde uma aspa costuma ser um apóstrofo.
   */
  autoClose?: boolean
  /**
   * Vai para o campo de texto, para um `<Label htmlFor>` apontar para ele. Com
   * `id`, o nome do campo é o desse rótulo, e o padrão abaixo não é usado.
   */
  id?: string
  /**
   * O nome do campo para leitores de tela. Sem ele, sem `id` e sem
   * `aria-labelledby`, vale "Editor de <linguagem>", no idioma em vigor.
   */
  'aria-label'?: string
  'aria-labelledby'?: string
}

/** O marcador de comentário de linha das linguagens que têm um. */
const COMENTARIO: Partial<Record<Language, string>> = {
  javascript: '//',
  graphql: '#',
  ...MARCADOR_DE_COMENTARIO,
}

/** Teclas que, sozinhas, não são uma ação: não desfazem o "Esc e depois Tab". */
const MODIFICADORAS = new Set(['Shift', 'Control', 'Alt', 'Meta', 'AltGraph', 'CapsLock'])

/** O que se mede do campo de texto, na tela, para a camada de realce acompanhá-lo. */
interface Medidas {
  /** Altura de uma linha, em pixels; null antes da primeira medida. */
  alturaDaLinha: number | null
  /** O espaço acima da primeira linha. */
  margem: number
  /** A altura da parte visível do campo. */
  alturaUtil: number
}

const SEM_MEDIDAS: Medidas = { alturaDaLinha: null, margem: 0, alturaUtil: 0 }

/**
 * Diz se uma posição do texto está dentro de uma string ou de um comentário,
 * pelos tokens da linha. É o que impede o fechamento automático de completar
 * uma aspa que era só um apóstrofo no meio de um texto.
 */
function dentroDeTexto(linhas: LinhaRealcada[], valor: string, posicao: number): boolean {
  const { linha, coluna } = linhaEColuna(valor, posicao)
  let base = 0
  for (const token of linhas[linha]?.tokens ?? []) {
    const fim = base + token.text.length
    if (coluna <= fim) {
      // Um comentário de linha não tem fim: o cursor depois dele ainda é ele.
      if (token.type === 'comment') return coluna > base
      const texto = token.type === 'string' || token.type === 'key' || token.type === 'regex'
      return texto && coluna > base && coluna < fim
    }
    base = fim
  }
  return false
}

/** O elemento que desenha a linha `indice` de um texto desenhado inteiro, em grupos. */
function elementoDaLinha(
  bloco: HTMLElement,
  grupos: GrupoDeLinhas[],
  indice: number,
): Element | undefined {
  let resto = indice
  for (let g = 0; g < grupos.length; g++) {
    const tamanho = grupos[g].linhas.length
    // Antes dos grupos, o bloco tem a sonda e o espaçador de cima.
    if (resto < tamanho) return bloco.children[2 + g]?.children[resto]
    resto -= tamanho
  }
  return undefined
}

/** Diz se a tecla produz um caractere, e não um atalho. */
function digitando(e: React.KeyboardEvent): boolean {
  // No Windows o AltGr chega como Ctrl+Alt, e é com ele que vários teclados
  // escrevem chaves e colchetes; no macOS quem faz esse papel é o Option.
  return e.key.length === 1 && !e.metaKey && (!e.ctrlKey || e.getModifierState('AltGraph'))
}

/**
 * Área de edição com realce via camada sincronizada atrás de um `<textarea>`
 * transparente. Mantém seleção, Ctrl+Z e acessibilidade nativos, acrescentando
 * comandos de edição (`code-editor-comandos`), calha de números, marcas de erro
 * e realce incremental (`lib/highlight-linhas`).
 */
export function CodeEditor({
  value,
  onChange,
  language,
  placeholder,
  className,
  suggestVars = false,
  lineNumbers = false,
  wrap = true,
  errors,
  autoClose = language !== 'plain',
  id,
  'aria-label': rotulo,
  'aria-labelledby': rotuladoPor,
}: CodeEditorProps) {
  const t = useTextos()
  const { conhecidas, dinamicas: listaDeDinamicas } = useVariables()
  // Variáveis dinâmicas (`{{$guid}}`) ficam em conjunto próprio para ganhar
  // cor distinta sem serem marcadas como desconhecidas; `conjuntoDe` preserva a
  // identidade enquanto a lista não muda.
  const dinamicas = conjuntoDe(listaDeDinamicas)
  const campo = useRef<HTMLTextAreaElement>(null)
  const bloco = useRef<HTMLDivElement>(null)
  const sonda = useRef<HTMLDivElement>(null)
  // Esc seguido de Tab devolve ao Tab o papel de mudar o foco: sem essa saída,
  // quem navega pelo teclado entraria no editor e não sairia mais.
  const soltarTab = useRef(false)
  const sugestao = useVarSuggest({ value, onChange, campo, enabled: suggestVars })

  const base = useId()
  const idDaAjuda = `${base}-ajuda`
  const idDosErros = `${base}-erros`

  // O realçador guarda a passada anterior, então há um por editor e por
  // linguagem. Chamá-lo no render é seguro: para o mesmo texto ele devolve a
  // mesma lista.
  const realcador = useMemo(() => criarRealcador(language), [language])
  const linhas = useMemo(() => realcador.atualizar(value), [realcador, value])
  const total = linhas.length

  const [medidas, setMedidas] = useState(SEM_MEDIDAS)
  // A primeira linha à vista, de passo em passo; só muda de valor — e só
  // provoca renderização — quando a rolagem atravessa um passo.
  const [primeira, setPrimeira] = useState(0)

  const janelar = deveJanelar(total, wrap)
  // Desenhado inteiro, o texto vai em grupos de linhas, para uma tecla não
  // fazer o React conferir todas elas; por janela, as linhas à vista são poucas.
  const grupos = useMemo(
    () => (janelar ? null : realcador.agrupar(linhas)),
    [janelar, realcador, linhas],
  )
  const janela = useMemo(
    () => calcularJanela(total, janelar, primeira, medidas.alturaUtil, medidas.alturaDaLinha),
    [total, janelar, primeira, medidas.alturaUtil, medidas.alturaDaLinha],
  )
  const marcas = useMemo(() => errosPorLinha(errors, total), [errors, total])
  const erros = errors ?? []

  // Tudo o que o realce precisa saber do campo e não está no texto: a largura
  // que sobra depois da barra de rolagem, a altura de uma linha, a altura à
  // vista. Vem de um observador de tamanho, que também avisa quando a fonte
  // carrega, o zoom muda ou a barra de rolagem aparece.
  useLayoutEffect(() => {
    const area = campo.current
    const camada = bloco.current
    const medida = sonda.current
    if (!area || !camada || !medida) return
    const medir = () => {
      // Com quebra de linha, as duas camadas só quebram no mesmo ponto se
      // tiverem a mesma largura útil — e a do campo encolhe quando a barra de
      // rolagem aparece. Vai direto para o estilo, sem passar pelo React, para
      // valer no mesmo quadro em que o campo mudou.
      if (wrap) camada.style.setProperty('--util', `${area.clientWidth}px`)
      else camada.style.removeProperty('--util')

      const alturaDaLinha = medida.getBoundingClientRect().height / LINHAS_DA_SONDA || null
      const margem = Number.parseFloat(getComputedStyle(area).paddingTop) || 0
      const alturaUtil = area.clientHeight
      setMedidas((atual) =>
        atual.alturaDaLinha === alturaDaLinha &&
        atual.margem === margem &&
        atual.alturaUtil === alturaUtil
          ? atual
          : { alturaDaLinha, margem, alturaUtil },
      )
    }
    const observador = new ResizeObserver(medir)
    observador.observe(area)
    observador.observe(medida)
    return () => observador.disconnect()
  }, [wrap])

  /**
   * Leva a rolagem do campo para a camada de realce. O deslocamento vertical
   * vai no bloco inteiro; o horizontal, numa variável que só o texto das
   * linhas lê, para a calha dos números ficar parada.
   */
  const acompanharRolagem = (e: React.UIEvent<HTMLTextAreaElement>) => {
    const area = e.currentTarget
    const camada = bloco.current
    if (camada) {
      camada.style.transform = `translateY(${-area.scrollTop}px)`
      camada.style.setProperty('--tx', `${-area.scrollLeft}px`)
    }
    if (!janelar || !medidas.alturaDaLinha) return
    const linha = primeiraLinhaVisivel(area.scrollTop, medidas.margem, medidas.alturaDaLinha)
    // Síncrono: as linhas que entraram na janela precisam estar desenhadas no
    // mesmo quadro em que a rolagem as mostra, ou piscariam em branco.
    if (linha !== primeira) flushSync(() => setPrimeira(linha))
  }

  /** Põe o cursor no lugar de um erro e rola o campo até ele. */
  const irPara = (erro: CodeEditorError) => {
    const area = campo.current
    if (!area) return
    const posicao = posicaoNoTexto(area.value, erro.line, erro.column)
    area.focus()
    area.setSelectionRange(posicao, posicao)

    // Mudar a seleção por código não rola o campo. Com todas as linhas
    // desenhadas, a posição é a do elemento da linha — que vale mesmo com
    // quebra automática; por janela, toda linha tem a mesma altura.
    const indice = Math.min(Math.max(1, erro.line), total) - 1
    const camada = bloco.current
    const linha = camada && grupos ? elementoDaLinha(camada, grupos, indice) : undefined
    let topo: number | null = null
    if (camada && linha) {
      // A distância entre os dois é a posição da linha dentro do bloco: a
      // rolagem desloca um e outro por igual.
      topo = linha.getBoundingClientRect().top - camada.getBoundingClientRect().top
    } else if (medidas.alturaDaLinha) {
      topo = medidas.margem + indice * medidas.alturaDaLinha
    }
    if (topo !== null) area.scrollTop = Math.max(0, topo - area.clientHeight / 3)
  }

  const aoTeclar = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    // A sugestão vem antes: com o balão aberto, Tab e Enter escolhem a
    // variável em vez de editar o texto.
    sugestao.onKeyDown(e)
    // Durante a composição (acentos, teclados de ideogramas) as teclas são do
    // método de entrada, e não do editor. O código 229 cobre o Safari, que
    // entrega o Enter que confirma a composição já com `isComposing` falso:
    // sem ele esse Enter viraria uma quebra de linha com recuo.
    if (e.defaultPrevented || e.nativeEvent.isComposing || e.keyCode === 229) return

    if (e.key === 'Escape') {
      soltarTab.current = true
      return
    }
    const soltar = soltarTab.current
    if (!MODIFICADORAS.has(e.key)) soltarTab.current = false

    const area = e.currentTarget
    const { selectionStart: inicio, selectionEnd: fim, value: texto } = area
    const atalho = e.ctrlKey || e.metaKey
    const marcador = COMENTARIO[language]
    let edicao: Edicao | null = null

    if (e.key === 'Tab' && !atalho && !e.altKey) {
      if (soltar) return
      // Tab é do editor mesmo quando não há o que mudar: Shift+Tab numa linha
      // sem recuo não deve jogar o foco para fora.
      e.preventDefault()
      edicao = e.shiftKey ? desindentar(texto, inicio, fim) : indentar(texto, inicio, fim)
    } else if (e.key === 'Enter' && !atalho && !e.altKey) {
      edicao = quebrarLinha(texto, inicio, fim)
      // Sem recuo a manter, o Enter do navegador já faz o que é preciso.
      if (edicao.texto === '\n') return
    } else if (e.key === '/' && atalho && !e.altKey && marcador) {
      e.preventDefault()
      edicao = alternarComentario(texto, inicio, fim, marcador)
    } else if (autoClose && digitando(e) && participaDePar(e.key)) {
      edicao = digitarPar(texto, inicio, fim, e.key, dentroDeTexto(linhas, texto, inicio))
    } else if (autoClose && e.key === 'Backspace' && !atalho && !e.altKey && !e.shiftKey) {
      edicao = apagarPar(texto, inicio, fim)
    }

    if (!edicao) return
    e.preventDefault()
    aplicarEdicao(area, edicao)
  }

  return (
    <div
      style={{ '--calha': lineNumbers ? larguraDaCalha(total) : '0px' } as React.CSSProperties}
      className={cn(
        'bg-background focus-within:border-ring focus-within:ring-ring/40 relative flex flex-col overflow-hidden rounded-md border shadow-xs transition-[color,box-shadow] focus-within:ring-[3px]',
        className,
      )}
    >
      <div
        className="relative flex min-h-0 flex-1 flex-col"
        onMouseDown={(e) => {
          // Um clique na calha é um clique no editor: o foco vai para o campo
          // sem tirar o cursor de onde estava.
          if (e.target === campo.current) return
          e.preventDefault()
          campo.current?.focus()
        }}
      >
        <CamadaDeRealce
          linhas={linhas}
          grupos={grupos}
          janela={janela}
          alturaDaLinha={medidas.alturaDaLinha}
          conhecidas={suggestVars ? conhecidas : null}
          dinamicas={suggestVars ? dinamicas : null}
          numerada={lineNumbers}
          quebra={wrap}
          erros={marcas}
          bloco={bloco}
          sonda={sonda}
        />

        <textarea
          ref={campo}
          id={id}
          value={value}
          onChange={(e) => {
            onChange(e.target.value)
            sugestao.avaliar()
          }}
          onClick={sugestao.avaliar}
          onKeyUp={sugestao.onKeyUp}
          onKeyDown={aoTeclar}
          onScroll={acompanharRolagem}
          placeholder={placeholder}
          // `wrap` é o atributo que o HTML sempre teve para isso; a classe
          // repete a decisão para as duas camadas ficarem com a mesma regra.
          wrap={wrap ? undefined : 'off'}
          spellCheck={false}
          autoCapitalize="off"
          autoComplete="off"
          autoCorrect="off"
          // O nome padrão só entra quando ninguém deu outro: um `aria-label`
          // vence o `<label for>`, e com `id` há um rótulo visível apontando
          // para cá, que é o nome que a pessoa lê na tela.
          aria-label={
            rotulo ?? (rotuladoPor || id ? undefined : t.editor.nomeDoCampo[language])
          }
          aria-labelledby={rotuladoPor}
          aria-describedby={erros.length > 0 ? `${idDaAjuda} ${idDosErros}` : idDaAjuda}
          aria-invalid={erros.length > 0 || undefined}
          className={cn(
            METRICA,
            'caret-foreground absolute inset-y-0 left-[var(--calha)] m-0 h-full w-[calc(100%-var(--calha))] resize-none overflow-auto border-0 bg-transparent p-3 text-transparent outline-none',
            'placeholder:text-muted-foreground selection:bg-primary/25',
            wrap ? 'break-words whitespace-pre-wrap' : 'whitespace-pre',
          )}
        />
      </div>

      <span id={idDaAjuda} className="sr-only">
        {t.editor.ajudaDoTeclado}
      </span>
      <ListaDeErros id={idDosErros} erros={erros} onIr={irPara} />
      {sugestao.popup}
    </div>
  )
}
