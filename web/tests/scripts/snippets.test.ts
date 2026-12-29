import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  completarMembro,
  inserirTrecho,
  membrosPm,
  nomeDe,
  sugestoesPm,
  trechosAgrupados,
  trechosProntos,
  type EdicaoDeTrecho,
} from '../../src/lib/script-snippets.ts'

/**
 * Aplica a edição ao texto e marca o cursor com `|`, no mesmo molde dos testes
 * dos comandos do editor: conferir o texto inteiro é mais legível que posições.
 */
function aplicada(valor: string, edicao: EdicaoDeTrecho): string {
  const texto = valor.slice(0, edicao.de) + edicao.texto + valor.slice(edicao.ate)
  const [cursor] = edicao.selecao
  return `${texto.slice(0, cursor)}|${texto.slice(cursor)}`
}

/** Lê um texto com o cursor marcado por `|` ou a seleção por `«»`. */
function marcado(texto: string): { valor: string; inicio: number; fim: number } {
  const cursor = texto.indexOf('|')
  if (cursor !== -1) return { valor: texto.replace('|', ''), inicio: cursor, fim: cursor }
  const de = texto.indexOf('«')
  const ate = texto.indexOf('»') - 1
  return { valor: texto.replace('«', '').replace('»', ''), inicio: de, fim: ate }
}

function inserir(texto: string, codigo: string): string {
  const { valor, inicio, fim } = marcado(texto)
  return aplicada(valor, inserirTrecho(valor, inicio, fim, codigo))
}

test('inserirTrecho põe o trecho em linhas próprias e o cursor no fim', () => {
  const casos: [nome: string, antes: string, codigo: string, depois: string][] = [
    ['editor vazio', '|', 'a()\nb()', 'a()\nb()|'],
    ['linha vazia no meio', 'x()\n|\ny()', 'a()', 'x()\na()|\ny()'],
    ['depois de código na mesma linha', 'x()|', 'a()', 'x()\na()|'],
    ['antes de código na mesma linha', '|x()', 'a()', 'a()|\nx()'],
    ['no meio de uma linha', 'x(|)', 'a()', 'x(\na()|\n)'],
    ['troca a seleção', 'x(«abc»)', 'a()', 'x(\na()|\n)'],
    ['seleção da linha inteira', '«x()»', 'a()', 'a()|'],
    ['tira a quebra do fim do trecho', '|', 'a()\n\n', 'a()|'],
  ]
  for (const [nome, antes, codigo, depois] of casos) {
    assert.equal(inserir(antes, codigo), depois, nome)
  }
})

test('inserirTrecho leva o recuo da linha para as linhas do trecho', () => {
  assert.equal(
    inserir('if (x) {\n  |\n}', 'pm.test(1, () => {\n  ok()\n})'),
    'if (x) {\n  pm.test(1, () => {\n    ok()\n  })|\n}',
  )
  // Depois de código recuado, o trecho começa na linha de baixo com o mesmo recuo.
  assert.equal(inserir('  x()|', 'a()\nb()'), '  x()\n  a()\n  b()|')
  // Cursor no começo de uma linha recuada vazia: a primeira linha completa o recuo.
  assert.equal(inserir('|  ', 'a()\nb()'), '  a()\n  b()|')
  // Linha em branco dentro do trecho não ganha espaços sobrando.
  assert.equal(inserir('  |', 'a()\n\nb()'), '  a()\n\n  b()|')
})

test('inserirTrecho aguenta posições fora do texto e invertidas', () => {
  assert.deepEqual(inserirTrecho('ab', 5, 9, 'x'), { de: 2, ate: 2, texto: '\nx', selecao: [4, 4] })
  const invertida = inserirTrecho('abc', 2, 1, 'x')
  assert.equal(invertida.de, 1)
  assert.equal(invertida.ate, 2)
})

test('os trechos prontos têm id único, código sem quebra no fim e fase válida', () => {
  const ids = new Set<string>()
  for (const t of trechosProntos()) {
    assert.ok(!ids.has(t.id), `id repetido: ${t.id}`)
    ids.add(t.id)
    assert.ok(t.titulo && t.descricao && t.categoria && t.codigo, t.id)
    assert.ok(!t.codigo.endsWith('\n'), t.id)
    assert.ok(['prerequest', 'test', 'ambas'].includes(t.fase), t.id)
  }
  // Os clássicos que a tarefa pede estão lá.
  for (const id of [
    'status-200',
    'corpo-contem',
    'valor-json',
    'header-presente',
    'tempo-abaixo',
    'definir-ambiente',
    'definir-colecao',
    'definir-global',
    'ler-variavel',
    'enviar-get',
    'limpar-ambiente',
    'proxima-requisicao',
  ]) {
    assert.ok(ids.has(id), id)
  }
})

test('os trechos de pós-resposta não aparecem no pré-script', () => {
  const doPre = trechosAgrupados('prerequest').flatMap((g) => g.trechos)
  assert.ok(doPre.every((t) => t.fase !== 'test'))
  assert.ok(doPre.some((t) => t.id === 'pular-requisicao'))
  const doTeste = trechosAgrupados('test').flatMap((g) => g.trechos)
  assert.ok(doTeste.every((t) => t.fase !== 'prerequest'))
  assert.ok(doTeste.some((t) => t.id === 'status-200'))
})

test('trechosAgrupados mantém a ordem das categorias e busca sem acento', () => {
  const grupos = trechosAgrupados('test')
  assert.equal(grupos[0].categoria, 'Testes da resposta')
  const categorias = grupos.map((g) => g.categoria)
  assert.equal(new Set(categorias).size, categorias.length)

  const achados = trechosAgrupados('test', 'variavel ambiente').flatMap((g) => g.trechos)
  assert.ok(achados.some((t) => t.id === 'definir-ambiente'))
  assert.ok(achados.every((t) => /ambiente/i.test(t.titulo + t.descricao + t.codigo)))

  assert.deepEqual(trechosAgrupados('test', 'nada-parecido-com-isto'), [])
  // A busca olha o código também.
  assert.ok(trechosAgrupados('test', 'responseTime').flatMap((g) => g.trechos).some((t) => t.id === 'tempo-abaixo'))
})

test('os membros de pm têm caminho único e o pai declarado', () => {
  const caminhos = new Set<string>()
  for (const m of membrosPm()) {
    assert.ok(!caminhos.has(m.caminho), `repetido: ${m.caminho}`)
    caminhos.add(m.caminho)
  }
  for (const m of membrosPm()) {
    const pai = m.caminho.slice(0, m.caminho.lastIndexOf('.'))
    if (pai === 'pm' || pai === 'console') continue
    assert.ok(caminhos.has(pai), `sem pai: ${m.caminho}`)
  }
})

/** Os nomes sugeridos com o cursor no `|`. */
function sugeridos(texto: string, fase: 'prerequest' | 'test' = 'test'): string[] | null {
  const { valor, inicio } = marcado(texto)
  const s = sugestoesPm(valor, inicio, fase)
  return s ? s.itens.map(nomeDe) : null
}

test('sugestoesPm abre depois de um ponto num caminho de pm', () => {
  assert.ok(sugeridos('pm.|')?.includes('response'))
  assert.ok(sugeridos('pm.|')?.includes('environment'))
  assert.deepEqual(sugeridos('pm.environment.se|'), ['set', 'unset'])
  assert.ok(sugeridos('const x = pm.response.|')?.includes('json'))
  assert.ok(sugeridos('pm.response.to.have.|')?.includes('status'))
  assert.ok(sugeridos('  console.|')?.includes('log'))
  // Os que começam pelo prefixo vêm antes dos que só o contêm.
  const comS = sugeridos('pm.response.to.be.s|') ?? []
  assert.equal(comS[0], 'success')
  assert.ok(comS.includes('serverError'))
})

test('sugestoesPm fica fechada onde não cabe', () => {
  assert.equal(sugeridos('p|'), null)
  assert.equal(sugeridos('pm|'), null)
  assert.equal(sugeridos('opm.|'), null)
  assert.equal(sugeridos('x.pm.|'), null)
  assert.equal(sugeridos('// pm.|'), null)
  assert.equal(sugeridos('pm.naoexiste.|'), null)
  assert.equal(sugeridos('pm.environment.xyz|'), null)
  // Nome já completo e único não precisa de lista.
  assert.equal(sugeridos('pm.environment.unset|'), null)
})

test('sugestoesPm respeita a fase', () => {
  assert.ok(!sugeridos('pm.|', 'prerequest')?.includes('response'))
  assert.ok(sugeridos('pm.execution.|', 'prerequest')?.includes('skipRequest'))
  assert.ok(!sugeridos('pm.execution.|', 'test')?.includes('skipRequest'))
  assert.equal(sugeridos('pm.response.|', 'prerequest'), null)
})

test('sugestoesPm cobre o resto do nome à direita do cursor', () => {
  const { valor, inicio } = marcado('pm.environment.se|xx(1)')
  const s = sugestoesPm(valor, inicio, 'test')
  assert.ok(s)
  assert.equal(s.inicio, 'pm.environment.'.length)
  assert.equal(s.fim, 'pm.environment.sexx'.length)
})

test('completarMembro escreve o nome e os parênteses de uma função', () => {
  const completar = (texto: string, caminho: string) => {
    const { valor, inicio } = marcado(texto)
    const s = sugestoesPm(valor, inicio, 'test')
    assert.ok(s, texto)
    const membro = membrosPm().find((m) => m.caminho === caminho)
    assert.ok(membro, caminho)
    return aplicada(valor, completarMembro(valor, s, membro))
  }
  // Com argumentos, o cursor fica dentro; sem, depois dos parênteses.
  assert.equal(completar('pm.environment.s|', 'pm.environment.set'), 'pm.environment.set(|)')
  assert.equal(completar('pm.response.j|', 'pm.response.json'), 'pm.response.json()|')
  // Objeto e valor entram só com o nome.
  assert.equal(completar('pm.res|', 'pm.response'), 'pm.response|')
  // Parêntese que já estava não é repetido.
  assert.equal(completar('pm.environment.g|(x)', 'pm.environment.get'), 'pm.environment.get(|x)')
})
