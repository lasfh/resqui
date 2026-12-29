// As contas da aba "IA": a chave que vai no PUT e a lista de modelos que o
// seletor oferece.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { chaveParaEnvio, comoFrase, modelosParaEscolha } from '../../src/lib/ia-config.ts'

test('a chave perde o espaço das pontas, que é colar demais; no meio, é recusada sem ida ao servidor', () => {
  assert.deepEqual(chaveParaEnvio('  chave-inventada-1234\n'), { chave: 'chave-inventada-1234' })
  assert.deepEqual(chaveParaEnvio('chave inventada'), { problema: 'espaco' })
  assert.deepEqual(chaveParaEnvio('chave\tinventada'), { problema: 'espaco' })
  assert.deepEqual(chaveParaEnvio('   '), { problema: 'vazia' })
  assert.deepEqual(chaveParaEnvio(''), { problema: 'vazia' })
})

test('o seletor mostra a lista sem repetição, e o modelo gravado mesmo fora dela', () => {
  const lista = {
    models: [
      { id: 'claude-opus-5-5', name: 'Claude Opus 5.5' },
      { id: 'claude-opus-5-5', name: 'repetido' },
      { id: 'claude-haiku-5-5', name: '' },
      { id: '', name: 'sem id' },
    ],
    live: true,
  }
  assert.deepEqual(modelosParaEscolha(lista, 'claude-opus-5-5'), [
    { id: 'claude-opus-5-5', name: 'Claude Opus 5.5' },
    { id: 'claude-haiku-5-5', name: 'claude-haiku-5-5' },
  ])
  assert.deepEqual(modelosParaEscolha(lista, 'modelo-antigo')[0], { id: 'modelo-antigo', name: 'modelo-antigo' })
  assert.deepEqual(modelosParaEscolha(null, 'x'), [{ id: 'x', name: 'x' }])
  assert.deepEqual(modelosParaEscolha(null, ''), [])
})

test('o motivo do servidor vira frase: maiúscula no começo e ponto no fim, sem dobrar o ponto', () => {
  assert.equal(comoFrase('salve uma chave de API'), 'Salve uma chave de API.')
  assert.equal(comoFrase('  já tem ponto. '), 'Já tem ponto.')
  assert.equal(comoFrase('termina em reticências…'), 'Termina em reticências…')
  assert.equal(comoFrase(''), '')
})

// Sem parâmetro, GET /api/ai/models devolve a lista de reserva sem detail
// porque a da conta ainda não foi pedida; não deve dizer que a leitura falhou.
test('a lista de reserva sem motivo diz que a da conta ainda não foi pedida, não que falhou', async () => {
  const { textosDe } = await import('../../src/i18n/index.ts')
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    const texto = textosDe(idioma).ia.aba.listaDeReserva
    assert.doesNotMatch(texto, /não pôde|could not|no se pudo/, `${idioma}: ${texto}`)
    assert.ok(texto.includes(textosDe(idioma).ia.aba.listarModelos), `${idioma} cita o botão: ${texto}`)
  }
})
