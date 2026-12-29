// Desenha os componentes da trilha em texto, sem DOM e sem porta: o Vite do
// projeto transforma o TSX e resolve o alias `@`, e o `react-dom/server`
// devolve o HTML. Cobre o que é função das props — o que aparece, com que
// rótulo —, não clique nem foco.
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type FunctionComponent } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'

const WEB = fileURLToPath(new URL('../../', import.meta.url))
let vite: ViteDevServer

before(async () => {
  vite = await createServer({
    root: WEB,
    configFile: 'vite.config.ts',
    configLoader: 'native',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
})

after(async () => {
  await vite?.close()
})

async function componente<P>(arquivo: string, nome: string): Promise<FunctionComponent<P>> {
  const modulo = await vite.ssrLoadModule(arquivo)
  return modulo[nome] as FunctionComponent<P>
}

function desenhar<P extends object>(c: FunctionComponent<P>, props: P): string {
  return renderToStaticMarkup(createElement(c, props))
}

/** O texto visível, sem as tags. */
function texto(html: string): string {
  return html
    .replace(/<[^>]+>/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
}

test('TimingBreakdown lista as cinco fases, com traço na que faltou', async () => {
  const TimingBreakdown = await componente<{
    timings?: object
    totalMs: number
    reused?: boolean
  }>('/src/components/timing-breakdown.tsx', 'TimingBreakdown')

  const html = desenhar(TimingBreakdown, {
    timings: { firstByte: 30, download: 20 },
    totalMs: 60,
    reused: true,
  })
  const visivel = texto(html)
  for (const rotulo of ['DNS', 'Conexão', 'TLS', 'Primeiro byte', 'Download', 'Outros']) {
    assert.ok(visivel.includes(rotulo), rotulo)
  }
  assert.match(visivel, /30 ms/)
  assert.match(visivel, /não houve/)
  assert.match(visivel, /A conexão já estava aberta/)
  // A barra da espera começa no zero: as três primeiras fases não aconteceram.
  assert.match(html, /left:0%;width:max\(50%, 2px\)/)

  const semFases = texto(desenhar(TimingBreakdown, { totalMs: 12 }))
  // Sem medição, nenhuma das cinco fases ganha tempo (o TimingButton nem abre a cascata).
  assert.equal(semFases.match(/não houve/g)?.length, 5)
  assert.doesNotMatch(semFases, /A conexão já estava aberta/)
})

test('TimingBreakdown explica o traço no TLS de uma conexão nova em HTTP/3', async () => {
  const TimingBreakdown = await componente<{
    timings?: object
    totalMs: number
    reused?: boolean
    httpVersion?: string
  }>('/src/components/timing-breakdown.tsx', 'TimingBreakdown')
  const nota = /No HTTP\/3, a conexão já inclui o TLS\./

  // Como o servidor manda: o aperto de mão inteiro em `connect`, sem `tls`.
  const nova = { timings: { dns: 2, connect: 37, firstByte: 30 }, totalMs: 69 }
  const h3 = texto(desenhar(TimingBreakdown, { ...nova, httpVersion: 'HTTP/3' }))
  assert.match(h3, /Conexão 37 ms TLS — não houve/)
  assert.match(h3, nota)

  // Nas outras versões "TLS —" quer dizer o de sempre: URL sem TLS.
  assert.doesNotMatch(texto(desenhar(TimingBreakdown, { ...nova, httpVersion: 'HTTP/2' })), nota)
  assert.doesNotMatch(texto(desenhar(TimingBreakdown, nova)), nota)

  // Reaproveitada: não houve conexão a explicar, e vale só a nota dela.
  const reusada = texto(
    desenhar(TimingBreakdown, { timings: { firstByte: 30 }, totalMs: 30, reused: true, httpVersion: 'HTTP/3' }),
  )
  assert.match(reusada, /A conexão já estava aberta/)
  assert.doesNotMatch(reusada, nota)
})

test('TimingButton sem fases é só o texto do tempo', async () => {
  const TimingButton = await componente<{ timings?: object; totalMs: number }>(
    '/src/components/timing-breakdown.tsx',
    'TimingButton',
  )
  const html = desenhar(TimingButton, { totalMs: 42 })
  assert.doesNotMatch(html, /<button/)
  assert.match(texto(html), /tempo 42 ms/)

  const comFases = desenhar(TimingButton, { timings: { dns: 1 }, totalMs: 42 })
  assert.match(comFases, /<button[^>]*title="Ver as fases do tempo"/)
})

test('RequestDocs mostra a prévia sem interpretar HTML', async () => {
  const RequestDocs = await componente<{ value: string; onChange: (v: string) => void }>(
    '/src/components/request-docs.tsx',
    'RequestDocs',
  )
  const html = desenhar(RequestDocs, {
    value: '# Título\n\n<img src=x onerror="alert(1)">\n\n**forte**',
    onChange: () => {},
  })
  assert.match(html, /<h1[^>]*>Título<\/h1>/)
  assert.match(html, /<strong[^>]*>forte<\/strong>/)
  // O HTML embutido vira texto escapado, e não elemento.
  assert.doesNotMatch(html, /<img/)
  assert.match(html, /&lt;img src=x onerror=&quot;/)
  assert.match(html, /aria-pressed="true"[^>]*>Prévia/)
  // A dica de sintaxe é de quem escreve: na prévia ela não aparece.
  assert.doesNotMatch(html, /Aceita Markdown/)

  // Sem texto, abre na edição.
  const vazio = desenhar(RequestDocs, { value: '', onChange: () => {} })
  assert.match(vazio, /<textarea/)
  assert.match(vazio, /aria-pressed="true"[^>]*>Editar/)
  assert.match(vazio, /Aceita Markdown/)
})

test('PathVarsEditor mostra as chaves sem campo e some sem variáveis', async () => {
  const PathVarsEditor = await componente<{ items: object[]; onChange: () => void }>(
    '/src/components/path-vars-editor.tsx',
    'PathVarsEditor',
  )
  assert.equal(desenhar(PathVarsEditor, { items: [], onChange: () => {} }), '')

  const html = desenhar(PathVarsEditor, {
    items: [{ key: 'id', value: '42', description: 'O pedido', enabled: true }],
    onChange: () => {},
  })
  assert.match(texto(html), /Variáveis de caminho/)
  assert.match(html, /aria-label="Valor de id"[^>]*value="42"|value="42"[^>]*aria-label="Valor de id"/)
  assert.match(html, /value="O pedido"/)
  // A chave é texto, não campo: vem da URL.
  assert.doesNotMatch(html, /value="id"/)
})

test('corpo GraphQL: a operação fica na linha do seletor e pede escolha quando há mais de uma', async () => {
  const BodyEditor = await componente<{ body: object; onChange: () => void }>(
    '/src/components/body-editor.tsx',
    'BodyEditor',
  )
  const com = (graphql: object) =>
    desenhar(BodyEditor, { body: { mode: 'graphql', graphql }, onChange: () => {} })

  const uma = com({ query: 'query Usuario { u { id } }', variables: '', operationName: '' })
  assert.match(uma, /placeholder="Usuario"/)
  assert.doesNotMatch(texto(uma), /Escolha qual das/)
  // Um campo só: o editor abaixo não o repete.
  assert.equal(texto(uma).match(/Operação/g)?.length, 1)
  assert.match(texto(uma), /Operação.*Consulta/)

  const duas = texto(com({ query: 'query A { a } mutation B { b }', variables: '', operationName: '' }))
  assert.match(duas, /Escolha qual das 2 operações enviar\. A B/)

  const escolhida = texto(com({ query: 'query A { a } mutation B { b }', variables: '', operationName: 'A' }))
  assert.doesNotMatch(escolhida, /Escolha qual das/)

  const invalidas = texto(com({ query: '{ a }', variables: '{"a": 1', operationName: '' }))
  assert.match(invalidas, /não são um JSON válido/)
})

test('BodyEditor oferece GraphQL e mostra o tipo dos campos do multipart', async () => {
  const BodyEditor = await componente<{ body: object; onChange: () => void }>(
    '/src/components/body-editor.tsx',
    'BodyEditor',
  )
  const multipart = texto(
    desenhar(BodyEditor, {
      body: {
        mode: 'multipart',
        fields: [{ key: 'meta', value: '{}', contentType: 'application/json', enabled: true }],
      },
      onChange: () => {},
    }),
  )
  assert.match(multipart, /Content-Type dos campos/)

  const graphql = desenhar(BodyEditor, { body: { mode: 'graphql' }, onChange: () => {} })
  assert.match(texto(graphql), /Consulta/)
  assert.match(texto(graphql), /Variáveis \(JSON\)/)
  assert.doesNotMatch(texto(graphql), /não pode ser editado aqui/)
})

test('FilePicker não acusa a falta do arquivo antes de o servidor responder', async () => {
  const FilePicker = await componente<{ fileId?: string; onChange: () => void }>(
    '/src/components/file-picker.tsx',
    'FilePicker',
  )
  // O primeiro desenho, com a busca dos metadados ainda por fazer.
  const html = desenhar(FilePicker, { fileId: 'f1', onChange: () => {} })
  assert.match(texto(html), /Escolher arquivo/)
  assert.doesNotMatch(texto(html), /Arquivo não encontrado/)
})

test('tabelas: a lixeira de cada linha diz o que faz, e os campos têm nome', async () => {
  const props = {
    items: [{ key: 'a', value: '1', type: 'text', enabled: true }],
    onChange: () => {},
    allowFiles: true,
  }
  const KeyValueEditor = await componente<object>('/src/components/key-value-editor.tsx', 'KeyValueEditor')
  const BodyFieldsEditor = await componente<object>(
    '/src/components/body-fields-editor.tsx',
    'BodyFieldsEditor',
  )
  for (const c of [KeyValueEditor, BodyFieldsEditor]) {
    assert.match(desenhar(c, props), /<button[^>]*title="Remover linha"/)
  }
  const campos = desenhar(BodyFieldsEditor, props)
  assert.match(campos, /<input[^>]*aria-label="Campo"/)
  assert.match(campos, /<input[^>]*aria-label="Valor"/)
})
