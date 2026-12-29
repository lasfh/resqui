// Protocolo de incorporação (src/lib/incorporacao.ts): a parte pura
// (mensagem, tema inicial, clique) e o lado DOM com uma janela de mentira —
// dentro e fora da moldura.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { detectarIdioma } from '../src/i18n/index.ts'
import {
  aplicarPaletaDoHost,
  colecaoDaUrl,
  corCssValida,
  emMoldura,
  idDeColecaoValido,
  idiomaDaUrl,
  idiomaInicialDoHost,
  lerComandoDoHost,
  ligarIncorporacao,
  mudancasValidas,
  paletaDoHostValida,
  temaDaUrl,
  temaInicialDoHost,
  urlDoClique,
  urlParaAbrirFora,
  type JanelaComEventos,
  type MensagemDaPagina,
  type PaletaDoHost,
} from '../src/lib/incorporacao.ts'

const BASE = 'http://127.0.0.1:53211/'

test('incorporação: só há moldura quando o pai é outra janela', () => {
  const topo = { parent: null as unknown, location: { href: BASE } }
  topo.parent = topo
  assert.equal(emMoldura(topo), false)
  assert.equal(emMoldura({ parent: {}, location: { href: BASE } }), true)
  // O render dos testes não tem pai nenhum: não é moldura.
  assert.equal(emMoldura({ parent: undefined, location: { href: BASE } }), false)
  assert.equal(emMoldura(undefined), false)
})

test('incorporação: só vale mensagem da janela-pai com a marca do hospedeiro', () => {
  const pai = {}
  const de = (data: unknown, source: unknown = pai) => lerComandoDoHost({ source, data }, pai)
  assert.deepEqual(de({ source: 'resqui-host', type: 'theme', value: 'dark' }), { tipo: 'tema', tema: 'dark' })
  assert.deepEqual(de({ source: 'resqui-host', type: 'theme', value: 'light' }), { tipo: 'tema', tema: 'light' })
  assert.deepEqual(de({ source: 'resqui-host', type: 'reload' }), { tipo: 'recarregar' })
  assert.deepEqual(de({ source: 'resqui-host', type: 'hello' }), { tipo: 'apresentacao' })
  assert.deepEqual(de({ source: 'resqui-host', type: 'auth', token: 'sessao-efemera' }), {
    tipo: 'autenticar',
    token: 'sessao-efemera',
  })
  assert.equal(de({ source: 'resqui-host', type: 'auth', token: '' }), null)
  assert.equal(de({ source: 'resqui-host', type: 'auth', token: 'a'.repeat(513) }), null)
  // Outra janela (outra moldura, quem abriu esta aba) não manda.
  assert.equal(de({ source: 'resqui-host', type: 'reload' }, {}), null)
  assert.equal(de({ source: 'resqui-host', type: 'auth', token: 'roubado' }, {}), null)
  assert.equal(de({ source: 'resqui-host', type: 'reload' }, null), null)
  // Sem a marca, com outra marca, ou fora do formato.
  for (const ruim of [
    { type: 'reload' },
    { source: 'resqui', type: 'reload' },
    { source: 'resqui-host', type: 'theme', value: 'azul' },
    { source: 'resqui-host', type: 'theme' },
    { source: 'resqui-host', type: 'open-external', url: BASE },
    'reload',
    null,
    ['resqui-host'],
  ]) {
    assert.equal(de(ruim), null, JSON.stringify(ruim))
  }
  // Fora de moldura o pai é a própria janela; sem pai, nada vale.
  assert.equal(lerComandoDoHost({ source: undefined, data: { source: 'resqui-host', type: 'reload' } }, undefined), null)
})

test('incorporação: tema inicial do endereço, só dentro da moldura', () => {
  assert.equal(temaDaUrl('http://127.0.0.1:1/?theme=dark'), 'dark')
  assert.equal(temaDaUrl('http://127.0.0.1:1/?theme=light#/op/listar'), 'light')
  assert.equal(temaDaUrl('http://127.0.0.1:1/?theme=Dark'), null)
  assert.equal(temaDaUrl('http://127.0.0.1:1/'), null)
  assert.equal(temaDaUrl('não é url'), null)
  const dentro = { parent: {}, location: { href: 'http://127.0.0.1:1/?theme=dark' } }
  assert.equal(temaInicialDoHost(dentro), 'dark')
  const fora = { parent: null as unknown, location: { href: 'http://127.0.0.1:1/?theme=dark' } }
  fora.parent = fora
  assert.equal(temaInicialDoHost(fora), null)
})

test('incorporação: idioma inicial do endereço, só dentro da moldura', () => {
  assert.equal(idiomaDaUrl('http://127.0.0.1:1/?lang=en'), 'en')
  assert.equal(idiomaDaUrl('http://127.0.0.1:1/?theme=dark&lang=pt-BR#/colecoes'), 'pt-BR')
  // Vem como veio: o casamento com os idiomas é de quem os conhece.
  assert.equal(idiomaDaUrl('http://127.0.0.1:1/?lang=ja'), 'ja')
  assert.equal(idiomaDaUrl('http://127.0.0.1:1/?lang='), null)
  assert.equal(idiomaDaUrl('http://127.0.0.1:1/?lang=%20'), null)
  assert.equal(idiomaDaUrl('http://127.0.0.1:1/'), null)
  assert.equal(idiomaDaUrl('não é url'), null)
  const dentro = { parent: {}, location: { href: 'http://127.0.0.1:1/?lang=en' } }
  assert.equal(idiomaInicialDoHost(dentro), 'en')
  const fora = { parent: null as unknown, location: { href: 'http://127.0.0.1:1/?lang=en' } }
  fora.parent = fora
  assert.equal(idiomaInicialDoHost(fora), null)
  assert.equal(idiomaInicialDoHost(undefined), null)
})

test('incorporação: o ?lang= decide o idioma da aplicação com a regra de toda a aplicação', () => {
  // A conta de main.tsx: iniciarIdioma(idiomaInicialDoHost(window)), com o
  // sistema (o navegador, dentro do webview) em português e o editor em inglês.
  const sistema = ['pt-BR', 'pt']
  const janela = (dentro: boolean, href: string) => {
    const j = { parent: {} as unknown, location: { href } }
    if (!dentro) j.parent = j
    return j
  }
  const idioma = (dentro: boolean, href: string, salvo: string | null) =>
    detectarIdioma(sistema, salvo, idiomaInicialDoHost(janela(dentro, href)))
  // Na moldura, sem escolha guardada: o do editor.
  assert.equal(idioma(true, 'http://127.0.0.1:1/?theme=dark&lang=en', null), 'en')
  assert.equal(idioma(true, 'http://127.0.0.1:1/?lang=es-MX', null), 'es')
  assert.equal(idioma(true, 'http://127.0.0.1:1/?lang=ja', null), 'en')
  // Na moldura, com escolha guardada: a escolha.
  assert.equal(idioma(true, 'http://127.0.0.1:1/?lang=en', 'es'), 'es')
  // Na moldura sem ?lang=: o navegador, como sempre.
  assert.equal(idioma(true, 'http://127.0.0.1:1/?theme=dark', null), 'pt-BR')
  // Fora da moldura o parâmetro não vale, com ou sem escolha guardada.
  assert.equal(idioma(false, 'http://127.0.0.1:1/?lang=en', null), 'pt-BR')
  assert.equal(idioma(false, 'http://127.0.0.1:1/?lang=en', 'es'), 'es')
})

test('incorporação: só http e https vão ao pai', () => {
  assert.equal(urlParaAbrirFora('https://exemplo.test/a', BASE), 'https://exemplo.test/a')
  assert.equal(urlParaAbrirFora('../x', BASE), 'http://127.0.0.1:53211/x')
  for (const ruim of ['javascript:alert(1)', 'mailto:a@exemplo.test', 'data:text/html,x', 'blob:http://127.0.0.1/x', 'http://[']) {
    assert.equal(urlParaAbrirFora(ruim, BASE), null, ruim)
  }
})

test('incorporação: o clique que abriria outra janela vira pedido ao pai', () => {
  const ancora = (target: string, href = 'https://exemplo.test/', download = false) => ({ href, target, download })
  const clique = (a: ReturnType<typeof ancora> | null, extra: { jaTratado?: boolean; botao?: number } = {}) =>
    urlDoClique({ jaTratado: extra.jaTratado ?? false, botao: extra.botao ?? 0, ancora: a }, BASE)
  assert.equal(clique(ancora('_blank')), 'https://exemplo.test/')
  assert.equal(clique(ancora('_BLANK')), 'https://exemplo.test/')
  assert.equal(clique(ancora('outra-janela')), 'https://exemplo.test/')
  // Link que fica na página, ou que alguém já tratou, segue o caminho normal.
  for (const destino of ['', '_self', '_parent', '_top']) assert.equal(clique(ancora(destino)), null, destino)
  assert.equal(clique(ancora('_blank'), { jaTratado: true }), null)
  assert.equal(clique(ancora('_blank'), { botao: 1 }), null)
  assert.equal(clique(null), null)
  // Download (o "baixar o corpo") e esquema que não é http ficam com o navegador.
  assert.equal(clique(ancora('_blank', 'https://exemplo.test/', true)), null)
  assert.equal(clique(ancora('_blank', 'mailto:a@exemplo.test')), null)
  assert.equal(clique(ancora('_blank', 'javascript:alert(1)')), null)
})

/** Uma janela de mentira com pai, ouvintes e o registro do que foi postado. */
function janelaDeMentira(dentro: boolean, href = `${BASE}?theme=light`) {
  const postadas: { mensagem: MensagemDaPagina; destino: string }[] = []
  const pai = { postMessage: (mensagem: MensagemDaPagina, destino: string) => postadas.push({ mensagem, destino }) }
  const mensagens = new Set<(e: MessageEvent) => void>()
  const cliques = new Set<(e: MouseEvent) => void>()
  const janela: JanelaComEventos = {
    parent: pai,
    location: { href },
    addEventListener: (_tipo, o) => mensagens.add(o),
    removeEventListener: (_tipo, o) => mensagens.delete(o),
    document: {
      addEventListener: (_tipo, o) => cliques.add(o),
      removeEventListener: (_tipo, o) => cliques.delete(o),
    },
  }
  if (!dentro) janela.parent = janela
  const receber = (data: unknown, source: unknown = pai) => {
    for (const o of mensagens) o({ data, source } as MessageEvent)
  }
  /** Um clique numa âncora; devolve se a página cancelou a navegação. */
  const clicar = (atributos: Record<string, string>) => {
    let cancelado = false
    const a = {
      getAttribute: (n: string) => atributos[n] ?? null,
      hasAttribute: (n: string) => n in atributos,
    }
    const evento = {
      defaultPrevented: false,
      button: 0,
      target: { closest: () => a },
      preventDefault: () => (cancelado = true),
    }
    for (const o of cliques) o(evento as unknown as MouseEvent)
    return cancelado
  }
  return { janela, postadas, mensagens, cliques, receber, clicar }
}

test('incorporação: fora da moldura nada liga', () => {
  const m = janelaDeMentira(false)
  const inc = ligarIncorporacao(m.janela, 'docs')
  assert.equal(inc.ativa, false)
  assert.equal(inc.temaInicial, null)
  assert.equal(m.mensagens.size + m.cliques.size, 0)
  inc.avisarPronto()
  assert.equal(inc.abrirFora('https://exemplo.test/'), false)
  assert.equal(m.clicar({ href: 'https://exemplo.test/', target: '_blank' }), false)
  assert.deepEqual(m.postadas, [])
})

test('incorporação: dentro da moldura avisa pronto uma vez, pede links e ouve o pai', () => {
  const m = janelaDeMentira(true)
  const inc = ligarIncorporacao(m.janela, 'docs')
  assert.equal(inc.ativa, true)
  assert.equal(inc.temaInicial, 'light')

  inc.avisarPronto()
  inc.avisarPronto()
  assert.deepEqual(m.postadas, [{ mensagem: { source: 'resqui', type: 'ready', page: 'docs' }, destino: '*' }])

  // O pai responde ao ready se apresentando; só então os links vão a ele.
  m.receber({ source: 'resqui-host', type: 'hello' })

  // Link para outra janela: a página cancela e pede ao pai.
  assert.equal(m.clicar({ href: 'https://exemplo.test/termos', target: '_blank' }), true)
  // Link da própria página: segue normal, sem mensagem.
  assert.equal(m.clicar({ href: '#/op/listar' }), false)
  // window.open do app passa por abrirFora.
  assert.equal(inc.abrirFora('https://login.exemplo.test/autorizar?x=1'), true)
  assert.equal(inc.abrirFora('javascript:alert(1)'), false)
  assert.deepEqual(
    m.postadas.slice(1).map((p) => p.mensagem),
    [
      { source: 'resqui', type: 'open-external', url: 'https://exemplo.test/termos' },
      { source: 'resqui', type: 'open-external', url: 'https://login.exemplo.test/autorizar?x=1' },
    ],
  )

  const temas: string[] = []
  let recargas = 0
  const pararTema = inc.aoTema((t) => temas.push(t))
  inc.aoRecarregar(() => recargas++)
  m.receber({ source: 'resqui-host', type: 'theme', value: 'dark' })
  m.receber({ source: 'resqui-host', type: 'reload' })
  // De outra janela, ou sem a marca, não vale.
  m.receber({ source: 'resqui-host', type: 'theme', value: 'light' }, {})
  m.receber({ source: 'outro', type: 'reload' })
  assert.deepEqual(temas, ['dark'])
  assert.equal(recargas, 1)

  pararTema()
  m.receber({ source: 'resqui-host', type: 'theme', value: 'light' })
  assert.deepEqual(temas, ['dark'])

  inc.desligar()
  assert.equal(m.mensagens.size + m.cliques.size, 0)
})

test('incorporação: numa moldura que não fala o protocolo os links ficam com o navegador', () => {
  // Uma moldura que não responde ao ready não fala o protocolo: desviar o link
  // para ela deixaria o link morto.
  const m = janelaDeMentira(true)
  const inc = ligarIncorporacao(m.janela, 'docs')
  inc.avisarPronto()
  assert.equal(m.clicar({ href: 'https://exemplo.test/termos', target: '_blank' }), false)
  assert.equal(inc.abrirFora('https://login.exemplo.test/autorizar'), false)
  // Mensagem de outra janela com a marca não conta como apresentação.
  m.receber({ source: 'resqui-host', type: 'hello' }, {})
  assert.equal(m.clicar({ href: 'https://exemplo.test/termos', target: '_blank' }), false)
  assert.deepEqual(m.postadas.map((p) => p.mensagem.type), ['ready'])
  // Qualquer comando válido do pai também prova que ele fala o protocolo.
  m.receber({ source: 'resqui-host', type: 'theme', value: 'dark' })
  assert.equal(m.clicar({ href: 'https://exemplo.test/termos', target: '_blank' }), true)
})

test('incorporação: o aviso de pronto diz qual página é', () => {
  const m = janelaDeMentira(true, 'http://127.0.0.1:53211/?theme=dark')
  const inc = ligarIncorporacao(m.janela, 'app')
  assert.equal(inc.temaInicial, 'dark')
  inc.avisarPronto()
  assert.deepEqual(m.postadas[0].mensagem, { source: 'resqui', type: 'ready', page: 'app' })
})

// --- Coleção sincronizada --------------------------------------------------------

const ID = '0f3c9a1b2d4e5f60718293a4b5c6d7e8'

test('incorporação: open-collection e collection-changed trazem o id, conferido pela forma', () => {
  const pai = {}
  const de = (data: unknown) => lerComandoDoHost({ source: pai, data }, pai)
  assert.deepEqual(de({ source: 'resqui-host', type: 'open-collection', id: ID }), { tipo: 'abrir-colecao', id: ID })
  assert.deepEqual(de({ source: 'resqui-host', type: 'collection-changed', id: ID }), {
    tipo: 'colecao-mudou',
    id: ID,
    mudancas: null,
  })
  // As contagens da sincronização vêm junto quando são válidas.
  assert.deepEqual(
    de({ source: 'resqui-host', type: 'collection-changed', id: ID, changes: { added: 1, updated: 2, removed: 0 } }),
    { tipo: 'colecao-mudou', id: ID, mudancas: { added: 1, updated: 2, removed: 0 } },
  )
  // Inválidas: a mudança vale do mesmo jeito, só sem as contagens.
  assert.deepEqual(
    de({ source: 'resqui-host', type: 'collection-changed', id: ID, changes: { added: -1, updated: 2, removed: 0 } }),
    { tipo: 'colecao-mudou', id: ID, mudancas: null },
  )
  // Id ausente, vazio, de outro tipo ou com o que mudaria a rota chamada.
  for (const id of [undefined, '', 42, null, ['x'], '../workspace', 'a/b', 'a?b=1', 'a.b', 'x'.repeat(129), 'ç']) {
    assert.equal(de({ source: 'resqui-host', type: 'open-collection', id }), null, String(id))
    assert.equal(de({ source: 'resqui-host', type: 'collection-changed', id }), null, String(id))
  }
  // Sem a marca do hospedeiro, ou de outra janela, não vale.
  assert.equal(de({ source: 'resqui', type: 'open-collection', id: ID }), null)
  assert.equal(lerComandoDoHost({ source: {}, data: { source: 'resqui-host', type: 'open-collection', id: ID } }, pai), null)
  // Tipo desconhecido continua ignorado.
  assert.equal(de({ source: 'resqui-host', type: 'delete-collection', id: ID }), null)
  assert.equal(de({ source: 'resqui-host', type: 'open-collections', id: ID }), null)
})

test('incorporação: mudancasValidas só aceita as três contagens inteiras, finitas e não negativas', () => {
  assert.deepEqual(mudancasValidas({ added: 0, updated: 0, removed: 0 }), { added: 0, updated: 0, removed: 0 })
  // Campo a mais é ignorado, e não passa adiante.
  assert.deepEqual(mudancasValidas({ added: 3, updated: 1, removed: 2, total: 9 }), { added: 3, updated: 1, removed: 2 })
  for (const ruim of [
    undefined,
    null,
    'x',
    7,
    [1, 2, 3],
    {},
    { added: 1, updated: 1 },
    { added: 1.5, updated: 0, removed: 0 },
    { added: -1, updated: 0, removed: 0 },
    { added: Number.NaN, updated: 0, removed: 0 },
    { added: Number.POSITIVE_INFINITY, updated: 0, removed: 0 },
    { added: '1', updated: 0, removed: 0 },
    { added: 2 ** 60, updated: 0, removed: 0 },
  ]) {
    assert.equal(mudancasValidas(ruim), null, JSON.stringify(ruim))
  }
})

test('incorporação: idDeColecaoValido aceita a forma dos ids do servidor', () => {
  assert.equal(idDeColecaoValido(ID), true)
  assert.equal(idDeColecaoValido('col_1-A'), true)
  assert.equal(idDeColecaoValido(''), false)
  assert.equal(idDeColecaoValido('%2e%2e'), false)
  assert.equal(idDeColecaoValido(7), false)
})

test('incorporação: ?collection= só dentro da moldura e só com id válido', () => {
  assert.equal(colecaoDaUrl(`http://127.0.0.1:1/?theme=dark&lang=en&collection=${ID}`), ID)
  assert.equal(colecaoDaUrl('http://127.0.0.1:1/?collection='), null)
  assert.equal(colecaoDaUrl('http://127.0.0.1:1/?collection=..%2Fworkspace'), null)
  assert.equal(colecaoDaUrl('http://127.0.0.1:1/'), null)
  assert.equal(colecaoDaUrl('não é url'), null)

  // O lado DOM — o que a aplicação lê — expõe o valor só dentro da moldura.
  assert.equal(ligarIncorporacao(janelaDeMentira(true, `http://127.0.0.1:1/?collection=${ID}`).janela, 'app').colecaoInicial, ID)
  assert.equal(ligarIncorporacao(janelaDeMentira(false, `http://127.0.0.1:1/?collection=${ID}`).janela, 'app').colecaoInicial, null)
})

test('incorporação: os comandos da coleção chegam aos ouvintes, e o de abrir não se perde', () => {
  const m = janelaDeMentira(true, 'http://127.0.0.1:53211/')
  const inc = ligarIncorporacao(m.janela, 'app')

  // O pai entrega o pedido de abrir no ready; se a aplicação ainda não se
  // inscreveu, o último pedido espera por ela.
  m.receber({ source: 'resqui-host', type: 'open-collection', id: 'antigo' })
  m.receber({ source: 'resqui-host', type: 'open-collection', id: ID })
  const abertas: string[] = []
  const mudadas: string[] = []
  const contagens: unknown[] = []
  const pararAbrir = inc.aoAbrirColecao((id) => abertas.push(id))
  inc.aoColecaoMudou((id, mudancas) => {
    mudadas.push(id)
    contagens.push(mudancas)
  })
  assert.deepEqual(abertas, [ID])

  m.receber({ source: 'resqui-host', type: 'collection-changed', id: ID, changes: { added: 0, updated: 2, removed: 1 } })
  m.receber({ source: 'resqui-host', type: 'open-collection', id: 'outra' })
  // Inválido ou de outra janela: nada.
  m.receber({ source: 'resqui-host', type: 'collection-changed', id: '../x' })
  m.receber({ source: 'resqui-host', type: 'collection-changed', id: ID }, {})
  assert.deepEqual(mudadas, [ID])
  assert.deepEqual(contagens, [{ added: 0, updated: 2, removed: 1 }])
  assert.deepEqual(abertas, [ID, 'outra'])

  pararAbrir()
  m.receber({ source: 'resqui-host', type: 'open-collection', id: 'depois' })
  assert.deepEqual(abertas, [ID, 'outra'])
  inc.desligar()
  m.receber({ source: 'resqui-host', type: 'collection-changed', id: ID })
  assert.deepEqual(mudadas, [ID])

  // Fora da moldura: inscrever não faz nada e não quebra.
  const fora = ligarIncorporacao(janelaDeMentira(false).janela, 'app')
  fora.aoAbrirColecao(() => assert.fail('fora da moldura não há pedido'))()
  fora.aoColecaoMudou(() => assert.fail('fora da moldura não há pedido'))()
})

test('incorporação: collections-changed vai ao pai só dentro da moldura e depois do hello', () => {
  const m = janelaDeMentira(true, 'http://127.0.0.1:53211/')
  const inc = ligarIncorporacao(m.janela, 'app')
  inc.avisarPronto()
  // Antes de o pai se apresentar, o aviso não tem quem o atenda.
  inc.avisarColecoesMudaram()
  assert.deepEqual(m.postadas.map((p) => p.mensagem.type), ['ready'])
  m.receber({ source: 'resqui-host', type: 'hello' })
  inc.avisarColecoesMudaram()
  assert.deepEqual(m.postadas.slice(1), [{ mensagem: { source: 'resqui', type: 'collections-changed' }, destino: '*' }])

  // Fora da moldura: nada vai a ninguém.
  const fora = janelaDeMentira(false)
  ligarIncorporacao(fora.janela, 'app').avisarColecoesMudaram()
  assert.deepEqual(fora.postadas, [])
})

test('incorporação: corCssValida e paletaDoHostValida filtram tokens e cores seguras', () => {
  for (const boa of ['#fff', '#1e1e1e', '#1e1e1eff', 'rgb(30, 30, 30)', 'rgba(30, 30, 30, 0.9)', 'hsl(220 15% 20%)', 'oklch(0.2 0.02 260)']) {
    assert.equal(corCssValida(boa), true, boa)
  }
  for (const ruim of ['', 'transparent', 'rgba(0, 0, 0, 0)', '#0000', '#00000000', 'var(--x)', 'url(https://x)', 'red; color: blue', 'rgb(1,2,3);', '#12', 'a'.repeat(81), 42]) {
    assert.equal(corCssValida(ruim), false, String(ruim))
  }
  assert.deepEqual(
    paletaDoHostValida({
      '--background': ' #282a36 ',
      '--primary': '#bd93f9',
      '--token-desconhecido': '#ffffff',
      '--border': 'transparent',
      '--ring': 'var(--outro)',
    }),
    { '--background': '#282a36', '--primary': '#bd93f9' },
  )
  assert.equal(paletaDoHostValida({ '--token-desconhecido': '#ffffff' }), undefined)
  assert.equal(paletaDoHostValida([]), undefined)
  assert.equal(paletaDoHostValida(null), undefined)
})

test('incorporação: lerComandoDoHost, aoTema com temaPendente e aplicarPaletaDoHost', () => {
  const pai = {}
  assert.deepEqual(
    lerComandoDoHost(
      {
        source: pai,
        data: {
          source: 'resqui-host',
          type: 'theme',
          value: 'dark',
          tokens: { '--background': '#282a36', '--invalido': '#000' },
        },
      },
      pai,
    ),
    { tipo: 'tema', tema: 'dark', tokens: { '--background': '#282a36' } },
  )

  // Entrega temaPendente com tokens ao primeiro ouvinte que se inscrever.
  const m = janelaDeMentira(true, 'http://127.0.0.1:53211/?theme=dark')
  const inc = ligarIncorporacao(m.janela, 'app')
  m.receber({ source: 'resqui-host', type: 'theme', value: 'dark', tokens: { '--background': '#1e1e2e' } })
  const recebidos: { tema: string; tokens?: PaletaDoHost }[] = []
  inc.aoTema((tema, tokens) => recebidos.push({ tema, tokens }))
  assert.deepEqual(recebidos, [{ tema: 'dark', tokens: { '--background': '#1e1e2e' } }])

  // aplicarPaletaDoHost aplica novos tokens, remove obsoletos e limpa tudo sem paleta.
  const mapa = new Map<string, string>()
  const estilo = {
    setProperty: (k: string, v: string) => {
      mapa.set(k, v)
    },
    removeProperty: (k: string) => {
      mapa.delete(k)
    },
  }
  aplicarPaletaDoHost(estilo, { '--background': '#282a36', '--primary': '#bd93f9' })
  assert.equal(mapa.get('--background'), '#282a36')
  assert.equal(mapa.get('--primary'), '#bd93f9')

  aplicarPaletaDoHost(estilo, { '--background': '#1e1e1e' })
  assert.equal(mapa.get('--background'), '#1e1e1e')
  assert.equal(mapa.has('--primary'), false, 'token ausente na nova paleta é removido')

  aplicarPaletaDoHost(estilo, undefined)
  assert.equal(mapa.size, 0, 'sem paleta todos os overrides são limpos')
})
