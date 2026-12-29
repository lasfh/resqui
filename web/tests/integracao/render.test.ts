// Desenha em texto, sem DOM e sem porta, as peças centrais que a integração
// mudou: o Vite do projeto transforma o TSX e resolve o alias `@`, e o
// `react-dom/server` devolve o HTML. Cobre o que é função das props — o que
// aparece e com que rótulo —, não clique nem foco.
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { createElement, type FunctionComponent, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'

const WEB = fileURLToPath(new URL('../../', import.meta.url))
let vite: ViteDevServer

before(async () => {
  vite = await createServer({
    root: WEB,
    configFile: 'vite.config.ts',
    configLoader: 'native',
    logLevel: 'silent',
    // O cache do Vite fica fora do repositório: o teste não escreve nada nele.
    cacheDir: join(tmpdir(), 'resqui-testes-vite-integracao'),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
})

after(async () => {
  await vite?.close()
})

async function componente<P>(arquivo: string, nome: string): Promise<FunctionComponent<P>> {
  const modulo = await vite.ssrLoadModule(arquivo)
  return modulo[nome] as FunctionComponent<P>
}

/** O texto visível, sem as tags. */
function texto(html: string): string {
  return html
    .replace(/<[^>]+>/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
}

const resposta = {
  status: 200,
  statusText: '200 OK',
  headers: { 'Content-Type': ['application/json'] },
  body: '{"ok":true}',
  bodyBase64: false,
  size: 11,
  durationMs: 42,
  contentType: 'application/json',
  request: { method: 'GET', url: 'https://api.exemplo.test', headers: {} },
}

test('ResponseView mostra os avisos do transporte, as ações e as abas extras', async () => {
  const ResponseView = await componente<Record<string, unknown>>(
    '/src/components/response-view.tsx',
    'ResponseView',
  )
  const html = renderToStaticMarkup(
    createElement(ResponseView, {
      response: {
        ...resposta,
        warnings: ['a codificação br não foi decodificada: o corpo está como chegou'],
        timings: { dns: 2, connect: 3, firstByte: 30, download: 5 },
      },
      abasExtras: [
        { id: 'tests', rotulo: 'Testes', conteudo: null },
        { id: 'console', rotulo: 'Console', conteudo: null },
      ],
      aba: 'body',
      acoes: createElement('button', { 'aria-label': 'Salvar como exemplo' }) as ReactNode,
    }),
  )
  const visivel = texto(html)
  assert.match(visivel, /a codificação br não foi decodificada/)
  assert.match(visivel, /Testes/)
  assert.match(visivel, /Console/)
  assert.match(html, /aria-label="Salvar como exemplo"/)
  // Com fases medidas, o tempo vira o botão que abre a cascata.
  assert.match(html, /title="Ver as fases do tempo"/)
})

test('ResponseView sem avisos não desenha a faixa de avisos', async () => {
  const ResponseView = await componente<Record<string, unknown>>(
    '/src/components/response-view.tsx',
    'ResponseView',
  )
  const html = renderToStaticMarkup(createElement(ResponseView, { response: resposta }))
  assert.doesNotMatch(html, /role="note"/)
  // Sem fases, o tempo é só o texto de sempre.
  assert.doesNotMatch(html, /Ver as fases do tempo/)
  assert.match(texto(html), /tempo 42/)
})

test('TrustBanner explica o que a coleção do agente não faz e oferece confiar', async () => {
  const TrustBanner = await componente<{ nome: string; onTrust: () => void; compacto?: boolean }>(
    '/src/components/trust-banner.tsx',
    'TrustBanner',
  )
  const completo = texto(
    renderToStaticMarkup(createElement(TrustBanner, { nome: 'Da IA', onTrust: () => {} })),
  )
  assert.match(completo, /criada por um agente/)
  assert.match(completo, /Scripts, mocks com código, serviços e variáveis globais só funcionam depois que você confiar nela\./)
  assert.match(completo, /Confiar/)

  const compacto = texto(
    renderToStaticMarkup(
      createElement(TrustBanner, { nome: 'Da IA', onTrust: () => {}, compacto: true }),
    ),
  )
  assert.match(compacto, /Os scripts só rodam depois que você confiar nela\./)
})
