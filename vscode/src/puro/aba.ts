// HTML da aba (webview) que emoldura a página do resqui e ponte de mensagens:
//
//   - CSP restrito ao iframe da origem do servidor e aos blocos com nonce;
//   - mensagens do iframe exigem event.origin igual à origem do servidor E
//     event.source igual à janela do iframe;
//   - mensagens da extensão exigem event.origin igual à própria aba (o VS Code
//     substitui window.parent por window dentro do webview);
//   - open-external aceita apenas http/https (revalidado na extensão);
//   - só passam ready, open-external e collections-changed, reescritos.

import { randomBytes } from 'node:crypto';

/** Textos da aba, já traduzidos pela camada do editor. */
export interface TextosDaAba {
  carregando: string;
  semResposta: string;
  /** Mostrado no lugar da página quando não há o que emoldurar (documento inválido). */
  semPagina: string;
}

/** Opções do HTML. */
export interface OpcoesDaAba {
  /** URL do iframe (já passada por asExternalUri); sem ela a aba mostra só o aviso. */
  url?: string;
  titulo: string;
  idioma: string;
  nonce: string;
  textos: TextosDaAba;
  /** Tema do editor quando o HTML foi montado (o mesmo do ?theme= da URL). */
  tema?: Tema;
  /** Repassa as variáveis de cor do tema ativo do VS Code ao iframe (padrão: true). */
  seguirCoresDoTema?: boolean;
  /** Faixa de aviso inicial (mensagem do 422). */
  aviso?: string;
  /** Texto mostrado no lugar da página quando não há URL; o padrão é textos.semPagina. */
  estado?: string;
  /** Prazo para o ready da página antes de mostrar o erro (padrão: 15 s). */
  prazoMs?: number;
}

/** Configuração que a ponte recebe dentro da aba. */
export interface ConfigDaPonte {
  origem: string;
  prazoMs: number;
  semResposta: string;
  aviso: string;
  /** Tema do editor na montagem; a ponte acompanha as trocas a partir dele. */
  tema: Tema;
  /** Repassa as variáveis de cor do tema ativo do VS Code ao iframe. */
  seguirCoresDoTema?: boolean;
}

/** Mensagens da aba para a extensão. */
export type MensagemDaAba =
  | { type: 'pronto'; pagina: string }
  | { type: 'externo'; url: string }
  /**
   * A interface desvinculou ou excluiu uma coleção (collections-changed): a
   * extensão relê a lista e solta o que deixou de estar vinculado. Não leva
   * dado nenhum — a lista do servidor é a fonte, não a palavra da página.
   */
  | { type: 'colecoes-mudaram' };

/**
 * Contagens de requisições de uma sincronização de fundo (o changes do
 * collection-changed): a interface mostra "acompanhou o arquivo: 2
 * alteradas, 1 nova".
 */
export interface MudancasDaColecao {
  added: number;
  updated: number;
  removed: number;
}

/** Mensagens da extensão para a aba. */
export type MensagemParaAba =
  | { tipo: 'tema'; valor: Tema; seguirCores?: boolean }
  | { tipo: 'recarregar' }
  | { tipo: 'aviso'; texto: string }
  /** Token efêmero de sessão entregue ao iframe após o ready (nunca no HTML). */
  | { tipo: 'sessao'; token: string }
  /** Ativar uma coleção (e opcionalmente uma requisição) na interface. */
  | { tipo: 'abrir-colecao'; id: string; requestId?: string }
  /**
   * A coleção foi sincronizada com mudanças (vira collection-changed); com
   * mudancas só nas sincronizações de fundo, que a pessoa não pediu.
   */
  | { tipo: 'colecao-mudou'; id: string; mudancas?: MudancasDaColecao };

/** Tema que a página do resqui entende. */
export type Tema = 'dark' | 'light';

/** gerarNonce devolve um nonce novo a cada HTML (CSP). */
export function gerarNonce(): string {
  return randomBytes(18).toString('base64');
}

/**
 * temaDoEditor traduz o ColorThemeKind do VS Code (1 claro, 2 escuro,
 * 3 alto contraste escuro, 4 alto contraste claro) no tema da página.
 */
export function temaDoEditor(tipo: number): Tema {
  return tipo === 2 || tipo === 3 ? 'dark' : 'light';
}

/** urlComTema acrescenta ?theme= à URL da página, que vence a preferência guardada na primeira pintura. */
export function urlComTema(url: string, tema: Tema): string {
  const u = new URL(url);
  u.searchParams.set('theme', tema);
  return u.toString();
}

/**
 * urlComIdioma acrescenta ?lang= à URL da interface: dentro do webview o
 * navegador declara o idioma do sistema, não o do editor. Na interface a
 * escolha que a pessoa guardou no seletor continua valendo mais que ele.
 */
export function urlComIdioma(url: string, idioma: string): string {
  const u = new URL(url);
  u.searchParams.set('lang', idioma);
  return u.toString();
}

/**
 * urlComColecao acrescenta ?collection= à URL da interface: a coleção que a
 * aba abre quando nasce, e que vence a coleção restaurada da sessão
 * anterior. Com a aba já aberta, a mesma coisa vai por mensagem
 * (open-collection): trocar o endereço recarregaria a interface inteira.
 */
export function urlComColecao(url: string, id: string, requestId?: string): string {
  const u = new URL(url);
  u.searchParams.set('collection', id);
  if (requestId) u.searchParams.set('request', requestId);
  return u.toString();
}

/** origemDe devolve a origem (esquema://host:porta) de uma URL http/https. */
export function origemDe(url: string): string {
  return new URL(url).origin;
}

/**
 * urlExternaPermitida diz se a URL pode ir para o navegador do sistema: só
 * http e https. file:, command:, vscode: e javascript: ficam de fora — a
 * página emoldurada não pode usar a ponte para abrir arquivo ou rodar comando.
 */
export function urlExternaPermitida(url: unknown): url is string {
  if (typeof url !== 'string' || url.length > 8192) return false;
  try {
    const u = new URL(url);
    return u.protocol === 'http:' || u.protocol === 'https:';
  } catch {
    return false;
  }
}

/** lerMensagemDaAba confere a forma de uma mensagem vinda da aba; undefined descarta. */
export function lerMensagemDaAba(dados: unknown): MensagemDaAba | undefined {
  if (typeof dados !== 'object' || dados === null) return undefined;
  const d = dados as Record<string, unknown>;
  if (d.type === 'pronto' && typeof d.pagina === 'string') return { type: 'pronto', pagina: d.pagina };
  if (d.type === 'externo' && urlExternaPermitida(d.url)) return { type: 'externo', url: d.url };
  if (d.type === 'colecoes-mudaram') return { type: 'colecoes-mudaram' };
  return undefined;
}

/** htmlDaAba monta o documento completo da aba. */
export function htmlDaAba(o: OpcoesDaAba): string {
  const origem = o.url ? origemDe(o.url) : '';
  const csp = [
    "default-src 'none'",
    `frame-src ${origem || "'none'"}`,
    `style-src 'nonce-${o.nonce}'`,
    `script-src 'nonce-${o.nonce}'`,
  ].join('; ');
  const config: ConfigDaPonte = {
    origem,
    prazoMs: o.prazoMs ?? 15000,
    semResposta: o.textos.semResposta,
    aviso: o.aviso ?? '',
    tema: o.tema ?? 'light',
    seguirCoresDoTema: o.seguirCoresDoTema !== false,
  };
  const quadro = o.url
    ? `<div id="carregando" class="estado" role="status">${escaparHtml(o.textos.carregando)}</div>
<iframe id="pagina" src="${escaparHtml(o.url)}" title="${escaparHtml(o.titulo)}" allow="clipboard-read; clipboard-write"></iframe>`
    : `<div id="carregando" class="estado">${escaparHtml(o.estado ?? o.textos.semPagina)}</div>`;
  return `<!DOCTYPE html>
<html lang="${escaparHtml(o.idioma)}">
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="${escaparHtml(csp)}">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${escaparHtml(o.titulo)}</title>
<style nonce="${o.nonce}">
html, body { height: 100%; margin: 0; padding: 0; overflow: hidden; }
body { display: flex; flex-direction: column; background: var(--vscode-editor-background); color: var(--vscode-foreground); font-family: var(--vscode-font-family); font-size: var(--vscode-font-size); }
#aviso { flex: none; margin: 0; padding: 6px 12px; border-bottom: 1px solid var(--vscode-inputValidation-warningBorder); background: var(--vscode-inputValidation-warningBackground); white-space: pre-wrap; }
#aviso[hidden] { display: none; }
.estado { flex: none; padding: 24px; color: var(--vscode-descriptionForeground); }
.estado[hidden] { display: none; }
.estado.erro { color: var(--vscode-errorForeground); }
iframe { flex: 1; width: 100%; border: 0; background: var(--vscode-editor-background); }
</style>
</head>
<body>
<p id="aviso" role="alert" hidden></p>
${quadro}
<script nonce="${o.nonce}">(${ponteDaAba.toString()})(${jsonParaScript(config)}, window, acquireVsCodeApi());</script>
</body>
</html>`;
}

/** Elemento mínimo de que a ponte precisa (o teste usa um dublê). */
export interface ElementoDaPonte {
  hidden: boolean;
  textContent: string | null;
  className: string;
  contentWindow?: { postMessage(mensagem: unknown, origem: string): void } | null;
}

/** Evento de mensagem mínimo. */
export interface EventoDaPonte {
  data: unknown;
  origin: string;
  source: unknown;
}

/** Janela mínima de que a ponte precisa. */
export interface JanelaDaPonte {
  origin: string;
  document: {
    getElementById(id: string): ElementoDaPonte | null;
    documentElement?: unknown;
  };
  addEventListener(tipo: 'message', ouvinte: (e: EventoDaPonte) => void): void;
  setTimeout(f: () => void, ms: number): unknown;
  clearTimeout(id: unknown): void;
  getComputedStyle?: (el: unknown) => { getPropertyValue(prop: string): string };
  MutationObserver?: new (cb: () => void) => {
    observe(target: unknown, options: { attributes: boolean; attributeFilter: string[] }): void;
  };
}

/**
 * ponteDaAba roda DENTRO da aba: o HTML a embute por toString(). Por isso ela
 * não pode usar nada de fora do próprio corpo (nem import, nem constante do
 * módulo) — e por isso mesmo dá para testá-la no Node com dublês de janela.
 */
export function ponteDaAba(
  cfg: ConfigDaPonte,
  win: JanelaDaPonte,
  vscode: { postMessage(m: unknown): void },
): void {
  const quadro = win.document.getElementById('pagina');
  const estado = win.document.getElementById('carregando');
  const aviso = win.document.getElementById('aviso');
  let pronta = false;
  // O último tema do editor. A troca que chega antes de a página carregar
  // se perde (o iframe ainda não é da origem do servidor, ou a página ainda
  // não registrou quem a aplica); por isso ele vai de novo a cada ready.
  let tema = cfg.tema === 'dark' ? 'dark' : 'light';
  let seguirCores = cfg.seguirCoresDoTema !== false;
  let assinaturaCores = '';
  // A coleção (e requisição opcional) que a extensão pediu antes de a página
  // estar pronta: guardada (só a última vale) e entregue no ready.
  let colecaoPendente: string | undefined;
  let requisicaoPendente: string | undefined;
  // Mesmo alfabeto dos ids do resqui (idDeColecaoValido em puro/colecoes):
  // repetido aqui porque a ponte não pode usar nada de fora do próprio corpo.
  const idValido = (id: unknown): id is string => typeof id === 'string' && /^[A-Za-z0-9_-]{1,128}$/.test(id);
  // As contagens do collection-changed: inteiros ≥ 0, só as três chaves do
  // protocolo. Fora disso a mensagem vai sem changes (a página reconcilia do
  // mesmo jeito, só não mostra o aviso das contagens).
  const contagem = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0;
  const mudancasValidas = (m: unknown): { added: number; updated: number; removed: number } | undefined => {
    if (typeof m !== 'object' || m === null) return undefined;
    const { added, updated, removed } = m as Record<string, unknown>;
    return contagem(added) && contagem(updated) && contagem(removed) ? { added, updated, removed } : undefined;
  };

  const mostrarAviso = (texto: string) => {
    if (!aviso) return;
    aviso.textContent = texto;
    aviso.hidden = texto === '';
  };
  mostrarAviso(cfg.aviso);

  const relogio = quadro
    ? win.setTimeout(() => {
        if (pronta || !estado) return;
        estado.textContent = cfg.semResposta;
        estado.className = 'estado erro';
      }, cfg.prazoMs)
    : undefined;

  const paraPagina = (mensagem: Record<string, unknown>) => {
    if (quadro && quadro.contentWindow && cfg.origem) {
      quadro.contentWindow.postMessage({ source: 'resqui-host', ...mensagem }, cfg.origem);
    }
  };

  const lerCoresDoTema = (): Record<string, string> | undefined => {
    const raiz = win.document.documentElement;
    if (!raiz || typeof win.getComputedStyle !== 'function') return undefined;
    const estilos = win.getComputedStyle(raiz);
    const transparente = (v: string) => {
      const limpo = v.toLowerCase().replace(/\s+/g, '');
      return limpo === 'transparent' || limpo === 'rgba(0,0,0,0)' || limpo === '#0000' || limpo === '#00000000';
    };
    const ler = (nomes: string[]): string | undefined => {
      for (let i = 0; i < nomes.length; i++) {
        const valor = estilos.getPropertyValue(nomes[i]).trim();
        if (valor && !transparente(valor)) return valor;
      }
      return undefined;
    };
    const lerDiferente = (nomes: string[], referencia: string | undefined): string | undefined => {
      const ref = referencia ? referencia.toLowerCase() : '';
      for (let i = 0; i < nomes.length; i++) {
        const valor = estilos.getPropertyValue(nomes[i]).trim();
        if (valor && !transparente(valor) && (!ref || valor.toLowerCase() !== ref)) return valor;
      }
      return undefined;
    };
    const tokens: Record<string, string> = {};
    let quantidade = 0;
    const definir = (chave: string, valor: string | undefined) => {
      if (!valor) return;
      tokens[chave] = valor;
      quantidade++;
    };
    const bg = ler(['--vscode-editor-background']);
    definir('--background', bg);
    definir('--foreground', ler(['--vscode-editor-foreground', '--vscode-foreground']));
    definir('--card', ler(['--vscode-editorWidget-background', '--vscode-sideBar-background', '--vscode-editor-background']));
    definir('--card-foreground', ler(['--vscode-editorWidget-foreground', '--vscode-foreground']));
    definir('--popover', ler(['--vscode-menu-background', '--vscode-editorWidget-background', '--vscode-dropdown-background']));
    definir('--popover-foreground', ler(['--vscode-menu-foreground', '--vscode-editorWidget-foreground', '--vscode-foreground']));
    // Em temas claros como Light+, input-background é igual ao editor-background;
    // preferir a primeira cor distinta preserva o contraste de áreas muted.
    definir(
      '--muted',
      lerDiferente(
        ['--vscode-input-background', '--vscode-editorGroupHeader-tabsBackground', '--vscode-sideBar-background'],
        bg,
      ) ?? ler(['--vscode-textCodeBlock-background', '--vscode-sideBarSectionHeader-background']),
    );
    definir('--muted-foreground', ler(['--vscode-descriptionForeground', '--vscode-tab-inactiveForeground']));
    definir('--accent', ler(['--vscode-list-hoverBackground', '--vscode-toolbar-hoverBackground']));
    definir('--accent-foreground', ler(['--vscode-list-hoverForeground', '--vscode-foreground']));
    definir('--destructive', ler(['--vscode-errorForeground', '--vscode-inputValidation-errorBorder']));
    definir('--border', ler(['--vscode-panel-border', '--vscode-widget-border', '--vscode-contrastBorder']));
    definir('--input', ler(['--vscode-input-border', '--vscode-panel-border', '--vscode-widget-border']));
    definir('--ring', ler(['--vscode-focusBorder']));
    definir('--sidebar', ler(['--vscode-sideBar-background', '--vscode-editor-background']));
    definir('--sidebar-foreground', ler(['--vscode-sideBar-foreground', '--vscode-foreground']));
    definir('--sidebar-border', ler(['--vscode-sideBar-border', '--vscode-panel-border']));
    // Pares de botão só entram juntos para não misturar fundo e texto de paletas distintas.
    const primaryBg = ler(['--vscode-button-background']);
    const primaryFg = ler(['--vscode-button-foreground']);
    if (primaryBg && primaryFg) {
      definir('--primary', primaryBg);
      definir('--primary-foreground', primaryFg);
    }
    const secondaryBg = ler(['--vscode-button-secondaryBackground']);
    const secondaryFg = ler(['--vscode-button-secondaryForeground']);
    if (secondaryBg && secondaryFg) {
      definir('--secondary', secondaryBg);
      definir('--secondary-foreground', secondaryFg);
    }
    return quantidade > 0 ? tokens : undefined;
  };

  const enviarTema = () => {
    const tokens = seguirCores ? lerCoresDoTema() : undefined;
    if (tokens) {
      assinaturaCores = JSON.stringify(tokens);
      paraPagina({ type: 'theme', value: tema, tokens });
      return;
    }
    assinaturaCores = '';
    paraPagina({ type: 'theme', value: tema });
  };

  if (typeof win.MutationObserver === 'function' && win.document.documentElement) {
    // Captura trocas entre dois temas da mesma polaridade (ex.: dois escuros)
    // ou atualizações assíncronas das variáveis CSS da webview.
    const observador = new win.MutationObserver(() => {
      if (!pronta || !seguirCores) return;
      const tokens = lerCoresDoTema();
      const novaAssinatura = tokens ? JSON.stringify(tokens) : '';
      if (novaAssinatura !== assinaturaCores) {
        enviarTema();
      }
    });
    observador.observe(win.document.documentElement, {
      attributes: true,
      attributeFilter: ['style', 'class'],
    });
  }

  win.addEventListener('message', (e) => {
    const dados = e.data as Record<string, unknown> | null;
    if (typeof dados !== 'object' || dados === null) return;

    if (quadro && e.source === quadro.contentWindow) {
      if (e.origin !== cfg.origem || dados.source !== 'resqui') return;
      if (dados.type === 'ready') {
        if (!pronta) {
          pronta = true;
          win.clearTimeout(relogio);
          if (estado) estado.hidden = true;
        }
        vscode.postMessage({ type: 'pronto', pagina: String(dados.page) });
        // A apresentação diz à página que este pai fala o protocolo: só
        // depois dela a página desvia os links target=_blank para cá (numa
        // moldura que não responde, eles ficam com o navegador). Vai a cada
        // ready, porque cada carga da página começa sem saber disso. O tema
        // vai junto: o ?theme= é o da montagem da aba, e uma troca no meio
        // da carga não teria chegado.
        paraPagina({ type: 'hello' });
        enviarTema();
        if (colecaoPendente !== undefined) {
          paraPagina(
            requisicaoPendente
              ? { type: 'open-collection', id: colecaoPendente, requestId: requisicaoPendente }
              : { type: 'open-collection', id: colecaoPendente },
          );
          colecaoPendente = undefined;
          requisicaoPendente = undefined;
        }
      } else if (dados.type === 'open-external' && typeof dados.url === 'string' && /^https?:\/\//i.test(dados.url)) {
        vscode.postMessage({ type: 'externo', url: dados.url });
      } else if (dados.type === 'collections-changed' && pronta) {
        // A página só manda depois da apresentação (que segue o ready). Vai
        // sem nenhum dado dela: a extensão confere pela lista do servidor.
        vscode.postMessage({ type: 'colecoes-mudaram' });
      }
      return;
    }

    if (e.origin !== win.origin) return;
    if (dados.tipo === 'tema') {
      tema = dados.valor === 'dark' ? 'dark' : 'light';
      if (typeof dados.seguirCores === 'boolean') seguirCores = dados.seguirCores;
      enviarTema();
    } else if (dados.tipo === 'sessao' && typeof dados.token === 'string' && dados.token.length > 0 && dados.token.length <= 512) {
      paraPagina({ type: 'auth', token: dados.token });
    } else if (dados.tipo === 'recarregar') {
      paraPagina({ type: 'reload' });
    } else if (dados.tipo === 'aviso') {
      mostrarAviso(typeof dados.texto === 'string' ? dados.texto : '');
    } else if (dados.tipo === 'abrir-colecao' && idValido(dados.id)) {
      const reqId = idValido(dados.requestId) ? dados.requestId : undefined;
      if (pronta) paraPagina(reqId ? { type: 'open-collection', id: dados.id, requestId: reqId } : { type: 'open-collection', id: dados.id });
      else {
        colecaoPendente = dados.id;
        requisicaoPendente = reqId;
      }
    } else if (dados.tipo === 'colecao-mudou' && idValido(dados.id)) {
      // Antes do ready não há o que avisar: a página que está carregando
      // já lê a lista nova.
      if (pronta) {
        const changes = mudancasValidas(dados.mudancas);
        paraPagina(changes ? { type: 'collection-changed', id: dados.id, changes } : { type: 'collection-changed', id: dados.id });
      }
    }
  });
}

/** escaparHtml protege texto em conteúdo e em atributo entre aspas duplas. */
export function escaparHtml(texto: string): string {
  return texto
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

// JSON dentro de <script>: "<" vira o escape unicode dele para "</script>"
// num texto (nome de arquivo, mensagem do servidor) não fechar o bloco antes
// da hora; os separadores de linha e de parágrafo (U+2028, U+2029) também,
// porque terminam linha em JavaScript antigo.
const ESCAPES_DO_SCRIPT: [string, string][] = [
  ['<', '\\u003c'],
  [String.fromCharCode(0x2028), '\\u2028'],
  [String.fromCharCode(0x2029), '\\u2029'],
];
function jsonParaScript(valor: unknown): string {
  let json = JSON.stringify(valor);
  for (const [de, para] of ESCAPES_DO_SCRIPT) json = json.split(de).join(para);
  return json;
}
