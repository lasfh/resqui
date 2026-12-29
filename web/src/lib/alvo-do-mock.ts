/**
 * Detecção automática de requisições destinadas ao servidor mock da coleção e
 * manipulação do header `X-Resqui-Mock` sem obrigar a pessoa a editá-lo à mão.
 *
 * A regra de casamento de rotas e escolha de serviços espelha o servidor Go
 * (`internal/adapter/outbound/mockserver/rota.go` e `servico.go`), para que
 * o seletor na barra da requisição mostre exatamente quem responderá no envio.
 */

// Extensões escritas nos imports de valor porque os testes carregam este
// módulo diretamente pelo Node.
import { caminhoDaURL, normalizarCaminho } from './mock-codigo.ts'
import { aplicarPathVars, variavelDoSegmento } from './path-vars.ts'
import { protocoloDaRequisicao } from './protocolo.ts'
import type { MockService } from './servicos-types.ts'
import {
  MOCK_HEADER,
  type KeyValue,
  type Mock,
  type MockServer,
  type RequestModel,
  type VariavelEmVigor,
} from './types.ts'
import { consultaDe, expandir } from './variables.ts'

/** Um serviço em contêiner com os campos mínimos necessários para o roteamento. */
export type ServicoDoRoteamento = Pick<
  MockService,
  'id' | 'collectionId' | 'name' | 'enabled' | 'pathPrefix'
>

/** Quem responde à requisição quando nenhum `X-Resqui-Mock` é enviado. */
export type PadraoDoDestino =
  | { tipo: 'mock'; mock: Mock }
  | { tipo: 'servico'; servico: ServicoDoRoteamento }
  | { tipo: 'proxy'; url: string }
  | { tipo: 'nenhum' }

/** O alvo concreto que vai responder (usado pelo atalho "Abrir"). */
export type DestinoEfetivo =
  | { tipo: 'mock'; mock: Mock }
  | { tipo: 'servico'; servico: ServicoDoRoteamento }

/** Resultado completo da análise de destino de uma requisição ao servidor mock. */
export interface DestinoDoMock {
  metodo: string
  caminho: string
  mocksDaRota: Mock[]
  servicosDoCaminho: ServicoDoRoteamento[]
  padrao: PadraoDoDestino
  forcado: string | null
  foraDaRota: boolean
  efetivo: DestinoEfetivo | null
}

/** Dados necessários para analisar se a requisição aponta para o mock da coleção. */
export interface EntradaDoDestino {
  req: Pick<RequestModel, 'collectionId' | 'method' | 'url' | 'headers' | 'body' | 'pathVariables'>
  mockServer: MockServer | null | undefined
  mocks: readonly Mock[]
  servicos: readonly ServicoDoRoteamento[]
  variaveis: readonly VariavelEmVigor[]
}

const ESQUEMAS_DO_MOCK = new Set(['http', 'ws', 'grpc'])
const HOSTS_LOOPBACK = new Set(['127.0.0.1', 'localhost', '[::1]'])

/** Separa host e porta numérica de uma autoridade sem credenciais. */
function separarHostEPorta(autoridade: string): { host: string; port: number } | null {
  if (!autoridade) return null
  if (autoridade.startsWith('[')) {
    const fecha = autoridade.indexOf(']')
    if (fecha === -1 || autoridade[fecha + 1] !== ':') return null
    const portaTexto = autoridade.slice(fecha + 2)
    if (!/^\d{1,5}$/.test(portaTexto)) return null
    return { host: autoridade.slice(0, fecha + 1).toLowerCase(), port: Number(portaTexto) }
  }
  const doisPontos = autoridade.lastIndexOf(':')
  if (doisPontos <= 0 || autoridade.indexOf(':') !== doisPontos) return null
  const portaTexto = autoridade.slice(doisPontos + 1)
  if (!/^\d{1,5}$/.test(portaTexto)) return null
  return { host: autoridade.slice(0, doisPontos).toLowerCase(), port: Number(portaTexto) }
}

/** Extrai o host (em minúsculas) de `mockServer.url`, para suportar modo LAN. */
function hostDaBaseDoMock(url: string | undefined): string | null {
  if (!url) return null
  const limpa = url.trim()
  const esquema = limpa.indexOf('://')
  const resto = esquema === -1 ? limpa : limpa.slice(esquema + 3)
  const fim = resto.search(/[/?#\\]/)
  const autoridadeBruta = fim === -1 ? resto : resto.slice(0, fim)
  const arroba = autoridadeBruta.lastIndexOf('@')
  const semCredencial = arroba === -1 ? autoridadeBruta : autoridadeBruta.slice(arroba + 1)
  const parsed = separarHostEPorta(semCredencial)
  if (parsed) return parsed.host
  const host = semCredencial.toLowerCase()
  return host || null
}

/**
 * Diz se a URL já resolvida aponta para o host e a porta do servidor mock.
 * Aceita apenas esquemas sem TLS (`http://`, `ws://`, `grpc://`) ou URL sem
 * esquema com porta explícita (ex.: `localhost:8081/rota`).
 */
export function urlApontaParaOMock(
  urlResolvida: string,
  mockServer: Pick<MockServer, 'port' | 'url'> | null | undefined,
): boolean {
  if (!mockServer || !Number.isInteger(mockServer.port) || mockServer.port <= 0) return false
  let u = urlResolvida
  const corte = u.search(/[?#]/)
  if (corte !== -1) u = u.slice(0, corte)
  u = u.trim()
  if (!u) return false

  let resto = u
  const esquema = u.indexOf('://')
  if (esquema !== -1) {
    const proto = u.slice(0, esquema).toLowerCase()
    if (!ESQUEMAS_DO_MOCK.has(proto)) return false
    resto = u.slice(esquema + 3)
  } else if (u.startsWith('/')) {
    return false
  }

  const fim = resto.search(/[/\\]/)
  const autoridadeBruta = fim === -1 ? resto : resto.slice(0, fim)
  const arroba = autoridadeBruta.lastIndexOf('@')
  const semCredencial = arroba === -1 ? autoridadeBruta : autoridadeBruta.slice(arroba + 1)
  const alvo = separarHostEPorta(semCredencial)
  if (!alvo || alvo.port !== mockServer.port) return false

  if (HOSTS_LOOPBACK.has(alvo.host)) return true
  const hostDaBase = hostDaBaseDoMock(mockServer.url)
  return hostDaBase !== null && alvo.host === hostDaBase
}

function segmentos(caminho: string): string[] {
  if (caminho === '/') return []
  return caminho.slice(1).split('/')
}

/** Espelha `pontuar` de `internal/adapter/outbound/mockserver/rota.go`. */
function pontuarRota(padrao: readonly string[], alvo: readonly string[]): number | null {
  if (padrao.length !== alvo.length) return null
  let pontos = 0
  for (let i = 0; i < padrao.length; i++) {
    const seg = padrao[i]
    const parte = alvo[i]
    if (seg.startsWith('{{') && seg.endsWith('}}')) {
      if (parte === '') return null
      pontos += 1
      continue
    }
    const variavel = variavelDoSegmento(seg)
    if (variavel) {
      if (parte.length <= variavel.sufixo.length || !parte.endsWith(variavel.sufixo)) return null
      pontos += 1
      continue
    }
    if (seg !== parte) return null
    pontos += 2
  }
  return pontos
}

function prefixoLimpo(prefixo: string): string {
  const limpo = prefixo.trim().replace(/\/+$/, '')
  return limpo === '' ? '/' : limpo.startsWith('/') ? limpo : `/${limpo}`
}

function casaPrefixo(caminho: string, prefixo: string): boolean {
  if (prefixo === '/') return true
  return caminho === prefixo || caminho.startsWith(`${prefixo}/`)
}

function ehHeaderDoMock(h: KeyValue): boolean {
  return h.key.trim().toLowerCase() === MOCK_HEADER.toLowerCase()
}

/**
 * Analisa se `req` aponta para o servidor mock da própria coleção e resolve
 * quais mocks e serviços estão disponíveis para a rota efetiva.
 */
export function analisarDestinoDoMock({
  req,
  mockServer,
  mocks,
  servicos,
  variaveis,
}: EntradaDoDestino): DestinoDoMock | null {
  if (!mockServer || mockServer.collectionId !== req.collectionId) return null

  const comPathVars = aplicarPathVars(req.url ?? '', req.pathVariables ?? [])
  const urlResolvida = comPathVars.includes('{{')
    ? expandir(comPathVars, consultaDe(variaveis, { mascararSegredos: false }))
    : comPathVars
  if (!urlApontaParaOMock(urlResolvida, mockServer)) return null

  const protocolo = protocoloDaRequisicao({ ...req, url: urlResolvida })
  const metodo =
    protocolo === 'websocket' ? 'GET' : protocolo === 'grpc' ? 'POST' : (req.method || 'GET').toUpperCase()

  let caminho: string
  if (protocolo === 'grpc' && (req.body.grpc?.service?.trim() || req.body.grpc?.method?.trim())) {
    const svc = (req.body.grpc?.service ?? '').trim().replace(/^\/+|\/+$/g, '')
    const mth = (req.body.grpc?.method ?? '').trim().replace(/^\/+|\/+$/g, '')
    caminho = mth ? normalizarCaminho(`/${svc}/${mth}`) : normalizarCaminho(`/${svc}`)
  } else {
    caminho = caminhoDaURL(urlResolvida)
  }

  // Agrupa mocks ligados da coleção por método e caminho normalizado na ordem da coleção.
  const rotas: { metodo: string; caminho: string; mocks: Mock[] }[] = []
  const indice = new Map<string, number>()
  for (const m of mocks) {
    if (!m.enabled || m.collectionId !== req.collectionId) continue
    const metodoMock = (m.method || 'GET').toUpperCase()
    const caminhoMock = normalizarCaminho(m.path)
    const chave = `${metodoMock} ${caminhoMock}`
    const pos = indice.get(chave)
    if (pos !== undefined) {
      rotas[pos].mocks.push(m)
      continue
    }
    indice.set(chave, rotas.length)
    rotas.push({ metodo: metodoMock, caminho: caminhoMock, mocks: [m] })
  }

  const alvoSegs = segmentos(caminho)
  let melhorPontos = -1
  let rotaVencedora: (typeof rotas)[number] | null = null
  for (const rota of rotas) {
    if (rota.metodo !== metodo) continue
    const pontos = pontuarRota(segmentos(rota.caminho), alvoSegs)
    if (pontos !== null && pontos > melhorPontos) {
      melhorPontos = pontos
      rotaVencedora = rota
    }
  }

  const nomesDaRota = new Set<string>()
  const mocksDaRota: Mock[] = []
  for (const m of rotaVencedora?.mocks ?? []) {
    const nome = m.name.trim()
    if (!nome || nomesDaRota.has(nome)) continue
    nomesDaRota.add(nome)
    mocksDaRota.push(m)
  }

  // Espelha `EscolherServico`: colisão de nome com um mock da rota mantém o mock.
  const servicosDoCaminho: ServicoDoRoteamento[] = []
  let servicoMaisEspecifico: ServicoDoRoteamento | null = null
  let maiorPrefixo = -1
  for (const s of servicos) {
    if (!s.enabled || s.collectionId !== req.collectionId) continue
    const nome = s.name.trim()
    const p = prefixoLimpo(s.pathPrefix)
    if (!casaPrefixo(caminho, p)) continue
    if (p.length > maiorPrefixo) {
      maiorPrefixo = p.length
      servicoMaisEspecifico = s
    }
    if (nome && !nomesDaRota.has(nome)) {
      servicosDoCaminho.push(s)
    }
  }

  let padrao: PadraoDoDestino
  if (rotaVencedora && rotaVencedora.mocks.length > 0) {
    padrao = { tipo: 'mock', mock: rotaVencedora.mocks[0] }
  } else if (servicoMaisEspecifico) {
    padrao = { tipo: 'servico', servico: servicoMaisEspecifico }
  } else if (mockServer.proxyEnabled && mockServer.proxyUrl?.trim()) {
    padrao = { tipo: 'proxy', url: mockServer.proxyUrl.trim() }
  } else {
    padrao = { tipo: 'nenhum' }
  }

  const headerForcado = req.headers.find((h) => h.enabled && ehHeaderDoMock(h) && h.value.trim() !== '')
  const forcado = headerForcado ? headerForcado.value.trim() : null

  const mockForcado = forcado ? mocksDaRota.find((m) => m.name.trim() === forcado) ?? null : null
  const servicoForcado =
    forcado && !mockForcado ? servicosDoCaminho.find((s) => s.name.trim() === forcado) ?? null : null
  const foraDaRota = forcado !== null && mockForcado === null && servicoForcado === null

  let efetivo: DestinoEfetivo | null = null
  if (mockForcado) {
    efetivo = { tipo: 'mock', mock: mockForcado }
  } else if (servicoForcado) {
    efetivo = { tipo: 'servico', servico: servicoForcado }
  } else if (padrao.tipo === 'mock') {
    efetivo = { tipo: 'mock', mock: padrao.mock }
  } else if (padrao.tipo === 'servico') {
    efetivo = { tipo: 'servico', servico: padrao.servico }
  }

  return {
    metodo,
    caminho,
    mocksDaRota,
    servicosDoCaminho,
    padrao,
    forcado,
    foraDaRota,
    efetivo,
  }
}

/**
 * Atualiza `headers` para refletir o destino escolhido (`alvo === null` volta
 * ao modo automático, removendo todas as linhas `X-Resqui-Mock`). Devolve
 * `null` quando não há alteração a fazer.
 */
export function aplicarAlvoDoMock(headers: readonly KeyValue[], alvo: string | null): KeyValue[] | null {
  if (alvo === null) {
    if (!headers.some(ehHeaderDoMock)) return null
    return headers.filter((h) => !ehHeaderDoMock(h))
  }

  const nome = alvo.trim()
  if (!nome) return aplicarAlvoDoMock(headers, null)

  const linhasDoMock = headers.filter(ehHeaderDoMock)
  if (linhasDoMock.length === 1 && linhasDoMock[0].enabled && linhasDoMock[0].value.trim() === nome) {
    return null
  }

  if (linhasDoMock.length === 0) {
    return [...headers, { key: MOCK_HEADER, value: nome, enabled: true }]
  }

  const resultado: KeyValue[] = []
  let trocou = false
  for (const h of headers) {
    if (!ehHeaderDoMock(h)) {
      resultado.push(h)
      continue
    }
    if (!trocou) {
      resultado.push({ ...h, key: MOCK_HEADER, value: nome, enabled: true })
      trocou = true
    }
  }
  return resultado
}
