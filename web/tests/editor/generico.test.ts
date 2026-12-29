// Tokenizador genérico (lib/highlight-generico.ts): Python, Go, PHP, Ruby,
// shell, Dockerfile, YAML e TOML.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { highlight, tokenizarLinha, type Language, type Token } from '../../src/lib/highlight.ts'
import { LINGUAGENS_GENERICAS, MARCADOR_DE_COMENTARIO, tokenizarLinhaGenerica } from '../../src/lib/highlight-generico.ts'

/** Os trechos de uma cor, na ordem. */
function de(tokens: Token[], tipo: Token['type']): string[] {
  return tokens.filter((t) => t.type === tipo).map((t) => t.text)
}

test('a soma dos tokens é a linha, em toda linguagem, mesmo com texto estranho', () => {
  const linhas = [
    'x = "a\\"b" # c',
    "echo 'sem \\ escape' $HOME ${X:-y}",
    'FROM node:lts-alpine AS base',
    'chave: "valor" # comentário',
    '[servidor]',
    'func main() { /* bloco */ return }',
    '"""abre',
    '`cru',
    '$x = 1; // fim',
    '',
    '   ',
    '\u0000\t~!@',
  ]
  for (const linguagem of LINGUAGENS_GENERICAS) {
    for (const linha of linhas) {
      const { tokens } = tokenizarLinhaGenerica(linha, linguagem)
      assert.equal(tokens.map((t) => t.text).join(''), linha, `${linguagem}: ${JSON.stringify(linha)}`)
    }
  }
})

test('Python: comentário, string, número, palavras-chave, literais e a string de várias linhas', () => {
  const { tokens } = tokenizarLinha('def ola(n=1):  # diz oi', 'python')
  assert.deepEqual(de(tokens, 'keyword'), ['def'])
  assert.deepEqual(de(tokens, 'number'), ['1'])
  assert.deepEqual(de(tokens, 'comment'), ['# diz oi'])
  assert.deepEqual(de(tokenizarLinha('return None if x else True', 'python').tokens, 'null'), ['None'])
  const abre = tokenizarLinha('doc = """começa', 'python')
  assert.notEqual(abre.fim, '')
  const meio = tokenizarLinha('# não é comentário aqui', 'python', abre.fim)
  assert.deepEqual(de(meio.tokens, 'string'), ['# não é comentário aqui'])
  const fecha = tokenizarLinha('termina""" + x', 'python', meio.fim)
  assert.deepEqual(de(fecha.tokens, 'string'), ['termina"""'])
  assert.equal(fecha.fim, '')
})

test('Go: comentário de bloco que atravessa linhas e a string crua com crase', () => {
  const a = tokenizarLinha('x := 1 /* começa', 'go')
  assert.deepEqual(de(a.tokens, 'comment'), ['/* começa'])
  const b = tokenizarLinha('ainda */ return nil', 'go', a.fim)
  assert.deepEqual(de(b.tokens, 'comment'), ['ainda */'])
  assert.deepEqual(de(b.tokens, 'keyword'), ['return'])
  assert.deepEqual(de(b.tokens, 'null'), ['nil'])
  const cru = tokenizarLinha('s := `C:\\pasta', 'go')
  assert.deepEqual(de(cru.tokens, 'string'), ['`C:\\pasta'])
  const fim = tokenizarLinha('fim` // ok', 'go', cru.fim)
  assert.deepEqual(de(fim.tokens, 'string'), ['fim`'])
  assert.deepEqual(de(fim.tokens, 'comment'), ['// ok'])
  assert.deepEqual(de(tokenizarLinha('func main() {', 'go').tokens, 'keyword'), ['func'])
})

test('PHP: variáveis, palavras sem caixa, os dois comentários de linha', () => {
  const { tokens } = tokenizarLinha('if ($x === TRUE) { echo "oi"; } # fim', 'php')
  assert.deepEqual(de(tokens, 'attr'), ['$x'])
  assert.deepEqual(de(tokens, 'keyword'), ['if', 'echo'])
  assert.deepEqual(de(tokens, 'boolean'), ['TRUE'])
  assert.deepEqual(de(tokens, 'comment'), ['# fim'])
  assert.deepEqual(de(tokenizarLinha('return 1; // fim', 'php').tokens, 'comment'), ['// fim'])
})

test('shell: o # só comenta depois de espaço; aspas simples sem escape; variáveis', () => {
  const { tokens } = tokenizarLinha('echo a#b $# ${PORT} # fim', 'shell')
  assert.deepEqual(de(tokens, 'comment'), ['# fim'])
  assert.deepEqual(de(tokens, 'attr'), ['$#', '${PORT}'])
  assert.deepEqual(de(tokenizarLinha("echo 'a\\' b", 'shell').tokens, 'string'), ["'a\\'"])
  assert.deepEqual(de(tokenizarLinha('if [ -f x ]; then exit 1; fi', 'shell').tokens, 'keyword'), ['if', 'then', 'exit', 'fi'])
})

test('Dockerfile: a instrução é a primeira palavra; o # do meio da linha é do shell', () => {
  const { tokens } = tokenizarLinha('RUN echo from # não é comentário', 'dockerfile')
  assert.deepEqual(de(tokens, 'keyword'), ['RUN'])
  assert.deepEqual(de(tokens, 'comment'), [])
  assert.deepEqual(de(tokenizarLinha('from node:lts-alpine as base', 'dockerfile').tokens, 'keyword'), ['from', 'as'])
  assert.deepEqual(de(tokenizarLinha('  # syntax=docker/dockerfile:1', 'dockerfile').tokens, 'comment'), [
    '# syntax=docker/dockerfile:1',
  ])
  assert.deepEqual(de(tokenizarLinha('ENV PORT=$PORT', 'dockerfile').tokens, 'attr'), ['$PORT'])
})

test('YAML: a chave, o item de lista, literais e comentário', () => {
  const { tokens } = tokenizarLinha('  - nome: "api" # o serviço', 'yaml')
  assert.deepEqual(de(tokens, 'key'), ['nome'])
  assert.deepEqual(de(tokens, 'string'), ['"api"'])
  assert.deepEqual(de(tokens, 'comment'), ['# o serviço'])
  assert.ok(de(tokens, 'punctuation').includes('-'))
  assert.deepEqual(de(tokenizarLinha('ativo: true', 'yaml').tokens, 'boolean'), ['true'])
  assert.deepEqual(de(tokenizarLinha('url: http://x#y', 'yaml').tokens, 'comment'), [], 'o # colado não comenta')
})

test('TOML: tabela, chave com ponto e a string de várias linhas', () => {
  assert.deepEqual(de(tokenizarLinha('[[rotas]]', 'toml').tokens, 'tag'), ['[[rotas]]'])
  const { tokens } = tokenizarLinha('servidor.porta = 8080 # padrão', 'toml')
  assert.deepEqual(de(tokens, 'key'), ['servidor.porta'])
  assert.deepEqual(de(tokens, 'number'), ['8080'])
  assert.deepEqual(de(tokens, 'comment'), ['# padrão'])
  const a = tokenizarLinha('texto = """', 'toml')
  assert.notEqual(a.fim, '')
  assert.deepEqual(de(tokenizarLinha('linha = 1', 'toml', a.fim).tokens, 'string'), ['linha = 1'])
})

test('um estado de outra linguagem ou forjado não quebra a linha', () => {
  for (const estado of ['c9', 's7', 'xyz', '3b', 'c-1']) {
    const { tokens } = tokenizarLinhaGenerica('x = 1', 'python', estado)
    assert.equal(tokens.map((t) => t.text).join(''), 'x = 1', estado)
  }
})

test('o texto inteiro pelo highlight, e o marcador de comentário de cada linguagem', () => {
  const codigo = 'import os\nPORT = int(os.environ["PORT"])  # porta\n'
  const tokens = highlight(codigo, 'python')
  assert.equal(tokens.map((t) => t.text).join(''), codigo)
  assert.deepEqual(de(tokens, 'comment'), ['# porta'])
  const esperado: Record<string, string> = {
    python: '#',
    go: '//',
    php: '//',
    ruby: '#',
    shell: '#',
    dockerfile: '#',
    yaml: '#',
    toml: '#',
  }
  assert.deepEqual({ ...MARCADOR_DE_COMENTARIO }, esperado)
  // Toda linguagem nova passa pelo despachante (o switch sem default).
  for (const l of LINGUAGENS_GENERICAS) assert.ok(tokenizarLinha('a', l as Language).tokens.length > 0, l)
})
