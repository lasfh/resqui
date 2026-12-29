// Interações da aba IA via desenho raso (tests/lib/raso.ts) com fetch falso:
// limpeza do teste ao mudar configuração, validação do token, avisos e erros.
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, afterEach, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { toast } from 'sonner'
import { createServer, type ViteDevServer } from 'vite'
import type * as I18n from '../../src/i18n/index.ts'
import type { AIModelList, AIStatus, ProvedorDaIA } from '../../src/lib/ia-types.ts'
import { achar, comTexto, doComponente, elementos, montar, textoDe } from '../lib/raso.ts'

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

// --- o servidor de mentira ---

type Resposta = { status?: number; corpo: unknown }
/** O que cada rota responde, por "MÉTODO /caminho" (sem a query). */
let rotas: Record<string, () => Resposta | Promise<Resposta>> = {}
const pedidos: string[] = []
const fetchDeVerdade = globalThis.fetch

const fetchFalso = (async (url: string, init?: RequestInit) => {
  const rota = `${init?.method ?? 'GET'} ${url.replace(/^\/api/, '').replace(/\?.*$/, '')}`
  pedidos.push(rota)
  const { status = 200, corpo } = (await rotas[rota]?.()) ?? { status: 404, corpo: {} }
  return new Response(JSON.stringify(corpo), { status, headers: { 'content-type': 'application/json' } })
}) as typeof fetch

const esvaziar = () => new Promise((r) => setTimeout(r, 20))

// --- o Vite do projeto ---

const WEB = fileURLToPath(new URL('../..', import.meta.url))
const cache = mkdtempSync(join(tmpdir(), 'resqui-ia-provedores-ligacoes-vite-'))
let vite: ViteDevServer
let i18n: typeof I18n
let AISettings: (props: Record<string, unknown>) => unknown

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
  AISettings = (await vite.ssrLoadModule('/src/components/settings/ai-settings.tsx')).AISettings
  globalThis.fetch = fetchFalso
})

beforeEach(() => {
  pedidos.length = 0
  rotas = {
    'GET /ai': () => ({ corpo: atual }),
    'GET /ai/models': () => ({ corpo: listaDe(atual.provider!) }),
    'POST /ai/test': () => ({ corpo: { ok: true } }),
  }
})

afterEach(() => i18n.definirIdioma('pt-BR'))

after(async () => {
  globalThis.fetch = fetchDeVerdade
  await vite?.close()
  rmSync(cache, { recursive: true, force: true })
})

const t = () => i18n.textosDe(i18n.idiomaAtual())
const l = () => t().ia.aba

// --- dados ---

const LOCAL = 'http://127.0.0.1:1234'

function statusDe(provider: ProvedorDaIA, campos: Partial<AIStatus> = {}): AIStatus {
  const local = provider === 'lmstudio' || provider === 'ollama'
  return {
    provider,
    credential: local ? { source: 'not-needed' } : { source: 'saved', hint: '…abcd' },
    model: 'um-modelo',
    effort: local ? '' : 'medium',
    testEndpoint: false,
    effortSupported: !local,
    local,
    ...(local ? { baseURL: LOCAL, endpoint: LOCAL, destination: 'this-machine' as const } : {}),
    ...campos,
  }
}

const listaDe = (provider: ProvedorDaIA): AIModelList => ({
  provider,
  live: true,
  models: [{ id: 'um-modelo', name: 'Um modelo' }],
})

/** O que o servidor tem agora; `GET /ai` o devolve. */
let atual: AIStatus

/** A aba montada, com a primeira leitura já feita. */
async function abrir(status: AIStatus) {
  atual = status
  const instancia = montar(AISettings)
  const tela = {
    /** Desenha, roda os efeitos e espera os pedidos, até nada mais mudar. */
    async assentar() {
      do {
        instancia.desenhar({})
        instancia.efeitos()
        await esvaziar()
      } while (instancia.mudancas > 0)
      return instancia.desenhar({})
    },
    agora: () => instancia.desenhar({}),
    async clicar(rotulo: string) {
      ;(comTexto(instancia.desenhar({}), rotulo).props.onClick as () => void)()
      return tela.assentar()
    },
    /** O Atualizar mora na ação do bloco, fora dos filhos dele. */
    async atualizar() {
      const acoes = elementos(instancia.desenhar({})).map((e) => e.props.action)
      ;(comTexto(acoes, t().comum.acoes.atualizar).props.onClick as () => void)()
      return tela.assentar()
    },
    /** Digita no campo da chave: ele não é controlado, e o valor mora no elemento. */
    digitarChave(valor: string) {
      const campo = peloId(instancia.desenhar({}), 'ia-chave')
      ;(campo.props.ref as { current: unknown }).current = { value: valor }
      ;(campo.props.onChange as (e: unknown) => void)({ target: { value: valor } })
    },
    /** Envia o formulário que tem o campo de id dado. */
    async enviar(id: string) {
      const form = achar(
        instancia.desenhar({}),
        (e) => e.type === 'form' && elementos(e).some((f) => f.props.id === id),
        `o formulário de #${id}`,
      )
      ;(form.props.onSubmit as (e: unknown) => void)({ preventDefault() {} })
      return tela.assentar()
    },
  }
  await tela.assentar()
  return tela
}

const peloId = (arvore: unknown, id: string) => achar(arvore, (e) => e.props.id === id, `#${id}`)
const temId = (arvore: unknown, id: string) => elementos(arvore).some((e) => e.props.id === id)
/** O botão que envia o formulário da chave (ou do token). */
const botaoSalvar = (arvore: unknown, rotulo: string) =>
  achar(arvore, (e) => e.props.type === 'submit' && textoDe(e).trim() === rotulo, `"${rotulo}"`)

/** Os toasts que `fazer` causou: os títulos. */
async function toastsDe(fazer: () => Promise<unknown>) {
  const antes = new Set(toast.getHistory().map((x) => x.id))
  await fazer()
  return toast
    .getHistory()
    .filter((x) => !antes.has(x.id))
    .map((x) => (x as { title?: unknown }).title)
}

// --- o resultado do teste ---

test('o resultado do teste some ao atualizar com o provedor trocado por fora, e o "Salvar token" nasce desligado', async () => {
  const tela = await abrir(statusDe('openai'))
  let arvore = await tela.clicar(l().testar)
  assert.ok(textoDe(arvore).includes(l().conexaoOk))
  tela.digitarChave('sk-pela-metade')
  assert.equal(botaoSalvar(tela.agora(), l().salvarChave).props.disabled, false)

  // Outra janela do Resqui trocou o provedor.
  atual = statusDe('lmstudio')
  arvore = await tela.atualizar()
  assert.ok(temId(arvore, 'ia-endereco'), 'a aba já é a do LM Studio')
  assert.ok(!textoDe(arvore).includes(l().conexaoOk), 'o LM Studio não foi testado')
  assert.equal(botaoSalvar(arvore, l().salvarToken).props.disabled, true, 'o campo do token está vazio')
})

test('o resultado do teste some ao atualizar com o mesmo provedor, e o que se digitou fica', async () => {
  const tela = await abrir(statusDe('openai'))
  await tela.clicar(l().testar)
  tela.digitarChave('sk-pela-metade')
  const arvore = await tela.atualizar()
  assert.ok(!textoDe(arvore).includes(l().conexaoOk), 'a chave pode ter mudado por fora')
  assert.equal(botaoSalvar(arvore, l().salvarChave).props.disabled, false)
})

test('trocar de provedor no meio de um teste descarta o resultado que chega depois', async () => {
  const tela = await abrir(statusDe('openai'))
  let responder!: () => void
  rotas['POST /ai/test'] = () => new Promise<Resposta>((r) => (responder = () => r({ corpo: { ok: true } })))
  rotas['PUT /ai'] = () => ({ corpo: (atual = statusDe('anthropic')) })
  let arvore = await tela.clicar(l().testar)
  assert.ok(textoDe(arvore).includes(l().testando))

  ;(doComponente(arvore, 'SeletorDeProvedor').props.onEscolher as (p: ProvedorDaIA) => void)('anthropic')
  arvore = await tela.assentar()
  assert.ok(!textoDe(arvore).includes(l().testando), 'o teste era do provedor anterior')
  responder()
  arvore = await tela.assentar()
  assert.ok(!textoDe(arvore).includes(l().conexaoOk), 'a Anthropic não foi testada')
})

// --- os avisos ---

test('salvar e remover a chave, e salvar o endereço, não mandam aviso: a seção mostra o estado novo', async () => {
  const semChave = statusDe('openai', { credential: { source: 'none' } })
  const tela = await abrir(semChave)
  rotas['PUT /ai/key'] = () => ({ corpo: (atual = statusDe('openai')) })
  rotas['DELETE /ai/key'] = () => ({ corpo: (atual = semChave) })
  const avisos = await toastsDe(async () => {
    tela.digitarChave('sk-nova')
    let arvore = await tela.enviar('ia-chave')
    assert.equal(botaoSalvar(arvore, l().salvarChave).props.disabled, true, 'o campo esvaziou')
    assert.deepEqual(doComponente(arvore, 'FonteDaCredencial').props.credencial, atual.credential)
    await tela.clicar(l().removerChave)
    arvore = await tela.clicar(t().comum.acoes.remover)
    assert.deepEqual(doComponente(arvore, 'FonteDaCredencial').props.credencial, semChave.credential)
  })
  assert.deepEqual(avisos, [])
  assert.ok(pedidos.includes('PUT /ai/key') && pedidos.includes('DELETE /ai/key'))

  const local = await abrir(statusDe('lmstudio'))
  const outro = 'http://127.0.0.1:4321'
  rotas['PUT /ai'] = () => ({ corpo: (atual = statusDe('lmstudio', { baseURL: outro, endpoint: outro })) })
  assert.deepEqual(await toastsDe(() => local.enviar('ia-endereco')), [])
  assert.equal(peloId(local.agora(), 'ia-endereco').props.value, outro)
})

test('trocar o endereço com token salvo avisa, uma vez, que o token foi removido', async () => {
  const tela = await abrir(statusDe('lmstudio', { credential: { source: 'saved', hint: '…tk42' } }))
  const outro = 'http://127.0.0.1:4321'
  rotas['PUT /ai'] = () => ({
    corpo: { ...(atual = statusDe('lmstudio', { baseURL: outro, endpoint: outro })), tokenRemoved: true },
  })
  assert.deepEqual(await toastsDe(() => tela.enviar('ia-endereco')), [l().tokenRemovidoPeloEndereco])
})

// --- a leitura que falha ---

test('a leitura que falha diz o que falhou e, embaixo, a causa; o próximo estado lido a tira da tela', async () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    i18n.definirIdioma(idioma)
    const tela = await abrir(statusDe('openai'))
    const lerBem = rotas['GET /ai']
    rotas['GET /ai'] = () => ({ status: 500, corpo: { error: 'o banco não respondeu' } })
    const caixa = (arvore: unknown) =>
      textoDe(achar(arvore, (e) => e.props.role === 'status' && String(e.props.className).includes('border'), 'a caixa'))
    assert.equal(caixa(await tela.atualizar()).trim(), `${l().erroAoCarregar}O banco não respondeu.`, idioma)

    // Uma chave salva traz o estado de agora: o erro da leitura não fica por cima dele.
    rotas['PUT /ai/key'] = () => ({ corpo: atual })
    tela.digitarChave('sk-nova')
    assert.ok(!caixa(await tela.enviar('ia-chave')).includes(l().erroAoCarregar), idioma)
    rotas['GET /ai'] = lerBem
  }
})
