// Salvamento de exemplos, conteúdo enviado à bancada e detecção de alterações
// com referências reaproveitadas.
import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import { api } from '../../src/lib/api.ts'
import { exemploDaResposta } from '../../src/lib/api-examples.ts'
import { corpoDoCodigo } from '../../src/lib/api-codegen.ts'
import { mesmaRequisicao, paraExecucao, paraGravar } from '../../src/lib/request-model.ts'
import { respostaParaExemplo } from '../../src/lib/resposta-da-aba.ts'
import { comExemplosDoServidor, isDirty, paraBancada, type Tab } from '../../src/lib/tabs.ts'
import type { Example, ResponseModel } from '../../src/lib/types.ts'
import { requisicao } from '../lib/apoio.ts'

const fetchOriginal = globalThis.fetch

afterEach(() => {
  globalThis.fetch = fetchOriginal
})

function resposta(campos: Partial<ResponseModel> = {}): ResponseModel {
  return {
    status: 200,
    statusText: '200 OK',
    headers: { 'Content-Type': ['application/json'] },
    body: '{"ok":true}',
    bodyBase64: false,
    size: 11,
    durationMs: 3,
    contentType: 'application/json',
    request: {
      method: 'GET',
      // A URL como foi enviada: variáveis resolvidas, credencial na query.
      url: 'https://api.exemplo.test/pedidos?api_key=segredo-resolvido&access_token=tok',
      headers: { Authorization: ['Bearer tok'] },
    },
    ...campos,
  }
}

function aba(campos: Partial<Tab> = {}): Tab {
  const salva = requisicao()
  return { id: salva.id, draft: salva, saved: salva, response: null, running: false, section: 'params', ...campos }
}

const exemplo = (id: string, corpo = 'x'): Example => ({
  id,
  name: `${id} 200`,
  status: 200,
  headers: [],
  body: corpo,
})

test('salvar como exemplo grava a URL do editor, e não a enviada com a credencial resolvida', () => {
  const draft = requisicao({ method: 'POST', url: '{{base}}/pedidos?api_key={{chave}}' })
  const pronta = respostaParaExemplo(resposta(), draft)
  const { example } = exemploDaResposta(pronta, '')

  assert.equal(example.url, '{{base}}/pedidos?api_key={{chave}}')
  assert.equal(example.method, 'POST')
  assert.doesNotMatch(JSON.stringify(example), /segredo-resolvido|access_token=tok/)
  // O resto da resposta é o mesmo: status, headers e corpo.
  assert.equal(example.status, 200)
  assert.equal(example.body, '{"ok":true}')
})

test('sem o rascunho da aba, o exemplo sai sem URL, e nunca com a enviada', () => {
  const { example } = exemploDaResposta(respostaParaExemplo(resposta(), undefined), 'nome')
  assert.equal(example.url, undefined)
  assert.equal(example.method, undefined)
})

test('a bancada não leva os exemplos de uma requisição salva', () => {
  const exemplos = [exemplo('ex-1', 'a'.repeat(1000)), exemplo('ex-2')]
  const salva = requisicao({ examples: exemplos })
  const editada = { ...salva, name: 'Editada sem salvar' }
  const rascunho = { ...requisicao({ id: 'draft:1', examples: [exemplo('ex-3')] }) }

  const bancada = paraBancada(
    [aba({ draft: editada, saved: salva }), aba({ id: 'draft:1', draft: rascunho, saved: null })],
    'req-1',
  )
  assert.deepEqual(bancada.tabs[0].draft.examples, [])
  // A edição pendente vai, que é para isso que a bancada existe.
  assert.equal(bancada.tabs[0].draft.name, 'Editada sem salvar')
  // Uma aba de rascunho não tem de onde reaver os exemplos: vão como estão.
  assert.deepEqual(bancada.tabs[1].draft.examples, [exemplo('ex-3')])
  // A aba em si não muda.
  assert.equal(editada.examples, exemplos)
})

test('ao restaurar, os exemplos vêm da cópia salva e a aba não aparece alterada', () => {
  const salva = requisicao({ examples: [exemplo('ex-1')] })
  const daBancada = { ...salva, examples: [] }

  const draft = comExemplosDoServidor(daBancada, salva)
  assert.equal(draft.examples, salva.examples)
  assert.equal(isDirty({ draft, saved: salva }), false)
  // Rascunho nunca salvo: fica como veio.
  assert.equal(comExemplosDoServidor(daBancada, null), daBancada)
})

test('mesmaRequisicao continua vendo a mudança em qualquer campo, com os campos reaproveitados', () => {
  const exemplos = [exemplo('ex-1', 'b'.repeat(5000))]
  const salva = requisicao({ examples: exemplos, scripts: { test: 'pm.test("a", () => {})' } })

  // Tecla no script: os exemplos são os mesmos objetos, o script mudou.
  const comScript = { ...salva, scripts: { test: 'pm.test("ab", () => {})' } }
  assert.equal(mesmaRequisicao(comScript, salva), false)
  // Voltar ao texto de antes, num objeto novo, é igual de novo.
  assert.equal(mesmaRequisicao({ ...comScript, scripts: { ...salva.scripts } }, salva), true)
  // Exemplo diferente, mesmo com os outros campos reaproveitados, é diferença.
  const outroExemplo = { ...salva, examples: [exemplo('ex-1', 'c'.repeat(5000))] }
  assert.equal(mesmaRequisicao(outroExemplo, salva), false)
  // Vazio e ausente continuam sendo a mesma coisa.
  assert.equal(mesmaRequisicao({ ...salva, description: '' }, { ...salva, description: undefined }), true)
  assert.equal(
    mesmaRequisicao({ ...requisicao(), examples: [] }, { ...requisicao(), examples: undefined }),
    true,
  )
  // A ordem das chaves de um objeto não é conteúdo.
  const authA = { ...salva, auth: { type: 'bearer' as const, token: 't', extra: 'x' } }
  const authB = { ...salva, auth: { extra: 'x', token: 't', type: 'bearer' as const } }
  assert.equal(mesmaRequisicao(authA as never, authB as never), true)
})

test('o PUT de ambiente e de coleção leva só o que foi passado', async () => {
  const corpos: unknown[] = []
  globalThis.fetch = (async (_url: string, init?: RequestInit) => {
    corpos.push(JSON.parse(String(init?.body)))
    return new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } })
  }) as typeof fetch

  await api.collections.update('col-1', { description: 'nova' })
  await api.environments.update('env-1', { variables: [{ key: 'a', value: '1', enabled: true }] })
  assert.deepEqual(corpos, [
    { description: 'nova' },
    { variables: [{ key: 'a', value: '1', enabled: true }] },
  ])
})

test('executar e gerar código não levam os exemplos; salvar só os leva quando mudaram', () => {
  const exemplos = [exemplo('ex-1', 'd'.repeat(2000))]
  const salva = requisicao({ examples: exemplos })
  const editada = { ...salva, name: 'Outro nome' }

  assert.equal('examples' in paraExecucao(editada), false)
  assert.equal(paraExecucao(editada).name, 'Outro nome')
  assert.equal('createdAt' in paraExecucao(editada), false)
  const codigo = corpoDoCodigo({ requestId: salva.id, draft: editada }, 'curl')
  assert.equal('examples' in (codigo.draft ?? {}), false)

  // Os mesmos exemplos da cópia salva: ausentes no PUT, que os mantém.
  assert.equal('examples' in paraGravar(editada, salva), false)
  // Vazios dos dois lados também não precisam ir.
  assert.equal('examples' in paraGravar(requisicao({ examples: [] }), requisicao({ examples: undefined })), false)
  // Diferentes da cópia salva: vão, para o servidor ficar com os da tela.
  const outros = { ...editada, examples: [exemplo('ex-2')] }
  assert.deepEqual(paraGravar(outros, salva).examples, [exemplo('ex-2')])
  // Sem cópia salva (criar): vão como estão.
  assert.deepEqual(paraGravar(outros, null).examples, [exemplo('ex-2')])
})
