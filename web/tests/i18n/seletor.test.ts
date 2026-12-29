// Desenha a aba "Geral" e o atalho do rodapé em texto, sem DOM e sem porta: o
// Vite do projeto transforma o TSX e resolve o alias `@`, e o
// react-dom/server devolve o HTML. O idioma é trocado pela cópia do módulo
// i18n que o próprio Vite carregou — a mesma que os componentes leem.
import assert from 'node:assert/strict'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type FunctionComponent } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'
import type * as I18n from '../../src/i18n/index.ts'

const WEB = fileURLToPath(new URL('../../', import.meta.url))
let vite: ViteDevServer
let i18n: typeof I18n
let GeneralSettings: FunctionComponent
let AtalhoDeIdioma: FunctionComponent

before(async () => {
  vite = await createServer({
    root: WEB,
    configFile: 'vite.config.ts',
    configLoader: 'native',
    logLevel: 'silent',
    // O cache do Vite fica fora do repositório: o teste não escreve nada nele.
    cacheDir: join(tmpdir(), 'resqui-testes-vite'),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  i18n = (await vite.ssrLoadModule('/src/i18n/index.ts')) as typeof I18n
  ;({ GeneralSettings } = await vite.ssrLoadModule('/src/components/settings/general-settings.tsx'))
  ;({ AtalhoDeIdioma } = await vite.ssrLoadModule('/src/i18n/seletor.tsx'))
})

after(async () => {
  i18n?.definirIdioma('pt-BR')
  await vite?.close()
})

const desenhar = (c: FunctionComponent) => renderToStaticMarkup(createElement(c))

test('a aba Geral mostra o idioma e o tema em vigor, na língua dele e sem explicação', () => {
  i18n.definirIdioma('pt-BR')
  const pt = desenhar(GeneralSettings)
  assert.match(pt, />Idioma</)
  assert.match(pt, />Tema</)
  // O rótulo basta: a aba não explica o que o idioma alcança.
  assert.doesNotMatch(pt, /mensagens do servidor/)
  assert.match(pt, /Português \(Brasil\)/)

  i18n.definirIdioma('es')
  const es = desenhar(GeneralSettings)
  assert.match(es, />Idioma</)
  assert.match(es, />Tema</)
  assert.doesNotMatch(es, /mensajes del servidor/)
  assert.match(es, /Español/)

  i18n.definirIdioma('en')
  const en = desenhar(GeneralSettings)
  assert.match(en, />Language</)
  assert.match(en, />Theme</)
  assert.match(en, /English/)
})

test('o atalho do rodapé mostra o código do idioma e se anuncia na língua em vigor', () => {
  i18n.definirIdioma('pt-BR')
  const pt = desenhar(AtalhoDeIdioma)
  assert.match(pt, />pt</)
  assert.match(pt, /aria-label="Trocar o idioma"/)
  assert.match(pt, /title="Idioma: Português \(Brasil\)"/)

  i18n.definirIdioma('es')
  const es = desenhar(AtalhoDeIdioma)
  assert.match(es, />es</)
  assert.match(es, /aria-label="Cambiar el idioma"/)
  assert.match(es, /title="Idioma: Español"/)
})

// Pelo Vite, o idioma vem da mesma cópia do i18n que lib/ws.ts lê. (Direto no
// Node ele também carrega: ver tests/nucleo/textos.test.ts.)
test('o WebSocket de controle leva ?lang= sem expor token na URL', async () => {
  const { abrirSocket } = (await vite.ssrLoadModule('/src/lib/ws.ts')) as typeof import('../../src/lib/ws.ts')
  const { limparTokenDeSessao } = (await vite.ssrLoadModule('/src/lib/api.ts')) as typeof import('../../src/lib/api.ts')
  const enderecos: string[] = []
  const globais = globalThis as Record<string, unknown>
  const antes = { window: globais.window, WebSocket: globais.WebSocket }
  globais.window = { location: { href: 'http://127.0.0.1:4000/', search: '?token=abc' } }
  globais.WebSocket = class {
    static OPEN = 1
    readyState = 0
    constructor(url: string) {
      enderecos.push(url)
    }
    close() {}
  }
  const nada = () => {}
  const manipuladores = { onOpen: nada, onMessage: nada, onClosed: nada, onError: nada }
  try {
    limparTokenDeSessao()
    i18n.definirIdioma('es')
    abrirSocket({ request: {} } as never, manipuladores)
    i18n.definirIdioma('pt-BR')
    abrirSocket({ request: {} } as never, manipuladores)
  } finally {
    globais.window = antes.window
    globais.WebSocket = antes.WebSocket
  }
  assert.deepEqual(
    enderecos.map((e) => {
      const url = new URL(e)
      return [url.protocol, url.pathname, url.searchParams.get('token'), url.searchParams.get('lang')]
    }),
    [
      ['ws:', '/api/ws', null, 'es'],
      ['ws:', '/api/ws', null, 'pt-BR'],
    ],
  )
})
