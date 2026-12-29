// Peças comuns aos testes do editor. Não é um arquivo de teste: o executor só
// pega os `*.test.ts`.
import assert from 'node:assert/strict'
import {
  ESTADO_INICIAL,
  tokenizarLinha,
  type EstadoDeLinha,
  type Language,
  type Token,
  type TokenType,
} from '../../src/lib/highlight.ts'

/** Um token como par `[texto, tipo]`: as tabelas de casos ficam legíveis. */
export type Par = readonly [string, TokenType]

/** Os tokens como pares, para comparar com `deepEqual`. */
export function pares(tokens: readonly Token[]): Par[] {
  return tokens.map((t) => [t.text, t.type] as const)
}

/**
 * Tokeniza um texto de várias linhas, passando o estado de uma para a outra
 * como o editor faz, e devolve os pares de cada linha e o estado final.
 * Confere de passagem a regra que vale para todo tokenizador: a soma dos
 * trechos é exatamente a linha.
 */
export function porLinha(
  texto: string,
  language: Language,
  estado: EstadoDeLinha = ESTADO_INICIAL,
): { linhas: Par[][]; fim: EstadoDeLinha } {
  const linhas: Par[][] = []
  for (const linha of texto.split('\n')) {
    const resultado = tokenizarLinha(linha, language, estado)
    assert.equal(
      resultado.tokens.map((t) => t.text).join(''),
      linha,
      `os tokens não reproduzem a linha ${JSON.stringify(linha)}`,
    )
    linhas.push(pares(resultado.tokens))
    estado = resultado.fim
  }
  return { linhas, fim: estado }
}

/** Os pares de uma linha só, começando do topo do texto. */
export function linha(texto: string, language: Language): Par[] {
  return porLinha(texto, language).linhas[0]
}

/** Os trechos de um tipo, na ordem em que aparecem num texto de várias linhas. */
export function doTipo(texto: string, language: Language, tipo: TokenType): string[] {
  return porLinha(texto, language)
    .linhas.flat()
    .filter(([, t]) => t === tipo)
    .map(([t]) => t)
}

/**
 * Gerador pseudoaleatório com semente (mulberry32). Os testes de fuzz precisam
 * ser reproduzíveis: uma falha tem de acontecer de novo na próxima execução.
 */
export function aleatorio(semente: number): () => number {
  let s = semente >>> 0
  return () => {
    s = (s + 0x6d2b79f5) >>> 0
    let t = s
    t = Math.imul(t ^ (t >>> 15), t | 1)
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61)
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

/** Um trecho de script do Postman com tudo o que já confundiu o realce. */
export const SCRIPT_POSTMAN = `// Confere o status e guarda o token
const corpo = pm.response.json();
pm.test("status 200", function () {
  pm.response.to.have.status(200);
});
/* bloco de
   várias linhas */
const re = /"(\\d+)"/g, metade = total / 2 / 3;
const msg = \`Olá \${corpo.nome ?? \`anônimo \${n}\`} — \${{ a: 1 }.a}
segunda linha do template\`;
if (re.test(msg) && corpo.itens.length > 0x1F) {
  pm.environment.set('token', corpo['token']);
  postman.setNextRequest(null);
}
const from = 'de', of = 1_000n, e = .5e-3;
promessa.catch(() => undefined).finally(() => {});
`
