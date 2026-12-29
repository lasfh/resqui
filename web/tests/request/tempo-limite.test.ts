// O servidor lê `timeoutSeconds` como inteiro: enviar fração ("1.5") fazia o
// PUT da bancada falhar com 400 (bloqueando gravação de todas as abas).
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer, type ViteDevServer } from 'vite'
import type { RequestOptions } from '../../src/lib/types.ts'
import { achar, montar } from '../lib/raso.ts'

const WEB = fileURLToPath(new URL('../..', import.meta.url))
const cache = mkdtempSync(join(tmpdir(), 'resqui-tempo-limite-vite-'))
let vite: ViteDevServer
type Componente = (props: Record<string, unknown>) => unknown
let RunOptionsEditor: Componente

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
})

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

const EM_VIGOR = { timeoutSeconds: 30, followRedirects: true, skipTlsVerify: false, cookieJar: false, httpVersion: 'auto' }

/** O que o campo do tempo-limite entrega para cada texto digitado. */
function digitar(textos: string[], allowInherit: boolean): RequestOptions[] {
  const recebidos: RequestOptions[] = []
  const arvore = montar(RunOptionsEditor).desenhar({
    value: {},
    effective: EM_VIGOR,
    onChange: (p: RequestOptions) => recebidos.push(p),
    allowInherit,
  })
  const campo = achar(arvore, (e) => e.props.id === 'run-timeout', 'o campo do tempo-limite')
  for (const valor of textos) (campo.props.onChange as (e: unknown) => void)({ target: { value: valor } })
  return recebidos
}

test('tempo-limite: o campo entrega inteiro, entre 1 e 600', () => {
  assert.deepEqual(digitar(['1.5', '2.4', '45', '0.2', '9999', 'x'], false), [
    { timeoutSeconds: 2 },
    { timeoutSeconds: 2 },
    { timeoutSeconds: 45 },
    { timeoutSeconds: 1 },
    { timeoutSeconds: 600 },
    { timeoutSeconds: 30 },
  ])
})

test('tempo-limite: vazio numa requisição volta a herdar', () => {
  assert.deepEqual(digitar(['', '7.6'], true), [{ timeoutSeconds: undefined }, { timeoutSeconds: 8 }])
})

test('tempo-limite: valores colados ou fora da faixa ficam dentro dela, inteiros', () => {
  // O zero e o que não é número caem no padrão, como sempre foi (o campo não
  // tem como dizer "sem tempo-limite").
  assert.deepEqual(digitar(['1e3', '-5', ' 12 ', '1e400', '-1e400', '600.4', '0', ''], false), [
    { timeoutSeconds: 600 },
    { timeoutSeconds: 1 },
    { timeoutSeconds: 12 },
    { timeoutSeconds: 600 },
    { timeoutSeconds: 1 },
    { timeoutSeconds: 600 },
    { timeoutSeconds: 30 },
    { timeoutSeconds: 30 },
  ])
})
