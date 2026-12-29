// Os controles nativos (caixas de seleção, rádios, barras de rolagem) seguem
// o tema da interface, e não o do sistema: o index.html declara "light dark",
// e sem um color-scheme no CSS o navegador escolheria pelo sistema — caixas
// escuras numa interface clara, e o contrário.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const css = readFileSync(new URL('../../src/index.css', import.meta.url), 'utf8')

/** O corpo da primeira regra cujo seletor é exatamente `seletor`. */
function regra(seletor: string): string {
  const inicio = css.search(new RegExp(`^${seletor.replace('.', '\\.')}\\s*\\{`, 'm'))
  assert.ok(inicio >= 0, `falta a regra ${seletor}`)
  const abre = css.indexOf('{', inicio)
  return css.slice(abre + 1, css.indexOf('}', abre))
}

test('o esquema de cores acompanha o tema: claro no :root, escuro no .dark', () => {
  assert.match(regra(':root'), /^\s*color-scheme:\s*light;/m)
  assert.match(regra('.dark'), /^\s*color-scheme:\s*dark;/m)
  // O .dark vem depois do :root: com a mesma especificidade, é ele que vale.
  assert.ok(css.search(/^\.dark\s*\{/m) > css.search(/^:root\s*\{/m))
  // Nenhuma outra regra mexe no esquema e desfaz isso.
  assert.equal(css.match(/color-scheme\s*:/g)?.length, 2)
})
