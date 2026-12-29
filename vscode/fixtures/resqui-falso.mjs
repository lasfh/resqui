// "Resqui de mentira": dublê do binário real para os testes da extensão.
// Implementa o subconjunto do protocolo gerenciado (flags, RESQUI_TOKEN, linha
// ready, encerramento no EOF de stdin, frame-ancestors e mensagens da aba) e as
// rotas de coleções sincronizadas persistidas em JSON no arquivo de -db.
//
// Variáveis de ambiente só do dublê:
//   RESQUI_FALSO_MODO       antigo | sem-pronto | lixo | falha | teimoso | token-partido | linha-longa
//   RESQUI_FALSO_REGISTRO   arquivo JSONL de inícios ({pid, args, lang}); no modo
//                           linha-longa, grava o token em <registro>.token
//
// Rotas só do dublê:
//   GET  /__teste/estado    estado observado da página e POSTs /api/collections/sync
//   POST /__teste/evento    registra evento recebido do pai
//   POST /__teste/fluxo     cria fluxo com passo apontando para uma requisição
//   POST /__teste/avisar    enfileira envio de collections-changed pela página

import { createHash, randomBytes, timingSafeEqual } from 'node:crypto';
import { appendFileSync, readFileSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:http';

const modo = process.env.RESQUI_FALSO_MODO ?? '';

const conhecidas = { addr: 'valor', db: 'valor', embed: 'valor', managed: 'bool' };
if (modo === 'antigo') {
  delete conhecidas.managed;
  delete conhecidas.embed;
}
const flags = {};
const argv = process.argv.slice(2);
for (let i = 0; i < argv.length; i++) {
  const nome = argv[i].replace(/^--?/, '').split('=')[0];
  if (!(nome in conhecidas)) {
    process.stderr.write(`flag provided but not defined: -${nome}\nUsage of resqui:\n`);
    process.exit(2);
  }
  if (conhecidas[nome] === 'bool') flags[nome] = true;
  else flags[nome] = argv[++i];
}

const token = process.env.RESQUI_TOKEN ?? '';
if (token === '') {
  process.stderr.write('level=ERROR msg="RESQUI_TOKEN ausente: o dublê exige o token pelo ambiente"\n');
  process.exit(1);
}
if (flags.embed !== undefined && flags.embed !== 'vscode') {
  process.stderr.write(`level=ERROR msg="valor de -embed não aceito: ${flags.embed} (aceitos: vscode)"\n`);
  process.exit(1);
}
if (modo === 'falha') {
  process.stderr.write('level=ERROR msg="abrir banco: arquivo travado"\n');
  process.exit(1);
}

if (process.env.RESQUI_FALSO_REGISTRO) {
  appendFileSync(
    process.env.RESQUI_FALSO_REGISTRO,
    JSON.stringify({
      pid: process.pid,
      args: process.argv.slice(2),
      lang: process.env.RESQUI_LANG ?? '',
      workspaces: process.env.RESQUI_WORKSPACES ?? '',
    }) + '\n',
  );
}

// Como o resqui real com -v: o token aparece no log de depuração. A extensão
// precisa apagá-lo antes de escrever no canal de saída.
process.stderr.write(`level=DEBUG msg="token de acesso à API" valor=${token}\n`);
// "token-partido": o token chega em duas escritas separadas no tempo, e o
// pipe entrega cada uma num pedaço — o apagamento tem de olhar a linha
// inteira, não o pedaço.
if (modo === 'token-partido') {
  process.stderr.write(`level=DEBUG msg="token partido" valor=${token.slice(0, 20)}`);
  // Pausa síncrona: nada mais escreve no meio da linha (como no slog, que
  // escreve a linha de uma vez), mas o leitor já recebeu a primeira metade.
  Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 80);
  process.stderr.write(`${token.slice(20)} fim=1\n`);
}

// "linha-longa": mais que o teto da saída guardada (8 KiB) sem "\n", com o
// token inteiro no meio e outro partido entre duas escritas, bem depois do
// ponto em que a extensão despeja o que já não pode ser começo de token. Sai
// antes do ready, para a saída de erro guardada aparecer na falha.
if (modo === 'linha-longa') {
  if (process.env.RESQUI_FALSO_REGISTRO) appendFileSync(process.env.RESQUI_FALSO_REGISTRO + '.token', token + '\n');
  const pausa = () => Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 80);
  process.stderr.write(`level=DEBUG msg="linha longa" ${'a'.repeat(5000)} valor=${token} meio ${'b'.repeat(5000)} valor=${token.slice(0, 20)}`);
  pausa();
  process.stderr.write(`${token.slice(20)} fim=2 ${'c'.repeat(9000)}`);
  pausa();
  // No macOS a escrita num pipe é assíncrona: sair antes do fim dela perderia
  // a linha. O await de topo segura o resto do módulo (o servidor nem sobe).
  await new Promise((r) => process.stderr.write('\n', r));
  process.exit(3);
}

const app = {
  cargas: 0,
  temas: [],
  temaInicial: '',
  idiomaInicial: '',
  apresentacoes: 0,
  autenticacoes: 0,
  autenticouComSessaoDistinta: false,
  colecaoInicial: '',
  comandos: [],
  avisosPendentes: 0,
  avisosMandados: 0,
};
const sessoesHeader = new Set();
const ticketsWS = new Set();
// Cada POST /api/collections/sync recebido: o teste confere que um arquivo
// recusado pela extensão nem chegou a ser mandado.
const pedidosDeSincronizacao = [];
// Coleções e fluxos, gravados no arquivo do -db (veja salvar).
let banco = { colecoes: [], fluxos: [] };
try {
  if (flags.db) banco = JSON.parse(readFileSync(flags.db, 'utf8'));
} catch {
  // banco novo (ou de outro programa): começa vazio
}
function salvar() {
  if (flags.db) writeFileSync(flags.db, JSON.stringify(banco));
}
const tokenEsperado = Buffer.from(token);

function tokenValido(req) {
  const valor = String(req.headers['x-resqui-token'] ?? '');
  if (sessoesHeader.has(valor)) return true;
  const recebido = Buffer.from(valor);
  return recebido.length === tokenEsperado.length && timingSafeEqual(recebido, tokenEsperado);
}

function tokenMestreValido(req) {
  const recebido = Buffer.from(String(req.headers['x-resqui-token'] ?? ''));
  return recebido.length === tokenEsperado.length && timingSafeEqual(recebido, tokenEsperado);
}

function json(res, status, corpo) {
  res.writeHead(status, { 'Content-Type': 'application/json; charset=utf-8' });
  res.end(corpo === undefined ? '' : JSON.stringify(corpo));
}

function lerCorpo(req) {
  return new Promise((resolve, reject) => {
    const partes = [];
    let total = 0;
    req.on('data', (p) => {
      total += p.length;
      if (total > 40 * 1024 * 1024) reject(new Error('corpo grande demais'));
      else partes.push(p);
    });
    req.on('end', () => resolve(Buffer.concat(partes).toString('utf8')));
    req.on('error', reject);
  });
}

const ehDocumento = (t) => /^(openapi|swagger)\s*:\s*["']?\d/m.test(t) || /"(openapi|swagger)"\s*:\s*"\d/.test(t);
const extrair = (t, chave) =>
  (t.match(new RegExp(`^\\s+${chave}\\s*:\\s*["']?([^"'\\n]+?)["']?\\s*$`, 'm')) ??
    t.match(new RegExp(`"${chave}"\\s*:\\s*"([^"]*)"`)) ?? [])[1] ?? '';

function mensagemInvalida(req) {
  const idioma = String(req.headers['accept-language'] ?? '');
  if (idioma.startsWith('en')) return 'content is not a readable Swagger 2.0 or OpenAPI 3 document';
  if (idioma.startsWith('es')) return 'el contenido no es un documento Swagger 2.0 u OpenAPI 3 legible';
  return 'o conteúdo não é um documento Swagger 2.0 ou OpenAPI 3 legível';
}

async function api(req, res, caminho) {
  if (caminho === '/api/auth/status' && req.method === 'GET') {
    return json(res, 200, { authRequired: true, authenticated: tokenValido(req) });
  }
  if (caminho === '/api/auth/session' && req.method === 'POST') {
    let corpo = {};
    try {
      const texto = await lerCorpo(req);
      if (texto) corpo = JSON.parse(texto);
    } catch {
      return json(res, 400, { error: 'corpo inválido' });
    }
    const candidato = typeof corpo.token === 'string' && corpo.token ? corpo.token : String(req.headers['x-resqui-token'] ?? '');
    const buf = Buffer.from(candidato);
    if (buf.length !== tokenEsperado.length || !timingSafeEqual(buf, tokenEsperado)) {
      return json(res, 401, { error: 'token de acesso inválido' });
    }
    if (corpo.mode === 'token') {
      const sessionToken = 'sessao-' + randomBytes(24).toString('base64url');
      sessoesHeader.add(sessionToken);
      return json(res, 200, { authenticated: true, sessionToken });
    }
    return json(res, 200, { authenticated: true });
  }
  if (caminho === '/api/ws/ticket' && req.method === 'POST') {
    if (!tokenValido(req)) return json(res, 401, { error: 'token de acesso ausente ou inválido' });
    const ticket = randomBytes(24).toString('base64url');
    ticketsWS.add(ticket);
    return json(res, 200, { ticket });
  }
  if (caminho === '/api/auth/code' && req.method === 'POST') {
    if (!tokenMestreValido(req)) return json(res, 403, { error: 'apenas o token mestre' });
    return json(res, 200, { code: randomBytes(24).toString('base64url') });
  }
  if (!tokenValido(req)) return json(res, 401, { error: 'token de acesso ausente ou inválido' });
  if (caminho === '/api/network' && req.method === 'GET') {
    return json(res, 200, { allowLAN: false, available: false, managed: true, addresses: [] });
  }
  if (caminho === '/api/network' && req.method === 'PUT') {
    return json(res, 403, { error: 'o acesso na rede local não está disponível no modo gerenciado' });
  }
  if (caminho.startsWith('/api/collections') || caminho.startsWith('/api/requests/')) return colecoes(req, res, caminho);
  return json(res, 404, { error: 'rota desconhecida' });
}

const novoId = () => randomBytes(16).toString('hex');
const METODOS = ['get', 'put', 'post', 'delete', 'options', 'head', 'patch', 'trace'];

// analisar devolve {titulo, descricao, operacoes} ou null para o que não é
// Swagger 2.0/OpenAPI 3 legível (JSON quebrado, coleção do Postman, texto).
function analisar(conteudo) {
  const t = conteudo.trim();
  if (t.startsWith('{')) {
    let doc;
    try {
      doc = JSON.parse(t);
    } catch {
      return null;
    }
    const versao = String(doc?.swagger ?? doc?.openapi ?? '');
    if (!/^\d/.test(versao) || typeof doc.paths !== 'object' || doc.paths === null) return null;
    const operacoes = [];
    for (const [caminho, item] of Object.entries(doc.paths)) {
      for (const metodo of METODOS) {
        const op = item?.[metodo];
        if (!op || typeof op !== 'object') continue;
        const M = metodo.toUpperCase();
        operacoes.push({
          sourceKey: `${M} ${caminho.replace(/\{[^}]*\}/g, '{}')}`,
          name: (op.summary || op.operationId || `${M} ${caminho}`).trim(),
          method: M,
          url: '{{baseUrl}}' + caminho.replace(/\{([^}]*)\}/g, ':$1'),
          pasta: Array.isArray(op.tags) && typeof op.tags[0] === 'string' ? op.tags[0] : '',
        });
      }
    }
    return { titulo: String(doc.info?.title ?? ''), descricao: String(doc.info?.description ?? ''), operacoes };
  }
  if (!ehDocumento(t)) return null;
  return { titulo: extrair(t, 'title'), descricao: '', operacoes: [] };
}

function mensagemSomenteLeitura(req, c) {
  const idioma = String(req.headers['accept-language'] ?? '');
  if (idioma.startsWith('en')) return `the collection "${c.name}" is synced with ${c.source.path} and is read-only: edit the source file or unlink the collection`;
  if (idioma.startsWith('es')) return `la colección "${c.name}" está sincronizada con ${c.source.path} y es de solo lectura: modifica el archivo de origen o desvincula la colección`;
  return `a coleção "${c.name}" é sincronizada com ${c.source.path} e é somente leitura: altere o arquivo de origem ou desvincule a coleção`;
}

const publica = (c) => {
  const { hash: _hash, requisicoes: _r, pastas: _p, sincronizacoes: _s, saidas: _saidas, ...resto } = c;
  return resto;
};

function sincronizar(req, res, corpo) {
  const { key, previousKey, path: rotulo, content, create } = corpo ?? {};
  if (typeof key !== 'string' || key === '' || typeof content !== 'string' || content === '') return json(res, 400, { error: 'key e content são obrigatórios' });
  if (previousKey !== undefined && typeof previousKey !== 'string') return json(res, 400, { error: 'previousKey inválido' });
  if (rotulo !== undefined && typeof rotulo !== 'string') return json(res, 400, { error: 'path inválido' });
  if (Buffer.byteLength(key) > 2048 || Buffer.byteLength(rotulo ?? '') > 1024) return json(res, 400, { error: 'key ou path longos demais' });
  const porChave = banco.colecoes.find((c) => c.source?.key === key);
  const porAnterior = previousKey ? banco.colecoes.find((c) => c.source?.key === previousKey) : undefined;
  if (porChave && porAnterior && porChave !== porAnterior) return json(res, 409, { error: 'key e previousKey são de coleções diferentes' });
  // create: false (a sincronização de fundo) só atualiza: sem coleção, 404.
  if (create === false && !porChave && !porAnterior) return json(res, 404, { error: 'nenhuma coleção está sincronizada com este arquivo' });
  const doc = analisar(content);
  if (!doc) return json(res, 422, { error: mensagemInvalida(req) });
  const hash = createHash('sha256').update(content).digest('hex');
  let c = porChave ?? porAnterior;
  const created = !c;
  const zerados = (c) => ({
    requests: { added: 0, updated: 0, removed: 0, total: c.requisicoes.length },
    folders: { added: 0, removed: 0, total: c.pastas.length },
    variablesAdded: [],
    orphanFlowSteps: [],
    warnings: [],
  });
  if (c && c.hash === hash && c.source.key === key) {
    c.sincronizacoes++;
    salvar();
    return json(res, 200, { collection: publica(c), created: false, unchanged: true, ...zerados(c) });
  }
  const agora = new Date().toISOString();
  if (!c) {
    c = { id: novoId(), variables: [], headers: [], createdAt: agora, pastas: [], requisicoes: [], sincronizacoes: 0 };
    banco.colecoes.push(c);
  }
  c.name = doc.titulo || rotulo || 'Coleção';
  c.description = doc.descricao;
  c.source = { key, path: rotulo ?? '', syncedAt: agora };
  c.updatedAt = agora;
  c.hash = hash;
  c.sincronizacoes++;
  const variablesAdded = c.variables.some((v) => v.key === 'baseUrl') ? [] : ['baseUrl'];
  if (variablesAdded.length) c.variables.push({ key: 'baseUrl', value: '', enabled: true });
  // Pastas casam pelo nome; requisições pela identidade da operação.
  const pastas = [];
  const pastasAntes = new Map(c.pastas.map((p) => [p.name, p]));
  let pastasNovas = 0;
  for (const nome of new Set(doc.operacoes.map((o) => o.pasta).filter(Boolean))) {
    let p = pastasAntes.get(nome);
    if (!p) {
      p = { id: novoId(), name: nome };
      pastasNovas++;
    }
    p.position = pastas.length;
    pastas.push(p);
  }
  const antes = new Map(c.requisicoes.map((r) => [r.sourceKey, r]));
  const contagem = { added: 0, updated: 0, removed: 0, total: doc.operacoes.length };
  const requisicoes = doc.operacoes.map((o, posicao) => {
    const folderId = pastas.find((p) => p.name === o.pasta)?.id ?? null;
    const r = antes.get(o.sourceKey);
    const dados = { name: o.name, method: o.method, url: o.url, folderId, sourceKey: o.sourceKey };
    if (!r) {
      contagem.added++;
      // Como o servidor real: a operação que saiu do documento e volta
      // retoma o id de antes, se ninguém o usa (a lembrança é gasta).
      const lembrado = c.saidas?.[o.sourceKey];
      if (lembrado) delete c.saidas[o.sourceKey];
      const livre = lembrado && !banco.colecoes.some((x) => x.requisicoes.some((q) => q.id === lembrado));
      return { id: livre ? lembrado : novoId(), collectionId: c.id, position: posicao, ...dados };
    }
    if (r.name !== o.name || r.method !== o.method || r.url !== o.url || r.folderId !== folderId) contagem.updated++;
    return Object.assign(r, dados, { position: posicao });
  });
  const ficaram = new Set(requisicoes.map((r) => r.id));
  const removidas = c.requisicoes.filter((r) => !ficaram.has(r.id)).map((r) => r.id);
  contagem.removed = removidas.length;
  for (const r of c.requisicoes) {
    if (!ficaram.has(r.id) && r.sourceKey) (c.saidas ??= {})[r.sourceKey] = r.id;
  }
  const orphanFlowSteps = banco.fluxos
    .filter((f) => f.collectionId === c.id)
    .map((f) => ({ flowId: f.id, flowName: f.name, steps: f.steps.filter((s) => removidas.includes(s)).length }))
    .filter((o) => o.steps > 0);
  const pastasRemovidas = c.pastas.filter((p) => !pastas.includes(p)).length;
  c.pastas = pastas;
  c.requisicoes = requisicoes;
  salvar();
  return json(res, created ? 201 : 200, {
    collection: publica(c),
    created,
    unchanged: false,
    requests: contagem,
    folders: { added: pastasNovas, removed: pastasRemovidas, total: pastas.length },
    variablesAdded,
    orphanFlowSteps,
    warnings: [],
  });
}

function arvore(c) {
  const no = (r) => ({ id: r.id, type: 'request', name: r.name, method: r.method, sourceKey: r.sourceKey, parentId: r.folderId, position: r.position });
  return [
    ...c.pastas.map((p) => ({
      id: p.id,
      type: 'folder',
      name: p.name,
      parentId: null,
      position: p.position,
      children: c.requisicoes.filter((r) => r.folderId === p.id).map(no),
    })),
    ...c.requisicoes.filter((r) => r.folderId === null).map(no),
  ];
}

async function colecoes(req, res, caminho) {
  if (caminho === '/api/collections/sync' && req.method === 'POST') {
    if (!String(req.headers['content-type'] ?? '').startsWith('application/json')) return json(res, 400, { error: 'content-type' });
    let corpo;
    try {
      corpo = JSON.parse(await lerCorpo(req));
    } catch {
      return json(res, 400, { error: 'corpo inválido' });
    }
    sincronizar(req, res, corpo);
    pedidosDeSincronizacao.push({ key: String(corpo?.key ?? ''), status: res.statusCode });
    return;
  }
  if (caminho === '/api/collections' && req.method === 'GET') {
    return json(res, 200, [...banco.colecoes].sort((a, b) => a.name.localeCompare(b.name)).map(publica));
  }
  const col = caminho.match(/^\/api\/collections\/([A-Za-z0-9_-]+)(\/source|\/tree)?$/);
  if (col) {
    const c = banco.colecoes.find((x) => x.id === col[1]);
    if (!c) return json(res, 404, { error: 'coleção não encontrada' });
    if (col[2] === '/source' && req.method === 'DELETE') {
      delete c.source;
      delete c.hash;
      // Desvincular esquece as operações que saíram e tira a chave de cada
      // requisição, como o servidor real.
      delete c.saidas;
      for (const r of c.requisicoes) delete r.sourceKey;
      salvar();
      return json(res, 200, publica(c));
    }
    if (col[2] === '/tree' && req.method === 'GET') return json(res, 200, arvore(c));
    if (!col[2] && req.method === 'GET') return json(res, 200, publica(c));
    if (!col[2] && req.method === 'DELETE') {
      banco.colecoes = banco.colecoes.filter((x) => x !== c);
      banco.fluxos = banco.fluxos.filter((f) => f.collectionId !== c.id);
      salvar();
      res.writeHead(204).end();
      return;
    }
    return json(res, 405, { error: 'método' });
  }
  const rq = caminho.match(/^\/api\/requests\/([A-Za-z0-9_-]+)$/);
  if (rq) {
    const c = banco.colecoes.find((x) => x.requisicoes.some((r) => r.id === rq[1]));
    const r = c?.requisicoes.find((x) => x.id === rq[1]);
    if (!r) return json(res, 404, { error: 'requisição não encontrada' });
    if (req.method === 'GET') return json(res, 200, r);
    if (req.method === 'PUT') {
      if (c.source) return json(res, 403, { error: mensagemSomenteLeitura(req, c) });
      let corpo;
      try {
        corpo = JSON.parse(await lerCorpo(req));
      } catch {
        return json(res, 400, { error: 'corpo inválido' });
      }
      if (typeof corpo?.name === 'string') r.name = corpo.name;
      salvar();
      return json(res, 200, r);
    }
    return json(res, 405, { error: 'método' });
  }
  return json(res, 404, { error: 'rota desconhecida' });
}

function pagina(res) {
  const nonce = randomBytes(12).toString('base64');
  const headers = {
    'Content-Type': 'text/html; charset=utf-8',
    'Cache-Control': 'no-store',
    'Content-Security-Policy': `default-src 'none'; script-src 'nonce-${nonce}'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors ${flags.embed === 'vscode' ? 'vscode-webview: vscode-file:' : "'none'"}`,
  };
  if (flags.embed !== 'vscode') headers['X-Frame-Options'] = 'DENY';
  res.writeHead(200, headers);
  res.end(`<!DOCTYPE html><html><head><meta charset="utf-8"><title>Resqui falso</title></head>
<body><h1 id="titulo">Resqui (dublê)</h1>
<p><a href="https://example.com/" target="_blank">link externo</a></p>
<script nonce="${nonce}">
const tema = new URLSearchParams(location.search).get('theme') || '';
document.documentElement.dataset.theme = tema || 'light';
const idioma = new URLSearchParams(location.search).get('lang') || '';
// Como a interface real: ?collection= é a coleção a abrir quando a página nasce.
const colecao = new URLSearchParams(location.search).get('collection') || '';
const registrar = (evento, valor, extra = {}) => fetch('/__teste/evento?' + new URLSearchParams({ evento, valor, ...extra }), { method: 'POST' });
registrar('carga', tema, { idioma, colecao });
// Como na página real: os links só vão ao pai depois que ele se apresenta.
let paiPresente = false;
window.addEventListener('message', (e) => {
  if (e.source !== window.parent || !e.data || e.data.source !== 'resqui-host') return;
  paiPresente = true;
  if (e.data.type === 'hello') registrar('hello', '');
  if (e.data.type === 'auth' && typeof e.data.token === 'string' && e.data.token) {
    registrar('auth', '', { distinta: String(e.data.token.startsWith('sessao-')) });
  }
  if (e.data.type === 'theme') { document.documentElement.dataset.theme = e.data.value; registrar('tema', e.data.value); }
  // A interface real recarrega a lista e ativa (open-collection) ou
  // reconcilia (collection-changed) a coleção; o dublê só registra, com as
  // contagens do collection-changed como vieram.
  if ((e.data.type === 'open-collection' || e.data.type === 'collection-changed') && typeof e.data.id === 'string') {
    registrar('comando', e.data.type, { colecao: e.data.id, changes: 'changes' in e.data ? JSON.stringify(e.data.changes) : '' });
  }
  if (e.data.type === 'hello') consultarAvisos();
});
// O collections-changed que a interface real manda depois de desvincular ou
// excluir: aqui o teste pede (POST /__teste/avisar), e a página, que só fala
// com o pai depois da apresentação, consulta os pedidos.
let consultando = false;
function consultarAvisos() {
  if (consultando) return;
  consultando = true;
  const rodar = async () => {
    try {
      const { pendentes } = await (await fetch('/__teste/avisos-pendentes', { method: 'POST' })).json();
      for (let i = 0; i < pendentes; i++) window.parent.postMessage({ source: 'resqui', type: 'collections-changed' }, '*');
    } catch {}
    setTimeout(rodar, 100);
  };
  rodar();
}
document.addEventListener('click', (e) => {
  const a = e.target.closest && e.target.closest('a[target="_blank"]');
  if (!a || window.parent === window || !paiPresente) return;
  e.preventDefault();
  window.parent.postMessage({ source: 'resqui', type: 'open-external', url: a.href }, '*');
});
if (window.parent !== window) window.parent.postMessage({ source: 'resqui', type: 'ready', page: 'app' }, '*');
</script></body></html>`);
}

const servidor = createServer(async (req, res) => {
  const url = new URL(req.url ?? '/', 'http://127.0.0.1');
  const caminho = url.pathname;
  try {
    if (caminho === '/api/health') return json(res, 200, { status: 'ok' });
    if (caminho.startsWith('/api/')) return await api(req, res, caminho);
    if (caminho === '/__teste/estado') {
      const colecoesDoTeste = banco.colecoes.map((c) => ({
        id: c.id,
        name: c.name,
        source: c.source,
        sincronizacoes: c.sincronizacoes,
        requisicoes: c.requisicoes.map((r) => ({ id: r.id, name: r.name, sourceKey: r.sourceKey, folderId: r.folderId })),
      }));
      return json(res, 200, { app, colecoes: colecoesDoTeste, pedidosDeSincronizacao });
    }
    if (caminho === '/__teste/avisar' && req.method === 'POST') {
      app.avisosPendentes++;
      res.writeHead(204).end();
      return;
    }
    if (caminho === '/__teste/avisos-pendentes' && req.method === 'POST') {
      const pendentes = app.avisosPendentes;
      app.avisosPendentes = 0;
      app.avisosMandados += pendentes;
      return json(res, 200, { pendentes });
    }
    if (caminho === '/__teste/fluxo' && req.method === 'POST') {
      const corpo = JSON.parse(await lerCorpo(req));
      const fluxo = { id: novoId(), name: String(corpo.name ?? 'Fluxo'), collectionId: corpo.collectionId, steps: [corpo.requestId] };
      banco.fluxos.push(fluxo);
      salvar();
      return json(res, 201, fluxo);
    }
    if (caminho === '/__teste/evento' && req.method === 'POST') {
      const p = url.searchParams;
      if (p.get('evento') === 'carga') {
        app.cargas = (app.cargas ?? 0) + 1;
        app.temaInicial = p.get('valor') ?? '';
        app.idiomaInicial = p.get('idioma') ?? '';
        app.colecaoInicial = p.get('colecao') ?? '';
      }
      if (p.get('evento') === 'comando') {
        const changes = p.get('changes') ? JSON.parse(p.get('changes')) : undefined;
        app.comandos.push({ type: p.get('valor'), id: p.get('colecao') ?? '', ...(changes === undefined ? {} : { changes }) });
      }
      if (p.get('evento') === 'tema') app.temas.push(p.get('valor'));
      if (p.get('evento') === 'hello') app.apresentacoes++;
      if (p.get('evento') === 'auth') {
        app.autenticacoes++;
        app.autenticouComSessaoDistinta = p.get('distinta') === 'true';
      }
      res.writeHead(204).end();
      return;
    }
    if (req.method === 'GET' && caminho === '/') return pagina(res);
    json(res, 404, { error: 'não encontrado' });
  } catch (err) {
    json(res, 500, { error: String(err) });
  }
});

const [host, porta] = String(flags.addr ?? '127.0.0.1:0').split(/:(?=\d*$)/);
servidor.on('error', (err) => {
  process.stderr.write(`level=ERROR msg="servidor parou" erro="listen tcp ${flags.addr}: ${err.code === 'EADDRINUSE' ? 'bind: address already in use' : err.message}"\n`);
  process.exit(1);
});
servidor.listen(Number(porta || 0), host || '127.0.0.1', () => {
  const { port } = servidor.address();
  process.stderr.write(`level=INFO msg="interface disponível" url=http://127.0.0.1:${port}\n`);
  if (modo === 'sem-pronto') return;
  if (modo === 'lixo') {
    process.stdout.write('isto não é json\n');
    return;
  }
  if (flags.managed) process.stdout.write(JSON.stringify({ event: 'ready', url: `http://127.0.0.1:${port}`, version: '0.0.0-falso' }) + '\n');
});

function encerrar() {
  servidor.close(() => process.exit(0));
  servidor.closeAllConnections();
}
// Modo gerenciado: a entrada padrão chegando ao fim é o pedido de desligamento.
// "teimoso" ignora, para o teste do prazo de parada (que termina em kill).
if (flags.managed && modo !== 'teimoso') {
  process.stdin.on('end', encerrar);
  process.stdin.resume();
}
process.on('SIGTERM', modo === 'teimoso' ? () => undefined : encerrar);
