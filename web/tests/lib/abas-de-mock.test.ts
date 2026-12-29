// Aba de mock: ids, estado alterado, bancada, restauração, conciliação,
// recarga pós-IA e convivência com abas de requisição na mesma lista.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { IDIOMAS, textosDe } from '../../src/i18n/index.ts'
import { MANIPULADOR_INICIAL, MAX_ATRASO_MS, atrasoDoCampo, mockCompleto, nomeLivreDeMock } from '../../src/lib/mock-codigo.ts'
import { reconciliarAbas } from '../../src/lib/sincronizada.ts'
import {
  abaAlterada,
  abaComMockGravado,
  abaDeMockNovo,
  abaDoMock,
  ativaDepoisDeFechar,
  caminhoDoTeste,
  chaveEmCurso,
  colecaoDaAba,
  ehAbaDeMock,
  ehAbaDeRequisicao,
  ehMockNovo,
  ehRascunho,
  idDaAbaDeMock,
  idDeMockNovo,
  idEmVigor,
  isDirty,
  maiorMockNovo,
  maiorRascunho,
  mesclarMock,
  mockAlterado,
  mockCriadoNaRota,
  mockEditado,
  mockIdDaAba,
  paraBancada,
  reconciliarAbasDeMock,
  restaurarAbaDeMock,
  temTrabalhoNaoSalvo,
  testeVazio,
  trocarPelaVersaoGravada,
  type AbaAberta,
  type MockTab,
  type Tab,
} from '../../src/lib/tabs.ts'
import type { Mock, OpenTab, RequestModel } from '../../src/lib/types.ts'
import { requisicao } from './apoio.ts'

/** Um mock salvo como o servidor o devolve: sem os campos vazios (omitempty). */
function mockDoServidor(campos: Partial<Mock> = {}): Mock {
  return {
    id: 'm1',
    collectionId: 'col-1',
    name: 'Pedido achado',
    method: 'GET',
    path: '/pedidos/{{id}}',
    status: 200,
    headers: [],
    body: '{"id":1}',
    contentType: 'application/json',
    enabled: true,
    position: 1,
    createdAt: '2026-12-01T10:00:00.123456789Z',
    updatedAt: '2026-12-01T10:00:00.123456789Z',
    ...campos,
  }
}

/** A aba de um mock salvo, com o rascunho dado (completo). */
function abaDeMock(draft: Partial<Mock>, saved: Mock | null, id = saved ? idDaAbaDeMock(saved.id) : 'mock:novo:1'): MockTab {
  return {
    kind: 'mock',
    id,
    draft: mockCompleto(draft),
    saved: saved ? mockCompleto(saved) : null,
    teste: testeVazio(),
  }
}

function abaDeRequisicao(draft: RequestModel, saved: RequestModel | null): Tab {
  return { id: draft.id, draft, saved, response: null, running: false, section: 'params' }
}

const nuncaNovo = () => assert.fail('a aba não deveria virar mock novo')

test('ids: o da aba de mock nunca é de rascunho de requisição, e o mock novo tem o seu', () => {
  assert.equal(idDaAbaDeMock('abc'), 'mock:abc')
  assert.equal(idDeMockNovo(3), 'mock:novo:3')
  assert.equal(ehMockNovo('mock:novo:3'), true)
  assert.equal(ehMockNovo('mock:abc'), false)
  assert.equal(ehMockNovo('draft:1'), false)
  assert.equal(mockIdDaAba('mock:abc'), 'abc')
  assert.equal(mockIdDaAba('mock:novo:3'), null)
  assert.equal(mockIdDaAba('mock:'), null)
  assert.equal(mockIdDaAba('draft:1'), null)
  assert.equal(mockIdDaAba('req-1'), null)
  for (const id of [idDaAbaDeMock('abc'), idDeMockNovo(1)]) assert.equal(ehRascunho(id), false)
  // Cada contador olha só os seus: um mock novo não empurra o de rascunho, e vice-versa.
  const ids = [{ id: 'draft:4' }, { id: 'mock:novo:7' }, { id: 'mock:novo:x' }, { id: 'mock:abc' }, { id: 'req-1' }]
  assert.equal(maiorMockNovo(ids), 7)
  assert.equal(maiorRascunho(ids), 4)
  assert.equal(maiorMockNovo([]), 0)
})

test('tipo da aba: o discriminante é kind, ausente na de requisição', () => {
  const req = abaDeRequisicao(requisicao(), requisicao())
  const mock = abaDeMock(mockDoServidor(), mockDoServidor())
  assert.equal(ehAbaDeMock(mock), true)
  assert.equal(ehAbaDeRequisicao(mock), false)
  assert.equal(ehAbaDeMock(req), false)
  assert.equal(ehAbaDeRequisicao(req), true)
  assert.equal(colecaoDaAba(req), 'col-1')
  assert.equal(colecaoDaAba(mock), 'col-1')
})

test('mockCompleto: os campos que o servidor omite ganham o valor vazio; tipo desconhecido é resposta fixa', () => {
  const completo = mockCompleto({ id: 'm1', name: 'x', kind: 'python' as never })
  assert.equal(completo.body, '')
  assert.equal(completo.contentType, '')
  assert.equal(completo.delayMs, 0)
  assert.equal(completo.kind, '')
  assert.equal(completo.code, '')
  assert.deepEqual(completo.headers, [])
  assert.equal(completo.method, 'GET')
  assert.equal(completo.status, 200)
  assert.equal(completo.enabled, true)
  assert.equal(completo.createdAt, '')
  // O que já veio fica, inclusive um campo de uma versão mais nova.
  const comCampoNovo = mockCompleto({ ...mockDoServidor(), kind: 'code', code: 'x', futuro: 1 } as Partial<Mock>)
  assert.equal(comCampoNovo.kind, 'code')
  assert.equal((comCampoNovo as unknown as { futuro: number }).futuro, 1)
})

test('mockAlterado: nunca salvo é alterado; recém-aberto ou relido não', () => {
  const salvo = mockDoServidor()
  assert.equal(mockAlterado(abaDeMock(mockDoServidor({ id: '' }), null)), true)
  assert.equal(mockAlterado(abaDeMock(salvo, salvo)), false)
  assert.equal(mockAlterado(abaDeMock(structuredClone(salvo), salvo)), false)
  // Header com a descrição vazia ou as chaves em outra ordem é o mesmo header.
  const comHeader = mockDoServidor({ headers: [{ key: 'X-A', value: '1', enabled: true }] })
  assert.equal(mockAlterado(abaDeMock({ ...comHeader, headers: [{ enabled: true, value: '1', key: 'X-A', description: '' }] }, comHeader)), false)
})

test('mockAlterado: cada campo que o Salvar manda suja a aba, e desfazer limpa', async (t) => {
  const salvo = mockDoServidor()
  const edicoes: [string, Partial<Mock>][] = [
    ['nome', { name: 'Outro' }],
    ['método', { method: 'POST' }],
    ['caminho', { path: '/pedidos' }],
    ['status', { status: 404 }],
    ['header', { headers: [{ key: 'X-A', value: '1', enabled: true }] }],
    ['corpo', { body: '[]' }],
    ['Content-Type', { contentType: 'text/plain' }],
    ['atraso', { delayMs: 300 }],
    ['servir', { enabled: false }],
    ['virar código', { kind: 'code', code: MANIPULADOR_INICIAL }],
  ]
  for (const [nome, patch] of edicoes) {
    await t.test(nome, () => {
      assert.equal(mockAlterado(abaDeMock({ ...salvo, ...patch }, salvo)), true)
      assert.equal(abaAlterada(abaDeMock({ ...salvo, ...patch }, salvo)), true)
    })
  }
  const editado = { ...salvo, body: '[]' }
  assert.equal(mockAlterado(abaDeMock({ ...editado, body: salvo.body }, salvo)), false)
})

test('mockAlterado: vale o que o Salvar mandaria (paraEnvioDoMock), e não o rascunho inteiro', () => {
  // Trocar de tipo não apaga o que o outro tinha: o código que sobrou num
  // mock de resposta fixa não vai no Salvar, e não suja a aba.
  const fixo = mockDoServidor()
  assert.equal(mockAlterado(abaDeMock({ ...fixo, code: 'function handle() {}' }, fixo)), false)
  // Num mock gravado com código, voltar a resposta fixa é mudança: o Salvar troca o tipo.
  const comCodigo = mockDoServidor({ kind: 'code', code: MANIPULADOR_INICIAL })
  assert.equal(mockAlterado(abaDeMock({ ...comCodigo, kind: '' }, comCodigo)), true)
  assert.equal(mockAlterado(abaDeMock({ ...comCodigo, code: 'outro' }, comCodigo)), true)
  assert.equal(mockAlterado(abaDeMock(comCodigo, comCodigo)), false)
  // Identidade, posição e datas não são da pessoa: não sujam.
  assert.equal(mockAlterado(abaDeMock({ ...fixo, position: 9, updatedAt: '2027-01-01T00:00:00Z' }, fixo)), false)
})

test('temTrabalhoNaoSalvo: um mock novo só conta quando a pessoa escreveu algo', async (t) => {
  const novo = (campos: Partial<Mock> = {}) => abaDeMockNovo(idDeMockNovo(1), 'col-1', campos)
  await t.test('recém-aberto, em qualquer idioma', () => {
    assert.equal(temTrabalhoNaoSalvo(novo()), false)
    for (const { valor } of IDIOMAS) {
      const nome = textosDe(valor).nucleo.nomesPadrao.novoMock
      assert.equal(temTrabalhoNaoSalvo(novo({ name: nome })), false, valor)
      assert.equal(temTrabalhoNaoSalvo(novo({ name: `${nome} 2` })), false, `${valor} 2`)
      assert.equal(temTrabalhoNaoSalvo(novo({ name: `${nome} 10` })), false, `${valor} 10`)
    }
    assert.equal(temTrabalhoNaoSalvo(novo({ name: 'Novo mock 1' })), true)
    assert.equal(temTrabalhoNaoSalvo(novo({ name: 'Novo mock 02' })), true)
    assert.equal(temTrabalhoNaoSalvo(novo({ name: '', path: '' })), false)
    // O código inicial é o que nasce ao virar código: não é escrita.
    assert.equal(temTrabalhoNaoSalvo(novo({ kind: 'code', code: MANIPULADOR_INICIAL })), false)
    // Mudar o que é escolha, e não escrita, também não.
    assert.equal(temTrabalhoNaoSalvo(novo({ method: 'POST', status: 201, enabled: false })), false)
  })
  const escritas: [string, Partial<Mock>][] = [
    ['nome', { name: 'Pedido achado' }],
    ['caminho', { path: '/pedidos' }],
    ['corpo', { body: '{}' }],
    ['código', { kind: 'code', code: 'function handle() { return { status: 204 } }' }],
    ['código num mock que voltou a ser fixo', { code: 'function handle() {}' }],
    ['header', { headers: [{ key: 'X-A', value: '', enabled: true }] }],
  ]
  for (const [nome, campos] of escritas) {
    await t.test(nome, () => assert.equal(temTrabalhoNaoSalvo(novo(campos)), true))
  }
  await t.test('mock salvo: vale o alterado', () => {
    const salvo = mockDoServidor()
    assert.equal(temTrabalhoNaoSalvo(abaDeMock(salvo, salvo)), false)
    assert.equal(temTrabalhoNaoSalvo(abaDeMock({ ...salvo, path: '/' }, salvo)), true)
  })
  await t.test('nomeLivreDeMock escolhe o próximo sufixo livre sem colidir', () => {
    assert.equal(nomeLivreDeMock('Novo mock', []), 'Novo mock')
    assert.equal(nomeLivreDeMock('Novo mock', ['Novo mock']), 'Novo mock 2')
    assert.equal(nomeLivreDeMock(' Novo mock ', ['Novo mock', ' Novo mock 2 ', 'Novo mock 4']), 'Novo mock 3')
    assert.equal(nomeLivreDeMock('   ', ['Mock']), 'Mock 2')
  })
  await t.test('a aba de requisição continua como era', () => {
    assert.equal(temTrabalhoNaoSalvo(abaDeRequisicao(requisicao({ id: 'draft:1', url: '' }), null)), false)
    assert.equal(temTrabalhoNaoSalvo(abaDeRequisicao(requisicao({ id: 'draft:1' }), null)), true)
    assert.equal(abaAlterada(abaDeRequisicao(requisicao(), requisicao())), false)
  })
})

test('abaDeMockNovo: rascunho completo na coleção dada; a identidade de fora é ignorada', () => {
  const aba = abaDeMockNovo('mock:novo:2', 'col-9', {
    id: 'outro',
    collectionId: 'col-1',
    position: 5,
    createdAt: '2026-01-01T00:00:00Z',
    method: 'POST',
    path: '/pedidos',
  })
  assert.equal(aba.kind, 'mock')
  assert.equal(aba.id, 'mock:novo:2')
  assert.equal(aba.saved, null)
  assert.equal(aba.draft.collectionId, 'col-9')
  assert.equal(aba.draft.id, '')
  assert.equal(aba.draft.position, 0)
  assert.equal(aba.draft.createdAt, '')
  assert.equal(aba.draft.method, 'POST')
  assert.equal(aba.draft.path, '/pedidos')
  assert.equal(aba.draft.status, 200)
  assert.deepEqual(aba.teste, testeVazio())
})

test('abaDoMock: rascunho e cópia salva são o mock, completo', () => {
  const aba = abaDoMock(mockDoServidor())
  assert.equal(aba.id, 'mock:m1')
  assert.equal(aba.draft, aba.saved)
  assert.equal(aba.draft.kind, '')
  assert.equal(mockAlterado(aba), false)
})

test('mockEditado: muda o rascunho; mexer no código apaga a marca do último teste', () => {
  const salvo = mockDoServidor({ kind: 'code', code: MANIPULADOR_INICIAL })
  const marcada: MockTab = {
    ...abaDeMock(salvo, salvo),
    teste: { ...testeVazio(), marca: { line: 2, column: 3, message: 'x' }, query: 'a=1' },
  }
  const renomeada = mockEditado(marcada, { name: 'Outro' })
  assert.equal(renomeada.draft.name, 'Outro')
  assert.deepEqual(renomeada.teste.marca, { line: 2, column: 3, message: 'x' })
  const recodificada = mockEditado(marcada, (d) => ({ code: d.code + '\n' }))
  assert.equal(recodificada.teste.marca, null)
  assert.equal(recodificada.teste.query, 'a=1')
  // A mesma aba quando nada muda: quem compara por identidade não redesenha.
  assert.equal(mockEditado(marcada, { name: marcada.draft.name }).draft, marcada.draft)
})

test('a marca do erro sai quando o código do rascunho muda por fora (geração, conciliação)', () => {
  const marca = { line: 2, column: 3, message: 'x' }
  const salvo = mockDoServidor({ kind: 'code', code: MANIPULADOR_INICIAL })
  const marcada: MockTab = { ...abaDeMock(salvo, salvo), teste: { ...testeVazio(), marca, query: 'a=1' } }
  const reescrito = { ...salvo, code: 'function handle() { return {} }', updatedAt: '2026-12-02T10:00:00Z' }

  // Depois da geração: o código é outro, e a linha marcada já não é a mesma.
  const gerada = abaComMockGravado(marcada, reescrito)
  assert.equal(gerada.teste.marca, null)
  assert.equal(gerada.teste.query, 'a=1', 'o resto do teste fica')
  // A mesma versão gravada (só o nome mudou): a marca fica.
  assert.deepEqual(abaComMockGravado(marcada, { ...salvo, name: 'Outro' }).teste.marca, marca)

  // A conciliação com uma versão nova do servidor que trocou o código.
  const [conciliada] = reconciliarAbasDeMock([marcada], new Map([['m1', reescrito]]), nuncaNovo).abas as MockTab[]
  assert.equal(conciliada.draft.code, reescrito.code)
  assert.equal(conciliada.teste.marca, null)
  // Versão nova que não mexeu no código: a marca fica.
  const renomeado = { ...salvo, name: 'Outro', updatedAt: '2026-12-02T10:00:00Z' }
  const [intacta] = reconciliarAbasDeMock([marcada], new Map([['m1', renomeado]]), nuncaNovo).abas as MockTab[]
  assert.deepEqual(intacta.teste.marca, marca)
  // Só o interruptor mudou no servidor (a lista): a marca também fica.
  const desligado = { ...salvo, enabled: false, updatedAt: '2026-12-02T10:00:00Z' }
  const [desligada] = reconciliarAbasDeMock([marcada], new Map([['m1', desligado]]), nuncaNovo).abas as MockTab[]
  assert.equal(desligada.draft.enabled, false)
  assert.deepEqual(desligada.teste.marca, marca)
  // O mock sumiu e a aba, com edição, vira mock novo: o código é o mesmo, e a
  // marca fica.
  const editada = mockEditado(marcada, { name: 'Editado' })
  const [solta] = reconciliarAbasDeMock([editada], new Map([['m1', null]]), () => 'mock:novo:9').abas as MockTab[]
  assert.equal(solta.id, 'mock:novo:9')
  assert.deepEqual(solta.teste.marca, marca)
})

test('idEmVigor: o id que está nas abas, seguindo as renomeações; sem achar, o mesmo', () => {
  const abas = [{ id: 'mock:m9' }, { id: 'r1' }]
  const renomeadas = new Map([
    ['mock:novo:1', 'mock:m8'],
    ['mock:m8', 'mock:m9'],
    ['draft:1', 'r1'],
    ['a', 'b'],
    ['b', 'a'],
  ])
  assert.equal(idEmVigor(abas, 'mock:m9', renomeadas), 'mock:m9')
  assert.equal(idEmVigor(abas, 'mock:novo:1', renomeadas), 'mock:m9', 'segue a cadeia')
  assert.equal(idEmVigor(abas, 'draft:1', renomeadas), 'r1')
  assert.equal(idEmVigor(abas, 'sumiu', renomeadas), 'sumiu')
  assert.equal(idEmVigor(abas, 'a', renomeadas), 'a', 'um ciclo não trava')
  // O id que existe vence a renomeação: uma aba reaberta com o id antigo é ela.
  assert.equal(idEmVigor([{ id: 'draft:1' }, { id: 'r1' }], 'draft:1', renomeadas), 'draft:1')
})

test('chaveEmCurso: o envio de uma aba guardado pelo id dela ou pelo de antes do Salvar', () => {
  const renomeadas = new Map([
    ['draft:1', 'r1'],
    ['mock:novo:1', 'mock:m8'],
    ['mock:m8', 'mock:m9'],
    ['a', 'b'],
    ['b', 'a'],
  ])
  // Começado no rascunho, achado pelo id da requisição criada.
  assert.equal(chaveEmCurso(new Map([['draft:1', 0]]), 'r1', renomeadas), 'draft:1')
  // O da própria aba vence: começado depois do Salvar, já com o id novo.
  assert.equal(chaveEmCurso(new Map([['draft:1', 0], ['r1', 0]]), 'r1', renomeadas), 'r1')
  // O id antigo também acha o que ele mesmo guardou.
  assert.equal(chaveEmCurso(new Map([['draft:1', 0]]), 'draft:1', renomeadas), 'draft:1')
  assert.equal(chaveEmCurso(new Map([['mock:novo:1', 0]]), 'mock:m9', renomeadas), 'mock:novo:1', 'segue a cadeia')
  // O de outra aba não é desta.
  assert.equal(chaveEmCurso(new Map([['draft:2', 0]]), 'r1', renomeadas), undefined)
  assert.equal(chaveEmCurso(new Map([['r1', 0]]), 'draft:1', renomeadas), undefined, 'o novo não leva ao antigo')
  assert.equal(chaveEmCurso(new Map([['a', 0]]), 'c', renomeadas), undefined, 'um ciclo não trava')
})

test('atrasoDoCampo: o que se digita ou cola no campo de atraso vira um inteiro entre 0 e o teto', () => {
  const casos: [string, number][] = [
    ['250', 250],
    ['1e3', 1000],
    [' 12 ', 12],
    ['1.5', 2],
    ['0.4', 0],
    ['-0.4', 0],
    ['-5', 0],
    ['60000.6', MAX_ATRASO_MS],
    ['99999', MAX_ATRASO_MS],
    // Acima do teto é o teto, mesmo grande demais para um número finito.
    ['1e400', MAX_ATRASO_MS],
    ['-1e400', 0],
    // O que não é número é zero (o campo numérico entrega vazio nesse caso).
    ['abc', 0],
    ['', 0],
  ]
  for (const [digitado, esperado] of casos) {
    assert.ok(Object.is(atrasoDoCampo(digitado), esperado), `${JSON.stringify(digitado)} → ${atrasoDoCampo(digitado)}, e não ${esperado}`)
  }
})

test('caminhoDoTeste: acompanha o do mock até a pessoa escrever nele', () => {
  const aba = abaDeMock(mockDoServidor(), mockDoServidor())
  assert.equal(caminhoDoTeste(aba), '/pedidos/1')
  assert.equal(caminhoDoTeste({ ...aba, teste: { ...aba.teste, caminho: '/pedidos/42' } }), '/pedidos/42')
})

test('paraBancada: a ordem da barra, os dois tipos, e só o que a aba de mock precisa ao reabrir', () => {
  const salvo = mockDoServidor()
  const req = requisicao()
  const abas: AbaAberta[] = [
    abaDeMock(salvo, salvo),
    abaDeRequisicao(req, req),
    { ...abaDeMock({ ...salvo, body: '[]' }, salvo), teste: { ...testeVazio(), corpo: 'x' } },
    abaDeMockNovo('mock:novo:1', 'col-1', { path: '/novo' }),
  ]
  const bancada = paraBancada(abas, 'mock:novo:1')
  assert.deepEqual(
    bancada.tabs.map((t) => t.id),
    ['mock:m1', 'req-1', 'mock:m1', 'mock:novo:1'],
  )
  assert.equal(bancada.activeTabId, 'mock:novo:1')
  // Sem edição, o corpo e o código ficam de fora: ao reabrir vale a versão do
  // servidor (ver tests/lib/bancada-das-abas.test.ts).
  assert.deepEqual(bancada.tabs[0], { id: 'mock:m1', kind: 'mock', mock: { ...abas[0].draft, body: '', code: '' } })
  // A aba de requisição sai como sempre saiu.
  assert.deepEqual(bancada.tabs[1], { id: 'req-1', draft: req, section: 'params' })
  // Alterada leva a marca; o teste e a cópia salva ficam de fora.
  assert.deepEqual(bancada.tabs[2], { id: 'mock:m1', kind: 'mock', mock: abas[2].draft, dirty: true })
  // Nunca salvo não tem versão com que diferir: sem a marca.
  assert.equal(bancada.tabs[3].dirty, undefined)
  assert.equal(bancada.tabs[3].mock?.path, '/novo')
  // Ida e volta pelo JSON, que é o que o servidor guarda.
  assert.deepEqual(JSON.parse(JSON.stringify(bancada)), bancada)
})

test('restaurarAbaDeMock: sem dirty a aba mostra a versão do servidor', () => {
  const guardado = mockDoServidor({ body: 'velho' })
  const noServidor = mockDoServidor({ body: 'mudou por fora', updatedAt: '2026-12-02T00:00:00Z' })
  const aba = restaurarAbaDeMock({ id: 'mock:m1', kind: 'mock', mock: guardado }, noServidor, nuncaNovo)
  assert.ok(aba)
  assert.equal(aba.id, 'mock:m1')
  assert.equal(aba.draft.body, 'mudou por fora')
  assert.equal(aba.draft, aba.saved)
  assert.deepEqual(aba.teste, testeVazio())
})

test('restaurarAbaDeMock: com dirty fica o rascunho guardado, com a identidade do servidor', () => {
  const guardado = mockDoServidor({ body: 'editado', updatedAt: '2026-12-01T00:00:00Z' })
  const noServidor = mockDoServidor({ updatedAt: '2026-12-02T00:00:00Z', position: 4 })
  const aba = restaurarAbaDeMock({ id: 'mock:m1', kind: 'mock', mock: guardado, dirty: true }, noServidor, nuncaNovo)
  assert.ok(aba)
  assert.equal(aba.draft.body, 'editado')
  assert.equal(aba.draft.updatedAt, noServidor.updatedAt)
  assert.equal(aba.draft.position, 4)
  assert.deepEqual(aba.saved, mockCompleto(noServidor))
  assert.equal(mockAlterado(aba), true)
})

test('restaurarAbaDeMock: o mock que sumiu fecha a aba sem edição; a com edição vira mock novo', () => {
  const guardado = mockDoServidor({ body: 'editado' })
  assert.equal(restaurarAbaDeMock({ id: 'mock:m1', kind: 'mock', mock: guardado }, null, nuncaNovo), null)
  const solta = restaurarAbaDeMock({ id: 'mock:m1', kind: 'mock', mock: guardado, dirty: true }, null, () => 'mock:novo:4')
  assert.ok(solta)
  assert.equal(solta.id, 'mock:novo:4')
  assert.equal(solta.saved, null)
  assert.equal(solta.draft.body, 'editado')
  assert.equal(solta.draft.collectionId, 'col-1')
  // A identidade era do mock que sumiu: salvar cria outro.
  assert.equal(solta.draft.id, '')
  assert.equal(solta.draft.createdAt, '')
  assert.equal(solta.draft.position, 0)
})

test('restaurarAbaDeMock: mock novo volta como estava; o malformado não volta', () => {
  const novo = restaurarAbaDeMock({ id: 'mock:novo:2', kind: 'mock', mock: { name: 'n', path: '/x', collectionId: 'col-1' } as Mock }, null, nuncaNovo)
  assert.ok(novo)
  assert.equal(novo.id, 'mock:novo:2')
  assert.equal(novo.saved, null)
  assert.equal(novo.draft.path, '/x')
  assert.deepEqual(novo.draft.headers, [])
  const malformadas: OpenTab[] = [
    { id: 'mock:m1', kind: 'mock' },
    { id: 'mock:m1', mock: mockDoServidor() },
    { id: 'req-1', kind: 'mock', mock: mockDoServidor() },
    { id: 'mock:', kind: 'mock', mock: mockDoServidor() },
    // Um mock novo sem coleção não teria onde ser salvo.
    { id: 'mock:novo:1', kind: 'mock', mock: { name: 'n' } as Mock },
  ]
  for (const guardada of malformadas) {
    assert.equal(restaurarAbaDeMock(guardada, mockDoServidor(), nuncaNovo), null, JSON.stringify(guardada))
  }
})

test('mesclarMock: do rascunho fica o que a pessoa mexeu; o resto acompanha o servidor', () => {
  const antes = mockCompleto(mockDoServidor())
  const novo = mockCompleto(mockDoServidor({ status: 201, body: 'do servidor', updatedAt: '2026-12-02T00:00:00Z' }))
  const draft = { ...antes, body: 'da pessoa', name: 'Renomeado' }
  const mescla = mesclarMock(novo, draft, antes)
  assert.equal(mescla.status, 201)
  assert.equal(mescla.body, 'da pessoa')
  assert.equal(mescla.name, 'Renomeado')
  assert.equal(mescla.updatedAt, novo.updatedAt)
  // O que a pessoa mexeu e o servidor alcançou: o rascunho é a versão nova.
  assert.equal(mesclarMock(novo, { ...antes, status: 201 }, antes), novo)
  assert.equal(mesclarMock(novo, antes, antes), novo)
})

test('reconciliarAbasDeMock: mock que mudou, igual, velho e que sumiu, com e sem edição', () => {
  const v1 = mockDoServidor()
  const v2 = mockDoServidor({ status: 201, enabled: false, updatedAt: '2026-12-02T00:00:00Z' })
  const outro = mockDoServidor({ id: 'm2', collectionId: 'col-2' })
  const req = requisicao()
  const limpa = abaDeMock(v1, v1)
  const editada = abaDeMock({ ...v1, id: 'm3', body: 'da pessoa' }, { ...v1, id: 'm3' })
  const sumiuLimpa = abaDeMock({ ...v1, id: 'm4' }, { ...v1, id: 'm4' })
  const sumiuEditada = abaDeMock({ ...v1, id: 'm5', name: 'Mexido' }, { ...v1, id: 'm5' })
  const novo = abaDeMockNovo('mock:novo:1', 'col-1', {})
  const deOutra = abaDeMock(outro, outro)
  const abas: AbaAberta[] = [abaDeRequisicao(req, req), limpa, editada, novo, sumiuLimpa, deOutra, sumiuEditada]
  const novos = new Map<string, Mock | null>([
    ['m1', v2],
    ['m3', { ...v2, id: 'm3' }],
    ['m4', null],
    ['m5', null],
  ])
  const pedidos: string[] = []
  const idDeNovo = (antigo: string) => {
    pedidos.push(antigo)
    return 'mock:novo:8'
  }
  const { abas: ficam, fechadas, soltas } = reconciliarAbasDeMock(abas, novos, idDeNovo)
  assert.deepEqual(
    ficam.map((a) => a.id),
    ['req-1', 'mock:m1', 'mock:m3', 'mock:novo:1', 'mock:m2', 'mock:novo:8'],
  )
  // Sem edição, acompanha o servidor (o interruptor da lista, por exemplo).
  const m1 = ficam[1] as MockTab
  assert.equal(m1.draft.enabled, false)
  assert.equal(m1.draft, m1.saved)
  // Com edição: a cópia salva é a nova; do rascunho fica o que a pessoa mexeu.
  const m3 = ficam[2] as MockTab
  assert.equal(m3.saved?.status, 201)
  assert.equal(m3.draft.status, 201)
  assert.equal(m3.draft.enabled, false)
  assert.equal(m3.draft.body, 'da pessoa')
  assert.equal(mockAlterado(m3), true)
  // Requisição, mock novo e mock fora do mapa ficam intactos, na mesma referência.
  assert.equal(ficam[0], abas[0])
  assert.equal(ficam[3], novo)
  assert.equal(ficam[4], deOutra)
  // O que sumiu: sem edição fecha; com edição vira mock novo no lugar dela.
  assert.deepEqual(fechadas, [sumiuLimpa])
  assert.deepEqual(soltas, [{ antes: sumiuEditada, id: 'mock:novo:8' }])
  const solta = ficam[5] as MockTab
  assert.equal(solta.saved, null)
  assert.equal(solta.draft.name, 'Mexido')
  assert.equal(solta.draft.id, '')
  // O id novo é pedido para a aba que vira mock novo, e só para ela.
  assert.deepEqual(pedidos, ['mock:m5'])
})

test('reconciliarAbasDeMock: a mesma versão, ou uma mais velha que a salva, não mexe na aba', () => {
  const v2 = mockDoServidor({ updatedAt: '2026-12-02T10:00:00.5Z', body: 'v2' })
  const aba = abaDeMock(v2, v2)
  // Mesmo conteúdo vindo de outra leitura (outro objeto): a mesma aba.
  assert.equal(reconciliarAbasDeMock([aba], new Map([['m1', structuredClone(v2)]]), nuncaNovo).abas[0], aba)
  // Uma lista lida antes do último Salvar chega depois: não volta a aba atrás.
  const velha = mockDoServidor({ updatedAt: '2026-12-02T10:00:00.123456789Z', body: 'v1' })
  assert.equal(reconciliarAbasDeMock([aba], new Map([['m1', velha]]), nuncaNovo).abas[0], aba)
  // Na mesma milésima, o que decide são os nanossegundos.
  const quase = mockDoServidor({ updatedAt: '2026-12-02T10:00:00.500000001Z', body: 'v3' })
  assert.equal((reconciliarAbasDeMock([aba], new Map([['m1', quase]]), nuncaNovo).abas[0] as MockTab).draft.body, 'v3')
  // Data que não se lê não impede de acompanhar.
  const semData = mockDoServidor({ updatedAt: '', body: 'v4' })
  assert.equal((reconciliarAbasDeMock([aba], new Map([['m1', semData]]), nuncaNovo).abas[0] as MockTab).draft.body, 'v4')
})

test('reconciliarAbas (coleção sincronizada) deixa passar as abas de mock, no lugar delas', () => {
  const a = requisicao({ id: 'a', sourceKey: 'GET /a' })
  const b = requisicao({ id: 'b', sourceKey: 'GET /b' })
  const mock = abaDeMock(mockDoServidor(), mockDoServidor())
  const abas: AbaAberta[] = [abaDeRequisicao(a, a), mock, abaDeRequisicao(b, b)]
  // Um id de aba de mock no mapa (não deveria acontecer) também não a toca.
  const novas = new Map<string, RequestModel | null>([['a', { ...a, method: 'POST' }], ['b', null], ['mock:m1', null]])
  const { abas: ficam, fechadas } = reconciliarAbas(abas, novas, () => assert.fail('nenhuma vira rascunho'))
  assert.deepEqual(
    ficam.map((t) => t.id),
    ['a', 'mock:m1'],
  )
  assert.equal(ficam[1], mock)
  assert.deepEqual(
    fechadas.map((t) => t.id),
    ['b'],
  )
  // E a aba de requisição continua com a conta de sempre.
  assert.equal(isDirty(ficam[0] as Tab), false)
})

test('abaComMockGravado e trocarPelaVersaoGravada: depois da geração vale o que foi gravado', () => {
  const v1 = mockDoServidor({ kind: 'code', code: 'velho' })
  const gerado = mockDoServidor({ kind: 'code', code: 'gerado', updatedAt: '2026-12-03T00:00:00Z' })
  const aberta: MockTab = { ...abaDeMock({ ...v1, code: 'rascunho' }, v1), teste: { ...testeVazio(), query: 'a=1' } }
  const recarregada = abaComMockGravado(aberta, gerado)
  assert.equal(recarregada.draft.code, 'gerado')
  assert.equal(recarregada.draft, recarregada.saved)
  assert.equal(recarregada.teste.query, 'a=1')

  const req = requisicao()
  const novo = abaDeMockNovo('mock:novo:1', 'col-1', { method: 'POST', path: '/pedidos' })
  const criado = mockDoServidor({ id: 'm9', method: 'POST', path: '/pedidos', kind: 'code', code: 'criado' })
  const abas: AbaAberta[] = [abaDeRequisicao(req, req), novo, aberta]
  // O rascunho dá lugar à aba do mock criado, no mesmo lugar da barra.
  const trocadas = trocarPelaVersaoGravada(abas, 'mock:novo:1', criado)
  assert.deepEqual(
    trocadas.map((a) => a.id),
    ['req-1', 'mock:m9', 'mock:m1'],
  )
  assert.equal((trocadas[1] as MockTab).saved?.code, 'criado')
  // O mock criado já tinha aba aberta: a de rascunho sai, e a outra recarrega.
  const jaAberta = abaDeMock(mockDoServidor({ id: 'm9', name: 'velho' }), mockDoServidor({ id: 'm9', name: 'velho' }))
  const semRepetir = trocarPelaVersaoGravada([novo, jaAberta], 'mock:novo:1', criado)
  assert.deepEqual(
    semRepetir.map((a) => a.id),
    ['mock:m9'],
  )
  assert.equal((semRepetir[0] as MockTab).draft.code, 'criado')
  // Aba que não existe mais (ou de requisição): a lista como estava.
  assert.equal(trocarPelaVersaoGravada(abas, 'mock:novo:7', criado), abas)
  assert.equal(trocarPelaVersaoGravada(abas, 'req-1', criado), abas)
})

test('mockCriadoNaRota: o mock que a geração criou para a rota do rascunho', () => {
  const draft = mockCompleto({ method: 'POST', path: '/pedidos/{{id}}' })
  const criados = [
    { id: 'a', method: 'GET', path: '/pedidos/:id' },
    { id: 'b', method: 'post', path: '/pedidos/:pedidoId/' },
  ]
  assert.equal(mockCriadoNaRota(draft, criados), 'b')
  assert.equal(mockCriadoNaRota(mockCompleto({ method: 'DELETE', path: '/pedidos/1' }), criados), null)
  assert.equal(mockCriadoNaRota(draft, []), null)
})

test('ativaDepoisDeFechar: a vizinha da direita, senão a última; a ativa que fica, fica', () => {
  const ids = (...lista: string[]) => lista.map((id) => ({ id }))
  const antes = ids('a', 'b', 'c', 'd')
  assert.equal(ativaDepoisDeFechar(antes, ids('a', 'c', 'd'), 'b'), 'c')
  assert.equal(ativaDepoisDeFechar(antes, ids('a', 'b', 'c'), 'd'), 'c')
  assert.equal(ativaDepoisDeFechar(antes, ids('a', 'd'), 'b'), 'd')
  assert.equal(ativaDepoisDeFechar(antes, ids('a'), 'c'), 'a')
  assert.equal(ativaDepoisDeFechar(antes, ids(), 'c'), null)
  assert.equal(ativaDepoisDeFechar(antes, ids('a', 'c'), 'c'), 'c')
  assert.equal(ativaDepoisDeFechar(antes, ids('a'), null), null)
  // A ativa que não estava na lista (já trocada): a primeira que fica.
  assert.equal(ativaDepoisDeFechar(antes, ids('b', 'c'), 'zz'), 'b')
})
