import { test } from 'node:test';
import * as assert from 'node:assert/strict';
import {
  htmlDaAba,
  lerMensagemDaAba,
  ponteDaAba,
  temaDoEditor,
  urlComColecao,
  urlComIdioma,
  urlComTema,
  urlExternaPermitida,
  type ElementoDaPonte,
  type EventoDaPonte,
  type JanelaDaPonte,
} from '../../puro/aba';

const textos = { carregando: 'Carregando…', semResposta: 'Sem resposta', semPagina: 'Nada aqui' };

test('htmlDaAba fecha o CSP na origem do servidor e no nonce', () => {
  const html = htmlDaAba({ url: 'http://127.0.0.1:53211/?theme=dark', titulo: 'Resqui', idioma: 'pt-BR', nonce: 'N0nce', textos });
  const csp = html.match(/http-equiv="Content-Security-Policy" content="([^"]+)"/)?.[1];
  assert.equal(csp, "default-src &#39;none&#39;; frame-src http://127.0.0.1:53211; style-src &#39;nonce-N0nce&#39;; script-src &#39;nonce-N0nce&#39;");
  assert.match(html, /<iframe id="pagina" src="http:\/\/127\.0\.0\.1:53211\/\?theme=dark"/);
  assert.match(html, /allow="clipboard-read; clipboard-write"/);
  // Todo <script> e <style> tem o nonce; nenhum carrega coisa de fora.
  for (const tag of html.match(/<(script|style)[^>]*>/g) ?? []) assert.match(tag, /nonce="N0nce"/);
  assert.doesNotMatch(html, /<script[^>]+src=/);
});

test('htmlDaAba sem página não libera frame nenhum', () => {
  const html = htmlDaAba({ titulo: 't', idioma: 'en', nonce: 'n', textos, aviso: 'erro', estado: 'Arquivo inválido' });
  assert.match(html, /frame-src &#39;none&#39;/);
  assert.doesNotMatch(html, /<iframe/);
  assert.match(html, /Arquivo inválido/);
});

test('htmlDaAba escapa texto vindo de fora', () => {
  const html = htmlDaAba({
    url: 'http://127.0.0.1:1/',
    titulo: '"><img src=x onerror=alert(1)>',
    idioma: 'en',
    nonce: 'n',
    textos,
    aviso: '</script><script>alert(1)</script>',
  });
  assert.doesNotMatch(html, /<img/);
  assert.equal(html.match(/<\/script>/g)?.length, 1, 'o aviso não fecha o bloco de script');
});

test('urlComIdioma põe o idioma do editor no endereço da interface', () => {
  assert.equal(urlComIdioma('http://127.0.0.1:1/', 'en'), 'http://127.0.0.1:1/?lang=en');
  // Junto do tema, na ordem em que a moldura monta: primeiro o tema.
  assert.equal(urlComIdioma(urlComTema('http://127.0.0.1:1/', 'dark'), 'pt-BR'), 'http://127.0.0.1:1/?theme=dark&lang=pt-BR');
  // Um ?lang= que já estivesse lá é trocado, não repetido.
  assert.equal(urlComIdioma('http://127.0.0.1:1/?lang=es&theme=light', 'en'), 'http://127.0.0.1:1/?lang=en&theme=light');
  // O fragmento (rota da página) fica onde estava.
  assert.equal(urlComIdioma('http://127.0.0.1:1/#/colecoes', 'es'), 'http://127.0.0.1:1/?lang=es#/colecoes');
});

test('temaDoEditor, urlComTema e urlExternaPermitida', () => {
  assert.deepEqual([1, 2, 3, 4].map(temaDoEditor), ['light', 'dark', 'dark', 'light']);
  assert.equal(urlComTema('http://127.0.0.1:1/', 'dark'), 'http://127.0.0.1:1/?theme=dark');
  assert.equal(urlComTema('http://127.0.0.1:1/?theme=light', 'dark'), 'http://127.0.0.1:1/?theme=dark');
  for (const ok of ['http://example.com/', 'https://example.com/a?b=c']) assert.equal(urlExternaPermitida(ok), true, ok);
  for (const ruim of ['file:///etc/passwd', 'command:workbench.action.reloadWindow', 'vscode://x', 'javascript:alert(1)', '/relativo', 42, undefined]) {
    assert.equal(urlExternaPermitida(ruim), false, String(ruim));
  }
  assert.deepEqual(lerMensagemDaAba({ type: 'externo', url: 'https://x.dev/' }), { type: 'externo', url: 'https://x.dev/' });
  assert.equal(lerMensagemDaAba({ type: 'externo', url: 'command:x' }), undefined);
  assert.equal(lerMensagemDaAba({ type: 'outro' }), undefined);
  assert.equal(lerMensagemDaAba(null), undefined);
});

// Dublê da janela da aba para exercitar a ponte fora do navegador.
function montarPonte(aviso = '', tema: 'dark' | 'light' = 'dark') {
  const enviadosAoIframe: { mensagem: unknown; origem: string }[] = [];
  const janelaDoIframe = { postMessage: (mensagem: unknown, origem: string) => enviadosAoIframe.push({ mensagem, origem }) };
  const elemento = (extra: Partial<ElementoDaPonte> = {}): ElementoDaPonte => ({ hidden: false, textContent: '', className: 'estado', ...extra });
  const elementos: Record<string, ElementoDaPonte> = {
    pagina: elemento({ contentWindow: janelaDoIframe }),
    carregando: elemento({ textContent: 'Carregando…' }),
    aviso: elemento({ hidden: true }),
  };
  let ouvinte: ((e: EventoDaPonte) => void) | undefined;
  let relogio: (() => void) | undefined;
  const win: JanelaDaPonte = {
    origin: 'vscode-webview://x',
    document: { getElementById: (id) => elementos[id] ?? null },
    addEventListener: (_t, f) => {
      ouvinte = f;
    },
    setTimeout: (f) => {
      relogio = f;
      return 1;
    },
    clearTimeout: () => {
      relogio = undefined;
    },
  };
  const paraExtensao: unknown[] = [];
  ponteDaAba({ origem: 'http://127.0.0.1:5000', prazoMs: 15000, semResposta: 'Sem resposta', aviso, tema }, win, {
    postMessage: (m) => paraExtensao.push(m),
  });
  return {
    elementos,
    enviadosAoIframe,
    paraExtensao,
    disparar: (e: EventoDaPonte) => ouvinte!(e),
    estourarPrazo: () => relogio?.(),
    doIframe: (data: unknown, origin = 'http://127.0.0.1:5000') => ouvinte!({ data, origin, source: janelaDoIframe }),
    daExtensao: (data: unknown) => ouvinte!({ data, origin: 'vscode-webview://x', source: {} }),
  };
}

test('ponte: ready da página esconde o carregamento e avisa a extensão', () => {
  const p = montarPonte();
  p.doIframe({ source: 'resqui', type: 'ready', page: 'docs' });
  assert.equal(p.elementos.carregando.hidden, true);
  assert.deepEqual(p.paraExtensao, [{ type: 'pronto', pagina: 'docs' }]);
  // A página só desvia links para a extensão depois da apresentação; o tema
  // do editor vai junto.
  assert.deepEqual(p.enviadosAoIframe, [
    { mensagem: { source: 'resqui-host', type: 'hello' }, origem: 'http://127.0.0.1:5000' },
    { mensagem: { source: 'resqui-host', type: 'theme', value: 'dark' }, origem: 'http://127.0.0.1:5000' },
  ]);
  p.estourarPrazo();
  assert.notEqual(p.elementos.carregando.textContent, 'Sem resposta', 'o prazo foi cancelado');
});

test('ponte: sem ready no prazo mostra o erro', () => {
  const p = montarPonte();
  p.estourarPrazo();
  assert.equal(p.elementos.carregando.textContent, 'Sem resposta');
  assert.equal(p.elementos.carregando.className, 'estado erro');
});

test('ponte: mensagem de outra origem ou de outra janela é ignorada', () => {
  const p = montarPonte();
  p.doIframe({ source: 'resqui', type: 'ready', page: 'app' }, 'https://malicioso.example');
  p.disparar({ data: { source: 'resqui', type: 'ready', page: 'app' }, origin: 'http://127.0.0.1:5000', source: {} });
  p.doIframe({ source: 'outro', type: 'ready' });
  p.doIframe('texto');
  assert.deepEqual(p.paraExtensao, []);
  assert.deepEqual(p.enviadosAoIframe, [], 'ready forjado não ganha apresentação');
  // Mensagem "da extensão" vinda do iframe não passa por comando do host.
  p.doIframe({ tipo: 'aviso', texto: 'falso' });
  p.disparar({ data: { tipo: 'aviso', texto: 'falso' }, origin: 'https://malicioso.example', source: {} });
  assert.equal(p.elementos.aviso.hidden, true);
});

test('ponte: open-external só passa http e https', () => {
  const p = montarPonte();
  p.doIframe({ source: 'resqui', type: 'open-external', url: 'https://example.com/' });
  p.doIframe({ source: 'resqui', type: 'open-external', url: 'command:workbench.action.reloadWindow' });
  p.doIframe({ source: 'resqui', type: 'open-external', url: 'file:///etc/passwd' });
  assert.deepEqual(p.paraExtensao, [{ type: 'externo', url: 'https://example.com/' }]);
});

test('ponte: tema, recarga e aviso vindos da extensão', () => {
  const p = montarPonte('aviso inicial');
  assert.equal(p.elementos.aviso.hidden, false);
  assert.equal(p.elementos.aviso.textContent, 'aviso inicial');
  p.daExtensao({ tipo: 'tema', valor: 'dark' });
  p.daExtensao({ tipo: 'tema', valor: '<qualquer>' });
  p.daExtensao({ tipo: 'recarregar' });
  assert.deepEqual(p.enviadosAoIframe, [
    { mensagem: { source: 'resqui-host', type: 'theme', value: 'dark' }, origem: 'http://127.0.0.1:5000' },
    { mensagem: { source: 'resqui-host', type: 'theme', value: 'light' }, origem: 'http://127.0.0.1:5000' },
    { mensagem: { source: 'resqui-host', type: 'reload' }, origem: 'http://127.0.0.1:5000' },
  ]);
  p.daExtensao({ tipo: 'aviso', texto: '' });
  assert.equal(p.elementos.aviso.hidden, true);
});

test('ponte: encaminha sessão efêmera apenas quando vinda da extensão', () => {
  const p = montarPonte();
  p.doIframe({ tipo: 'sessao', token: 'forjado' });
  p.daExtensao({ tipo: 'sessao', token: '' });
  p.daExtensao({ tipo: 'sessao', token: 'a'.repeat(513) });
  p.daExtensao({ tipo: 'sessao', token: 'sessao-ok-123' });
  assert.deepEqual(p.enviadosAoIframe, [
    { mensagem: { source: 'resqui-host', type: 'auth', token: 'sessao-ok-123' }, origem: 'http://127.0.0.1:5000' },
  ]);
});

test('ponte: troca de tema antes de a página carregar chega no ready', () => {
  // A aba foi montada no tema claro; o editor troca para o escuro enquanto a
  // página carrega. O postMessage dessa hora se perde (o iframe ainda não é
  // da origem do servidor): o ready seguinte leva o tema atual.
  const p = montarPonte('', 'light');
  p.daExtensao({ tipo: 'tema', valor: 'dark' });
  p.enviadosAoIframe.length = 0; // o que foi mandado antes da carga não chegou
  p.doIframe({ source: 'resqui', type: 'ready', page: 'app' });
  assert.deepEqual(
    p.enviadosAoIframe.map((e) => e.mensagem),
    [
      { source: 'resqui-host', type: 'hello' },
      { source: 'resqui-host', type: 'theme', value: 'dark' },
    ],
  );
  // Cada carga nova (reinício do servidor) recebe o tema de novo.
  p.enviadosAoIframe.length = 0;
  p.daExtensao({ tipo: 'tema', valor: 'light' });
  p.enviadosAoIframe.length = 0;
  p.doIframe({ source: 'resqui', type: 'ready', page: 'app' });
  assert.deepEqual(p.enviadosAoIframe.at(-1)?.mensagem, { source: 'resqui-host', type: 'theme', value: 'light' });
});

test('htmlDaAba leva o tema da montagem para a ponte', () => {
  const html = htmlDaAba({ url: 'http://127.0.0.1:1/', titulo: 't', idioma: 'en', nonce: 'n', textos, tema: 'dark' });
  assert.match(html, /"tema":"dark"/);
});

test('ponte embutida por toString() é JavaScript válido e autocontido', () => {
  const html = htmlDaAba({ url: 'http://127.0.0.1:1/', titulo: 't', idioma: 'en', nonce: 'n', textos });
  const script = html.match(/<script nonce="n">([\s\S]*?)<\/script>/)?.[1] ?? '';
  // Compila sem rodar: um erro de sintaxe aqui só apareceria dentro do editor.
  assert.doesNotThrow(() => new Function('acquireVsCodeApi', 'window', script));
});

test('urlComColecao põe a coleção a abrir no endereço da interface', () => {
  assert.equal(urlComColecao('http://127.0.0.1:1/', 'abc123'), 'http://127.0.0.1:1/?collection=abc123');
  // Na ordem em que a aba monta: coleção, depois tema e idioma (que não a apagam).
  assert.equal(
    urlComIdioma(urlComTema(urlComColecao('http://127.0.0.1:1/', 'abc'), 'dark'), 'es'),
    'http://127.0.0.1:1/?collection=abc&theme=dark&lang=es',
  );
});

test('ponte: abrir coleção antes do ready fica guardado e vai no ready', () => {
  const p = montarPonte();
  p.daExtensao({ tipo: 'abrir-colecao', id: 'primeira' });
  p.daExtensao({ tipo: 'abrir-colecao', id: 'segunda' });
  // Mudança antes do ready não é guardada: a página que carrega já lê a lista nova.
  p.daExtensao({ tipo: 'colecao-mudou', id: 'segunda' });
  assert.equal(p.enviadosAoIframe.length, 0, 'nada vai antes de a página estar pronta');
  p.doIframe({ source: 'resqui', type: 'ready', page: 'app' });
  assert.deepEqual(
    p.enviadosAoIframe.map((e) => e.mensagem),
    [
      { source: 'resqui-host', type: 'hello' },
      { source: 'resqui-host', type: 'theme', value: 'dark' },
      { source: 'resqui-host', type: 'open-collection', id: 'segunda' },
    ],
    'só o último pedido vale',
  );
  // Entregue uma vez: o ready seguinte (a página recarregou) não repete.
  p.enviadosAoIframe.length = 0;
  p.doIframe({ source: 'resqui', type: 'ready', page: 'app' });
  assert.ok(!p.enviadosAoIframe.some((e) => (e.mensagem as { type: string }).type === 'open-collection'));
});

test('ponte: com a página pronta, abrir e mudança vão na hora', () => {
  const p = montarPonte();
  p.doIframe({ source: 'resqui', type: 'ready', page: 'app' });
  p.enviadosAoIframe.length = 0;
  p.daExtensao({ tipo: 'abrir-colecao', id: 'c1' });
  p.daExtensao({ tipo: 'abrir-colecao', id: 'c1', requestId: 'r9' });
  p.daExtensao({ tipo: 'colecao-mudou', id: 'c1' });
  assert.deepEqual(p.enviadosAoIframe, [
    { mensagem: { source: 'resqui-host', type: 'open-collection', id: 'c1' }, origem: 'http://127.0.0.1:5000' },
    { mensagem: { source: 'resqui-host', type: 'open-collection', id: 'c1', requestId: 'r9' }, origem: 'http://127.0.0.1:5000' },
    { mensagem: { source: 'resqui-host', type: 'collection-changed', id: 'c1' }, origem: 'http://127.0.0.1:5000' },
  ]);
});

test('ponte: id de coleção fora do formato, ou pedido vindo do iframe, é ignorado', () => {
  const p = montarPonte();
  p.doIframe({ source: 'resqui', type: 'ready', page: 'app' });
  p.enviadosAoIframe.length = 0;
  for (const id of ['../x', 'a b', '', 42, undefined, 'x'.repeat(129)]) {
    p.daExtensao({ tipo: 'abrir-colecao', id });
    p.daExtensao({ tipo: 'colecao-mudou', id });
  }
  // A página não pode se mandar comandos pela ponte.
  p.doIframe({ tipo: 'abrir-colecao', id: 'c1' });
  p.disparar({ data: { tipo: 'abrir-colecao', id: 'c1' }, origin: 'https://malicioso.example', source: {} });
  assert.deepEqual(p.enviadosAoIframe, []);
});

test('ponte: collections-changed da página vai à extensão, sem dado nenhum dela, só depois do ready', () => {
  const p = montarPonte();
  // Antes do ready a página ainda não recebeu a apresentação: não vale.
  p.doIframe({ source: 'resqui', type: 'collections-changed' });
  assert.deepEqual(p.paraExtensao, []);
  p.doIframe({ source: 'resqui', type: 'ready', page: 'app' });
  p.paraExtensao.length = 0;
  p.doIframe({ source: 'resqui', type: 'collections-changed', id: 'x', extra: '<script>' });
  assert.deepEqual(p.paraExtensao, [{ type: 'colecoes-mudaram' }], 'reescrita só com o tipo');
  // De outra origem, de outra janela, sem o source do resqui ou vindo "da
  // extensão": nada.
  p.paraExtensao.length = 0;
  p.doIframe({ source: 'resqui', type: 'collections-changed' }, 'https://malicioso.example');
  p.disparar({ data: { source: 'resqui', type: 'collections-changed' }, origin: 'http://127.0.0.1:5000', source: {} });
  p.doIframe({ source: 'outro', type: 'collections-changed' });
  p.daExtensao({ source: 'resqui', type: 'collections-changed' });
  assert.deepEqual(p.paraExtensao, []);
  // Do lado da extensão, a forma também é conferida.
  assert.deepEqual(lerMensagemDaAba({ type: 'colecoes-mudaram', id: 'x' }), { type: 'colecoes-mudaram' });
  assert.equal(lerMensagemDaAba({ type: 'collections-changed' }), undefined);
});

test('ponte: collection-changed leva as contagens válidas da extensão; inválidas ficam de fora', () => {
  const p = montarPonte();
  p.doIframe({ source: 'resqui', type: 'ready', page: 'app' });
  p.enviadosAoIframe.length = 0;
  p.daExtensao({ tipo: 'colecao-mudou', id: 'c1', mudancas: { added: 1, updated: 2, removed: 0, total: 9, outra: 'x' } });
  p.daExtensao({ tipo: 'colecao-mudou', id: 'c1' });
  const invalidas: unknown[] = [
    null,
    'muitas',
    { added: -1, updated: 0, removed: 0 },
    { added: 1.5, updated: 0, removed: 0 },
    { added: '1', updated: 0, removed: 0 },
    { added: Number.NaN, updated: 0, removed: 0 },
    { added: Number.POSITIVE_INFINITY, updated: 0, removed: 0 },
    { added: 1, updated: 0 },
  ];
  for (const mudancas of invalidas) p.daExtensao({ tipo: 'colecao-mudou', id: 'c1', mudancas });
  assert.deepEqual(
    p.enviadosAoIframe.map((e) => e.mensagem),
    [
      { source: 'resqui-host', type: 'collection-changed', id: 'c1', changes: { added: 1, updated: 2, removed: 0 } },
      { source: 'resqui-host', type: 'collection-changed', id: 'c1' },
      ...invalidas.map(() => ({ source: 'resqui-host', type: 'collection-changed', id: 'c1' })),
    ],
  );
});

function montarPonteComEstilos(
  iniciais: Record<string, string>,
  tema: 'dark' | 'light' = 'light',
  seguirCoresDoTema = true,
) {
  let vars = { ...iniciais };
  const enviadosAoIframe: { mensagem: unknown; origem: string }[] = [];
  const janelaDoIframe = { postMessage: (mensagem: unknown, origem: string) => enviadosAoIframe.push({ mensagem, origem }) };
  const elemento = (extra: Partial<ElementoDaPonte> = {}): ElementoDaPonte => ({ hidden: false, textContent: '', className: 'estado', ...extra });
  const elementos: Record<string, ElementoDaPonte> = {
    pagina: elemento({ contentWindow: janelaDoIframe }),
    carregando: elemento({ textContent: 'Carregando…' }),
    aviso: elemento({ hidden: true }),
  };
  let ouvinte: ((e: EventoDaPonte) => void) | undefined;
  let aoMutar: (() => void) | undefined;
  let observado = false;
  class ObservadorFalso {
    constructor(cb: () => void) {
      aoMutar = cb;
    }
    observe(_target: unknown, opts: { attributes: boolean; attributeFilter: string[] }) {
      observado = opts.attributes && opts.attributeFilter.includes('style');
    }
  }
  const win: JanelaDaPonte = {
    origin: 'vscode-webview://x',
    document: {
      getElementById: (id) => elementos[id] ?? null,
      documentElement: {},
    },
    getComputedStyle: () => ({
      getPropertyValue: (prop) => vars[prop] ?? '',
    }),
    MutationObserver: ObservadorFalso,
    addEventListener: (_t, f) => {
      ouvinte = f;
    },
    setTimeout: () => 1,
    clearTimeout: () => {},
  };
  ponteDaAba(
    { origem: 'http://127.0.0.1:5000', prazoMs: 15000, semResposta: 'Sem resposta', aviso: '', tema, seguirCoresDoTema },
    win,
    { postMessage: () => {} },
  );
  return {
    enviadosAoIframe,
    observado: () => observado,
    trocarEstilos: (novos: Record<string, string>) => {
      vars = { ...novos };
      aoMutar?.();
    },
    doIframe: (data: unknown) => ouvinte!({ data, origin: 'http://127.0.0.1:5000', source: janelaDoIframe }),
    daExtensao: (data: unknown) => ouvinte!({ data, origin: 'vscode-webview://x', source: {} }),
  };
}

test('ponte: lê cores do tema com fallbacks, descarta transparente e pareia botões', () => {
  const p = montarPonteComEstilos(
    {
      '--vscode-editor-background': '#ffffff',
      '--vscode-foreground': '#333333',
      '--vscode-input-background': '#FFFFFF',
      '--vscode-editorGroupHeader-tabsBackground': '#f3f3f3',
      '--vscode-list-hoverBackground': 'rgba(0, 0, 0, 0)',
      '--vscode-toolbar-hoverBackground': '#e8e8e8',
      // Apenas background de botão, sem foreground: não deve ir sozinho.
      '--vscode-button-background': '#007acc',
      '--vscode-button-secondaryBackground': '#5f6a79',
      '--vscode-button-secondaryForeground': '#ffffff',
      '--vscode-focusBorder': '#0090f1',
    },
    'light',
  );
  p.doIframe({ source: 'resqui', type: 'ready', page: 'app' });
  const msg = p.enviadosAoIframe.at(-1)?.mensagem as { type: string; value: string; tokens?: Record<string, string> };
  assert.equal(msg.type, 'theme');
  assert.equal(msg.value, 'light');
  assert.equal(msg.tokens?.['--background'], '#ffffff');
  assert.equal(msg.tokens?.['--foreground'], '#333333');
  assert.equal(msg.tokens?.['--muted'], '#f3f3f3', 'evita muted igual ao background em tema claro');
  assert.equal(msg.tokens?.['--accent'], '#e8e8e8', 'descarta rgba(0, 0, 0, 0)');
  assert.equal(msg.tokens?.['--primary'], undefined, 'não envia --primary sem --primary-foreground');
  assert.equal(msg.tokens?.['--secondary'], '#5f6a79');
  assert.equal(msg.tokens?.['--secondary-foreground'], '#ffffff');
  assert.equal(msg.tokens?.['--ring'], '#0090f1');
});

test('ponte: MutationObserver detecta troca entre dois temas escuros sem duplicar e respeita seguirCores=false', () => {
  const p = montarPonteComEstilos(
    {
      '--vscode-editor-background': '#1e1e1e',
      '--vscode-button-background': '#0e639c',
      '--vscode-button-foreground': '#ffffff',
    },
    'dark',
  );
  assert.equal(p.observado(), true);
  p.doIframe({ source: 'resqui', type: 'ready', page: 'app' });
  assert.equal(p.enviadosAoIframe.length, 2);

  // Mesmas cores: não reenvia.
  p.trocarEstilos({
    '--vscode-editor-background': '#1e1e1e',
    '--vscode-button-background': '#0e639c',
    '--vscode-button-foreground': '#ffffff',
  });
  assert.equal(p.enviadosAoIframe.length, 2);

  // Cores novas mantendo polaridade escura (ex.: Dark+ -> Dracula): envia atualização.
  p.trocarEstilos({
    '--vscode-editor-background': '#282a36',
    '--vscode-button-background': '#bd93f9',
    '--vscode-button-foreground': '#282a36',
  });
  assert.equal(p.enviadosAoIframe.length, 3);
  const atualizado = p.enviadosAoIframe.at(-1)?.mensagem as { value: string; tokens?: Record<string, string> };
  assert.equal(atualizado.value, 'dark');
  assert.equal(atualizado.tokens?.['--background'], '#282a36');

  // Desligar seguirCores envia apenas a polaridade, sem tokens.
  p.daExtensao({ tipo: 'tema', valor: 'dark', seguirCores: false });
  assert.deepEqual(p.enviadosAoIframe.at(-1)?.mensagem, {
    source: 'resqui-host',
    type: 'theme',
    value: 'dark',
  });
  // Mudança posterior no DOM não dispara envio com seguirCores desligado.
  p.trocarEstilos({ '--vscode-editor-background': '#000000' });
  assert.equal(p.enviadosAoIframe.length, 4);
});
