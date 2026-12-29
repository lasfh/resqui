import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import {
  VarPopup,
  type EmEdicao,
  type PosicaoDoBalao,
  type Sugestao,
} from '@/components/var-suggest-popup'
import { useVariables } from '@/hooks/use-variables'
import { useTextos } from '@/i18n'
import { dinamicasDoServidor } from '@/lib/dynamic-vars'
import { CHAVE_DA_ORIGEM, mapaDeVariaveis, trechoAberto } from '@/lib/variables'

type Campo = HTMLInputElement | HTMLTextAreaElement

/** O nome que a escolha escreve entre as chaves. */
function nomeDaSugestao(s: Sugestao): string {
  return s.tipo === 'variavel' ? s.variavel.name : s.dinamica.name
}

/** Teclas que o balão trata, e que por isso não devem reavaliar o texto. */
const TECLAS_DO_BALAO = new Set(['ArrowDown', 'ArrowUp', 'Enter', 'Tab', 'Escape'])

/**
 * Sugestão e edição de variáveis a partir do campo onde `{{nome}}` é escrito.
 *
 * É um hook, e não um componente que embrulha o campo, porque os campos onde
 * variáveis valem são de tipos diferentes — input de uma linha e textarea com
 * realce por trás —, e embrulhar os dois exigiria duas cópias do mesmo miolo.
 *
 * O que sugerir e onde gravar vêm do contexto de variáveis. Onde ele não
 * oferece gravação, o balão só lista.
 */
export function useVarSuggest({
  value,
  onChange,
  campo,
  enabled = true,
}: {
  value: string
  onChange: (valor: string) => void
  /** O campo que recebe a digitação. Vem de fora para o `ref` ficar com ele. */
  campo: React.RefObject<Campo | null>
  enabled?: boolean
}) {
  const { variables, dinamicas, setVariable, destinoDeNova } = useVariables()
  const t = useTextos()
  const balao = useRef<HTMLDivElement>(null)

  const [aberto, setAberto] = useState(false)
  const [termo, setTermo] = useState('')
  const [inicio, setInicio] = useState(0)
  const [fim, setFim] = useState(0)
  const [indice, setIndice] = useState(0)
  const [posicao, setPosicao] = useState<PosicaoDoBalao | null>(null)
  // Variável sendo criada ou alterada no balão; null enquanto só se navega.
  const [edicao, setEdicao] = useState<EmEdicao | null>(null)

  // A descrição e o exemplo de cada dinâmica vêm da tabela da interface; os
  // nomes, do contexto — que os tem do servidor. A descrição está no idioma em
  // vigor, e por isso a lista é refeita quando ele muda.
  const listaDinamicas = useMemo(() => dinamicasDoServidor(dinamicas, t), [dinamicas, t])

  const procurado = termo.trim().toLowerCase()
  const emVigor = mapaDeVariaveis(variables)
  // As dinâmicas só entram depois de `{{$`: são 118, e no meio das variáveis
  // da pessoa seriam só ruído. Uma variável do usuário com nome de dinâmica já
  // está na lista de cima, e é ela que vale.
  const sugestoes: Sugestao[] = [
    ...variables
      .filter((v) => v.name.toLowerCase().includes(procurado))
      .map<Sugestao>((variavel) => ({ tipo: 'variavel', variavel })),
    ...(procurado.startsWith('$')
      ? listaDinamicas
          .filter((d) => !emVigor.has(d.name) && d.name.toLowerCase().includes(procurado))
          .map<Sugestao>((dinamica) => ({ tipo: 'dinamica', dinamica }))
      : []),
  ]
  const exata = emVigor.has(termo.trim())

  const fechar = useCallback(() => {
    setAberto(false)
    setEdicao(null)
  }, [])

  /**
   * Reavalia se o cursor está dentro de um `{{`, a cada digitação ou clique.
   * Sem memoização de propósito: ela lê `campo.current`, e memoizar leitura de
   * ref é justamente o que o compilador do React não consegue preservar.
   */
  const avaliar = () => {
    if (!enabled) return
    const el = campo.current
    if (!el) return
    const trecho = trechoAberto(el.value, el.selectionStart ?? 0)
    if (!trecho) return fechar()
    setInicio(trecho.inicio)
    setFim(trecho.fim)
    setTermo(trecho.termo)
    // Só volta ao topo quando o filtro muda. Zerar sempre desfaria a navegação
    // pelas setas, já que reavaliar acontece a cada tecla.
    if (trecho.termo !== termo) setIndice(0)
    setAberto(true)
  }

  /**
   * As teclas que o balão consome não mexem no texto, então reavaliar depois
   * delas só faria estrago: desfaria a navegação, e depois do Enter reabriria
   * o balão que a escolha acabou de fechar.
   */
  const onKeyUp = (e: React.KeyboardEvent<Campo>) => {
    if (aberto && TECLAS_DO_BALAO.has(e.key)) return
    avaliar()
  }

  // O balão acompanha o campo: como é renderizado em portal, a posição vem do
  // retângulo do campo, e não do fluxo do documento.
  useLayoutEffect(() => {
    if (!aberto) return
    const medir = () => {
      const el = campo.current
      if (!el) return
      const r = el.getBoundingClientRect()
      const largura = Math.min(360, Math.max(260, r.width))
      setPosicao({
        left: Math.min(r.left, window.innerWidth - largura - 8),
        top: r.bottom + 4,
        width: largura,
      })
    }
    medir()
    // Na captura: o campo costuma estar dentro de um painel com rolagem própria.
    window.addEventListener('scroll', medir, true)
    window.addEventListener('resize', medir)
    return () => {
      window.removeEventListener('scroll', medir, true)
      window.removeEventListener('resize', medir)
    }
  }, [aberto, campo])

  // Clicar fora fecha; dentro do balão ou do campo, não.
  useEffect(() => {
    if (!aberto) return
    const aoClicar = (e: MouseEvent) => {
      const clicado = e.target as Node
      if (balao.current?.contains(clicado) || campo.current?.contains(clicado)) return
      fechar()
    }
    document.addEventListener('mousedown', aoClicar)
    return () => document.removeEventListener('mousedown', aoClicar)
  }, [aberto, campo, fechar])

  /** Troca o trecho sob o cursor pelo nome escolhido, já fechado. */
  const inserir = (nome: string) => {
    const el = campo.current
    if (!el) return
    // `fim` cobre os dois casos: o `}}` que já existia é substituído junto, e
    // onde ele ainda não foi digitado o corte para no próprio cursor.
    onChange(`${value.slice(0, inicio)}{{${nome}}}${value.slice(fim)}`)
    fechar()
    const cursor = inicio + nome.length + 4
    requestAnimationFrame(() => {
      el.focus()
      el.setSelectionRange(cursor, cursor)
    })
  }

  const salvar = () => {
    if (!edicao || !setVariable) return
    const nome = edicao.name
    void setVariable(nome, edicao.value).then((destino) => {
      setEdicao(null)
      // Salvar já deixa a variável escrita no campo: é o que se ia fazer a seguir.
      if (destino) inserir(nome)
    })
  }

  const onKeyDown = (e: React.KeyboardEvent<Campo>) => {
    if (!aberto || edicao) {
      // Escape com o balão fechado é do campo; com ele aberto, fecha o balão.
      if (e.key === 'Escape' && aberto) {
        e.preventDefault()
        fechar()
      }
      return
    }
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      const total = sugestoes.length
      if (total > 0) {
        const passo = e.key === 'ArrowDown' ? 1 : -1
        setIndice((i) => (i + passo + total) % total)
      }
      return
    }
    if (e.key === 'Enter' || e.key === 'Tab') {
      const escolhida = sugestoes[indice]
      if (!escolhida) return
      e.preventDefault()
      inserir(nomeDaSugestao(escolhida))
      return
    }
    if (e.key === 'Escape') {
      e.preventDefault()
      fechar()
    }
  }

  // Onde a gravação vai parar: onde a variável já está ou, sendo nova, o que
  // o contexto oferece.
  const existente = edicao ? emVigor.get(edicao.name) : undefined
  const destino = !edicao
    ? ''
    : existente
      ? t.variaveis.balao.salvaOndeEsta[CHAVE_DA_ORIGEM[existente.origin]]
      : destinoDeNova
        ? t.variaveis.balao.destinoDeNova[CHAVE_DA_ORIGEM[destinoDeNova]]
        : t.variaveis.balao.semDestino

  const popup =
    aberto && posicao
      ? createPortal(
          <VarPopup
            ref={balao}
            posicao={posicao}
            sugestoes={sugestoes}
            termo={termo}
            exata={exata}
            indice={indice}
            onIndice={setIndice}
            onEscolher={inserir}
            edicao={edicao}
            onEdicao={setEdicao}
            onSalvar={salvar}
            destino={destino}
            vazio={variables.length === 0}
            editavel={setVariable !== undefined}
          />,
          document.body,
        )
      : null

  return { onKeyDown, onKeyUp, avaliar, popup, aberto }
}
