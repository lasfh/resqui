// O diff de linhas do rascunho de um serviço gerado ("Ver diferenças"): as
// linhas que entram e saem, o contexto em volta, os trechos iguais
// recolhidos e o teto acima do qual a tela não compara.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { MAX_LINHAS_DO_DIFF, diffDeLinhas, type DiffDeLinhas } from '../../src/lib/diff-de-linhas.ts'

/** O diff como texto, uma linha por linha do diff: `+`, `-`, ` ` ou `… n` no recolhido. */
function comoTexto(d: DiffDeLinhas): string[] {
  assert.equal(d.grandeDemais, false)
  if (d.grandeDemais) return []
  return d.trechos.flatMap((t) =>
    t.tipo === 'recolhido'
      ? [`… ${t.quantas}`]
      : t.linhas.map((l) => `${l.tipo === 'mais' ? '+' : l.tipo === 'menos' ? '-' : ' '}${l.texto}`),
  )
}

const numeradas = (n: number, prefixo = 'l') => Array.from({ length: n }, (_, i) => `${prefixo}${i + 1}`)

test('uma linha trocada no meio: sai antes de entrar, com 3 de contexto e o resto recolhido', () => {
  const antes = numeradas(20)
  const depois = [...antes]
  depois[9] = 'NOVA'
  const d = diffDeLinhas(antes.join('\n'), depois.join('\n'))
  assert.deepEqual(comoTexto(d), ['… 6', ' l7', ' l8', ' l9', '-l10', '+NOVA', ' l11', ' l12', ' l13', '… 7'])
  assert.ok(!d.grandeDemais && d.mais === 1 && d.menos === 1)
})

test('linhas acrescentadas e removidas, com os números de cada lado', () => {
  const d = diffDeLinhas('a\nb\nc\n', 'a\nc\nd\n')
  assert.deepEqual(comoTexto(d), [' a', '-b', ' c', '+d'])
  if (d.grandeDemais) return
  const linhas = d.trechos.flatMap((t) => (t.tipo === 'linhas' ? t.linhas : []))
  assert.deepEqual(
    linhas.map((l) => [l.antes, l.depois]),
    [
      [1, 1],
      [2, undefined],
      [3, 2],
      [undefined, 3],
    ],
  )
})

test('duas mudanças perto ficam num trecho só; longe, o meio igual é recolhido', () => {
  const antes = numeradas(30)
  const perto = [...antes]
  perto[4] = 'X'
  perto[8] = 'Y'
  const d1 = comoTexto(diffDeLinhas(antes.join('\n'), perto.join('\n')))
  assert.equal(d1.filter((l) => l.startsWith('…')).length, 2, 'só o começo e o fim recolhidos')
  const longe = [...antes]
  longe[2] = 'X'
  longe[25] = 'Y'
  const d2 = comoTexto(diffDeLinhas(antes.join('\n'), longe.join('\n')))
  assert.ok(d2.includes('… 16'), `o meio recolhido: ${d2.join(' | ')}`)
})

test('textos iguais não têm mudança; arquivo novo é todo +; a quebra final não conta como linha', () => {
  const igual = diffDeLinhas('a\nb\nc\nd\ne\n', 'a\nb\nc\nd\ne\n')
  assert.ok(!igual.grandeDemais)
  if (!igual.grandeDemais) {
    assert.equal(igual.mais + igual.menos, 0)
    assert.deepEqual(igual.trechos, [{ tipo: 'recolhido', quantas: 5 }])
  }
  assert.deepEqual(comoTexto(diffDeLinhas('', 'x\ny\n')), ['+x', '+y'])
  assert.deepEqual(comoTexto(diffDeLinhas('x\ny', 'x\ny\n')), ['… 2'])
})

test('acima do teto no miolo que difere é grande demais; o começo e o fim iguais não contam', () => {
  const grande = numeradas(MAX_LINHAS_DO_DIFF + 1, 'a').join('\n')
  const outro = numeradas(MAX_LINHAS_DO_DIFF + 1, 'b').join('\n')
  assert.deepEqual(diffDeLinhas(grande, outro), { grandeDemais: true })
  // Um arquivo enorme com uma linha trocada continua comparável.
  const linhas = numeradas(MAX_LINHAS_DO_DIFF * 3)
  const trocado = [...linhas]
  trocado[3000] = 'MUDOU'
  const d = diffDeLinhas(linhas.join('\n'), trocado.join('\n'))
  assert.ok(!d.grandeDemais && d.mais === 1 && d.menos === 1)
})
