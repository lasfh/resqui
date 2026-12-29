import assert from 'node:assert/strict'
import { test } from 'node:test'
import { detectarIdioma, idiomaDaEtiqueta, type Idioma } from '../../src/i18n/index.ts'

test('detectarIdioma segue a regra do contrato de idiomas (§1)', async (t) => {
  const casos: { nome: string; preferencias: string[]; salvo: string | null; esperado: Idioma }[] = [
    // (1) a escolha explícita vence o ambiente
    { nome: 'escolha guardada vence o navegador', preferencias: ['es-ES'], salvo: 'en', esperado: 'en' },
    { nome: 'escolha guardada sem preferência', preferencias: [], salvo: 'es', esperado: 'es' },
    { nome: 'escolha pt-BR guardada', preferencias: ['en-US'], salvo: 'pt-BR', esperado: 'pt-BR' },
    // Guardado algo que não é idioma: vale como se nada estivesse guardado.
    { nome: 'guardado inválido cai no navegador', preferencias: ['es'], salvo: 'klingon', esperado: 'es' },
    { nome: 'guardado vazio cai no navegador', preferencias: ['en-GB'], salvo: '', esperado: 'en' },
    { nome: 'guardado com caixa e espaço', preferencias: [], salvo: ' EN ', esperado: 'en' },
    { nome: 'guardado pt-PT vale como pt-BR', preferencias: ['es'], salvo: 'pt-PT', esperado: 'pt-BR' },
    { nome: 'guardado não suportado e sem preferência', preferencias: [], salvo: 'fr', esperado: 'pt-BR' },
    { nome: 'guardado lixo', preferencias: ['es-419'], salvo: '{"idioma":"en"}', esperado: 'es' },
    // (2) a primeira preferência suportada, por prefixo
    { nome: 'pt-BR', preferencias: ['pt-BR'], salvo: null, esperado: 'pt-BR' },
    { nome: 'pt puro', preferencias: ['pt'], salvo: null, esperado: 'pt-BR' },
    { nome: 'pt-PT vira pt-BR', preferencias: ['pt-PT'], salvo: null, esperado: 'pt-BR' },
    { nome: 'en-US', preferencias: ['en-US'], salvo: null, esperado: 'en' },
    { nome: 'en-GB', preferencias: ['en-GB'], salvo: null, esperado: 'en' },
    { nome: 'es-MX', preferencias: ['es-MX'], salvo: null, esperado: 'es' },
    { nome: 'es-419', preferencias: ['es-419'], salvo: null, esperado: 'es' },
    { nome: 'caixa e sublinhado', preferencias: ['ES_ar'], salvo: null, esperado: 'es' },
    { nome: 'a primeira suportada vence', preferencias: ['fr-FR', 'es-AR', 'en-US'], salvo: null, esperado: 'es' },
    { nome: 'ordem do navegador', preferencias: ['en-US', 'pt-BR'], salvo: null, esperado: 'en' },
    { nome: 'espaços em volta', preferencias: ['  pt-BR '], salvo: null, esperado: 'pt-BR' },
    { nome: 'etiqueta no formato do LANG', preferencias: ['pt_BR.UTF-8'], salvo: null, esperado: 'pt-BR' },
    { nome: 'etiqueta com q-value', preferencias: ['es;q=0.8'], salvo: null, esperado: 'es' },
    { nome: 'en-GB depois de não suportado', preferencias: ['de', 'en-GB'], salvo: null, esperado: 'en' },
    // (3) declarou e nenhuma é suportada: inglês
    { nome: 'só francês', preferencias: ['fr-FR'], salvo: null, esperado: 'en' },
    { nome: 'vários não suportados', preferencias: ['de-DE', 'ja', 'zh-Hans-CN'], salvo: null, esperado: 'en' },
    { nome: 'só chinês', preferencias: ['zh'], salvo: null, esperado: 'en' },
    { nome: 'valores estranhos declarados', preferencias: ['123', '-', 'x-klingon', 'i-default'], salvo: null, esperado: 'en' },
    { nome: 'não suportado junto do curinga', preferencias: ['*', 'fr'], salvo: null, esperado: 'en' },
    // "ptx" não é "pt": o casamento é pelo subtag inteiro.
    { nome: 'prefixo parecido não casa', preferencias: ['ptx', 'esperanto'], salvo: null, esperado: 'en' },
    // (4) nada declarado: pt-BR
    { nome: 'sem preferência', preferencias: [], salvo: null, esperado: 'pt-BR' },
    { nome: 'curinga não declara língua', preferencias: ['*'], salvo: null, esperado: 'pt-BR' },
    { nome: 'etiqueta vazia não declara língua', preferencias: ['', '  '], salvo: null, esperado: 'pt-BR' },
  ]
  for (const caso of casos) {
    await t.test(caso.nome, () => {
      assert.equal(detectarIdioma(caso.preferencias, caso.salvo), caso.esperado)
    })
  }
})

test('detectarIdioma: o idioma do hospedeiro fica entre a escolha guardada e o navegador', async (t) => {
  const casos: { nome: string; preferencias: string[]; salvo: string | null; doHost: string | null | undefined; esperado: Idioma }[] = [
    // A escolha explícita vence o editor: foi feita para esta interface.
    { nome: 'escolha guardada vence o hospedeiro', preferencias: ['pt-BR'], salvo: 'es', doHost: 'en', esperado: 'es' },
    { nome: 'escolha pt-BR guardada vence o hospedeiro', preferencias: [], salvo: 'pt-BR', doHost: 'es', esperado: 'pt-BR' },
    // Sem escolha, o editor vence o navegador (o sistema, dentro do webview).
    { nome: 'hospedeiro vence o navegador', preferencias: ['pt-BR', 'pt'], salvo: null, doHost: 'en', esperado: 'en' },
    { nome: 'guardado inválido cai no hospedeiro', preferencias: ['pt-BR'], salvo: 'klingon', doHost: 'es', esperado: 'es' },
    // O mesmo casamento de sempre, pelo prefixo.
    { nome: 'pt-br do VS Code', preferencias: ['en-US'], salvo: null, doHost: 'pt-br', esperado: 'pt-BR' },
    { nome: 'es-MX', preferencias: ['pt-BR'], salvo: null, doHost: 'es-MX', esperado: 'es' },
    { nome: 'en-us com espaço', preferencias: ['es'], salvo: null, doHost: ' en-us ', esperado: 'en' },
    // Idioma que o Resqui não fala: inglês, sem cair no navegador.
    { nome: 'hospedeiro em japonês', preferencias: ['pt-BR'], salvo: null, doHost: 'ja', esperado: 'en' },
    { nome: 'hospedeiro em chinês sem navegador', preferencias: [], salvo: null, doHost: 'zh-cn', esperado: 'en' },
    // Hospedeiro que não declara nada: a regra de sempre.
    { nome: 'sem hospedeiro', preferencias: ['es-AR'], salvo: null, doHost: null, esperado: 'es' },
    { nome: 'hospedeiro omitido', preferencias: [], salvo: null, doHost: undefined, esperado: 'pt-BR' },
    { nome: 'hospedeiro vazio', preferencias: ['es'], salvo: null, doHost: '  ', esperado: 'es' },
    { nome: 'hospedeiro curinga', preferencias: ['fr'], salvo: null, doHost: '*', esperado: 'en' },
  ]
  for (const caso of casos) {
    await t.test(caso.nome, () => {
      assert.equal(detectarIdioma(caso.preferencias, caso.salvo, caso.doHost), caso.esperado)
    })
  }
})

test('idiomaDaEtiqueta devolve null para o que não casa', () => {
  assert.equal(idiomaDaEtiqueta(null), null)
  assert.equal(idiomaDaEtiqueta(undefined), null)
  assert.equal(idiomaDaEtiqueta(''), null)
  assert.equal(idiomaDaEtiqueta('fr'), null)
  assert.equal(idiomaDaEtiqueta('en'), 'en')
})
