import assert from 'node:assert/strict'
import { test } from 'node:test'
import { authParam, authParamSecret, setAuthParam } from '../../src/lib/auth-params.ts'
import type { Auth } from '../../src/lib/types.ts'

test('authParam: seis nomes atendem pelos campos que já existiam', () => {
  const auth: Auth = {
    type: 'apikey',
    token: 't',
    username: 'u',
    password: 'p',
    key: 'X-API-Key',
    apiValue: 'v',
    in: 'query',
    params: { realm: 'api' },
  }
  assert.equal(authParam(auth, 'token'), 't')
  assert.equal(authParam(auth, 'username'), 'u')
  assert.equal(authParam(auth, 'password'), 'p')
  assert.equal(authParam(auth, 'key'), 'X-API-Key')
  // No Postman o valor da API key se chama `value`; aqui o campo é `apiValue`.
  assert.equal(authParam(auth, 'value'), 'v')
  assert.equal(authParam(auth, 'in'), 'query')
  assert.equal(authParam(auth, 'realm'), 'api')
})

test('authParam: parâmetro ausente é texto vazio', () => {
  assert.equal(authParam({ type: 'digest' }, 'realm'), '')
  assert.equal(authParam({ type: 'digest' }, 'username'), '')
  assert.equal(authParam({ type: 'digest', params: {} }, 'nonce'), '')
  // Um nome que todo objeto herda não é parâmetro de ninguém.
  assert.equal(authParam({ type: 'digest' }, 'constructor'), '')
  assert.equal(authParam({ type: 'digest', params: {} }, 'constructor'), '')
  assert.equal(authParam({ type: 'digest', params: {} }, 'toString'), '')
})

test('setAuthParam: os seis nomes antigos vão para os campos antigos', () => {
  const auth: Auth = { type: 'digest' }
  const comUsuario = setAuthParam(auth, 'username', 'ana')
  const comValor = setAuthParam(comUsuario, 'value', 'segredo')

  assert.deepEqual(comValor, { type: 'digest', username: 'ana', apiValue: 'segredo' })
  // Nada disso foi parar no mapa.
  assert.equal(comValor.params, undefined)
  // E a original não foi tocada.
  assert.deepEqual(auth, { type: 'digest' })
})

test('setAuthParam: o resto mora em params, com a chave do Postman', () => {
  const auth: Auth = { type: 'oauth1', params: { consumerKey: 'ck' } }
  const depois = setAuthParam(auth, 'signatureMethod', 'HMAC-SHA1')

  assert.deepEqual(depois, {
    type: 'oauth1',
    params: { consumerKey: 'ck', signatureMethod: 'HMAC-SHA1' },
  })
  assert.deepEqual(auth.params, { consumerKey: 'ck' }, 'o mapa original não muda')
  assert.equal(authParam(depois, 'signatureMethod'), 'HMAC-SHA1')
})

test('setAuthParam: valor vazio apaga a chave de params', () => {
  const auth: Auth = { type: 'hawk', params: { authId: 'id', nonce: 'n' } }
  assert.deepEqual(setAuthParam(auth, 'nonce', ''), { type: 'hawk', params: { authId: 'id' } })
  // Apagar o que não existe não cria nada.
  assert.deepEqual(setAuthParam({ type: 'hawk' }, 'nonce', ''), { type: 'hawk', params: {} })
})

test('setAuthParam: num campo antigo o vazio fica escrito', () => {
  // É o vazio escrito que diz ao servidor para apagar o valor salvo.
  assert.deepEqual(setAuthParam({ type: 'basic', password: 'p' }, 'password', ''), {
    type: 'basic',
    password: '',
  })
})

test('authParamSecret: a lista de credenciais é a do servidor', async (t) => {
  const secretos = [
    'password',
    'token',
    'tokenSecret',
    'consumerSecret',
    'clientSecret',
    'accessToken',
    'refreshToken',
    'idToken',
    'secretKey',
    'sessionToken',
    'authKey',
    'secret',
    'privateKey',
    'value',
    'code_verifier',
    'clientToken',
    'passphrase',
    // Pelo pedaço do nome, em qualquer caixa.
    'awsSecretAccessKey',
    'proxyPassword',
    'keyPassphrase',
    'PrivateKeyPem',
    'CLIENT_SECRET',
  ]
  const abertos = [
    'username',
    'key',
    'in',
    'realm',
    'algorithm',
    'consumerKey',
    'clientId',
    'accessKey',
    'region',
    'service',
    'authId',
    'nonce',
    'tokenType',
    'grant_type',
    '',
  ]

  for (const nome of secretos) {
    await t.test(`${nome} é credencial`, () => assert.equal(authParamSecret(nome), true))
  }
  for (const nome of abertos) {
    await t.test(`${nome || '(vazio)'} não é`, () => assert.equal(authParamSecret(nome), false))
  }
})
