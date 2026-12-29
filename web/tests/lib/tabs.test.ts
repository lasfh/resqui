import assert from 'node:assert/strict'
import { test } from 'node:test'
import { normalizarRequisicao } from '../../src/lib/request-model.ts'
import {
  ehRascunho,
  idDeRascunho,
  isDirty,
  maiorRascunho,
  paraBancada,
  secaoValida,
  temTrabalhoNaoSalvo,
  type Tab,
} from '../../src/lib/tabs.ts'
import { REQUEST_SECTIONS, type RequestModel } from '../../src/lib/types.ts'
import { rascunhoAntigo, requisicao } from './apoio.ts'

/** Uma aba aberta sobre uma requisição salva, com o rascunho dado. */
function aba(draft: RequestModel, saved: RequestModel | null): Tab {
  return { id: draft.id, draft, saved, response: null, running: false, section: 'params' }
}

test('isDirty: aba nunca salva conta como alterada', () => {
  assert.equal(isDirty(aba(requisicao({ id: 'draft:1' }), null)), true)
})

test('isDirty: aba recém-aberta não está alterada', () => {
  const salva = requisicao()
  // Ao abrir, rascunho e cópia salva são o mesmo objeto.
  assert.equal(isDirty(aba(salva, salva)), false)
  // E continuam iguais quando são cópias, como depois de restaurar a bancada.
  assert.equal(isDirty(aba(structuredClone(salva), salva)), false)
})

test('isDirty: qualquer edição suja a aba, em campo antigo ou novo', async (t) => {
  const salva = requisicao()

  const edicoes: { nome: string; patch: Partial<RequestModel> }[] = [
    { nome: 'nome', patch: { name: 'Outro nome' } },
    { nome: 'método', patch: { method: 'DELETE' } },
    { nome: 'URL', patch: { url: 'https://api.exemplo.test/clientes' } },
    { nome: 'header', patch: { headers: [{ key: 'X', value: '1', enabled: true }] } },
    { nome: 'parâmetro', patch: { query: [{ key: 'p', value: '1', enabled: true }] } },
    { nome: 'cookie', patch: { cookies: [{ key: 's', value: 'abc', enabled: true }] } },
    { nome: 'corpo', patch: { body: { mode: 'raw', raw: '{"a":1}', rawType: 'json' } } },
    { nome: 'autenticação', patch: { auth: { type: 'basic', username: 'u' } } },
    { nome: 'opção de execução', patch: { options: { skipTlsVerify: true } } },
    // Os campos que chegaram com o modelo novo, sem lista que precise lembrar deles.
    { nome: 'variável de caminho', patch: { pathVariables: [{ key: 'id', value: '7', enabled: true }] } },
    { nome: 'script de pré-requisição', patch: { scripts: { preRequest: 'console.log(1)' } } },
    { nome: 'script de teste', patch: { scripts: { test: 'pm.test("ok", () => {})' } } },
    { nome: 'descrição', patch: { description: 'Devolve os pedidos do dia.' } },
    { nome: 'exemplo', patch: { examples: [{ id: 'e1', name: '200', status: 200, headers: [] }] } },
    { nome: 'corpo GraphQL', patch: { body: { mode: 'graphql', graphql: { query: '{ a }' } } } },
    { nome: 'parâmetro de auth', patch: { auth: { type: 'digest', params: { realm: 'api' } } } },
    {
      nome: 'tipo de conteúdo de um campo',
      patch: {
        body: {
          mode: 'multipart',
          fields: [{ key: 'f', value: '{}', contentType: 'application/json', enabled: true }],
        },
      },
    },
  ]

  for (const { nome, patch } of edicoes) {
    await t.test(nome, () => {
      assert.equal(isDirty(aba({ ...salva, ...patch }, salva)), true)
    })
  }
})

test('isDirty: desfazer a edição limpa a aba', () => {
  const salva = requisicao({ scripts: { test: 'pm.test("ok", () => {})' } })
  const editada = { ...salva, scripts: { test: 'outro' } }
  assert.equal(isDirty(aba(editada, salva)), true)

  const desfeita = { ...editada, scripts: { test: 'pm.test("ok", () => {})' } }
  assert.equal(isDirty(aba(desfeita, salva)), false)
})

test('isDirty: rascunho antigo restaurado da bancada não nasce sujo', () => {
  // O servidor já devolve os campos novos; o rascunho foi gravado sem eles.
  const salva = requisicao()
  assert.equal(isDirty(aba(rascunhoAntigo(), salva)), false)
  // Nem depois de passar pela normalização da restauração.
  assert.equal(isDirty(aba(normalizarRequisicao(rascunhoAntigo()), salva)), false)
  // E o contrário: servidor antigo, rascunho já com os padrões.
  assert.equal(isDirty(aba(requisicao(), rascunhoAntigo())), false)
})

test('isDirty: datas e posição que só o servidor muda não sujam a aba', () => {
  const salva = requisicao()
  const relida = requisicao({ updatedAt: '2030-01-01T00:00:00Z', position: 3, folderId: 'p1' })
  assert.equal(isDirty(aba(salva, relida)), false)
})

test('isDirty: herdar uma opção e não tê-la são a mesma coisa', () => {
  const salva = requisicao({ options: {} })
  // "Herdar" no editor grava `undefined` no campo.
  const herdando = requisicao({ options: { timeoutSeconds: undefined, cookieJar: undefined } })
  assert.equal(isDirty(aba(herdando, salva)), false)

  const sobrescrita = requisicao({ options: { cookieJar: false } })
  assert.equal(isDirty(aba(sobrescrita, salva)), true)
})

test('temTrabalhoNaoSalvo: aba em branco fecha sem pergunta', () => {
  const emBranco = requisicao({ id: 'draft:1', url: '   ' })
  assert.equal(temTrabalhoNaoSalvo(aba(emBranco, null)), false)

  const comUrl = requisicao({ id: 'draft:2', url: 'https://x.test' })
  assert.equal(temTrabalhoNaoSalvo(aba(comUrl, null)), true)

  const salva = requisicao()
  assert.equal(temTrabalhoNaoSalvo(aba(salva, salva)), false)
  // Numa aba salva, até apagar a URL é trabalho a perder.
  assert.equal(temTrabalhoNaoSalvo(aba({ ...salva, url: '' }, salva)), true)
})

test('ids de rascunho: o contador segue do maior já usado', () => {
  assert.equal(idDeRascunho(3), 'draft:3')
  assert.equal(ehRascunho('draft:3'), true)
  assert.equal(ehRascunho('3f2a'), false)

  assert.equal(maiorRascunho([]), 0)
  assert.equal(maiorRascunho([{ id: 'abc' }, { id: 'draft:2' }, { id: 'draft:11' }]), 11)
  // Um id estranho não derruba a conta.
  assert.equal(maiorRascunho([{ id: 'draft:x' }, { id: 'draft:4' }]), 4)
})

test('secaoValida: valor desconhecido cai na primeira seção', () => {
  for (const secao of REQUEST_SECTIONS) assert.equal(secaoValida(secao), secao)
  assert.equal(secaoValida(undefined), 'params')
  assert.equal(secaoValida(''), 'params')
  assert.equal(secaoValida('uma-secao-do-futuro'), 'params')
})

test('paraBancada: guarda o rascunho e a seção, e deixa de fora resposta e cópia salva', () => {
  const salva = requisicao()
  const aberta: Tab = {
    ...aba({ ...salva, name: 'Editada' }, salva),
    section: 'headers',
    running: true,
    response: {
      status: 200,
      statusText: 'OK',
      headers: {},
      body: 'corpo',
      bodyBase64: false,
      size: 5,
      durationMs: 1,
      contentType: 'text/plain',
      request: { method: 'GET', url: salva.url, headers: {} },
    },
  }

  // A aba editada leva a marca de edição local (`dirty`) e os campos da
  // pessoa que mudaram (`changed`; o nome não é um deles): são eles que
  // decidem, numa coleção sincronizada, o que acompanha o arquivo ao reabrir.
  assert.deepEqual(paraBancada([aberta], 'req-1'), {
    tabs: [{ id: 'req-1', draft: aberta.draft, section: 'headers', dirty: true, changed: [] }],
    activeTabId: 'req-1',
  })
  assert.deepEqual(paraBancada([], null), { tabs: [], activeTabId: '' })
})
