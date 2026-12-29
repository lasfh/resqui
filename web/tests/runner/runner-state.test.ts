import assert from 'node:assert/strict'
import { test } from 'node:test'
import { definirIdioma } from '../../src/i18n/index.ts'
import {
  ESTADO_INICIAL,
  agruparPorIteracao,
  configuracaoInicial,
  falhasDoResultado,
  filtrarResultados,
  montarPedido,
  moverNaOrdem,
  paginar,
  problemaDaConfiguracao,
  progressoDaRodada,
  reduzirRodada,
  relatorioDaRodada,
  resumoDaRodada,
  variaveisAlteradas,
  type AcaoDaRodada,
  type EstadoDaRodada,
} from '../../src/lib/runner-state.ts'
import type {
  RunSummary,
  RunnerEvent,
  RunnerItem,
  RunnerRequestEvent,
} from '../../src/lib/runner-types.ts'

// --- Peças ---

const itemA: RunnerItem = { id: 'a', name: 'Entrar', method: 'POST', path: [] }
const itemB: RunnerItem = { id: 'b', name: 'Listar', method: 'GET', path: ['Pedidos'] }

const inicio = (iterations = 2): RunnerEvent => ({
  type: 'start',
  collection: { id: 'col', name: 'Loja' },
  iterations,
  plan: [itemA, itemB],
})

function requisicao(campos: Partial<RunnerRequestEvent> = {}): RunnerRequestEvent {
  return {
    type: 'request',
    iteration: 0,
    position: 0,
    item: itemA,
    response: {
      status: 200,
      statusText: 'OK',
      durationMs: 100,
      size: 50,
      method: 'POST',
      url: 'https://api.exemplo.test/entrar',
    },
    tests: [{ name: 'status 200', passed: true, phase: 'test' }],
    console: [],
    ...campos,
  }
}

function resumo(campos: Partial<RunSummary> = {}): RunSummary {
  const zero = { total: 0, failed: 0 }
  return {
    iterations: zero,
    requests: zero,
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
    ...campos,
  }
}

const ev = (evento: RunnerEvent): AcaoDaRodada => ({ tipo: 'evento', evento })

function rodar(acoes: AcaoDaRodada[], de: EstadoDaRodada = ESTADO_INICIAL): EstadoDaRodada {
  return acoes.reduce(reduzirRodada, de)
}

// --- Redutor ---

test('reduzirRodada acompanha uma rodada inteira até o done', () => {
  const final = rodar([
    { tipo: 'iniciar', em: 1000 },
    ev(inicio()),
    ev({ type: 'iteration', iteration: 0, iterations: 2 }),
    ev({ type: 'progress', iteration: 0, position: 0, item: itemA }),
  ])
  assert.equal(final.fase, 'rodando')
  assert.equal(final.iteracoes, 2)
  assert.deepEqual(final.colecao, { id: 'col', name: 'Loja' })
  assert.deepEqual(final.corrente, { iteration: 0, position: 0, item: itemA })
  assert.deepEqual(progressoDaRodada(final), { feitas: 0, esperadas: 4, fracao: 0 })

  const depois = rodar(
    [
      ev(requisicao()),
      ev({ type: 'progress', iteration: 0, position: 1, item: itemB }),
      ev(
        requisicao({
          position: 1,
          item: itemB,
          tests: [
            { name: 'lista', passed: false, error: 'esperava 3', phase: 'test' },
            { name: 'pulado', passed: false, skipped: true, phase: 'test' },
          ],
        }),
      ),
      ev({ type: 'iteration', iteration: 1, iterations: 2 }),
    ],
    final,
  )
  assert.equal(depois.corrente, null)
  assert.equal(depois.iteracao, 1)
  assert.deepEqual(
    depois.resultados.map((r) => [r.indice, r.item.id, r.falhou]),
    [
      [0, 'a', false],
      [1, 'b', true],
    ],
  )
  assert.deepEqual(depois.totais, {
    requisicoes: 2,
    comFalha: 1,
    puladas: 0,
    testesAprovados: 1,
    testesReprovados: 1,
    testesPulados: 1,
  })
  assert.deepEqual(progressoDaRodada(depois), { feitas: 2, esperadas: 4, fracao: 0.5 })

  const servidor = resumo({ requests: { total: 2, failed: 0 } })
  const fim = reduzirRodada(depois, ev({ type: 'done', summary: servidor }))
  assert.equal(fim.fase, 'concluida')
  assert.equal(fim.abortada, false)
  assert.equal(fim.erro, null)
  assert.equal(progressoDaRodada(fim).fracao, 1)
  // O resumo do servidor vale como veio, sem conta da tela.
  assert.deepEqual(resumoDaRodada(fim), { resumo: servidor, parcial: false })
})

test('reduzirRodada: done com aborted e erro marca a rodada interrompida pelo servidor', () => {
  const fim = rodar([
    { tipo: 'iniciar', em: 0 },
    ev(inicio(1)),
    ev({ type: 'progress', iteration: 0, position: 0, item: itemA }),
    ev(
      requisicao({
        response: { ...requisicao().response, status: 0, statusText: '', error: 'conexão recusada' },
        tests: null,
        console: null,
      }),
    ),
    ev({
      type: 'done',
      summary: resumo({ requests: { total: 1, failed: 1 } }),
      aborted: true,
      error: 'rodada parada no primeiro erro',
    }),
  ])
  assert.equal(fim.fase, 'concluida')
  assert.equal(fim.abortada, true)
  assert.equal(fim.erro, 'rodada parada no primeiro erro')
  // A barra fica onde a rodada parou, e não cheia.
  assert.deepEqual(progressoDaRodada(fim), { feitas: 1, esperadas: 2, fracao: 0.5 })
  // Listas nulas do servidor viram listas vazias.
  assert.deepEqual(fim.resultados[0].tests, [])
  assert.deepEqual(fim.resultados[0].console, [])
  assert.equal(fim.resultados[0].falhou, true)
  assert.equal(relatorioDaRodada(fim, null).status, 'interrompida')
})

test('reduzirRodada: a conexão que cai no meio vira falha, com o que já chegou preservado', () => {
  const fim = rodar([
    { tipo: 'iniciar', em: 1000 },
    ev(inicio()),
    ev(requisicao()),
    { tipo: 'falhar', mensagem: 'A conexão caiu.', em: 1500 },
    // Um evento atrasado depois da falha não muda a tela.
    ev(requisicao({ item: itemB })),
    ev({ type: 'done', summary: resumo() }),
  ])
  assert.equal(fim.fase, 'falhou')
  assert.equal(fim.erro, 'A conexão caiu.')
  assert.equal(fim.resultados.length, 1)
  assert.equal(fim.resumo, null)

  const { resumo: conta, parcial } = resumoDaRodada(fim)
  assert.equal(parcial, true)
  assert.equal(conta.durationMs, 500)
  assert.deepEqual(conta.requests, { total: 1, failed: 0 })
})

test('reduzirRodada: parar encerra a rodada e ignora o que ainda chegar', () => {
  const parada = rodar([
    { tipo: 'iniciar', em: 0 },
    ev(inicio()),
    ev({ type: 'progress', iteration: 0, position: 0, item: itemA }),
    { tipo: 'parar', em: 10 },
    ev(requisicao()),
    { tipo: 'falhar', mensagem: 'resto da conexão', em: 20 },
  ])
  assert.equal(parada.fase, 'parada')
  assert.equal(parada.corrente, null)
  assert.equal(parada.resultados.length, 0)
  assert.equal(parada.erro, null)
  assert.equal(relatorioDaRodada(parada, null).status, 'parada')
})

test('reduzirRodada: falhar e parar depois do done não mudam nada', () => {
  const fim = rodar([{ tipo: 'iniciar', em: 0 }, ev(inicio()), ev({ type: 'done', summary: resumo() })])
  assert.equal(reduzirRodada(fim, { tipo: 'falhar', mensagem: 'x', em: 1 }), fim)
  assert.equal(reduzirRodada(fim, { tipo: 'parar', em: 1 }), fim)
})

test('reduzirRodada: falha antes de qualquer evento (rota recusou) e limpar volta ao começo', () => {
  const falhou = rodar([
    { tipo: 'iniciar', em: 0 },
    { tipo: 'falhar', mensagem: 'coleção não encontrada', em: 5 },
  ])
  assert.equal(falhou.fase, 'falhou')
  assert.equal(falhou.erro, 'coleção não encontrada')
  assert.deepEqual(reduzirRodada(falhou, { tipo: 'limpar' }), ESTADO_INICIAL)
})

test('reduzirRodada: iniciar de novo zera a rodada anterior', () => {
  const antiga = rodar([{ tipo: 'iniciar', em: 0 }, ev(inicio()), ev(requisicao())])
  const nova = reduzirRodada(antiga, { tipo: 'iniciar', em: 99 })
  assert.equal(nova.fase, 'rodando')
  assert.equal(nova.resultados.length, 0)
  assert.equal(nova.iniciadaEm, 99)
})

test('reduzirRodada aceita o primeiro evento mesmo sem iniciar', () => {
  const estado = reduzirRodada(ESTADO_INICIAL, ev(inicio()))
  assert.equal(estado.fase, 'rodando')
  assert.equal(estado.plano.length, 2)
})

test('reduzirRodada: pulada e erro de script contam como devem', () => {
  const estado = rodar([
    ev(inicio(1)),
    ev(requisicao({ skipped: true, tests: [], response: { ...requisicao().response, status: 0 } })),
    ev(requisicao({ item: itemB, tests: [], script: { testError: 'TypeError: x is undefined' } })),
  ])
  assert.deepEqual(
    estado.resultados.map((r) => [r.skipped, r.falhou]),
    [
      [true, false],
      [false, true],
    ],
  )
  assert.equal(estado.totais.puladas, 1)
  assert.equal(estado.totais.comFalha, 1)
})

test('progressoDaRodada não passa do fim quando setNextRequest repete requisições', () => {
  const estado = rodar([
    ev({ ...inicio(1), plan: [itemA] } as RunnerEvent),
    ev(requisicao({ next: { set: true, target: 'Entrar' } })),
    ev(requisicao({ next: { set: true, target: 'Entrar' } })),
    ev(requisicao()),
  ])
  assert.deepEqual(progressoDaRodada(estado), { feitas: 3, esperadas: 3, fracao: 1 })
  assert.deepEqual(estado.resultados[0].next, { set: true, target: 'Entrar' })
  assert.deepEqual(progressoDaRodada(ESTADO_INICIAL), { feitas: 0, esperadas: 0, fracao: 0 })
})

// --- Resumo local e falhas ---

test('resumoDaRodada conta pela tela quando o done não chegou', () => {
  const estado = rodar([
    { tipo: 'iniciar', em: 0 },
    ev(inicio()),
    ev(
      requisicao({
        response: { ...requisicao().response, durationMs: 100, size: 10 },
        console: [{ level: 'log', message: 'oi', phase: 'prerequest', elapsedMs: 1 }],
      }),
    ),
    ev(
      requisicao({
        item: itemB,
        response: { ...requisicao().response, durationMs: 300, size: 30 },
        tests: [
          { name: 't1', passed: false, error: 'falhou', phase: 'test' },
          { name: 't2', passed: true, skipped: true, phase: 'test' },
        ],
      }),
    ),
    ev(
      requisicao({
        iteration: 1,
        response: { ...requisicao().response, status: 0, durationMs: 5, size: 0, error: 'tempo esgotado' },
        tests: [],
        script: { preRequestError: 'ReferenceError: y' },
      }),
    ),
    { tipo: 'parar', em: 2500 },
  ])

  const { resumo: conta, parcial } = resumoDaRodada(estado)
  assert.equal(parcial, true)
  // A iteração não falha, como no resumo do servidor: as requisições dela é que falham.
  assert.deepEqual(conta.iterations, { total: 2, failed: 0 })
  assert.deepEqual(conta.requests, { total: 3, failed: 1 })
  assert.deepEqual(conta.prerequestScripts, { total: 2, failed: 1 })
  assert.deepEqual(conta.testScripts, { total: 2, failed: 0 })
  assert.deepEqual(conta.assertions, { total: 3, failed: 1, skipped: 1 })
  assert.equal(conta.durationMs, 2500)
  // A requisição com erro de envio não entra nos tempos de resposta.
  assert.equal(conta.responseAverageMs, 200)
  assert.equal(conta.responseMinMs, 100)
  assert.equal(conta.responseMaxMs, 300)
  assert.equal(conta.responseSdMs, 100)
  assert.equal(conta.bytesReceived, 40)
  assert.deepEqual(
    conta.failures.map((f) => [f.iteration, f.item.id, f.source, f.test, f.message]),
    [
      [0, 'b', 'assertion', 't1', 'falhou'],
      [1, 'a', 'request', undefined, 'tempo esgotado'],
      [1, 'a', 'script', undefined, 'ReferenceError: y'],
    ],
  )
})

test('falhasDoResultado segue a ordem do Newman: envio, pré-script, asserções, teste', () => {
  const [r] = rodar([
    ev(
      requisicao({
        response: { ...requisicao().response, error: 'rede' },
        script: { preRequestError: 'pre', testError: 'pos' },
        tests: [{ name: 'x', passed: false }],
      }),
    ),
  ]).resultados
  assert.deepEqual(
    falhasDoResultado(r).map((f) => f.source),
    ['request', 'script', 'assertion', 'script'],
  )
})

test('resumoDaRodada de uma rodada vazia não divide por zero', () => {
  const { resumo: conta } = resumoDaRodada(rodar([{ tipo: 'iniciar', em: 0 }, { tipo: 'parar', em: 0 }]))
  assert.equal(conta.responseAverageMs, 0)
  assert.equal(conta.responseSdMs, 0)
  assert.equal(conta.responseMinMs, 0)
  assert.deepEqual(conta.failures, [])
})

// --- Filtro, páginas e grupos ---

test('filtrarResultados, paginar e agruparPorIteracao dão conta de mil resultados', () => {
  const acoes: AcaoDaRodada[] = [ev(inicio(10))]
  for (let i = 0; i < 1000; i++) {
    acoes.push(
      ev(
        requisicao({
          iteration: Math.floor(i / 100),
          position: i % 100,
          tests: [{ name: 't', passed: i % 7 !== 0 }],
        }),
      ),
    )
  }
  const estado = rodar(acoes)
  assert.equal(estado.resultados.length, 1000)

  const falhas = filtrarResultados(estado.resultados, 'falhas')
  assert.equal(falhas.length, 143)
  assert.equal(filtrarResultados(estado.resultados, 'todas'), estado.resultados)

  const pagina = paginar(estado.resultados, 3, 100)
  assert.equal(pagina.paginas, 10)
  assert.equal(pagina.itens[0].indice, 300)
  // Página fora dos limites é trazida para dentro.
  assert.equal(paginar(falhas, 50, 100).pagina, 1)
  assert.equal(paginar([], 4, 100).pagina, 0)
  assert.equal(paginar([], 4, 100).paginas, 1)

  const grupos = agruparPorIteracao(paginar(estado.resultados, 0, 150).itens)
  assert.deepEqual(
    grupos.map((g) => [g.iteracao, g.itens.length]),
    [
      [0, 100],
      [1, 50],
    ],
  )
})

test('variaveisAlteradas só com manter ligado e mudança fora do escopo local', () => {
  const local = rodar([ev(requisicao({ script: { changes: [{ scope: 'local', key: 'x' }] } }))])
  const ambiente = rodar([ev(requisicao({ script: { changes: [{ scope: 'environment', key: 'token' }] } }))])
  assert.equal(variaveisAlteradas(local, true), false)
  assert.equal(variaveisAlteradas(ambiente, false), false)
  assert.equal(variaveisAlteradas(ambiente, true), true)
})

// --- Configuração e pedido ---

test('montarPedido manda só os campos do contrato e omite requestIds quando é o plano inteiro', () => {
  const plano = ['a', 'b', 'c']
  const config = configuracaoInicial(plano, null, null)
  assert.deepEqual(montarPedido(config, plano), {
    iterations: 1,
    stopOnError: true,
    stopOnFailure: false,
    persistVariables: false,
    saveResponses: false,
  })

  const completo = montarPedido(
    {
      ...config,
      folderId: 'f1',
      ordem: ['c', 'a', 'b'],
      desmarcadas: ['a'],
      environmentId: 'env',
      iteracoes: 3,
      atrasoMs: 250,
      dados: { nome: 'd.csv', formato: 'csv', conteudo: 'x\n1', linhas: 1 },
      pararNaFalha: true,
      manterVariaveis: true,
      guardarRespostas: true,
    },
    plano,
  )
  assert.deepEqual(completo, {
    folderId: 'f1',
    requestIds: ['c', 'b'],
    environmentId: 'env',
    iterations: 3,
    delayMs: 250,
    data: { format: 'csv', content: 'x\n1' },
    stopOnError: true,
    stopOnFailure: true,
    persistVariables: true,
    saveResponses: true,
  })
  const permitidos = new Set([
    'folderId',
    'requestIds',
    'environmentId',
    'iterations',
    'delayMs',
    'data',
    'stopOnError',
    'stopOnFailure',
    'persistVariables',
    'saveResponses',
  ])
  for (const chave of Object.keys(completo)) assert.ok(permitidos.has(chave), chave)
})

test('montarPedido: reordenar sem desmarcar também manda a lista', () => {
  const plano = ['a', 'b']
  const config = { ...configuracaoInicial(plano, null, null), ordem: ['b', 'a'] }
  assert.deepEqual(montarPedido(config, plano).requestIds, ['b', 'a'])
})

test('problemaDaConfiguracao explica o que impede a rodada', () => {
  const ok = configuracaoInicial(['a'], null, null)
  assert.equal(problemaDaConfiguracao(ok), null)
  assert.match(problemaDaConfiguracao({ ...ok, desmarcadas: ['a'] }) ?? '', /ao menos uma/)
  assert.match(problemaDaConfiguracao({ ...ok, ordem: [] }) ?? '', /ao menos uma/)
  assert.match(problemaDaConfiguracao({ ...ok, iteracoes: 0 }) ?? '', /iterações/)
  assert.match(problemaDaConfiguracao({ ...ok, iteracoes: 1.5 }) ?? '', /iterações/)
  assert.match(problemaDaConfiguracao({ ...ok, iteracoes: 10_001 }) ?? '', /iterações vai até/)
  assert.match(problemaDaConfiguracao({ ...ok, atrasoMs: -1 }) ?? '', /atraso/)
  assert.match(problemaDaConfiguracao({ ...ok, atrasoMs: Number.NaN }) ?? '', /atraso/)
  // O limite sai com o separador de milhar da língua, como saía em pt-BR.
  assert.equal(
    problemaDaConfiguracao({ ...ok, iteracoes: 10_001 }),
    'O número de iterações vai até 10.000.',
  )
  assert.equal(problemaDaConfiguracao({ ...ok, atrasoMs: -1 }), 'O atraso vai de 0 a 60.000 ms.')
})

test('problemaDaConfiguracao escreve no idioma em vigor, com os números da língua', (t) => {
  t.after(() => definirIdioma('pt-BR'))
  const ok = configuracaoInicial(['a'], null, null)
  definirIdioma('en')
  assert.equal(
    problemaDaConfiguracao({ ...ok, iteracoes: 10_001 }),
    'The number of iterations can be at most 10,000.',
  )
  assert.equal(problemaDaConfiguracao({ ...ok, ordem: [] }), 'Select at least one request.')
  definirIdioma('es')
  assert.equal(problemaDaConfiguracao({ ...ok, atrasoMs: -1 }), 'El retraso va de 0 a 60.000 ms.')
})

test('moverNaOrdem sobe e desce, e não faz nada fora dos limites', () => {
  const lista = ['a', 'b', 'c']
  assert.deepEqual(moverNaOrdem(lista, 2, -1), ['a', 'c', 'b'])
  assert.deepEqual(moverNaOrdem(lista, 0, 1), ['b', 'a', 'c'])
  assert.equal(moverNaOrdem(lista, 0, -1), lista)
  assert.equal(moverNaOrdem(lista, 2, 1), lista)
  assert.deepEqual(lista, ['a', 'b', 'c'], 'a lista original não muda')
})

// --- Exportação ---

test('relatorioDaRodada leva o plano, o resumo e cada requisição no formato dos eventos', () => {
  const full = {
    status: 200,
    statusText: 'OK',
    headers: {},
    body: '{}',
    bodyBase64: false,
    size: 2,
    durationMs: 100,
    contentType: 'application/json',
    request: { method: 'POST', url: 'https://api.exemplo.test/entrar', headers: {} },
  }
  const estado = rodar([
    { tipo: 'iniciar', em: 0 },
    ev(inicio(1)),
    ev(requisicao({ full, next: { set: true, target: null } })),
    ev({ type: 'done', summary: resumo({ requests: { total: 1, failed: 0 } }) }),
  ])
  const relatorio = relatorioDaRodada(estado, { id: 'env', name: 'Local' })
  assert.equal(relatorio.resqui, 'collection-run')
  assert.equal(relatorio.status, 'concluida')
  assert.equal(relatorio.partialSummary, false)
  assert.deepEqual(relatorio.environment, { id: 'env', name: 'Local' })
  assert.deepEqual(relatorio.plan, [itemA, itemB])
  assert.equal(relatorio.results.length, 1)
  assert.deepEqual(relatorio.results[0].full, full)
  assert.deepEqual(relatorio.results[0].next, { set: true, target: null })
  assert.equal('falhou' in relatorio.results[0], false, 'o que é só da tela não vai para o arquivo')
  assert.equal(relatorio.error, undefined)
  // Precisa sobreviver a JSON.stringify sem perder nada.
  assert.deepEqual(JSON.parse(JSON.stringify(relatorio)), relatorio)
})
