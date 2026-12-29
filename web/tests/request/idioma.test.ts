// Os editores da requisição no idioma em vigor. Desenha em texto, sem DOM e sem
// porta, como render.test.ts; o idioma é trocado pela cópia do módulo i18n que
// o próprio Vite carregou — a mesma que os componentes leem. O que se prova:
// em inglês e em espanhol não sobra português na tela, e voltar ao pt-BR
// devolve o texto de sempre.
import assert from 'node:assert/strict'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, afterEach, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type FunctionComponent } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'
import type * as I18n from '../../src/i18n/index.ts'
import { errosDasVariaveis } from '../../src/lib/graphql-body.ts'
import { definirIdioma } from '../../src/i18n/index.ts'

const WEB = fileURLToPath(new URL('../../', import.meta.url))
let vite: ViteDevServer
let i18n: typeof I18n

before(async () => {
  vite = await createServer({
    root: WEB,
    configFile: 'vite.config.ts',
    configLoader: 'native',
    logLevel: 'silent',
    // O cache do Vite fica fora do repositório: o teste não escreve nada nele.
    cacheDir: join(tmpdir(), 'resqui-testes-vite'),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  i18n = (await vite.ssrLoadModule('/src/i18n/index.ts')) as typeof I18n
})

afterEach(() => {
  i18n?.definirIdioma('pt-BR')
  definirIdioma('pt-BR')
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

/** O HTML com as entidades mais comuns desfeitas, para comparar com o texto do dicionário. */
function legivel(html: string): string {
  return html.replace(/&quot;/g, '"').replace(/&#x27;/g, "'").replace(/&amp;/g, '&')
}

/**
 * Palavras que só o português da tela tem. Se uma delas aparece com o inglês
 * ou o espanhol em vigor, algum texto ficou escrito direto no componente.
 */
const SO_PORTUGUES =
  /Adicionar|Remover|Desativar|Ativar linha|Formatar|Consulta\b|Operação|Variáveis|Prévia|Descrição|Editar|Chave|Herdar|herdado|Seguir redirecionamentos|Tempo limite|Guardar cookies|Ignorar verificação|Sem corpo|Binário|Texto|Campo|Escolher arquivo|secreta|Aceita|negrito|tabelas|da URL|Vêm dos/

const LINHAS = [
  { key: 'token', value: 'abc', enabled: true, secret: true },
  { key: '', value: '', enabled: false },
]

test('KeyValueEditor fala a língua em vigor, inclusive nos rótulos padrão e no segredo', async () => {
  const KeyValueEditor = await componente<object>('/src/components/key-value-editor.tsx', 'KeyValueEditor')
  const props = { items: LINHAS, onChange: () => {}, secretColumn: true }

  const pt = desenhar(KeyValueEditor, props)
  assert.match(pt, />Chave</)
  assert.match(pt, />Valor</)
  assert.match(pt, /aria-label="Mostrar o valor de token"/)
  assert.match(pt, /aria-label="Desmarcar token como secreta"/)
  assert.match(pt, /aria-label="Marcar linha 2 como secreta"/)
  assert.match(pt, /Adicionar/)

  i18n.definirIdioma('en')
  const en = desenhar(KeyValueEditor, props)
  assert.match(en, />Key</)
  assert.match(en, />Value</)
  assert.match(en, /aria-label="Show the value of token"/)
  assert.match(en, /aria-label="Mark row 2 as secret"/)
  assert.match(en, /aria-label="Value \(secret\)"/)
  assert.match(en, /Add<\/button>/)
  assert.doesNotMatch(en, SO_PORTUGUES)

  i18n.definirIdioma('es')
  const es = desenhar(KeyValueEditor, props)
  assert.match(es, />Clave</)
  assert.match(es, /aria-label="Marcar fila 2 como secreta"/)
  assert.match(es, /Agregar<\/button>/)

  // Um rótulo dado pela tela vence o padrão, em qualquer língua.
  const proprio = desenhar(KeyValueEditor, { ...props, keyPlaceholder: 'Header' })
  assert.match(proprio, />Header</)
})

test('BodyFieldsEditor e FilePicker falam a língua em vigor', async () => {
  const BodyFieldsEditor = await componente<object>(
    '/src/components/body-fields-editor.tsx',
    'BodyFieldsEditor',
  )
  const props = {
    items: [{ key: 'foto', type: 'file', enabled: true }],
    onChange: () => {},
    allowFiles: true,
  }
  assert.match(desenhar(BodyFieldsEditor, props), /Escolher arquivo/)

  i18n.definirIdioma('en')
  const en = desenhar(BodyFieldsEditor, props)
  assert.match(en, />Field</)
  assert.match(en, /Choose file/)
  assert.match(en, /aria-label="Remove row"/)
  assert.doesNotMatch(en, SO_PORTUGUES)

  i18n.definirIdioma('es')
  const es = desenhar(BodyFieldsEditor, props)
  assert.match(es, /Elegir archivo/)
  assert.match(es, /aria-label="Quitar fila"/)
})

test('BodyEditor: os modos e o tipo dos campos do multipart na língua em vigor', async () => {
  const BodyEditor = await componente<object>('/src/components/body-editor.tsx', 'BodyEditor')
  const multipart = {
    body: { mode: 'multipart', fields: [{ key: '', value: '', type: 'file', enabled: true }] },
    onChange: () => {},
  }
  const nenhum = { body: { mode: 'none' }, onChange: () => {} }

  // Sem corpo, quem diz isso é o seletor: não há frase repetindo embaixo.
  const semCorpo = desenhar(BodyEditor, nenhum)
  assert.match(semCorpo, /aria-label="Tipo do corpo"/)
  assert.doesNotMatch(semCorpo, /<p[ >]/)
  assert.equal(i18n.textos().requisicao.corpo.semCorpo, 'Sem corpo')

  i18n.definirIdioma('en')
  assert.match(desenhar(BodyEditor, nenhum), /aria-label="Body type"/)
  assert.equal(i18n.textos().requisicao.corpo.semCorpo, 'No body')
  const en = desenhar(BodyEditor, multipart)
  assert.match(en, /Content-Type of the fields/)
  assert.match(en, /aria-label="Body type"/)
  assert.doesNotMatch(en, SO_PORTUGUES)

  i18n.definirIdioma('es')
  const es = desenhar(BodyEditor, multipart)
  assert.match(es, /Content-Type de los campos/)
  assert.match(es, /Ningún campo|Agregar/)
})

test('GraphQLEditor: rótulos, exemplos e o erro das variáveis na língua em vigor', async () => {
  const GraphQLEditor = await componente<object>('/src/components/graphql-editor.tsx', 'GraphQLEditor')
  const OperacaoGraphQL = await componente<object>('/src/components/graphql-editor.tsx', 'OperacaoGraphQL')
  const props = {
    value: { query: 'query A { a } mutation B { b }', variables: '[1]', operationName: '' },
    onChange: () => {},
  }

  i18n.definirIdioma('en')
  const en = legivel(desenhar(OperacaoGraphQL, props) + desenhar(GraphQLEditor, props))
  assert.match(en, /Choose which of the 2 operations to send\./)
  assert.match(en, />Variables \(JSON\)</)
  assert.match(en, /The variables must be a JSON object/)
  assert.doesNotMatch(en, SO_PORTUGUES)

  i18n.definirIdioma('es')
  const es = legivel(desenhar(OperacaoGraphQL, props) + desenhar(GraphQLEditor, props))
  assert.match(es, /Elige cuál de las 2 operaciones enviar\./)
  assert.match(es, /Las variables deben ser un objeto JSON/)
})

test('PathVarsEditor e RequestDocs: frases com marcação na ordem da língua', async () => {
  const PathVarsEditor = await componente<object>('/src/components/path-vars-editor.tsx', 'PathVarsEditor')
  const RequestDocs = await componente<object>('/src/components/request-docs.tsx', 'RequestDocs')
  const vars = { items: [{ key: 'id', value: '', enabled: false }], onChange: () => {} }
  const docs = { value: '', onChange: () => {} }

  const pt = desenhar(PathVarsEditor, vars)
  assert.match(pt, /Vêm dos <code class="font-mono">:nome<\/code> da URL/)
  assert.match(pt, /title=":id está desativada\. Edite o valor para ativar\."/)

  i18n.definirIdioma('en')
  const en = desenhar(PathVarsEditor, vars)
  assert.match(en, /They come from the <code class="font-mono">:name<\/code> segments of the URL/)
  assert.match(en, /aria-label="Value of id"/)
  assert.doesNotMatch(en, SO_PORTUGUES)
  const docsEn = desenhar(RequestDocs, docs)
  assert.match(docsEn, />Supports Markdown</)
  assert.match(docsEn, /aria-pressed="true"[^>]*>Edit</)
  assert.doesNotMatch(docsEn, SO_PORTUGUES)

  i18n.definirIdioma('es')
  const es = desenhar(PathVarsEditor, vars)
  assert.match(es, /Vienen de los <code class="font-mono">:nombre<\/code> de la URL/)
  assert.match(desenhar(RequestDocs, docs), />Vista previa</)
})

test('RunOptionsEditor: rótulos, dicas e a versão automática na língua em vigor', async () => {
  const RunOptionsEditor = await componente<object>(
    '/src/components/run-options-editor.tsx',
    'RunOptionsEditor',
  )
  const props = {
    value: { followRedirects: false },
    effective: {
      timeoutSeconds: 30,
      followRedirects: true,
      skipTlsVerify: false,
      cookieJar: false,
      httpVersion: 'auto',
    },
    onChange: () => {},
    allowInherit: true,
  }

  const pt = desenhar(RunOptionsEditor, props)
  assert.match(pt, /Tempo limite \(segundos\)/)
  assert.match(pt, /Herdar/)
  assert.match(pt, />herdado</)

  i18n.definirIdioma('en')
  const en = legivel(desenhar(RunOptionsEditor, props))
  assert.match(en, /Timeout \(seconds\)/)
  assert.match(en, /Inherit<\/button>/)
  assert.match(en, />inherited</)
  // A dica cita a versão automática pelo nome que o seletor mostra.
  assert.match(en, /Automatic picks HTTP\/1\.1 or HTTP\/2\./)
  assert.match(en, /HTTP\/3 requires https\./)
  assert.doesNotMatch(en, SO_PORTUGUES)

  i18n.definirIdioma('es')
  const es = desenhar(RunOptionsEditor, props)
  assert.match(es, /Tiempo de espera \(segundos\)/)
  assert.match(es, /Heredar<\/button>/)
})

test('errosDasVariaveis escreve no idioma da hora da chamada', () => {
  assert.match(errosDasVariaveis('{')[0].message, /não são um JSON válido/)
  definirIdioma('en')
  assert.equal(errosDasVariaveis('{')[0].message, 'The variables are not valid JSON.')
  assert.equal(errosDasVariaveis('1')[0].message, 'The variables must be a JSON object, like {"id": 1}.')
  definirIdioma('es')
  assert.equal(errosDasVariaveis('{')[0].message, 'Las variables no son un JSON válido.')
  definirIdioma('pt-BR')
  assert.equal(errosDasVariaveis('1')[0].message, 'As variáveis precisam ser um objeto JSON, como {"id": 1}.')
})
