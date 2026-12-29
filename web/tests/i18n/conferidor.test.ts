// O conferidor de texto solto (scripts/conferir-textos.ts), com arquivos de
// exemplo escritos aqui mesmo: o que ele tem de acusar, o que tem de deixar
// passar, e a linha de comando sobre um diretório temporário.
import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import {
  conferirCodigo,
  parecePortugues,
  pareceTexto,
  principal,
  resumirPorDiretorio,
} from '../../scripts/conferir-textos.ts'

/** Só o tipo e o texto de cada ocorrência, para comparar sem posição. */
const achados = (codigo: string, arquivo = 'x.tsx') =>
  conferirCodigo(codigo, arquivo).map((o) => `${o.tipo}: ${o.texto}`)

test('pareceTexto separa frase de código, sigla e exceção', async (t) => {
  const casos: [string, boolean][] = [
    ['Salvar', true],
    ['Nenhum resultado', true],
    ['não salva', true],
    ['(aprox.)', true],
    ['Content-Type das partes', true],
    ['Console', true],
    // Sem palavra de verdade.
    ['', false],
    ['·', false],
    ['—', false],
    ['200', false],
    ['x', false],
    // Siglas, nomes próprios e os termos que o guia manda não traduzir.
    ['GET', false],
    ['JSON', false],
    ['OAuth 2.0', false],
    ['cURL', false],
    ['Postman', false],
    ['Headers', false],
    ['Params · Headers · Body', false],
    ['API key', false],
    ['Bearer', false],
    ['1.5 ms', false],
    ['Ctrl+Enter', false],
    // Código: caminho, propriedade, variável, identificador, amostra de JSON.
    ['application/json', false],
    ['https://api.exemplo.com/v1', false],
    ['pm.environment.get', false],
    ['{{baseUrl}}', false],
    ['{{baseUrl}}/users', false],
    ['x-api-key', false],
    ['pt-BR', false],
    ['onClick', false],
    ['{\n  "campo": "valor"\n}', false],
    ['[1, 2]', false],
  ]
  for (const [texto, esperado] of casos) {
    await t.test(JSON.stringify(texto), () => assert.equal(pareceTexto(texto), esperado))
  }
})

test('acusa texto JSX, inclusive em expressão filha', () => {
  const codigo = `
export function A({ salvando, n }: { salvando: boolean; n: number }) {
  return (
    <div>
      Nenhuma coleção selecionada.
      <span>{salvando ? 'Salvando' : 'Salvar'}</span>
      <span>{n > 0 && 'tem itens'}</span>
      <span>{plural(n, 'requisição', 'requisições')}</span>
      <>Fragmento</>
    </div>
  )
}`
  assert.deepEqual(achados(codigo), [
    'texto JSX: Nenhuma coleção selecionada.',
    "texto JSX: 'Salvando'",
    "texto JSX: 'Salvar'",
    "texto JSX: 'tem itens'",
    "texto JSX: 'requisição'",
    "texto JSX: 'requisições'",
    'texto JSX: Fragmento',
  ])
})

test('acusa atributos de texto e deixa os outros', () => {
  const codigo = `
const B = ({ url }: { url: string }) => (
  <div className="flex items-center gap-2" data-estado="aberto" id="painel-principal">
    <button title="Copiar a URL" aria-label={'Fechar o painel'} type="button" />
    <input placeholder="Buscar por nome" name="busca" />
    <img alt="Logotipo" src="/logo.svg" />
    <Campo label="Nome da variável" emptyHint="Nada por aqui" keyPlaceholder="chave" />
    <a title={\`\${url} — clique para copiar\`} href={url} rel="noreferrer" />
    <input placeholder="application/json" />
    <input placeholder={'{{baseUrl}}'} />
    <Campo label={<b>negrito</b>} />
  </div>
)`
  assert.deepEqual(achados(codigo), [
    'atributo title: "Copiar a URL"',
    "atributo aria-label: 'Fechar o painel'",
    'atributo placeholder: "Buscar por nome"',
    'atributo alt: "Logotipo"',
    'atributo label: "Nome da variável"',
    'atributo emptyHint: "Nada por aqui"',
    'atributo keyPlaceholder: "chave"',
    'atributo title: `${url} — clique para copiar`',
    'texto JSX: negrito',
  ])
})

test('acusa toast, avisos do navegador, reportError, erros e document.title', () => {
  const codigo = `
import { toast } from 'sonner'
export async function c(err: unknown) {
  toast.error('Não foi possível salvar.')
  toast('Pronto', { description: 'A coleção foi importada.' })
  toast.success(\`Importadas \${3} requisições\`)
  if (!confirm('Excluir a coleção?')) return
  window.alert('Atenção')
  reportError(err, 'Não foi possível carregar as coleções.')
  document.title = 'Resqui — cliente'
  throw new ApiError('O servidor fechou o fluxo antes de começar.', 0)
}
export function d() {
  throw new Error('não foi possível ler o arquivo')
}
const ABAS = [{ id: 'geral', rotulo: 'Geral', icone: 'engrenagem' }]
console.log('isto é log, não é tela')
`
  assert.deepEqual(achados(codigo, 'c.ts'), [
    "chamada toast.error: 'Não foi possível salvar.'",
    "chamada toast: 'Pronto'",
    "propriedade description: 'A coleção foi importada.'",
    'chamada toast.success: `Importadas ${3} requisições`',
    "chamada confirm: 'Excluir a coleção?'",
    "chamada window.alert: 'Atenção'",
    "chamada reportError: 'Não foi possível carregar as coleções.'",
    "document.title: 'Resqui — cliente'",
    "new ApiError: 'O servidor fechou o fluxo antes de começar.'",
    "new Error: 'não foi possível ler o arquivo'",
    "propriedade rotulo: 'Geral'",
  ])
})

test('deixa passar código, símbolos, o que vem do dicionário e o marcado como texto fixo', () => {
  const codigo = `
export function E({ t, url }: { t: Textos; url: string }) {
  return (
    <div title={t.comum.acoes.copiar} aria-label={t.comum.acoes.fechar}>
      {t.comum.acoes.salvar} · {url} — {'·'}
      <code>pm.environment.set('token', valor)</code>
      <p>Use <kbd>Ctrl+Enter</kbd> ou <code>{'{{variavel}}'}</code></p>
      <span>GET</span> <span>OAuth 2.0</span> <span>1.5 ms</span>
      {/* texto-fixo: nome do produto com o slogan, igual em toda língua */}
      <span>Resqui, o cliente</span>
      <span title="Ver detalhes">x</span> {/* texto-fixo: dica de demonstração */}
    </div>
  )
}
// texto-fixo: erro de programação, nunca chega à tela
export const ERRO = () => new Error('use dentro do provedor')
export function f() {
  // texto-fixo sem motivo não vale:
  throw new Error('isto aparece')
}
`
  assert.deepEqual(achados(codigo), ['texto JSX: Use', 'texto JSX: ou', "new Error: 'isto aparece'"])
})

test('parecePortugues só aceita frase em português, não classe nem amostra', async (t) => {
  const casos: [string, boolean, boolean?][] = [
    ['Sem corpo', true],
    ['Headers da coleção', true],
    ['Nova: vale só nesta execução.', true],
    ['Binário', true],
    ['Requisições', true],
    // Palavra solta, minúscula e acentuada: só conta como argumento de plural —
    // fora dali é valor de união ('coleção' | 'ambiente').
    ['coleção', false],
    ['requisição', true, true],
    // Classes, amostras em inglês e palavras sem marca de língua.
    ['flex items-center gap-2', false],
    ['text-muted-foreground truncate', false],
    ['sky blue', false],
    ['Jonathon Kunze', false],
    ['noopener noreferrer', false],
    ['Geral', false],
  ]
  for (const [texto, esperado, dePlural] of casos) {
    await t.test(JSON.stringify(texto), () => assert.equal(parecePortugues(texto, dePlural), esperado))
  }
})

test('acusa frase em qualquer lugar: lista, retorno, variável, setter, plural fora do JSX', () => {
  const codigo = `
const MODOS = [['none', 'Sem corpo'], ['raw', 'Raw']]
const VARIAVEIS = [{ nome: '$guid', sobre: 'UUID v4 em minúsculas' }]
const ROTULOS: Record<string, string> = { none: 'Sem autenticação', binary: 'Binário' }
export function validar(n: number) {
  if (n < 1) return 'O número de iterações precisa ser pelo menos 1.'
  return null
}
export function F({ n, setErro }: { n: number; setErro: (s: string) => void }) {
  const resumo = \`Coleção criada: \${plural(n, 'requisição', 'requisições')}\`
  setErro('Não foi possível salvar o exemplo.')
  return <p>{resumo}</p>
}
`
  assert.deepEqual(achados(codigo), [
    "literal em lista: 'Sem corpo'",
    "literal em propriedade sobre: 'UUID v4 em minúsculas'",
    "literal em propriedade none: 'Sem autenticação'",
    "literal em propriedade binary: 'Binário'",
    "literal em retorno: 'O número de iterações precisa ser pelo menos 1.'",
    "literal em variável resumo: `Coleção criada: ${plural(n, 'requisição', 'requisições')}`",
    "literal em argumento de plural: 'requisição'",
    "literal em argumento de plural: 'requisições'",
    "literal em argumento de setErro: 'Não foi possível salvar o exemplo.'",
  ])
})

test('a regra geral deixa os lugares de código: classe, import, tipo, comparação, chave, log', () => {
  const codigo = `
import { coisa } from './módulo de exemplo'
type Escopo = 'coleção' | 'pasta de cima'
export function G({ escopo, ativo }: { escopo: Escopo; ativo: boolean }) {
  if (escopo === 'pasta de cima') console.log('não é tela: é log de quem desenvolve')
  switch (escopo) {
    case 'pasta de cima':
      break
  }
  const mapa = { 'pasta de cima': 1 }
  console.warn(\`aviso de depuração \${mapa['pasta de cima']}\`)
  return (
    <div className={cn('flex gap-2', ativo ? 'bg-acento é ativo' : 'opacidade de fundo')} style={{}}>
      <code>{'pm.test("o status é 200")'}</code>
    </div>
  )
}
`
  assert.deepEqual(achados(codigo), [])
})

test('acusa formatação de data e número fora do idioma em vigor', () => {
  const codigo = `
export function H(d: Date, n: number, locale: string) {
  const a = d.toLocaleString()
  const b = n.toLocaleString('pt-BR')
  const c = d.toLocaleTimeString(undefined, { hour: '2-digit' })
  const e = new Intl.NumberFormat('pt-BR').format(n)
  // Com o idioma vindo de fora — localeDoIntl() — passa.
  const f = d.toLocaleDateString(locale)
  const g = new Intl.DateTimeFormat(localeDoIntl()).format(d)
  return [a, b, c, e, f, g]
}
`
  assert.deepEqual(achados(codigo, 'h.ts'), [
    'formatação fora do idioma: d.toLocaleString()',
    "formatação fora do idioma: n.toLocaleString('pt-BR')",
    "formatação fora do idioma: d.toLocaleTimeString(undefined, { hour: '2-digit' })",
    "formatação fora do idioma: new Intl.NumberFormat('pt-BR')",
  ])
})

test('a posição relatada é a da primeira letra, contada a partir de 1', () => {
  const codigo = 'const a = (\n  <p>\n    Olá\n  </p>\n)\n'
  const [o] = conferirCodigo(codigo, 'a.tsx')
  assert.deepEqual({ linha: o.linha, coluna: o.coluna, texto: o.texto }, { linha: 3, coluna: 5, texto: 'Olá' })
})

test('linha de comando: código de saída, caminhos e resumo por diretório', () => {
  const raiz = mkdtempSync(join(tmpdir(), 'resqui-conferir-'))
  try {
    mkdirSync(join(raiz, 'components'))
    mkdirSync(join(raiz, 'lib'))
    mkdirSync(join(raiz, 'limpo'))
    writeFileSync(join(raiz, 'components', 'a.tsx'), 'export const A = () => <p>Olá <b>mundo</b></p>\n')
    writeFileSync(join(raiz, 'lib', 'b.ts'), "export const b = () => { throw new Error('quebrou') }\n")
    writeFileSync(join(raiz, 'lib', 'notas.md'), 'Texto solto que não é código.\n')
    writeFileSync(join(raiz, 'limpo', 'c.tsx'), 'export const C = ({ t }: { t: { x: string } }) => <p>{t.x}</p>\n')

    const saida: string[] = []
    const escrever = (s: string) => void saida.push(s)

    assert.equal(principal([join(raiz, 'limpo')], escrever), 0)
    assert.deepEqual(saida, ['nenhum texto solto'])

    saida.length = 0
    assert.equal(principal([join(raiz, 'components'), join(raiz, 'lib')], escrever), 1)
    assert.equal(saida.length, 4)
    assert.match(saida[0], /components[\\/]a\.tsx:1:27: texto JSX: "Olá"$/)
    assert.match(saida[1], /components[\\/]a\.tsx:1:34: texto JSX: "mundo"$/)
    assert.match(saida[2], /lib[\\/]b\.ts:1:\d+: new Error: "'quebrou'"$/)
    assert.equal(
      saida[3],
      '3 textos soltos em 2 arquivos: mova-os para os dicionários (src/i18n/locales)',
    )

    saida.length = 0
    assert.equal(principal(['--resumo', raiz], escrever), 1)
    assert.equal(saida.length, 3)
    assert.match(saida[0], /^ {5}2 {2}.*components$/)
    assert.match(saida[1], /^ {5}1 {2}.*lib$/)

    saida.length = 0
    assert.equal(principal([join(raiz, 'nao-existe')], escrever), 2)
    assert.match(saida[0], /^caminho inexistente: /)
  } finally {
    rmSync(raiz, { recursive: true, force: true })
  }
})

test('resumirPorDiretorio ordena do maior para o menor', () => {
  const o = (arquivo: string) => ({ arquivo, linha: 1, coluna: 1, texto: 'x', tipo: 'texto JSX' })
  assert.deepEqual(resumirPorDiretorio([o('src/a.tsx'), o('src/lib/b.ts'), o('src/lib/c.ts')]), [
    ['src/lib', 2],
    ['src', 1],
  ])
})

test('os dicionários não são conferidos: é lá que o texto mora', () => {
  const web = (c: string) => fileURLToPath(new URL(`../../${c}`, import.meta.url))
  const saida: string[] = []
  const codigo = principal([web('src/i18n/locales')], (s) => void saida.push(s))
  assert.equal(codigo, 0, 'src/i18n/locales')
  assert.deepEqual(saida, ['nenhum texto solto'], 'src/i18n/locales')
  // A exceção é o diretório do dicionário, não o resto de src/i18n.
  assert.ok(conferirCodigo('const x = <p>Sem resposta</p>', 'src/i18n/outro.tsx').length > 0)
})

test('a base da internacionalização não tem texto solto', () => {
  const saida: string[] = []
  const web = (c: string) => fileURLToPath(new URL(`../../${c}`, import.meta.url))
  const codigo = principal(
    [web('src/i18n'), web('src/components/settings/general-settings.tsx')],
    (s) => void saida.push(s),
  )
  assert.deepEqual(saida, ['nenhum texto solto'])
  assert.equal(codigo, 0)
})

// O conferidor no `npm test`: daqui em diante, um texto escrito direto no
// código de web/src quebra a suíte, e a mensagem diz onde ele está.
test('web/src inteiro não tem texto solto', () => {
  const saida: string[] = []
  const codigo = principal([fileURLToPath(new URL('../../src', import.meta.url))], (s) => void saida.push(s))
  assert.deepEqual(saida, ['nenhum texto solto'], saida.join('\n'))
  assert.equal(codigo, 0)
})
