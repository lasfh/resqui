/**
 * O que a interface faz com uma requisição antes de editá-la, de compará-la e
 * de mandá-la ao servidor.
 *
 * Fica fora do hook do workspace porque é conta pura: um campo novo do modelo
 * passa a valer para o rascunho, para o "não salva" e para o envio sem que
 * ninguém precise lembrar de acrescentá-lo a uma lista.
 */

import type { RequestModel } from './types'

/** Os campos que toda requisição em edição tem, venha de onde vier. */
type CamposGarantidos = Required<
  Pick<
    RequestModel,
    | 'headers'
    | 'query'
    | 'cookies'
    | 'pathVariables'
    | 'body'
    | 'auth'
    | 'scripts'
    | 'examples'
    | 'options'
  >
>

/**
 * Dá à requisição os campos que ela pode não trazer.
 *
 * A bancada devolve cada rascunho como foi gravado, e um gravado antes de um
 * campo existir chega sem ele; o mesmo vale para uma requisição que outro
 * programa montou — um cURL importado, uma criada pela API. Passando por aqui
 * ao abrir, ao restaurar e ao salvar, o resto da interface lê `draft.scripts`
 * ou `draft.pathVariables` sem perguntar antes se existem.
 *
 * Só preenche o que falta: o que veio escrito fica como veio.
 */
export function normalizarRequisicao<T extends Partial<RequestModel>>(
  req: T,
): T & CamposGarantidos {
  const garantidos: CamposGarantidos = {
    headers: req.headers ?? [],
    query: req.query ?? [],
    cookies: req.cookies ?? [],
    pathVariables: req.pathVariables ?? [],
    // Modo e tipo em branco são o valor zero do servidor para "não informado",
    // e um seletor sem opção escolhida não diz isso a ninguém.
    body: req.body?.mode ? req.body : { ...req.body, mode: 'none' },
    auth: req.auth?.type ? req.auth : { ...req.auth, type: 'inherit' },
    scripts: req.scripts ?? {},
    examples: req.examples ?? [],
    options: req.options ?? {},
  }
  return { ...req, ...garantidos }
}

/**
 * Remove os campos que só o servidor define, antes de enviar ao backend. O
 * resto vai inteiro, listas e objetos vazios inclusive: o PUT do servidor
 * mescla, e é o vazio escrito que apaga o que estava salvo.
 */
export function paraEnvio(req: RequestModel): Partial<RequestModel> {
  const { createdAt: _c, updatedAt: _u, contract: _ct, ...resto } = req
  return resto
}

/**
 * O que vai para executar a requisição ou gerar o código dela: o mesmo de
 * `paraEnvio`, sem os exemplos. Eles não mudam nada no envio, e uma requisição
 * pode guardar até 50 deles de 1 MB — mandados junto, passariam do teto do
 * corpo das rotas de execução e a requisição deixaria de rodar.
 */
export function paraExecucao(req: RequestModel): Partial<RequestModel> {
  const { examples: _e, ...resto } = paraEnvio(req)
  return resto
}

/**
 * O corpo do PUT que salva a aba. Os exemplos só vão quando diferem da cópia
 * salva: quem os muda são as rotas de exemplos, que devolvem a requisição para
 * a aba (`aplicarRequisicaoDoServidor`), então no caso comum eles são o mesmo
 * objeto da cópia salva — e ausentes no PUT, que mescla, ficam como estão. É o
 * que deixa salvar uma requisição cujos exemplos, somados, passam do teto do
 * corpo do PUT.
 */
export function paraGravar(draft: RequestModel, saved: RequestModel | null): Partial<RequestModel> {
  const mesmos =
    saved !== null &&
    (draft.examples === saved.examples || (!draft.examples?.length && !saved.examples?.length))
  return mesmos ? paraExecucao(draft) : paraEnvio(draft)
}

/**
 * O que identifica a requisição e o lugar dela na árvore. Quem edita não mexe
 * em nada disso, então nada disso diz se a aba tem alteração a salvar.
 */
const FORA_DA_COMPARACAO = new Set([
  'id',
  'collectionId',
  'folderId',
  'position',
  'sourceKey',
  'contract',
  'createdAt',
  'updatedAt',
])

/**
 * Vazio e ausente são a mesma coisa para o servidor, que omite um e outro ao
 * responder. `false` e `0` ficam de fora de propósito: numa sobrescrita de
 * execução, `followRedirects: false` é uma escolha, e ausente é herdar.
 */
function vazio(valor: unknown): boolean {
  if (valor === undefined || valor === null || valor === '') return true
  if (Array.isArray(valor)) return valor.length === 0
  return typeof valor === 'object' && Object.keys(valor).length === 0
}

/**
 * Reescreve o valor numa forma em que dois conteúdos iguais dão o mesmo texto:
 * chaves em ordem — a ordem das chaves de um objeto não diz nada sobre ele — e
 * sem os campos vazios. A ordem de uma lista é conteúdo, e fica.
 */
function canonico(valor: unknown): unknown {
  if (Array.isArray(valor)) return valor.map(canonico)
  if (valor === null || typeof valor !== 'object') return valor

  const origem = valor as Record<string, unknown>
  const saida: Record<string, unknown> = {}
  for (const chave of Object.keys(origem).sort()) {
    const campo = canonico(origem[chave])
    if (!vazio(campo)) saida[chave] = campo
  }
  return saida
}

/**
 * As assinaturas já calculadas. Um rascunho nunca é alterado no lugar — cada
 * edição cria um objeto novo —, então a identidade do objeto serve de chave, e
 * a barra de abas não refaz a conta de todas as abas a cada tecla digitada em
 * uma delas.
 */
const assinaturas = new WeakMap<object, string>()

/**
 * O texto canônico de cada campo-objeto já visto. Uma edição troca só o campo
 * editado e mantém a identidade dos outros, então a tecla digitada num script
 * não reescreve os exemplos — até 50 respostas de 1 MB — para comparar.
 */
const textosDeCampo = new WeakMap<object, string>()

function textoDoCampo(valor: unknown): string {
  if (valor === null || typeof valor !== 'object') {
    return vazio(valor) ? '' : JSON.stringify(valor)
  }
  const pronto = textosDeCampo.get(valor)
  if (pronto !== undefined) return pronto
  const forma = canonico(valor)
  const texto = vazio(forma) ? '' : JSON.stringify(forma)
  textosDeCampo.set(valor, texto)
  return texto
}

/**
 * O texto canônico de cada campo de conteúdo da requisição, em ordem de chave
 * e sem os vazios: o mesmo critério de `canonico`, campo a campo. É a base das
 * duas perguntas — se a requisição mudou (`mesmaRequisicao`) e o que mudou
 * nela (`camposDiferentes`) —, para as duas nunca discordarem.
 */
function textosDosCampos(req: Partial<RequestModel>): Map<string, string> {
  const textos = new Map<string, string>()
  const normalizada = normalizarRequisicao(req) as Record<string, unknown>
  for (const chave of Object.keys(normalizada).sort()) {
    if (FORA_DA_COMPARACAO.has(chave)) continue
    const texto = textoDoCampo(normalizada[chave])
    if (texto !== '') textos.set(chave, texto)
  }
  return textos
}

function assinatura(req: Partial<RequestModel>): string {
  const pronta = assinaturas.get(req)
  if (pronta !== undefined) return pronta

  const partes = [...textosDosCampos(req)].map(([chave, valor]) => `${JSON.stringify(chave)}:${valor}`)
  const texto = `{${partes.join(',')}}`
  assinaturas.set(req, texto)
  return texto
}

/**
 * Os campos de conteúdo em que as duas requisições diferem, em ordem de chave,
 * pela mesma conta de `mesmaRequisicao`: vazia exatamente quando ela diz que
 * são a mesma. Identidade, lugar na árvore e datas nunca entram.
 */
export function camposDiferentes(a: Partial<RequestModel>, b: Partial<RequestModel>): string[] {
  if (a === b) return []
  const deA = textosDosCampos(a)
  const deB = textosDosCampos(b)
  const chaves = new Set([...deA.keys(), ...deB.keys()])
  return [...chaves].sort().filter((chave) => deA.get(chave) !== deB.get(chave))
}

/**
 * Diz se duas requisições têm o mesmo conteúdo — se salvar uma por cima da
 * outra não mudaria nada.
 *
 * A comparação é pela requisição inteira, menos identidade e datas, e não por
 * uma lista de campos conhecidos: com a lista, um campo novo do modelo que
 * ninguém lembrasse de incluir deixaria o botão Salvar desligado depois de uma
 * edição de verdade.
 */
export function mesmaRequisicao(a: Partial<RequestModel>, b: Partial<RequestModel>): boolean {
  return a === b || assinatura(a) === assinatura(b)
}
