// O idioma em vigor: começa em pt-BR fora do navegador, troca na hora, avisa
// quem escuta, grava a escolha e leva o idioma ao documento. O navegador é
// simulado por objetos mínimos em globalThis — cada arquivo de teste roda no
// seu próprio processo, então o simulado não vaza para os outros.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import {
  assinarIdioma,
  CHAVE_DO_IDIOMA,
  definirIdioma,
  idiomaAtual,
  iniciarIdioma,
  textos,
  useIdioma,
  useTextos,
  type Idioma,
} from '../../src/i18n/index.ts'
import { fetchApi } from '../../src/lib/api.ts'

class ArmazemFalso {
  dados = new Map<string, string>()
  getItem(k: string) {
    return this.dados.get(k) ?? null
  }
  setItem(k: string, v: string) {
    this.dados.set(k, v)
  }
}

const armazem = new ArmazemFalso()
// `location` porque `fetchApi` procura o token na URL da página.
const simularJanela = (localStorage: unknown) =>
  Object.defineProperty(globalThis, 'window', {
    value: { localStorage, location: { search: '' } },
    configurable: true,
  })
const meta = { conteudo: '', setAttribute: (_: string, v: string) => (meta.conteudo = v) }
const documento = {
  documentElement: { lang: 'pt-BR' },
  title: '',
  querySelector: (seletor: string) => (seletor === 'meta[name="description"]' ? meta : null),
}

// O Node declara `navigator.language` em inglês; sem `iniciarIdioma`, nada
// disso pode valer. Esta verificação vem antes de qualquer simulação.
test('fora do navegador o idioma em vigor é pt-BR, e os textos também', () => {
  assert.equal(idiomaAtual(), 'pt-BR')
  assert.equal(textos().comum.acoes.salvar, 'Salvar')
})

test('iniciarIdioma usa o guardado, senão o navegador, e não grava nada', () => {
  simularJanela(armazem)
  Object.defineProperty(globalThis, 'document', { value: documento, configurable: true })
  Object.defineProperty(globalThis, 'navigator', {
    value: { languages: ['es-MX', 'en-US'], language: 'es-MX' },
    configurable: true,
  })

  assert.equal(iniciarIdioma(), 'es')
  assert.equal(idiomaAtual(), 'es')
  assert.equal(documento.documentElement.lang, 'es')
  assert.equal(documento.title, 'Resqui — cliente de pruebas HTTP')
  assert.equal(armazem.getItem(CHAVE_DO_IDIOMA), null, 'a detecção não é escolha: não se grava')

  armazem.setItem(CHAVE_DO_IDIOMA, 'pt-BR')
  assert.equal(iniciarIdioma(), 'pt-BR')
  assert.equal(documento.documentElement.lang, 'pt-BR')
  assert.equal(documento.title, 'Resqui — cliente de testes HTTP')
  assert.equal(meta.conteudo, 'Cliente para testar APIs HTTP com coleções, pastas, variáveis e ambientes.')
})

test('iniciarIdioma usa navigator.language quando languages vem vazio', () => {
  const guardado = armazem.getItem(CHAVE_DO_IDIOMA)
  armazem.dados.delete(CHAVE_DO_IDIOMA)
  Object.defineProperty(globalThis, 'navigator', { value: { languages: [], language: 'en-GB' }, configurable: true })
  assert.equal(iniciarIdioma(), 'en')
  Object.defineProperty(globalThis, 'navigator', { value: { languages: [], language: '' }, configurable: true })
  assert.equal(iniciarIdioma(), 'pt-BR', 'nada declarado: pt-BR')
  if (guardado !== null) armazem.setItem(CHAVE_DO_IDIOMA, guardado)
  // O navegador volta ao do primeiro teste: os seguintes contam com ele.
  Object.defineProperty(globalThis, 'navigator', {
    value: { languages: ['es-MX', 'en-US'], language: 'es-MX' },
    configurable: true,
  })
  assert.equal(iniciarIdioma(), 'pt-BR')
})

test('definirIdioma avisa quem escuta, grava e leva ao documento', () => {
  const ouvidos: Idioma[] = []
  const parar = assinarIdioma((i) => ouvidos.push(i))

  definirIdioma('en')
  assert.equal(idiomaAtual(), 'en')
  assert.equal(textos().comum.acoes.salvar, 'Save')
  assert.equal(armazem.getItem(CHAVE_DO_IDIOMA), 'en')
  assert.equal(documento.documentElement.lang, 'en')
  assert.equal(documento.title, 'Resqui — HTTP testing client')

  // O mesmo idioma de novo não é troca: ninguém é avisado.
  definirIdioma('en')
  // Valor de fora da lista (de um <select> adulterado, por exemplo) é ignorado.
  definirIdioma('fr' as Idioma)
  assert.equal(idiomaAtual(), 'en')

  definirIdioma('es')
  assert.deepEqual(ouvidos, ['en', 'es'])

  parar()
  definirIdioma('pt-BR')
  assert.deepEqual(ouvidos, ['en', 'es'], 'depois de parar, não ouve mais')
  assert.equal(armazem.getItem(CHAVE_DO_IDIOMA), 'pt-BR')
})

test('definirIdioma troca mesmo sem armazenamento disponível', () => {
  const quebrado = {
    getItem: () => {
      throw new Error('negado')
    },
    setItem: () => {
      throw new Error('negado')
    },
  }
  simularJanela(quebrado)
  definirIdioma('es')
  assert.equal(idiomaAtual(), 'es')
  assert.equal(iniciarIdioma(), 'es', 'sem leitura, vale o navegador')
  simularJanela(armazem)
  definirIdioma('pt-BR')
})

test('useTextos e useIdioma desenham no idioma em vigor', () => {
  function Rotulo() {
    const t = useTextos()
    return createElement('span', { lang: useIdioma() }, t.comum.acoes.salvar)
  }
  definirIdioma('es')
  assert.equal(renderToStaticMarkup(createElement(Rotulo)), '<span lang="es">Guardar</span>')
  definirIdioma('en')
  assert.equal(renderToStaticMarkup(createElement(Rotulo)), '<span lang="en">Save</span>')
  definirIdioma('pt-BR')
  assert.equal(renderToStaticMarkup(createElement(Rotulo)), '<span lang="pt-BR">Salvar</span>')
})

test('todo pedido à API leva Accept-Language com o idioma em vigor', async () => {
  const pedidos: Headers[] = []
  const fetchOriginal = globalThis.fetch
  globalThis.fetch = (async (_: RequestInfo | URL, init?: RequestInit) => {
    pedidos.push(new Headers(init?.headers))
    return new Response(null, { status: 204 })
  }) as typeof fetch
  try {
    definirIdioma('es')
    await fetchApi('/collections')
    definirIdioma('pt-BR')
    await fetchApi('/collections', { method: 'POST', body: '{}' })
    // Quem chama ainda pode pedir outro idioma de propósito.
    await fetchApi('/collections', { headers: { 'Accept-Language': 'en' } })
  } finally {
    globalThis.fetch = fetchOriginal
  }
  assert.deepEqual(
    pedidos.map((h) => h.get('Accept-Language')),
    ['es', 'pt-BR', 'en'],
  )
})
