// Editor de scripts nos três idiomas via Vite e react-dom/server: trechos
// prontos (com JS válido em cada língua), autocompletar de pm.* e tela desenhada.
import assert from 'node:assert/strict'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, afterEach, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type FunctionComponent } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'
import type * as I18n from '../../src/i18n/index.ts'
import { definirIdioma, IDIOMAS, textosDe, type Idioma } from '../../src/i18n/index.ts'
import {
  membrosPm,
  nomeDe,
  sugestoesPm,
  trechosAgrupados,
  trechosProntos,
} from '../../src/lib/script-snippets.ts'

const IDIOMAS_TODOS: Idioma[] = IDIOMAS.map((i) => i.valor)

/**
 * Palavras que só o português dos trechos e do editor tem. Se uma delas aparece
 * com o inglês ou o espanhol em vigor, algum texto ficou escrito direto no código.
 */
const SO_PORTUGUES =
  /Requisição|requisição|Pré-requisição|Pós-resposta|Trechos|trecho|Confere|Grava|Apaga|Lê uma|Roda |Escreve|Acrescenta|Adiciona|Remove uma|Define uma variável|resposta\b|O status é|dados|senha|sessao|texto_procurado|Nome da requisição|Setas escolhem|Editor de texto|Erros no código|\blinha\b/

afterEach(() => {
  definirIdioma('pt-BR')
})

test('os trechos têm os mesmos ids, fases e ordem em toda língua', () => {
  const base = trechosProntos(textosDe('pt-BR')).map((t) => [t.id, t.fase])
  for (const idioma of IDIOMAS_TODOS) {
    assert.deepEqual(
      trechosProntos(textosDe(idioma)).map((t) => [t.id, t.fase]),
      base,
      idioma,
    )
  }
})

test('o código de cada trecho é JavaScript válido em toda língua', () => {
  for (const idioma of IDIOMAS_TODOS) {
    for (const trecho of trechosProntos(textosDe(idioma))) {
      // `new Function` só compila: nada roda, e `pm` nem precisa existir.
      assert.doesNotThrow(() => new Function(trecho.codigo), `${idioma} ${trecho.id}:\n${trecho.codigo}`)
    }
  }
})

test('em inglês e em espanhol os trechos não têm português, nem no código', () => {
  for (const idioma of ['en', 'es'] as const) {
    for (const trecho of trechosProntos(textosDe(idioma))) {
      const tudo = `${trecho.titulo}\n${trecho.descricao}\n${trecho.categoria}\n${trecho.codigo}`
      assert.doesNotMatch(tudo, SO_PORTUGUES, `${idioma} ${trecho.id}`)
    }
  }
  const status = (idioma: Idioma) => trechosProntos(textosDe(idioma)).find((t) => t.id === 'status-200')?.codigo
  assert.equal(status('en'), "pm.test('Status is 200', () => {\n  pm.response.to.have.status(200)\n})")
  assert.equal(status('es'), "pm.test('El estado es 200', () => {\n  pm.response.to.have.status(200)\n})")
})

test('trocar o idioma troca os trechos e a busca na hora, e voltar devolve o pt-BR', () => {
  const pt = trechosProntos()
  assert.equal(trechosAgrupados('test')[0].categoria, 'Testes da resposta')

  definirIdioma('en')
  assert.notEqual(trechosProntos(), pt)
  assert.equal(trechosAgrupados('test')[0].categoria, 'Response tests')
  // A busca procura na língua da tela.
  const achados = trechosAgrupados('test', 'environment variable').flatMap((g) => g.trechos)
  assert.ok(achados.some((t) => t.id === 'definir-ambiente'))

  definirIdioma('es')
  assert.ok(trechosAgrupados('prerequest', 'entorno').flatMap((g) => g.trechos).some((t) => t.id === 'definir-ambiente'))

  definirIdioma('pt-BR')
  // A mesma lista de antes: montada uma vez por idioma.
  assert.equal(trechosProntos(), pt)
})

test('o autocompletar tem os mesmos membros em toda língua, com descrição e assinatura traduzidas', () => {
  const base = membrosPm(textosDe('pt-BR')).map((m) => [m.caminho, m.tipo, m.fase])
  for (const idioma of IDIOMAS_TODOS) {
    const membros = membrosPm(textosDe(idioma))
    assert.deepEqual(
      membros.map((m) => [m.caminho, m.tipo, m.fase]),
      base,
      idioma,
    )
    for (const m of membros) {
      assert.ok(m.descricao?.trim(), `${idioma} ${m.caminho} sem descrição`)
      // Função sem argumentos continua `()`: é assim que completarMembro põe
      // o cursor depois dos parênteses.
      if (m.tipo === 'funcao') assert.ok(m.assinatura?.startsWith('('), `${idioma} ${m.caminho}`)
    }
  }
  const set = (idioma: Idioma) => membrosPm(textosDe(idioma)).find((m) => m.caminho === 'pm.environment.set')
  assert.deepEqual(
    [set('pt-BR')?.assinatura, set('en')?.assinatura, set('es')?.assinatura],
    ['(nome, valor)', '(name, value)', '(nombre, valor)'],
  )
})

test('as descrições em pt-BR fazem a contração e a concordância', () => {
  // Antes saíam 'de o ambiente', 'em a coleção' e '1 sugestões': a frase era
  // montada como se a preposição não se juntasse ao artigo.
  const descricao = (caminho: string) => membrosPm(textosDe('pt-BR')).find((m) => m.caminho === caminho)?.descricao
  assert.equal(descricao('pm.environment.get'), 'Lê uma variável do ambiente.')
  assert.equal(descricao('pm.collectionVariables.set'), 'Define uma variável na coleção.')
  assert.equal(descricao('pm.globals.has'), 'Diz se a variável global existe e está ativa.')
  assert.equal(descricao('pm.iterationData.unset'), 'Remove uma variável da linha de dados.')
  for (const m of membrosPm(textosDe('pt-BR'))) {
    assert.doesNotMatch(m.descricao, /\b(de|em) (o|a|os|as) /, m.caminho)
  }
  const anuncio = textosDe('pt-BR').scripts.autocompletar.anuncio
  assert.match(anuncio(1, 'pm.test', 'x.'), /^1 sugestão\. /)
  assert.match(anuncio(3, 'pm.test', 'x.'), /^3 sugestões\. /)
})

test('toda palavra das assinaturas é traduzida ou é termo técnico', () => {
  // Os que ficam como estão em toda língua: nomes do JavaScript e do Postman.
  const TECNICOS = new Set(['fn', 'callback', 'header', 'params', 'url', 'template'])
  const parametros = textosDe('pt-BR').scripts.parametros
  for (const m of membrosPm(textosDe('pt-BR'))) {
    for (const palavra of m.assinatura?.match(/[A-Za-z]+/g) ?? []) {
      assert.ok(Object.hasOwn(parametros, palavra) || TECNICOS.has(palavra), `${m.caminho}: ${palavra}`)
    }
  }
  for (const idioma of ['en', 'es'] as const) {
    for (const m of membrosPm(textosDe(idioma))) {
      assert.doesNotMatch(m.descricao, SO_PORTUGUES, `${idioma} ${m.caminho}`)
    }
  }
})

test('sugestoesPm oferece as descrições do idioma em vigor', () => {
  const descricaoDoJson = () =>
    sugestoesPm('pm.response.js', 'pm.response.js'.length, 'test')?.itens.find((m) => nomeDe(m) === 'json')?.descricao
  assert.equal(descricaoDoJson(), 'O corpo interpretado como JSON. Lança um erro se não for.')
  definirIdioma('en')
  assert.equal(descricaoDoJson(), 'The body parsed as JSON. Throws an error if it is not.')
  definirIdioma('es')
  assert.equal(descricaoDoJson(), 'El cuerpo interpretado como JSON. Lanza un error si no lo es.')
})

// ---- A tela desenhada ----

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
})

after(async () => {
  await vite?.close()
})

async function componente<P>(arquivo: string, nome: string): Promise<FunctionComponent<P>> {
  const modulo = await vite.ssrLoadModule(arquivo)
  return modulo[nome] as FunctionComponent<P>
}

/**
 * O HTML com as entidades mais comuns desfeitas, para comparar com o texto do
 * dicionário, e sem `class` e `style`: as classes do Tailwind têm palavras em
 * português (o contador `linha` da calha) que não são texto da tela.
 */
function legivel(html: string): string {
  return html
    .replace(/ (class|style)="[^"]*"/g, '')
    .replace(/&quot;/g, '"')
    .replace(/&#x27;/g, "'")
    .replace(/&amp;/g, '&')
}

test('ScriptsEditor fala a língua em vigor: abas, ajuda, exemplo, trechos e o nome do campo', async () => {
  const ScriptsEditor = await componente<object>('/src/components/scripts-editor.tsx', 'ScriptsEditor')
  const props = { value: { preRequest: '', test: '' }, onChange: () => {}, verificar: null, idPrefix: 'x' }
  const desenhar = () => legivel(renderToStaticMarkup(createElement(ScriptsEditor, props)))

  const pt = desenhar()
  for (const esperado of [
    'Pré-requisição',
    'Pós-resposta',
    'aria-label="Fase do script"',
    'Roda antes de enviar',
    "placeholder=\"// Ex.: pm.environment.set('agora', Date.now())\"",
    'aria-label="Script de pré-requisição"',
    'Trechos',
    'title="Ocultar trechos"',
    'placeholder="Buscar trechos"',
    'Requisição',
    'Adicionar header',
    '>vazio<',
    'Tab recua',
  ]) {
    assert.ok(pt.includes(esperado), `pt-BR: falta ${esperado}`)
  }

  i18n.definirIdioma('en')
  const en = desenhar()
  for (const esperado of [
    'Pre-request',
    'Post-response',
    'aria-label="Script phase"',
    'Runs before sending',
    "placeholder=\"// E.g.: pm.environment.set('now', Date.now())\"",
    'aria-label="Pre-request script"',
    'title="Hide snippets"',
    'placeholder="Search snippets"',
    'Add a header',
    '>empty<',
    'Tab indents',
  ]) {
    assert.ok(en.includes(esperado), `en: falta ${esperado}`)
  }
  assert.doesNotMatch(en, SO_PORTUGUES)

  i18n.definirIdioma('es')
  const es = desenhar()
  for (const esperado of [
    'Pre-solicitud',
    'Post-respuesta',
    'aria-label="Fase del script"',
    'Se ejecuta antes de enviar',
    'aria-label="Script de pre-solicitud"',
    'Agregar un header',
    '>vacío<',
    'Tab aplica sangría',
  ]) {
    assert.ok(es.includes(esperado), `es: falta ${esperado}`)
  }
  assert.doesNotMatch(es, SO_PORTUGUES)

  i18n.definirIdioma('pt-BR')
  assert.equal(desenhar(), pt)
})

test('a lista de erros do editor de código fala a língua em vigor', async () => {
  const ListaDeErros = await componente<object>('/src/components/code-editor-erros.tsx', 'ListaDeErros')
  const props = {
    id: 'e',
    erros: [
      { line: 3, column: 5, message: 'Unexpected token' },
      { line: 7, message: 'Unexpected end of input' },
    ],
    onIr: () => {},
  }
  const desenhar = () => legivel(renderToStaticMarkup(createElement(ListaDeErros, props)))

  const pt = desenhar()
  assert.ok(pt.includes('2 erros no código. O primeiro, na linha 3, coluna 5: Unexpected token'))
  assert.ok(pt.includes('aria-label="Erros no código"'))
  assert.ok(pt.includes('title="Ir para o erro"'))
  assert.ok(pt.includes('linha 7:'))

  i18n.definirIdioma('en')
  const en = desenhar()
  assert.ok(en.includes('2 errors in the code. The first is on line 3, column 5: Unexpected token'))
  assert.ok(en.includes('line 7:'))
  assert.doesNotMatch(en, SO_PORTUGUES)

  i18n.definirIdioma('es')
  const es = desenhar()
  assert.ok(es.includes('2 errores en el código. El primero, en la línea 3, columna 5: Unexpected token'))
  assert.ok(es.includes('title="Ir al error"'))

  i18n.definirIdioma('pt-BR')
  assert.equal(desenhar(), pt)
})
