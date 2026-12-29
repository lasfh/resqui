import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Language } from '../../src/lib/highlight.ts'
import {
  criarRealcador,
  MAX_LINHA_REALCADA,
  type LinhaRealcada,
} from '../../src/lib/highlight-linhas.ts'
import { aleatorio, pares, porLinha, SCRIPT_POSTMAN } from './apoio.ts'

/** O que um realçador novo, sem passada anterior, faria com o texto. */
function doZero(texto: string, language: Language) {
  return porLinha(texto, language).linhas
}

/** Confere que a passada incremental chegou ao mesmo resultado que a do zero. */
function confere(linhas: LinhaRealcada[], texto: string, language: Language) {
  assert.deepEqual(
    linhas.map((l) => l.texto),
    texto.split('\n'),
  )
  assert.deepEqual(
    linhas.map((l) => pares(l.tokens)),
    doZero(texto, language),
  )
  const ids = new Set(linhas.map((l) => l.id))
  assert.equal(ids.size, linhas.length, 'cada linha tem identidade própria')
}

test('realçador: o mesmo texto devolve a mesma lista', () => {
  const r = criarRealcador('javascript')
  const a = r.atualizar(SCRIPT_POSTMAN)
  assert.equal(r.atualizar(SCRIPT_POSTMAN), a)
  confere(a, SCRIPT_POSTMAN, 'javascript')
})

test('realçador: editar uma linha refaz só ela', () => {
  const r = criarRealcador('javascript')
  const antes = r.atualizar(SCRIPT_POSTMAN)
  const texto = SCRIPT_POSTMAN.replace('status 200', 'status 201')
  const depois = r.atualizar(texto)
  confere(depois, texto, 'javascript')
  const novas = depois.filter((l, i) => l !== antes[i])
  assert.equal(novas.length, 1)
  assert.equal(novas[0].texto, 'pm.test("status 201", function () {')
  // A linha editada herda a identidade da que substituiu.
  assert.equal(novas[0].id, antes[depois.indexOf(novas[0])].id)
})

test('realçador: inserir uma linha no topo preserva as de baixo como objetos', () => {
  const r = criarRealcador('json')
  const texto = '{\n  "a": 1,\n  "b": 2\n}'
  const antes = r.atualizar(texto)
  const depois = r.atualizar(`// novo\n${texto}`)
  assert.equal(depois.length, antes.length + 1)
  for (let i = 0; i < antes.length; i++) assert.equal(depois[i + 1], antes[i])
})

test('realçador: abrir um comentário de bloco recolore as linhas de baixo, e fechar devolve', () => {
  const r = criarRealcador('javascript')
  const texto = 'a = 1\nb = 2\nc = 3'
  const original = r.atualizar(texto)
  const aberto = r.atualizar(`/*${texto}`)
  confere(aberto, `/*${texto}`, 'javascript')
  assert.ok(aberto.every((l) => l.tokens.every((t) => t.type === 'comment')))
  const fechado = r.atualizar(texto)
  confere(fechado, texto, 'javascript')
  // A identidade sobrevive à ida e volta, então quem desenha reconhece as linhas.
  assert.deepEqual(
    fechado.map((l) => l.id),
    original.map((l) => l.id),
  )
})

test('realçador: linha longa demais fica sem cor, e as outras seguem coloridas', () => {
  const r = criarRealcador('json')
  const longa = `"${'x'.repeat(MAX_LINHA_REALCADA)}"`
  const linhas = r.atualizar(`{"a": 1}\n${longa}\n{"b": 2}`)
  assert.deepEqual(pares(linhas[1].tokens), [[longa, 'plain']])
  assert.equal(linhas[2].tokens[1].type, 'key')
})

test('realçador: fuzz de edições aleatórias bate com a tokenização do zero', () => {
  const sorteio = aleatorio(2026)
  const pedacos = ['\n', '/*', '*/', '`', '${', '}', '"', "'", '//', 'pm.test(', ')', ' ', 'x', '/re/', '\\']
  for (const language of ['javascript', 'graphql', 'xml', 'json'] as const) {
    const r = criarRealcador(language)
    let texto = SCRIPT_POSTMAN
    for (let passo = 0; passo < 200; passo++) {
      const de = Math.floor(sorteio() * (texto.length + 1))
      const ate = Math.min(texto.length, de + Math.floor(sorteio() * 6))
      const novo = sorteio() < 0.3 ? '' : pedacos[Math.floor(sorteio() * pedacos.length)]
      texto = texto.slice(0, de) + novo + texto.slice(ate)
      confere(r.atualizar(texto), texto, language)
    }
  }
})

test('realçador: 5.000 linhas — uma tecla refaz poucas linhas e não trava', () => {
  const r = criarRealcador('javascript')
  const bloco = SCRIPT_POSTMAN.trimEnd()
  const vezes = Math.ceil(5000 / bloco.split('\n').length)
  const grande = Array.from({ length: vezes }, () => bloco).join('\n').split('\n').slice(0, 5000).join('\n')
  const antes = r.atualizar(grande)
  assert.equal(antes.length, 5000)

  // Uma letra no meio do arquivo, como quem digita.
  const meio = grande.indexOf('\n', grande.length / 2) + 1
  const comTecla = `${grande.slice(0, meio)}x${grande.slice(meio)}`
  const inicio = performance.now()
  const depois = r.atualizar(comTecla)
  const gasto = performance.now() - inicio
  confere(depois, comTecla, 'javascript')

  const refeitas = depois.filter((l, i) => l !== antes[i]).length
  assert.equal(refeitas, 1)
  // Folga grande para não falhar em máquina lenta: o que se quer pegar aqui é
  // uma regressão para "retokeniza tudo", que custa ordens de grandeza a mais.
  assert.ok(gasto < 100, `uma tecla levou ${gasto.toFixed(1)} ms`)

  // Agrupar de novo só cria o grupo onde a linha mudou.
  const gruposAntes = r.agrupar(antes)
  const gruposDepois = r.agrupar(depois)
  assert.equal(gruposDepois.length, gruposAntes.length)
  const gruposNovos = gruposDepois.filter((g, i) => g !== gruposAntes[i])
  assert.equal(gruposNovos.length, 1)
  assert.deepEqual(
    gruposDepois.flatMap((g) => g.linhas),
    depois,
  )
})

test('realçador: abrir um template no topo de 5.000 linhas não estoura', () => {
  const r = criarRealcador('javascript')
  const grande = Array.from({ length: 5000 }, (_, i) => `const v${i} = pm.variables.get("v${i}") / 2`).join('\n')
  r.atualizar(grande)
  // Uma crase no topo faz do arquivo inteiro um template: todas mudam de cor.
  const comCrase = `\`${grande}`
  const depois = r.atualizar(comCrase)
  confere(depois, comCrase, 'javascript')
  assert.ok(depois.slice(1).every((l) => l.tokens.every((t) => t.type === 'string')))
})
