// O compilador já acusa chave ou assinatura que falte em `en` ou `es` — desde
// que o dicionário esteja tipado pelo pt-BR. Este teste confere a mesma coisa
// em tempo de execução, sem depender disso: pega um arquivo que alguém tipou
// de outro jeito, uma chave a mais, um texto vazio, uma função que lança.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { IDIOMAS, textosDe, type Idioma } from '../../src/i18n/index.ts'

type Folha = { tipo: 'texto'; valor: string } | { tipo: 'funcao'; aridade: number; valor: (...a: unknown[]) => unknown }

/** Achata o dicionário em `caminho.da.chave` → folha. */
function folhas(obj: unknown, prefixo = '', saida = new Map<string, Folha>()): Map<string, Folha> {
  for (const [chave, valor] of Object.entries(obj as Record<string, unknown>)) {
    const caminho = prefixo ? `${prefixo}.${chave}` : chave
    if (typeof valor === 'string') saida.set(caminho, { tipo: 'texto', valor })
    else if (typeof valor === 'function') {
      saida.set(caminho, { tipo: 'funcao', aridade: valor.length, valor: valor as (...a: unknown[]) => unknown })
    } else if (valor && typeof valor === 'object') folhas(valor, caminho, saida)
    else assert.fail(`${caminho}: valor de tipo ${typeof valor}`)
  }
  return saida
}

const IDIOMAS_TODOS: Idioma[] = IDIOMAS.map((i) => i.valor)
const base = folhas(textosDe('pt-BR'))

test('a lista de idiomas tem os três, sem repetição', () => {
  assert.deepEqual(IDIOMAS_TODOS, ['pt-BR', 'en', 'es'])
})

test('o pt-BR tem os namespaces do contrato', () => {
  assert.deepEqual(Object.keys(textosDe('pt-BR')), [
    'comum',
    'nucleo',
    'navegacao',
    'requisicao',
    'resposta',
    'fluxos',
    'configuracoes',
    'variaveis',
    'auth',
    'scripts',
    'editor',
    'rodada',
    'transferencia',
    'ia',
    'servicos',
  ])
})

for (const idioma of IDIOMAS_TODOS) {
  test(`${idioma}: mesmas chaves, mesmos tipos e mesma aridade do pt-BR`, () => {
    const atual = folhas(textosDe(idioma))
    assert.deepEqual([...atual.keys()].sort(), [...base.keys()].sort())
    for (const [caminho, folha] of base) {
      const outra = atual.get(caminho)!
      assert.equal(outra.tipo, folha.tipo, caminho)
      if (folha.tipo === 'funcao' && outra.tipo === 'funcao') assert.equal(outra.aridade, folha.aridade, caminho)
    }
  })

  test(`${idioma}: nenhum texto vazio, e toda função devolve texto`, () => {
    for (const [caminho, folha] of folhas(textosDe(idioma))) {
      if (folha.tipo === 'texto') {
        assert.ok(folha.valor.trim().length > 0, `${caminho} está vazio`)
        continue
      }
      // Com argumentos de amostra: número para contagem, texto para o resto.
      // Uma mensagem que devolve marcação (ReactNode) não é string; aqui só se
      // exige que não lance e que devolva alguma coisa.
      for (const amostra of [0, 1, 2, 'x']) {
        const args = Array.from({ length: folha.aridade }, () => amostra)
        const r = folha.valor(...args)
        assert.notEqual(r, undefined, `${caminho}(${args.join(', ')})`)
        if (typeof r === 'string') assert.ok(r.trim().length > 0, `${caminho}(${args.join(', ')}) vazio`)
      }
    }
  })
}

test('o nome de cada idioma é o mesmo no seletor e no dicionário da própria língua', () => {
  // No seletor o idioma aparece na própria língua; o dicionário dele tem de
  // concordar com isso, senão a mesma língua tem dois nomes na tela.
  assert.equal(textosDe('pt-BR').comum.idiomas['pt-BR'], IDIOMAS[0].rotulo)
  assert.equal(textosDe('en').comum.idiomas.en, IDIOMAS[1].rotulo)
  assert.equal(textosDe('es').comum.idiomas.es, IDIOMAS[2].rotulo)
})

test('plural: só o 1 é singular, nas três línguas', () => {
  const casos: [Idioma, number, string][] = [
    ['pt-BR', 0, '0 itens'],
    ['pt-BR', 1, '1 item'],
    ['pt-BR', 2, '2 itens'],
    ['en', 0, '0 items'],
    ['en', 1, '1 item'],
    ['en', 12, '12 items'],
    ['es', 0, '0 elementos'],
    ['es', 1, '1 elemento'],
    ['es', 3, '3 elementos'],
  ]
  for (const [idioma, n, esperado] of casos) assert.equal(textosDe(idioma).comum.contagens.itens(n), esperado)
  assert.equal(textosDe('pt-BR').comum.contagens.requisicoes(1), '1 requisição')
  assert.equal(textosDe('en').comum.contagens.requisicoes(2), '2 requests')
  assert.equal(textosDe('es').comum.contagens.requisicoes(2), '2 solicitudes')
})

test('o glossário vale no comum (contrato de idiomas, §5)', () => {
  const casos: [string, (i: Idioma) => string, string, string, string][] = [
    ['salvar', (i) => textosDe(i).comum.acoes.salvar, 'Salvar', 'Save', 'Guardar'],
    ['excluir', (i) => textosDe(i).comum.acoes.excluir, 'Excluir', 'Delete', 'Eliminar'],
    ['renomear', (i) => textosDe(i).comum.acoes.renomear, 'Renomear', 'Rename', 'Cambiar nombre'],
    ['enviar', (i) => textosDe(i).comum.acoes.enviar, 'Enviar', 'Send', 'Enviar'],
    ['requisição', (i) => textosDe(i).comum.termos.requisicao, 'Requisição', 'Request', 'Solicitud'],
    ['ambiente', (i) => textosDe(i).comum.termos.ambiente, 'Ambiente', 'Environment', 'Entorno'],
    ['configurações', (i) => textosDe(i).comum.termos.configuracoes, 'Configurações', 'Settings', 'Configuración'],
    ['histórico', (i) => textosDe(i).comum.termos.historico, 'Histórico', 'History', 'Historial'],
    ['bancada', (i) => textosDe(i).comum.termos.bancada, 'Bancada', 'Workspace', 'Espacio de trabajo'],
    ['aba', (i) => textosDe(i).comum.termos.aba, 'Aba', 'Tab', 'Pestaña'],
    ['aviso', (i) => textosDe(i).comum.termos.aviso, 'Aviso', 'Warning', 'Advertencia'],
    ['não salva', (i) => textosDe(i).comum.estados.naoSalva, 'não salva', 'unsaved', 'sin guardar'],
  ]
  for (const [termo, ler, pt, en, es] of casos) {
    assert.deepEqual([ler('pt-BR'), ler('en'), ler('es')], [pt, en, es], termo)
  }
})
