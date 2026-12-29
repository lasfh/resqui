import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  highlight,
  highlightDesativado,
  languageFor,
  MAX_HIGHLIGHT_BYTES,
  realcarVariaveis,
  type Token,
} from '../../src/lib/highlight.ts'
import { pares } from './apoio.ts'

test('languageFor: escolhe o tokenizador pelo Content-Type', () => {
  const casos: [string, string][] = [
    ['application/json; charset=utf-8', 'json'],
    ['application/problem+json', 'json'],
    // A resposta de uma API GraphQL é JSON.
    ['application/graphql-response+json', 'json'],
    ['application/graphql', 'graphql'],
    ['text/html', 'xml'],
    ['application/soap+xml', 'xml'],
    ['text/javascript', 'javascript'],
    ['application/ecmascript', 'javascript'],
    ['text/plain', 'plain'],
    ['', 'plain'],
  ]
  for (const [ct, esperado] of casos) assert.equal(languageFor(ct), esperado, ct)
})

test('highlight: a soma dos tokens é o texto, inclusive com quebras do Windows', () => {
  const texto = '{\r\n  "a": "b"\r\n}\r\n'
  const tokens = highlight(texto, 'json')
  assert.equal(tokens.map((t) => t.text).join(''), texto)
  // O `\r` não entra na string nem vira o último caractere dela.
  assert.ok(tokens.some((t) => t.type === 'string' && t.text === '"b"'))
})

test('highlight: estado passa de uma linha para a outra', () => {
  const tokens = highlight('/* a\nb */ x', 'javascript')
  // A quebra sai sem cor; o que importa é a segunda linha continuar comentário.
  assert.deepEqual(pares(tokens), [
    ['/* a', 'comment'],
    ['\n', 'plain'],
    ['b */', 'comment'],
    [' x', 'plain'],
  ])
})

test('highlight: texto vazio, texto puro e acima do limite saem sem cor', () => {
  assert.deepEqual(highlight('', 'json'), [{ text: '', type: 'plain' }])
  assert.deepEqual(highlight('{"a":1}', 'plain'), [{ text: '{"a":1}', type: 'plain' }])
  const grande = `"${'x'.repeat(MAX_HIGHLIGHT_BYTES)}"`
  assert.equal(highlight(grande, 'json').length, 1)
  assert.equal(highlightDesativado(grande, 'json'), true)
  assert.equal(highlightDesativado(grande, 'plain'), false)
  assert.equal(highlightDesativado('{}', 'json'), false)
})

test('realcarVariaveis: marca a variável mesmo partida em vários tokens', () => {
  // Fora de string, o tokenizador de JSON parte `{{idade}}` em chaves e nome.
  const tokens = highlight('{"idade": {{idade}}, "n": "{{ nome }}x"}', 'json')
  const marcados = realcarVariaveis(tokens, new Set(['idade']))
  assert.equal(marcados.map((t) => t.text).join(''), '{"idade": {{idade}}, "n": "{{ nome }}x"}')
  assert.deepEqual(
    pares(marcados.filter((t) => t.type.startsWith('variable'))),
    [
      ['{{idade}}', 'variable'],
      ['{{ nome }}', 'variable-desconhecida'],
    ],
  )
  // O que sobra da string depois da variável mantém a cor de string.
  assert.ok(marcados.some((t) => t.type === 'string' && t.text === 'x"'))
})

test('realcarVariaveis: aceita um predicado e tolera espaços no nome', () => {
  const tokens: Token[] = [{ text: 'a {{ $timestamp }} b', type: 'plain' }]
  const marcados = realcarVariaveis(tokens, (nome) => nome.startsWith('$'))
  assert.deepEqual(pares(marcados), [
    ['a ', 'plain'],
    ['{{ $timestamp }}', 'variable'],
    [' b', 'plain'],
  ])
})

test('realcarVariaveis: a dinâmica tem cor própria, e a do usuário vence', () => {
  const tokens: Token[] = [{ text: '{{$guid}} {{ $timestamp }} {{$naoExiste}} {{$x}}', type: 'plain' }]
  const dinamicas = new Set(['$guid', '$timestamp', '$x'])
  const marcados = realcarVariaveis(tokens, new Set(['$x']), dinamicas)
  assert.deepEqual(
    pares(marcados.filter((t) => t.type.startsWith('variable'))),
    [
      ['{{$guid}}', 'variable-dinamica'],
      ['{{ $timestamp }}', 'variable-dinamica'],
      ['{{$naoExiste}}', 'variable-desconhecida'],
      // Uma variável do usuário com nome de dinâmica é a que vale na execução.
      ['{{$x}}', 'variable'],
    ],
  )
  // Sem o conjunto, a dinâmica não é reconhecida: segue o comportamento antigo.
  assert.equal(realcarVariaveis(tokens, new Set())[0].type, 'variable-desconhecida')
})

test('realcarVariaveis: sem variável devolve a mesma lista', () => {
  const tokens = highlight('{"a": "{b}"}', 'json')
  assert.equal(realcarVariaveis(tokens, new Set()), tokens)
})
