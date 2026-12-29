/**
 * As contas dos serviços em contêiner que a tela faz sem o React:
 * o serviço em branco e o que nasce de uma predefinição, a linguagem de um
 * arquivo pela extensão, as recusas de caminho e de campo antes de salvar, o
 * que vai no corpo do POST/PUT, se o rascunho difere do salvo, a URL pela
 * porta do mock e a frase de cada estado.
 *
 * O servidor confere tudo de novo (service.MockService.Validate): o que se
 * confere aqui é o que dá para dizer ao lado do campo, antes de mandar.
 */

// A extensão vai escrita nos imports de valor porque este módulo também é
// carregado direto pelo Node, nos testes, e lá ela é obrigatória.
import { formatarDuracao, type Textos } from '../i18n/index.ts'
import type { Language } from './highlight-base.ts'
import { bytesDoTexto, mesmaRota, nomeDoMotor, normalizarCaminho } from './mock-codigo.ts'
import { MOCK_HEADER, type KeyValue, type Mock } from './types.ts'
import {
  MAX_SERVICE_BYTES,
  MAX_SERVICE_FILE_BYTES,
  MAX_SERVICE_FILES,
  type MockService,
  type ServiceEnv,
  type ServiceFile,
  type ServicePreset,
  type ServiceState,
  type ServiceStatus,
} from './servicos-types.ts'

// --- o serviço em branco e as predefinições ---

/** Os padrões do servidor (service.DefaultService*), para a tela não mostrar campo vazio. */
export const PADROES_DO_SERVICO = {
  workdir: '/app',
  memoryMiB: 512,
  cpus: 1,
  readyTimeoutSec: 30,
  port: 8080,
  pathPrefix: '/',
  dockerfile: 'Dockerfile',
} as const

/** O teto do caminho de um arquivo e do prefixo, em bytes (service.MaxService*). */
export const MAX_BYTES_DO_CAMINHO = 256
export const MAX_BYTES_DO_PREFIXO = 128
export const MAX_BYTES_DO_NOME = 48
/** Quantos serviços podem estar no ar ao mesmo tempo num Resqui. */
export const MAX_SERVICOS_NO_AR = 8

/**
 * Um serviço em branco na coleção dada: o que a aba de um serviço novo mostra
 * enquanto a pessoa escolhe por onde começar. Nasce ligado e aprovado — quem
 * cria pela tela é a própria pessoa —; o servidor dá id, posição e datas.
 */
export function servicoVazio(collectionId: string): MockService {
  return {
    id: '',
    collectionId,
    name: '',
    enabled: true,
    approved: true,
    position: 0,
    mode: 'preset',
    image: '',
    port: PADROES_DO_SERVICO.port,
    pathPrefix: PADROES_DO_SERVICO.pathPrefix,
    cors: 'resqui',
    workdir: PADROES_DO_SERVICO.workdir,
    // Automática: a construção tem internet quando há o que instalar
    // (`construcaoTemInternet`), e não tem quando não há.
    buildNetwork: 'auto',
    memoryMiB: PADROES_DO_SERVICO.memoryMiB,
    cpus: PADROES_DO_SERVICO.cpus,
    readyTimeoutSec: PADROES_DO_SERVICO.readyTimeoutSec,
    env: [],
    files: [],
    createdAt: '',
    updatedAt: '',
  }
}

/**
 * O serviço com os padrões que o servidor omite quando vazios: listas
 * presentes e números no lugar. É a forma em que o rascunho fica na aba, para
 * a comparação com o salvo não ver diferença entre ausente e vazio.
 */
export function servicoCompleto(s: Partial<MockService> & Pick<MockService, 'collectionId'>): MockService {
  const base = servicoVazio(s.collectionId)
  return {
    ...base,
    ...s,
    env: s.env ?? [],
    files: s.files ?? [],
    workdir: s.workdir || base.workdir,
    pathPrefix: s.pathPrefix || base.pathPrefix,
    cors: s.cors || base.cors,
    buildNetwork: s.buildNetwork || base.buildNetwork,
    memoryMiB: s.memoryMiB || base.memoryMiB,
    cpus: s.cpus || base.cpus,
    readyTimeoutSec: s.readyTimeoutSec || base.readyTimeoutSec,
    mode: s.mode || base.mode,
  }
}

/**
 * O primeiro nome livre na coleção a partir de uma base: `node-1`, `node-2`…
 * A base é limpa para caber na regra do nome (minúsculas, números e `-`).
 */
export function nomeLivre(base: string, existentes: readonly string[]): string {
  const limpa =
    base
      .toLowerCase()
      .normalize('NFD')
      .replace(/[\u0300-\u036f]/g, '')
      .replace(/[^a-z0-9-]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, MAX_BYTES_DO_NOME - 4) || 'servico'
  const usados = new Set(existentes)
  for (let n = 1; ; n++) {
    const nome = `${limpa}-${n}`
    if (!usados.has(nome)) return nome
  }
}

/**
 * O prefixo de um serviço novo: `/` no primeiro da coleção — é o caso comum,
 * o servidor que responde tudo o que os mocks não respondem —, e `/<nome>` nos
 * seguintes, que não podem repetir um prefixo.
 */
export function prefixoLivre(nome: string, existentes: readonly string[]): string {
  if (!existentes.includes('/')) return '/'
  const proprio = `/${nome}`
  if (!existentes.includes(proprio)) return proprio
  for (let n = 2; ; n++) {
    const outro = `/${nome}-${n}`
    if (!existentes.includes(outro)) return outro
  }
}

/** O que a coleção já usa, para o serviço novo não colidir: nomes e prefixos. */
export interface OcupadosNaColecao {
  nomes: readonly string[]
  prefixos: readonly string[]
}

/**
 * O serviço que nasce de uma predefinição: a imagem, a porta, as variáveis, a
 * memória, o prazo e o exemplo dela, com um nome e um prefixo livres na
 * coleção. Os arquivos do exemplo são copiados: editar um não pode mexer na
 * predefinição guardada. O comando e a instalação NÃO são copiados: vazios,
 * valem os da predefinição, lidos pelo servidor a cada subida — um conserto
 * neles chega a quem já tem o serviço, e trocar de predefinição troca o
 * comando junto (o do Go mudou assim, e os serviços com a cópia antiga
 * continuariam quebrados).
 */
export function servicoDaPredefinicao(
  preset: ServicePreset,
  collectionId: string,
  ocupados: OcupadosNaColecao,
): MockService {
  const name = nomeLivre(preset.id, ocupados.nomes)
  const files = (preset.files ?? []).map((f) => ({ path: f.path, content: f.content, executable: f.executable }))
  const pathPrefix = prefixoLivre(name, ocupados.prefixos)
  return servicoCompleto({
    ...servicoVazio(collectionId),
    name,
    mode: 'preset',
    preset: preset.id,
    image: preset.image,
    port: preset.port || PADROES_DO_SERVICO.port,
    pathPrefix,
    // O exemplo responde na raiz (GET /hello, GET /events): num prefixo que
    // não é a raiz (o segundo serviço da coleção nasce em /<nome>), o Resqui
    // tira o prefixo antes de encaminhar, senão o endereço que o cabeçalho
    // mostra daria 404 do próprio exemplo.
    stripPrefix: pathPrefix !== '/' || undefined,
    env: (preset.env ?? []).map((e) => ({ ...e })),
    memoryMiB: preset.memoryMiB || PADROES_DO_SERVICO.memoryMiB,
    readyTimeoutSec: preset.readyTimeoutSec || PADROES_DO_SERVICO.readyTimeoutSec,
    files,
    // Automática, e não a decisão de agora: o package.json acrescentado
    // depois precisa da internet que o exemplo de hoje não pede.
    buildNetwork: 'auto',
  })
}

/**
 * Diz se o prefixo equivale à raiz (`/` ou vazio), onde não há prefixo a
 * remover antes de encaminhar.
 */
export function prefixoEhRaiz(pathPrefix: string): boolean {
  return normalizarCaminho(pathPrefix) === '/'
}

/**
 * Calcula o patch de edição do campo Prefixo. Ao sair da raiz (`/`) para um
 * subprefixo, liga `stripPrefix` automaticamente — exceto quando a pessoa já
 * escolheu manualmente o interruptor nesta aba ou quando o serviço salvo já
 * ficava num subprefixo com `stripPrefix` desligado. Ao voltar para `/`, limpa
 * `stripPrefix` para não deixar um valor inútil nem sujar o rascunho.
 */
export function mudancaDePrefixo(
  atual: Pick<MockService, 'pathPrefix' | 'stripPrefix'>,
  novoPrefixo: string,
  salvo?: Pick<MockService, 'pathPrefix' | 'stripPrefix'> | null,
  escolhaManual = false,
): Partial<MockService> {
  if (escolhaManual) return { pathPrefix: novoPrefixo }
  if (prefixoEhRaiz(novoPrefixo)) return { pathPrefix: novoPrefixo, stripPrefix: undefined }
  if (prefixoEhRaiz(atual.pathPrefix)) {
    const mantinhaPrefixoSalvo = !!salvo && !prefixoEhRaiz(salvo.pathPrefix) && !salvo.stripPrefix
    return { pathPrefix: novoPrefixo, stripPrefix: mantinhaPrefixoSalvo ? undefined : true }
  }
  return { pathPrefix: novoPrefixo }
}

/** O serviço de uma imagem pronta: sem arquivos nem comando — a imagem já traz
 * o servidor e diz como rodar. A pessoa escreve a referência e confere.
 */
export function servicoDeImagem(collectionId: string, ocupados: OcupadosNaColecao, base: string): MockService {
  const name = nomeLivre(base, ocupados.nomes)
  const pathPrefix = prefixoLivre(name, ocupados.prefixos)
  return servicoCompleto({
    ...servicoVazio(collectionId),
    name,
    mode: 'image',
    pathPrefix,
    stripPrefix: pathPrefix !== '/' || undefined,
    files: [],
  })
}

/**
 * O Dockerfile de partida do modo Dockerfile próprio. É código, igual nos três
 * idiomas: um servidor em Node só com a biblioteca padrão, construído a partir
 * da imagem de Node que a predefinição usa.
 */
export function dockerfileInicial(imagemBase: string): string {
  return [
    `FROM ${imagemBase}`,
    'WORKDIR /app',
    'COPY . .',
    'CMD ["node", "server.js"]',
    '',
  ].join('\n')
}

/** O serviço do modo Dockerfile próprio, com o Dockerfile de partida e o servidor do exemplo. */
export function servicoDeDockerfile(
  collectionId: string,
  ocupados: OcupadosNaColecao,
  base: string,
  node: ServicePreset | null,
): MockService {
  const name = nomeLivre(base, ocupados.nomes)
  const exemplo = node?.files?.map((f) => ({ path: f.path, content: f.content, executable: f.executable })) ?? []
  const pathPrefix = prefixoLivre(name, ocupados.prefixos)
  return servicoCompleto({
    ...servicoVazio(collectionId),
    name,
    mode: 'dockerfile',
    dockerfile: PADROES_DO_SERVICO.dockerfile,
    port: node?.port || PADROES_DO_SERVICO.port,
    pathPrefix,
    // O servidor de partida é o exemplo do Node, que responde na raiz: o
    // mesmo motivo de `servicoDaPredefinicao`.
    stripPrefix: pathPrefix !== '/' || undefined,
    env: (node?.env ?? []).map((e) => ({ ...e })),
    files: [{ path: PADROES_DO_SERVICO.dockerfile, content: dockerfileInicial(node?.image || 'node:lts-alpine') }, ...exemplo],
    buildNetwork: 'auto',
  })
}

// --- arquivos ---

/** As extensões de cada linguagem do editor. O que não está aqui é texto sem cor. */
const LINGUAGEM_DA_EXTENSAO: Record<string, Language> = {
  js: 'javascript',
  mjs: 'javascript',
  cjs: 'javascript',
  jsx: 'javascript',
  ts: 'javascript',
  tsx: 'javascript',
  mts: 'javascript',
  cts: 'javascript',
  json: 'json',
  xml: 'xml',
  html: 'xml',
  htm: 'xml',
  svg: 'xml',
  graphql: 'graphql',
  gql: 'graphql',
  py: 'python',
  go: 'go',
  php: 'php',
  rb: 'ruby',
  sh: 'shell',
  bash: 'shell',
  zsh: 'shell',
  yml: 'yaml',
  yaml: 'yaml',
  toml: 'toml',
  dockerfile: 'dockerfile',
}

/**
 * Arquivos que se reconhecem pelo nome. Os manifestos de Go e de Python não
 * são de nenhuma linguagem do editor: ficam sem cor, em vez de
 * ganhar a de outra.
 */
const LINGUAGEM_DO_NOME: Record<string, Language> = {
  dockerfile: 'dockerfile',
  containerfile: 'dockerfile',
  'go.mod': 'plain',
  'go.sum': 'plain',
  'requirements.txt': 'plain',
  gemfile: 'ruby',
  rakefile: 'ruby',
}

/** A linguagem do editor para o arquivo, pelo nome ou pela extensão. */
export function linguagemDoArquivo(caminho: string): Language {
  const nome = (caminho.split('/').pop() ?? '').toLowerCase()
  if (Object.hasOwn(LINGUAGEM_DO_NOME, nome)) return LINGUAGEM_DO_NOME[nome]
  // `Dockerfile.dev`, `Dockerfile.prod`: o nome manda mais que a extensão.
  if (nome.startsWith('dockerfile.') || nome.startsWith('containerfile.')) return 'dockerfile'
  const ponto = nome.lastIndexOf('.')
  if (ponto <= 0) return 'plain'
  const extensao = nome.slice(ponto + 1)
  return Object.hasOwn(LINGUAGEM_DA_EXTENSAO, extensao) ? LINGUAGEM_DA_EXTENSAO[extensao] : 'plain'
}

/** Por que um caminho de arquivo não serve (a chave do texto em `arquivos.problemas`). */
export type ProblemaDoCaminho = 'vazio' | 'absoluto' | 'barraInvertida' | 'segmento' | 'controle' | 'longo' | 'repetido'

/**
 * O que impede `caminho` de ser o de um arquivo do serviço, ou null. A regra
 * é a do servidor (service.MockService.Validate): relativo, com `/`, sem pasta
 * vazia, `.` ou `..`, sem caractere de controle, até 256 bytes e único sem
 * diferença de caixa — `App.js` e `app.js` seriam o mesmo arquivo num disco
 * que não distingue, e o tar os poria um por cima do outro. `outros` são os
 * caminhos dos demais arquivos (sem o que está sendo renomeado).
 */
export function problemaDoCaminho(caminho: string, outros: readonly string[]): ProblemaDoCaminho | null {
  if (caminho === '') return 'vazio'
  if (caminho.startsWith('/')) return 'absoluto'
  if (caminho.includes('\\')) return 'barraInvertida'
  if ([...caminho].some((c) => c.charCodeAt(0) < 0x20 || c.charCodeAt(0) === 0x7f)) return 'controle'
  if (caminho.split('/').some((s) => s === '' || s === '.' || s === '..')) return 'segmento'
  if (bytesDoTexto(caminho) > MAX_BYTES_DO_CAMINHO) return 'longo'
  const minusculo = caminho.toLowerCase()
  if (outros.some((o) => o.toLowerCase() === minusculo)) return 'repetido'
  return null
}

/** Os bytes de todos os arquivos, como o servidor conta o teto de 8 MiB. */
export function bytesDosArquivos(files: readonly ServiceFile[]): number {
  return files.reduce((soma, f) => soma + bytesDoTexto(f.content), 0)
}

/**
 * As imagens que um Dockerfile usa (o `FROM` de cada estágio e o `COPY
 * --from=` que não é estágio), na ordem, sem repetir: o que a aprovação de um
 * serviço importado mostra com "no computador" ou "baixada na construção".
 * Leitura simples, só para informar (quem resolve as imagens é o construtor):
 * continuação com `\`, comentários fora, `scratch` e os nomes de estágio
 * (`AS x`) fora.
 */
export function imagensDoDockerfile(texto: string): string[] {
  const linhas = texto.replace(/\\\r?\n/g, ' ').split(/\r?\n/)
  const estagios = new Set<string>()
  const imagens: string[] = []
  const somar = (ref: string) => {
    const r = ref.trim()
    if (!r || r.toLowerCase() === 'scratch' || estagios.has(r.toLowerCase()) || /^\d+$/.test(r) || imagens.includes(r)) return
    imagens.push(r)
  }
  for (const bruta of linhas) {
    const linha = bruta.trim()
    if (!linha || linha.startsWith('#')) continue
    const from = /^FROM\s+(?:--\S+\s+)*(\S+)(?:\s+AS\s+(\S+))?/i.exec(linha)
    if (from) {
      somar(from[1])
      if (from[2]) estagios.add(from[2].toLowerCase())
      continue
    }
    for (const m of linha.matchAll(/--from=(\S+)/gi)) somar(m[1].replace(/^["']|["']$/g, ''))
  }
  return imagens
}

/** Os arquivos em ordem de caminho, a ordem da lista e a do servidor. */
export function arquivosEmOrdem(files: readonly ServiceFile[]): ServiceFile[] {
  return [...files].sort((a, b) => (a.path < b.path ? -1 : a.path > b.path ? 1 : 0))
}

/** Os nomes (sem a extensão) do arquivo de entrada dos exemplos das predefinições, na ordem de preferência. */
const NOMES_DE_ENTRADA: readonly string[] = ['server', 'main', 'router', 'index', 'app']

/**
 * O arquivo que a aba abre quando ninguém escolheu: o que o comando do
 * serviço cita; senão, entre os arquivos de código da raiz, o de nome de
 * entrada (`server.js`, `main.go`, `router.php`…) — o serviço de uma
 * predefinição não guarda o comando dela, e sem isto um `db.js` posto ao lado
 * passaria na frente do `server.js` pela ordem alfabética —; senão o primeiro
 * que não é manifesto nem Dockerfile; senão o primeiro.
 */
export function arquivoInicial(s: Pick<MockService, 'files' | 'command' | 'dockerfile' | 'mode'>): string | null {
  const files = arquivosEmOrdem(s.files ?? [])
  if (files.length === 0) return null
  const doComando = files.find((f) => s.command?.some((arg) => arg === f.path || arg.endsWith(`/${f.path}`)))
  if (doComando) return doComando.path
  const deCodigo = files.filter((f) => linguagemDoArquivo(f.path) !== 'plain' && linguagemDoArquivo(f.path) !== 'json')
  for (const nome of NOMES_DE_ENTRADA) {
    const deEntrada = deCodigo.find((f) => !f.path.includes('/') && f.path.replace(/\.[^.]*$/, '') === nome)
    if (deEntrada) return deEntrada.path
  }
  return (deCodigo[0] ?? files[0]).path
}

// --- os argumentos como texto ---

/**
 * Uma lista de argumentos (comando, instalação) a partir do texto do campo,
 * um por linha. As linhas em branco das pontas saem; as do meio também (um
 * argumento vazio quase nunca é o que se quis). Nada escrito: undefined, que é
 * "o da predefinição ou o CMD da imagem".
 */
export function argsDoTexto(texto: string): string[] | undefined {
  const args = texto.split('\n').map((l) => l.replace(/\r$/, '')).filter((l) => l.trim() !== '')
  return args.length > 0 ? args : undefined
}

/**
 * O comando como se lê num terminal: os argumentos separados por espaço, e
 * entre aspas simples todo argumento que não seja só de letras, números e
 * `_ . / : @ % + , - =` (o `=` não no começo). É uma lista do que fica sem
 * aspas, e não do que as ganha: espaço, quebra de linha, caractere invisível
 * e tudo o que algum shell interpreta (`$ & | ; * ? [ ] ^ ~` …) vão entre
 * aspas. O Resqui não passa o comando por shell nenhum — cada item da lista é
 * um argumento —, e as aspas só mostram onde cada um começa e termina: num
 * `sh -c '…'`, o sh recebe o roteiro inteiro num argumento só, e sem elas o
 * texto que a pessoa aprova diria outra coisa.
 */
export function comandoParaMostrar(args: readonly string[]): string {
  const semAspas = /^[A-Za-z0-9_./:@%+,-][A-Za-z0-9_./:@%+,=-]*$/
  return args.map((a) => (semAspas.test(a) ? a : `'${a.replace(/'/g, `'\\''`)}'`)).join(' ')
}

/** O texto do campo a partir da lista de argumentos. */
export function textoDosArgs(args: readonly string[] | undefined): string {
  return (args ?? []).join('\n')
}

// --- a construção ---

/** A linha `require` de um go.mod (service.linhaRequireDoGoMod): sem ela, não há dependência a baixar. */
const REQUIRE_DO_GO_MOD = /^\s*require[\s(]/m

/**
 * Todos os manifestos das predefinições (o espelho de
 * service.ServicePresetManifests, de todas juntas). É o lado seguro de quando
 * a lista das predefinições não pôde ser lida: qualquer um deles entre os
 * arquivos pode ligar a construção com a instalação — e, na automática, com
 * internet. Com a lista lida, vale a de cada predefinição.
 */
export const MANIFESTOS_DAS_PREDEFINICOES: readonly string[] = [
  'package.json',
  'package-lock.json',
  'bun.lock',
  'requirements.txt',
  'go.mod',
  'go.sum',
]

/**
 * Se o "Aprovar e ligar" espera a lista das predefinições: no modo preset, o
 * que a construção faz (a instalação, a internet) vem dela, e aprovar antes
 * de ela chegar é aprovar sem ver. Com a leitura falhada, não espera: o
 * diálogo mostra o lado seguro (MANIFESTOS_DAS_PREDEFINICOES) e oferece ler
 * de novo.
 */
export function aprovacaoEsperaAsPredefinicoes(
  s: Pick<MockService, 'mode'>,
  predefinicoes: readonly ServicePreset[] | null,
  erro: string | null,
): boolean {
  return s.mode === 'preset' && predefinicoes === null && !erro
}

/** O que das predefinições a regra da construção usa: os manifestos e a instalação de cada uma. */
export type PredefinicaoDaConstrucao = Pick<ServicePreset, 'id' | 'manifests' | 'install'>

/**
 * Se o serviço passa por uma construção antes de subir — o espelho de
 * service.MockService.NeedsBuild: o Dockerfile próprio sempre; a predefinição
 * quando o manifesto principal dela (o primeiro de `manifests`, que vem de
 * GET /api/services/presets) está entre os arquivos, e, no Go, só se o go.mod
 * tem `require`. Imagem pronta, nunca.
 */
export function precisaConstruir(
  s: Pick<MockService, 'mode' | 'preset' | 'files'>,
  preset: Pick<ServicePreset, 'manifests'> | null | undefined,
): boolean {
  if (s.mode === 'dockerfile') return true
  if (s.mode !== 'preset') return false
  const principal = preset?.manifests?.[0]
  if (!principal) return false
  const arquivo = (s.files ?? []).find((f) => f.path === principal)
  if (!arquivo) return false
  return s.preset === 'go' ? REQUIRE_DO_GO_MOD.test(arquivo.content ?? '') : true
}

/** Por que a construção tem (ou não tem) internet. */
export type PorqueDaInternetNaConstrucao = 'escolhida' | 'dockerfile' | 'manifesto' | 'nadaAInstalar'

/** A rede efetiva da construção e o porquê dela, para dizer à pessoa. */
export interface InternetNaConstrucao {
  internet: boolean
  porque: PorqueDaInternetNaConstrucao
  /** No `manifesto`: o arquivo que ligou a internet (package.json, requirements.txt…). */
  manifesto?: string
}

/**
 * A rede que a construção de fato usa — o espelho de
 * service.MockService.BuildNeedsInternet, com o porquê. `internet` e `none`
 * são a escolha escrita; na automática (`auto`, ou ausente), tem internet o
 * Dockerfile próprio e a predefinição com QUALQUER dos manifestos dela entre
 * os arquivos (a trava de versão sozinha também), como o servidor decide. Os
 * manifestos de cada predefinição vêm de GET /api/services/presets; sem
 * eles (a lista ainda não chegou), a predefinição conta como sem manifesto.
 */
export function construcaoTemInternet(
  s: Pick<MockService, 'mode' | 'preset' | 'files' | 'buildNetwork'>,
  preset: Pick<ServicePreset, 'manifests'> | null | undefined,
): InternetNaConstrucao {
  if (s.buildNetwork === 'internet') return { internet: true, porque: 'escolhida' }
  if (s.buildNetwork === 'none') return { internet: false, porque: 'escolhida' }
  if (s.mode === 'dockerfile') return { internet: true, porque: 'dockerfile' }
  if (s.mode === 'preset') {
    const caminhos = new Set((s.files ?? []).map((f) => f.path))
    const manifesto = (preset?.manifests ?? []).find((m) => caminhos.has(m))
    if (manifesto) return { internet: true, porque: 'manifesto', manifesto }
  }
  return { internet: false, porque: 'nadaAInstalar' }
}

/** O porquê da rede da construção em palavras (o diálogo de aprovação e a Configuração). */
export function porqueDaRedeDaConstrucao(t: Textos, r: InternetNaConstrucao): string {
  const p = t.servicos.aprovacao.porqueDaRede
  return r.porque === 'manifesto' ? p.manifesto(r.manifesto ?? '') : p[r.porque]
}

/**
 * A instalação que a construção de uma predefinição roda — o espelho de
 * `instalacao` do gerente (internal/adapter/outbound/containerservice/predefinicoes.go): a que a pessoa
 * escreveu; senão a da predefinição, e no Node `npm ci --omit=dev` quando há
 * package-lock.json (instala o que a trava diz). Vazio quando a predefinição
 * não instala nada (PHP) ou ainda não chegou.
 */
export function instalacaoEfetiva(
  s: Pick<MockService, 'preset' | 'install' | 'files'>,
  preset: PredefinicaoDaConstrucao | null | undefined,
): string[] {
  if (s.install?.length) return s.install
  if (!preset || preset.id !== s.preset) return []
  if (s.preset === 'node' && (s.files ?? []).some((f) => f.path === 'package-lock.json')) {
    return ['npm', 'ci', '--omit=dev']
  }
  return preset.install ?? []
}

// --- conferências antes de salvar ---

const NOME = /^[a-z0-9][a-z0-9-]*$/
const PREFIXO = /^\/(?:[A-Za-z0-9._~-]+(?:\/[A-Za-z0-9._~-]+)*)?$/
const VARIAVEL = /^[A-Za-z_][A-Za-z0-9_]{0,127}$/
const USUARIO = /^(\d{1,10})(?::(\d{1,10}))?$/

/** O campo que não serve, com a chave do texto em `config.problemas`. */
export type ProblemaDoServico =
  | 'nome'
  | 'porta'
  | 'prefixo'
  | 'imagem'
  | 'dockerfile'
  | 'memoria'
  | 'cpus'
  | 'prazo'
  | 'usuario'
  | 'pasta'
  | 'variaveis'

/** Se o nome da variável é do Resqui: `PORT`, `HOME` e os `RESQUI_*`. */
export function variavelDoResqui(nome: string): boolean {
  const n = nome.trim()
  return n === 'PORT' || n === 'HOME' || n.startsWith('RESQUI_')
}

/** O que está errado numa variável: nome fora da regra, do Resqui, ou repetido. */
export function problemaDaVariavel(env: ServiceEnv, todas: readonly ServiceEnv[]): 'invalida' | 'doResqui' | 'repetida' | null {
  const nome = env.name.trim()
  if (nome === '') return env.value === '' ? null : 'invalida'
  if (!VARIAVEL.test(nome)) return 'invalida'
  if (variavelDoResqui(nome)) return 'doResqui'
  if (todas.filter((o) => o.name.trim() === nome).length > 1) return 'repetida'
  return null
}

/**
 * Os campos do serviço que o servidor recusaria, na ordem da tela. Uma lista
 * vazia não garante o 201: os tetos por coleção (nome e prefixo únicos, 4
 * serviços) e a validade da imagem são do servidor.
 */
export function problemasDoServico(s: MockService): ProblemaDoServico[] {
  const problemas: ProblemaDoServico[] = []
  const nome = s.name.trim()
  if (!NOME.test(nome) || bytesDoTexto(nome) > MAX_BYTES_DO_NOME) problemas.push('nome')
  if (!Number.isInteger(s.port) || s.port < 1 || s.port > 65535) problemas.push('porta')
  const prefixo = s.pathPrefix.trim() || '/'
  if (
    !PREFIXO.test(prefixo) ||
    bytesDoTexto(prefixo) > MAX_BYTES_DO_PREFIXO ||
    prefixo.split('/').some((seg) => seg === '.' || seg === '..')
  ) {
    problemas.push('prefixo')
  }
  if ((s.mode === 'preset' || s.mode === 'image') && !s.image.trim()) problemas.push('imagem')
  if (s.mode === 'dockerfile') {
    const dockerfile = s.dockerfile?.trim() || PADROES_DO_SERVICO.dockerfile
    if (!(s.files ?? []).some((f) => f.path === dockerfile)) problemas.push('dockerfile')
  }
  if (!Number.isInteger(s.memoryMiB) || s.memoryMiB < 128 || s.memoryMiB > 4096) problemas.push('memoria')
  if (!(s.cpus >= 0.25 && s.cpus <= 4 && Number.isInteger(s.cpus * 4))) problemas.push('cpus')
  if (!Number.isInteger(s.readyTimeoutSec) || s.readyTimeoutSec < 1 || s.readyTimeoutSec > 300) problemas.push('prazo')
  const usuario = (s.user ?? '').trim()
  if (usuario) {
    const m = USUARIO.exec(usuario)
    const cabe = (v: string | undefined) => v === undefined || Number(v) <= 0xffffffff
    if (!m || !cabe(m[1]) || !cabe(m[2])) problemas.push('usuario')
  }
  const pasta = s.workdir.trim()
  if (!pasta.startsWith('/') || pasta === '/' || pasta.split('/').includes('..')) problemas.push('pasta')
  const env = s.env ?? []
  if (env.some((e) => problemaDaVariavel(e, env) !== null)) problemas.push('variaveis')
  return problemas
}

/** O que impede os arquivos de irem ao servidor: quantos, o tamanho de cada um e o total. */
export type ProblemaDosArquivos = { tipo: 'muitos' } | { tipo: 'grande'; caminho: string } | { tipo: 'totalGrande' }

export function problemaDosArquivos(files: readonly ServiceFile[]): ProblemaDosArquivos | null {
  if (files.length > MAX_SERVICE_FILES) return { tipo: 'muitos' }
  const grande = files.find((f) => bytesDoTexto(f.content) > MAX_SERVICE_FILE_BYTES)
  if (grande) return { tipo: 'grande', caminho: grande.path }
  if (bytesDosArquivos(files) > MAX_SERVICE_BYTES) return { tipo: 'totalGrande' }
  return null
}

// --- o envio e a comparação ---

/**
 * O que o Salvar manda: o rascunho, sem as linhas de variável em branco (a
 * linha nova que a pessoa ainda não preencheu), com os nomes aparados e os
 * números inteiros onde o servidor lê inteiros — um campo numérico com 1,5
 * faria o servidor recusar o corpo inteiro. O `size` das listagens não vai:
 * é do servidor. O `approved` vai como está; o PUT o ignora.
 */
export function paraEnvioDoServico(s: MockService): MockService {
  const inteiro = (n: number) => (Number.isFinite(n) ? Math.trunc(n) : 0)
  return {
    ...s,
    name: s.name.trim(),
    image: s.image.trim(),
    pathPrefix: s.pathPrefix.trim() || '/',
    workdir: s.workdir.trim(),
    user: s.user?.trim() || undefined,
    port: inteiro(s.port),
    memoryMiB: inteiro(s.memoryMiB),
    readyTimeoutSec: inteiro(s.readyTimeoutSec),
    position: inteiro(s.position),
    env: (s.env ?? [])
      .filter((e) => e.name.trim() !== '' || e.value !== '')
      .map((e) => ({ ...e, name: e.name.trim() })),
    files: (s.files ?? []).map((f) => ({
      path: f.path,
      content: f.content,
      ...(f.executable ? { executable: true } : {}),
    })),
  }
}

/**
 * Os campos que não são da pessoa, ou que ela muda por ação própria e não
 * pelo Salvar: a identidade, as datas, o "ligado" (é o interruptor), a
 * aprovação (é o diálogo) e os alvos da última geração com IA (é o diálogo de
 * geração que os grava; o Salvar da aba nem os manda).
 */
const FORA_DA_COMPARACAO = new Set([
  'id',
  'collectionId',
  'position',
  'createdAt',
  'updatedAt',
  'enabled',
  'approved',
  'aiTargets',
])

/**
 * Vazio e ausente são o mesmo para o servidor, que omite um e outro. Os
 * booleanos do serviço que não ficam de fora da comparação (tirar o prefixo,
 * trocar a entrada, executável, segredo) também são omitidos quando falsos:
 * `false` e ausente são o mesmo. O `0`, não — é um número escolhido.
 */
function vazio(v: unknown): boolean {
  if (v === undefined || v === null || v === '' || v === false) return true
  if (Array.isArray(v)) return v.length === 0
  return typeof v === 'object' && Object.keys(v as object).length === 0
}

/** O valor numa forma em que dois conteúdos iguais dão o mesmo texto: chaves em ordem, sem os vazios. */
function canonico(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(canonico)
  if (v === null || typeof v !== 'object') return v
  const saida: Record<string, unknown> = {}
  for (const chave of Object.keys(v as object).sort()) {
    const campo = canonico((v as Record<string, unknown>)[chave])
    if (!vazio(campo)) saida[chave] = campo
  }
  return saida
}

/** O texto do que o Salvar mandaria, sem os campos fora da comparação. */
function textoDoEnvio(s: MockService): string {
  const envio = paraEnvioDoServico(s) as unknown as Record<string, unknown>
  const resto: Record<string, unknown> = {}
  for (const [chave, valor] of Object.entries(envio)) if (!FORA_DA_COMPARACAO.has(chave)) resto[chave] = valor
  return JSON.stringify(canonico(resto))
}

/** Se o rascunho difere do salvo no que o Salvar mandaria; um serviço nunca salvo é sempre alterado. */
export function servicoAlterado(draft: MockService, saved: MockService | null): boolean {
  if (!saved) return true
  return textoDoEnvio(draft) !== textoDoEnvio(saved)
}

// --- o endereço ---

/**
 * A URL do serviço pela porta do mock: a base do mock com o prefixo. Sem a
 * base (o mock desligado), null — não há onde o serviço responder.
 */
export function urlDoServico(baseDoMock: string | null | undefined, prefixo: string): string | null {
  if (!baseDoMock) return null
  const base = baseDoMock.replace(/\/+$/, '')
  const p = prefixo.trim() || '/'
  return p === '/' ? `${base}/` : `${base}${p}`
}

/**
 * Os headers iniciais da aba aberta por "Abrir requisição" de um serviço: só
 * ativa `X-Resqui-Mock` quando existe um mock GET ligado na mesma coleção
 * cobrindo o prefixo do serviço (onde o header é necessário para passar por
 * cima do mock). Sem isso, reaproveitar a aba para testar outra rota poderia
 * desviar o pedido para o serviço.
 */
export function headersDaRequisicaoDoServico(
  servico: Pick<MockService, 'collectionId' | 'name' | 'pathPrefix'>,
  mocks: readonly Pick<Mock, 'collectionId' | 'enabled' | 'method' | 'path'>[],
): KeyValue[] {
  const prefixo = normalizarCaminho(servico.pathPrefix || '/')
  const temMockNaRota = mocks.some(
    (m) =>
      m.enabled &&
      m.collectionId === servico.collectionId &&
      m.method.toUpperCase() === 'GET' &&
      mesmaRota(m.path, prefixo),
  )
  return [{ key: MOCK_HEADER, value: servico.name, enabled: temMockNaRota }]
}

// --- o estado ---

/** O tom do ponto e do selo de um estado: cinza, âmbar, azul (andando), verde, vermelho. */
export type TomDoEstado = 'neutro' | 'aviso' | 'andamento' | 'ok' | 'erro'

const TOM: Record<ServiceState, TomDoEstado> = {
  stopped: 'neutro',
  sleeping: 'neutro',
  'needs-approval': 'aviso',
  untrusted: 'aviso',
  'no-engine': 'aviso',
  'needs-image': 'aviso',
  pulling: 'andamento',
  building: 'andamento',
  starting: 'andamento',
  ready: 'ok',
  exited: 'erro',
  failed: 'erro',
  limit: 'aviso',
}

/**
 * O estado que a tela mostra de um serviço salvo. É o do servidor, menos num
 * caso: o serviço que veio de um arquivo importado e ainda não foi aprovado. Ele nasce desligado, e o servidor diz "Desligado" (ou "porta
 * desligada") antes de olhar a aprovação; mostrado assim, o interruptor fica
 * travado (não aprovado) e a pessoa não acha o "Revisar e aprovar". Aqui o
 * desligado e o dormindo de um não aprovado viram `needs-approval`, que traz
 * a frase e o botão do diálogo. Coleção de agente, sem motor e o resto ficam
 * como o servidor disse: são o que a pessoa precisa resolver antes.
 */
export function statusEfetivo(
  servico: Pick<MockService, 'id' | 'approved'> | null | undefined,
  status: ServiceStatus | null,
): ServiceStatus | null {
  if (!servico || servico.approved !== false) return status
  if (status && status.state !== 'stopped' && status.state !== 'sleeping') return status
  return { serviceId: servico.id, since: status?.since ?? '', engine: status?.engine, state: 'needs-approval' }
}

/** O tom de um estado; um estado que esta tela não conhece é neutro. */
export function tomDoEstado(state: string): TomDoEstado {
  return Object.hasOwn(TOM, state) ? TOM[state as ServiceState] : 'neutro'
}

/** Se o estado ainda vai mudar sozinho (baixando, construindo, iniciando): a lista relê. */
export function estadoEmCurso(state: string): boolean {
  return tomDoEstado(state) === 'andamento'
}

/**
 * Os estados em que um serviço fica parado com a porta do mock desligada: o
 * desligado (com ou sem `port-off`), o que espera aprovação e o da coleção de
 * agente. Nenhum deles muda sozinho enquanto a porta não liga.
 */
const PARADOS_SEM_PORTA: ReadonlySet<string> = new Set(['stopped', 'needs-approval', 'untrusted'])

/**
 * Se quem mostra o estado dos serviços (a barra lateral, as Configurações do
 * mock) precisa reler a lista de tempos em tempos. Com o mock ligado, sim:
 * os serviços sobem, caem e acordam sozinhos. Com ele desligado, só enquanto
 * algum ainda não parou: o servidor desliga a porta e para os serviços em
 * segundo plano, e a releitura logo depois do clique ainda pode encontrá-los no ar.
 */
export function releituraNecessaria(mockLigado: boolean, estados: readonly string[]): boolean {
  if (estados.length === 0) return false
  return mockLigado || estados.some((e) => !PARADOS_SEM_PORTA.has(e))
}

/** O nome curto do estado, para o selo e a dica do ponto. */
export function nomeDoEstado(t: Textos, state: string): string {
  const nomes: Record<string, string> = t.servicos.estados
  return Object.hasOwn(nomes, state) ? nomes[state] : t.servicos.estadoDesconhecido(state)
}

/**
 * O nome curto de um estado do servidor, olhando também o motivo. O `stopped`
 * com `port-off` é o serviço LIGADO à espera da porta do mock: chamado de
 * "Desligado", o selo contradizia o interruptor ligado logo ao lado.
 */
export function nomeDoStatus(t: Textos, status: Pick<ServiceStatus, 'state' | 'reason'> | null): string {
  const estado = status?.state ?? 'stopped'
  if (estado === 'stopped' && status?.reason === 'port-off') return t.servicos.esperandoOMock
  return nomeDoEstado(t, estado)
}

/**
 * Se o selo diz há quanto tempo o serviço está no estado. Nos neutros
 * (desligado, dormindo, um estado desconhecido) não: num desligado, o tempo
 * conta desde que o Resqui abriu, e não desde que a pessoa o desligou.
 */
export function mostraDesdeQuando(state: string): boolean {
  return tomDoEstado(state) !== 'neutro'
}

/** O que a frase de um estado precisa saber do serviço, além do estado. */
export interface ContextoDaFrase {
  /** A porta dentro do contêiner. */
  port: number
  memoryMiB: number
  readyTimeoutSec: number
  mode?: string
}

/** A frase do estado e o tom dela. */
export interface FraseDoServico {
  texto: string
  tom: TomDoEstado
}

/**
 * A frase de um estado, no idioma da tela. O servidor
 * manda o código, o motivo e o dado cru (`detail`); a frase é daqui, como a
 * do isolamento. Um estado ou motivo que a tela não conhece cai na frase
 * genérica com o dado cru, nunca em branco.
 *
 * null é o estado que a tela já diz sem ela: o selo (desligado, no ar), a
 * linha do endereço (à espera do servidor mock), a faixa "Confiar" (coleção
 * de agente) e o quadro sem motor.
 */
export function fraseDoEstado(t: Textos, status: ServiceStatus, ctx: ContextoDaFrase): FraseDoServico | null {
  const f = t.servicos.frases
  const detalhe = status.detail ?? ''
  const tom = tomDoEstado(status.state)
  const motor = nomeDoMotor(t, status.engine)
  switch (status.state) {
    case 'stopped':
    case 'untrusted':
    case 'no-engine':
    case 'ready':
      return null
    case 'sleeping':
      return { texto: f.dormindo, tom }
    case 'needs-approval':
      return { texto: f.precisaAprovar, tom }
    case 'needs-image':
      // Depois de um download que não deu certo, o estado volta a ser este,
      // com o motivo: a frase é a do motivo, não a do "falta baixar".
      if (status.reason?.startsWith('pull')) return { texto: fraseDoMotivo(t, status, ctx, motor), tom }
      return { texto: f.precisaImagem(status.image ?? ''), tom }
    case 'pulling':
      return { texto: f.baixando(status.image ?? detalhe), tom }
    case 'building':
      // O dado cru é o manifesto que liga a construção (package.json…); sem
      // ele, é o Dockerfile da pessoa.
      return { texto: detalhe || ctx.mode !== 'dockerfile' ? f.instalando(detalhe) : f.construindoDockerfile, tom }
    case 'starting':
      return { texto: f.iniciando(ctx.port), tom }
    case 'limit': {
      // "<MiB em uso>/<limite em MiB>" quando é a memória; vazio quando é o
      // teto de serviços no ar.
      const [usados, limite] = detalhe.split('/').map(Number)
      return {
        texto:
          Number.isFinite(usados) && Number.isFinite(limite) && detalhe.includes('/')
            ? f.limiteMemoria(usados, limite)
            : f.limiteServicos(MAX_SERVICOS_NO_AR),
        tom,
      }
    }
    case 'exited':
    case 'failed':
      return { texto: fraseDoMotivo(t, status, ctx, motor), tom }
    default:
      return { texto: detalhe || nomeDoEstado(t, status.state), tom }
  }
}

/** A dica do selo de um serviço no ar: a porta dentro do contêiner e quanto levou para ficar pronto. */
export function dicaDoSelo(t: Textos, status: ServiceStatus, ctx: Pick<ContextoDaFrase, 'port'>): string | undefined {
  if (status.state !== 'ready') return undefined
  return t.servicos.frases.noAr(ctx.port, status.readyMs ? formatarDuracao(status.readyMs) : '')
}

/** A frase de uma queda (exited, failed), pelo motivo. */
function fraseDoMotivo(t: Textos, status: ServiceStatus, ctx: ContextoDaFrase, motor: string): string {
  const f = t.servicos.frases
  const detalhe = status.detail ?? ''
  switch (status.reason) {
    case 'exit':
      return status.exitCode !== undefined ? f.saiu(status.exitCode) : f.saiuSemCodigo
    case 'memory':
      return f.memoria(ctx.memoryMiB)
    case 'not-listening':
      return f.naoEscuta(ctx.port, ctx.readyTimeoutSec)
    case 'engine-refused':
      return f.motorRecusou(motor, detalhe)
    case 'build':
      return f.construcaoFalhou(detalhe)
    case 'no-buildx':
      return f.semBuildx
    case 'pull-auth':
      return f.pullAuth
    case 'pull-limit':
      return f.pullLimit
    case 'pull-not-found':
      return f.pullNaoExiste(status.image ?? detalhe)
    case 'pull':
      return f.pullFalhou(detalhe)
    default:
      if (status.state === 'exited' && status.exitCode !== undefined) return f.saiu(status.exitCode)
      return f.falhou(detalhe)
  }
}

/** Os botões do cabeçalho que cabem no "ligado" e no estado do servidor. */
export interface BotoesDoServico {
  reiniciar: boolean
}

/** Os estados em que reiniciar não serve: o servidor recusa, ou o quadro sem motor já tem o "Verificar de novo". */
const SEM_REINICIAR: ReadonlySet<string> = new Set(['needs-approval', 'untrusted', 'no-engine'])

/**
 * Quais botões o cabeçalho mostra ao lado do interruptor, que é quem liga e
 * desliga. `ligado` é o `enabled` do SERVIDOR (a lista, a resposta das
 * ações), nunca o do rascunho. Reiniciar também levanta o serviço caído; à
 * espera da porta do mock (`stopped` com `port-off`) não há o que reiniciar.
 */
export function botoesDoServico(ligado: boolean, status: ServiceStatus | null): BotoesDoServico {
  const estado = status?.state ?? 'stopped'
  const esperandoAPorta = estado === 'stopped' && status?.reason === 'port-off'
  return { reiniciar: ligado && !esperandoAPorta && !SEM_REINICIAR.has(estado) }
}

/** A imagem sem a tag e sem o digest: `node:22-alpine` e `node:lts-alpine` são `node`. */
const semVersao = (imagem: string) => imagem.replace(/(:[^:/@]*)?(@.*)?$/, '')

/**
 * A volta da Origem para "Predefinição": a do rascunho, a da imagem que está
 * no campo (em qualquer versão, que é mantida), a do serviço salvo ou a
 * primeira da lista, com a imagem dela. Sem isso o seletor fica vazio e o
 * servidor recusa o Salvar. A do campo vem antes da salva: é a última que a
 * pessoa escolheu.
 */
export function voltarParaPredefinicao(
  rascunho: Pick<MockService, 'preset' | 'image'>,
  salvo: Pick<MockService, 'mode' | 'preset' | 'image'> | null | undefined,
  predefinicoes: readonly Pick<ServicePreset, 'id' | 'image'>[] | null,
): Partial<MockService> {
  if (rascunho.preset) return { mode: 'preset' }
  const lista = predefinicoes ?? []
  const daImagem = rascunho.image && lista.find((p) => semVersao(p.image) === semVersao(rascunho.image))
  if (daImagem) return { mode: 'preset', preset: daImagem.id, image: rascunho.image }
  // A imagem salva pode ser outra versão da mesma linguagem: volta com ela.
  if (salvo?.mode === 'preset' && salvo.preset) return { mode: 'preset', preset: salvo.preset, image: salvo.image }
  const primeira = lista[0]
  return primeira ? { mode: 'preset', preset: primeira.id, image: primeira.image } : { mode: 'preset' }
}

/** Os nomes e prefixos já usados, a partir dos serviços de uma coleção. */
export function ocupadosDe(servicos: readonly Pick<MockService, 'name' | 'pathPrefix'>[]): OcupadosNaColecao {
  return { nomes: servicos.map((s) => s.name), prefixos: servicos.map((s) => s.pathPrefix) }
}

/**
 * Se o estado pede o botão "Baixar a imagem": a imagem falta, ou o último
 * download falhou por um motivo que outro clique pode resolver. O registro
 * que pede login não: a tela mostra o `docker pull` para o terminal.
 */
export function ofereceBaixar(status: ServiceStatus): boolean {
  return status.state === 'needs-image' && status.reason !== 'pull-auth' && status.reason !== 'pull-not-found'
}

/** O `<motor> pull` que a pessoa roda no terminal dela quando o registro pede login. */
export function comandoDePull(imagem: string, engine?: string): string {
  return `${engine === 'podman' ? 'podman' : 'docker'} pull ${imagem}`
}
