// Textos de fluxos e mocks nos três idiomas, renderizados via Vite e
// react-dom/server usando a mesma instância de i18n carregada pelo Vite.
import assert from 'node:assert/strict'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type FunctionComponent } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'
import { textosDe } from '../../src/i18n/index.ts'
import type * as I18n from '../../src/i18n/index.ts'
import type { FlowRun, FlowStep } from '../../src/lib/types.ts'

test('pt-BR: as frases montadas com parâmetro', () => {
  const t = textosDe('pt-BR').fluxos
  assert.equal(t.relato.passosExecutados(1, 1), '1 de 1 passo executado')
  assert.equal(t.relato.passosExecutados(2, 3), '2 de 3 passos executados')
  assert.equal(t.relato.corpoBinario('512 B'), 'Corpo binário, 512 B.')
  assert.equal(t.lista.passos(1), '1 passo')
  assert.equal(t.lista.passos(0), '0 passos')
  assert.equal(t.ateAqui.resumoFluxoInteiro(1), '1 passo antes · fluxo inteiro')
  assert.equal(t.ateAqui.resumoAteAqui(2), '2 passos antes · para nesta requisição')
  assert.equal(
    t.ateAqui.dicaFluxoInteiro('Login', 1),
    'Executa “Login” inteiro (1 passo antes), com o que está na tela',
  )
  assert.equal(
    t.ateAqui.dicaAteAqui('Pedido', 3),
    'Executa “Pedido” até aqui (3 passos antes), com o que está na tela',
  )
  assert.equal(t.ateAqui.emVariosFluxos(2), 'Escolha entre os 2 fluxos desta requisição')
  assert.equal(t.listaDeMocks.pararDeServir('pedido'), 'Desligar pedido')
  assert.equal(t.listaDeMocks.excluirTitulo('pedido'), 'Excluir o mock “pedido”?')
  assert.equal(t.passos.subir(2), 'Subir o passo 2')
})

test('en e es: singular só no 1, com a frase inteira na língua', () => {
  const en = textosDe('en').fluxos
  const es = textosDe('es').fluxos
  assert.equal(en.relato.passosExecutados(1, 1), '1 of 1 step run')
  assert.equal(en.relato.passosExecutados(0, 2), '0 of 2 steps run')
  assert.equal(es.relato.passosExecutados(1, 1), '1 de 1 paso ejecutado')
  assert.equal(es.relato.passosExecutados(2, 3), '2 de 3 pasos ejecutados')
  assert.equal(en.ateAqui.resumoAteAqui(1), '1 step before · stops at this request')
  assert.equal(es.ateAqui.resumoFluxoInteiro(4), '4 pasos antes · flujo completo')
})

test('as classes de status cobrem os grupos do catálogo, nas três línguas', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    assert.deepEqual(Object.keys(textosDe(idioma).fluxos.mock.classesDeStatus), ['2xx', '3xx', '4xx', '5xx'])
  }
  assert.equal(textosDe('pt-BR').fluxos.mock.classesDeStatus['4xx'], '4xx — erro do cliente')
})

// --- Desenho --------------------------------------------------------------

const WEB = fileURLToPath(new URL('../../', import.meta.url))
let vite: ViteDevServer
let i18n: typeof I18n
let FlowRunPanel: FunctionComponent<{ run: FlowRun }>
let FlowStepsEditor: FunctionComponent<{
  steps: FlowStep[]
  onChange: (steps: FlowStep[]) => void
  requisicoes: { id: string; name: string; method: string; caminho: string; pasta: string }[]
}>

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
  ;({ FlowRunPanel } = await vite.ssrLoadModule('/src/components/flow-run-panel.tsx'))
  ;({ FlowStepsEditor } = await vite.ssrLoadModule('/src/components/flow-steps-editor.tsx'))
})

after(async () => {
  i18n?.definirIdioma('pt-BR')
  await vite?.close()
})

const RELATO: FlowRun = {
  flowId: 'f1',
  name: 'Login e pedido',
  durationMs: 12,
  variables: { token: 'abc', vazia: '' },
  steps: [
    { stepId: 's1', requestId: 'r1', name: 'Entrar' },
    { stepId: 's2', requestId: 'r2', name: 'Criar pedido', skipped: true },
  ],
}

test('o relato do fluxo desenha na língua em vigor', () => {
  i18n.definirIdioma('pt-BR')
  const pt = renderToStaticMarkup(createElement(FlowRunPanel, { run: RELATO }))
  assert.match(pt, /1 de 2 passos executados/)
  assert.match(pt, /Variáveis ao fim do fluxo/)
  assert.match(pt, /não executado/)
  assert.match(pt, /\(vazio\)/)

  i18n.definirIdioma('en')
  const en = renderToStaticMarkup(createElement(FlowRunPanel, { run: RELATO }))
  assert.match(en, /1 of 2 steps run/)
  assert.match(en, /Variables at the end of the flow/)
  assert.match(en, /not run/)
  assert.match(en, /\(empty\)/)

  i18n.definirIdioma('es')
  const es = renderToStaticMarkup(createElement(FlowRunPanel, { run: RELATO }))
  assert.match(es, /1 de 2 pasos ejecutados/)
  assert.match(es, /no ejecutado/)
  assert.match(es, /\(vacío\)/)
})

test('o editor de passos desenha rótulos e dicas na língua em vigor', () => {
  const props = {
    steps: [{ id: 'novo:1', requestId: 'r1', captures: [{ var: 'token', from: 'body' as const, path: '' }] }],
    onChange: () => {},
    requisicoes: [{ id: 'r1', name: 'Entrar', method: 'POST', caminho: 'Auth / Entrar', pasta: 'Auth / ' }],
  }

  i18n.definirIdioma('pt-BR')
  const pt = renderToStaticMarkup(createElement(FlowStepsEditor, props))
  assert.match(pt, /aria-label="Subir o passo 1"/)
  // Um passo no padrão não mostra as opções dele: só o botão que as abre.
  assert.match(pt, /aria-label="Mais opções"[^>]*aria-expanded="false"/)
  assert.doesNotMatch(pt, /Seguir mesmo se falhar/)
  assert.match(pt, /placeholder="ex\.: dados\.token"/)
  assert.match(pt, /Capturar da resposta/)

  i18n.definirIdioma('en')
  // Seguir se falhar está ligado: o passo já nasce com as opções à vista.
  const steps = [{ ...props.steps[0], continueOnError: true }]
  const en = renderToStaticMarkup(createElement(FlowStepsEditor, { ...props, steps }))
  assert.match(en, /aria-label="Move step 1 up"/)
  assert.match(en, /Continue on failure/)
  assert.match(en, />Enabled</)
  assert.match(en, /placeholder="e\.g\., data\.token"/)
  assert.match(en, /Capture from response/)
  assert.doesNotMatch(en, /Seguir mesmo se falhar/)

  i18n.definirIdioma('es')
  const es = renderToStaticMarkup(createElement(FlowStepsEditor, { ...props, requisicoes: [] }))
  assert.match(es, /Esta colección todavía no tiene solicitudes/)
})

test('o passo que foge do padrão mostra as opções, e o status não pede caminho', () => {
  i18n.definirIdioma('pt-BR')
  const desenhar = (passo: Partial<FlowStep>) =>
    renderToStaticMarkup(
      createElement(FlowStepsEditor, {
        steps: [{ id: 's1', requestId: 'r1', captures: [], ...passo }],
        onChange: () => {},
        requisicoes: [{ id: 'r1', name: 'Entrar', method: 'POST', caminho: 'Entrar', pasta: '' }],
      }),
    )
  assert.doesNotMatch(desenhar({}), />Ativo</)
  for (const passo of [{ disabled: true }, { continueOnError: true }, { delayMs: 200 }]) {
    assert.match(desenhar(passo), />Ativo</, JSON.stringify(passo))
  }

  const caminho = /Caminho ou nome a capturar/
  assert.match(desenhar({ captures: [{ var: 'x', from: 'header', path: 'Location' }] }), caminho)
  assert.doesNotMatch(desenhar({ captures: [{ var: 'x', from: 'status', path: 'Location' }] }), caminho)
})

test('o erro do fluxo aparece uma vez: no passo, ou na faixa quando não é de nenhum', () => {
  i18n.definirIdioma('pt-BR')
  const desenhar = (run: Partial<FlowRun>) =>
    renderToStaticMarkup(createElement(FlowRunPanel, { run: { ...RELATO, ...run } }))
  const [entrar, criar] = RELATO.steps

  const noPasso = desenhar({
    error: 'conexão recusada',
    steps: [{ ...entrar, error: 'conexão recusada' }, criar],
  })
  assert.equal((noPasso.match(/Conexão recusada\./g) ?? []).length, 1)
  assert.equal((desenhar({ error: 'o fluxo não tem passos' }).match(/O fluxo não tem passos\./g) ?? []).length, 1)
})
