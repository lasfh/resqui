/**
 * Protocolo de incorporação entre a página do Resqui e quem a emoldura num
 * <iframe> (a extensão do VS Code). Fora de moldura nada liga; dentro dela,
 * mensagens só valem quando vêm da janela-pai com `source: 'resqui-host'`, e
 * links só são desviados ao pai depois que ele se apresenta (`hello` ou outro
 * comando válido).
 *
 * Parâmetros iniciais da URL (ignorados fora da moldura):
 *   - `?theme=dark|light`: vence o tema guardado.
 *   - `?lang=<idioma>`: vence o idioma do navegador, mas não `resqui.idioma`.
 *   - `?collection=<id>` / `?request=<id>`: validados por `idDeColecaoValido`.
 *
 * Comandos contínuos do pai: `open-collection` e `collection-changed` (com
 * `changes` opcionais validadas por `mudancasValidas`). No sentido contrário,
 * a página emite `collections-changed` ao desvincular ou excluir uma coleção.
 * A parte pura fica separada do DOM para testes sem navegador.
 */

/** Qual das duas páginas está falando. */
export type PaginaIncorporada = 'app' | 'docs'

export type TemaDoHost = 'light' | 'dark'

/**
 * Tokens semânticos da interface que o hospedeiro (VS Code) pode sobrescrever.
 * Cores de domínio (verbos HTTP, status de resposta, realce de sintaxe) ficam
 * fora de propósito para preservar legibilidade em temas extremos.
 */
export const TOKENS_DE_TEMA_PERMITIDOS = [
  '--background',
  '--foreground',
  '--card',
  '--card-foreground',
  '--popover',
  '--popover-foreground',
  '--primary',
  '--primary-foreground',
  '--secondary',
  '--secondary-foreground',
  '--muted',
  '--muted-foreground',
  '--accent',
  '--accent-foreground',
  '--destructive',
  '--border',
  '--input',
  '--ring',
  '--sidebar',
  '--sidebar-foreground',
  '--sidebar-border',
] as const

export type TokenDeTemaPermitido = (typeof TOKENS_DE_TEMA_PERMITIDOS)[number]

/** Mapa validado de tokens semânticos vindos do tema ativo do editor. */
export type PaletaDoHost = Partial<Record<TokenDeTemaPermitido, string>>

const CONJUNTO_DE_TOKENS_DE_TEMA = new Set<string>(TOKENS_DE_TEMA_PERMITIDOS)
const REGEX_HEX_CSS = /^#(?:[0-9a-fA-F]{3,4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$/
const REGEX_FUNCAO_COR_CSS = /^(?:rgb|rgba|hsl|hsla|hwb|lab|lch|oklab|oklch|color)\([0-9a-zA-Z.,%\s/+-]+\)$/

/** Confere se o valor é uma cor CSS segura e opaca o bastante para uso como token. */
export function corCssValida(valor: unknown): valor is string {
  if (typeof valor !== 'string') return false
  const limpo = valor.trim()
  if (!limpo || limpo.length > 80) return false
  const compacto = limpo.toLowerCase().replace(/\s+/g, '')
  if (compacto === 'transparent' || compacto === 'rgba(0,0,0,0)' || compacto === '#0000' || compacto === '#00000000') {
    return false
  }
  return REGEX_HEX_CSS.test(limpo) || REGEX_FUNCAO_COR_CSS.test(limpo)
}

/** Filtra apenas tokens conhecidos com cores CSS válidas; undefined quando vazio ou inválido. */
export function paletaDoHostValida(valor: unknown): PaletaDoHost | undefined {
  if (!valor || typeof valor !== 'object' || Array.isArray(valor)) return undefined
  const entrada = valor as Record<string, unknown>
  const out: PaletaDoHost = {}
  let quantidade = 0
  for (const [chave, cor] of Object.entries(entrada)) {
    if (!CONJUNTO_DE_TOKENS_DE_TEMA.has(chave) || !corCssValida(cor)) continue
    out[chave as TokenDeTemaPermitido] = cor.trim()
    quantidade++
  }
  return quantidade > 0 ? out : undefined
}

/**
 * Aplica os tokens do hospedeiro no estilo inline da raiz, limpando antes
 * qualquer token ausente para não misturar sobras de um tema anterior.
 */
export function aplicarPaletaDoHost(
  estilo: { setProperty(k: string, v: string): void; removeProperty(k: string): void },
  tokens?: PaletaDoHost,
): void {
  for (const chave of TOKENS_DE_TEMA_PERMITIDOS) {
    const valor = tokens?.[chave]
    if (valor) estilo.setProperty(chave, valor)
    else estilo.removeProperty(chave)
  }
}

/** O que a página manda ao pai. Nada sigiloso: o destino é '*'. */
export type MensagemDaPagina =
  | { source: 'resqui'; type: 'ready'; page: PaginaIncorporada }
  | { source: 'resqui'; type: 'open-external'; url: string }
  | { source: 'resqui'; type: 'collections-changed' }

/**
 * O que mudou nas requisições de uma coleção numa sincronização: as contagens
 * de `added`, `updated` e `removed` da resposta do servidor, que o pai repassa
 * no `collection-changed`.
 */
export interface MudancasDaColecao {
  added: number
  updated: number
  removed: number
}

/**
 * O que o pai pode pedir, já conferido. A apresentação (`hello`) é a resposta
 * do pai ao `ready`: diz que ele fala o protocolo e atende `open-external`.
 */
export type ComandoDoHost =
  | { tipo: 'tema'; tema: TemaDoHost; tokens?: PaletaDoHost }
  | { tipo: 'recarregar' }
  | { tipo: 'apresentacao' }
  | { tipo: 'autenticar'; token: string }
  | { tipo: 'abrir-colecao'; id: string; requestId?: string }
  | { tipo: 'colecao-mudou'; id: string; mudancas: MudancasDaColecao | null }

/**
 * Se o id tem a forma de um id de coleção. O que chega pelo endereço e pelas
 * mensagens do pai é dado de fora, e só segue para a API um id com a forma
 * dos que o servidor gera (hexadecimal; aceita também letras, `_` e `-`): sem
 * barra, ponto ou `?` que mudassem a rota chamada.
 */
export function idDeColecaoValido(id: unknown): id is string {
  return typeof id === 'string' && /^[A-Za-z0-9_-]{1,128}$/.test(id)
}

/**
 * As contagens do `collection-changed`, conferidas: um objeto com os três
 * campos inteiros, finitos e não negativos. Qualquer outra coisa — ausente,
 * texto, fração, negativo, campo faltando — é nula, que é "sem contagens":
 * a coleção se reconcilia do mesmo jeito, só sem o aviso.
 */
export function mudancasValidas(valor: unknown): MudancasDaColecao | null {
  if (!valor || typeof valor !== 'object' || Array.isArray(valor)) return null
  const m = valor as Record<string, unknown>
  const contagem = (n: unknown): n is number => typeof n === 'number' && Number.isSafeInteger(n) && n >= 0
  if (!contagem(m.added) || !contagem(m.updated) || !contagem(m.removed)) return null
  return { added: m.added, updated: m.updated, removed: m.removed }
}

/** O mínimo de uma janela que este módulo lê; os testes passam uma de mentira. */
export interface JanelaIncorporavel {
  parent: unknown
  location: { href: string }
}

/**
 * Diz se a página está dentro de uma moldura. `parent` de uma janela de topo
 * é ela mesma; sem `parent` nenhum (ambiente sem navegador, como o render dos
 * testes) também não há moldura.
 */
export function emMoldura(janela: JanelaIncorporavel | undefined): boolean {
  if (!janela) return false
  try {
    const pai = janela.parent
    return typeof pai === 'object' && pai !== null && pai !== janela
  } catch {
    // Ler `parent` não lança nem entre origens diferentes; se um dia lançar,
    // a página certamente não é a de topo.
    return true
  }
}

/**
 * Interpreta uma mensagem recebida. Só vale a que veio da janela-pai (a
 * extensão) e traz `source: 'resqui-host'`; qualquer outra — de outra moldura,
 * de uma aba que abriu esta, de um script qualquer — é ignorada. O formato é
 * conferido campo a campo: o dado do postMessage é de fora.
 */
export function lerComandoDoHost(evento: { source: unknown; data: unknown }, pai: unknown): ComandoDoHost | null {
  if (evento.source !== pai || pai === null || pai === undefined) return null
  const dado = evento.data
  if (!dado || typeof dado !== 'object' || Array.isArray(dado)) return null
  const m = dado as Record<string, unknown>
  if (m.source !== 'resqui-host') return null
  if (m.type === 'theme') {
    if (m.value !== 'dark' && m.value !== 'light') return null
    const tokens = paletaDoHostValida(m.tokens)
    return tokens ? { tipo: 'tema', tema: m.value, tokens } : { tipo: 'tema', tema: m.value }
  }
  if (m.type === 'reload') return { tipo: 'recarregar' }
  if (m.type === 'hello') return { tipo: 'apresentacao' }
  if (m.type === 'auth') {
    return typeof m.token === 'string' && m.token.length > 0 && m.token.length <= 512
      ? { tipo: 'autenticar', token: m.token }
      : null
  }
  if (m.type === 'open-collection' || m.type === 'collection-changed') {
    if (!idDeColecaoValido(m.id)) return null
    if (m.type === 'open-collection') {
      const requestId = idDeColecaoValido(m.requestId) ? m.requestId : undefined
      return requestId ? { tipo: 'abrir-colecao', id: m.id, requestId } : { tipo: 'abrir-colecao', id: m.id }
    }
    return { tipo: 'colecao-mudou', id: m.id, mudancas: mudancasValidas(m.changes) }
  }
  return null
}

/** O tema pedido no endereço da página (`?theme=dark`), ou nulo se não houver um válido. */
export function temaDaUrl(endereco: string): TemaDoHost | null {
  let valor: string | null
  try {
    valor = new URL(endereco).searchParams.get('theme')
  } catch {
    return null
  }
  return valor === 'dark' || valor === 'light' ? valor : null
}

/**
 * O tema da primeira pintura: dentro da moldura, o `?theme=` do endereço vence
 * a preferência guardada (a página tem de nascer com o tema do editor, e não
 * piscar o do navegador antes); fora dela, o parâmetro não vale nada, e a
 * página decide como sempre decidiu.
 */
export function temaInicialDoHost(janela: JanelaIncorporavel | undefined): TemaDoHost | null {
  if (!janela || !emMoldura(janela)) return null
  return temaDaUrl(janela.location.href)
}

/**
 * O idioma pedido no endereço da página (`?lang=`), como veio: a etiqueta é
 * casada com os idiomas da aplicação por quem os conhece (`detectarIdioma`).
 * Nulo sem o parâmetro, com ele vazio ou com endereço inválido.
 */
export function idiomaDaUrl(endereco: string): string | null {
  let valor: string | null
  try {
    valor = new URL(endereco).searchParams.get('lang')
  } catch {
    return null
  }
  valor = valor?.trim() ?? ''
  return valor === '' ? null : valor
}

/**
 * O idioma que o hospedeiro pede para a primeira pintura: o `?lang=` do
 * endereço, só dentro da moldura — aberto direto no navegador, um `?lang=`
 * que alguém deixou no link não muda a regra de sempre.
 */
export function idiomaInicialDoHost(janela: JanelaIncorporavel | undefined): string | null {
  if (!janela || !emMoldura(janela)) return null
  return idiomaDaUrl(janela.location.href)
}

/** A coleção pedida no endereço da página (`?collection=`), ou nula sem um id válido. */
export function colecaoDaUrl(endereco: string): string | null {
  let valor: string | null
  try {
    valor = new URL(endereco).searchParams.get('collection')
  } catch {
    return null
  }
  return idDeColecaoValido(valor) ? valor : null
}

/** A requisição pedida no endereço da página (`?request=`), ou nula sem um id válido. */
export function requisicaoDaUrl(endereco: string): string | null {
  let valor: string | null
  try {
    valor = new URL(endereco).searchParams.get('request')
  } catch {
    return null
  }
  return idDeColecaoValido(valor) ? valor : null
}

/**
 * A URL que pode ir ao pai para abrir fora: absoluta e só http ou https. Um
 * `javascript:`, `data:` ou `blob:` não sai da página, e um `mailto:` fica com
 * o navegador.
 */
export function urlParaAbrirFora(href: string, base: string): string | null {
  let url: URL
  try {
    url = new URL(href, base)
  } catch {
    return null
  }
  return url.protocol === 'http:' || url.protocol === 'https:' ? url.href : null
}

/** O que importa de um clique para decidir se ele vira pedido ao pai. */
export interface Clique {
  /** O evento já foi tratado por alguém (preventDefault). */
  jaTratado: boolean
  /** O botão do mouse: só o principal (0) segue o link. */
  botao: number
  /** A âncora mais próxima do alvo do clique, se houver. */
  ancora: { href: string; target: string; download: boolean } | null
}

/**
 * Decide se o clique abriria outra janela e, se sim, qual URL mandar ao pai.
 * Abre outra janela o link com destino nomeado — `_blank` ou qualquer nome
 * que não seja `_self`, `_parent` ou `_top`. Link de download fica com o
 * navegador (é assim que o "baixar o corpo" funciona), e o mesmo vale para o
 * que alguém já tratou.
 */
export function urlDoClique(clique: Clique, base: string): string | null {
  const a = clique.ancora
  if (clique.jaTratado || clique.botao !== 0 || !a || a.download) return null
  const destino = a.target.trim().toLowerCase()
  if (!destino || destino === '_self' || destino === '_parent' || destino === '_top') return null
  return urlParaAbrirFora(a.href, base)
}

/** O lado DOM: o que a página usa depois de ligar a incorporação. */
export interface Incorporacao {
  /** Está dentro de uma moldura: o protocolo vale. */
  readonly ativa: boolean
  /** O tema do `?theme=` (só dentro da moldura). */
  readonly temaInicial: TemaDoHost | null
  /** A coleção do `?collection=` (só dentro da moldura). */
  readonly colecaoInicial: string | null
  /** A requisição do `?request=` (só dentro da moldura). */
  readonly requisicaoInicial: string | null
  /** Avisa o pai que a página está pronta. Só a primeira chamada manda. */
  avisarPronto(): void
  /**
   * Pede ao pai que abra a URL fora. Devolve falso fora da moldura, antes de
   * o pai se apresentar ou com URL que não é http/https: aí quem chamou
   * decide o que fazer (window.open).
   */
  abrirFora(url: string): boolean
  /**
   * Avisa o pai que a lista de coleções mudou por esta tela — uma coleção foi
   * desvinculada ou excluída —, para ele soltar o vínculo dela. Como
   * `abrirFora`, só manda depois de o pai se apresentar: uma moldura que não
   * fala o protocolo não tem o que fazer com o aviso.
   */
  avisarColecoesMudaram(): void
  /** Acompanha o tema (e as cores opcionais) mandado pelo pai; devolve o desligamento. */
  aoTema(ouvinte: (tema: TemaDoHost, tokens?: PaletaDoHost) => void): () => void
  /** Acompanha a ordem de recarregar; devolve o desligamento. */
  aoRecarregar(ouvinte: () => void): () => void
  /**
   * Recebe o token efêmero de sessão enviado pelo hospedeiro após o `ready`.
   * Se chegou antes da inscrição, é entregue uma única vez e descartado.
   */
  aoAutenticar(ouvinte: (token: string) => void): () => void
  /**
   * Acompanha o pedido de abrir uma coleção (`open-collection`); devolve o
   * desligamento. O pedido que chegou antes de haver ouvinte não se perde: o
   * último fica guardado e vai para o primeiro que se inscrever.
   */
  aoAbrirColecao(ouvinte: (id: string, requestId?: string) => void): () => void
  /**
   * Acompanha o aviso de que o arquivo de uma coleção mudou
   * (`collection-changed`), com as contagens da sincronização quando o pai as
   * mandou e elas são válidas.
   */
  aoColecaoMudou(ouvinte: (id: string, mudancas: MudancasDaColecao | null) => void): () => void
  /** Tira os ouvintes da janela. */
  desligar(): void
}

/** A janela com o que o lado DOM usa. */
export interface JanelaComEventos extends JanelaIncorporavel {
  parent: unknown
  addEventListener(tipo: 'message', ouvinte: (e: MessageEvent) => void): void
  removeEventListener(tipo: 'message', ouvinte: (e: MessageEvent) => void): void
  document: {
    addEventListener(tipo: 'click', ouvinte: (e: MouseEvent) => void, captura: boolean): void
    removeEventListener(tipo: 'click', ouvinte: (e: MouseEvent) => void, captura: boolean): void
  }
}

/** A incorporação que não faz nada: fora da moldura, e antes de alguém ligar. */
const DESLIGADA: Incorporacao = {
  ativa: false,
  temaInicial: null,
  colecaoInicial: null,
  requisicaoInicial: null,
  avisarPronto() {},
  abrirFora: () => false,
  avisarColecoesMudaram() {},
  aoTema: () => () => {},
  aoRecarregar: () => () => {},
  aoAutenticar: () => () => {},
  aoAbrirColecao: () => () => {},
  aoColecaoMudou: () => () => {},
  desligar() {},
}

/** A âncora mais próxima do alvo do clique; `closest` existe em todo Element. */
function ancoraDoAlvo(alvo: EventTarget | null): Clique['ancora'] {
  const el = alvo as { closest?: (seletor: string) => unknown } | null
  const a = typeof el?.closest === 'function' ? (el.closest('a[href]') as HTMLAnchorElement | null) : null
  if (!a) return null
  return { href: a.getAttribute('href') ?? '', target: a.getAttribute('target') ?? '', download: a.hasAttribute('download') }
}

/**
 * Liga o protocolo numa janela. Fora da moldura devolve a incorporação que não
 * faz nada, sem pôr ouvinte nenhum.
 */
export function ligarIncorporacao(janela: JanelaComEventos, pagina: PaginaIncorporada): Incorporacao {
  if (!emMoldura(janela)) return DESLIGADA
  const pai = janela.parent as { postMessage(m: MensagemDaPagina, destino: string): void }
  const ouvintesDeTema = new Set<(tema: TemaDoHost, tokens?: PaletaDoHost) => void>()
  const ouvintesDeRecarga = new Set<() => void>()
  const ouvintesDeAutenticacao = new Set<(token: string) => void>()
  const ouvintesDeAbrir = new Set<(id: string, requestId?: string) => void>()
  const ouvintesDeMudanca = new Set<(id: string, mudancas: MudancasDaColecao | null) => void>()
  let temaPendente: { tema: TemaDoHost; tokens?: PaletaDoHost } | null = null
  let tokenPendente: string | null = null
  // O pai entrega o pedido de abrir no ready, e a aplicação se inscreve num
  // efeito: se a ordem um dia se inverter, o pedido espera aqui.
  let abrirPendente: { id: string; requestId?: string } | null = null
  let pronto = false
  // O pai só se apresenta depois do ready; até lá (e para sempre, numa
  // moldura que não fala o protocolo) os links seguem o caminho normal.
  let paiPresente = false

  // O destino é '*' porque a origem do pai (vscode-webview://…) não é
  // conhecida de antemão; por isso nada sigiloso vai nestas mensagens.
  const mandar = (m: MensagemDaPagina) => {
    try {
      pai.postMessage(m, '*')
    } catch {
      // Pai sem postMessage: não há com quem falar, e a página segue.
    }
  }

  const abrirFora = (url: string) => {
    if (!paiPresente) return false
    const destino = urlParaAbrirFora(url, janela.location.href)
    if (!destino) return false
    mandar({ source: 'resqui', type: 'open-external', url: destino })
    return true
  }

  const aoMensagem = (e: MessageEvent) => {
    const comando = lerComandoDoHost(e, janela.parent)
    if (comando) paiPresente = true
    if (comando?.tipo === 'tema') {
      if (ouvintesDeTema.size === 0) temaPendente = { tema: comando.tema, tokens: comando.tokens }
      for (const o of ouvintesDeTema) o(comando.tema, comando.tokens)
    }
    if (comando?.tipo === 'recarregar') for (const o of ouvintesDeRecarga) o()
    if (comando?.tipo === 'autenticar') {
      if (ouvintesDeAutenticacao.size === 0) tokenPendente = comando.token
      for (const o of ouvintesDeAutenticacao) o(comando.token)
    }
    if (comando?.tipo === 'abrir-colecao') {
      if (ouvintesDeAbrir.size === 0) abrirPendente = { id: comando.id, requestId: comando.requestId }
      for (const o of ouvintesDeAbrir) o(comando.id, comando.requestId)
    }
    if (comando?.tipo === 'colecao-mudou') for (const o of ouvintesDeMudanca) o(comando.id, comando.mudancas)
  }

  // No documento, na subida do evento: os tratadores do React (presos na
  // raiz, abaixo do documento) já rodaram, e o clique que um deles tratou
  // (preventDefault) fica com ele. A ação padrão do link só acontece depois
  // de o evento terminar o caminho, e ainda dá para cancelá-la aqui.
  const aoClique = (e: MouseEvent) => {
    if (!paiPresente) return
    const url = urlDoClique(
      { jaTratado: e.defaultPrevented, botao: e.button, ancora: ancoraDoAlvo(e.target) },
      janela.location.href,
    )
    if (!url) return
    e.preventDefault()
    mandar({ source: 'resqui', type: 'open-external', url })
  }

  janela.addEventListener('message', aoMensagem)
  janela.document.addEventListener('click', aoClique, false)

  return {
    ativa: true,
    temaInicial: temaDaUrl(janela.location.href),
    colecaoInicial: colecaoDaUrl(janela.location.href),
    requisicaoInicial: requisicaoDaUrl(janela.location.href),
    avisarPronto() {
      if (pronto) return
      pronto = true
      mandar({ source: 'resqui', type: 'ready', page: pagina })
    },
    abrirFora,
    avisarColecoesMudaram() {
      if (paiPresente) mandar({ source: 'resqui', type: 'collections-changed' })
    },
    aoTema(o) {
      ouvintesDeTema.add(o)
      if (temaPendente !== null) {
        const pendente = temaPendente
        temaPendente = null
        o(pendente.tema, pendente.tokens)
      }
      return () => ouvintesDeTema.delete(o)
    },
    aoRecarregar(o) {
      ouvintesDeRecarga.add(o)
      return () => ouvintesDeRecarga.delete(o)
    },
    aoAutenticar(o) {
      ouvintesDeAutenticacao.add(o)
      if (tokenPendente !== null) {
        const token = tokenPendente
        tokenPendente = null
        o(token)
      }
      return () => ouvintesDeAutenticacao.delete(o)
    },
    aoAbrirColecao(o) {
      ouvintesDeAbrir.add(o)
      if (abrirPendente !== null) {
        const pedido = abrirPendente
        abrirPendente = null
        o(pedido.id, pedido.requestId)
      }
      return () => ouvintesDeAbrir.delete(o)
    },
    aoColecaoMudou(o) {
      ouvintesDeMudanca.add(o)
      return () => ouvintesDeMudanca.delete(o)
    },
    desligar() {
      janela.removeEventListener('message', aoMensagem)
      janela.document.removeEventListener('click', aoClique, false)
      ouvintesDeTema.clear()
      ouvintesDeRecarga.clear()
      ouvintesDeAutenticacao.clear()
      ouvintesDeAbrir.clear()
      ouvintesDeMudanca.clear()
      temaPendente = null
      tokenPendente = null
    },
  }
}

// A incorporação da página, uma por janela. Quem liga é a entrada da página
// (main.tsx); os hooks e componentes só a leem, e antes de ligada — no render
// dos testes, por exemplo — ela é a que não faz nada.
let atual: Incorporacao = DESLIGADA

/** Liga a incorporação desta página (uma vez) e a devolve. */
export function iniciarIncorporacao(pagina: PaginaIncorporada): Incorporacao {
  if (atual === DESLIGADA && typeof window !== 'undefined') {
    atual = ligarIncorporacao(window as unknown as JanelaComEventos, pagina)
  }
  return atual
}

/** A incorporação em vigor (a que não faz nada, se ninguém ligou). */
export function incorporacao(): Incorporacao {
  return atual
}

/**
 * Abre uma URL em outra janela: dentro da moldura, pede ao pai (que a abre no
 * navegador de verdade); fora dela, o window.open de sempre.
 */
export function abrirEmOutraJanela(url: string) {
  if (atual.abrirFora(url)) return
  window.open(url, '_blank', 'noopener,noreferrer')
}
