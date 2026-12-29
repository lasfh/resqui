import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import type { ComponentType } from 'react'
import { carregar, desenhar, fechar } from '../variables/render.ts'

// Os formulários de autenticação desenhados em texto. O que depende de efeito
// (o estado do token, o login no navegador) não aparece aqui: sem DOM, os
// efeitos não rodam.
type Props = Record<string, unknown>
let AuthEditor: ComponentType<Props>
let i18n: typeof import('../../src/i18n/index.ts')

before(async () => {
  ;({ AuthEditor } = await carregar<{ AuthEditor: ComponentType<Props> }>('/src/components/auth-editor.tsx'))
  i18n = await carregar<typeof import('../../src/i18n/index.ts')>('/src/i18n/index.ts')
})

after(fechar)

const nada = () => {}
const editor = (auth: unknown, extra: Props = {}) => desenhar(AuthEditor, { auth, onChange: nada, ...extra })

test('sem autenticação: a frase sobre a herança só aparece onde há de quem herdar', () => {
  const frase = 'Nenhuma credencial é enviada, nem a da pasta ou da coleção.'
  assert.ok(editor({ type: 'none' }).includes(frase))
  assert.ok(!editor({ type: 'none' }, { allowInherit: false }).includes(frase), 'na coleção')
})

test('o aviso do que falta espera a pessoa começar, menos no OAuth 2.0', () => {
  assert.doesNotMatch(editor({ type: 'awsv4' }), /Falta preencher/)
  assert.match(editor({ type: 'awsv4', params: { accessKey: 'AK' } }), /Falta preencher: Secret key\./)
  // No OAuth 2.0 ele explica o botão "Obter token" desligado.
  assert.match(editor({ type: 'oauth2', params: { grant_type: 'client_credentials' } }), /Falta preencher/)
})

test('a prévia do prefixo acompanha o que está escrito', () => {
  const jwt = (headerPrefix?: string) =>
    editor({ type: 'jwt', params: { secret: 's', ...(headerPrefix === undefined ? {} : { headerPrefix }) } })
  assert.match(jwt(), />Authorization: Bearer &lt;token&gt;</)
  assert.match(jwt('Token'), />Authorization: Token &lt;token&gt;</)
  assert.match(jwt('{{pfx}}'), />Authorization: \{\{pfx\}\} &lt;token&gt;</)
  // Um espaço é a escolha "Sem prefixo".
  assert.match(jwt(' '), />Authorization: &lt;token&gt;</)
})

test('OAuth 2.0 com token manual não oferece obter outro', (t) => {
  t.after(() => i18n.definirIdioma('pt-BR'))
  const params = { grant_type: 'client_credentials', accessTokenUrl: 'https://a.test/token', clientId: 'c' }
  const manual = { type: 'oauth2', params: { ...params, accessToken: '{{tok}}' } }
  assert.match(editor({ type: 'oauth2', params }), /Obter token/)
  assert.doesNotMatch(editor(manual), /Obter token/)
  for (const [idioma, frase] of [
    ['en', /Get token/],
    ['es', /Obtener token/],
  ] as const) {
    i18n.definirIdioma(idioma)
    assert.match(editor({ type: 'oauth2', params }), frase)
    assert.doesNotMatch(editor(manual), frase)
  }
})
