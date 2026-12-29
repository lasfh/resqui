// Usa react-dom/client sobre um DOM mínimo porque react-dom/server não assina
// trocas de idioma nem testa limpeza na desmontagem (processo isolado por arquivo).
import assert from 'node:assert/strict'
import { test } from 'node:test'

/** Um nó do DOM falso: elemento, texto ou documento. */
class No {
  childNodes: No[] = []
  parentNode: No | null = null
  nodeValue: string | null = null
  attrs = new Map<string, string>()
  style: Record<string, string> = {}
  ownerDocument: No | null
  nodeType: number
  nodeName: string
  constructor(tipo: number, nome: string, dono: No | null) {
    this.nodeType = tipo
    this.nodeName = nome.toUpperCase()
    this.ownerDocument = dono
  }
  get tagName() {
    return this.nodeName
  }
  get firstChild(): No | null {
    return this.childNodes[0] ?? null
  }
  get lastChild(): No | null {
    return this.childNodes.at(-1) ?? null
  }
  get nextSibling(): No | null {
    const pai = this.parentNode
    return pai ? (pai.childNodes[pai.childNodes.indexOf(this) + 1] ?? null) : null
  }
  appendChild(n: No) {
    n.parentNode?.removeChild(n)
    this.childNodes.push(n)
    n.parentNode = this
    return n
  }
  insertBefore(n: No, antes: No | null) {
    if (!antes) return this.appendChild(n)
    n.parentNode?.removeChild(n)
    this.childNodes.splice(this.childNodes.indexOf(antes), 0, n)
    n.parentNode = this
    return n
  }
  removeChild(n: No) {
    this.childNodes.splice(this.childNodes.indexOf(n), 1)
    n.parentNode = null
    return n
  }
  setAttribute(k: string, v: string) {
    this.attrs.set(k, String(v))
  }
  removeAttribute(k: string) {
    this.attrs.delete(k)
  }
  getAttribute(k: string) {
    return this.attrs.get(k) ?? null
  }
  addEventListener() {}
  removeEventListener() {}
  get textContent(): string {
    return this.nodeType === 3 ? (this.nodeValue ?? '') : this.childNodes.map((c) => c.textContent).join('')
  }
  set textContent(v: string) {
    this.childNodes = []
    if (v) this.appendChild(documento.createTextNode(v))
  }
}

const documento = Object.assign(new No(9, '#document', null), {
  activeElement: null,
  createElement: (tag: string) => new No(1, tag, documento),
  createTextNode: (v: string) => Object.assign(new No(3, '#text', documento), { nodeValue: v }),
  documentElement: new No(1, 'html', null),
  querySelector: () => null,
  title: '',
})
Object.assign(globalThis, {
  document: documento,
  // Sem localStorage: a troca vale na sessão mesmo assim.
  window: { HTMLIFrameElement: class {}, location: { search: '' } },
  IS_REACT_ACT_ENVIRONMENT: true,
})

// Os imports vêm depois dos globais: o React DOM os procura ao carregar.
const { act, createElement } = await import('react')
const { createRoot } = await import('react-dom/client')
const i18n = await import('../../src/i18n/index.ts')

test('o componente montado redesenha na troca e, desmontado, deixa de escutar', async () => {
  let desenhos = 0
  function Botao() {
    desenhos++
    const t = i18n.useTextos()
    return createElement('button', { lang: i18n.useIdioma() }, t.comum.acoes.salvar)
  }
  const antes = i18n.quantosEscutam()
  const caixa = documento.createElement('div')
  const raiz = createRoot(caixa as unknown as Element)

  await act(async () => raiz.render(createElement(Botao)))
  assert.equal(caixa.textContent, 'Salvar')
  assert.ok(i18n.quantosEscutam() > antes, 'montado, escuta')

  await act(async () => i18n.definirIdioma('es'))
  assert.equal(caixa.textContent, 'Guardar')
  assert.equal(caixa.firstChild?.getAttribute('lang'), 'es')

  await act(async () => i18n.definirIdioma('en'))
  assert.equal(caixa.textContent, 'Save')
  const desenhosAntesDeDesmontar = desenhos

  // O mesmo idioma de novo não redesenha.
  await act(async () => i18n.definirIdioma('en'))
  assert.equal(desenhos, desenhosAntesDeDesmontar)

  await act(async () => raiz.unmount())
  assert.equal(i18n.quantosEscutam(), antes, 'desmontado, não escuta mais')
  await act(async () => i18n.definirIdioma('pt-BR'))
  assert.equal(desenhos, desenhosAntesDeDesmontar)
})

test('montar e desmontar muitas vezes não acumula assinantes', async () => {
  const antes = i18n.quantosEscutam()
  function Rotulo() {
    return createElement('span', null, i18n.useTextos().comum.acoes.fechar)
  }
  for (let i = 0; i < 20; i++) {
    const raiz = createRoot(documento.createElement('div') as unknown as Element)
    await act(async () => raiz.render(createElement(Rotulo)))
    await act(async () => raiz.unmount())
  }
  assert.equal(i18n.quantosEscutam(), antes)
})
