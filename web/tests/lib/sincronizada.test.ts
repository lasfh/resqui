// Coleção sincronizada: predicado, reconciliação e mescla das abas,
// restauração da bancada (`dirty`/`changed`) e precedência de `?collection=`.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { camposDiferentes, mesmaRequisicao } from '../../src/lib/request-model.ts'
import {
  arquivoDaFonte,
  CAMPOS_DA_PESSOA,
  camposAlterados,
  camposDaBancada,
  colecaoDepoisDaRestauracao,
  mesclarComArquivo,
  rascunhoRestaurado,
  rascunhoSolto,
  reconciliarAba,
  reconciliarAbas,
  restaurarDoArquivo,
  temEdicaoLocal,
  temMudancas,
} from '../../src/lib/sincronizada.ts'
import { ehRascunho, isDirty, paraBancada, type Tab } from '../../src/lib/tabs.ts'
import { colecaoConfiavel, colecaoSomenteLeitura, type Collection, type RequestModel } from '../../src/lib/types.ts'
import { requisicao } from './apoio.ts'

/** Coleção sincronizada no formato devolvido pelo servidor. */
const sincronizada: Pick<Collection, 'source' | 'origin'> = {
  source: { key: 'file:///home/ana/api/petstore.yaml', path: 'api/petstore.yaml', syncedAt: '2026-12-14T10:00:00Z' },
}

function aba(draft: RequestModel, saved: RequestModel | null): Tab {
  return { id: draft.id, draft, saved, response: null, running: false, section: 'params' }
}

/** O id que a aba ganha se virar rascunho; nenhum teste daqui espera que vire. */
const nuncaSolta = () => assert.fail('a aba não deveria virar rascunho')

/** A requisição como veio do arquivo, numa versão. */
function doArquivo(campos: Partial<RequestModel> = {}): RequestModel {
  return requisicao({ sourceKey: 'GET /pedidos', ...campos })
}

test('colecaoSomenteLeitura: ter source é ser somente leitura, e continua confiável', () => {
  assert.equal(colecaoSomenteLeitura(sincronizada), true)
  assert.equal(colecaoSomenteLeitura({}), false)
  assert.equal(colecaoSomenteLeitura({ source: undefined }), false)
  assert.equal(colecaoSomenteLeitura(null), false)
  assert.equal(colecaoSomenteLeitura(undefined), false)
  // Sincronizada não é coleção de agente: scripts rodam e as globais entram.
  assert.equal(colecaoConfiavel(sincronizada), true)
})

test('temEdicaoLocal: só a aba de requisição salva cujo rascunho difere', () => {
  const v1 = doArquivo()
  assert.equal(temEdicaoLocal(aba(v1, v1)), false)
  assert.equal(temEdicaoLocal(aba(structuredClone(v1), v1)), false)
  assert.equal(temEdicaoLocal(aba({ ...v1, url: 'http://localhost:9000/pedidos' }, v1)), true)
  // Um rascunho nunca salvo não é de requisição nenhuma do arquivo.
  assert.equal(temEdicaoLocal(aba(requisicao({ id: 'draft:1' }), null)), false)
})

test('reconciliarAba: as seis combinações de edição local × requisição igual, mudou, sumiu', async (t) => {
  const v1 = doArquivo()
  const v2 = doArquivo({ url: 'https://api.exemplo.test/v2/pedidos', name: 'Listar pedidos (v2)' })
  const editado = { ...v1, headers: [{ key: 'X-Debug', value: '1', enabled: true }] }

  await t.test('sem edição local, requisição igual: a mesma aba', () => {
    const antes = aba(v1, v1)
    assert.equal(reconciliarAba(antes, v1, nuncaSolta), antes)
    // Cópia igual vinda do servidor: o conteúdo acompanha, sem edição local.
    const depois = reconciliarAba(antes, structuredClone(v1), nuncaSolta)
    assert.ok(depois)
    assert.equal(isDirty(depois), false)
  })

  await t.test('sem edição local, requisição mudou: acompanha o arquivo', () => {
    const depois = reconciliarAba(aba(v1, v1), v2, nuncaSolta)
    assert.ok(depois)
    assert.equal(depois.draft, v2)
    assert.equal(depois.saved, v2)
    assert.equal(isDirty(depois), false)
  })

  await t.test('sem edição local, requisição sumiu: a aba fecha', () => {
    assert.equal(reconciliarAba(aba(v1, v1), null, nuncaSolta), null)
  })

  await t.test('com edição local, requisição igual: mantém o rascunho', () => {
    const depois = reconciliarAba(aba(editado, v1), v1, nuncaSolta)
    assert.ok(depois)
    assert.deepEqual(depois.draft.headers, editado.headers)
    assert.equal(depois.saved, v1)
    assert.equal(temEdicaoLocal(depois), true)
  })

  await t.test('com edição local, requisição mudou: o que a pessoa mexeu fica, o resto acompanha o arquivo', () => {
    const movida = { ...v2, folderId: 'pasta-nova', position: 3, examples: [{ id: 'e1', name: 'ok', status: 200, headers: [] }] }
    const depois = reconciliarAba(aba(editado, v1), movida, nuncaSolta)
    assert.ok(depois)
    // O que a pessoa mexeu (os headers) fica.
    assert.deepEqual(depois.draft.headers, editado.headers)
    // O que ela não mexeu acompanha o arquivo: a URL nova, o nome novo — o
    // defeito visto no VS Code era a aba com o nome antigo e a árvore com o novo.
    assert.equal(depois.draft.url, v2.url)
    assert.equal(depois.draft.name, 'Listar pedidos (v2)')
    // E o que nem é dela: lugar na árvore e exemplos.
    assert.equal(depois.draft.folderId, 'pasta-nova')
    assert.equal(depois.draft.position, 3)
    assert.deepEqual(depois.draft.examples, movida.examples)
    assert.equal(depois.saved, movida)
    assert.equal(temEdicaoLocal(depois), true)
    assert.deepEqual(camposAlterados(depois.draft, movida), ['headers'])
    // "Restaurar do arquivo" volta para a versão nova.
    assert.equal(restaurarDoArquivo(depois).draft, movida)
  })

  await t.test('com edição local, requisição sumiu: a aba vira rascunho não salvo', () => {
    const solta = reconciliarAba({ ...aba(editado, v1), running: true }, null, () => 'draft:7')
    assert.ok(solta)
    assert.equal(solta.id, 'draft:7')
    assert.equal(solta.saved, null)
    assert.equal(solta.running, false)
    assert.equal(solta.draft.id, 'draft:7')
    // O que a pessoa preencheu fica, na mesma coleção.
    assert.deepEqual(solta.draft.headers, editado.headers)
    assert.equal(solta.draft.url, v1.url)
    assert.equal(solta.draft.collectionId, v1.collectionId)
    // O que era da requisição que saiu vai com ela.
    assert.equal(solta.draft.sourceKey, undefined)
    assert.deepEqual(solta.draft.examples, [])
  })

  await t.test('rascunho nunca salvo: fica como está', () => {
    const rascunho = aba(requisicao({ id: 'draft:2' }), null)
    assert.equal(reconciliarAba(rascunho, null, nuncaSolta), rascunho)
    assert.equal(reconciliarAba(rascunho, v2, nuncaSolta), rascunho)
  })
})

test('reconciliarAbas: só mexe nas que têm versão nova, e separa as que fecham e as que viram rascunho', () => {
  const a = doArquivo({ id: 'a' })
  const b = doArquivo({ id: 'b' })
  const c = doArquivo({ id: 'c', collectionId: 'outra' })
  const d = doArquivo({ id: 'd' })
  const dEditada = { ...d, query: [{ key: 'pagina', value: '2', enabled: true }] }
  const abas = [aba(a, a), aba(b, b), aba(c, c), aba(dEditada, d)]
  const aNova = { ...a, method: 'POST' }

  const pedidos: string[] = []
  const idDeSolta = (antigo: string) => {
    pedidos.push(antigo)
    return 'draft:3'
  }
  const novas = new Map([['a', aNova], ['b', null], ['d', null]])
  const { abas: ficam, fechadas, soltas } = reconciliarAbas(abas, novas, idDeSolta)
  assert.deepEqual(
    ficam.map((t) => t.id),
    ['a', 'c', 'draft:3'],
  )
  assert.equal(ficam[0].draft, aNova)
  // Sem entrada no mapa (outra coleção, ou leitura que falhou sem 404): intacta.
  assert.equal(ficam[1], abas[2])
  // Sem edição local, a que saiu fecha; com edição local, vira rascunho no lugar dela.
  assert.deepEqual(
    fechadas.map((t) => t.id),
    ['b'],
  )
  assert.deepEqual(soltas, [{ antes: abas[3], id: 'draft:3' }])
  assert.equal(ehRascunho(ficam[2].id), true)
  assert.deepEqual(ficam[2].draft.query, dEditada.query)
  // O id é pedido para a aba que vira rascunho, e só para ela.
  assert.deepEqual(pedidos, ['d'])
})

test('rascunhoRestaurado: dirty decide, e só numa coleção sincronizada', () => {
  const antiga = doArquivo({ url: 'https://api.exemplo.test/v1/pedidos' })
  const nova = doArquivo({ url: 'https://api.exemplo.test/v2/pedidos', examples: [{ id: 'e1', name: 'ok', status: 200, headers: [] }] })

  // Sincronizada, sem edição local (falso ou bancada sem o campo): acompanha o arquivo.
  assert.equal(rascunhoRestaurado(antiga, nova, { somenteLeitura: true, dirty: false }), nova)
  assert.equal(rascunhoRestaurado(antiga, nova, { somenteLeitura: true, dirty: undefined }), nova)
  // Sincronizada, com edição local e bancada sem `changed`: fica o guardado, com os exemplos da salva.
  const comEdicao = rascunhoRestaurado(antiga, nova, { somenteLeitura: true, dirty: true })
  assert.equal(comEdicao.url, antiga.url)
  assert.deepEqual(comEdicao.examples, nova.examples)
  // Coleção comum: sempre o guardado, como antes — `changed` não muda nada.
  assert.equal(rascunhoRestaurado(antiga, nova, { somenteLeitura: false, dirty: false }).url, antiga.url)
  const comum = rascunhoRestaurado(antiga, nova, { somenteLeitura: false, dirty: true, changed: [] })
  assert.equal(comum.url, antiga.url)
  assert.deepEqual(comum.examples, nova.examples)
})

test('rascunhoRestaurado: com changed, a versão salva relida com só os campos mexidos por cima', () => {
  // A pessoa mexeu num header; com a interface fechada, o arquivo mudou a URL e o nome.
  const guardado = doArquivo({ headers: [{ key: 'X-Debug', value: '1', enabled: true }] })
  const nova = doArquivo({ url: 'https://api.exemplo.test/v2/pedidos', name: 'Pedidos v2' })
  const restaurado = rascunhoRestaurado(guardado, nova, { somenteLeitura: true, dirty: true, changed: ['headers'] })
  assert.deepEqual(restaurado.headers, guardado.headers)
  assert.equal(restaurado.url, nova.url)
  assert.equal(restaurado.name, 'Pedidos v2')
  // O mesmo que a reconciliação com a interface aberta daria.
  const reconciliada = reconciliarAba(aba(guardado, doArquivo()), nova, nuncaSolta)
  assert.ok(reconciliada && mesmaRequisicao(reconciliada.draft, restaurado))

  // Nome de campo desconhecido, ou que a pessoa não mexe, é ignorado.
  const estranho = rascunhoRestaurado(guardado, nova, {
    somenteLeitura: true,
    dirty: true,
    changed: ['headers', 'name', 'id', '__proto__', 42],
  })
  assert.equal(estranho.name, 'Pedidos v2')
  assert.equal(estranho.id, nova.id)
  assert.deepEqual(estranho.headers, guardado.headers)

  // `changed` vazio: nada da pessoa sobra, e a aba volta sem edição local.
  assert.equal(rascunhoRestaurado(guardado, nova, { somenteLeitura: true, dirty: true, changed: [] }), nova)
})

test('rascunhoRestaurado: sem changed (bancada antiga), o nome e a descrição vêm da versão salva', () => {
  const guardado = doArquivo({ name: 'Nome velho', description: 'velha', url: 'http://localhost:9000/pedidos' })
  const nova = doArquivo({ name: 'Nome novo', description: 'nova' })
  const restaurado = rascunhoRestaurado(guardado, nova, { somenteLeitura: true, dirty: true })
  assert.equal(restaurado.name, 'Nome novo')
  assert.equal(restaurado.description, 'nova')
  assert.equal(restaurado.url, guardado.url)
  // Se só isso diferia, a aba volta sem edição local.
  const soNome = rascunhoRestaurado(doArquivo({ name: 'Nome velho' }), nova, { somenteLeitura: true, dirty: true })
  assert.equal(soNome, nova)
})

test('rascunhoRestaurado: com edição local, o lugar na árvore acompanha o arquivo, como na sincronização', () => {
  // A requisição mudou de pasta com a interface fechada: o rascunho guardado
  // traz a pasta velha, que daria a herança de auth da pasta errada.
  const antiga = doArquivo({ folderId: 'pasta-velha', position: 0, url: 'http://localhost:9000/pedidos' })
  const movida = doArquivo({ folderId: 'pasta-nova', position: 4 })
  const restaurado = rascunhoRestaurado(antiga, movida, { somenteLeitura: true, dirty: true })
  assert.equal(restaurado.url, antiga.url, 'a edição da pessoa fica')
  assert.equal(restaurado.folderId, 'pasta-nova')
  assert.equal(restaurado.position, 4)
  assert.equal(restaurado.sourceKey, movida.sourceKey)
  // O mesmo resultado que a reconciliação com a interface aberta daria.
  const reconciliada = reconciliarAba(aba(antiga, doArquivo({ folderId: 'pasta-velha' })), movida, nuncaSolta)
  assert.equal(reconciliada?.draft.folderId, restaurado.folderId)
  assert.equal(reconciliada?.draft.position, restaurado.position)

  // Coleção comum: nada muda em relação a antes — o guardado, com a pasta dele.
  const comum = rascunhoRestaurado(antiga, movida, { somenteLeitura: false, dirty: true })
  assert.equal(comum.folderId, 'pasta-velha')
})

test('paraBancada: grava dirty e changed só na aba de requisição salva com edição', () => {
  const salva = doArquivo()
  const limpa = aba(salva, salva)
  const editada = aba({ ...salva, id: 'r2', url: 'http://localhost:1/x' }, { ...salva, id: 'r2' })
  const rascunho = aba(requisicao({ id: 'draft:1', url: 'http://localhost:1/y' }), null)
  const bancada = paraBancada([limpa, editada, rascunho], 'req-1')
  assert.equal(bancada.tabs[0].dirty, undefined)
  assert.equal(bancada.tabs[0].changed, undefined)
  assert.equal(bancada.tabs[1].dirty, true)
  assert.deepEqual(bancada.tabs[1].changed, ['url'])
  assert.equal(bancada.tabs[2].dirty, undefined)
  assert.equal(bancada.tabs[2].changed, undefined)
  // Ida e volta: o que foi gravado decide a restauração.
  const nova = doArquivo({ url: 'https://api.exemplo.test/v3/pedidos' })
  assert.equal(
    rascunhoRestaurado(bancada.tabs[0].draft, nova, { somenteLeitura: true, dirty: bancada.tabs[0].dirty }),
    nova,
  )
  const restaurada = rascunhoRestaurado(bancada.tabs[1].draft, nova, {
    somenteLeitura: true,
    dirty: bancada.tabs[1].dirty,
    changed: bancada.tabs[1].changed,
  })
  assert.equal(restaurada.url, 'http://localhost:1/x')

  // Vários campos, na ordem da lista; o que só muda de forma não conta.
  const variosCampos = aba(
    { ...salva, method: 'POST', body: { mode: 'raw', raw: '{}' }, headers: [], options: {} },
    { ...salva, headers: undefined as never, options: undefined as never },
  )
  assert.deepEqual(paraBancada([variosCampos], null).tabs[0].changed, ['method', 'body'])
  // Uma ida e volta pelo JSON (o que o servidor guarda) não muda nada.
  const pelaRede = JSON.parse(JSON.stringify(paraBancada([editada], null)))
  assert.deepEqual(pelaRede.tabs[0].changed, ['url'])
  assert.equal(pelaRede.tabs[0].dirty, true)
})

test('colecaoDepoisDaRestauracao: o pedido do hospedeiro vence a aba da frente', () => {
  assert.equal(colecaoDepoisDaRestauracao(null, 'c1'), 'c1')
  assert.equal(colecaoDepoisDaRestauracao('c9', 'c1'), null)
  assert.equal(colecaoDepoisDaRestauracao('c9', undefined), null)
  assert.equal(colecaoDepoisDaRestauracao(null, undefined), null)
  assert.equal(colecaoDepoisDaRestauracao(null, ''), null)
})

test('camposDiferentes: a mesma conta de mesmaRequisicao, campo a campo', () => {
  const base = doArquivo()
  assert.deepEqual(camposDiferentes(base, base), [])
  assert.deepEqual(camposDiferentes(base, structuredClone(base)), [])
  // Identidade, lugar e datas nunca entram.
  assert.deepEqual(camposDiferentes(base, { ...base, id: 'x', folderId: 'f', position: 9, updatedAt: 'agora', sourceKey: 'K' }), [])
  // Vazio e ausente são o mesmo; ordem de chave também.
  assert.deepEqual(camposDiferentes({ ...base, scripts: {} }, { ...base, scripts: undefined }), [])
  const diferente = { ...base, name: 'Outro', url: 'http://localhost:1/', auth: { type: 'bearer' as const, params: { token: 't' } } }
  assert.deepEqual(camposDiferentes(base, diferente), ['auth', 'name', 'url'])
  const pares: [RequestModel, RequestModel][] = [
    [base, diferente],
    [base, { ...base, examples: [{ id: 'e', name: 'n', status: 200, headers: [] }] }],
    [base, { ...base, description: 'd' }],
  ]
  for (const [a, b] of pares) {
    assert.equal(camposDiferentes(a, b).length === 0, mesmaRequisicao(a, b))
  }
})

test('camposAlterados: só os campos da pessoa, na ordem da lista; nome e descrição nunca', () => {
  const base = doArquivo()
  assert.deepEqual(camposAlterados({ ...base, name: 'x', description: 'y' }, base), [])
  assert.deepEqual(
    camposAlterados({ ...base, scripts: { preRequest: 'x' }, method: 'PUT', cookies: [{ key: 'a', value: 'b', enabled: true }] }, base),
    ['method', 'cookies', 'scripts'],
  )
  assert.deepEqual([...CAMPOS_DA_PESSOA], ['method', 'url', 'headers', 'query', 'pathVariables', 'cookies', 'body', 'auth', 'options', 'scripts'])
  assert.deepEqual(camposDaBancada(undefined), null)
  assert.deepEqual(camposDaBancada('url'), null)
  assert.deepEqual(camposDaBancada(['scripts', 'url', 'x']), ['url', 'scripts'])
})

test('mesclarComArquivo: variável de caminho preenchida acompanha o parâmetro renomeado no arquivo', () => {
  // id=42 preenchido; o arquivo renomeou {id} para {petId} na mesma operação.
  const v1 = doArquivo({ name: 'getPet', url: '{{baseUrl}}/pets/:id', pathVariables: [{ key: 'id', value: '', enabled: true }] })
  const editado = { ...v1, pathVariables: [{ key: 'id', value: '42', enabled: true }] }
  const v2 = doArquivo({ name: 'Buscar pet', url: '{{baseUrl}}/pets/:petId', pathVariables: [{ key: 'petId', value: '', enabled: true }] })
  const depois = reconciliarAba(aba(editado, v1), v2, nuncaSolta)
  assert.ok(depois)
  assert.equal(depois.draft.name, 'Buscar pet')
  assert.equal(depois.draft.url, v2.url)
  assert.deepEqual(depois.draft.pathVariables, [{ key: 'petId', value: '42', enabled: true }])
})

test('mesclarComArquivo: dois parâmetros de caminho renomeados de uma vez não perdem os valores', () => {
  // A mesma operação (`GET /lojas/{}/pets/{}`): as variáveis ficam nos mesmos
  // lugares, só os nomes mudam. Casar pelo nome não acharia nenhuma das duas
  // — os valores sumiam, e a aba ficava "alterada" só pela descrição que o
  // arquivo tem e a lista refeita não tinha.
  const v1 = doArquivo({
    url: '{{baseUrl}}/lojas/:loja/pets/:id',
    pathVariables: [
      { key: 'loja', value: '', enabled: true, description: 'A loja' },
      { key: 'id', value: '', enabled: true, description: 'O pet' },
    ],
  })
  const editado = {
    ...v1,
    pathVariables: [
      { key: 'loja', value: 'centro', enabled: true, description: 'A loja' },
      { key: 'id', value: '42', enabled: true, description: 'O pet' },
    ],
  }
  const v2 = doArquivo({
    url: '{{baseUrl}}/lojas/:lojaId/pets/:petId',
    pathVariables: [
      { key: 'lojaId', value: '', enabled: true, description: 'Id da loja' },
      { key: 'petId', value: '', enabled: true, description: 'Id do pet' },
    ],
  })
  const depois = reconciliarAba(aba(editado, v1), v2, nuncaSolta)
  assert.ok(depois)
  assert.equal(depois.draft.url, v2.url)
  // O valor é da pessoa; o nome e a descrição, do arquivo.
  assert.deepEqual(depois.draft.pathVariables, [
    { key: 'lojaId', value: 'centro', enabled: true, description: 'Id da loja' },
    { key: 'petId', value: '42', enabled: true, description: 'Id do pet' },
  ])
  assert.deepEqual(camposAlterados(depois.draft, v2), ['pathVariables'])

  // Ao reabrir com a bancada gravada antes da mudança, o mesmo resultado.
  const bancada = paraBancada([aba(editado, v1)], null).tabs[0]
  const restaurado = rascunhoRestaurado(bancada.draft, v2, {
    somenteLeitura: true,
    dirty: bancada.dirty,
    changed: bancada.changed,
  })
  assert.deepEqual(restaurado.pathVariables, depois.draft.pathVariables)
})

test('mesclarComArquivo: a descrição de uma variável de caminho acompanha o arquivo, o valor fica', () => {
  const v1 = doArquivo({ url: '/pets/:id', pathVariables: [{ key: 'id', value: '1', enabled: true, description: 'velha' }] })
  const editado = { ...v1, pathVariables: [{ key: 'id', value: '42', enabled: true, description: 'velha' }] }
  const v2 = doArquivo({ url: '/pets/:id', pathVariables: [{ key: 'id', value: '7', enabled: true, description: 'nova' }] })
  const depois = reconciliarAba(aba(editado, v1), v2, nuncaSolta)
  assert.deepEqual(depois?.draft.pathVariables, [{ key: 'id', value: '42', enabled: true, description: 'nova' }])

  // Com número diferente de variáveis (operação gêmea, " #2"), casa pelo nome.
  const v3 = doArquivo({
    url: '/pets/:id/:id2',
    pathVariables: [
      { key: 'id', value: '', enabled: true },
      { key: 'id2', value: '', enabled: true },
    ],
  })
  assert.deepEqual(mesclarComArquivo(v3, editado, ['pathVariables']).pathVariables, [
    { key: 'id', value: '42', enabled: true },
    { key: 'id2', value: '', enabled: true },
  ])

  // A pessoa mexeu na URL: ela vence, e as variáveis dela vão junto.
  const comUrl = { ...editado, url: 'http://localhost:9000/pets/:id' }
  const v4 = doArquivo({ url: '{{baseUrl}}/pets/:petId', pathVariables: [{ key: 'petId', value: '', enabled: true }] })
  const mescla = mesclarComArquivo(v4, comUrl, ['url', 'pathVariables'])
  assert.equal(mescla.url, comUrl.url)
  assert.deepEqual(mescla.pathVariables, comUrl.pathVariables)

  // O arquivo passou a ter, de exemplo, o valor que a pessoa tinha posto: aba limpa.
  const alcancou = doArquivo({ url: '/pets/:id', pathVariables: [{ key: 'id', value: '42', enabled: true, description: 'nova' }] })
  assert.equal(mesclarComArquivo(alcancou, editado, ['pathVariables']), alcancou)
})

test('camposAlterados: ausente e vazio nunca contam como mexido — a aba sem edição continua acompanhando', () => {
  // A forma de cada campo como o servidor o devolve (omitido) e como a tela o
  // escreve (vazio, ou o padrão) não pode virar `changed` na bancada.
  const base = doArquivo()
  const doServidor = {
    ...base,
    headers: undefined,
    query: undefined,
    cookies: undefined,
    pathVariables: undefined,
    body: undefined,
    auth: undefined,
    options: undefined,
    scripts: undefined,
  } as unknown as RequestModel
  const naTela = {
    ...base,
    headers: [],
    query: [],
    cookies: [],
    pathVariables: [],
    body: { mode: 'none' as const, raw: '' },
    auth: { type: 'inherit' as const, params: {} },
    options: {},
    scripts: { preRequest: '', test: '' },
  } as unknown as RequestModel
  assert.deepEqual(camposAlterados(naTela, doServidor), [])
  assert.deepEqual(camposAlterados(doServidor, naTela), [])
  assert.deepEqual(paraBancada([aba(naTela, doServidor)], null).tabs[0], { id: base.id, draft: naTela, section: 'params' })
  // E a reconciliação a deixa sem edição local, acompanhando a versão nova.
  const nova = doArquivo({ name: 'Outro nome' })
  const depois = reconciliarAba(aba(naTela, doServidor), nova, nuncaSolta)
  assert.equal(depois?.draft, nova)
})

test('mesclarComArquivo: quando o arquivo alcança o que a pessoa pôs, a aba fica sem edição local', () => {
  const v1 = doArquivo()
  const editado = { ...v1, headers: [{ key: 'X-Versao', value: '2', enabled: true }] }
  const v2 = doArquivo({ headers: [{ key: 'X-Versao', value: '2', enabled: true }] })
  const depois = reconciliarAba(aba(editado, v1), v2, nuncaSolta)
  assert.ok(depois)
  assert.equal(depois.draft, v2)
  assert.equal(temEdicaoLocal(depois), false)
  // Sem campos, a própria versão nova.
  assert.equal(mesclarComArquivo(v2, editado, []), v2)
})

test('rascunhoSolto: um rascunho novo, fora da pasta e sem o que era da requisição que saiu', () => {
  const r = doArquivo({ folderId: 'pasta', position: 5, examples: [{ id: 'e', name: 'n', status: 200, headers: [] }] })
  const solto = rascunhoSolto(r, 'draft:9')
  assert.equal(solto.id, 'draft:9')
  assert.equal(solto.folderId, null)
  assert.equal(solto.position, 0)
  assert.equal('sourceKey' in solto, false)
  assert.deepEqual(solto.examples, [])
  assert.equal(solto.url, r.url)
  assert.equal(solto.collectionId, r.collectionId)
})

test('aviso de acompanhamento: só com mudança, e com o nome do arquivo', () => {
  assert.equal(temMudancas({ added: 0, updated: 0, removed: 0 }), false)
  assert.equal(temMudancas({ added: 0, updated: 1, removed: 0 }), true)
  assert.equal(arquivoDaFonte({ key: 'k', path: 'api/estoque.swagger.json', syncedAt: '' }), 'estoque.swagger.json')
  assert.equal(arquivoDaFonte({ key: 'k', path: 'api\\win\\estoque.yaml', syncedAt: '' }), 'estoque.yaml')
  assert.equal(arquivoDaFonte({ key: 'k', path: 'solto.json', syncedAt: '' }), 'solto.json')
  assert.equal(arquivoDaFonte(undefined), '')
})
