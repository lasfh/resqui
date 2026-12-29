// Textos dos serviços em contêiner nos três idiomas: glossário, termos
// proibidos na tela e conferência cruzada com as predefinições do servidor
// (todo exemplo lê PORT e escuta em 0.0.0.0).
import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { textosDe, type Idioma } from '../../src/i18n/index.ts'

/** Todo texto de um namespace, com as funções chamadas com amostras. */
function todos(obj: unknown, saida: string[] = []): string[] {
  for (const valor of Object.values(obj as Record<string, unknown>)) {
    if (typeof valor === 'string') saida.push(valor)
    else if (typeof valor === 'function') {
      const r = (valor as (...a: unknown[]) => unknown)(...Array.from({ length: valor.length }, () => 'x'))
      if (typeof r === 'string') saida.push(r)
    } else if (valor && typeof valor === 'object') todos(valor, saida)
  }
  return saida
}

const IDIOMAS: Idioma[] = ['pt-BR', 'en', 'es']

test('nunca "guarda" na tela, nem "fluxo" sozinho para SSE', () => {
  const proibidas: Record<Idioma, RegExp[]> = {
    'pt-BR': [/\bguarda\b/i, /\bfluxos?\b/i],
    en: [/\bguard\b/i, /\bflows?\b/i],
    es: [/\bguardia\b/i, /\bflujos?\b/i],
  }
  for (const idioma of IDIOMAS) {
    for (const texto of todos(textosDe(idioma).servicos)) {
      for (const re of proibidas[idioma]) assert.doesNotMatch(texto, re, `${idioma}: ${texto}`)
    }
  }
})

test('o glossário dos serviços (contrato 11, §1)', () => {
  const casos: [string, (i: Idioma) => string, string, string, string][] = [
    ['serviço', (i) => textosDe(i).servicos.lista.titulo, 'Serviços', 'Services', 'Servicios'],
    ['predefinição', (i) => textosDe(i).servicos.config.modos.preset, 'Predefinição', 'Preset', 'Preajuste'],
    ['imagem pronta', (i) => textosDe(i).servicos.config.modos.image, 'Imagem pronta', 'Ready-made image', 'Imagen lista'],
    ['Dockerfile próprio', (i) => textosDe(i).servicos.config.modos.dockerfile, 'Dockerfile próprio', 'Own Dockerfile', 'Dockerfile propio'],
    ['prefixo', (i) => textosDe(i).servicos.config.prefixo, 'Prefixo', 'Prefix', 'Prefijo'],
    [
      'internet na construção',
      (i) => textosDe(i).servicos.config.redeConstrucao,
      'Internet na construção',
      'Internet while building',
      'Internet al construir',
    ],
    ['console', (i) => textosDe(i).servicos.config.console, 'Console', 'Console', 'Consola'],
    ['Aprovar e ligar', (i) => textosDe(i).servicos.aprovacao.aprovarELigar, 'Aprovar e ligar', 'Approve and turn on', 'Aprobar y encender'],
    ['dormindo', (i) => textosDe(i).servicos.estados.sleeping, 'Dormindo', 'Sleeping', 'Dormido'],
    ['Baixar a imagem', (i) => textosDe(i).servicos.imagem.baixar(0), 'Baixar a imagem', 'Download the image', 'Descargar la imagen'],
  ]
  for (const [termo, ler, pt, en, es] of casos) assert.deepEqual([ler('pt-BR'), ler('en'), ler('es')], [pt, en, es], termo)
})

const PREDEFINICOES_GO = fileURLToPath(new URL('../../../internal/adapter/outbound/containerservice/presets.go', import.meta.url))

test('todo exemplo das predefinições lê PORT e escuta em 0.0.0.0', { skip: !existsSync(PREDEFINICOES_GO) }, () => {
  const fonte = readFileSync(PREDEFINICOES_GO, 'utf8')
  const exemplos = [...fonte.matchAll(/const (example\w+) = `([^`]*)`/g)].map((m) => ({ nome: m[1], codigo: m[2] }))
  assert.ok(exemplos.length >= 6, `achei ${exemplos.length} exemplos`)
  for (const { nome, codigo } of exemplos) {
    // O go.mod não é servidor; o router.php não escuta: quem escuta é o
    // `php -S` do comando, conferido abaixo.
    if (nome === 'exampleGoMod' || nome === 'examplePHP') continue
    assert.match(codigo, /PORT/, `${nome} lê PORT`)
    assert.match(codigo, /0\.0\.0\.0/, `${nome} escuta em 0.0.0.0`)
  }
  assert.match(fonte, /php -S 0\.0\.0\.0:\$PORT/, 'o PHP escuta em 0.0.0.0, na porta de PORT')
})

test('o rótulo do modo não é "Ambiente" (o recurso Ambientes), e o espanhol sem decalques (tela-10)', () => {
  assert.deepEqual(
    IDIOMAS.map((i) => textosDe(i).servicos.config.modo),
    ['Origem', 'Source', 'Origen'],
  )
  // O arquivo inteiro, e não só os textos simples: os de marcação (a referência) também.
  const es = readFileSync(fileURLToPath(new URL('../../src/i18n/locales/es/servicos.ts', import.meta.url)), 'utf8')
  for (const decalque of [/\batado a\b/, /\bmarca a 127/, /\bapuntada a\b/]) assert.doesNotMatch(es, decalque)
  assert.doesNotMatch(todos(textosDe('en').servicos).join('\n'), /\bthe install\b/)
})

test('a internet na construção tem as três opções nos três idiomas (13.2)', () => {
  assert.deepEqual(
    IDIOMAS.map((i) => Object.values(textosDe(i).servicos.config.redeConstrucaoModos)),
    [
      ['Automática', 'Sempre', 'Nunca'],
      ['Automatic', 'Always', 'Never'],
      ['Automática', 'Siempre', 'Nunca'],
    ],
  )
})
