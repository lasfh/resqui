// Desenha em texto, sem DOM e sem porta, componentes do núcleo nos três
// idiomas: o Vite do projeto transforma o TSX e resolve o alias `@`, e o
// idioma é trocado pela cópia do módulo i18n que o próprio Vite carregou — a
// mesma que os componentes leem.
import assert from 'node:assert/strict'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, afterEach, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type FunctionComponent } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'
import type * as I18n from '../../src/i18n/index.ts'

const WEB = fileURLToPath(new URL('../../', import.meta.url))
let vite: ViteDevServer
let i18n: typeof I18n
let TrustBanner: FunctionComponent<{ nome: string; onTrust: () => void; compacto?: boolean }>
let CopyButton: FunctionComponent<{ text: string; label?: string }>

before(async () => {
  vite = await createServer({
    root: WEB,
    configFile: 'vite.config.ts',
    configLoader: 'native',
    logLevel: 'silent',
    // O cache do Vite fica fora do repositório: o teste não escreve nada nele.
    cacheDir: join(tmpdir(), 'resqui-testes-vite-nucleo'),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  i18n = (await vite.ssrLoadModule('/src/i18n/index.ts')) as typeof I18n
  ;({ TrustBanner } = await vite.ssrLoadModule('/src/components/trust-banner.tsx'))
  ;({ CopyButton } = await vite.ssrLoadModule('/src/components/copy-button.tsx'))
})

afterEach(() => i18n.definirIdioma('pt-BR'))

after(async () => {
  await vite?.close()
})

/** O texto visível, sem as tags. */
function texto(html: string): string {
  return html
    .replace(/<[^>]+>/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
}

test('TrustBanner fala o idioma em vigor', () => {
  const desenhar = (compacto: boolean) =>
    texto(renderToStaticMarkup(createElement(TrustBanner, { nome: 'Da IA', onTrust: () => {}, compacto })))

  assert.equal(
    desenhar(true),
    'Coleção criada por um agente. Os scripts só rodam depois que você confiar nela. Confiar',
  )

  i18n.definirIdioma('en')
  assert.match(desenhar(false), /^Collection created by an agent\. .* after you trust it\. Trust$/)

  i18n.definirIdioma('es')
  assert.match(desenhar(true), /^Colección creada por un agente\. .* confíes en ella\. Confiar$/)
})

test('CopyButton usa o "Copiar" do idioma quando ninguém deu rótulo, e respeita o que foi dado', () => {
  const desenhar = (props: { text: string; label?: string }) =>
    texto(renderToStaticMarkup(createElement(CopyButton, props)))

  assert.equal(desenhar({ text: 'x' }), 'Copiar')
  i18n.definirIdioma('en')
  assert.equal(desenhar({ text: 'x' }), 'Copy')
  assert.equal(desenhar({ text: 'x', label: 'cURL' }), 'cURL')
})
