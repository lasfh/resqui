/**
 * As contas da aba "IA" que não dependem da tela: o que vai no PUT da chave, a
 * lista de modelos a oferecer, os nomes dos provedores e o estado de cada um.
 */

import type { Textos } from '../i18n/index.ts'
import type { AICredential, AIModel, AIModelList, AIProviderStatus, AIStatus, ProvedorDaIA } from './ia-types'
import { PROVEDORES_LOCAIS, provedorDe } from './ia-types.ts'

/**
 * O rótulo de cada provedor no seletor. "OpenAI (ChatGPT)" porque é como a
 * maioria procura; que a assinatura do ChatGPT não é a API, a tela diz no que
 * falta sem chave e no custo de cada geração.
 */
// texto-fixo: nomes de produto, que não se traduzem
export const ROTULOS_DOS_PROVEDORES: Readonly<Record<ProvedorDaIA, string>> = {
  anthropic: 'Claude (Anthropic)',
  openai: 'OpenAI (ChatGPT)',
  gemini: 'Gemini (Google)',
  lmstudio: 'LM Studio',
  ollama: 'Ollama',
}

/** O nome curto, para o meio de uma frase ("Nada vai para a OpenAI sem um clique seu"). */
// texto-fixo: nomes de produto, que não se traduzem
export const NOMES_DOS_PROVEDORES: Readonly<Record<ProvedorDaIA, string>> = {
  anthropic: 'Anthropic',
  openai: 'OpenAI',
  gemini: 'Gemini',
  lmstudio: 'LM Studio',
  ollama: 'Ollama',
}

/**
 * O endereço de cada provedor local quando a pessoa não escolheu outro — o
 * mesmo do servidor. "Restaurar padrão" manda este texto,
 * e não um vazio, para o servidor conferir e gravar o que a tela mostra.
 */
export const ENDERECOS_PADRAO: Readonly<Partial<Record<ProvedorDaIA, string>>> = {
  lmstudio: 'http://127.0.0.1:1234',
  ollama: 'http://127.0.0.1:11434',
}

/** O aviso de servidor de teste do provedor: cada um tem a sua variável de ambiente. */
export function textoDoEndpointDeTeste(t: Textos, provedor: ProvedorDaIA): string {
  const variavel =
    provedor === 'openai'
      ? 'RESQUI_OPENAI_BASE_URL'
      : provedor === 'gemini'
        ? 'RESQUI_GEMINI_BASE_URL'
        : 'RESQUI_ANTHROPIC_BASE_URL'
  return t.ia.aba.endpointDeTeste(NOMES_DOS_PROVEDORES[provedor], variavel)
}

/**
 * O resultado bom de "Testar conexão". Num local, o teste confere o servidor e
 * o modelo escolhido; sem modelo escolhido, a frase diz que ele falta.
 */
export function textoDaConexaoOk(t: Textos, provedor: ProvedorDaIA, modelo: string): string {
  const l = t.ia.aba
  return provedorLocal(provedor) && !modelo ? l.conexaoOkLocalSemModelo : l.conexaoOk
}

/** Se o provedor roda nesta máquina. */
export function provedorLocal(provedor: ProvedorDaIA): boolean {
  return PROVEDORES_LOCAIS.includes(provedor)
}

/**
 * O resumo de um provedor: o que veio em `providers` ou, sem ele (servidor
 * antigo), o que dá para dizer do ativo. Um provedor que não é o ativo e não
 * veio no resumo fica sem credencial conhecida.
 */
export function resumoDoProvedor(status: AIStatus | null, provedor: ProvedorDaIA): AIProviderStatus {
  const doServidor = status?.providers?.find((p) => p.id === provedor)
  if (doServidor) return doServidor
  const local = provedorLocal(provedor)
  if (status && provedorDe(status) === provedor) {
    return {
      id: provedor,
      model: status.model,
      effort: status.effort,
      baseURL: status.baseURL,
      endpoint: status.endpoint,
      destination: status.destination,
      effortSupported: status.effortSupported,
      local,
      testEndpoint: status.testEndpoint,
      credential: status.credential,
    }
  }
  const credencial: AICredential = { source: local ? 'not-needed' : 'none' }
  return { id: provedor, model: '', effort: '', local, credential: credencial }
}

/**
 * O estado de um provedor, em uma palavra, para a linha dele no seletor. Um
 * de nuvem está configurado ou falta a chave. O local ativo diz o que a
 * consulta ao servidor achou; um local que não é o ativo não foi consultado,
 * e diz só se já tem modelo escolhido.
 */
export type EstadoDoProvedor =
  | 'configurado'
  | 'faltaChave'
  | 'consultando'
  | 'servidorEncontrado'
  | 'semModelos'
  | 'naoRespondeu'
  | 'semModeloEscolhido'

export function estadoDoProvedor(
  resumo: AIProviderStatus,
  ativo: boolean,
  modelos: AIModelList | null,
): EstadoDoProvedor {
  if (!provedorLocal(resumo.id)) return resumo.credential.source === 'none' ? 'faltaChave' : 'configurado'
  if (ativo) {
    const servidor = estadoDoServidor(modelos, resumo.id)
    if (servidor.tipo === 'consultando') return 'consultando'
    if (servidor.tipo === 'naoRespondeu') return 'naoRespondeu'
    if (servidor.tipo === 'semModelos') return 'semModelos'
    return resumo.model ? 'servidorEncontrado' : 'semModeloEscolhido'
  }
  return resumo.model ? 'configurado' : 'semModeloEscolhido'
}

/**
 * O que a consulta ao servidor local achou, pela lista de modelos: a lista
 * viva é o servidor que respondeu (com ou sem modelo); a que não é viva é o
 * servidor que não respondeu, e o `detail` diz o porquê, já no idioma. Uma
 * lista de outro provedor (de antes da troca) ainda é "consultando".
 */
export type EstadoDoServidor =
  | { tipo: 'consultando' }
  | { tipo: 'encontrado'; modelos: number }
  | { tipo: 'semModelos' }
  | { tipo: 'naoRespondeu'; motivo: string }

export function estadoDoServidor(modelos: AIModelList | null, provedor: ProvedorDaIA): EstadoDoServidor {
  if (!modelos || (modelos.provider && modelos.provider !== provedor)) return { tipo: 'consultando' }
  if (!modelos.live) return { tipo: 'naoRespondeu', motivo: modelos.detail ?? '' }
  const escolhiveis = modelos.models.filter((m) => m.id && !m.unavailable).length
  return escolhiveis > 0 ? { tipo: 'encontrado', modelos: escolhiveis } : { tipo: 'semModelos' }
}

/**
 * Uma fila de uma vaga para escolhas que mudam o servidor, como a do
 * provedor: uma de cada vez, e só a última pedida durante uma em andamento é
 * mandada depois dela — as do meio caem. Dois PUT em paralelo podem ser
 * atendidos fora de ordem, e o servidor ficaria com um provedor que a tela
 * não mostra; em série, o que fica no servidor é sempre o último clique.
 *
 * `executar` recebe o valor e `aindaVale`, que diz se nenhuma escolha nova
 * chegou desde que ele começou: só a que ainda vale mexe na tela. Um erro
 * dentro de `executar` é dele; a fila segue.
 */
export interface FilaDeEscolha<T> {
  /** Pede a escolha `valor`; resolve quando a fila esvazia. */
  pedir(valor: T): Promise<void>
  /** Se há uma escolha em andamento. */
  ocupada(): boolean
}

export function filaDeEscolha<T>(executar: (valor: T, aindaVale: () => boolean) => Promise<void>): FilaDeEscolha<T> {
  let desejada: { valor: T } | null = null
  let rodando = false
  return {
    ocupada: () => rodando,
    async pedir(valor) {
      desejada = { valor }
      if (rodando) return
      rodando = true
      try {
        while (desejada) {
          const atual: { valor: T } = desejada
          try {
            await executar(atual.valor, () => desejada === atual)
          } catch {
            // O erro é de quem executa; a próxima escolha ainda vai.
          }
          if (desejada === atual) desejada = null
        }
      } finally {
        rodando = false
      }
    },
  }
}

/**
 * A chave como vai para o servidor, ou por que não vai. Espaço e quebra de
 * linha nas pontas são quase sempre o colar que pegou demais, e saem; no meio,
 * a chave está errada, e o servidor a recusaria de qualquer jeito — avisar
 * aqui poupa a ida e não ecoa o valor em lugar nenhum.
 */
export function chaveParaEnvio(texto: string): { chave: string } | { problema: 'vazia' | 'espaco' } {
  const chave = texto.trim()
  if (chave === '') return { problema: 'vazia' }
  if (/\s/.test(chave)) return { problema: 'espaco' }
  return { chave }
}

/**
 * Os modelos que o seletor mostra: os da lista, sem repetição, e o gravado
 * na frente quando não está nela — um modelo escolhido antes, que saiu da
 * lista viva, não pode sumir do seletor e parecer trocado. Os detalhes que o
 * provedor deu (janela, carregado, indisponível) seguem com cada um.
 */
export function modelosParaEscolha(lista: AIModelList | null, atual: string): AIModel[] {
  const vistos = new Set<string>()
  const saida: AIModel[] = []
  for (const m of lista?.models ?? []) {
    if (!m.id || vistos.has(m.id)) continue
    vistos.add(m.id)
    saida.push({ ...m, name: m.name || m.id })
  }
  if (atual && !vistos.has(atual)) saida.unshift({ id: atual, name: atual })
  return saida
}

// Um motivo do servidor (o `detail` da credencial) como frase da tela: a
// função mora em lib/format.ts, para a aplicação inteira; daqui ela continua
// saindo porque as telas de IA já a importam por este módulo.
export { comoFrase } from './format.ts'
