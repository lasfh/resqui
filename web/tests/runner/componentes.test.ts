// Os componentes da rodada desenhados em texto, sem navegador: o Vite do
// projeto transforma o TSX e resolve o `@/`, e o `react-dom/server` desenha.
// Não há porta nem DOM — cobre o que é função das propriedades (números,
// rótulos, filtros), não clique nem foco.
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type ComponentType } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'
import {
  ESTADO_INICIAL,
  configuracaoInicial,
  reduzirRodada,
  type AcaoDaRodada,
  type EstadoDaRodada,
} from '../../src/lib/runner-state.ts'
import type { RunSummary, RunnerRequestEvent } from '../../src/lib/runner-types.ts'
import type * as I18n from '../../src/i18n/index.ts'
import { achar, montar } from '../lib/raso.ts'

const WEB = fileURLToPath(new URL('../..', import.meta.url))

// O cache do Vite vai para uma pasta temporária, e não para node_modules: o
// teste não deixa nada para trás no projeto.
const cache = mkdtempSync(join(tmpdir(), 'resqui-runner-vite-'))
let vite: ViteDevServer
// O `ssrLoadModule` não tem tipos: cada componente é desenhado com as
// propriedades que o teste monta, e o tsc confere os módulos pela aplicação.
let modulos: Record<string, ComponentType<Record<string, unknown>>>
// O módulo de idiomas na cópia que o Vite carregou: é nela que os componentes leem.
let i18n: typeof I18n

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
  const resultados = await vite.ssrLoadModule('/src/components/runner-results.tsx')
  const resumo = await vite.ssrLoadModule('/src/components/runner-summary.tsx')
  const configuracao = await vite.ssrLoadModule('/src/components/runner-config.tsx')
  i18n = (await vite.ssrLoadModule('/src/i18n/index.ts')) as typeof I18n
  modulos = {
    RunnerConfig: configuracao.RunnerConfig,
    RunnerResults: resultados.RunnerResults,
    RunnerProgress: resultados.RunnerProgress,
    RunnerSummary: resumo.RunnerSummary,
  }
})

after(async () => {
  i18n?.definirIdioma('pt-BR')
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

function desenhar(nome: string, props: Record<string, unknown>): string {
  return renderToStaticMarkup(createElement(modulos[nome], props))
}

function requisicao(i: number, campos: Partial<RunnerRequestEvent> = {}): AcaoDaRodada {
  return {
    tipo: 'evento',
    evento: {
      type: 'request',
      iteration: Math.floor(i / 10),
      position: i % 10,
      item: { id: `r${i}`, name: `Requisição ${i}`, method: 'GET', path: i % 2 ? [] : ['Pedidos', 'Novos'] },
      response: { status: 200, statusText: 'OK', durationMs: 12, size: 100, method: 'GET', url: 'https://api.exemplo.test/' },
      tests: [{ name: 'ok', passed: i % 3 !== 0 }],
      console: [],
      ...campos,
    },
  }
}

function rodada(n: number): EstadoDaRodada {
  const acoes: AcaoDaRodada[] = [
    { tipo: 'iniciar', em: 0 },
    {
      tipo: 'evento',
      evento: { type: 'start', collection: { id: 'c', name: 'Loja' }, iterations: Math.ceil(n / 10), plan: [] },
    },
  ]
  for (let i = 0; i < n; i++) acoes.push(requisicao(i))
  return acoes.reduce(reduzirRodada, ESTADO_INICIAL)
}

test('RunnerResults desenha só uma página de mil resultados, agrupada por iteração', () => {
  const html = desenhar('RunnerResults', { estado: rodada(1000) })
  // Seguindo o fim: a última página, com as cem últimas linhas.
  assert.match(html, /Página 10 de 10/)
  assert.equal((html.match(/aria-expanded/g) ?? []).length, 100)
  assert.match(html, /Requisição 999/)
  assert.doesNotMatch(html, /Requisição 899</)
  assert.match(html, /Iteração 100/)
  // As pastas da requisição, como o servidor as manda; na raiz, só o nome.
  assert.match(html, /Pedidos \/ Novos \/<\/span><span[^>]*>Requisição 998</)
  assert.doesNotMatch(html, /\/<\/span><span[^>]*>Requisição 999</)
  // Contadores do filtro: todas e com falha (i % 3 === 0 reprova).
  assert.match(html, /Todas <span[^>]*>1000</)
  assert.match(html, /Com falha <span[^>]*>334</)
})

test('RunnerResults sem resultados diz o que está acontecendo', () => {
  const rodando = reduzirRodada(ESTADO_INICIAL, { tipo: 'iniciar', em: 0 })
  assert.match(desenhar('RunnerResults', { estado: rodando }), /Esperando a primeira resposta/)
  const parada = reduzirRodada(rodando, { tipo: 'parar', em: 1 })
  assert.match(desenhar('RunnerResults', { estado: parada }), /Nenhuma requisição foi executada/)
})

test('o detalhe de uma linha: sem resposta guardada diz por quê; falha no envio não fala de resposta', () => {
  const abrir = (campos: Partial<RunnerRequestEvent>) => {
    const estado = reduzirRodada(ESTADO_INICIAL, requisicao(1, campos))
    const arvore = montar(modulos.RunnerResults as (p: Record<string, unknown>) => unknown).desenhar({ estado })
    const linha = achar(arvore, (e) => 'resultado' in e.props, 'a linha')
    return renderToStaticMarkup(createElement(linha.type as ComponentType<Record<string, unknown>>, { ...linha.props, aberta: true }))
  }
  const semGuardar = abrir({})
  assert.match(semGuardar, />Resposta</)
  assert.match(semGuardar, /Resposta não guardada/)
  assert.match(abrir({ skipped: true }), /A requisição não foi enviada/)

  const resposta = { status: 0, statusText: '', durationMs: 1, size: 0, method: 'GET', url: 'http://x.test/' }
  const falhou = abrir({ response: { ...resposta, error: 'conexão recusada' } })
  assert.match(falhou, /conexão recusada/)
  assert.doesNotMatch(falhou, />Resposta<|Resposta não guardada/)
})

test('RunnerProgress mostra o avanço e a requisição que está saindo', () => {
  const estado = [
    { tipo: 'iniciar', em: 0 },
    {
      tipo: 'evento',
      evento: {
        type: 'start',
        collection: { id: 'c', name: 'Loja' },
        iterations: 2,
        plan: [
          { id: 'a', name: 'Entrar', method: 'POST', path: [] },
          { id: 'b', name: 'Sair', method: 'GET', path: [] },
        ],
      },
    },
    requisicao(0),
    {
      tipo: 'evento',
      evento: { type: 'progress', iteration: 0, position: 1, item: { id: 'b', name: 'Sair', method: 'GET', path: [] } },
    },
  ].reduce(reduzirRodada as (e: EstadoDaRodada, a: unknown) => EstadoDaRodada, ESTADO_INICIAL)
  const html = desenhar('RunnerProgress', { estado })
  assert.match(html, /aria-valuenow="1"/)
  assert.match(html, /aria-valuemax="4"/)
  assert.match(html, /1 de 4 requisições/)
  assert.match(html, /iteração 1 de 2/)
  assert.match(html, /Enviando.*Sair/)
  // O placar só existe depois do primeiro teste.
  assert.match(html, /Testes reprovados/)
  const semTestes = desenhar('RunnerProgress', {
    estado: [requisicao(0, { tests: [] })].reduce(reduzirRodada, ESTADO_INICIAL),
  })
  assert.doesNotMatch(semTestes, /Testes reprovados/)
})

test('RunnerSummary mostra a tabela do Newman, os tempos e as falhas', () => {
  const resumo: RunSummary = {
    iterations: { total: 2, failed: 1 },
    requests: { total: 6, failed: 1 },
    prerequestScripts: { total: 6, failed: 0 },
    testScripts: { total: 6, failed: 1 },
    assertions: { total: 10, failed: 2, skipped: 1 },
    durationMs: 1234,
    responseAverageMs: 50,
    responseMinMs: 10,
    responseMaxMs: 90,
    responseSdMs: 20,
    bytesReceived: 2048,
    failures: [
      { iteration: 0, item: { id: 'a', name: 'Entrar' }, source: 'assertion', test: 'status 200', message: 'esperava 200, veio 500' },
      { iteration: 1, item: { id: 'b', name: 'Sair' }, source: 'request', message: 'conexão recusada' },
    ],
  }
  const html = desenhar('RunnerSummary', { resumo, onExportar: () => {}, onRodarDeNovo: () => {} })
  assert.match(html, /Iterações/)
  assert.match(html, /Scripts de pré-requisição/)
  assert.match(html, /\(1 pulada\)/)
  assert.doesNotMatch(html, /1 puladas/)
  assert.match(html, /1,23 s/)
  assert.match(html, /2 KB/)
  assert.match(html, /mín\.: 10 ms, máx\.: 90 ms, d\.p\.: 20 ms/)
  assert.match(html, /Falhas <span[^>]*>\(2\)/)
  assert.match(html, /esperava 200, veio 500/)
  assert.match(html, /iteração 2/)
  assert.match(html, /Exportar resultado/)
  assert.match(html, /Executar de novo/)
  assert.doesNotMatch(html, /Resumo parcial/)

  const parcial = desenhar('RunnerSummary', { resumo: { ...resumo, failures: [] }, parcial: true })
  assert.match(parcial, /Resumo parcial/)
  assert.match(parcial, /Nenhuma falha/)
  assert.doesNotMatch(parcial, /Exportar/)
  // Na rodada inteira, a faixa do diálogo já diz que não houve falha.
  assert.doesNotMatch(desenhar('RunnerSummary', { resumo: { ...resumo, failures: [] } }), /Nenhuma falha/)
})

test('RunnerSummary não afirma o que ainda não sabe: verde, duração e tempos', () => {
  const zero = { total: 0, failed: 0 }
  const resumo: RunSummary = {
    iterations: { total: 1, failed: 0 },
    requests: { total: 1, failed: 1 },
    prerequestScripts: zero,
    testScripts: zero,
    assertions: { ...zero, skipped: 0 },
    durationMs: 0,
    responseAverageMs: 0,
    responseMinMs: 0,
    responseMaxMs: 0,
    responseSdMs: 0,
    bytesReceived: 0,
    failures: [],
  }
  const html = desenhar('RunnerSummary', { resumo, rodando: true })
  assert.match(html, /text-muted-foreground">Scripts de pré-requisição/)
  assert.match(html, /text-status-ok">Iterações/)
  assert.doesNotMatch(html, /Duração total/)
  assert.doesNotMatch(html, /Tempo médio de resposta/)
  assert.match(desenhar('RunnerSummary', { resumo }), /Duração total/)
})

test('RunnerConfig lista as requisições na ordem escolhida, com as marcas e a prévia dos dados', () => {
  const requisicoes = [
    { id: 'a', name: 'Entrar', method: 'POST', pasta: '', caminho: 'Entrar' },
    { id: 'b', name: 'Listar', method: 'GET', pasta: 'Pedidos/', caminho: 'Pedidos/Listar' },
    { id: 'c', name: 'Sair', method: 'DELETE', pasta: '', caminho: 'Sair' },
  ]
  const config = {
    ...configuracaoInicial(['a', 'b', 'c'], null, null),
    ordem: ['c', 'a', 'b'],
    desmarcadas: ['a'],
    dados: { nome: 'usuarios.csv', formato: 'csv', conteudo: 'nome,senha\nAna,1\nBia,2\n', linhas: 2 },
    iteracoes: 2,
  }
  const html = desenhar('RunnerConfig', {
    config,
    onChange: () => {},
    onEscopo: () => {},
    requisicoes,
    pastas: [],
    ambientes: [],
    nomeDaColecao: 'Loja',
  })
  assert.match(html, /2 de 3 selecionadas/)
  // A ordem da lista é a escolhida, e não a da coleção.
  assert.ok(html.indexOf('Sair') < html.indexOf('Entrar') && html.indexOf('Entrar') < html.indexOf('Listar'))
  // As caixas da lista (os interruptores do Radix também desenham uma caixa escondida).
  const caixas = html.match(/<input id="rodada-req-\d+"[^>]*>/g) ?? []
  assert.equal(caixas.length, 3)
  assert.deepEqual(
    caixas.map((c) => c.includes('checked=""')),
    [true, false, true],
  )
  assert.match(html, /usuarios\.csv/)
  assert.match(html, /2 linhas, 2 variáveis/)
  assert.match(html, /<th[^>]*>senha<\/th>/)
  assert.match(html, /Parar no primeiro erro/)
  assert.match(html, /Salvar variáveis alteradas/)

  // Só avisa que a última linha se repete quando há mais iterações do que linhas.
  assert.match(html, /Repetições da lista toda/)
  assert.doesNotMatch(html, /se repete/)
  const vazias = { onChange: () => {}, onEscopo: () => {}, pastas: [], ambientes: [], nomeDaColecao: 'Loja' }
  const alem = desenhar('RunnerConfig', { ...vazias, config: { ...config, iteracoes: 3 }, requisicoes })
  assert.match(alem, /A última linha do arquivo se repete/)
  // Um CSV só com o cabeçalho tem zero linhas: não há última para repetir.
  const soCabecalho = desenhar('RunnerConfig', {
    ...vazias,
    config: {
      ...config,
      dados: { nome: 'vazio.csv', formato: 'csv', conteudo: 'nome,senha\n', linhas: 0 },
      iteracoes: 1,
    },
    requisicoes,
  })
  assert.match(soCabecalho, /0 linhas, 2 variáveis/)
  assert.match(soCabecalho, /Repetições da lista toda/)
  assert.doesNotMatch(soCabecalho, /se repete/)

  // Sem requisições não há o que contar nem selecionar.
  const semNada = desenhar('RunnerConfig', {
    ...vazias,
    config: configuracaoInicial([], null, null),
    requisicoes: [],
  })
  assert.match(semNada, /Não há requisições para executar/)
  assert.doesNotMatch(semNada, /Selecionar todas|0 de 0/)
})

test('os componentes da rodada desenham no idioma em vigor, com os números da língua', () => {
  const resumo: RunSummary = {
    iterations: { total: 2, failed: 0 },
    requests: { total: 6, failed: 0 },
    prerequestScripts: { total: 0, failed: 0 },
    testScripts: { total: 6, failed: 0 },
    assertions: { total: 10, failed: 0, skipped: 1 },
    durationMs: 1234,
    responseAverageMs: 50,
    responseMinMs: 10,
    responseMaxMs: 90,
    responseSdMs: 20,
    bytesReceived: 2048,
    failures: [{ iteration: 0, item: { id: 'a', name: 'Entrar' }, source: 'assertion', message: 'x' }],
  }
  try {
    i18n.definirIdioma('en')
    const en = desenhar('RunnerSummary', { resumo, onRodarDeNovo: () => {} })
    assert.match(en, /Pre-request scripts/)
    assert.match(en, /1 skipped/)
    assert.match(en, /Run again/)
    assert.match(en, />Test</)
    assert.match(en, /min: 10 ms, max: 90 ms, s\.d\.: 20 ms/)
    assert.doesNotMatch(en, /Iterações|Falhas/)
    assert.match(desenhar('RunnerResults', { estado: rodada(3) }), /Failed <span/)

    i18n.definirIdioma('es')
    const es = desenhar('RunnerSummary', { resumo })
    assert.match(es, /Scripts de pre-solicitud/)
    assert.match(es, /1 omitida/)
    assert.match(es, />Prueba</)
    assert.match(desenhar('RunnerResults', { estado: rodada(0) }), /Esperando la primera respuesta/)
  } finally {
    i18n.definirIdioma('pt-BR')
  }
  // De volta ao português.
  assert.match(desenhar('RunnerSummary', { resumo }), /Scripts de pré-requisição/)
})
