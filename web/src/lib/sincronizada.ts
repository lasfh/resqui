/**
 * As abas de uma coleção sincronizada com um arquivo da extensão do VS Code:
 * o que acontece com cada uma quando o arquivo muda.
 *
 * A requisição de uma coleção sincronizada é do arquivo, e o rascunho da aba é
 * da pessoa — o que ela preencheu para enviar. A aba tem dois estados:
 *
 *   - sem edição local (rascunho igual à versão salva): acompanha o arquivo
 *     sozinha, a cada sincronização e ao reabrir a interface;
 *   - com edição local: o rascunho é a versão nova do arquivo com os campos
 *     que a pessoa mexeu por cima (`CAMPOS_DA_PESSOA`). O que ela não mexeu —
 *     e o nome, a descrição, o lugar na árvore e os exemplos, que ela nem pode
 *     mexer — acompanha o arquivo; a versão salva, com que o rascunho é
 *     comparado e para a qual "Restaurar do arquivo" volta, passa a ser a nova.
 *
 * A requisição que saiu do documento fecha a aba sem edição local (quem chama
 * avisa); a aba com edição local vira um rascunho não salvo, para a pessoa não
 * perder o que preencheu. Contas puras, sem React, para os testes rodarem
 * direto no Node.
 */

// A extensão vai escrita nos imports de valor porque este módulo também é
// carregado direto pelo Node, nos testes, e lá ela é obrigatória.
import { normalizarQuery } from './query.ts'
import { camposDiferentes, mesmaRequisicao } from './request-model.ts'
import type { Tab } from './tabs.ts'
import type { Collection, KeyValue, RequestModel } from './types.ts'

/**
 * Os campos da requisição que a pessoa pode mexer na aba de uma coleção
 * sincronizada: o que vai no envio. Nome e descrição ficam de fora — lá eles
 * são texto, não campo —, e os exemplos também, que não se editam no
 * rascunho. São os nomes que a bancada guarda em `OpenTab.changed`.
 */
export const CAMPOS_DA_PESSOA = [
  'method',
  'url',
  'headers',
  'query',
  'pathVariables',
  'cookies',
  'body',
  'auth',
  'options',
  'scripts',
] as const satisfies readonly (keyof RequestModel)[]

/** Um dos campos que a pessoa pode mexer numa aba de coleção sincronizada. */
export type CampoDaPessoa = (typeof CAMPOS_DA_PESSOA)[number]

/**
 * Os campos da pessoa em que o rascunho difere da versão salva, na ordem de
 * `CAMPOS_DA_PESSOA`. A comparação é a de `isDirty` (`camposDiferentes`, de
 * request-model.ts), campo a campo: um campo que só muda de forma — chave
 * fora de ordem, lista vazia no lugar de ausente — não conta como mexido.
 */
export function camposAlterados(draft: RequestModel, saved: RequestModel): CampoDaPessoa[] {
  const diferentes = new Set(camposDiferentes(draft, saved))
  return CAMPOS_DA_PESSOA.filter((campo) => diferentes.has(campo))
}

/**
 * Os nomes de campo que vieram da bancada (`OpenTab.changed`), só os que
 * existem na lista: é dado guardado no servidor, e um nome qualquer não pode
 * escolher o que se copia do rascunho. Nulo quando a bancada não trouxe a
 * lista — gravada antes de o campo existir.
 */
export function camposDaBancada(changed: unknown): CampoDaPessoa[] | null {
  if (!Array.isArray(changed)) return null
  return CAMPOS_DA_PESSOA.filter((campo) => changed.includes(campo))
}

/**
 * A versão `nova` do arquivo com os `campos` do rascunho por cima. URL, query
 * e variáveis de caminho são três vistas da mesma coisa: vindas de lados
 * diferentes, são postas de acordo de novo, a URL vencendo. Se o resultado é
 * igual à versão nova (o arquivo alcançou o que a pessoa tinha posto),
 * devolve a própria `nova`: a aba deixa de ter edição local.
 *
 * As variáveis de caminho que a pessoa preencheu sem mexer na URL entram
 * linha a linha na lista nova (`variaveisComOsValoresDaPessoa`): o valor que
 * ela deu a `:id` passa para `:petId` quando o arquivo renomeou o parâmetro —
 * também quando renomeou dois de uma vez —, e a descrição de cada uma
 * acompanha o arquivo.
 */
export function mesclarComArquivo(
  nova: RequestModel,
  draft: RequestModel,
  campos: readonly CampoDaPessoa[],
): RequestModel {
  if (campos.length === 0) return nova
  const mescla: Record<string, unknown> = { ...nova }
  for (const campo of campos) mescla[campo] = draft[campo]
  if (campos.includes('pathVariables') && !campos.includes('url')) {
    mescla.pathVariables = variaveisComOsValoresDaPessoa(nova.pathVariables ?? [], draft.pathVariables ?? [])
  }
  const pronta = normalizarQuery(mescla as unknown as RequestModel)
  return mesmaRequisicao(pronta, nova) ? nova : pronta
}

/**
 * As variáveis de caminho da versão do arquivo com o que a pessoa deu a cada
 * uma. A aba é da mesma operação do arquivo, e a identidade de uma operação é
 * o caminho com os nomes dos parâmetros apagados (`GET /pets/{}`): as
 * variáveis estão nos mesmos lugares, e só o nome pode ter mudado. Por isso,
 * com o mesmo número de variáveis, a linha casa pela posição — renomear
 * `{id}` e `{tipo}` de uma vez não perde nenhum dos dois valores, o que casar
 * pelo nome perderia —, e só com número diferente, pelo nome. Da pessoa vêm o
 * valor e se a linha vai no envio; o nome e a descrição são do arquivo.
 */
function variaveisComOsValoresDaPessoa(doArquivo: KeyValue[], daPessoa: KeyValue[]): KeyValue[] {
  const pelaPosicao = doArquivo.length === daPessoa.length
  const porNome = new Map<string, KeyValue>()
  // Duas linhas de mesmo nome valem pela primeira, como em `pathVarsDaURL`.
  for (const linha of daPessoa) if (!porNome.has(linha.key)) porNome.set(linha.key, linha)
  return doArquivo.map((linha, i) => {
    const dela = pelaPosicao ? daPessoa[i] : porNome.get(linha.key)
    return dela ? { ...linha, value: dela.value, enabled: dela.enabled } : linha
  })
}

/** Se a aba tem edição local: é de uma requisição salva e o rascunho difere dela. */
export function temEdicaoLocal(tab: Pick<Tab, 'draft' | 'saved'>): boolean {
  return tab.saved !== null && !mesmaRequisicao(tab.draft, tab.saved)
}

/**
 * O rascunho de uma requisição que saiu do arquivo, solto dela: um rascunho
 * novo (`id` de rascunho, nunca salvo) com o que a pessoa preencheu, na mesma
 * coleção — que, sendo sincronizada, deixa enviá-lo e não salvá-lo. Os
 * exemplos e a operação de origem eram da requisição que saiu, e vão com ela.
 * Sai da pasta também: ela pode ter ido embora com a operação, e a execução
 * de um rascunho numa pasta que não existe mais falha antes de enviar.
 */
export function rascunhoSolto(draft: RequestModel, id: string): RequestModel {
  const { sourceKey: _origem, ...resto } = draft
  return { ...resto, id, folderId: null, position: 0, examples: [] }
}

/**
 * A aba depois de a sincronização trazer a versão `nova` da requisição dela;
 * `nova` nula quando a requisição saiu do documento.
 *
 * Sem edição local, rascunho e versão salva viram a nova; se ela saiu, a aba
 * fecha (devolve `null`). Com edição local, o rascunho vira a mescla da nova
 * com os campos que a pessoa mexeu (`mesclarComArquivo`); se ela saiu, a aba
 * vira um rascunho não salvo com o id que `idDeSolta` der (`rascunhoSolto`).
 * Nada mudou: a mesma aba, a mesma referência — quem compara por identidade
 * não redesenha à toa. Um rascunho nunca salvo não é de requisição nenhuma do
 * arquivo e volta como estava.
 */
export function reconciliarAba(tab: Tab, nova: RequestModel | null, idDeSolta: () => string): Tab | null {
  if (!tab.saved) return tab
  const editada = temEdicaoLocal(tab)
  if (nova === null) {
    if (!editada) return null
    const id = idDeSolta()
    return { ...tab, id, draft: rascunhoSolto(tab.draft, id), saved: null, running: false }
  }
  if (!editada) {
    if (tab.draft === nova && tab.saved === nova) return tab
    return { ...tab, draft: nova, saved: nova }
  }
  return { ...tab, saved: nova, draft: mesclarComArquivo(nova, tab.draft, camposAlterados(tab.draft, tab.saved)) }
}

/**
 * O resultado de reconciliar as abas com o que a sincronização trouxe. `A` é
 * o tipo da lista que entrou: só abas de requisição, ou a lista da barra, com
 * as de mock (que passam sem ser tocadas).
 */
export interface AbasReconciliadas<A extends Tab | AbaDeMockQualquer = Tab> {
  /** As abas que ficam, na ordem em que estavam — as soltas no lugar delas. */
  abas: A[]
  /** As que fecham porque a requisição saiu do documento, para o aviso. */
  fechadas: Tab[]
  /**
   * As que viraram rascunho não salvo porque a requisição saiu do documento e
   * elas tinham edição local: a aba como era e o id novo, para o aviso e para
   * a aba da frente acompanhar a troca de id.
   */
  soltas: { antes: Tab; id: string }[]
}

/**
 * Uma aba de mock ou de serviço, do ponto de vista daqui: o arquivo não tem
 * mock nem serviço, e basta saber reconhecê-la para deixá-la passar. Os tipos
 * de verdade são o `MockTab` e o `ServiceTab` de lib/tabs.ts, que importa este
 * módulo — reconhecer pelo discriminante evita a importação de volta.
 */
interface AbaDeMockQualquer {
  kind: 'mock' | 'service'
  id: string
}

/**
 * Aplica `reconciliarAba` às abas que têm versão nova em `novas` (id da
 * requisição → versão nova, ou `null` se ela saiu do documento). Aba sem
 * entrada no mapa — de outra coleção, ou cuja leitura falhou por outro motivo
 * — fica como está: sem saber, não se fecha nem se troca nada. As abas de
 * mock passam intactas, no lugar delas: o arquivo não tem mock.
 *
 * `idDeSolta` recebe o id da aba que vai virar rascunho e devolve o id dela
 * como rascunho. Quem reconcilia a mesma lista duas vezes (uma para os
 * avisos, outra dentro de `setAbas`) passa uma função que devolve o mesmo id
 * para a mesma aba.
 */
export function reconciliarAbas<A extends Tab | AbaDeMockQualquer>(
  tabs: readonly A[],
  novas: ReadonlyMap<string, RequestModel | null>,
  idDeSolta: (antigo: string) => string,
): AbasReconciliadas<A> {
  const abas: A[] = []
  const fechadas: Tab[] = []
  const soltas: AbasReconciliadas['soltas'] = []
  for (const aba of tabs) {
    if (aba.kind !== undefined || !novas.has(aba.id)) {
      abas.push(aba)
      continue
    }
    // Sem o discriminante, é a aba de requisição.
    const tab = aba as Tab
    const reconciliada = reconciliarAba(tab, novas.get(tab.id) ?? null, () => idDeSolta(tab.id))
    if (!reconciliada) {
      fechadas.push(tab)
      continue
    }
    // A reconciliada é uma aba de requisição como a que entrou: cabe na lista.
    abas.push(reconciliada as A)
    if (reconciliada.id !== tab.id) soltas.push({ antes: tab, id: reconciliada.id })
  }
  return { abas, fechadas, soltas }
}

/**
 * O rascunho de uma aba restaurada da bancada. Fora de coleção sincronizada,
 * fica o guardado, com os exemplos da versão salva, que a bancada não guarda.
 *
 * Numa coleção sincronizada, a aba que estava sem edição local (`dirty` falso
 * ou ausente) acompanha o arquivo: o rascunho guardado é só a versão de antes,
 * e o que vale é a salva, relida agora. Com edição local, a mesma mescla da
 * sincronização com a interface aberta (`mesclarComArquivo`): a versão salva
 * com os campos que a bancada diz que a pessoa mexeu (`changed`). Uma bancada
 * gravada antes desse campo não diz quais foram: fica o rascunho guardado,
 * com o nome, a descrição, o lugar na árvore e os exemplos da versão salva —
 * o que a pessoa não pode mexer acompanha o arquivo mesmo assim, e a pasta
 * velha daria a herança de auth errada.
 */
export function rascunhoRestaurado(
  guardado: RequestModel,
  saved: RequestModel,
  {
    somenteLeitura,
    dirty,
    changed,
  }: { somenteLeitura: boolean; dirty: boolean | undefined; changed?: unknown },
): RequestModel {
  if (!somenteLeitura) return { ...guardado, examples: saved.examples ?? [] }
  if (!dirty) return saved
  const campos = camposDaBancada(changed)
  if (campos) return mesclarComArquivo(saved, guardado, campos)
  const restaurado: RequestModel = {
    ...guardado,
    name: saved.name,
    description: saved.description,
    folderId: saved.folderId,
    position: saved.position,
    sourceKey: saved.sourceKey,
    examples: saved.examples ?? [],
  }
  return mesmaRequisicao(restaurado, saved) ? saved : restaurado
}

/**
 * O rascunho de volta à versão do arquivo: o "Restaurar do arquivo" da aba
 * com edição local. A aba nunca salva não tem para onde voltar.
 */
export function restaurarDoArquivo(tab: Tab): Tab {
  if (!tab.saved || tab.draft === tab.saved) return tab
  return { ...tab, draft: tab.saved }
}

/**
 * Se a sincronização mudou alguma requisição — o que decide se vale o aviso de
 * que a coleção acompanhou o arquivo. Tudo zero é sincronização que não mexeu
 * em requisição nenhuma (só na descrição da coleção, por exemplo).
 */
export function temMudancas(m: { added: number; updated: number; removed: number }): boolean {
  return m.added + m.updated + m.removed > 0
}

/**
 * O nome do arquivo de uma coleção sincronizada, para um aviso curto: o
 * último pedaço do caminho (`api/estoque.swagger.json` → `estoque.swagger.json`),
 * com barra de qualquer sistema. A faixa da barra lateral mostra o caminho
 * inteiro.
 */
export function arquivoDaFonte(source: Collection['source']): string {
  const caminho = source?.path ?? ''
  return caminho.split(/[\\/]/).filter(Boolean).at(-1) ?? caminho
}

/**
 * Para qual coleção a barra lateral vai depois de restaurar as abas: a da aba
 * da frente, para a tela não contar duas histórias — a menos que o hospedeiro
 * tenha pedido uma (`?collection=`, ou um `open-collection` que chegou antes
 * de a restauração terminar). O pedido foi o motivo de abrir a interface, e
 * vence; aí a função devolve nulo, que é "não mexa".
 */
export function colecaoDepoisDaRestauracao(
  pedida: string | null,
  daAbaDaFrente: string | null | undefined,
): string | null {
  if (pedida) return null
  return daAbaDaFrente || null
}
