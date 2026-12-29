import assert from 'node:assert/strict'
import { test } from 'node:test'
import { VARIAVEIS_DINAMICAS } from '../../src/lib/dynamic-vars.ts'
import type { KeyValue } from '../../src/lib/types.ts'
import { trechoAberto, variaveisEmVigor } from '../../src/lib/variables.ts'

const kv = (key: string, value: string, extra: Partial<KeyValue> = {}): KeyValue => ({
  key,
  value,
  enabled: true,
  ...extra,
})

test('variaveisEmVigor: o escopo mais estreito vence', () => {
  const emVigor = variaveisEmVigor({
    globais: [kv('a', 'global'), kv('b', 'global'), kv('c', 'global'), kv('d', 'global'), kv('e', 'global')],
    colecao: [kv('b', 'coleção'), kv('c', 'coleção'), kv('d', 'coleção'), kv('e', 'coleção')],
    ambiente: [kv('c', 'ambiente'), kv('d', 'ambiente'), kv('e', 'ambiente')],
    dados: [kv('d', 'dados'), kv('e', 'dados')],
    locais: [kv('e', 'local')],
  })

  // local > dados > ambiente > coleção > global, a mesma ordem do servidor.
  assert.deepEqual(emVigor, [
    { name: 'a', value: 'global', origin: 'global' },
    { name: 'b', value: 'coleção', origin: 'coleção' },
    { name: 'c', value: 'ambiente', origin: 'ambiente' },
    { name: 'd', value: 'dados', origin: 'dados' },
    { name: 'e', value: 'local', origin: 'local' },
  ])
})

test('variaveisEmVigor: escopo ausente é escopo vazio', () => {
  assert.deepEqual(variaveisEmVigor({}), [])
  assert.deepEqual(variaveisEmVigor({ colecao: [kv('base', 'h')] }), [
    { name: 'base', value: 'h', origin: 'coleção' },
  ])
})

test('variaveisEmVigor: linha desligada ou sem nome não existe', () => {
  const emVigor = variaveisEmVigor({
    colecao: [kv('token', 'da coleção'), kv('', 'sem nome'), kv('   ', 'só espaço')],
    // Desligada no ambiente, a variável da coleção continua valendo.
    ambiente: [kv('token', 'do ambiente', { enabled: false })],
  })
  assert.deepEqual(emVigor, [{ name: 'token', value: 'da coleção', origin: 'coleção' }])
})

test('variaveisEmVigor: entre duplicatas ligadas num escopo vale a última', () => {
  const emVigor = variaveisEmVigor({
    ambiente: [kv('url', 'primeira'), kv('url', 'segunda'), kv('url', 'desligada', { enabled: false })],
  })
  assert.deepEqual(emVigor, [{ name: 'url', value: 'segunda', origin: 'ambiente' }])
})

test('variaveisEmVigor: sai em ordem alfabética, qualquer que seja o escopo', () => {
  const emVigor = variaveisEmVigor({
    globais: [kv('zeta', '1')],
    colecao: [kv('beta', '2'), kv('Alfa', '3')],
    ambiente: [kv('gama', '4')],
  })
  assert.deepEqual(
    emVigor.map((v) => v.name),
    ['Alfa', 'beta', 'gama', 'zeta'],
  )
})

test('variaveisEmVigor: leva adiante a marca de segredo de quem venceu', () => {
  const emVigor = variaveisEmVigor({
    colecao: [kv('senha', 'aberta'), kv('chave', 'k', { secret: true })],
    ambiente: [kv('senha', 'fechada', { secret: true }), kv('chave', 'k2')],
  })
  assert.deepEqual(emVigor, [
    // A do ambiente venceu sem a marca: o valor em vigor não é segredo.
    { name: 'chave', value: 'k2', origin: 'ambiente' },
    { name: 'senha', value: 'fechada', origin: 'ambiente', secret: true },
  ])
})

test('variaveisEmVigor: uma variável do usuário pode ter nome de dinâmica', () => {
  // Quem define `$guid` vence a dinâmica de mesmo nome, como no Postman.
  const emVigor = variaveisEmVigor({ colecao: [kv('$guid', 'fixo')] })
  assert.deepEqual(emVigor, [{ name: '$guid', value: 'fixo', origin: 'coleção' }])
})

test('as variáveis dinâmicas são as 118 do Postman, sem repetição', () => {
  assert.equal(VARIAVEIS_DINAMICAS.length, 118)
  assert.equal(new Set(VARIAVEIS_DINAMICAS).size, 118)
  for (const nome of VARIAVEIS_DINAMICAS) {
    assert.match(nome, /^\$[A-Za-z0-9]+$/, `${nome} precisa começar com $ e não ter espaço`)
  }
  // Diferenciam maiúsculas: estes dois pares pegam um erro de digitação comum.
  for (const nome of ['$guid', '$timestamp', '$isoTimestamp', '$randomUUID', '$randomIP', '$randomIPV6']) {
    assert.ok(VARIAVEIS_DINAMICAS.includes(nome), `falta ${nome}`)
  }
  assert.equal(VARIAVEIS_DINAMICAS.includes('$randomIp'), false)
})

test('trechoAberto delimita a variável sob o cursor', async (t) => {
  // `|` marca o cursor; ele é tirado do texto antes da chamada.
  const casos: { nome: string; texto: string; esperado: { trocar: string; termo: string } | null }[] = [
    { nome: 'sem chaves', texto: 'https://x.test/a|', esperado: null },
    { nome: 'acabou de abrir', texto: 'h/{{|', esperado: { trocar: '{{', termo: '' } },
    { nome: 'escrevendo o nome', texto: 'h/{{ba|', esperado: { trocar: '{{ba', termo: 'ba' } },
    {
      nome: 'cursor no meio de uma já fechada',
      texto: '{{base_|URL}}/x',
      // O trecho vai até depois do `}}`: trocar só até o cursor deixaria `URL}}` para trás.
      esperado: { trocar: '{{base_URL}}', termo: 'base_URL' },
    },
    { nome: 'cursor depois de uma fechada', texto: '{{base}}/x|', esperado: null },
    { nome: 'cursor logo depois do fecho', texto: '{{base}}|', esperado: null },
    {
      nome: 'segunda variável aberta depois de uma fechada',
      texto: '{{a}}/{{b|',
      esperado: { trocar: '{{b', termo: 'b' },
    },
    {
      nome: 'aberta antes de outra já fechada',
      texto: '{{no|vo {{outra}}',
      // O `}}` adiante é da outra variável, e não fecha esta.
      esperado: { trocar: '{{no', termo: 'no' },
    },
    { nome: 'nome não atravessa linha', texto: '{{a\nb|', esperado: null },
    {
      nome: 'fecho em outra linha não vale',
      texto: '{{a|\n}}',
      esperado: { trocar: '{{a', termo: 'a' },
    },
    {
      nome: 'espaços fazem parte do termo',
      texto: '{{ nome |}}',
      esperado: { trocar: '{{ nome }}', termo: ' nome ' },
    },
  ]

  for (const caso of casos) {
    await t.test(caso.nome, () => {
      const caret = caso.texto.indexOf('|')
      const texto = caso.texto.replace('|', '')
      const trecho = trechoAberto(texto, caret)

      if (caso.esperado === null) {
        assert.equal(trecho, null)
        return
      }
      assert.ok(trecho, 'esperava um trecho aberto')
      assert.equal(texto.slice(trecho.inicio, trecho.fim), caso.esperado.trocar)
      assert.equal(trecho.termo, caso.esperado.termo)
    })
  }
})
