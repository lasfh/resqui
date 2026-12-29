// Aba IA e diálogo de geração com os quatro provedores, desenhados em texto
// via Vite e `react-dom/server` (sem DOM nem efeitos; os status chegam prontos).
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, afterEach, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createElement, type ComponentType } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer, type ViteDevServer } from 'vite'
import type * as I18n from '../../src/i18n/index.ts'
import type { AIModel, AIModelList, AIProviderStatus, AIStatus, MockGenerationResult } from '../../src/lib/ia-types.ts'

const WEB = fileURLToPath(new URL('../..', import.meta.url))

const memoria = new Map<string, string>()
if (!('localStorage' in globalThis)) {
  Object.defineProperty(globalThis, 'localStorage', {
    value: {
      getItem: (k: string) => memoria.get(k) ?? null,
      setItem: (k: string, v: string) => void memoria.set(k, String(v)),
      removeItem: (k: string) => void memoria.delete(k),
    },
    configurable: true,
  })
}

const cache = mkdtempSync(join(tmpdir(), 'resqui-ia-provedores-vite-'))
let vite: ViteDevServer
let i18n: typeof I18n
let c: Record<string, ComponentType<Record<string, unknown>>>

before(async () => {
  vite = await createServer({
    root: WEB,
    configFile: 'vite.config.ts',
    configLoader: 'native',
    cacheDir: cache,
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  i18n = (await vite.ssrLoadModule('/src/i18n/index.ts')) as typeof I18n
  const ai = await vite.ssrLoadModule('/src/components/settings/ai-settings.tsx')
  const geracao = await vite.ssrLoadModule('/src/components/mock-generate-dialog.tsx')
  c = {
    AISettings: ai.AISettings,
    SeletorDeProvedor: ai.SeletorDeProvedor,
    EstadoDoServidorLocal: ai.EstadoDoServidorLocal,
    PrivacidadeDoProvedor: ai.PrivacidadeDoProvedor,
    FonteDaCredencial: ai.FonteDaCredencial,
    ModeloEmUso: geracao.ModeloEmUso,
    OpcoesDeContexto: geracao.OpcoesDeContexto,
    PreviaDoEnvio: geracao.PreviaDoEnvio,
    Progresso: geracao.Progresso,
    Rascunho: geracao.Rascunho,
    ItemDoModelo: ai.ItemDoModelo,
  }
})

afterEach(() => i18n.definirIdioma('pt-BR'))

after(async () => {
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

const t = () => i18n.textosDe(i18n.idiomaAtual())
const IDIOMAS = ['pt-BR', 'en', 'es'] as const
const ROTULOS = ['Claude (Anthropic)', 'OpenAI (ChatGPT)', 'Gemini (Google)', 'LM Studio', 'Ollama']

const desenhar = (nome: string, props: Record<string, unknown> = {}) => renderToStaticMarkup(createElement(c[nome], props))

function texto(html: string): string {
  return html
    .replace(/<[^>]+>/g, ' ')
    .replace(/&quot;/g, '"')
    .replace(/&#x27;/g, "'")
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&amp;/g, '&')
    .replace(/\s+/g, ' ')
}

/** A tag de abertura do elemento com este id. */
const tag = (html: string, id: string) => html.match(new RegExp(`<[a-z]+[^>]*id="${id}"[^>]*>`))?.[0] ?? ''

const resumos: AIProviderStatus[] = [
  {
    id: 'anthropic',
    model: 'claude-opus-5-5',
    effort: 'medium',
    endpoint: 'api.anthropic.com',
    destination: 'internet',
    effortSupported: true,
    local: false,
    testEndpoint: false,
    keyAllowed: true,
    keyRequired: true,
    credential: { source: 'saved', hint: '…abcd' },
  },
  {
    id: 'openai',
    model: 'gpt-6.2-sol',
    effort: 'medium',
    endpoint: 'api.openai.com',
    destination: 'internet',
    effortSupported: true,
    local: false,
    testEndpoint: false,
    keyAllowed: true,
    keyRequired: true,
    credential: { source: 'env-api-key', variable: 'OPENAI_API_KEY' },
  },
  {
    id: 'gemini',
    model: 'gemini-4-neon',
    effort: 'medium',
    endpoint: 'generativelanguage.googleapis.com',
    destination: 'internet',
    effortSupported: true,
    local: false,
    testEndpoint: false,
    keyAllowed: true,
    keyRequired: true,
    credential: { source: 'env-api-key', variable: 'GEMINI_API_KEY' },
  },
  {
    id: 'lmstudio',
    model: 'google/gemma-4-e2b',
    effort: '',
    baseURL: 'http://127.0.0.1:1234',
    endpoint: 'http://127.0.0.1:1234',
    destination: 'this-machine',
    effortSupported: false,
    local: true,
    testEndpoint: false,
    keyAllowed: true,
    keyRequired: false,
    credential: { source: 'saved', hint: '…tk42' },
  },
  {
    id: 'ollama',
    model: 'qwen3:0.6b',
    effort: '',
    baseURL: 'http://127.0.0.1:11434',
    endpoint: 'http://127.0.0.1:11434',
    destination: 'this-machine',
    effortSupported: false,
    local: true,
    testEndpoint: false,
    keyAllowed: false,
    keyRequired: false,
    credential: { source: 'not-needed' },
  },
]

function statusDe(provider: AIProviderStatus['id'], campos: Partial<AIStatus> = {}): AIStatus {
  const r = resumos.find((x) => x.id === provider)!
  return {
    provider,
    credential: r.credential,
    model: r.model,
    effort: r.effort,
    testEndpoint: false,
    baseURL: r.baseURL,
    endpoint: r.endpoint,
    destination: r.destination,
    effortSupported: r.effortSupported,
    local: r.local,
    providers: resumos,
    ...campos,
  }
}

const listaDoLMStudio: AIModelList = {
  provider: 'lmstudio',
  live: true,
  models: [
    { id: 'google/gemma-4-e2b', name: 'Gemma 4 E2B', detail: '2B · 4bit', contextLength: 8192, loaded: true },
    { id: 'qwen/qwen3.8-27b', name: 'Qwen3.8 27B', detail: '27B · 4bit', contextLength: 262144 },
  ],
}
const ollamaForaDoAr: AIModelList = {
  provider: 'ollama',
  live: false,
  models: [],
  detail: 'o Ollama não respondeu em http://127.0.0.1:11434: abra o Ollama (ou rode ollama serve)',
}

const aba = (status: AIStatus, modelos: AIModelList | null = null) =>
  desenhar('AISettings', { inicial: { status, modelos } })

// --- a aba, por provedor ---

test('a aba com a Anthropic ativa é a de hoje, com o seletor no topo, nos três idiomas', () => {
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const l = t().ia.aba
    const html = aba(statusDe('anthropic'), { provider: 'anthropic', models: [], live: false })
    const lido = texto(html)
    for (const rotulo of ROTULOS) assert.ok(lido.includes(rotulo), `${idioma}: ${rotulo}`)
    assert.ok(lido.includes(l.explicacao), idioma)
    assert.ok(lido.indexOf(l.provedor) < lido.indexOf(l.credencial), `${idioma}: o provedor vem antes da credencial`)
    assert.match(tag(html, 'ia-chave'), /type="password"/, idioma)
    assert.match(tag(html, 'ia-chave'), /placeholder="sk-ant-…"/, idioma)
    assert.ok(lido.includes(l.fontes.salvaComFinal('…abcd')), idioma)
    for (const frase of [l.privacidadeQuando('Anthropic'), l.privacidadeOQue, l.privacidadeLimpeza, l.privacidadeHistorico, l.privacidadeCusto, l.privacidadeChave]) {
      assert.ok(lido.includes(frase), `${idioma}: ${frase}`)
    }
    assert.ok(lido.includes(l.listarModelos) && lido.includes(l.listaDeReserva), idioma)
    assert.doesNotMatch(tag(html, 'ia-esforco'), /disabled=""/, `${idioma}: o esforço vale`)
    assert.ok(!html.includes('id="ia-endereco"'), `${idioma}: sem servidor`)
  }
})

test('a aba com a OpenAI: a chave, a ordem e a privacidade da OpenAI', () => {
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const l = t().ia.aba
    const html = aba(statusDe('openai'))
    const lido = texto(html)
    assert.ok(lido.includes(l.explicacao), idioma)
    assert.ok(lido.includes(l.credencialDicaOpenAI), idioma)
    assert.ok(lido.includes('OPENAI_API_KEY'), `${idioma}: a variável vem do servidor`)
    assert.ok(!lido.includes('ANTHROPIC_API_KEY'), idioma)
    assert.match(tag(html, 'ia-chave'), /type="password"/, idioma)
    assert.match(tag(html, 'ia-chave'), /placeholder="sk-…"/, idioma)
    assert.ok(lido.includes(l.chaveDica), idioma)
    assert.ok(lido.includes(l.listarModelos), idioma)
    for (const frase of [
      l.privacidadeQuando('OpenAI'),
      l.privacidadeOQue,
      l.privacidadeLimpeza,
      l.privacidadeHistorico,
      l.privacidadeCustoOpenAI,
      l.privacidadeRetencaoOpenAI,
      l.privacidadeArmazenamentoOpenAI,
      l.privacidadeChave,
    ]) {
      assert.ok(lido.includes(frase), `${idioma}: ${frase}`)
    }
    assert.ok(!lido.includes(l.privacidadeQuando('Anthropic')), `${idioma}: nada de "fala com a Anthropic"`)
    assert.ok(l.privacidadeCustoOpenAI.includes('ChatGPT'), `${idioma}: a API é cobrada à parte da assinatura`)
    assert.ok(l.privacidadeRetencaoOpenAI.includes('30'), `${idioma}: a retenção de até 30 dias`)
  }
})

test('a aba com o LM Studio: o bloco Servidor, o token opcional, o esforço desligado e a privacidade local', () => {
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const l = t().ia.aba
    const html = aba(statusDe('lmstudio'), listaDoLMStudio)
    const lido = texto(html)
    assert.ok(lido.includes(l.servidor), idioma)
    assert.ok(lido.includes(l.servidorEncontrado('LM Studio', 'http://127.0.0.1:1234', 2)), idioma)
    const endereco = tag(html, 'ia-endereco')
    assert.match(endereco, /value="http:\/\/127.0.0.1:1234"/, idioma)
    assert.match(endereco, /aria-describedby="ia-endereco-dica"/, idioma)
    assert.match(html, /<label[^>]*for="ia-endereco"/, `${idioma}: o endereço tem rótulo`)
    assert.ok(lido.includes(l.enderecoDica('http://127.0.0.1:1234')), idioma)
    // O token é só de escrita, como a chave, e trocar o endereço o apaga.
    assert.match(tag(html, 'ia-chave'), /type="password"/, idioma)
    assert.match(tag(html, 'ia-chave'), /value=""/, idioma)
    assert.ok(lido.includes(l.token) && lido.includes(l.tokenSalvoComFinal('…tk42')), idioma)
    // No endereço padrão, sem edição, não há o que restaurar nem o que avisar.
    assert.ok(!lido.includes(l.restaurarPadrao) && !lido.includes(l.trocarRemoveToken), idioma)
    assert.ok(!lido.includes(l.credencial + ' '), `${idioma}: sem a seção da credencial da nuvem`)
    // Esforço desligado, com "Padrão do modelo".
    assert.match(tag(html, 'ia-esforco'), /disabled=""/, idioma)
    assert.ok(lido.includes(l.esforcoPadraoDoModelo) && lido.includes(l.esforcoDicaLocal), idioma)
    assert.ok(!lido.includes(l.esforcoDica), idioma)
    // Quem relê os modelos de um local é o Atualizar do bloco Servidor.
    assert.ok(!lido.includes(l.atualizarModelos) && !lido.includes(l.listarModelos), idioma)
    assert.ok(!lido.includes(l.testeDica), `${idioma}: o rádio já diz que não há custo por token`)
    for (const frase of [
      l.privacidadeQuandoLocal('LM Studio'),
      l.privacidadeConsultaLocal('LM Studio'),
      l.privacidadeOQue,
      l.privacidadeLimpeza,
      l.privacidadeHistorico,
      l.privacidadeCustoLocal,
      l.privacidadeLogLMStudio,
      l.privacidadeLMLink,
      l.privacidadeToken,
    ]) {
      assert.ok(lido.includes(frase), `${idioma}: ${frase}`)
    }
    assert.ok(!lido.includes(l.privacidadeQuando('LM Studio')), idioma)
  }
})

test('a aba com o Ollama: servidor sem chave, a mensagem de quem não respondeu, e a orientação sem modelos', () => {
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const l = t().ia.aba
    const html = aba(statusDe('ollama'), ollamaForaDoAr)
    const lido = texto(html)
    assert.ok(!html.includes('id="ia-chave"'), `${idioma}: o Ollama não tem chave`)
    assert.ok(!lido.includes(l.token), `${idioma}: nem token`)
    // A mensagem do servidor é a frase, uma vez só: a da tela diria o mesmo começo.
    assert.ok(lido.includes('O Ollama não respondeu em http://127.0.0.1:11434: abra o Ollama (ou rode ollama serve).'), idioma)
    assert.ok(!lido.includes(l.servidorNaoRespondeu('Ollama', 'http://127.0.0.1:11434')), idioma)
    assert.match(tag(html, 'ia-endereco'), /value="http:\/\/127.0.0.1:11434"/, idioma)
    assert.match(tag(html, 'ia-esforco'), /disabled=""/, idioma)
    assert.ok(lido.includes(l.privacidadeQuandoLocal('Ollama')), idioma)
    assert.ok(lido.includes(l.privacidadeHistorico), idioma)
    assert.ok(!lido.includes(l.privacidadeLogLMStudio), `${idioma}: o log é do LM Studio`)

    const semModelos = texto(aba(statusDe('ollama', { model: '' }), { provider: 'ollama', models: [], live: true }))
    assert.ok(semModelos.includes(l.servidorSemModelos('Ollama', 'http://127.0.0.1:11434')), idioma)
    assert.ok(semModelos.includes('ollama pull'), `${idioma}: como baixar um modelo`)
  }
})

test('"não sai da máquina" só com destination this-machine, decidido no servidor', () => {
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const l = t().ia.aba
    for (const destination of ['internet', undefined] as const) {
      const lido = texto(desenhar('PrivacidadeDoProvedor', { t: t(), status: statusDe('ollama', { destination }) }))
      assert.ok(!lido.includes(l.privacidadeQuandoLocal('Ollama')), `${idioma} ${destination}`)
      assert.ok(!lido.includes(l.privacidadeCustoLocal), `${idioma} ${destination}`)
      assert.ok(lido.includes(l.privacidadeQuandoForaDaMaquina('Ollama')), `${idioma} ${destination}`)
    }
    const nestaMaquina = texto(desenhar('PrivacidadeDoProvedor', { t: t(), status: statusDe('ollama') }))
    assert.ok(nestaMaquina.includes(l.privacidadeQuandoLocal('Ollama')), idioma)
  }
})

test('o servidor de teste da OpenAI cita a variável dela', () => {
  const lido = texto(aba(statusDe('openai', { testEndpoint: true })))
  assert.ok(lido.includes(t().ia.aba.endpointDeTeste('OpenAI', 'RESQUI_OPENAI_BASE_URL')))
  assert.ok(lido.includes('RESQUI_OPENAI_BASE_URL'))
  assert.ok(!lido.includes('RESQUI_ANTHROPIC_BASE_URL'))
})

test('a aba com o Gemini: chave, variável, servidor de teste e privacidade nos três idiomas', () => {
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const l = t().ia.aba
    const html = aba(statusDe('gemini', { testEndpoint: true }))
    const lido = texto(html)
    assert.ok(lido.includes(l.credencialDicaGemini), idioma)
    assert.ok(lido.includes('GEMINI_API_KEY'), idioma)
    assert.match(tag(html, 'ia-chave'), /placeholder="AIza…"/, idioma)
    assert.ok(lido.includes(l.endpointDeTeste('Gemini', 'RESQUI_GEMINI_BASE_URL')), idioma)
    for (const frase of [
      l.privacidadeQuando('Gemini'),
      l.privacidadeOQue,
      l.privacidadeLimpeza,
      l.privacidadeHistorico,
      l.privacidadeCustoGemini,
      l.privacidadeTreinoGemini,
      l.privacidadeChave,
    ]) {
      assert.ok(lido.includes(frase), `${idioma}: ${frase}`)
    }
    const semChave = texto(desenhar('FonteDaCredencial', { t: t(), credencial: { source: 'none' }, provedor: 'gemini' }))
    assert.ok(semChave.includes(l.fontes.nenhuma('Gemini')) && semChave.includes(l.comoConfigurarGemini), idioma)
    assert.ok(!semChave.includes('ant auth login'), idioma)
  }
})

test('os modelos de um local mostram tamanho, janela e "carregado"; o indisponível sai desligado com o motivo', () => {
  // O conteúdo do seletor mora num portal; o item escolhido aparece no gatilho.
  const html = aba(statusDe('lmstudio'), listaDoLMStudio)
  assert.ok(!texto(html).includes(t().ia.aba.semModeloEscolhido), 'com modelo escolhido, nada a pedir')
  const semModelo = texto(aba(statusDe('lmstudio', { model: '' }), listaDoLMStudio))
  assert.ok(semModelo.includes(t().ia.aba.semModeloEscolhido))
  // Sem nada na lista, não há o que escolher: o seletor diz só que falta um modelo.
  const semLista = texto(aba(statusDe('lmstudio', { model: '' }), { provider: 'lmstudio', models: [], live: true }))
  assert.ok(semLista.includes(t().ia.aba.provedorEstados.semModeloEscolhido), 'o seletor diz que falta escolher')
  assert.ok(!semLista.includes(t().ia.aba.semModeloEscolhido))
})

test('fora do endereço padrão, "Restaurar padrão" aparece, e com token salvo o aviso de que ele sai vem junto', () => {
  const l = t().ia.aba
  const outro = { baseURL: 'http://127.0.0.1:4321', endpoint: 'http://127.0.0.1:4321' }
  const comToken = aba(statusDe('lmstudio', outro), listaDoLMStudio)
  assert.ok(texto(comToken).includes(l.restaurarPadrao))
  assert.ok(texto(comToken).includes(l.trocarRemoveToken), 'restaurar também remove o token, sem perguntar')
  assert.match(tag(comToken, 'ia-endereco'), /aria-describedby="ia-endereco-dica ia-endereco-token"/)
  const semToken = texto(aba(statusDe('lmstudio', { ...outro, credential: { source: 'not-needed' } }), listaDoLMStudio))
  assert.ok(semToken.includes(l.restaurarPadrao) && !semToken.includes(l.trocarRemoveToken))
})

test('sem credencial, nenhuma dica manda usar o Listar modelos desligado; sem modelo a escolher, o seletor fica desligado', () => {
  const l = t().ia.aba
  const reserva: AIModelList = { provider: 'openai', live: false, models: [{ id: 'gpt-6.2-sol', name: 'GPT-6.2 Sol' }] }
  const com = aba(statusDe('openai'), reserva)
  assert.ok(texto(com).includes(l.listaDeReserva))
  assert.match(tag(com, 'ia-modelo'), /aria-describedby="ia-modelo-dica"/)
  const sem = aba(statusDe('openai', { credential: { source: 'none' } }), reserva)
  assert.ok(texto(sem).includes(l.listarModelos) && !texto(sem).includes(l.listaDeReserva))
  assert.doesNotMatch(tag(sem, 'ia-modelo'), /disabled=""/, 'ainda dá para escolher da lista padrão')
  const vazio = aba(statusDe('ollama', { model: '' }), { provider: 'ollama', models: [], live: true })
  assert.match(tag(vazio, 'ia-modelo'), /disabled=""/)
})

test('o que sai do computador: à vista o que decide, e o resto recolhido em "Mais detalhes"', () => {
  /** As frases à vista e as de dentro do <details>, na ordem da tela. */
  const partes = (status: AIStatus) => {
    const html = desenhar('PrivacidadeDoProvedor', { t: t(), status })
    const itens = (trecho: string) => [...trecho.matchAll(/<li>(.*?)<\/li>/g)].map((m) => texto(m[1]))
    const corte = html.indexOf('<details')
    assert.ok(corte > 0)
    assert.doesNotMatch(html.slice(corte, html.indexOf('>', corte)), /open/, 'nasce fechado')
    return { aVista: itens(html.slice(0, corte)), detalhes: itens(html.slice(corte)), html }
  }
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const l = t().ia.aba
    const anthropic = partes(statusDe('anthropic'))
    assert.ok(texto(anthropic.html).includes(l.privacidadeDetalhes), idioma)
    assert.deepEqual(anthropic.aVista, [l.privacidadeQuando('Anthropic'), l.privacidadeOQue, l.privacidadeLimpeza, l.privacidadeCusto])
    assert.deepEqual(anthropic.detalhes, [l.privacidadeHistorico, l.privacidadeChave])
    const openai = partes(statusDe('openai'))
    assert.ok(openai.aVista.includes(l.privacidadeCustoOpenAI) && openai.aVista.includes(l.privacidadeRetencaoOpenAI), idioma)
    assert.ok(openai.detalhes.includes(l.privacidadeArmazenamentoOpenAI), idioma)
    const lmstudio = partes(statusDe('lmstudio'))
    assert.deepEqual(lmstudio.aVista, [l.privacidadeQuandoLocal('LM Studio'), l.privacidadeLMLink, l.privacidadeCustoLocal])
    assert.ok(lmstudio.detalhes.includes(l.privacidadeConsultaLocal('LM Studio')), idioma)
    // Sem a confirmação de que fica no computador, o que vai volta a ficar à vista.
    const fora = partes(statusDe('lmstudio', { destination: 'internet' }))
    assert.deepEqual(fora.aVista, [
      l.privacidadeQuandoForaDaMaquina('LM Studio'),
      l.privacidadeLMLink,
      l.privacidadeOQue,
      l.privacidadeLimpeza,
    ])
  }
})

// --- o seletor de provedor ---

test('o seletor: quatro rádios de verdade, com rótulo, descrição e o estado em palavras', () => {
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const l = t().ia.aba
    const html = desenhar('SeletorDeProvedor', {
      t: t(),
      status: statusDe('lmstudio', {
        providers: resumos.map((r) => (r.id === 'openai' ? { ...r, credential: { source: 'none' as const } } : r)),
      }),
      modelos: listaDoLMStudio,
      desligado: false,
      onEscolher: () => {},
    })
    const radios = html.match(/<input[^>]*type="radio"[^>]*>/g) ?? []
    assert.equal(radios.length, 5, idioma)
    for (const [i, p] of ['anthropic', 'openai', 'gemini', 'lmstudio', 'ollama'].entries()) {
      assert.match(radios[i], new RegExp(`id="ia-provedor-${p}"`), `${idioma}: na ordem`)
      assert.match(radios[i], /name="ia-provedor"/)
      assert.match(radios[i], new RegExp(`aria-describedby="ia-provedor-${p}-dica"`))
      assert.match(html, new RegExp(`<label[^>]*for="ia-provedor-${p}"[^>]*>${ROTULOS[i].replace(/[()]/g, '\\$&')}</label>`))
    }
    assert.match(radios[3], /checked=""/, `${idioma}: o ativo marcado`)
    assert.equal(radios.filter((r) => /checked/.test(r)).length, 1)
    assert.match(html, /<legend[^>]*>/, 'o grupo tem nome')
    const lido = texto(html)
    assert.ok(lido.includes(l.provedorLinhas.nuvem) && lido.includes(l.provedorLinhas.local), idioma)
    const dica = (p: string) => texto(html.match(new RegExp(`<p[^>]*id="ia-provedor-${p}-dica"[^>]*>(.*?)</p>`))?.[1] ?? '')
    assert.ok(dica('anthropic').includes(l.provedorEstados.configurado), idioma)
    assert.ok(dica('openai').includes(l.provedorEstados.faltaChave), idioma)
    assert.ok(dica('gemini').includes(l.provedorEstados.configurado), idioma)
    assert.ok(dica('lmstudio').includes(l.provedorEstados.servidorEncontrado), idioma)
    assert.ok(dica('ollama').includes(l.provedorEstados.configurado), `${idioma}: local não consultado, com modelo`)
    // O que falta só é alerta no provedor em uso; nos outros, só a palavra.
    assert.ok(!html.includes('text-status-warn'), `${idioma}: a OpenAI sem chave não está em uso`)
    const emUso = desenhar('SeletorDeProvedor', {
      t: t(),
      status: statusDe('openai', {
        providers: resumos.map((r) => (r.id === 'openai' ? { ...r, credential: { source: 'none' as const } } : r)),
      }),
      modelos: null,
      desligado: false,
      onEscolher: () => {},
    })
    assert.match(emUso, /text-status-warn/, `${idioma}: em uso, é alerta`)
  }
})

test('o seletor sem status: a Anthropic marcada, o grupo desligado e sem estado inventado', () => {
  const html = desenhar('SeletorDeProvedor', { t: t(), status: null, modelos: null, desligado: true, onEscolher: () => {} })
  assert.match(html, /<fieldset[^>]*disabled=""/)
  assert.match(tag(html, 'ia-provedor-anthropic'), /checked=""/)
  for (const estado of Object.values(t().ia.aba.provedorEstados)) assert.ok(!texto(html).includes(estado), estado)
})

test('o servidor que não respondeu sem mensagem diz como ligá-lo; consultando, diz que consulta', () => {
  const l = t().ia.aba
  const semMotivo = texto(
    desenhar('EstadoDoServidorLocal', {
      t: t(),
      provedor: 'lmstudio',
      endereco: 'http://127.0.0.1:1234',
      modelos: { provider: 'lmstudio', models: [], live: false },
    }),
  )
  assert.ok(semMotivo.includes(l.servidorNaoRespondeu('LM Studio', 'http://127.0.0.1:1234')))
  assert.ok(semMotivo.includes('lms server start'))
  const consultando = texto(
    desenhar('EstadoDoServidorLocal', { t: t(), provedor: 'ollama', endereco: 'http://127.0.0.1:11434', modelos: null }),
  )
  assert.ok(consultando.includes(l.servidorConsultando))
})

test('a credencial: a variável vem do servidor; sem chave na OpenAI, a plataforma e não o ant; not-needed', () => {
  const l = t().ia.aba
  const caso = (credencial: Record<string, unknown>, provedor?: string) =>
    texto(desenhar('FonteDaCredencial', { t: t(), credencial, provedor }))
  assert.ok(caso({ source: 'env-api-key', variable: 'OPENAI_API_KEY' }, 'openai').includes('OPENAI_API_KEY'))
  assert.ok(caso({ source: 'env-api-key' }, 'openai').includes('OPENAI_API_KEY'), 'sem variável, o nome do provedor')
  assert.ok(caso({ source: 'env-auth-token', variable: 'ANTHROPIC_AUTH_TOKEN' }).includes('ANTHROPIC_AUTH_TOKEN'))
  const nenhuma = caso({ source: 'none', detail: 'nenhuma chave da OpenAI' }, 'openai')
  // Com o motivo do servidor, ele é a frase, e já diz onde criar a chave.
  assert.ok(nenhuma.includes('Nenhuma chave da OpenAI.'))
  assert.ok(!nenhuma.includes(l.fontes.nenhuma('OpenAI')) && !nenhuma.includes(l.comoConfigurarOpenAI))
  assert.ok(!nenhuma.includes('ant auth login'))
  const semMotivo = caso({ source: 'none' }, 'openai')
  assert.ok(semMotivo.includes(l.fontes.nenhuma('OpenAI')) && semMotivo.includes(l.comoConfigurarOpenAI))
  assert.ok(!semMotivo.includes('ant auth login'))
  assert.ok(caso({ source: 'not-needed' }, 'ollama').includes(l.fontes.naoPrecisa))
})

// --- o diálogo ---

test('antes de gerar: o provedor, o modelo e para onde vai', () => {
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const g = t().ia.geracao
    const ollama = texto(desenhar('ModeloEmUso', { t: t(), status: statusDe('ollama'), erro: null, onAbrirAbaIA: () => {} }))
    assert.ok(ollama.includes('Ollama'), idioma)
    assert.ok(ollama.includes('qwen3:0.6b'), idioma)
    assert.ok(ollama.includes(g.nestaMaquina), idioma)
    assert.equal(ollama.split('Ollama').length, 2, `${idioma}: o provedor uma vez só`)
    assert.ok(!ollama.toLowerCase().includes(t().ia.aba.esforco.toLowerCase()), `${idioma}: local não fala de esforço`)

    const openai = texto(desenhar('ModeloEmUso', { t: t(), status: statusDe('openai'), erro: null, onAbrirAbaIA: () => {} }))
    assert.ok(openai.includes(`· ${g.modeloEmUso('gpt-6.2-sol', t().ia.aba.esforcos.medium.toLowerCase())}`), idioma)
    assert.ok(openai.includes(g.pelaInternet), idioma)
    assert.equal(openai.split('OpenAI').length, 2, `${idioma}: o provedor uma vez só`)
  }
  i18n.definirIdioma('pt-BR')
  assert.equal(t().ia.geracao.vaiPara('Ollama', t().ia.geracao.nestaMaquina), 'Vai para: Ollama, neste computador')
})

test('sem modelo num provedor local, a faixa leva a Configurações › IA; sem chave na OpenAI, a frase é da OpenAI', () => {
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const g = t().ia.geracao
    const semModelo = texto(
      desenhar('ModeloEmUso', { t: t(), status: statusDe('lmstudio', { model: '' }), erro: null, onAbrirAbaIA: () => {} }),
    )
    assert.ok(semModelo.includes(g.semModeloLocal('LM Studio')), idioma)
    assert.ok(semModelo.includes(g.abrirAbaIA), idioma)

    const semChave = texto(
      desenhar('ModeloEmUso', {
        t: t(),
        status: statusDe('openai', { credential: { source: 'none', detail: 'defina OPENAI_API_KEY' } }),
        erro: null,
        onAbrirAbaIA: () => {},
      }),
    )
    assert.ok(semChave.includes(g.semCredencialDe('OpenAI')), idioma)
    assert.ok(semChave.includes(g.abrirAbaIA), idioma)
    assert.ok(!semChave.includes('OPENAI_API_KEY'), `${idioma}: o motivo do servidor fica em Configurações › IA`)
    assert.ok(!/Claude|Anthropic/.test(semChave), `${idioma}: não fala da API do Claude`)
  }
  const teste = texto(
    desenhar('ModeloEmUso', { t: t(), status: statusDe('openai', { testEndpoint: true }), erro: null, onAbrirAbaIA: () => {} }),
  )
  assert.ok(teste.includes(t().ia.aba.endpointDeTeste('OpenAI', 'RESQUI_OPENAI_BASE_URL')))
})

const previa = (campos: Record<string, unknown>) => ({
  ligada: true,
  carregando: false,
  erro: null,
  previa: { context: 'BLOCO', bytes: 15300, targets: [], warnings: [], ...campos },
})

test('a linha da prévia: "Vai para: Ollama, neste computador · ≈ 5,1 mil tokens · janela de 16.384 tokens", nos três idiomas', () => {
  const ollama = { provider: 'ollama', model: 'qwen3:0.6b', endpoint: 'http://127.0.0.1:11434', destination: 'this-machine', estimatedTokens: 5100, contextWindow: 16384, fit: 'ok' }
  const quer = {
    'pt-BR': 'Vai para: Ollama, neste computador · ≈ 5,1 mil tokens · janela de 16.384 tokens',
    en: 'Goes to: Ollama, on this computer · ≈ 5.1K tokens · context window of 16,384 tokens',
    es: 'Va a: Ollama, en este equipo · ≈ 5,1 mil tokens · ventana de 16.384 tokens',
  }
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const lido = texto(desenhar('PreviaDoEnvio', { t: t(), previa: previa(ollama) }))
    assert.ok(lido.includes(quer[idioma]), `${idioma}: ${lido}`)
    assert.ok(!lido.includes(t().ia.geracao.naoCabe), idioma)
  }
  i18n.definirIdioma('pt-BR')
  const openai = texto(
    desenhar('PreviaDoEnvio', {
      t: t(),
      previa: previa({ provider: 'openai', destination: 'internet', estimatedTokens: 5100, contextWindow: 0, fit: 'unknown' }),
    }),
  )
  assert.ok(openai.includes('Vai para: OpenAI, pela internet · ≈ 5,1 mil tokens'))
  assert.ok(!openai.includes('janela'), 'janela 0 é desconhecida: não aparece')
  // Na nuvem, a janela só interessa quando o pedido a aperta.
  const naNuvem = (fit: string) =>
    texto(desenhar('PreviaDoEnvio', { t: t(), previa: previa({ provider: 'openai', destination: 'internet', estimatedTokens: 5100, contextWindow: 400_000, fit }) }))
  assert.ok(!naNuvem('ok').includes('janela de'))
  assert.ok(naNuvem('tight').includes('janela de 400.000 tokens'))
  assert.ok(naNuvem('too-big').includes('janela de 400.000 tokens'))
  assert.ok(!openai.includes(t().ia.geracao.cabeJusto), 'na nuvem, janela desconhecida sem aviso')
  // Uma prévia de servidor antigo, sem provider: nenhuma linha nova.
  const antiga = texto(desenhar('PreviaDoEnvio', { t: t(), previa: previa({}) }))
  assert.ok(!antiga.includes('Vai para'))
})

test('cabe? não cabe diz o que fazer; apertado avisa na nuvem; num local, o aviso é o do servidor, uma vez só', () => {
  // Aviso emitido pelo servidor para provedores locais
  // (internal/application/ai/gerar.go): a tela não o repete.
  const doServidor = 'o pedido estimado (≈3591 tokens) e a resposta podem passar da janela do modelo (8192 tokens): se a resposta vier cortada, escolha menos alvos ou carregue o modelo com uma janela maior'
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const g = t().ia.geracao
    const desenho = (campos: Record<string, unknown>) =>
      texto(desenhar('PreviaDoEnvio', { t: t(), previa: previa({ provider: 'lmstudio', destination: 'this-machine', estimatedTokens: 15000, ...campos }) }))
    const apertado = desenho({ contextWindow: 8192, fit: 'tight', warnings: [doServidor] })
    // Só a maiúscula e o ponto são da tela.
    assert.ok(apertado.includes(`O${doServidor.slice(1)}.`), idioma)
    assert.ok(!apertado.includes(g.cabeJusto), `${idioma}: num local, a frase da tela repetiria a do servidor`)
    const grande = desenho({ contextWindow: 8192, fit: 'too-big' })
    assert.ok(grande.includes(g.naoCabe), idioma)
    assert.ok(!grande.includes(g.cabeJusto), idioma)
    // Na nuvem o servidor não avisa: a frase da tela é a única.
    const nuvem = texto(
      desenhar('PreviaDoEnvio', { t: t(), previa: previa({ provider: 'openai', destination: 'internet', estimatedTokens: 15000, contextWindow: 16384, fit: 'tight' }) }),
    )
    assert.ok(nuvem.includes(g.cabeJusto), idioma)
  }
  // A linha do destino fica na região viva, que continua sem o bloco.
  i18n.definirIdioma('pt-BR')
  const html = desenhar('PreviaDoEnvio', { t: t(), previa: previa({ provider: 'ollama', destination: 'this-machine', fit: 'ok' }) })
  const viva = html.match(/<div role="status" aria-live="polite">(.*)<\/div>\s*<details/s)?.[1] ?? ''
  assert.ok(texto(viva).includes('Vai para: Ollama'))
  assert.ok(!viva.includes('BLOCO'))
})

test('esperando o modelo: a etapa, e depois de 20 s a linha de espera longa', () => {
  const estado = (inicio: number) => ({
    fase: 'gerando',
    etapa: 'waiting',
    caracteres: 0,
    inicio,
    fim: null,
    pedido: 'p',
    turnos: [],
    resultado: null,
    erro: null,
  })
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const g = t().ia.geracao
    const cedo = texto(desenhar('Progresso', { t: t(), estado: estado(0), agora: 19_000 }))
    assert.ok(cedo.includes(g.etapas.waiting), idioma)
    assert.ok(!cedo.includes(g.esperaLonga), idioma)
    const tarde = texto(desenhar('Progresso', { t: t(), estado: estado(0), agora: 21_000, local: true }))
    assert.ok(tarde.includes(g.esperaLonga), idioma)
    // A OpenAI também espera (internal/adapter/outbound/llm/openai emite waiting
    // com batimento), mas a frase fala de carregar o modelo na memória.
    const nuvem = texto(desenhar('Progresso', { t: t(), estado: estado(0), agora: 60_000 }))
    assert.ok(nuvem.includes(g.etapas.waiting), idioma)
    assert.ok(!nuvem.includes(g.esperaLonga), `${idioma}: a espera longa é dos locais`)
  }
  assert.equal(i18n.textosDe('pt-BR').ia.geracao.etapas.waiting, 'Esperando o modelo…')
})

const rascunho: MockGenerationResult = {
  mocks: [],
  state: '',
  notes: '',
  warnings: ['modelo local: confira e teste cada mock'],
  output: '{}',
  model: 'qwen3:0.6b',
  usage: { inputTokens: 1500, outputTokens: 800, cacheReadTokens: 7, cacheCreationTokens: 0 },
  durationMs: 42_000,
}

test('o consumo: a entrada total (com o cache), o detalhe na dica do mouse e, num local, "sem custo por token"', () => {
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const g = t().ia.geracao
    const props = { t: t(), collectionId: 'c1', resultado: rascunho, seedAtual: '', mocksExistentes: [], onAjustar: () => {}, onDescartar: () => {}, onAplicado: () => {} }
    const local = texto(desenhar('Rascunho', { ...props, local: true }))
    assert.ok(local.includes(g.semCustoPorToken), idioma)
    const html = desenhar('Rascunho', props)
    const nuvem = texto(html)
    assert.ok(!nuvem.includes(g.semCustoPorToken), idioma)
    // 1.500 novos + 7 lidos do cache: a linha diz o total; o detalhe é do title.
    const n = (x: number) => i18n.formatarNumero(x)
    for (const lido of [local, nuvem]) assert.ok(lido.includes(g.tokens(n(1507), n(800))), idioma)
    const detalhe = g.tokensDoCache(n(1500), '7', '0')
    assert.ok(html.includes(`title="${detalhe}"`), idioma)
    assert.ok(!nuvem.includes(detalhe), idioma)
    const semCache = desenhar('Rascunho', { ...props, resultado: { ...rascunho, usage: { ...rascunho.usage, cacheReadTokens: 0 } } })
    assert.ok(!semCache.includes('title="' + detalhe.slice(0, 7)), `${idioma}: sem cache, sem dica`)
  }
})

// --- os textos ---

test('o vocabulário do contrato 09 nos três idiomas', () => {
  const casos: [string, (i: I18n.Idioma) => string, string, string, string][] = [
    ['provedor', (i) => i18n.textosDe(i).ia.aba.provedor, 'Provedor', 'Provider', 'Proveedor'],
    ['endereço do servidor', (i) => i18n.textosDe(i).ia.aba.endereco, 'Endereço do servidor', 'Server address', 'Dirección del servidor'],
    ['neste computador', (i) => i18n.textosDe(i).ia.geracao.nestaMaquina, 'neste computador', 'on this computer', 'en este equipo'],
    ['pela internet', (i) => i18n.textosDe(i).ia.geracao.pelaInternet, 'pela internet', 'over the internet', 'por internet'],
    ['esperando o modelo', (i) => i18n.textosDe(i).ia.geracao.etapas.waiting, 'Esperando o modelo…', 'Waiting for the model…', 'Esperando al modelo…'],
    ['token', (i) => i18n.textosDe(i).ia.aba.token, 'Token (opcional)', 'Token (optional)', 'Token (opcional)'],
  ]
  for (const [termo, ler, pt, en, es] of casos) {
    assert.deepEqual([ler('pt-BR'), ler('en'), ler('es')], [pt, en, es], termo)
  }
  // Nomes de produto não se traduzem: a frase que interpola o nome o leva como veio.
  for (const idioma of IDIOMAS) {
    assert.ok(i18n.textosDe(idioma).ia.geracao.semCredencialDe('OpenAI').startsWith('OpenAI:'), idioma)
    assert.ok(i18n.textosDe(idioma).ia.aba.comoConfigurarOpenAI.includes('ChatGPT'), idioma)
  }
})

// --- seletor durante a troca, janela do LM Studio, teste da conexão ---

test('o rádio escolhido fica marcado enquanto a troca anda, e o grupo continua ligado', () => {
  const html = desenhar('SeletorDeProvedor', { t: t(), status: statusDe('anthropic'), modelos: null, escolhido: 'ollama', desligado: false, onEscolher: () => {} })
  const marcados = [...html.matchAll(/<input[^>]*name="ia-provedor"[^>]*>/g)].map((m) => m[0]).filter((r) => /checked/.test(r))
  assert.equal(marcados.length, 1)
  assert.match(marcados[0], /value="ollama"/, 'o escolhido, não o que o servidor ainda diz')
  assert.doesNotMatch(html, /<fieldset[^>]*disabled/, 'desligar o grupo tira o foco de quem usa as setas')
  // O local escolhido ainda não foi consultado: diz que consulta.
  assert.ok(texto(html).includes(t().ia.aba.provedorEstados.consultando))
})

test('no LM Studio, a janela de um modelo não carregado é o máximo dele, não a que ele terá', () => {
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const l = t().ia.aba
    const item = (modelo: AIModel, provedor: string) => texto(desenhar('ItemDoModelo', { t: t(), modelo, provedor }))
    const carregado = item(listaDoLMStudio.models[0], 'lmstudio')
    assert.ok(carregado.includes(l.modeloJanela(i18n.formatarNumero(8192))), idioma)
    assert.ok(carregado.includes(l.modeloCarregado), idioma)
    const fora = item(listaDoLMStudio.models[1], 'lmstudio')
    assert.ok(fora.includes(l.modeloJanelaMaxima(i18n.formatarNumero(262144))), `${idioma}: ${fora}`)
    // No Ollama a janela informada é a do modelo, que o Resqui usa ao gerar.
    const ollama = item({ id: 'qwen3:0.6b', name: 'qwen3:0.6b', contextLength: 40960 }, 'ollama')
    assert.ok(ollama.includes(l.modeloJanela(i18n.formatarNumero(40960))), idioma)
  }
})

test('um servidor que respondeu, mas não como o LM Studio, não aparece como "não respondeu"', () => {
  // A mensagem medida com o endereço do LM Studio apontado para o Ollama.
  const motivo = 'o servidor em http://127.0.0.1:52708 não respondeu como o LM Studio 0.4.0 ou mais novo: atualize o LM Studio ou confira o endereço na aba da IA'
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const lido = texto(
      desenhar('EstadoDoServidorLocal', {
        t: t(),
        provedor: 'lmstudio',
        endereco: 'http://127.0.0.1:52708',
        modelos: { provider: 'lmstudio', models: [], live: false, detail: motivo },
      }),
    )
    assert.ok(lido.includes('O servidor em http://127.0.0.1:52708 não respondeu como o LM Studio 0.4.0'), idioma)
    assert.ok(!lido.includes(t().ia.aba.servidorNaoRespondeu('LM Studio', 'http://127.0.0.1:52708')), idioma)
  }
})

// --- a última resposta recebida (o histórico no contexto) ---

/** Os termos do glossário para o que vem do histórico, em cada idioma. */
const TERMOS_DO_HISTORICO = {
  'pt-BR': ['última resposta recebida', 'histórico'],
  en: ['last response received', 'history'],
  es: ['última respuesta recibida', 'historial'],
} as const

/** O que a dica das últimas respostas diz do corpo delas: vai, ou não, com o dos exemplos. */
const CORPO_SEGUE_OS_EXEMPLOS = {
  'pt-BR': 'O corpo segue a opção acima.',
  en: 'The body follows the option above.',
  es: 'El cuerpo sigue la opción de arriba.',
} as const

const escolha = (campos: Record<string, unknown> = {}) => ({
  requestIds: ['r1'],
  mockIds: [],
  includeExampleBodies: true,
  includeRequestBodies: false,
  includeLastResponses: true,
  ...campos,
})

test('C4: a opção "usar a última resposta recebida" vem ligada, junto do corpo dos exemplos, nos três idiomas', () => {
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const g = t().ia.geracao
    const html = desenhar('OpcoesDeContexto', { t: t(), escolha: escolha(), onEscolha: () => {} })
    const lido = texto(html)
    // O id leva o prefixo do lugar (o diálogo e o chat podem estar na mesma tela).
    const caixa = tag(html, '[^"]*ia-ultimas-respostas')
    assert.match(caixa, /type="checkbox"/, idioma)
    assert.match(caixa, /checked=""/, `${idioma}: ligada por padrão`)
    assert.match(caixa, /aria-describedby="[^"]*ia-ultimas-respostas-dica"/, `${idioma}: a dica é a descrição da caixa`)
    assert.match(html, /<label[^>]*for="[^"]*ia-ultimas-respostas"/, `${idioma}: a caixa tem rótulo`)
    assert.ok(lido.includes(g.incluirUltimasRespostas) && lido.includes(g.incluirUltimasRespostasDica), idioma)
    // Logo depois do corpo dos exemplos, de que ela depende, e antes do corpo das requisições.
    const ordem = [...html.matchAll(/<input[^>]* id="[^"]*(ia-[^"]+)"/g)].map((m) => m[1])
    assert.deepEqual(ordem, ['ia-exemplos', 'ia-ultimas-respostas', 'ia-corpos'], idioma)
    // O rótulo usa o termo do glossário, e a dica diz que o corpo dessas
    // respostas segue a opção do corpo dos exemplos, a de cima.
    const [termo, historico] = TERMOS_DO_HISTORICO[idioma]
    assert.ok(g.incluirUltimasRespostas.toLowerCase().includes(termo), `${idioma}: ${g.incluirUltimasRespostas}`)
    assert.ok(g.incluirUltimasRespostasDica.toLowerCase().includes(historico), idioma)
    assert.ok(
      g.incluirUltimasRespostasDica.includes(CORPO_SEGUE_OS_EXEMPLOS[idioma]),
      `${idioma}: o corpo dos exemplos vale também para elas`,
    )
    // Sem o corpo, o servidor ainda manda a linha de cada exemplo e de cada
    // resposta recebida, com o Content-Type: as duas dicas, lado a lado, não
    // podem dizer coisas diferentes sobre o que vai.
    assert.ok(g.incluirExemplosDica.includes('Content-Type'), `${idioma}: ${g.incluirExemplosDica}`)
    assert.ok(g.incluirUltimasRespostasDica.includes('Content-Type'), `${idioma}: ${g.incluirUltimasRespostasDica}`)

    const desligada = desenhar('OpcoesDeContexto', {
      t: t(),
      escolha: escolha({ includeLastResponses: false }),
      onEscolha: () => {},
    })
    assert.doesNotMatch(tag(desligada, '[^"]*ia-ultimas-respostas'), /checked/, idioma)
    assert.match(tag(desligada, '[^"]*ia-exemplos'), /checked=""/, `${idioma}: a outra opção não muda`)
  }
  // Numa conversa do diálogo o contexto fica fixo, e as opções saem da tela:
  // é o teste do ajuste, em render.test.ts.
})

test('C7: o que vai do histórico está dito para os quatro provedores, nos três idiomas, e nada diz "nem o histórico"', () => {
  const casos: [AIProviderStatus['id'], Partial<AIStatus>][] = [
    ['anthropic', {}],
    ['openai', {}],
    ['lmstudio', {}],
    ['ollama', {}],
    ['ollama', { destination: 'internet' }],
  ]
  for (const idioma of IDIOMAS) {
    i18n.definirIdioma(idioma)
    const l = t().ia.aba
    const [termo, historico] = TERMOS_DO_HISTORICO[idioma]
    for (const [provedor, campos] of casos) {
      const lido = texto(desenhar('PrivacidadeDoProvedor', { t: t(), status: statusDe(provedor, campos) }))
      assert.ok(lido.includes(l.privacidadeOQue), `${idioma} ${provedor}`)
      assert.ok(lido.includes(l.privacidadeLimpeza), `${idioma} ${provedor}: o que nunca vai, e os dados pessoais`)
      assert.ok(lido.includes(l.privacidadeHistorico), `${idioma} ${provedor}: o que vai do histórico`)
    }
    // A frase geral não promete mais que o histórico nunca vai; a do
    // histórico diz o que vai e onde se desliga. Que dado pessoal pode ir está
    // na frase da limpeza.
    assert.ok(!l.privacidadeOQue.toLowerCase().includes(historico), `${idioma}: ${l.privacidadeOQue}`)
    assert.ok(l.privacidadeHistorico.includes(termo), idioma)
    assert.ok(l.privacidadeHistorico.toLowerCase().includes(historico), idioma)
    assert.ok(l.privacidadeHistorico.includes('Content-Type'), idioma)
    assert.ok(l.privacidadeHistorico.includes('3'), `${idioma}: até 3`)
    assert.ok(l.privacidadeHistorico.includes(t().ia.geracao.contexto), `${idioma}: onde se desliga`)
  }
  const pessoais = { 'pt-BR': 'dados pessoais', en: 'personal data', es: 'datos personales' } as const
  for (const idioma of IDIOMAS) {
    assert.ok(i18n.textosDe(idioma).ia.aba.privacidadeLimpeza.toLowerCase().includes(pessoais[idioma]), idioma)
  }
})

test('o que vai para a IA: só o das requisições selecionadas, com as descrições e o console, e a prévia dita nos quatro provedores', () => {
  const termos = {
    'pt-BR': { selecionadas: 'requisições selecionadas', oQue: ['descrições', 'console'], previa: 'prévia mostra antes' },
    en: { selecionadas: 'selected requests', oQue: ['descriptions', 'console'], previa: 'preview first shows' },
    es: { selecionadas: 'solicitudes seleccionadas', oQue: ['descripciones', 'consola'], previa: 'vista previa muestra antes' },
  } as const
  for (const idioma of IDIOMAS) {
    const l = i18n.textosDe(idioma).ia.aba
    const { selecionadas, oQue, previa } = termos[idioma]
    assert.ok(l.privacidadeHistorico.includes(selecionadas), `${idioma}: ${l.privacidadeHistorico}`)
    for (const termo of oQue) assert.ok(l.privacidadeOQue.includes(termo), `${idioma}: ${l.privacidadeOQue}`)
    for (const quando of [l.privacidadeQuando, l.privacidadeQuandoLocal, l.privacidadeQuandoForaDaMaquina]) {
      assert.ok(quando('X').includes(previa), `${idioma}: ${quando('X')}`)
    }
  }
})

test('não cabe na janela: o botão fala dos corpos das respostas (as dos exemplos e as recebidas), nos três idiomas', () => {
  const corpos = { 'pt-BR': 'os corpos das respostas', en: 'the response bodies', es: 'los cuerpos de las respuestas' } as const
  for (const idioma of IDIOMAS) {
    const g = i18n.textosDe(idioma).ia.geracao
    assert.ok(g.tirarCorposDosExemplos.includes(corpos[idioma]), `${idioma}: ${g.tirarCorposDosExemplos}`)
  }
})
