/**
 * As abas do editor: o que é uma, e as perguntas que se fazem sobre ela sem
 * precisar do React — está alterada? fechar perde trabalho? o que dela vai para
 * a bancada?
 *
 * A barra tem três tipos de aba numa lista só (`AbaAberta`): a de requisição
 * (`Tab`), a de sempre; a de mock (`MockTab`), que edita um mock da coleção
 * como a outra edita uma requisição — marca de alterada, Salvar, fechar,
 * reordenar, e volta ao reabrir —; e a de serviço em contêiner
 * (`ServiceTab`), que edita o servidor da pessoa do mesmo jeito.
 * Uma lista só porque a ordem da barra, a aba da frente e a bancada são uma
 * só; o tipo se distingue por `kind`.
 */

// A extensão vai escrita nos imports de valor porque este módulo também é
// carregado direto pelo Node, nos testes, e lá ela é obrigatória.
import { IDIOMAS, textosDe } from '../i18n/index.ts'
import type { MockTryResult, MockTryStream, TipoDoTeste } from './ia-types.ts'
import {
  MANIPULADOR_INICIAL,
  MAX_BYTES_DO_CODIGO,
  bytesDoTexto,
  caminhoDeExemplo,
  mesmaRota,
  mockCompleto,
  paraEnvioDoMock,
} from './mock-codigo.ts'
import { mesmaRequisicao } from './request-model.ts'
import { arquivoInicial, servicoAlterado, servicoCompleto, servicoVazio } from './servicos.ts'
import type { MockService } from './servicos-types.ts'
import { camposAlterados } from './sincronizada.ts'
import {
  REQUEST_SECTIONS,
  emptyMock,
  mockComCodigo,
  type GRPCStreamType,
  type Mock,
  type OpenTab,
  type RequestModel,
  type RequestSection,
  type ResponseModel,
  type Workspace,
} from './types.ts'

/** Uma requisição aberta no editor. */
export interface Tab {
  /** Ausente: é o que distingue a aba de requisição da de mock. */
  kind?: undefined
  /** Id da requisição salva, ou `draft:<n>` para uma ainda não salva. */
  id: string
  /**
   * O que está na tela. Nunca é alterado no lugar: cada edição troca o objeto,
   * e é pela identidade dele que se sabe que algo mudou.
   */
  draft: RequestModel
  /** Cópia do que está no servidor, para detectar alterações não salvas. */
  saved: RequestModel | null
  response: ResponseModel | null
  running: boolean
  /** Seção aberta no editor. É por aba: trocar de aba não mexe na outra. */
  section: RequestSection
  /**
   * A fase aberta no editor de scripts. Mora na aba, e não no editor, para o
   * "Ver o script" da resposta poder abrir a fase certa do lado de lá. Não vai
   * para a bancada: ausente, o editor abre na que tem conteúdo.
   */
  scriptPhase?: 'preRequest' | 'test'
  /**
   * Tipo de stream do método gRPC selecionado na aba (estado transitório; não
   * vai para a bancada).
   */
  grpcStreamType?: GRPCStreamType
}

/** Onde o editor marca o erro do último "Testar": linha e coluna a partir de 1. */
export interface MarcaDoErro {
  line: number
  column?: number
  message: string
}

/**
 * O "Testar" de um mock com código: o pedido de exemplo que a pessoa
 * preencheu e o que o último teste deu. Mora na aba, e não no painel, para
 * sobreviver à troca de aba — o painel do teste e o editor do código são
 * componentes diferentes, e a marca do erro passa de um para o outro por
 * aqui. Não vai para a bancada: é de uma sessão. Um teste em curso não mora
 * aqui: é abandonado quando a aba sai da frente.
 */
export interface TesteDoMock {
  /**
   * O caminho concreto do pedido de exemplo. Nulo enquanto acompanha o do
   * mock (`caminhoDoTeste`): só vira texto próprio quando a pessoa escreve nele.
   */
  caminho: string | null
  /** A query, sem o `?`; uma escrita no caminho também vale. */
  query: string
  /** Os headers, um por linha (`Nome: valor`). */
  headers: string
  corpo: string
  /** O que o código respondeu no último teste. */
  resultado: MockTryResult | null
  /**
   * O roteiro mandado com o último teste (null: nenhum). O resultado diz só
   * que a sessão fechou e onde o relógio parou; quem fechou e até quando o
   * relógio podia andar saem daqui — e não do que está nos campos agora, que
   * a pessoa pode ter mudado depois do teste.
   */
  roteiro?: MockTryStream | null
  /** A falha do último teste que nem chegou ao código (a mensagem). */
  falha: string | null
  /** O erro com posição do último teste, marcado no editor até o código mudar. */
  marca: MarcaDoErro | null
  /**
   * Como fazer o teste ("Testar como"): HTTP, SSE ou WebSocket. Ausente
   * enquanto acompanha o código (`tipoPeloCodigo`): só vira escolha própria
   * quando a pessoa escolhe.
   */
  pedirComo?: TipoDoTeste
  /** O que o cliente simulado manda no teste de WebSocket, uma mensagem por linha. */
  mensagens?: string
  /** O cliente simulado fecha a sessão depois da última mensagem. */
  fecharNoFim?: boolean
  /** Até quando o relógio simulado anda, em ms; ausente vale 10 s. */
  horizonteMs?: number
}

/** Um mock aberto no editor. */
export interface MockTab {
  kind: 'mock'
  /** `mock:<id do mock>` para um mock salvo; `mock:novo:<n>` para um nunca salvo. */
  id: string
  /**
   * O que está na tela, sempre completo (`mockCompleto`: os padrões
   * preenchidos). Como o da requisição, nunca é alterado no lugar.
   */
  draft: Mock
  /** Cópia do que está no servidor, completa; null num mock nunca salvo. */
  saved: Mock | null
  /** O "Testar" do mock com código. Não vai para a bancada. */
  teste: TesteDoMock
  /**
   * O segundo painel: o de sempre ("Testar" no mock com código, "Body" no
   * de resposta fixa) ou o chat com a IA. Ausente vale o de sempre. Não vai
   * para a bancada: reabrir o Resqui volta ao de sempre.
   */
  painel?: PainelDoMock
}

/** O segundo painel da aba de mock: o de sempre, ou o chat com a IA. */
export type PainelDoMock = 'principal' | 'trafego' | 'ia'

/** O painel da direita da aba de serviço: Configuração, Console ou o chat com a IA. */
export type PainelDoServico = 'config' | 'console' | 'ia'

/** Um serviço em contêiner aberto no editor. */
export interface ServiceTab {
  kind: 'service'
  /** `servico:<id do serviço>` para um salvo; `servico:novo:<n>` para um nunca salvo. */
  id: string
  /** O que está na tela, completo (`servicoCompleto`); nunca alterado no lugar. */
  draft: MockService
  /** Cópia do que está no servidor, completa; null num serviço nunca salvo. */
  saved: MockService | null
  /** O arquivo aberto no editor; null sem arquivo. Não vai para a bancada. */
  arquivo: string | null
  /** O painel da direita: Configuração, Console ou IA. Não vai para a bancada. */
  painel: PainelDoServico
  /**
   * A aba de um serviço novo mostra os cartões das predefinições até a pessoa
   * escolher por onde começar; escolher uma predefinição já salva o serviço.
   */
  escolhendo: boolean
  /**
   * Nos cartões, a pessoa escolheu "Gerar com IA": o chat ocupa a área no
   * lugar deles, até ela voltar aos cartões ou criar o serviço. Não vai para a
   * bancada.
   */
  comIA?: boolean
}

/** Uma aba da barra, de qualquer tipo. */
export type AbaAberta = Tab | MockTab | ServiceTab

/** Diz se a aba é de mock. */
export function ehAbaDeMock(aba: AbaAberta): aba is MockTab {
  return aba.kind === 'mock'
}

/** Diz se a aba é de serviço em contêiner. */
export function ehAbaDeServico(aba: AbaAberta): aba is ServiceTab {
  return aba.kind === 'service'
}

/** Diz se a aba é de requisição: a que não tem tipo. */
export function ehAbaDeRequisicao(aba: AbaAberta): aba is Tab {
  return aba.kind === undefined
}

/** A coleção da aba: a da requisição, a do mock ou a do serviço. */
export function colecaoDaAba(aba: AbaAberta): string {
  return aba.draft.collectionId
}

// --- ids ---

/** Prefixo do id de uma aba que ainda não existe no servidor. */
const PREFIXO_DE_RASCUNHO = 'draft:'

/** O id da enésima aba de rascunho. */
export function idDeRascunho(n: number): string {
  return `${PREFIXO_DE_RASCUNHO}${n}`
}

/** Diz se o id é de uma aba de requisição nunca salva. */
export function ehRascunho(id: string): boolean {
  return id.startsWith(PREFIXO_DE_RASCUNHO)
}

/** Maior número já usado em um id `draft:<n>`, para o contador seguir dali. */
export function maiorRascunho(abas: readonly Pick<AbaAberta, 'id'>[]): number {
  return maiorNumero(abas, PREFIXO_DE_RASCUNHO)
}

/**
 * Prefixo do id da aba de mock. Nunca começa com `draft:`: o de rascunho é o
 * que diz, em tanto lugar do código, "requisição nunca salva".
 */
const PREFIXO_DE_MOCK = 'mock:'

/**
 * Prefixo do id da aba de um mock nunca salvo. O id de um mock salvo é o
 * hexadecimal que o servidor dá: nunca começa com `novo:`.
 */
const PREFIXO_DE_MOCK_NOVO = `${PREFIXO_DE_MOCK}novo:`

/** O id da aba de um mock salvo. */
export function idDaAbaDeMock(mockId: string): string {
  return `${PREFIXO_DE_MOCK}${mockId}`
}

/** O id da enésima aba de mock nunca salvo. */
export function idDeMockNovo(n: number): string {
  return `${PREFIXO_DE_MOCK_NOVO}${n}`
}

/** Diz se o id é da aba de um mock nunca salvo. */
export function ehMockNovo(id: string): boolean {
  return id.startsWith(PREFIXO_DE_MOCK_NOVO)
}

/** O id do mock salvo de uma aba de mock; nulo num mock novo ou num id que não é de mock. */
export function mockIdDaAba(id: string): string | null {
  if (!id.startsWith(PREFIXO_DE_MOCK) || ehMockNovo(id)) return null
  return id.slice(PREFIXO_DE_MOCK.length) || null
}

/**
 * O id em vigor da aba que alguém chama por `tabId`. O Salvar de um mock novo
 * (`mock:novo:N` → `mock:<id>`) ou de um rascunho de requisição (`draft:N` →
 * `<id>`), e a geração com IA, trocam o id da aba; uma chamada com o id
 * antigo — a resposta do "Testar", uma tecla — que chegue no mesmo lote do
 * React, ou antes de a tela saber do id novo, não acharia a aba e se
 * perderia. `renomeadas` (antigo → novo) é seguido até um id que esteja nas
 * abas; o id que já está nelas vale como está. Sem achar, o próprio `tabId`
 * (quem chama não acha nada, como antes).
 */
export function idEmVigor(
  abas: readonly Pick<AbaAberta, 'id'>[],
  tabId: string,
  renomeadas: ReadonlyMap<string, string>,
): string {
  let id = tabId
  // O limite segura um ciclo (que não deveria existir) sem travar a tela.
  for (let passos = 0; passos < 16; passos++) {
    if (abas.some((a) => a.id === id)) return id
    const novo = renomeadas.get(id)
    if (!novo) break
    id = novo
  }
  return tabId
}

/**
 * A chave, em `emCurso`, do que corre na aba que hoje se chama `tabId`: ela
 * mesma, ou o id antigo que `renomeadas` leva até ela. É a outra mão de
 * `idEmVigor`: um envio começado num rascunho guarda o controle (o do fluxo,
 * o socket) pelo id de antes do Salvar, e o Parar, a mensagem e o fechar
 * chegam com o id de agora. Sem achar, undefined.
 */
export function chaveEmCurso(
  emCurso: ReadonlyMap<string, unknown>,
  tabId: string,
  renomeadas: ReadonlyMap<string, string>,
): string | undefined {
  if (emCurso.has(tabId)) return tabId
  for (const chave of emCurso.keys()) {
    let id = chave
    // O mesmo limite de `idEmVigor`, contra um ciclo que não deveria existir.
    for (let passos = 0; passos < 16; passos++) {
      const novo = renomeadas.get(id)
      if (!novo) break
      if (novo === tabId) return chave
      id = novo
    }
  }
  return undefined
}

/** Maior número já usado em um id `mock:novo:<n>`, para o contador seguir dali. */
export function maiorMockNovo(abas: readonly Pick<AbaAberta, 'id'>[]): number {
  return maiorNumero(abas, PREFIXO_DE_MOCK_NOVO)
}

/** Prefixo do id da aba de serviço; nunca começa com `draft:` nem com `mock:`. */
const PREFIXO_DE_SERVICO = 'servico:'

/** Prefixo do id da aba de um serviço nunca salvo (o id do servidor é hexadecimal). */
const PREFIXO_DE_SERVICO_NOVO = `${PREFIXO_DE_SERVICO}novo:`

/** O id da aba de um serviço salvo. */
export function idDaAbaDeServico(serviceId: string): string {
  return `${PREFIXO_DE_SERVICO}${serviceId}`
}

/** O id da enésima aba de serviço nunca salvo. */
export function idDeServicoNovo(n: number): string {
  return `${PREFIXO_DE_SERVICO_NOVO}${n}`
}

/** Diz se o id é da aba de um serviço nunca salvo. */
export function ehServicoNovo(id: string): boolean {
  return id.startsWith(PREFIXO_DE_SERVICO_NOVO)
}

/** O id do serviço salvo de uma aba de serviço; nulo num serviço novo ou num id que não é de serviço. */
export function servicoIdDaAba(id: string): string | null {
  if (!id.startsWith(PREFIXO_DE_SERVICO) || ehServicoNovo(id)) return null
  return id.slice(PREFIXO_DE_SERVICO.length) || null
}

/** Maior número já usado em um id `servico:novo:<n>`, para o contador seguir dali. */
export function maiorServicoNovo(abas: readonly Pick<AbaAberta, 'id'>[]): number {
  return maiorNumero(abas, PREFIXO_DE_SERVICO_NOVO)
}

function maiorNumero(abas: readonly Pick<AbaAberta, 'id'>[], prefixo: string): number {
  return abas.reduce((maior, t) => {
    if (!t.id.startsWith(prefixo)) return maior
    const n = Number(t.id.slice(prefixo.length))
    return Number.isFinite(n) ? Math.max(maior, n) : maior
  }, 0)
}

// --- a aba de requisição ---

/**
 * A seção em que a aba abre. Valor desconhecido — de uma versão anterior, de
 * uma mais nova ou de um banco editado à mão — não pode deixar a aba sem seção
 * nenhuma, e cai na primeira.
 */
export function secaoValida(section: string | undefined): RequestSection {
  return REQUEST_SECTIONS.includes(section as RequestSection)
    ? (section as RequestSection)
    : 'params'
}

/**
 * Se a requisição em edição difere da versão salva. A conta é de
 * `mesmaRequisicao`: vale o conteúdo inteiro, então um campo novo do modelo
 * suja a aba sem ninguém precisar listá-lo.
 */
export function isDirty(tab: Pick<Tab, 'draft' | 'saved'>): boolean {
  if (!tab.saved) return true
  return !mesmaRequisicao(tab.draft, tab.saved)
}

// --- a aba de mock ---

/** O teste de uma aba que acabou de abrir: nada preenchido, nada rodado. */
export function testeVazio(): TesteDoMock {
  return { caminho: null, query: '', headers: '', corpo: '', resultado: null, falha: null, marca: null }
}

/** O caminho do pedido de exemplo: o que a pessoa escreveu, ou o do mock com `1` nas variáveis. */
export function caminhoDoTeste(tab: Pick<MockTab, 'draft' | 'teste'>): string {
  return tab.teste.caminho ?? caminhoDeExemplo(tab.draft.path)
}

/** A aba de um mock salvo, recém-aberta: rascunho e cópia salva são ele. */
export function abaDoMock(mock: Mock): MockTab {
  const completo = mockCompleto(mock)
  return { kind: 'mock', id: idDaAbaDeMock(completo.id), draft: completo, saved: completo, teste: testeVazio() }
}

/**
 * A aba de um mock novo, nunca salvo, na coleção dada. Nasce do mock em
 * branco com os `campos` por cima; o que identifica e situa o mock (id,
 * coleção, posição, datas) não vem de fora: quem dá é o servidor, ao salvar.
 */
export function abaDeMockNovo(id: string, collectionId: string, campos: Partial<Mock> = {}): MockTab {
  const {
    id: _id,
    collectionId: _colecao,
    position: _posicao,
    createdAt: _criado,
    updatedAt: _alterado,
    ...conteudo
  } = campos
  const draft = mockCompleto({ ...emptyMock(collectionId), ...conteudo, collectionId })
  return { kind: 'mock', id, draft, saved: null, teste: testeVazio() }
}

/**
 * A aba com o rascunho alterado por `campos` — ou pelo que a função calcular a
 * partir do rascunho atual. Mexer no código apaga a marca do erro do último
 * teste: a linha dela já não é a mesma. Sem mudança, a mesma aba.
 */
export function mockEditado(tab: MockTab, campos: Partial<Mock> | ((draft: Mock) => Partial<Mock>)): MockTab {
  const patch = typeof campos === 'function' ? campos(tab.draft) : campos
  const mudou = (Object.keys(patch) as (keyof Mock)[]).some((campo) => !Object.is(patch[campo], tab.draft[campo]))
  if (!mudou) return tab
  const draft = { ...tab.draft, ...patch }
  return { ...tab, draft, teste: testeParaOCodigo(tab, draft) }
}

/**
 * O teste da aba com o rascunho trocado para `draft`: a marca do erro do
 * último teste sai quando o código muda — a linha e a coluna dela eram do
 * código anterior. Vale para quem edita (`mockEditado`) e para o que troca o
 * código por fora: a geração com IA (`abaComMockGravado`) e uma versão nova
 * do servidor (`reconciliarAbasDeMock`).
 */
function testeParaOCodigo(tab: MockTab, draft: Mock): TesteDoMock {
  return draft.code !== tab.draft.code && tab.teste.marca ? { ...tab.teste, marca: null } : tab.teste
}

/**
 * O que identifica o mock e o lugar dele. Quem edita não mexe em nada disso,
 * então nada disso diz se a aba tem o que salvar — e, numa versão nova vinda
 * do servidor, é sempre a dele que vale.
 */
const IDENTIDADE_DO_MOCK = ['id', 'collectionId', 'position', 'createdAt', 'updatedAt'] as const
const FORA_DA_COMPARACAO_DO_MOCK: ReadonlySet<string> = new Set(IDENTIDADE_DO_MOCK)

/**
 * Vazio e ausente são a mesma coisa para o servidor, que omite um e outro ao
 * responder; `false` e `0` não: são escolhas. É o mesmo critério da
 * requisição (lib/request-model.ts).
 */
function vazio(valor: unknown): boolean {
  if (valor === undefined || valor === null || valor === '') return true
  if (Array.isArray(valor)) return valor.length === 0
  return typeof valor === 'object' && Object.keys(valor).length === 0
}

/** O valor numa forma em que dois conteúdos iguais dão o mesmo texto: chaves em ordem, sem os vazios. */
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

/** O texto canônico de um campo; vazio é `''`. */
function textoDoCampo(valor: unknown): string {
  const forma = canonico(valor)
  return vazio(forma) ? '' : JSON.stringify(forma)
}

/** Se o campo tem o mesmo conteúdo nos dois mocks. */
function mesmoCampo(a: Partial<Mock>, b: Partial<Mock>, campo: string): boolean {
  return (
    textoDoCampo((a as Record<string, unknown>)[campo]) === textoDoCampo((b as Record<string, unknown>)[campo])
  )
}

/** As chaves dos objetos dados, sem repetir. */
function chavesDe(...objetos: object[]): string[] {
  return [...new Set(objetos.flatMap((o) => Object.keys(o)))]
}

/** Se os dois mocks são iguais em tudo, identidade e datas inclusive. */
function mesmoMock(a: Partial<Mock>, b: Partial<Mock>): boolean {
  return a === b || chavesDe(a, b).every((campo) => mesmoCampo(a, b, campo))
}

/**
 * Se o Salvar não mudaria nada: o que ele mandaria (`paraEnvioDoMock`) tem o
 * conteúdo do que está salvo. A conta é pelo envio, e não pelo rascunho
 * inteiro: o código que sobrou num mock que voltou a ser de resposta fixa não
 * vai no Salvar, e não suja a aba. Fora a identidade, vale o envio inteiro —
 * um campo novo do modelo suja a aba sem ninguém precisar listá-lo.
 */
function mesmoEnvio(draft: Mock, saved: Mock): boolean {
  const doRascunho = paraEnvioDoMock(draft, saved)
  const doSalvo = paraEnvioDoMock(saved, saved)
  return chavesDe(doRascunho, doSalvo)
    .filter((campo) => !FORA_DA_COMPARACAO_DO_MOCK.has(campo))
    .every((campo) => mesmoCampo(doRascunho, doSalvo, campo))
}

/** Se o mock em edição difere da versão salva; um mock nunca salvo é sempre alterado. */
export function mockAlterado(tab: Pick<MockTab, 'draft' | 'saved'>): boolean {
  if (!tab.saved) return true
  return !mesmoEnvio(tab.draft, tab.saved)
}

/** Se a aba tem alteração não salva, de qualquer tipo: o ponto da barra de abas. */
export function abaAlterada(aba: AbaAberta): boolean {
  if (ehAbaDeServico(aba)) return servicoAlterado(aba.draft, aba.saved)
  return ehAbaDeMock(aba) ? mockAlterado(aba) : isDirty(aba)
}

const SUFIXO_DE_NASCENCA = /^[2-9]\d*$|^[1-9]\d+$/

/**
 * Se `nome` é um dos nomes com que um mock novo nasce (`Novo mock`,
 * `Novo mock 2`, …), em qualquer idioma: a pessoa pode ter trocado de idioma
 * com a aba aberta, e o nome de nascença não é escrita dela.
 */
function nomeDeNascenca(nome: string): boolean {
  for (const { valor } of IDIOMAS) {
    const base = textosDe(valor).nucleo.nomesPadrao.novoMock
    if (nome === base) return true
    if (nome.startsWith(`${base} `) && SUFIXO_DE_NASCENCA.test(nome.slice(base.length + 1))) {
      return true
    }
  }
  return false
}

/**
 * Se a pessoa escreveu algo num mock novo: um nome que não o de nascença, um
 * caminho além da raiz, um corpo, um header, ou um código que não o
 * código inicial (também o que sobrou de quando o mock era com código).
 * Escolher — método, status, tipo, ligar — não é escrita: fechar a aba não
 * perde nada que custe refazer.
 */
function mockNovoEscrito(draft: Mock): boolean {
  const nome = draft.name.trim()
  const codigo = (draft.code ?? '').trim()
  return (
    (nome !== '' && !nomeDeNascenca(nome)) ||
    !['', '/'].includes(draft.path.trim()) ||
    (draft.body ?? '').trim() !== '' ||
    draft.headers.some((h) => h.key.trim() !== '' || h.value.trim() !== '') ||
    (codigo !== '' && codigo !== MANIPULADOR_INICIAL.trim())
  )
}

/**
 * Se fechar a aba perde trabalho.
 *
 * Não é o mesmo que estar suja: uma aba recém-aberta nunca foi salva e por isso
 * conta como alterada, mas fechá-la não custa nada enquanto ninguém escreveu
 * uma URL nela — ou, num mock novo, nada além do que ele trouxe ao nascer. É
 * essa diferença que decide se fechar tudo pergunta antes.
 */
export function temTrabalhoNaoSalvo(aba: AbaAberta): boolean {
  // Um serviço novo nos cartões das predefinições não tem nada escrito:
  // escolher um cartão já salva. Fora deles (imagem pronta, Dockerfile
  // próprio), o que a aba tem é escolha e escrita da pessoa.
  if (ehAbaDeServico(aba)) return aba.saved ? servicoAlterado(aba.draft, aba.saved) : !aba.escolhendo
  if (ehAbaDeMock(aba)) return aba.saved ? mockAlterado(aba) : mockNovoEscrito(aba.draft)
  if (!isDirty(aba)) return false
  return aba.saved !== null || aba.draft.url.trim() !== ''
}

// --- salvar ---

/** Por que o Salvar recusa o rascunho de um mock antes de mandar. */
export type RecusaDoSalvar = 'nome' | 'nomeRepetido' | 'caminho' | 'codigo'

/**
 * O que impede o Salvar de mandar o rascunho do mock, ou null. As recusas
 * valem tanto para o botão Salvar quanto para o atalho de teclado: sem nome ou
 * com nome repetido na coleção o mock não poderia ser selecionado por
 * `X-Resqui-Mock`; sem caminho o servidor aceitaria a raiz; um código acima do
 * teto ele recusaria. O código que sobrou num mock que voltou a ser de
 * resposta fixa não conta: não vai no Salvar.
 */
export function recusaDoSalvar(
  draft: Mock,
  existentes: readonly Pick<Mock, 'id' | 'name'>[] = [],
): RecusaDoSalvar | null {
  const nome = draft.name.trim()
  if (!nome) return 'nome'
  if (existentes.some((m) => m.id !== draft.id && m.name.trim() === nome)) return 'nomeRepetido'
  if (!draft.path.trim()) return 'caminho'
  if (mockComCodigo(draft) && bytesDoTexto(draft.code ?? '') > MAX_BYTES_DO_CODIGO) return 'codigo'
  return null
}

/**
 * A aba depois de o Salvar gravar `salvo` (completo) a partir do rascunho
 * `enviado`. O rascunho vira o que o servidor gravou, já saneado; se a pessoa
 * continuou digitando enquanto o pedido ia (o rascunho não é mais o
 * enviado), o que ela escreveu fica — com a identidade, a posição e as datas
 * do gravado —, e a aba continua alterada. Num mock novo o id passa a ser
 * `mock:<id>`.
 */
export function abaDepoisDeSalvar(tab: MockTab, enviado: Mock, salvo: Mock): MockTab {
  return {
    ...tab,
    id: idDaAbaDeMock(salvo.id),
    draft: tab.draft === enviado ? salvo : comIdentidadeDe(tab.draft, salvo),
    saved: salvo,
  }
}

// --- a bancada ---

/** Uma aba de requisição como vai para a bancada: sempre com o rascunho. */
export type AbaDeRequisicaoGuardada = OpenTab & { draft: RequestModel }

/**
 * O que das abas vai para a bancada guardada no servidor, na ordem da barra.
 * A resposta, o teste do mock e a cópia salva ficam de fora: a resposta é
 * grande demais para guardar, o teste é de uma sessão, e a cópia salva é
 * relida do servidor ao restaurar.
 *
 * A cópia salva não vai, mas o fato de o rascunho diferir dela vai (`dirty`):
 * ao reabrir, a requisição de uma coleção sincronizada pode ter mudado no
 * arquivo, e só essa marca diz se a diferença entre o rascunho guardado e a
 * versão nova é edição da pessoa (fica) ou só a versão antiga do arquivo
 * (acompanha). Vai só quando é verdade, e nunca num rascunho nunca salvo, que
 * não tem versão com que diferir. Junto vão os campos que diferem (`changed`):
 * ao reabrir, só eles ficam como a pessoa os deixou, e o resto acompanha o
 * arquivo (`rascunhoRestaurado`).
 *
 * Numa aba de mock vão o tipo, o rascunho do mock e a mesma marca: o mock pode
 * ter mudado por fora, e sem ela a aba reabre com a versão do servidor
 * (`restaurarAbaDeMock`). O rascunho vai na forma que o servidor aceita
 * (`mockParaBancada`).
 */
export function paraBancada(
  abas: readonly Tab[],
  activeTabId: string | null,
): Workspace & { tabs: AbaDeRequisicaoGuardada[] }
export function paraBancada(abas: readonly AbaAberta[], activeTabId: string | null): Workspace
export function paraBancada(abas: readonly AbaAberta[], activeTabId: string | null): Workspace {
  return {
    tabs: abas.map((t): OpenTab => {
      if (ehAbaDeServico(t)) return servicoParaBancada(t)
      if (ehAbaDeMock(t)) {
        const alterada = t.saved !== null && mockAlterado(t)
        const aba: OpenTab = { id: t.id, kind: 'mock', mock: mockParaBancada(t.draft, t.saved !== null && !alterada) }
        return alterada ? { ...aba, dirty: true } : aba
      }
      const aba = { id: t.id, draft: rascunhoParaBancada(t), section: t.section }
      if (!t.saved || !isDirty(t)) return aba
      return { ...aba, dirty: true, changed: camposAlterados(t.draft, t.saved) }
    }),
    activeTabId: activeTabId ?? '',
  }
}

/**
 * O rascunho como vai para a bancada. Numa requisição salva os exemplos ficam
 * de fora: só as rotas de exemplos os mudam, sempre no servidor, e a aba os
 * recebe de volta (`aplicarRequisicaoDoServidor`) — o rascunho nunca tem
 * exemplos que o servidor não tenha. Mandá-los seria regravar até 50 MB a cada
 * 400 ms de digitação, e passar do teto do corpo de um PUT, que faria a
 * bancada inteira deixar de ser gravada. Ao restaurar, vêm da cópia salva
 * (`comExemplosDoServidor`).
 */
function rascunhoParaBancada(tab: Pick<Tab, 'id' | 'draft'>): RequestModel {
  if (ehRascunho(tab.id) || !tab.draft.examples?.length) return tab.draft
  return { ...tab.draft, examples: [] }
}

/**
 * O maior inteiro que vai num campo inteiro do mock na bancada: cabe no `int`
 * do servidor em qualquer plataforma, e o JSON dele nunca é escrito em notação
 * científica.
 */
const INTEIRO_MAXIMO = 2 ** 31 - 1

/** O número como inteiro que o servidor lê: sem fração, dentro da faixa; o que não é número vira zero. */
function inteiroParaOServidor(n: number): number {
  return Number.isFinite(n) ? Math.trunc(Math.max(-INTEIRO_MAXIMO, Math.min(INTEIRO_MAXIMO, n))) : 0
}

/**
 * O rascunho do mock como vai para a bancada.
 *
 * O servidor lê status, atraso e posição como inteiros, e recusa o corpo
 * inteiro do PUT quando um deles não é — um atraso de 1,5 digitado no campo
 * numérico, um status de 1e21. A recusa não deixaria de gravar só esta aba:
 * a bancada de todas deixaria de ser gravada, em silêncio, enquanto o
 * rascunho ficasse assim. Vão inteiros; a tela continua com o que a pessoa
 * digitou, e o Salvar, que manda o rascunho como está, é quem diz o que
 * não vale.
 *
 * `semEdicao` é a aba de um mock salvo cujo rascunho não difere da cópia
 * salva: ela reabre com a versão do servidor (`restaurarAbaDeMock`), e o
 * corpo e o código guardados não serviriam para nada — só pesariam em cada
 * gravação, que acontece a cada pausa na digitação de qualquer aba, e
 * poderiam levar a bancada além do teto do PUT. Vão vazios, como os exemplos
 * de uma requisição salva (`rascunhoParaBancada`).
 */
function mockParaBancada(draft: Mock, semEdicao: boolean): Mock {
  const rascunho: Mock = {
    ...draft,
    status: inteiroParaOServidor(draft.status),
    delayMs: inteiroParaOServidor(draft.delayMs ?? 0),
    position: inteiroParaOServidor(draft.position),
  }
  return semEdicao ? { ...rascunho, body: '', code: '' } : rascunho
}

/**
 * O rascunho restaurado da bancada com os exemplos da cópia salva, que a
 * bancada não guarda (ver `paraBancada`). Sem cópia salva — uma aba de
 * rascunho —, fica como veio.
 */
export function comExemplosDoServidor(draft: RequestModel, saved: RequestModel | null): RequestModel {
  if (!saved) return draft
  return { ...draft, examples: saved.examples ?? [] }
}

/** O rascunho com a identidade, a posição e as datas de `saved`, que não são da pessoa. */
function comIdentidadeDe(draft: Mock, saved: Mock): Mock {
  const identidade: Partial<Mock> = {}
  for (const campo of IDENTIDADE_DO_MOCK) Object.assign(identidade, { [campo]: saved[campo] })
  return { ...draft, ...identidade }
}

/**
 * O rascunho de um mock que deixou de existir, solto dele: o que a pessoa
 * escreveu, na mesma coleção, sem a identidade do que sumiu — salvar cria
 * outro mock.
 */
function mockSolto(draft: Mock): Mock {
  return { ...draft, id: '', position: 0, createdAt: '', updatedAt: '' }
}

/**
 * Reconstrói uma aba de mock guardada na bancada.
 * `noServidor` é o mock como o servidor o tem agora, relido ao restaurar, ou
 * null quando ele não existe mais (404); num mock nunca salvo não é lido, e
 * vale null. `idDeNovo` dá o id de mock novo para a aba que perde o mock.
 *
 *   - mock nunca salvo: volta como estava (sem coleção, não teria onde ser
 *     salvo, e não volta);
 *   - sem `dirty`: a aba mostra a versão do servidor — o mock pode ter mudado
 *     por fora, e o rascunho guardado era só a versão de antes;
 *   - com `dirty`: fica o rascunho guardado, com a identidade, a posição e as
 *     datas do servidor; a cópia salva é a do servidor;
 *   - o mock não existe mais: a aba sem edição some (null); a com edição
 *     volta como mock novo, não salvo, com o que a pessoa tinha escrito.
 *
 * O que não é aba de mock bem formada — sem o mock, com id que não é de mock
 * — não volta (null). Quem chama decide o que fazer com uma leitura que falhou
 * por outro motivo: aqui não se sabe nada dela.
 */
export function restaurarAbaDeMock(guardada: OpenTab, noServidor: Mock | null, idDeNovo: () => string): MockTab | null {
  if (guardada.kind !== 'mock' || !guardada.mock) return null
  const guardado = mockCompleto(guardada.mock)
  const nova = (id: string, draft: Mock, saved: Mock | null): MockTab => ({
    kind: 'mock',
    id,
    draft,
    saved,
    teste: testeVazio(),
  })
  if (ehMockNovo(guardada.id)) return guardado.collectionId ? nova(guardada.id, guardado, null) : null
  if (!mockIdDaAba(guardada.id)) return null
  if (noServidor === null) return guardada.dirty ? nova(idDeNovo(), mockSolto(guardado), null) : null
  const saved = mockCompleto(noServidor)
  if (!guardada.dirty) return nova(guardada.id, saved, saved)
  return nova(guardada.id, comIdentidadeDe(guardado, saved), saved)
}

// --- a aba de serviço ---

/** A aba de um serviço salvo, recém-aberta: rascunho e cópia salva são ele, com o arquivo principal aberto. */
export function abaDoServico(servico: MockService): ServiceTab {
  const completo = servicoCompleto(servico)
  return {
    kind: 'service',
    id: idDaAbaDeServico(completo.id),
    draft: completo,
    saved: completo,
    arquivo: arquivoInicial(completo),
    painel: 'config',
    escolhendo: false,
  }
}

/**
 * A aba de serviço novo depois de o chat com a IA criar o serviço: vira a
 * aba dele, já no painel IA, onde a conversa que o criou continua.
 */
export function abaDoServicoCriadoPelaIA(servico: MockService): ServiceTab {
  return { ...abaDoServico(servico), painel: 'ia' }
}

/** A aba de um serviço novo, nunca salvo, na coleção dada: começa nos cartões das predefinições. */
export function abaDeServicoNovo(id: string, collectionId: string): ServiceTab {
  return {
    kind: 'service',
    id,
    draft: servicoVazio(collectionId),
    saved: null,
    arquivo: null,
    painel: 'config',
    escolhendo: true,
  }
}

/**
 * A aba com o rascunho alterado por `campos` — ou pelo que a função calcular
 * a partir do rascunho atual. Sem mudança, a mesma aba.
 */
export function servicoEditado(
  tab: ServiceTab,
  campos: Partial<MockService> | ((draft: MockService) => Partial<MockService>),
): ServiceTab {
  const patch = typeof campos === 'function' ? campos(tab.draft) : campos
  const mudou = (Object.keys(patch) as (keyof MockService)[]).some((c) => !Object.is(patch[c], tab.draft[c]))
  if (!mudou) return tab
  return { ...tab, draft: { ...tab.draft, ...patch } }
}

/** O que identifica o serviço e o lugar dele: quem edita não mexe nisso, e a versão do servidor vale. */
const IDENTIDADE_DO_SERVICO = ['id', 'collectionId', 'position', 'createdAt', 'updatedAt', 'approved', 'enabled'] as const

/** O rascunho com a identidade, a aprovação, o "ligado" e as datas de `salvo`. */
function servicoComIdentidadeDe(draft: MockService, salvo: MockService): MockService {
  const identidade: Partial<MockService> = {}
  for (const campo of IDENTIDADE_DO_SERVICO) Object.assign(identidade, { [campo]: salvo[campo] })
  return { ...draft, ...identidade }
}

/**
 * A aba depois de o Salvar gravar `salvo` a partir do rascunho `enviado`.
 * Como no mock: se a pessoa continuou digitando enquanto o pedido ia, o que
 * ela escreveu fica, com a identidade do gravado, e a aba segue alterada. Num
 * serviço novo o id passa a ser `servico:<id>` e os cartões saem.
 */
export function abaDepoisDeSalvarServico(tab: ServiceTab, enviado: MockService, salvo: MockService): ServiceTab {
  const completo = servicoCompleto(salvo)
  const draft = tab.draft === enviado ? completo : servicoComIdentidadeDe(tab.draft, completo)
  const arquivo = tab.arquivo && draft.files?.some((f) => f.path === tab.arquivo) ? tab.arquivo : arquivoInicial(draft)
  return { ...tab, id: idDaAbaDeServico(completo.id), draft, saved: completo, arquivo, escolhendo: false }
}

/**
 * A aba com o "ligado" e a aprovação que o servidor passou a ter — depois de
 * Iniciar, Parar ou Aprovar, que não passam pelo Salvar. Vale no rascunho e
 * na cópia salva: não é edição da pessoa.
 */
export function abaComServicoLigado(tab: ServiceTab, enabled: boolean, approved?: boolean): ServiceTab {
  const campos: Partial<MockService> = approved === undefined ? { enabled } : { enabled, approved }
  return {
    ...tab,
    draft: { ...tab.draft, ...campos },
    saved: tab.saved ? { ...tab.saved, ...campos } : null,
  }
}

/**
 * O teto do rascunho de serviço que vai para a bancada. O PUT da bancada tem o
 * teto geral do corpo (5 MiB) e leva todas as abas: um rascunho de 8 MiB de
 * arquivos faria a bancada inteira deixar de ser gravada. Acima disto, a aba
 * vai sem o rascunho — reabre com a versão do servidor, perdendo a edição não
 * salva desse serviço, mas não a posição das outras abas.
 */
export const TETO_DO_RASCUNHO_DE_SERVICO = 1 << 20

/**
 * A aba de serviço como vai para a bancada. Sem edição, só o id do serviço:
 * reabre com a versão do servidor. Com edição (ou num serviço nunca salvo),
 * o rascunho — e nele, os arquivos que não mudaram vão sem o conteúdo, com o
 * tamanho (`size`) marcando o que foi tirado: ao reabrir, o conteúdo volta da
 * versão do servidor (`restaurarAbaDeServico`). É o que deixa um serviço de
 * muitos arquivos com um só mexido custar o arquivo mexido, e não o serviço
 * inteiro, a cada gravação da bancada.
 */
export function servicoParaBancada(tab: ServiceTab): OpenTab {
  const serviceId = servicoIdDaAba(tab.id)
  const base: OpenTab = serviceId ? { id: tab.id, kind: 'service', serviceId } : { id: tab.id, kind: 'service' }
  const alterado = tab.saved !== null && servicoAlterado(tab.draft, tab.saved)
  if (tab.saved && !alterado) return base
  const doSalvo = new Map((tab.saved?.files ?? []).map((f) => [f.path, f]))
  const files = (tab.draft.files ?? []).map((f) => {
    const salvo = doSalvo.get(f.path)
    if (!salvo || salvo.content !== f.content) return { path: f.path, content: f.content, ...(f.executable ? { executable: true } : {}) }
    return { path: f.path, content: '', size: Math.max(1, f.content.length), ...(f.executable ? { executable: true } : {}) }
  })
  const service: MockService = { ...tab.draft, files }
  if (JSON.stringify(service).length > TETO_DO_RASCUNHO_DE_SERVICO) {
    // Grande demais para a bancada: um salvo reabre com a versão do servidor;
    // um nunca salvo não tem o que reabrir.
    return base
  }
  return alterado ? { ...base, service, dirty: true } : { ...base, service }
}

/**
 * Reconstrói uma aba de serviço guardada na bancada. `noServidor` é o serviço
 * como o servidor o tem agora (relido ao restaurar), ou null quando ele não
 * existe mais (404); num serviço nunca salvo vale null. A regra é a da aba de
 * mock (`restaurarAbaDeMock`):
 *
 *   - serviço nunca salvo: volta com o rascunho guardado (sem ele, nada);
 *   - sem `dirty`: a versão do servidor;
 *   - com `dirty`: o rascunho guardado, com a identidade do servidor, e os
 *     arquivos que foram sem conteúdo (`size`) recebem o do servidor;
 *   - o serviço não existe mais: a aba sem edição some; a com edição vira
 *     serviço novo, com o que a pessoa tinha escrito (os arquivos que foram
 *     sem conteúdo voltam vazios — o conteúdo deles era o do serviço que sumiu).
 */
export function restaurarAbaDeServico(
  guardada: OpenTab,
  noServidor: MockService | null,
  idDeNovo: () => string,
): ServiceTab | null {
  if (guardada.kind !== 'service') return null
  const doServidor = new Map((noServidor?.files ?? []).map((f) => [f.path, f.content]))
  const rascunho = guardada.service
    ? servicoCompleto({
        ...guardada.service,
        files: (guardada.service.files ?? []).map((f) => {
          const tirado = f.size !== undefined && f.content === ''
          return {
            path: f.path,
            content: tirado ? (doServidor.get(f.path) ?? '') : f.content,
            ...(f.executable ? { executable: true } : {}),
          }
        }),
      })
    : null
  if (ehServicoNovo(guardada.id)) {
    if (!rascunho?.collectionId) return null
    const escolhendo = !rascunho.image && (rascunho.files ?? []).length === 0 && !rascunho.preset
    return { ...abaDeServicoNovo(guardada.id, rascunho.collectionId), draft: rascunho, arquivo: arquivoInicial(rascunho), escolhendo }
  }
  if (!servicoIdDaAba(guardada.id)) return null
  if (noServidor === null) {
    if (!guardada.dirty || !rascunho) return null
    const solto = { ...rascunho, id: '', position: 0, createdAt: '', updatedAt: '', approved: true }
    return { ...abaDeServicoNovo(idDeNovo(), solto.collectionId), draft: solto, arquivo: arquivoInicial(solto), escolhendo: false }
  }
  const aba = abaDoServico(noServidor)
  if (!guardada.dirty || !rascunho) return aba
  const draft = servicoComIdentidadeDe(rascunho, aba.saved ?? aba.draft)
  return { ...aba, draft, arquivo: arquivoInicial(draft) }
}

/**
 * A aba de um serviço que deixou de existir no servidor (apagado em outra
 * janela, na extensão do VS Code, junto com a coleção): sem edição, null — a
 * aba fecha —; com edição, a mesma aba virando serviço novo, não salvo, com o
 * que a pessoa tinha escrito (a regra de `restaurarAbaDeServico` para o 404).
 * É o irmão de `reconciliarAbasDeMock` para a remoção.
 */
export function abaSemServico(aba: ServiceTab, idNovo: string): ServiceTab | null {
  if (!aba.saved || !servicoAlterado(aba.draft, aba.saved)) return null
  const solto = { ...aba.draft, id: '', position: 0, createdAt: '', updatedAt: '', approved: true }
  return {
    ...abaDeServicoNovo(idNovo, solto.collectionId),
    draft: solto,
    arquivo: aba.arquivo && (solto.files ?? []).some((f) => f.path === aba.arquivo) ? aba.arquivo : arquivoInicial(solto),
    // O chat com a IA é de um serviço salvo: o que virou novo volta à Configuração.
    painel: aba.painel === 'ia' ? 'config' : aba.painel,
    escolhendo: false,
  }
}

// --- a conciliação com o servidor ---

/**
 * As partes de um instante RFC 3339 para comparar: os milissegundos (que o
 * `Date` lê) e o resto da fração, até o nanossegundo que o servidor grava.
 * Nulo quando o texto não é um instante.
 */
function partesDoInstante(texto: string): { ms: number; resto: string } | null {
  const m = /^(.*T\d{2}:\d{2}:\d{2})(?:\.(\d+))?(.*)$/.exec(texto)
  if (!m) return null
  const fracao = (m[2] ?? '').padEnd(9, '0')
  const ms = Date.parse(`${m[1]}.${fracao.slice(0, 3)}${m[3]}`)
  return Number.isFinite(ms) ? { ms, resto: fracao.slice(3, 9) } : null
}

/** Se `a` é um instante anterior a `b`; falso quando um dos dois não se lê. */
function anterior(a: string, b: string): boolean {
  const pa = partesDoInstante(a)
  const pb = partesDoInstante(b)
  if (!pa || !pb) return false
  return pa.ms !== pb.ms ? pa.ms < pb.ms : pa.resto < pb.resto
}

/**
 * O rascunho depois de o servidor trazer a versão `novo` de um mock cuja
 * cópia salva era `salvoAntes`: campo a campo, o que a pessoa mexeu (difere
 * de `salvoAntes`) fica como ela deixou; o resto — e sempre a identidade, a
 * posição e as datas — acompanha o servidor. Se o resultado é a versão nova
 * (o servidor alcançou o que a pessoa tinha posto), devolve a própria `novo`.
 */
export function mesclarMock(novo: Mock, draft: Mock, salvoAntes: Mock): Mock {
  const mescla: Record<string, unknown> = { ...novo }
  for (const campo of chavesDe(novo, draft, salvoAntes)) {
    if (FORA_DA_COMPARACAO_DO_MOCK.has(campo)) continue
    if (!mesmoCampo(draft, salvoAntes, campo)) mescla[campo] = (draft as unknown as Record<string, unknown>)[campo]
  }
  return mesmoMock(mescla, novo) ? novo : (mescla as unknown as Mock)
}

/** O resultado de conciliar as abas de mock com o que o servidor tem. */
export interface AbasDeMockReconciliadas {
  /** As abas que ficam, na ordem em que estavam — as soltas no lugar delas. */
  abas: AbaAberta[]
  /** As que fecham porque o mock não existe mais e elas não tinham edição. */
  fechadas: MockTab[]
  /**
   * As que viraram mock novo, não salvo, porque o mock não existe mais e elas
   * tinham edição: a aba como era e o id novo, para o aviso e para a aba da
   * frente acompanhar a troca de id.
   */
  soltas: { antes: MockTab; id: string }[]
}

/**
 * Concilia as abas de mock com a versão que o servidor tem de cada mock
 * (`novos`: id do mock → a versão, ou null quando ele não existe mais).
 * Quem chama monta o mapa quando a lista de mocks da coleção ativa é relida.
 *
 *   - mock que mudou: a cópia salva passa a ser a nova, e do rascunho
 *     acompanha o que a pessoa não mexeu (`mesclarMock`);
 *   - a mesma versão, ou uma mais velha que a cópia salva (uma lista lida
 *     antes do último Salvar e que chegou depois): a mesma aba;
 *   - mock que não existe mais: a aba sem edição fecha; a com edição vira mock
 *     novo, não salvo, com o id que `idDeNovo` der para o id antigo dela.
 *
 * Aba de requisição, de mock nunca salvo, ou de mock sem entrada no mapa (de
 * outra coleção, ou cuja leitura falhou sem dizer que ele sumiu): intacta, na
 * mesma referência. Quem reconcilia a mesma lista duas vezes (uma para os
 * avisos, outra dentro de `setAbas`) passa um `idDeNovo` que devolve o mesmo
 * id para a mesma aba.
 */
export function reconciliarAbasDeMock(
  abas: readonly AbaAberta[],
  novos: ReadonlyMap<string, Mock | null>,
  idDeNovo: (antigo: string) => string,
): AbasDeMockReconciliadas {
  const ficam: AbaAberta[] = []
  const fechadas: MockTab[] = []
  const soltas: AbasDeMockReconciliadas['soltas'] = []
  for (const aba of abas) {
    const mockId = ehAbaDeMock(aba) && aba.saved ? mockIdDaAba(aba.id) : null
    if (!ehAbaDeMock(aba) || !aba.saved || !mockId || !novos.has(mockId)) {
      ficam.push(aba)
      continue
    }
    const novo = novos.get(mockId) ?? null
    if (novo === null) {
      if (!mockAlterado(aba)) {
        fechadas.push(aba)
        continue
      }
      const id = idDeNovo(aba.id)
      ficam.push({ ...aba, id, draft: mockSolto(aba.draft), saved: null })
      soltas.push({ antes: aba, id })
      continue
    }
    const completo = mockCompleto(novo)
    if (mesmoMock(completo, aba.saved) || anterior(completo.updatedAt, aba.saved.updatedAt)) {
      ficam.push(aba)
      continue
    }
    const draft = mesclarMock(completo, aba.draft, aba.saved)
    ficam.push({ ...aba, saved: completo, draft, teste: testeParaOCodigo(aba, draft) })
  }
  return { abas: ficam, fechadas, soltas }
}

// --- depois da geração com IA ---

/**
 * A aba com a versão gravada do mock, descartando o rascunho: a geração com
 * IA reescreveu o mock (foi um clique em "Atualizar" ou "Criar": vale o que
 * foi gerado). Num mock novo, o id passa a ser o do mock gravado.
 */
export function abaComMockGravado(tab: MockTab, mock: Mock): MockTab {
  const completo = mockCompleto(mock)
  return {
    ...tab,
    id: idDaAbaDeMock(completo.id),
    draft: completo,
    saved: completo,
    teste: testeParaOCodigo(tab, completo),
  }
}

/**
 * As abas depois de a aba `tabId` receber a versão gravada de `mock`
 * (`abaComMockGravado`), no mesmo lugar da barra. Se outra aba já mostra esse
 * mock — o criado pela geração foi aberto pela lista enquanto ela corria —, a
 * de `tabId` sai e a outra é que recebe a versão gravada: duas abas do mesmo
 * mock não convivem. Sem a aba de mock `tabId`, a mesma lista.
 */
export function trocarPelaVersaoGravada(abas: AbaAberta[], tabId: string, mock: Mock): AbaAberta[] {
  const alvo = abas.find((a) => a.id === tabId)
  if (!alvo || !ehAbaDeMock(alvo)) return abas
  const id = idDaAbaDeMock(mock.id)
  const outra = id !== tabId && abas.some((a) => a.id === id)
  return abas.flatMap((a) => {
    if (a === alvo) return outra ? [] : [abaComMockGravado(alvo, mock)]
    if (outra && a.id === id && ehAbaDeMock(a)) return [abaComMockGravado(a, mock)]
    return [a]
  })
}

/** Um mock que a geração com IA criou, com a rota dele. */
export interface MockCriado {
  id: string
  method: string
  path: string
}

/**
 * O id do mock que a geração criou para a rota do rascunho — o mesmo método e
 * a mesma rota (`mesmaRota`: variável casa com variável, seja qual for a
 * grafia) —, ou null. É o que faz a aba de um mock novo dar lugar à do mock
 * criado.
 */
export function mockCriadoNaRota(draft: Pick<Mock, 'method' | 'path'>, criados: readonly MockCriado[]): string | null {
  const metodo = draft.method.toUpperCase()
  return criados.find((c) => c.method.toUpperCase() === metodo && mesmaRota(c.path, draft.path))?.id ?? null
}

// --- fechar ---

/**
 * A aba da frente depois de fechar abas: a mesma, se ficou; senão a primeira
 * que ficou à direita dela, ou a última que ficou à esquerda — a vizinha, como
 * num navegador. Sem a ativa em `antes`, a primeira que ficou.
 */
export function ativaDepoisDeFechar(
  antes: readonly Pick<AbaAberta, 'id'>[],
  depois: readonly Pick<AbaAberta, 'id'>[],
  ativa: string | null,
): string | null {
  if (ativa === null) return null
  const ficam = new Set(depois.map((a) => a.id))
  if (ficam.has(ativa)) return ativa
  const i = antes.findIndex((a) => a.id === ativa)
  if (i === -1) return depois[0]?.id ?? null
  const direita = antes.slice(i + 1).find((a) => ficam.has(a.id))
  const esquerda = antes.slice(0, i).findLast((a) => ficam.has(a.id))
  return (direita ?? esquerda)?.id ?? null
}
