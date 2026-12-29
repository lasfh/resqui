// O seletor da versão do HTTP nas opções de execução (RunOptionsEditor). A
// lista de versões não é conferida contra o tipo: uma que falte em
// HTTP_VERSIONS some do seletor sem erro de compilação. O menu fechado não é
// desenhado em HTML, e por isso as opções se conferem na árvore de elementos.
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer, type ViteDevServer } from 'vite'
import type { RequestOptions } from '../../src/lib/types.ts'
import { achar, elementos, montar, textoDe } from '../lib/raso.ts'

const WEB = fileURLToPath(new URL('../..', import.meta.url))
const cache = mkdtempSync(join(tmpdir(), 'resqui-versao-http-vite-'))
let vite: ViteDevServer
type Componente = (props: Record<string, unknown>) => unknown
let RunOptionsEditor: Componente
let SelectItem: unknown

before(async () => {
  vite = await createServer({
    root: WEB,
    configFile: 'vite.config.ts',
    configLoader: 'native',
    cacheDir: cache,
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  RunOptionsEditor = (await vite.ssrLoadModule('/src/components/run-options-editor.tsx')).RunOptionsEditor
  SelectItem = (await vite.ssrLoadModule('/src/components/ui/select.tsx')).SelectItem
})

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

const EM_VIGOR = { timeoutSeconds: 30, followRedirects: true, skipTlsVerify: false, cookieJar: false, httpVersion: 'auto' }

/** O editor desenhado com estes valores, e o seletor da versão dentro dele. */
function abrir(value: RequestOptions, onChange: (p: RequestOptions) => void = () => {}) {
  const arvore = montar(RunOptionsEditor).desenhar({ value, effective: EM_VIGOR, onChange, allowInherit: true })
  const seletor = achar(arvore, (e) => typeof e.props.onValueChange === 'function', 'o seletor da versão')
  return { arvore, seletor }
}

test('versão do HTTP: o seletor oferece a automática e as três fixas', () => {
  const itens = elementos(abrir({}).arvore).filter((e) => e.type === SelectItem)
  assert.deepEqual(
    itens.map((e) => [e.props.value, textoDe(e)]),
    [
      ['auto', 'Automática'],
      ['http1.1', 'HTTP/1.1'],
      ['http2', 'HTTP/2'],
      ['http3', 'HTTP/3'],
    ],
  )
})

test('versão do HTTP: escolher HTTP/3 grava http3, e o seletor o mostra', () => {
  const recebidos: RequestOptions[] = []
  const { seletor } = abrir({}, (p) => recebidos.push(p))
  assert.equal(seletor.props.value, 'auto')
  ;(seletor.props.onValueChange as (v: string) => void)('http3')
  assert.deepEqual(recebidos, [{ httpVersion: 'http3' }])
  assert.equal(abrir({ httpVersion: 'http3' }).seletor.props.value, 'http3')
})
