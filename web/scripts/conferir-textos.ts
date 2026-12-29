/**
 * O conferidor de texto solto: acusa texto de interface escrito direto no
 * código de `web/src`, em vez de vir dos dicionários (`src/i18n/locales`).
 *
 *   npm run i18n:check                          # web/src inteiro
 *   npm run i18n:check -- src/components/x.tsx  # só os caminhos dados
 *   npm run i18n:check -- --resumo src          # contagem por diretório
 *
 * Sai com 1 quando acha alguma coisa, 2 quando um caminho não existe.
 *
 * Usa só a árvore sintática do compilador do TypeScript (já dependência de
 * desenvolvimento), sem programa nem tipos: cada arquivo é lido sozinho, rápido
 * e sem depender de o projeto compilar. O preço é não saber para onde um valor
 * vai — por isso o conferidor olha os LUGARES que chegam à tela (o texto de um
 * JSX, os atributos de texto, as chamadas de aviso e os erros) e não todo
 * literal do código, que é cheio de chave, rota e nome de header.
 *
 * O que é acusado:
 *   - texto JSX: nó de texto, ou literal numa expressão filha de um elemento
 *     (`{cond ? 'Salvando' : 'Salvar'}`, `{plural(n, 'item', 'itens')}`);
 *   - atributo: literal em atributo de texto (`title`, `placeholder`,
 *     `aria-label`, `alt`, `label`… e os terminados em Label, Hint, Title…);
 *   - propriedade: literal nas mesmas chaves dentro de um objeto (tabela de
 *     rótulos, opções de toast);
 *   - chamada: primeiro argumento de `toast`/`toast.*`, `confirm`, `alert`,
 *     `prompt`; qualquer argumento de `reportError`;
 *   - erro: primeiro argumento de `new Error`/`new ApiError`;
 *   - título: o que se atribui a `document.title`;
 *   - formatação: `toLocaleString()` e parecidos sem idioma ou com um fixo
 *     (`'pt-BR'`), e `Intl.*` com idioma fixo — mostram a data e o número fora
 *     do idioma em vigor; o lugar deles são os formatadores de `src/i18n`;
 *   - literal: em qualquer outro lugar, o literal que é frase em português —
 *     duas palavras ou mais com acento ou palavra de ligação ("Sem corpo",
 *     "Headers da coleção"), ou uma palavra só, maiúscula e acentuada
 *     ("Binário"). É o que pega a tabela de rótulos numa lista, o `return` de
 *     um texto, o `setErro('…')`, a constante de módulo. Ficam de fora os
 *     lugares que só levam código: className e `cn`/`cva`, import, tipo
 *     literal, comparação, `case`, chave de objeto, `console.*`.
 *
 * O que passa: texto sem letra (símbolos, números), amostra de JSON (`{…}`,
 * `[…]`), texto dentro de `<code>`, `<kbd>`, `<pre>` e `<samp>`, e texto feito
 * só das exceções abaixo. Um caso que precisa ficar literal — o erro de
 * programação que nunca chega à tela, o nome de um idioma na própria língua —
 * leva o comentário `texto-fixo: <motivo>`: na mesma linha, na de cima, ou logo
 * antes da declaração ou propriedade que o contém (aí vale para ela inteira;
 * ponha no menor trecho que der). Sem o motivo, o comentário não vale.
 */

import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import ts from 'typescript'

/** Uma ocorrência de texto solto. */
export interface Ocorrencia {
  arquivo: string
  linha: number
  coluna: number
  /** O texto como está no código (um template vem com os `${…}`). */
  texto: string
  /** Onde o texto estava: "texto JSX", "atributo title", "chamada toast.error"… */
  tipo: string
}

/**
 * Palavras que não se traduzem e, sozinhas, não fazem um texto ser de
 * interface. Cada grupo diz por quê; uma palavra nova entra aqui com o motivo,
 * nunca para calar uma frase de verdade.
 */
const EXCECOES = new Set([
  // Nomes de produto, de formato e de linguagem.
  'Resqui',
  'Postman',
  'Newman',
  'OpenAPI',
  'Swagger',
  'cURL',
  'curl',
  'GraphQL',
  'WebSocket',
  'WebSockets',
  'JavaScript',
  'TypeScript',
  'Go',
  'Chai',
  'Base64',
  'JSONPath',
  'XPath',
  'localhost',
  // Mantidos sem tradução nas três línguas.
  'Params',
  'Headers',
  'Header',
  'Cookies',
  'Cookie',
  'Body',
  'Auth',
  'Scripts',
  'Docs',
  'Mock',
  'Mocks',
  'Token',
  'Bearer',
  'key', // de "API key"; o "API" é sigla
  // Esquemas de autenticação, pelo nome que o Postman dá.
  'Basic',
  'Digest',
  'OAuth',
  'Hawk',
  'Akamai',
  'EdgeGrid',
  'Signature',
  // Headers citados pelo nome, que não se traduz.
  'Authorization',
  'Accept',
  // Teclas.
  'Ctrl',
  'Cmd',
  'Shift',
  'Alt',
  'Option',
  'Enter',
  'Esc',
  // Unidades.
  'ms',
  'µs',
  // O objeto dos scripts (`pm`), citado sozinho.
  'pm',
])

/** Elementos cujo conteúdo é código ou tecla, e não frase. */
const ELEMENTOS_DE_CODIGO = new Set(['code', 'kbd', 'pre', 'samp'])

/** Atributos e chaves de objeto que levam texto para a tela. */
const NOMES_DE_TEXTO = new Set([
  'title',
  'placeholder',
  'aria-label',
  'aria-description',
  'aria-placeholder',
  'aria-roledescription',
  'aria-valuetext',
  'alt',
  'label',
  'description',
  'hint',
  'tooltip',
  'rotulo',
  'titulo',
  'descricao',
  'dica',
  'ajuda',
  'mensagem',
  'categoria',
])

/** Sufixos de prop que levam texto: `emptyHint`, `confirmLabel`, `tabTitle`… */
const SUFIXO_DE_TEXTO = /(Hint|Label|Title|Text|Placeholder|Message|Description|Tooltip|Rotulo|Titulo|Dica)$/

const CHAMADAS_DE_AVISO = new Set(['confirm', 'alert', 'prompt', 'window.confirm', 'window.alert', 'window.prompt'])
const ERROS_DE_TELA = new Set(['Error', 'ApiError'])

const MARCA_DE_TEXTO_FIXO = /texto-fixo:\s*\S/

function ehNomeDeTexto(nome: string): boolean {
  return NOMES_DE_TEXTO.has(nome) || SUFIXO_DE_TEXTO.test(nome)
}

// Pontuação de frase nas pontas de uma palavra: "(opcional)," → "opcional".
// Só a de frase: a barra de "/users" e o cifrão de "$var" dizem que é código.
const PONTAS = /^[.,;:!?…"'“”‘’«»()[\]¿¡—–·]+|[.,;:!?…"'“”‘’«»()[\]¿¡—–·]+$/gu
// Caracteres que só aparecem em código: caminho, propriedade, chamada, marcação.
const CARACTERES_DE_CODIGO = /[./_:=(){}<>$#@[\]\\|*+&%^~`]/
const KEBAB = /^[a-z0-9]+(-[a-z0-9]+)+$/i
const CAMEL = /^[a-z]+[A-Z]/
// Sigla: só maiúsculas ASCII e dígitos, de 2 a 6 (GET, JSON, HTTP2, SHA256).
const SIGLA = /^[A-Z][A-Z0-9]{1,5}$/

/**
 * Diz se o texto é de interface: tem ao menos uma palavra que não é código,
 * sigla, exceção nem letra solta.
 */
export function pareceTexto(texto: string): boolean {
  // Amostra de JSON num placeholder é código, mesmo com palavras dentro.
  if (/^\s*(\{[\s\S]*\}|\[[\s\S]*\])\s*$/.test(texto)) return false
  // `{{variavel}}` é referência, não palavra.
  const semVariaveis = texto.replace(/\{\{[^}]*\}\}/g, ' ')
  for (const bruta of semVariaveis.split(/\s+/)) {
    const palavra = bruta.replace(PONTAS, '')
    if (CARACTERES_DE_CODIGO.test(palavra)) continue
    if (!/\p{L}/u.test(palavra)) continue
    if ([...palavra].length < 2) continue
    if (KEBAB.test(palavra) || CAMEL.test(palavra) || SIGLA.test(palavra)) continue
    if (EXCECOES.has(palavra)) continue
    return true
  }
  return false
}

// Palavras de ligação que só uma frase em português tem. As que o inglês
// também usa ("a", "do", "no", "as") ficam de fora: amostra de valor em inglês
// ("sky blue", "Jonathon Kunze") não é texto da interface.
const PALAVRAS_DE_FRASE = new Set([
  'e', 'o', 'os', 'ou', 'de', 'da', 'das', 'dos', 'em', 'na', 'nas', 'nos',
  'um', 'uma', 'para', 'pra', 'com', 'sem', 'que', 'por', 'pelo', 'pela',
  'ao', 'aos', 'à', 'às', 'é', 'não', 'mais', 'já', 'só', 'nenhum', 'nenhuma',
])
const ACENTO = /[áàâãéêíóôõúüç]/i

/**
 * Diz se um literal fora dos lugares conhecidos é frase em português. É mais
 * exigente que `pareceTexto`, porque aqui o literal pode ser qualquer coisa —
 * uma classe do Tailwind, um valor de união, uma amostra. Com `dePlural`, a
 * palavra solta e minúscula conta (o `plural(n, 'requisição', 'requisições')`
 * fora do JSX).
 */
export function parecePortugues(texto: string, dePlural = false): boolean {
  if (!pareceTexto(texto)) return false
  const palavras = texto
    .replace(/\{\{[^}]*\}\}/g, ' ')
    .split(/\s+/)
    .map((p) => p.replace(PONTAS, ''))
    .filter((p) => /\p{L}/u.test(p) && !CARACTERES_DE_CODIGO.test(p))
  if (palavras.length >= 2) {
    return palavras.some((p) => ACENTO.test(p) || PALAVRAS_DE_FRASE.has(p.toLowerCase()))
  }
  return palavras.length === 1 && ACENTO.test(palavras[0]) && (dePlural || /^\p{Lu}/u.test(palavras[0]))
}

/** Chamadas cujo argumento é código, e não texto: classes, log. */
const CHAMADAS_DE_CODIGO = /^(cn|cva|clsx|cx|twMerge|console\.\w+)$/
/** Atributos e chaves que levam classe ou estilo. */
const NOMES_DE_CODIGO = new Set(['className', 'class', 'style'])

/**
 * O literal está num lugar que só leva código? Sobe pelos pais: uma classe
 * dentro de um ternário dentro de `cn(...)` também é classe.
 */
function emLugarDeCodigo(no: ts.Node, fonte: ts.SourceFile): boolean {
  const pai = no.parent
  // O próprio literal é chave, operando de comparação, rótulo de `case` ou índice.
  if ((ts.isPropertyAssignment(pai) || ts.isPropertySignature(pai) || ts.isMethodDeclaration(pai)) && pai.name === no) {
    return true
  }
  if (ts.isCaseClause(pai) || ts.isLiteralTypeNode(pai) || ts.isElementAccessExpression(pai)) return true
  if (ts.isBinaryExpression(pai)) {
    const op = pai.operatorToken.kind
    if (
      op === ts.SyntaxKind.EqualsEqualsEqualsToken ||
      op === ts.SyntaxKind.ExclamationEqualsEqualsToken ||
      op === ts.SyntaxKind.EqualsEqualsToken ||
      op === ts.SyntaxKind.ExclamationEqualsToken ||
      op === ts.SyntaxKind.InKeyword
    ) {
      return true
    }
  }
  for (let p: ts.Node | undefined = pai; p && !ts.isSourceFile(p); p = p.parent) {
    if (ts.isImportDeclaration(p) || ts.isExportDeclaration(p) || ts.isImportTypeNode(p) || ts.isTypeNode(p)) return true
    if (ts.isJsxAttribute(p) || ts.isPropertyAssignment(p)) {
      const nome = nomeDe(p.name)
      if (nome && NOMES_DE_CODIGO.has(nome)) return true
    }
    if (ts.isCallExpression(p) && CHAMADAS_DE_CODIGO.test(p.expression.getText(fonte))) return true
    // Fora da função ou do componente, o contexto não diz mais nada.
    if (ts.isFunctionLike(p) || ts.isStatement(p)) break
  }
  return false
}

/** Onde o literal está, para o relatório: "em lista", "em argumento de setErro"… */
function contextoDe(no: ts.Node, fonte: ts.SourceFile): string {
  let p = no.parent
  while (
    ts.isConditionalExpression(p) ||
    ts.isBinaryExpression(p) ||
    ts.isParenthesizedExpression(p) ||
    ts.isTemplateSpan(p) ||
    ts.isTemplateExpression(p) ||
    ts.isAsExpression(p)
  ) {
    p = p.parent
  }
  if (ts.isArrayLiteralExpression(p)) return 'literal em lista'
  if (ts.isReturnStatement(p) || ts.isArrowFunction(p)) return 'literal em retorno'
  if (ts.isVariableDeclaration(p)) return `literal em variável ${p.name.getText(fonte)}`
  if (ts.isCallExpression(p) || ts.isNewExpression(p)) return `literal em argumento de ${p.expression.getText(fonte)}`
  if (ts.isPropertyAssignment(p)) return `literal em propriedade ${p.name.getText(fonte)}`
  if (ts.isJsxExpression(p) && ts.isJsxAttribute(p.parent)) return `literal em atributo ${p.parent.name.getText(fonte)}`
  if (ts.isJsxAttribute(p)) return `literal em atributo ${p.name.getText(fonte)}`
  return 'literal'
}

interface Literal {
  no: ts.Node
  /** Só o que é texto fixo, para decidir se parece frase. */
  estatico: string
}

/**
 * Os literais que uma expressão pode produzir como texto: as duas pontas de um
 * ternário, o lado direito de um `&&`, as partes fixas de um template. Com
 * `argumentos`, desce também nos argumentos de uma chamada — é o que pega
 * `{plural(n, 'item', 'itens')}` no meio do JSX.
 */
function literaisDe(expr: ts.Expression | undefined, argumentos = false): Literal[] {
  if (!expr) return []
  if (ts.isStringLiteral(expr) || ts.isNoSubstitutionTemplateLiteral(expr)) {
    return [{ no: expr, estatico: expr.text }]
  }
  if (ts.isTemplateExpression(expr)) {
    const partes = [expr.head.text, ...expr.templateSpans.map((s) => s.literal.text)]
    return [{ no: expr, estatico: partes.join(' ') }]
  }
  if (ts.isConditionalExpression(expr)) {
    return [...literaisDe(expr.whenTrue, argumentos), ...literaisDe(expr.whenFalse, argumentos)]
  }
  if (ts.isBinaryExpression(expr)) {
    const op = expr.operatorToken.kind
    if (op === ts.SyntaxKind.AmpersandAmpersandToken) return literaisDe(expr.right, argumentos)
    if (
      op === ts.SyntaxKind.BarBarToken ||
      op === ts.SyntaxKind.QuestionQuestionToken ||
      op === ts.SyntaxKind.PlusToken
    ) {
      return [...literaisDe(expr.left, argumentos), ...literaisDe(expr.right, argumentos)]
    }
    return []
  }
  if (
    ts.isParenthesizedExpression(expr) ||
    ts.isAsExpression(expr) ||
    ts.isSatisfiesExpression(expr) ||
    ts.isNonNullExpression(expr)
  ) {
    return literaisDe(expr.expression, argumentos)
  }
  if (argumentos && ts.isCallExpression(expr)) {
    return expr.arguments.flatMap((a) => literaisDe(a))
  }
  return []
}

const METODOS_DE_LOCALE = new Set(['toLocaleString', 'toLocaleDateString', 'toLocaleTimeString'])

/**
 * A chamada formata data ou número fora do idioma em vigor? `x.toLocaleString()`
 * sem argumento usa o idioma do navegador, e não o escolhido na interface;
 * com `'pt-BR'` escrito, fica em português para sempre. O mesmo vale para
 * `new Intl.NumberFormat('pt-BR')`. Com o idioma vindo de uma expressão
 * (`localeDoIntl()`), passa.
 */
function formataForaDoIdioma(no: ts.CallExpression | ts.NewExpression): boolean {
  const primeiro = no.arguments?.[0]
  const fixo = !primeiro || ts.isStringLiteralLike(primeiro) || (ts.isIdentifier(primeiro) && primeiro.text === 'undefined')
  const alvo = no.expression
  if (ts.isCallExpression(no) && ts.isPropertyAccessExpression(alvo) && METODOS_DE_LOCALE.has(alvo.name.text)) {
    return fixo
  }
  // `new Intl.NumberFormat(...)`, `Intl.DateTimeFormat(...)`
  return (
    ts.isPropertyAccessExpression(alvo) &&
    ts.isIdentifier(alvo.expression) &&
    alvo.expression.text === 'Intl' &&
    primeiro !== undefined &&
    ts.isStringLiteralLike(primeiro)
  )
}

/** O nome de um atributo JSX ou de uma chave de objeto, quando é fixo. */
function nomeDe(nome: ts.PropertyName | ts.JsxAttributeName): string | null {
  if (ts.isIdentifier(nome) || ts.isStringLiteral(nome) || ts.isPrivateIdentifier(nome)) return nome.text
  if (ts.isJsxNamespacedName(nome)) return `${nome.namespace.text}:${nome.name.text}`
  return null
}

/** Está dentro de `<code>`, `<kbd>`, `<pre>` ou `<samp>`? */
function dentroDeCodigo(no: ts.Node): boolean {
  for (let p: ts.Node | undefined = no.parent; p; p = p.parent) {
    if (ts.isJsxElement(p)) {
      const tag = p.openingElement.tagName.getText()
      if (ELEMENTOS_DE_CODIGO.has(tag)) return true
    }
  }
  return false
}

/**
 * Confere um arquivo já lido. `arquivo` é o nome que vai no relatório e decide
 * se o conteúdo é TSX.
 */
export function conferirCodigo(codigo: string, arquivo: string): Ocorrencia[] {
  const tipoDeScript = arquivo.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS
  const fonte = ts.createSourceFile(arquivo, codigo, ts.ScriptTarget.Latest, true, tipoDeScript)
  const linhas = codigo.split('\n')
  const achados: Ocorrencia[] = []

  // A marca vale no comentário que antecede o próprio nó ou um dos que o
  // contêm — a propriedade, a declaração — e não só na linha.
  const marcadoAcima = (no: ts.Node): boolean => {
    for (let p: ts.Node | undefined = no; p && !ts.isSourceFile(p); p = p.parent) {
      const comentarios = ts.getLeadingCommentRanges(codigo, p.getFullStart()) ?? []
      if (comentarios.some((c) => MARCA_DE_TEXTO_FIXO.test(codigo.slice(c.pos, c.end)))) return true
    }
    return false
  }

  const registrar = (no: ts.Node, inicio: number, texto: string, tipo: string) => {
    const { line, character } = fonte.getLineAndCharacterOfPosition(inicio)
    const naLinha = [linhas[line], linhas[line - 1]].some((l) => l !== undefined && MARCA_DE_TEXTO_FIXO.test(l))
    if (naLinha || marcadoAcima(no)) return
    achados.push({ arquivo, linha: line + 1, coluna: character + 1, texto, tipo })
  }

  // Os literais que uma regra dos lugares conhecidos já julgou, acusando ou
  // não: a regra geral (`literal`) não os julga de novo.
  const julgados = new Set<ts.Node>()

  const registrarLiterais = (literais: Literal[], tipo: string) => {
    for (const { no, estatico } of literais) {
      julgados.add(no)
      if (pareceTexto(estatico)) registrar(no, no.getStart(fonte), no.getText(fonte), tipo)
    }
  }

  // A regra geral, para o literal que nenhum lugar conhecido pegou.
  const julgarLiteral = (no: ts.StringLiteral | ts.NoSubstitutionTemplateLiteral | ts.TemplateExpression) => {
    if (julgados.has(no) || dentroDeCodigo(no) || emLugarDeCodigo(no, fonte)) return
    const estatico = ts.isTemplateExpression(no)
      ? [no.head.text, ...no.templateSpans.map((s) => s.literal.text)].join(' ')
      : no.text
    const pai = no.parent
    const dePlural = ts.isCallExpression(pai) && /plural/i.test(pai.expression.getText(fonte))
    if (parecePortugues(estatico, dePlural)) registrar(no, no.getStart(fonte), no.getText(fonte), contextoDe(no, fonte))
  }

  const visitar = (no: ts.Node): void => {
    if (ts.isStringLiteral(no) || ts.isNoSubstitutionTemplateLiteral(no) || ts.isTemplateExpression(no)) {
      julgarLiteral(no)
    }
    if (ts.isJsxText(no)) {
      const texto = no.text.replace(/\s+/g, ' ').trim()
      if (texto && pareceTexto(texto) && !dentroDeCodigo(no)) {
        // O nó começa no fim da tag anterior, com a quebra de linha e o recuo:
        // a posição relatada é a da primeira letra. Conta-se a partir de `pos`,
        // e não de getStart(), que pularia como comentário um "// …" do texto.
        const recuo = no.text.length - no.text.trimStart().length
        registrar(no, no.pos + recuo, texto, 'texto JSX')
      }
    } else if (
      ts.isJsxExpression(no) &&
      (ts.isJsxElement(no.parent) || ts.isJsxFragment(no.parent)) &&
      !dentroDeCodigo(no)
    ) {
      registrarLiterais(literaisDe(no.expression, true), 'texto JSX')
    } else if (ts.isJsxAttribute(no)) {
      const nome = nomeDe(no.name)
      if (nome && ehNomeDeTexto(nome) && no.initializer) {
        const valor = ts.isJsxExpression(no.initializer) ? no.initializer.expression : no.initializer
        if (valor && !ts.isJsxElement(valor) && !ts.isJsxSelfClosingElement(valor) && !ts.isJsxFragment(valor)) {
          registrarLiterais(literaisDe(valor), `atributo ${nome}`)
        }
      }
    } else if (ts.isPropertyAssignment(no)) {
      const nome = nomeDe(no.name)
      if (nome && ehNomeDeTexto(nome)) registrarLiterais(literaisDe(no.initializer), `propriedade ${nome}`)
    } else if (ts.isCallExpression(no)) {
      const chamada = no.expression.getText(fonte)
      if (formataForaDoIdioma(no)) {
        registrar(no, no.getStart(fonte), no.getText(fonte), 'formatação fora do idioma')
      } else if (chamada === 'toast' || chamada.startsWith('toast.') || CHAMADAS_DE_AVISO.has(chamada)) {
        registrarLiterais(literaisDe(no.arguments[0]), `chamada ${chamada}`)
      } else if (chamada === 'reportError') {
        registrarLiterais(no.arguments.flatMap((a) => literaisDe(a)), `chamada ${chamada}`)
      }
    } else if (ts.isNewExpression(no)) {
      const classe = no.expression.getText(fonte)
      if (formataForaDoIdioma(no)) registrar(no, no.getStart(fonte), no.getText(fonte), 'formatação fora do idioma')
      else if (ERROS_DE_TELA.has(classe)) registrarLiterais(literaisDe(no.arguments?.[0]), `new ${classe}`)
    } else if (
      ts.isBinaryExpression(no) &&
      no.operatorToken.kind === ts.SyntaxKind.EqualsToken &&
      ['document.title', 'window.title'].includes(no.left.getText(fonte))
    ) {
      registrarLiterais(literaisDe(no.right), no.left.getText(fonte))
    }
    ts.forEachChild(no, visitar)
  }

  visitar(fonte)
  return achados
}

const WEB = fileURLToPath(new URL('..', import.meta.url))

/**
 * Os dicionários são o lugar do texto: não são conferidos, mesmo quando o
 * caminho dado os inclui.
 */
const DICIONARIOS = [join(WEB, 'src', 'i18n', 'locales')]

/** O caminho é um dicionário ou está dentro de um? */
function ehDicionario(absoluto: string): boolean {
  return DICIONARIOS.some((d) => absoluto === d || absoluto.startsWith(d + sep))
}

/** Os arquivos `.ts`/`.tsx` debaixo de um caminho, em ordem. */
function arquivosDe(caminho: string): string[] {
  const absoluto = resolve(caminho)
  if (ehDicionario(absoluto)) return []
  if (statSync(absoluto).isFile()) {
    return /\.tsx?$/.test(absoluto) && !absoluto.endsWith('.d.ts') ? [absoluto] : []
  }
  return readdirSync(absoluto)
    .sort()
    .flatMap((nome) => (nome === 'node_modules' || nome.startsWith('.') ? [] : arquivosDe(join(absoluto, nome))))
}

/** Confere os caminhos dados (arquivos ou diretórios); o relatório usa caminhos relativos ao diretório atual. */
export function conferirCaminhos(caminhos: readonly string[]): Ocorrencia[] {
  return caminhos
    .flatMap(arquivosDe)
    .flatMap((arquivo) => conferirCodigo(readFileSync(arquivo, 'utf8'), relative(process.cwd(), arquivo)))
}

/** Quantas ocorrências por diretório, do maior para o menor. */
export function resumirPorDiretorio(ocorrencias: readonly Ocorrencia[]): [string, number][] {
  const contagem = new Map<string, number>()
  for (const o of ocorrencias) {
    const partes = o.arquivo.split(/[\\/]/)
    const diretorio = partes.slice(0, -1).join('/') || '.'
    contagem.set(diretorio, (contagem.get(diretorio) ?? 0) + 1)
  }
  return [...contagem].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
}

// A saída é de quem desenvolve, em português, como os comentários.
const contar = (n: number, um: string, varios: string) => `${n} ${n === 1 ? um : varios}`

/** A linha de comando; devolve o código de saída. */
export function principal(argumentos: readonly string[], escrever = (s: string) => console.log(s)): number {
  const resumo = argumentos.includes('--resumo')
  const caminhos = argumentos.filter((a) => a !== '--resumo')
  // Sem caminho, a aplicação inteira.
  const alvos = caminhos.length > 0 ? caminhos : [relative(process.cwd(), join(WEB, 'src')) || '.']
  const ausentes = alvos.filter((c) => !existsSync(c))
  if (ausentes.length > 0) {
    for (const c of ausentes) escrever(`caminho inexistente: ${c}`)
    return 2
  }

  const ocorrencias = conferirCaminhos(alvos)
  if (resumo) {
    for (const [diretorio, n] of resumirPorDiretorio(ocorrencias)) escrever(`${String(n).padStart(6)}  ${diretorio}`)
  } else {
    for (const o of ocorrencias) {
      const texto = o.texto.length > 100 ? `${o.texto.slice(0, 99)}…` : o.texto
      escrever(`${o.arquivo}:${o.linha}:${o.coluna}: ${o.tipo}: ${JSON.stringify(texto)}`)
    }
  }
  const arquivos = new Set(ocorrencias.map((o) => o.arquivo)).size
  escrever(
    ocorrencias.length === 0
      ? 'nenhum texto solto'
      : `${contar(ocorrencias.length, 'texto solto', 'textos soltos')} em ${contar(arquivos, 'arquivo', 'arquivos')}: mova-os para os dicionários (src/i18n/locales)`,
  )
  return ocorrencias.length === 0 ? 0 : 1
}

// Rodado como programa (e não importado pelos testes).
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  process.exitCode = principal(process.argv.slice(2))
}
