import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  aceitaShell,
  alvoInicial,
  corpoDoCodigo,
  ehShell,
  realceDoAlvo,
} from '../../src/lib/api-codegen.ts'
import { requisicao } from '../lib/apoio.ts'

test('corpoDoCodigo: requisição salva vai com o id e com o que está na tela', () => {
  const draft = requisicao({ id: 'req-9', name: 'Editada' })
  const corpo = corpoDoCodigo({ requestId: 'req-9', draft }, 'python-requests', {
    environmentId: 'env-1',
  })
  assert.equal(corpo.target, 'python-requests')
  assert.equal(corpo.requestId, 'req-9')
  assert.equal(corpo.environmentId, 'env-1')
  assert.equal(corpo.draft?.name, 'Editada')
  assert.equal(corpo.draft?.id, 'req-9')
  // Datas são do servidor e não vão.
  assert.equal('createdAt' in (corpo.draft ?? {}), false)
  assert.equal('updatedAt' in (corpo.draft ?? {}), false)
})

test('corpoDoCodigo: rascunho nunca salvo vai sem id nenhum', () => {
  const draft = requisicao({ id: 'draft:3' })
  for (const fonte of [{ requestId: 'draft:3', draft }, { draft }]) {
    const corpo = corpoDoCodigo(fonte, 'curl')
    assert.equal(corpo.requestId, undefined)
    assert.ok(corpo.draft)
    assert.equal('id' in corpo.draft, false)
    assert.equal(corpo.draft.url, draft.url)
  }
})

test('corpoDoCodigo: sem rascunho, só o id da salva', () => {
  const corpo = corpoDoCodigo({ requestId: 'req-1' }, 'go')
  assert.deepEqual(corpo, { target: 'go', requestId: 'req-1' })
})

test('corpoDoCodigo: o shell só vai para alvo de linha de comando', () => {
  assert.deepEqual(corpoDoCodigo({ requestId: 'r' }, 'curl', { shell: 'powershell' }).options, {
    shell: 'powershell',
  })
  assert.deepEqual(corpoDoCodigo({ requestId: 'r' }, 'httpie', { shell: 'cmd' }).options, {
    shell: 'cmd',
  })
  assert.equal(corpoDoCodigo({ requestId: 'r' }, 'go', { shell: 'cmd' }).options, undefined)
  // Ambiente nulo não vira campo: o servidor recusa campo que não conhece, e
  // um null onde se espera texto seria outro erro.
  assert.equal('environmentId' in corpoDoCodigo({ requestId: 'r' }, 'go', { environmentId: null }), false)
})

test('aceitaShell e ehShell', () => {
  assert.equal(aceitaShell('curl'), true)
  assert.equal(aceitaShell('httpie'), true)
  assert.equal(aceitaShell('javascript-fetch'), false)
  assert.equal(ehShell('bash'), true)
  assert.equal(ehShell('zsh'), false)
  assert.equal(ehShell(null), false)
})

test('realceDoAlvo: linguagens de chaves pelo JavaScript, o resto sem cores', () => {
  for (const l of ['javascript', 'java', 'csharp', 'go', 'php']) assert.equal(realceDoAlvo(l), 'javascript', l)
  for (const l of ['shell', 'http', 'python', 'ruby', '']) assert.equal(realceDoAlvo(l), 'plain', l)
})

test('alvoInicial: o lembrado se ainda existe, senão o primeiro', () => {
  const alvos = [
    { id: 'curl', label: 'cURL', language: 'shell' },
    { id: 'go', label: 'Go', language: 'go' },
  ]
  assert.equal(alvoInicial(alvos, 'go'), 'go')
  assert.equal(alvoInicial(alvos, 'sumiu'), 'curl')
  assert.equal(alvoInicial(alvos, null), 'curl')
  assert.equal(alvoInicial([], null), 'curl')
})
