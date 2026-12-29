/**
 * A geração com IA no destino "Serviço em contêiner", como conta pura, sem
 * React: a escolha inicial (as requisições do diálogo num serviço novo, as da
 * última geração numa revisão), o serviço que
 * "Criar serviço" monta a partir da predefinição, os arquivos que "Atualizar
 * serviço" grava, a marca de cada arquivo no rascunho e o texto do console que
 * vai no pedido de correção.
 *
 * O modelo só escreve arquivos. Imagem, comando, porta, memória e rede vêm da
 * predefinição, pelo mesmo `servicoDaPredefinicao` do primeiro uso: assim o
 * que a IA devolve não tem como mexer no que o servidor confere do serviço,
 * fora os arquivos — e o que der errado neles aparece no console, de verdade.
 */

// Extensões escritas porque este módulo também é carregado direto pelo Node,
// nos testes, e lá elas são obrigatórias num import de valor.
import { escolhaInicial, type AlvoInicial, type EscolhaDaGeracao } from './geracao.ts'
import {
  MAX_ALVOS_DA_GERACAO,
  MAX_BYTES_DO_CONSOLE_DA_GERACAO,
  MAX_LINHAS_DO_CONSOLE_DA_GERACAO,
  type GeneratedService,
  type GeneratedServiceFile,
} from './ia-types.ts'
import { nomeLivre, prefixoLivre, servicoDaPredefinicao, type OcupadosNaColecao } from './servicos.ts'
import type { MockService, ServiceFile, ServiceLogLine, ServicePreset } from './servicos-types.ts'

// --- a escolha ---

/**
 * A escolha de quem abre (ou troca para) o destino serviço, com as
 * requisições a marcar (`marcar`, até o teto): a pessoa escolhe o que o
 * servidor implementa — marcar todas é um clique, no "Selecionar todos". As
 * que ficam de fora entram só pelo índice de rotas do contexto. Numa revisão
 * aberta para corrigir (`erro`), a opção do console já vem ligada.
 */
export function escolhaDoServico(
  marcar: readonly string[],
  servico: NonNullable<AlvoInicial['servico']> = {},
  opcoes: Partial<Pick<EscolhaDaGeracao, 'includeExampleBodies' | 'includeRequestBodies' | 'includeLastResponses'>> = {},
): EscolhaDaGeracao {
  return escolhaInicial({
    ...opcoes,
    destino: 'servico',
    requestIds: marcar.slice(0, MAX_ALVOS_DA_GERACAO),
    serviceId: servico.serviceId ?? '',
    preset: servico.preset ?? '',
    incluirConsole: !!servico.erro,
  })
}

/**
 * As requisições que o destino serviço traz marcadas ao abrir (ou ao voltar
 * a ele): num serviço novo, as do diálogo — a requisição de onde a pessoa
 * veio, quando veio de uma; numa revisão, nenhuma ainda: as da última geração
 * gravada no serviço só se conhecem quando a lista de serviços chega
 * (`alvosGravados`).
 */
export function marcadasAoAbrirOServico(inicial: Pick<AlvoInicial, 'requestIds' | 'servico'>): string[] {
  return inicial.servico?.serviceId ? [] : [...(inicial.requestIds ?? [])]
}

/**
 * Os alvos gravados no serviço (`aiTargets`) que ainda existem na coleção,
 * na ordem da árvore, até o teto. A requisição apagada depois da geração
 * simplesmente não volta marcada.
 */
export function alvosGravados(aiTargets: readonly string[] | undefined, requisicoes: readonly string[]): string[] {
  const gravados = new Set(aiTargets ?? [])
  return requisicoes.filter((id) => gravados.has(id)).slice(0, MAX_ALVOS_DA_GERACAO)
}

/**
 * Se o teto de serviços da coleção fecha o destino serviço. Só fecha para um
 * serviço NOVO: rever um que já existe não cria nada — o serviço da escolha
 * (`revisto`) ou, quando a pessoa trocou para o destino mocks (onde a escolha
 * não guarda serviço), o que o diálogo abriu para rever (`inicial`), que a
 * volta ao destino serviço retoma.
 */
export function tetoFechaODestinoServico(
  revisto: string,
  inicial: string | undefined,
  servicosNaColecao: number,
  teto: number,
): boolean {
  return !revisto && !inicial && servicosNaColecao >= teto
}

/** Se o estado do serviço pede a correção: a opção do console vem ligada e aparece "Corrigir com IA". */
export function estadoPedeCorrecao(state: string | null | undefined): boolean {
  return state === 'failed' || state === 'exited'
}

// --- o serviço montado ---

/**
 * O serviço que "Criar serviço" grava: o da predefinição (imagem, comando,
 * porta, memória, prazo), com um nome livre a partir do que o modelo sugeriu,
 * o prefixo livre para esse nome — `/` se ninguém o usa, senão `/<nome>`,
 * tirado antes de encaminhar — e os arquivos gerados no lugar do exemplo.
 */
export function servicoGerado(
  preset: ServicePreset,
  collectionId: string,
  ocupados: OcupadosNaColecao,
  gerado: Pick<GeneratedService, 'name' | 'files'>,
): MockService {
  const base = servicoDaPredefinicao(preset, collectionId, ocupados)
  const name = nomeLivre(gerado.name.trim() || preset.id, ocupados.nomes)
  const pathPrefix = prefixoLivre(name, ocupados.prefixos)
  return {
    ...base,
    name,
    pathPrefix,
    // O servidor gerado responde as rotas da coleção como elas são: num
    // prefixo que não é a raiz, o Resqui tira o prefixo antes de encaminhar.
    stripPrefix: pathPrefix !== '/' || undefined,
    files: arquivosAplicados([], gerado.files, []),
  }
}

/**
 * Os arquivos depois do rascunho: os gerados substituem os de mesmo caminho
 * (o executável fica como estava), os novos entram no fim, e os de `remover`
 * saem — menos um que o próprio rascunho escreveu, que vale mais que a
 * remoção. A ordem dos atuais se mantém: é a da lista na aba.
 */
export function arquivosAplicados(
  atuais: readonly ServiceFile[],
  gerados: readonly GeneratedServiceFile[],
  remover: readonly string[],
): ServiceFile[] {
  const escritos = new Map<string, string>()
  for (const f of gerados) escritos.set(f.path, f.content)
  const sair = new Set(remover.filter((p) => !escritos.has(p)))
  const saida: ServiceFile[] = []
  const vistos = new Set<string>()
  for (const f of atuais) {
    if (sair.has(f.path)) continue
    vistos.add(f.path)
    const conteudo = escritos.get(f.path)
    saida.push({
      path: f.path,
      content: conteudo ?? f.content,
      ...(f.executable ? { executable: true } : {}),
    })
  }
  for (const [path, content] of escritos) if (!vistos.has(path)) saida.push({ path, content })
  return saida
}

// --- as marcas do rascunho ---

/** O que o rascunho faz com um arquivo. `igual` e `removido` só existem na revisão. */
export type MarcaDoArquivo = 'novo' | 'alterado' | 'removido' | 'igual'

/** Um arquivo da lista do rascunho: o conteúdo salvo (`antes`) e o que fica (`depois`). */
export interface ArquivoDoRascunho {
  path: string
  marca: MarcaDoArquivo
  /** O conteúdo salvo; vazio num arquivo novo. */
  antes: string
  /** O conteúdo que fica; vazio num arquivo removido. */
  depois: string
}

/**
 * A lista do rascunho. Num serviço novo (`atuais` null), todos os gerados
 * são novos. Numa revisão, o serviço inteiro como fica: os atuais na ordem da
 * aba, cada um igual, alterado ou removido, e os novos no fim.
 */
export function marcasDosArquivos(
  atuais: readonly ServiceFile[] | null,
  gerado: Pick<GeneratedService, 'files' | 'remove'>,
): ArquivoDoRascunho[] {
  const escritos = new Map<string, string>()
  for (const f of gerado.files) escritos.set(f.path, f.content)
  if (!atuais) return [...escritos].map(([path, depois]) => ({ path, marca: 'novo', antes: '', depois }))
  const sair = new Set(gerado.remove.filter((p) => !escritos.has(p)))
  const saida: ArquivoDoRascunho[] = []
  const vistos = new Set<string>()
  for (const f of atuais) {
    vistos.add(f.path)
    if (sair.has(f.path)) {
      saida.push({ path: f.path, marca: 'removido', antes: f.content, depois: '' })
      continue
    }
    const novo = escritos.get(f.path)
    const marca: MarcaDoArquivo = novo === undefined || novo === f.content ? 'igual' : 'alterado'
    saida.push({ path: f.path, marca, antes: f.content, depois: novo ?? f.content })
  }
  for (const [path, depois] of escritos) if (!vistos.has(path)) saida.push({ path, marca: 'novo', antes: '', depois })
  return saida
}

/** Se o rascunho muda alguma coisa no serviço salvo. */
export function rascunhoMuda(arquivos: readonly ArquivoDoRascunho[]): boolean {
  return arquivos.some((a) => a.marca !== 'igual')
}

/**
 * O arquivo que o rascunho mostra primeiro: o primeiro que muda (alterado,
 * novo, removido), senão o primeiro da lista.
 */
export function arquivoEmDestaque(arquivos: readonly ArquivoDoRascunho[]): string | null {
  return (arquivos.find((a) => a.marca !== 'igual') ?? arquivos[0])?.path ?? null
}

// --- o console ---

const codificador = new TextEncoder()

/**
 * As últimas linhas do console como vão no pedido de correção: `[fonte]
 * texto`, da mais velha para a mais nova, no máximo `maxLinhas` e
 * `maxBytes`. Passando, fica o fim — o erro está quase sempre nas últimas
 * linhas. A linha que não cabe no teto não vai, nem em parte: cortada no
 * meio, ela poderia levar um pedaço de um valor escondido, que a ocultação do
 * servidor já não reconheceria (ele também só corta em linha inteira).
 */
export function textoDoConsole(
  linhas: readonly Pick<ServiceLogLine, 'src' | 'text'>[],
  maxLinhas = MAX_LINHAS_DO_CONSOLE_DA_GERACAO,
  maxBytes = MAX_BYTES_DO_CONSOLE_DA_GERACAO,
): string {
  const ultimas = linhas.slice(-maxLinhas).map((l) => `[${l.src}] ${l.text}`)
  // De trás para a frente, até o teto: as que não cabem são as mais velhas.
  const ficam: string[] = []
  let bytes = 0
  for (let k = ultimas.length - 1; k >= 0; k--) {
    const tamanho = codificador.encode(ultimas[k]).length + (ficam.length > 0 ? 1 : 0)
    if (bytes + tamanho > maxBytes) break
    ficam.unshift(ultimas[k])
    bytes += tamanho
  }
  return ficam.join('\n')
}
