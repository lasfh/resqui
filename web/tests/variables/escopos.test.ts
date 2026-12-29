import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { definirIdioma, textosDe, type Idioma } from '../../src/i18n/index.ts'
import {
  VARIAVEIS_DINAMICAS,
  descreverDinamica,
  dinamicasConhecidas,
  dinamicasDoServidor,
} from '../../src/lib/dynamic-vars.ts'
import type { KeyValue, RequestModel, VariavelEmVigor } from '../../src/lib/types.ts'
import {
  ORIGENS,
  VALOR_ESCONDIDO,
  classificar,
  consultaDe,
  dicaDaReferencia,
  mascararForaDasReferencias,
  previa,
  quadroDeVariaveis,
  referenciasDaRequisicao,
  rotuloDaOrigem,
  rotuloDinamica,
  segmentar,
} from '../../src/lib/variables.ts'

const kv = (key: string, value: string, extra: Partial<KeyValue> = {}): KeyValue => ({
  key,
  value,
  enabled: true,
  ...extra,
})

const emVigor = (name: string, value: string, extra: Partial<VariavelEmVigor> = {}): VariavelEmVigor => ({
  name,
  value,
  origin: 'coleção',
  ...extra,
})

test('quadroDeVariaveis: a vencedora e as encobertas, da mais próxima à mais distante', () => {
  const quadro = quadroDeVariaveis({
    globais: [kv('url', 'g'), kv('so_global', '1')],
    colecao: [kv('url', 'c', { description: 'da coleção' })],
    ambiente: [kv('url', 'a', { secret: true })],
    dados: [],
    locais: [kv('url', 'l')],
  })
  assert.deepEqual(quadro, [
    { name: 'so_global', vencedora: { origin: 'global', value: '1' }, encobertas: [] },
    {
      name: 'url',
      vencedora: { origin: 'local', value: 'l' },
      encobertas: [
        { origin: 'ambiente', value: 'a', secret: true },
        { origin: 'coleção', value: 'c', description: 'da coleção' },
        { origin: 'global', value: 'g' },
      ],
    },
  ])
})

test('quadroDeVariaveis: dentro do escopo vale a última ligada; desligada e sem nome não aparecem', () => {
  const quadro = quadroDeVariaveis({
    colecao: [kv('x', 'primeira'), kv('x', 'segunda'), kv('x', 'off', { enabled: false }), kv(' ', 'v')],
    ambiente: [kv('x', 'desligada', { enabled: false })],
  })
  assert.deepEqual(quadro, [
    { name: 'x', vencedora: { origin: 'coleção', value: 'segunda' }, encobertas: [] },
  ])
})

test('os cinco escopos têm rótulo, nome e cor distintos, em todos os idiomas', async (t) => {
  assert.deepEqual(ORIGENS, ['global', 'coleção', 'ambiente', 'dados', 'local'])
  for (const idioma of ['pt-BR', 'en', 'es'] as Idioma[]) {
    await t.test(idioma, () => {
      const rotulos = [...ORIGENS.map((o) => rotuloDaOrigem(o, textosDe(idioma))), rotuloDinamica(textosDe(idioma))]
      // As dinâmicas aparecem ao lado dos escopos: a sigla delas também não pode repetir.
      assert.equal(new Set(rotulos.map((r) => r.sigla)).size, 6)
      assert.equal(new Set(rotulos.map((r) => r.nome)).size, 6)
      assert.equal(new Set(rotulos.map((r) => r.cor)).size, 6)
    })
  }
  assert.deepEqual(rotuloDaOrigem('coleção', textosDe('pt-BR')), {
    sigla: 'col',
    nome: 'Coleção',
    dica: 'Vem das variáveis da coleção',
    cor: 'bg-blue-500/15 text-blue-700 dark:text-blue-300',
  })
})

test('classificar: definida, dinâmica ou indefinida, na ordem do servidor', async (t) => {
  const conhecidas = new Set(['base', '$guid', ' host '])
  const dinamicas = new Set(['$guid', '$timestamp'])
  const casos: [string, string, ReturnType<typeof classificar>][] = [
    ['definida pelo nome exato', 'base', 'definida'],
    ['definida pelo nome aparado', ' base ', 'definida'],
    ['nome com espaços que existe assim', ' host ', 'definida'],
    ['dinâmica conhecida', '$timestamp', 'dinamica'],
    ['dinâmica com espaços', ' $timestamp ', 'dinamica'],
    // Uma variável do usuário chamada $guid vence a dinâmica.
    ['variável do usuário com nome de dinâmica', '$guid', 'definida'],
    ['$ desconhecido fica literal', '$randomIp', 'indefinida'],
    ['sem definição', 'falta', 'indefinida'],
    ['nome vazio', '', 'indefinida'],
    ['só espaços', '   ', 'indefinida'],
  ]
  for (const [nome, entrada, quer] of casos) {
    await t.test(nome, () => assert.equal(classificar(entrada, conhecidas, dinamicas), quer))
  }
})

test('previa resolve aninhadas e nunca escreve um segredo', () => {
  const variaveis = [
    emVigor('base', 'https://{{host}}/v1'),
    emVigor('host', 'api.exemplo.test'),
    emVigor('senha', 's3gr3d0', { secret: true }),
    emVigor('auth', 'Basic {{senha}}'),
  ]
  assert.equal(previa('{{base}}/x', variaveis), 'https://api.exemplo.test/v1/x')
  assert.equal(previa('{{auth}}', variaveis), `Basic ${VALOR_ESCONDIDO}`)
  assert.equal(previa('?s={{senha}}', variaveis), `?s=${VALOR_ESCONDIDO}`)
  // A dinâmica só tem valor no envio: fica literal na prévia.
  assert.equal(previa('{{$guid}}', variaveis), '{{$guid}}')
  // Quem precisa do valor de verdade (o servidor faria isso) pede sem máscara.
  assert.equal(consultaDe(variaveis, { mascararSegredos: false })('senha'), 's3gr3d0')
})

test('segmentar: a soma dos trechos é o texto, e cada marcador leva o nome', () => {
  const textos = ['', 'sem nada', '{{a}}', 'x{{ a }}y{{b}}', '{{url_{{env}}}}', '{{}}{{', '{{{a}}}']
  for (const texto of textos) {
    const trechos = segmentar(texto)
    assert.equal(trechos.map((t) => t.texto).join(''), texto, JSON.stringify(texto))
  }
  assert.deepEqual(segmentar('x{{ a }}y'), [{ texto: 'x' }, { texto: '{{ a }}', nome: ' a ' }, { texto: 'y' }])
  assert.deepEqual(segmentar('{{url_{{env}}}}'), [
    { texto: '{{url_' },
    { texto: '{{env}}', nome: 'env' },
    { texto: '}}' },
  ])
})

test('mascararForaDasReferencias mostra os nomes e esconde o resto', () => {
  const senha = 'abc{{sufixo}}xyz'
  const mascarado = mascararForaDasReferencias(senha)
  assert.equal(mascarado, '•••{{sufixo}}•••')
  assert.equal(mascarado.length, senha.length)
  assert.ok(!mascarado.includes('abc') && !mascarado.includes('xyz'))
  // Um ponto por caractere, mesmo fora do plano básico.
  assert.equal(mascararForaDasReferencias('🔑{{k}}'), '•{{k}}')
  assert.equal(mascararForaDasReferencias('sem referência'), '•'.repeat(14))
})

test('dicaDaReferencia diz valor e origem, sem revelar segredo', () => {
  const variaveis = [
    emVigor('base', '{{host}}/v1', { origin: 'ambiente' }),
    emVigor('host', 'h.test', { origin: 'global' }),
    emVigor('token', 'tk-123', { origin: 'coleção', secret: true }),
    emVigor('vazia', ''),
    emVigor('usa_token', 'Bearer {{token}}'),
  ]
  const dinamicas = new Set(['$guid'])
  const dica = (nome: string) => dicaDaReferencia(nome, variaveis, dinamicas, descreverDinamica)

  assert.equal(dica('base'), '{{base}} = h.test/v1 · ambiente')
  assert.equal(dica(' host '), '{{ host }} = h.test · global')
  assert.equal(dica('vazia'), '{{vazia}} = (vazio) · coleção')
  assert.equal(dica('token'), `{{token}} = ${VALOR_ESCONDIDO} (secreta) · coleção`)
  assert.ok(!dica('usa_token').includes('tk-123'))
  assert.match(dica('$guid'), /^\{\{\$guid\}\}: UUID v4 em minúsculas, ex\.: .+\. Gerada a cada envio\.$/)
  assert.equal(dica('$randomIp'), '{{$randomIp}} não é uma variável conhecida e será enviada como texto.')
  assert.equal(dica('falta'), '{{falta}} não está definida e será enviada como texto.')
  for (const nome of ['token', 'usa_token']) assert.ok(!dica(nome).includes('tk-123'), nome)
})

test('referenciasDaRequisicao percorre todos os lugares onde {{}} é resolvido', () => {
  const req: Pick<RequestModel, 'url' | 'headers' | 'query' | 'cookies' | 'body' | 'auth' | 'pathVariables'> = {
    url: '{{base}}/pedidos/:id',
    query: [kv('{{chave}}', '{{valor}}'), kv('off', '{{desligada}}', { enabled: false })],
    headers: [kv('X-Trace', '{{$guid}}')],
    cookies: [kv('sessao', '{{cookie}}')],
    pathVariables: [kv('id', '{{pedido}}')],
    body: { mode: 'graphql', graphql: { query: 'query { x(id: "{{gql}}") }', variables: '{"a": "{{gqlvar}}"}' } },
    auth: { type: 'oauth2', token: '{{token}}', params: { clientSecret: '{{segredo}}' } },
  }
  assert.deepEqual(referenciasDaRequisicao(req), [
    'base',
    'chave',
    'valor',
    '$guid',
    'cookie',
    'pedido',
    'gql',
    'gqlvar',
    'token',
    'segredo',
  ])
  // Campos não se emendam: o `{{a` de um com o `b}}` do outro não é marcador.
  assert.deepEqual(
    referenciasDaRequisicao({ ...req, url: 'x{{a', query: [kv('b}}', '')], headers: [], cookies: [], pathVariables: [], body: { mode: 'none' }, auth: { type: 'none' } }),
    [],
  )
})

test('dinâmicas: as 118 do Postman, cada uma com descrição', () => {
  const dinamicas = dinamicasConhecidas()
  assert.equal(dinamicas.length, 118)
  assert.deepEqual(
    VARIAVEIS_DINAMICAS,
    dinamicas.map((d) => d.name),
  )
  for (const d of dinamicas) {
    assert.ok(d.descricao.length > 3, `${d.name} sem descrição`)
    assert.ok(!d.exemplo.includes('\n'), `${d.name}: o exemplo precisa caber numa linha`)
  }
  assert.equal(new Set(dinamicas.map((d) => d.categoria)).size, 17)
  // Nem uma a mais no dicionário: descrição sem dinâmica na tabela é texto morto.
  assert.deepEqual(
    Object.keys(textosDe('pt-BR').variaveis.dinamicas.descricoes).sort(),
    [...VARIAVEIS_DINAMICAS].sort(),
  )
})

test('dinâmicas: os mesmos nomes que o servidor gera (internal/domain/variable/dynamic.go)', (t) => {
  let fonte: string
  try {
    fonte = readFileSync(new URL('../../../internal/domain/variable/dynamic.go', import.meta.url), 'utf8')
  } catch {
    t.skip('internal/domain/variable/dynamic.go não está ao alcance')
    return
  }
  const registro = fonte.slice(fonte.indexOf('var dynamicVars = map[string]generatorFunc{'))
  const fim = registro.indexOf('\n}\n')
  const nomes = [...registro.slice(0, fim).matchAll(/^\s*"([A-Za-z0-9]+)":/gm)].map((m) => `$${m[1]}`)
  assert.deepEqual([...nomes].sort(), [...VARIAVEIS_DINAMICAS].sort())
})

test('dinamicasDoServidor: vale a lista do servidor, com as descrições daqui', () => {
  const lista = dinamicasDoServidor(['$timestamp', '$guid', '$novaDoServidor', 'semCifrao'])
  assert.deepEqual(
    lista.map((d) => [d.name, d.categoria]),
    [
      ['$guid', 'comuns'],
      ['$timestamp', 'comuns'],
      ['$novaDoServidor', 'outras'],
    ],
  )
  assert.equal(descreverDinamica('$randomIp'), undefined)
  assert.equal(descreverDinamica('$randomIP')?.exemplo, '241.102.234.100')
})

test('a descrição das dinâmicas e a dica acompanham o idioma em vigor, na hora', (t) => {
  t.after(() => definirIdioma('pt-BR'))
  const variaveis = [emVigor('token', 'tk-123', { origin: 'coleção', secret: true })]
  const dinamicas = new Set(['$guid'])
  const dica = (nome: string) => dicaDaReferencia(nome, variaveis, dinamicas, descreverDinamica)

  assert.equal(descreverDinamica('$guid')?.descricao, 'UUID v4 em minúsculas')
  definirIdioma('en')
  assert.equal(descreverDinamica('$guid')?.descricao, 'Lowercase UUID v4')
  assert.equal(dinamicasDoServidor(['$novaDoServidor'])[0].descricao, 'Generated by the server on each use')
  assert.equal(dica('token'), `{{token}} = ${VALOR_ESCONDIDO} (secret) · collection`)
  assert.match(dica('$guid'), /^\{\{\$guid\}\}: Lowercase UUID v4, e\.g\., .+\. Generated on every send\.$/)
  assert.equal(dica('falta'), '{{falta}} is not defined and will be sent as text.')
  definirIdioma('es')
  assert.equal(dica('falta'), '{{falta}} no está definida y se enviará como texto.')
})
