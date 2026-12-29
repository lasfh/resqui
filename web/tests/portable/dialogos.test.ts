// Os diálogos de importar e exportar, no desenho raso (tests/lib/raso.ts), e os
// avisos de conversão, desenhados em texto.
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, afterEach, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type ComponentType } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'
import type * as I18n from '../../src/i18n/index.ts'
import { achar, comTexto, doComponente, elementos, montar, textoDe } from '../lib/raso.ts'

type Componente = (props: Record<string, unknown>) => unknown

/** Responde cada pedido: o caminho (sem o `/api`) e o corpo → a resposta. */
let responder: (caminho: string, corpo: string) => Response = () => new Response('{}', { status: 404 })
globalThis.fetch = (async (url: string, init?: RequestInit) =>
  responder(String(url).replace(/^.*\/api/, ''), String(init?.body ?? ''))) as typeof fetch

const json = (corpo: unknown, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(corpo), { headers: { 'content-type': 'application/json', ...headers } })

// O download: `salvarArquivo` cria um <a> e clica nele.
const baixados: string[] = []
const documentoDeAntes = Object.getOwnPropertyDescriptor(globalThis, 'document')

const cache = mkdtempSync(join(tmpdir(), 'resqui-portable-vite-'))
let vite: ViteDevServer
let i18n: typeof I18n
let ExportDialog: Componente
let ImportDialog: Componente
let ImportWarnings: ComponentType<Record<string, unknown>>

before(async () => {
  vite = await createServer({
    root: fileURLToPath(new URL('../..', import.meta.url)),
    configFile: 'vite.config.ts',
    configLoader: 'native',
    cacheDir: cache,
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  i18n = (await vite.ssrLoadModule('/src/i18n/index.ts')) as typeof I18n
  ;({ ExportDialog } = await vite.ssrLoadModule('/src/components/export-dialog.tsx'))
  ;({ ImportDialog } = await vite.ssrLoadModule('/src/components/import-dialog.tsx'))
  ;({ ImportWarnings } = await vite.ssrLoadModule('/src/components/import-warnings.tsx'))
})

beforeEach(() => {
  baixados.length = 0
  i18n.definirIdioma('pt-BR')
  Object.defineProperty(globalThis, 'document', {
    configurable: true,
    value: {
      // Trocar de idioma escreve o `lang` da página.
      documentElement: {},
      querySelector: () => null,
      createElement: () => {
        const a = { href: '', download: '', click: () => void baixados.push(a.download) }
        return a
      },
    },
  })
})

afterEach(() => {
  if (documentoDeAntes) Object.defineProperty(globalThis, 'document', documentoDeAntes)
  else Reflect.deleteProperty(globalThis, 'document')
  i18n.definirIdioma('pt-BR')
})

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

const t = () => i18n.textosDe(i18n.idiomaAtual())
const esvaziar = () => new Promise((r) => setTimeout(r, 20))
const clicar = (tela: unknown, rotulo: string) => (comTexto(tela, rotulo).props.onClick as () => void)()
const botoes = (tela: unknown) =>
  elementos(doComponente(tela, 'DialogFooter'))
    .filter((e) => typeof e.props.onClick === 'function')
    .map((e) => textoDe(e).trim())

/** Monta o formulário que o diálogo desenha quando está aberto. */
function formulario(dialogo: Componente, nome: string, props: Record<string, unknown>) {
  const form = doComponente(dialogo({ open: true, onOpenChange: () => {}, ...props }), nome)
  const f = montar(form.type as unknown as Componente)
  return () => f.desenhar(form.props)
}

// --- exportar ---

const exportarColecao = (environments: { id: string; name: string }[], onOpenChange = () => {}) =>
  formulario(ExportDialog, 'ExportForm', {
    onOpenChange,
    alvo: { tipo: 'colecao', id: 'c1', nome: 'Loja', environments },
  })

/** Escolhe o cartão do formato, que é um botão com o nome dele no começo. */
const escolherFormato = (tela: unknown, nome: string) =>
  (
    achar(tela, (e) => 'aria-pressed' in e.props && textoDe(e).startsWith(nome), nome).props.onClick as () => void
  )()

test('exportar para o Postman: a linha dos ambientes só existe com a lista deles', () => {
  const p = t().transferencia.exportacao.perdas
  const sem = exportarColecao([])
  escolherFormato(sem(), 'Postman')
  assert.ok(textoDe(sem()).includes(p.mocks))
  assert.ok(!textoDe(sem()).includes(p.ambientesDestino))

  const com = exportarColecao([{ id: 'a1', name: 'Local' }])
  escolherFormato(com(), 'Postman')
  assert.ok(textoDe(com()).includes(p.ambientesDestino))
  assert.ok(textoDe(com()).includes(t().transferencia.exportacao.ambientesDaColecao))
})

const COM_AVISO = { 'X-Resqui-Warnings': JSON.stringify([{ code: 'export.mocks', message: 'os mocks ficaram de fora' }]) }

test('exportar com avisos: a tela passa a ser a deles, e o texto claro fica enquanto há ambiente a baixar', async () => {
  responder = () => json({}, COM_AVISO)
  const ex = t().transferencia.exportacao
  let fechou = 0
  const tela = exportarColecao([{ id: 'a1', name: 'Local' }], () => void fechou++)
  escolherFormato(tela(), 'Postman')
  clicar(achar(tela(), (e) => typeof e.type === 'function' && e.type.name === 'DialogFooter'), t().comum.acoes.exportar)
  await esvaziar()

  assert.equal(baixados.length, 1)
  assert.equal(fechou, 0, 'com avisos, o diálogo fica aberto para eles serem lidos')
  assert.ok(textoDe(tela()).includes(ex.salvoComAvisos))
  assert.ok(!textoDe(tela()).includes(ex.oQueMuda))
  assert.deepEqual(botoes(tela()), [t().comum.acoes.fechar])
  assert.ok(textoDe(tela()).includes(ex.textoClaro))

  // Baixar um ambiente não desfaz a tela dos avisos.
  const local = achar(tela(), (e) => e.props['aria-label'] === ex.exportarAmbiente('Local'), 'o ambiente')
  ;(local.props.onClick as () => void)()
  await esvaziar()
  assert.equal(baixados.length, 2)
  assert.ok(textoDe(tela()).includes(ex.salvoComAvisos))
})

test('exportar com avisos e sem ambientes: nada mais a baixar, nenhum aviso de texto claro', async () => {
  responder = () => json({}, COM_AVISO)
  const tela = exportarColecao([])
  escolherFormato(tela(), 'Postman')
  clicar(tela(), t().comum.acoes.exportar)
  await esvaziar()
  assert.ok(textoDe(tela()).includes(t().transferencia.exportacao.salvoComAvisos))
  assert.ok(!textoDe(tela()).includes(t().transferencia.exportacao.textoClaro))
})

test('exportar sem avisos fecha o diálogo', async () => {
  responder = () => json({})
  let fechou = 0
  const tela = exportarColecao([], () => void fechou++)
  clicar(tela(), t().comum.acoes.exportar)
  await esvaziar()
  assert.equal(fechou, 1)
})

// --- importar ---

const importar = () =>
  formulario(ImportDialog, 'ImportForm', {
    collections: [{ id: 'c1', name: 'Loja' }],
    collectionId: 'c1',
    onImported: () => {},
    onDraft: () => {},
  })

/** Cola um texto e o adiciona à lista. */
async function colar(tela: () => unknown, texto: string) {
  const campo = achar(tela(), (e) => e.props.id === 'importar-texto', 'o campo de texto')
  ;(campo.props.onChange as (e: unknown) => void)({ target: { value: texto } })
  clicar(tela(), t().transferencia.importacao.reconhecer)
  await esvaziar()
}

/** As linhas da lista, desenhadas em texto. */
const linhas = (tela: unknown) =>
  elementos(tela)
    .filter((e) => typeof e.type === 'function' && e.type.name === 'Linha')
    .map((e) => renderToStaticMarkup(createElement(e.type as ComponentType, e.props)))

test('importar: com um item recusado, o fim da importação só oferece Fechar; outro item traz o Importar de volta', async () => {
  responder = (caminho, corpo) => {
    if (caminho.startsWith('/collections/import')) {
      return json({ collection: { id: 'c2', name: 'Correios' }, folders: 0, requests: 1 })
    }
    return json(corpo.includes('ruim') ? { kind: 'unknown' } : { kind: 'openapi', name: 'Correios' })
  }
  const acoes = t().comum.acoes
  const tela = importar()
  await colar(tela, 'ruim')
  await colar(tela, 'bom')
  assert.deepEqual(botoes(tela()), [acoes.cancelar, acoes.importar])

  clicar(doComponente(tela(), 'DialogFooter'), acoes.importar)
  await esvaziar()
  assert.deepEqual(botoes(tela()), [acoes.fechar])

  await colar(tela, 'outro')
  assert.deepEqual(botoes(tela()), [acoes.fechar, acoes.importar])
})

test('importar: o nome que o arquivo traz sai com as aspas da língua', async () => {
  responder = () => json({ kind: 'openapi', name: 'Correios' })
  const tela = importar()
  await colar(tela, 'openapi: 3.0.0')
  assert.match(linhas(tela())[0], /OpenAPI \/ Swagger · “Correios”/)
  i18n.definirIdioma('es')
  assert.match(linhas(tela())[0], /OpenAPI \/ Swagger · «Correios»/)
})

// --- avisos ---

const avisos = (...lista: { code: string; message: string }[]) =>
  renderToStaticMarkup(createElement(ImportWarnings, { porArquivo: [{ arquivo: 'loja.json', avisos: lista }] }))

test('avisos: um assunto só vira uma lista direta, sem cabeçalho nem código', () => {
  const html = avisos(
    { code: 'export.mocks', message: 'os mocks ficaram de fora' },
    { code: 'export.flows', message: 'os fluxos ficaram de fora' },
  )
  assert.match(html, /2 avisos para conferir/)
  assert.match(html, /os mocks ficaram de fora/)
  assert.match(html, /os fluxos ficaram de fora/)
  assert.doesNotMatch(html, /aria-expanded|export\.mocks|export\.flows/)
})

test('avisos: códigos do mesmo assunto ficam num grupo só, e grupo grande nasce recolhido', () => {
  const html = avisos(
    { code: 'export.mocks', message: 'os mocks ficaram de fora' },
    { code: 'export.flows', message: 'os fluxos ficaram de fora' },
    ...[1, 2, 3, 4].map((n) => ({ code: 'script.dropped', message: `script ${n} de fora` })),
  )
  assert.equal((html.match(/>Exportação</g) ?? []).length, 1)
  assert.deepEqual(
    [...html.matchAll(/aria-expanded="(\w+)"/g)].map((m) => m[1]),
    ['true', 'false'],
  )
  assert.doesNotMatch(html, /script 1 de fora/)
})
