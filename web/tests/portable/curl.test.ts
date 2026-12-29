import assert from 'node:assert/strict'
import { test } from 'node:test'
import { pareceCurl } from '../../src/lib/api-portable.ts'

// Espelha TestIsCommand (internal/adapter/outbound/format/curl/curl_test.go):
// a barra de URL pergunta aqui e o servidor decide lá.
test('pareceCurl: reconhece o que o servidor reconhece', () => {
  const sim = [
    'curl http://x.test',
    '  \n\tcurl http://x.test',
    '\uFEFFcurl http://x.test',
    'CURL http://x.test',
    'curl.exe http://x.test',
    'Curl.EXE http://x.test',
    '$ curl http://x.test',
    '# curl http://x.test',
    '> curl http://x.test',
    '% curl http://x.test',
    'PS C:\\Users\\ana> curl.exe http://x.test',
    'C:\\Users\\ana>curl http://x.test',
    '/usr/bin/curl http://x.test',
    'C:\\Windows\\System32\\curl.exe http://x.test',
    '"C:\\Program Files\\curl\\bin\\curl.exe"',
    'curl',
    'curl\n-s http://x.test',
  ]
  for (const texto of sim) assert.equal(pareceCurl(texto), true, JSON.stringify(texto))
})

test('pareceCurl: recusa o que não chama o curl', () => {
  const nao = [
    '',
    '   ',
    'curlie http://x.test',
    'mycurl http://x.test',
    'http://x.test/curl',
    'echo curl',
    '{"curl": true}',
    '$curl http://x.test',
    'wget http://x.test',
    'curl-config --version',
    'curl_easy_setopt(curl, CURLOPT_URL, url);',
  ]
  for (const texto of nao) assert.equal(pareceCurl(texto), false, JSON.stringify(texto))
})

test('pareceCurl: pula linhas de comentário antes do comando', () => {
  assert.equal(pareceCurl('# lista os pedidos\ncurl https://api.exemplo.test/pedidos'), true)
  assert.equal(pareceCurl('# um\n# dois\r\n  curl -s https://x.test'), true)
  assert.equal(pareceCurl('# só um comentário'), false)
  assert.equal(pareceCurl('# comentário\nwget https://x.test'), false)
})

test('pareceCurl: o comando do "Copiar como cURL" do navegador, em várias linhas', () => {
  const copiado = [
    "curl 'https://api.exemplo.test/pedidos?pagina=2' \\",
    "  -H 'accept: application/json' \\",
    "  -H 'authorization: Bearer abc'",
  ].join('\n')
  assert.equal(pareceCurl(copiado), true)
})

// Divergência deliberada de curl.IsCommand: lá, qualquer palavra que termine em
// /curl conta; aqui só um caminho com cara de caminho, porque a barra de URL
// pergunta a cada colagem e uma URL sem esquema não pode virar importação.
test('pareceCurl: URL comum colada na barra não é cURL', () => {
  for (const url of [
    'https://api.exemplo.test/v1/curl',
    '{{base_url}}/curl',
    '{{base_url}}/curl -X POST',
    'localhost:8080/curl',
    'api.exemplo.test/curl.exe',
  ]) {
    assert.equal(pareceCurl(url), false, url)
  }
  for (const caminho of ['./curl -s x', '../bin/curl x', '~/bin/curl x', 'D:/tools/curl.exe x']) {
    assert.equal(pareceCurl(caminho), true, caminho)
  }
})
