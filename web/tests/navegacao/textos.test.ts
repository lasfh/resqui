// As mensagens da navegação que montam frase com parâmetro: a frase inteira sai
// na língua em vigor, plural incluído.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { textosDe } from '../../src/i18n/index.ts'

const pt = textosDe('pt-BR').navegacao
const en = textosDe('en').navegacao
const es = textosDe('es').navegacao

test('a confirmação de exclusão pergunta com o nome no título e diz no texto o que vai junto', () => {
  assert.equal(pt.exclusao.titulo('colecao', 'Loja'), 'Excluir a coleção “Loja”?')
  assert.equal(pt.exclusao.titulo('pasta', 'Pedidos'), 'Excluir a pasta “Pedidos”?')
  assert.equal(pt.exclusao.titulo('requisicao', 'Criar'), 'Excluir a requisição “Criar”?')
  assert.equal(
    pt.exclusao.colecao,
    'As requisições, ambientes, fluxos, mocks e serviços dela também serão excluídos. Não dá para desfazer.',
  )
  assert.equal(pt.exclusao.pasta, 'As subpastas e requisições dela também serão excluídas. Não dá para desfazer.')
  assert.equal(pt.exclusao.requisicao, 'Não dá para desfazer.')
  // As três perguntas são diferentes, e as três consequências dizem que não há volta.
  for (const [t, semVolta] of [
    [pt, 'Não dá para desfazer.'],
    [en, 'This cannot be undone.'],
    [es, 'No se puede deshacer.'],
  ] as const) {
    const tipos = ['colecao', 'pasta', 'requisicao'] as const
    assert.equal(new Set(tipos.map((tipo) => t.exclusao.titulo(tipo, 'X'))).size, 3)
    for (const tipo of tipos) assert.ok(t.exclusao[tipo].endsWith(semVolta), t.exclusao[tipo])
  }
})

test('criar, excluir e importar não têm toast de sucesso: o efeito está à vista', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    const { navegacao, nucleo } = textosDe(idioma)
    // O que entrou numa importação está no próprio diálogo dela.
    assert.ok(!('importacao' in navegacao), idioma)
    for (const chave of ['colecaoCriada', 'colecaoRemovida', 'pastaRemovida', 'requisicaoRemovida']) {
      assert.ok(!(chave in nucleo.workspace), `${idioma}: ${chave}`)
    }
  }
})

test('pastas e requisições têm singular só no 1, nas três línguas', () => {
  const casos = [
    { pastas: 1, reqs: 1, 'pt-BR': '1 pasta, 1 requisição', en: '1 folder, 1 request', es: '1 carpeta, 1 solicitud' },
    { pastas: 0, reqs: 3, 'pt-BR': '0 pastas, 3 requisições', en: '0 folders, 3 requests', es: '0 carpetas, 3 solicitudes' },
    { pastas: 2, reqs: 0, 'pt-BR': '2 pastas, 0 requisições', en: '2 folders, 0 requests', es: '2 carpetas, 0 solicitudes' },
  ]
  for (const c of casos) {
    for (const idioma of ['pt-BR', 'en', 'es'] as const) {
      const n = textosDe(idioma).comum.contagens
      assert.equal(`${n.pastas(c.pastas)}, ${n.requisicoes(c.reqs)}`, c[idioma])
    }
  }
})

test('os rótulos com nome guardam o nome como veio', () => {
  for (const t of [pt, en, es]) {
    assert.ok(t.abas.fechar('Login {{x}}').includes('Login {{x}}'))
    assert.ok(t.arvore.acoesDe('Pedidos').includes('Pedidos'))
    assert.ok(t.descricao.titulo('Loja').includes('Loja'))
  }
  assert.equal(es.descricao.titulo('Loja'), 'Descripción de «Loja»')
  assert.equal(es.exclusao.titulo('colecao', 'Loja'), '¿Eliminar la colección «Loja»?')
  assert.equal(pt.abas.fechar('Login'), 'Fechar Login')
  assert.equal(pt.arvore.descricaoDe('Pedidos'), 'Descrição de Pedidos')
  assert.equal(pt.descricao.titulo('Loja'), 'Descrição de “Loja”')
})
