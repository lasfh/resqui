import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { createElement, type ComponentType, type Context } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import type { KeyValue, VariavelEmVigor } from '../../src/lib/types.ts'
import { carregar, desenhar, fechar } from './render.ts'

// Os módulos vêm pelo Vite, para o TSX e o alias `@` funcionarem; os tipos de
// props ficam frouxos de propósito — o que se confere aqui é o HTML.
type Props = Record<string, unknown>
let VarInput: ComponentType<Props>
let KeyValueEditor: ComponentType<Props>
let VariablesOverview: ComponentType<Props>
let VariablesContext: Context<unknown>
let i18n: typeof import('../../src/i18n/index.ts')

before(async () => {
  ;({ VarInput } = await carregar<{ VarInput: ComponentType<Props> }>('/src/components/var-input.tsx'))
  ;({ KeyValueEditor } = await carregar<{ KeyValueEditor: ComponentType<Props> }>(
    '/src/components/key-value-editor.tsx',
  ))
  ;({ VariablesOverview } = await carregar<{ VariablesOverview: ComponentType<Props> }>(
    '/src/components/variables-overview.tsx',
  ))
  ;({ VariablesContext } = await carregar<{ VariablesContext: Context<unknown> }>(
    '/src/hooks/use-variables.ts',
  ))
  // A cópia do módulo de idiomas que os componentes carregados pelo Vite usam:
  // é nela que a troca de idioma tem efeito.
  i18n = await carregar<typeof import('../../src/i18n/index.ts')>('/src/i18n/index.ts')
})

after(fechar)

const nada = () => {}

/** Desenha dentro de um contexto de variáveis com estas em vigor. */
function comVariaveis(variables: VariavelEmVigor[], filho: ReturnType<typeof createElement>) {
  return renderToStaticMarkup(
    createElement(
      VariablesContext.Provider,
      {
        value: {
          variables,
          conhecidas: new Set(variables.map((v) => v.name)),
          dinamicas: ['$guid', '$timestamp'],
          destinoDeNova: null,
        },
      },
      filho,
    ),
  )
}

const kv = (key: string, value: string, extra: Partial<KeyValue> = {}): KeyValue => ({
  key,
  value,
  enabled: true,
  ...extra,
})

test('VarInput marca definida, dinâmica e indefinida, cada uma com a sua cor', () => {
  const html = comVariaveis(
    [{ name: 'base', value: 'https://x.test', origin: 'ambiente' }],
    createElement(VarInput, { value: '{{base}}/{{$guid}}/{{falta}}/{{$randomIp}}', onChange: nada }),
  )
  assert.match(html, /data-token="variable"[^>]*>\{\{base\}\}/)
  assert.match(html, /class="[^"]*violet[^"]*"[^>]*>\{\{\$guid\}\}/)
  assert.match(html, /data-token="variable-desconhecida"[^>]*>\{\{falta\}\}/)
  // `$nome` que não é dinâmica nem está definido é marcado como não resolvido.
  assert.match(html, /data-token="variable-desconhecida"[^>]*>\{\{\$randomIp\}\}/)
})

test('VarInput de senha com {{ mostra as referências e mascara o resto', () => {
  const senha = 'abc123{{sufixo}}xyz'
  const html = comVariaveis(
    [],
    createElement(VarInput, { value: senha, onChange: nada, type: 'password', 'aria-label': 'Senha' }),
  )
  // A camada de realce não traz a senha, só a referência e os pontos.
  const camada = html.slice(0, html.indexOf('<input'))
  assert.ok(!camada.includes('abc123') && !camada.includes('xyz'), camada)
  assert.ok(camada.includes('{{sufixo}}'))
  assert.ok(camada.includes('••••••'))
  // O campo passa a texto transparente, e não deixa o navegador lembrar dele.
  assert.match(html, /<input[^>]*type="text"/)
  assert.match(html, /<input[^>]*autoComplete="off"/i)
})

test('VarInput de senha sem {{ continua com a máscara do navegador', () => {
  const html = comVariaveis([], createElement(VarInput, { value: 'abc', onChange: nada, type: 'password' }))
  assert.match(html, /<input[^>]*type="password"/)
  assert.ok(!html.includes('aria-hidden'), 'sem camada de realce')
})

test('KeyValueEditor sem a coluna secreta continua como era', () => {
  const html = desenhar(KeyValueEditor, { items: [kv('a', '1')], onChange: nada })
  assert.ok(!html.includes('secreta'))
  assert.match(html, /grid-cols-\[auto_1fr_1\.4fr_auto\]/)
})

test('KeyValueEditor com a coluna secreta mascara a linha marcada', () => {
  const html = desenhar(KeyValueEditor, {
    items: [kv('token', 'tk-segredo', { secret: true }), kv('host', 'h.test')],
    onChange: nada,
    secretColumn: true,
    suggestVars: false,
  })
  assert.match(html, /<input[^>]*type="password"[^>]*value="tk-segredo"|<input[^>]*value="tk-segredo"[^>]*type="password"/)
  assert.match(html, /aria-label="Mostrar o valor de token"/)
  assert.match(html, /aria-label="Desmarcar token como secreta"/)
  assert.match(html, /aria-label="Marcar host como secreta"/)
})

test('VariablesOverview mostra quem vence, quem fica encoberta e nunca o segredo', () => {
  const html = desenhar(VariablesOverview, {
    escopos: {
      globais: [kv('url', 'https://global.test'), kv('senha', 'p4ss', { secret: true })],
      colecao: [kv('url', 'https://{{host}}')],
      ambiente: [kv('host', 'amb.test'), kv('auth', 'Basic {{senha}}')],
    },
    usadas: ['url', 'auth', 'falta', '$guid'],
    dinamicas: ['$guid'],
  })
  assert.ok(!html.includes('p4ss'), 'o segredo apareceu')
  // A vencedora com a prévia resolvida, e a global encoberta riscada.
  assert.ok(html.includes('https://{{host}}'))
  assert.ok(html.includes('→ https://amb.test'))
  assert.match(html, /line-through[^>]*>https:\/\/global\.test/)
  assert.ok(html.includes('→ Basic ••••••'))
  // A que falta e a dinâmica são apontadas.
  assert.match(html, /Sem valor:.*\{\{falta\}\}/)
  assert.match(html, /\{\{\$guid\}\}.*UUID v4/)
})

test('VariablesOverview conta só o que mostra, e a régua só traz os escopos que existem ali', () => {
  const escopos = {
    globais: [kv('url', 'https://global.test')],
    colecao: [kv('url', 'https://x.test'), kv('outra', '1')],
    ambiente: [],
  }
  // Duas variáveis no quadro, uma citada pela requisição.
  const filtrado = desenhar(VariablesOverview, { escopos, usadas: ['url'], onEditar: nada })
  assert.match(filtrado, />1 variável</)
  assert.match(desenhar(VariablesOverview, { escopos }), />2 variáveis</)
  // Quem abre o painel já traz o título: ele não se repete dentro.
  assert.ok(!filtrado.includes('<h3'))

  // Dados e locais só existem numa rodada ou num fluxo.
  assert.match(filtrado, />Ambiente</)
  assert.doesNotMatch(filtrado, />Dados</)
  assert.doesNotMatch(filtrado, />Local</)
  const naRodada = desenhar(VariablesOverview, { escopos: { ...escopos, dados: [], locais: [] } })
  assert.match(naRodada, />Dados</)
  assert.match(naRodada, />Local</)

  // A linha encoberta guarda o lugar do lápis, e só quando a de cima o tem.
  const lugarDoLapis = /<span class="size-7 shrink-0" aria-hidden="true">/
  assert.match(filtrado, lugarDoLapis)
  assert.doesNotMatch(desenhar(VariablesOverview, { escopos }), lugarDoLapis)
})

test('VariablesOverview: as variáveis sem valor, no singular e no plural', () => {
  const vazio = { escopos: { colecao: [] } }
  assert.match(desenhar(VariablesOverview, { ...vazio, usadas: ['a'] }), /Será enviada como texto\./)
  assert.match(desenhar(VariablesOverview, { ...vazio, usadas: ['a', 'b'] }), /Serão enviadas como texto\./)
})

test('VariablesOverview fala o idioma em vigor, e o português continua o de antes', (t) => {
  t.after(() => i18n.definirIdioma('pt-BR'))
  const props = {
    escopos: { colecao: [kv('url', 'https://x.test')], ambiente: [kv('token', 'tk', { secret: true })] },
    usadas: ['url', 'falta', '$guid'],
    dinamicas: ['$guid'],
  }

  const pt = desenhar(VariablesOverview, props)
  assert.ok(pt.includes('<span class="font-medium">Sem valor:</span> <span><code class="font-mono">{{falta}}</code></span>. Será enviada como texto.'))
  assert.ok(pt.includes('Se o nome se repete, vale o da direita.'))
  assert.match(pt, /title="Vem das variáveis da coleção"[^>]*>col</)

  i18n.definirIdioma('en')
  const en = desenhar(VariablesOverview, props)
  assert.ok(en.includes('<span class="font-medium">No value:</span> <span><code class="font-mono">{{falta}}</code></span>. It will be sent as text.'))
  assert.match(en, /Lowercase UUID v4 · e\.g\., /)
  assert.match(en, /aria-label="Variables in effect"/)
  assert.match(en, /title="Comes from the collection variables"[^>]*>coll</)
  assert.ok(!en.includes('Sem valor'), 'sobrou português')

  i18n.definirIdioma('es')
  const es = desenhar(VariablesOverview, props)
  assert.match(es, /Sin valor:/)
  assert.match(es, /UUID v4 en minúsculas · p\. ej\.: /)
  assert.match(es, /title="Viene del entorno activo"[^>]*>ent</)
})
