// A lógica pura que liga as trilhas da interface ao workspace: herança de
// autenticação pela árvore, a aba da resposta que acompanha cada execução, as
// marcas de erro no editor de scripts, o cURL colado na URL e a requisição
// devolvida pelas rotas de exemplos.
import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import { resolverHeranca } from '../../src/lib/auth-fields.ts'
import { api, avisosDoHeader, semOrigem } from '../../src/lib/api.ts'
import { camposDoCurl } from '../../src/lib/curl-colado.ts'
import { cadeiaDePastas, niveisDeAuth, pastasDaArvore } from '../../src/lib/heranca.ts'
import {
  barradaPeloScript,
  erroForaDaRequisicao,
  errosDoScriptDaRequisicao,
  errosDoScriptDoDono,
  primeiraAba,
  proximaAba,
} from '../../src/lib/resposta-da-aba.ts'
import { REQUEST_SECTIONS, colecaoConfiavel, overrideCount } from '../../src/lib/types.ts'
import type { ResponseModel, TreeNode } from '../../src/lib/types.ts'
import { secaoValida, type Tab } from '../../src/lib/tabs.ts'
import {
  aplicarRequisicaoDoServidor,
  avisosComoTexto,
} from '../../src/hooks/workspace/requisicao-do-servidor.ts'
import { requisicao } from '../lib/apoio.ts'

const fetchOriginal = globalThis.fetch

afterEach(() => {
  globalThis.fetch = fetchOriginal
})

function pasta(id: string, children: TreeNode[] = [], parentId: string | null = null): TreeNode {
  return { id, type: 'folder', name: id, parentId, position: 0, children }
}

function req(id: string, parentId: string | null): TreeNode {
  return { id, type: 'request', name: id, method: 'GET', parentId, position: 0 }
}

const arvore: TreeNode[] = [
  pasta('pedidos', [pasta('admin', [req('r1', 'admin')], 'pedidos'), req('r2', 'pedidos')]),
  pasta('vazia'),
  req('r3', null),
]

function resposta(campos: Partial<ResponseModel> = {}): ResponseModel {
  return {
    status: 200,
    statusText: '200 OK',
    headers: {},
    body: '',
    bodyBase64: false,
    size: 0,
    durationMs: 1,
    contentType: 'application/json',
    request: { method: 'GET', url: 'https://api.exemplo.test', headers: {} },
    ...campos,
  }
}

test('cadeiaDePastas sobe da pasta até a raiz, e null para pasta fora da árvore', () => {
  assert.deepEqual(cadeiaDePastas(arvore, 'admin'), ['admin', 'pedidos'])
  assert.deepEqual(cadeiaDePastas(arvore, 'pedidos'), ['pedidos'])
  assert.deepEqual(cadeiaDePastas(arvore, null), [])
  assert.deepEqual(cadeiaDePastas(arvore, undefined), [])
  assert.equal(cadeiaDePastas(arvore, 'de-outra-colecao'), null)
  // Uma requisição não é pasta: o id dela não serve de ponto de partida.
  assert.equal(cadeiaDePastas(arvore, 'r1'), null)
})

test('niveisDeAuth monta a herança da pasta mais próxima até a coleção', () => {
  const colecao = { name: 'Loja', auth: { type: 'bearer' as const } }
  const pastas = [
    { name: 'admin', auth: { type: 'inherit' as const } },
    { name: 'pedidos', auth: { type: 'basic' as const } },
  ]
  assert.deepEqual(resolverHeranca(niveisDeAuth(pastas, colecao)), {
    origem: 'pasta',
    nome: 'pedidos',
    type: 'basic',
  })
  // Sem pasta que defina, vale a coleção; pasta sem auth gravada conta como herdar.
  assert.deepEqual(resolverHeranca(niveisDeAuth([{ name: 'antiga' }], colecao)), {
    origem: 'coleção',
    nome: 'Loja',
    type: 'bearer',
  })
  assert.equal(resolverHeranca(niveisDeAuth([], { name: 'Loja', auth: { type: 'inherit' } })), null)
})

test('pastasDaArvore lê o authType da árvore, e null quando o campo falta', () => {
  const comAuth: TreeNode[] = [
    {
      ...pasta('pedidos'),
      authType: 'basic',
      children: [{ ...pasta('admin', [req('r1', 'admin')], 'pedidos'), authType: 'inherit' }],
    },
  ]
  const cadeia = cadeiaDePastas(comAuth, 'admin')
  assert.deepEqual(cadeia, ['admin', 'pedidos'])
  const pastas = pastasDaArvore(comAuth, cadeia ?? [])
  assert.deepEqual(pastas, [
    { name: 'admin', auth: { type: 'inherit' } },
    { name: 'pedidos', auth: { type: 'basic' } },
  ])
  assert.deepEqual(resolverHeranca(niveisDeAuth(pastas ?? [], { name: 'Loja', auth: { type: 'bearer' } })), {
    origem: 'pasta',
    nome: 'pedidos',
    type: 'basic',
  })
  // Servidor antigo, sem o campo: a ausência não vira "herdar"; quem chama
  // busca as pastas.
  assert.equal(pastasDaArvore(arvore, ['admin', 'pedidos']), null)
  assert.equal(pastasDaArvore(comAuth, ['nao-existe']), null)
  assert.deepEqual(pastasDaArvore(comAuth, []), [])
})

test('REQUEST_SECTIONS tem as seções novas, e a bancada as aceita', () => {
  for (const secao of ['scripts', 'examples', 'docs']) {
    assert.ok((REQUEST_SECTIONS as readonly string[]).includes(secao), secao)
    assert.equal(secaoValida(secao), secao)
  }
})

test('colecaoConfiavel: só a origem vazia é confiável', () => {
  assert.equal(colecaoConfiavel({}), true)
  assert.equal(colecaoConfiavel({ origin: '' }), true)
  assert.equal(colecaoConfiavel({ origin: 'mcp' }), false)
  // Uma origem desconhecida erra para o lado seguro, como no servidor.
  assert.equal(colecaoConfiavel({ origin: 'futuro' }), false)
  assert.equal(colecaoConfiavel(null), true)
})

test('semOrigem tira a origem do PUT e deixa o resto', () => {
  const corpo = semOrigem({ name: 'Loja', origin: 'mcp', variables: [] })
  assert.deepEqual(corpo, { name: 'Loja', variables: [] })
})

test('api.collections.update nunca manda origin, e trust usa a rota própria', async () => {
  const chamadas: { url: string; init?: RequestInit }[] = []
  globalThis.fetch = (async (url: string, init?: RequestInit) => {
    chamadas.push({ url, init })
    return new Response(JSON.stringify({ id: 'c1', name: 'Loja' }), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    })
  }) as typeof fetch

  await api.collections.update('c1', { name: 'Loja', origin: '' })
  await api.collections.trust('c1')

  assert.equal(chamadas[0].url, '/api/collections/c1')
  assert.equal(chamadas[0].init?.method, 'PUT')
  assert.deepEqual(JSON.parse(String(chamadas[0].init?.body)), { name: 'Loja' })
  assert.equal(chamadas[1].url, '/api/collections/c1/trust')
  assert.equal(chamadas[1].init?.method, 'POST')
  assert.equal(chamadas[1].init?.body, undefined)
})

test('patchVariables vai pelo PATCH de coleção e de ambiente, só com as chaves', async () => {
  const chamadas: { url: string; init?: RequestInit }[] = []
  globalThis.fetch = (async (url: string, init?: RequestInit) => {
    chamadas.push({ url, init })
    return new Response(JSON.stringify({ name: 'x', variables: [] }), { status: 200 })
  }) as typeof fetch

  const linha = [{ key: 'token', value: 'abc', enabled: true }]
  await api.collections.patchVariables('c1', linha)
  await api.environments.patchVariables('e1', linha)

  assert.deepEqual(
    chamadas.map((c) => [c.init?.method, c.url]),
    [
      ['PATCH', '/api/collections/c1/variables'],
      ['PATCH', '/api/environments/e1/variables'],
    ],
  )
  assert.deepEqual(JSON.parse(String(chamadas[0].init?.body)), { variables: linha })
})

test('avisosDoHeader lê a lista do servidor e ignora o que não entende', () => {
  assert.deepEqual(avisosDoHeader(null), [])
  assert.deepEqual(avisosDoHeader(''), [])
  assert.deepEqual(avisosDoHeader('não é json'), [])
  assert.deepEqual(avisosDoHeader('{"code":"x"}'), [])
  assert.deepEqual(
    avisosDoHeader(
      JSON.stringify([
        { code: 'example.truncated', path: 'examples[2]', message: 'corpo cortado' },
        { code: 'sem-mensagem' },
        'frase solta',
        { message: 'sem código' },
      ]),
    ),
    [
      { code: 'example.truncated', path: 'examples[2]', message: 'corpo cortado' },
      { code: '', message: 'sem código' },
    ],
  )
})

test('updateComAvisos devolve a requisição e os avisos do header', async () => {
  globalThis.fetch = (async () =>
    new Response(JSON.stringify(requisicao()), {
      status: 200,
      headers: {
        'Content-Type': 'application/json',
        'X-Resqui-Warnings': JSON.stringify([{ code: 'example.truncated', message: 'cortado' }]),
      },
    })) as typeof fetch

  const r = await api.requests.updateComAvisos('req-1', { name: 'x' })
  assert.equal(r.dados.id, 'req-1')
  assert.deepEqual(r.avisos, [{ code: 'example.truncated', message: 'cortado' }])
  assert.equal(avisosComoTexto(r.avisos), 'cortado')
  assert.equal(avisosComoTexto([]), null)
  assert.equal(
    avisosComoTexto([{ code: 'a', path: 'examples[0]', message: 'um' }, { code: 'b', message: 'dois' }]),
    'examples[0]: um dois',
  )
})

test('aplicarRequisicaoDoServidor troca a cópia salva e só os exemplos do rascunho', () => {
  const salva = requisicao()
  const rascunho = { ...salva, name: 'Editado sem salvar' }
  const aba: Tab = { id: salva.id, draft: rascunho, saved: salva, response: null, running: false, section: 'examples' }
  const exemplo = { id: 'ex-1', name: '200 OK', status: 200, headers: [] }
  const doServidor = { ...salva, examples: [exemplo], updatedAt: '2026-02-01T00:00:00Z' }

  const nova = aplicarRequisicaoDoServidor(aba, doServidor)
  assert.equal(nova.saved, doServidor)
  assert.equal(nova.draft.name, 'Editado sem salvar')
  assert.deepEqual(nova.draft.examples, [exemplo])
  assert.equal(nova.section, 'examples')

  // Outra aba não muda, nem de identidade.
  const outra: Tab = { ...aba, id: 'req-2', draft: { ...rascunho, id: 'req-2' } }
  assert.equal(aplicarRequisicaoDoServidor(outra, doServidor), outra)
})

test('proximaAba mantém a aba aberta quando ela existe na resposta nova', () => {
  const extras = ['tests', 'console']
  assert.equal(proximaAba(undefined, resposta(), extras), 'body')
  assert.equal(proximaAba('headers', resposta(), extras), 'headers')
  assert.equal(proximaAba('console', resposta(), extras), 'console')
  // O corpo não existe numa resposta em fluxo: cai na primeira dela.
  assert.equal(proximaAba('body', resposta({ stream: true }), extras), 'events')
  assert.equal(proximaAba('events', resposta({ webSocket: true }), extras), 'messages')
  // Uma aba que quem monta não ofereceu também não vale.
  assert.equal(proximaAba('tests', resposta(), []), 'body')
  assert.equal(primeiraAba(resposta({ stream: true })), 'events')
})

test('proximaAba abre os testes quando o próprio script barrou o envio', () => {
  const extras = ['tests', 'console']
  const quebrou = resposta({
    status: 0,
    statusText: '',
    script: { preRequestError: 'prerequest · requisição X: ReferenceError (linha 2, coluna 3)' },
  })
  assert.equal(barradaPeloScript(quebrou), true)
  assert.equal(proximaAba('headers', quebrou, extras), 'tests')

  const pulada = resposta({ status: 0, script: { skipped: true } })
  assert.equal(proximaAba('body', pulada, extras), 'tests')

  // Erro no script de teste não impede a resposta: fica onde estava.
  const testeQuebrou = resposta({ script: { testError: 'TypeError' } })
  assert.equal(barradaPeloScript(testeQuebrou), false)
  assert.equal(proximaAba('headers', testeQuebrou, extras), 'headers')
})

test('errosDoScriptDaRequisicao marca só o erro do script da própria requisição', () => {
  assert.equal(errosDoScriptDaRequisicao(null), undefined)
  assert.equal(errosDoScriptDaRequisicao(resposta()), undefined)

  const daRequisicao = resposta({
    script: {
      preRequestError: 'ReferenceError: x is not defined (linha 2, coluna 3)',
      preRequestErrorAt: { level: 'request', name: 'Listar', line: 2, column: 3 },
      testError: 'TypeError (linha 5, coluna 0)',
      testErrorAt: { level: 'request', name: 'Listar', line: 5, column: 0 },
    },
  })
  assert.deepEqual(errosDoScriptDaRequisicao(daRequisicao), {
    preRequest: [
      { line: 2, column: 3, message: 'ReferenceError: x is not defined (linha 2, coluna 3)' },
    ],
    test: [{ line: 5, message: 'TypeError (linha 5, coluna 0)' }],
  })

  const daPasta = resposta({
    script: {
      preRequestError: 'erro na pasta',
      preRequestErrorAt: { level: 'folder', name: 'Pedidos', line: 2, column: 3 },
    },
  })
  assert.equal(errosDoScriptDaRequisicao(daPasta), undefined)
  assert.deepEqual(erroForaDaRequisicao(daPasta, 'preRequest'), {
    level: 'folder',
    name: 'Pedidos',
    line: 2,
    column: 3,
  })
  assert.equal(erroForaDaRequisicao(daPasta, 'test'), null)
  assert.equal(erroForaDaRequisicao(daRequisicao, 'preRequest'), null)

  // Tempo esgotado não tem posição: nada a marcar.
  const semPosicao = resposta({
    script: {
      testError: 'tempo esgotado',
      testErrorAt: { level: 'request', name: 'Listar', line: 0, column: 0 },
    },
  })
  assert.equal(errosDoScriptDaRequisicao(semPosicao), undefined)
})

test('errosDoScriptDoDono marca o editor da pasta e da coleção donas do erro', () => {
  const daPasta = resposta({
    script: {
      preRequestError: 'ReferenceError (linha 2, coluna 3)',
      preRequestErrorAt: { level: 'folder', name: 'Pedidos', line: 2, column: 3 },
      testError: 'TypeError (linha 4, coluna 0)',
      testErrorAt: { level: 'collection', name: 'Loja', line: 4, column: 0 },
    },
  })
  assert.deepEqual(errosDoScriptDoDono(daPasta, 'folder', 'Pedidos'), {
    preRequest: [{ line: 2, column: 3, message: 'ReferenceError (linha 2, coluna 3)' }],
  })
  // Outra pasta da cadeia, com outro nome, não recebe a marca.
  assert.equal(errosDoScriptDoDono(daPasta, 'folder', 'Admin'), undefined)
  assert.deepEqual(errosDoScriptDoDono(daPasta, 'collection', 'Loja'), {
    test: [{ line: 4, message: 'TypeError (linha 4, coluna 0)' }],
  })
  // O editor da requisição não marca o erro que veio de cima.
  assert.equal(errosDoScriptDoDono(daPasta, 'request'), undefined)
  assert.equal(errosDoScriptDaRequisicao(daPasta), undefined)
})

test('camposDoCurl troca o envio e preserva o que o cURL não diz', () => {
  const atual = requisicao({
    auth: { type: 'bearer', token: '{{token}}' },
    pathVariables: [{ key: 'id', value: '42', enabled: true }],
    options: { timeoutSeconds: 5 },
  })
  const vindo = {
    method: 'POST',
    url: 'https://api.exemplo.test/pedidos/:id?expand=itens',
    headers: [{ key: 'Content-Type', value: 'application/json', enabled: true }],
    body: { mode: 'raw' as const, raw: '{"a":1}', rawType: 'json' as const },
    auth: { type: 'none' as const },
    // O servidor manda o objeto vazio quando o comando não traz opção nenhuma.
    options: {},
  }
  const campos = camposDoCurl(atual, vindo)
  assert.equal(campos.method, 'POST')
  assert.equal(campos.url, 'https://api.exemplo.test/pedidos/:id?expand=itens')
  assert.deepEqual(campos.query, [{ key: 'expand', value: 'itens', enabled: true }])
  // A variável de caminho que já tinha valor sobrevive à URL nova.
  assert.deepEqual(campos.pathVariables?.map((p) => [p.key, p.value]), [['id', '42']])
  assert.equal(campos.body?.mode, 'raw')
  // O comando sem autenticação não apaga a da aba.
  assert.equal('auth' in campos, false)
  assert.equal('name' in campos, false)
  assert.equal('scripts' in campos, false)
  // Nem o comando sem opção de execução mexe nas da aba.
  assert.equal('options' in campos, false)

  const comBasic = camposDoCurl(atual, {
    url: 'https://x.test',
    auth: { type: 'basic', username: 'ana', password: 's' },
  })
  assert.equal(comBasic.auth?.type, 'basic')
  assert.equal(comBasic.method, 'GET')
  assert.deepEqual(comBasic.body, { mode: 'none' })
  assert.equal('options' in comBasic, false)
})

test('camposDoCurl aplica as opções que o comando traz por cima das da aba', () => {
  // curl --http3-only -k https://x.test
  const vindo = {
    url: 'https://x.test',
    options: { httpVersion: 'http3' as const, skipTlsVerify: true },
  }
  const atual = requisicao({ options: { timeoutSeconds: 5 } })
  const { options } = camposDoCurl(atual, vindo)
  assert.deepEqual(options, { timeoutSeconds: 5, httpVersion: 'http3', skipTlsVerify: true })
  // É o que o contador da aba Opções mostra.
  assert.equal(overrideCount(options), 3)
  // A aba não muda por baixo: quem a troca é o workspace.
  assert.deepEqual(atual.options, { timeoutSeconds: 5 })

  // No campo que os dois dizem, vale o comando.
  const trocada = camposDoCurl(requisicao({ options: { httpVersion: 'http2' } }), vindo)
  assert.deepEqual(trocada.options, { httpVersion: 'http3', skipTlsVerify: true })
})
