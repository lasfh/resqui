// Cliente das coleções sincronizadas contra o "resqui de mentira".

import { after, before, test } from 'node:test';
import * as assert from 'node:assert/strict';
import { readFile, rm } from 'node:fs/promises';
import * as path from 'node:path';
import { GerenteDoServidor, type Instancia } from '../../puro/processo';
import { ClienteDeColecoes, idDeColecaoValido } from '../../puro/colecoes';
import { ErroDaApi, TETO_DO_DOCUMENTO, motivoDaFalha, type Buscar } from '../../puro/api';
import { RAIZ, criarResquiFalso } from './apoio';

let dir = '';
let gerente: GerenteDoServidor;
let inst: Instancia;
let estoque = '';

before(async () => {
  let binario: string;
  ({ dir, binario } = await criarResquiFalso());
  gerente = new GerenteDoServidor({
    preparar: async () => ({ binario, banco: path.join(dir, 'b.db'), porta: 0, idioma: 'pt-BR' }),
  });
  inst = await gerente.garantir();
  estoque = await readFile(path.join(RAIZ, 'fixtures', 'workspace', 'estoque.swagger.json'), 'utf8');
});

after(async () => {
  await gerente.dispose();
  await rm(dir, { recursive: true, force: true });
});

const chamar = (metodo: string, caminho: string, corpo?: unknown) =>
  fetch(inst.url + caminho, {
    method: metodo,
    headers: { 'X-Resqui-Token': inst.token, 'Content-Type': 'application/json', 'Accept-Language': 'en' },
    body: corpo === undefined ? undefined : JSON.stringify(corpo),
  });

test('sincronizar cria, repete sem mudança e atualiza no lugar', async () => {
  const cliente = new ClienteDeColecoes(inst.url, inst.token, 'en');
  const key = 'file:///projeto/estoque.swagger.json';
  const criada = await cliente.sincronizar({ key, path: 'estoque.swagger.json', content: estoque });
  assert.equal(criada.created, true);
  assert.equal(criada.unchanged, false);
  assert.ok(idDeColecaoValido(criada.collection.id));
  assert.deepEqual(criada.collection.source && { key: criada.collection.source.key, path: criada.collection.source.path }, {
    key,
    path: 'estoque.swagger.json',
  });
  assert.ok(criada.requests.added > 0);

  const igual = await cliente.sincronizar({ key, path: 'estoque.swagger.json', content: estoque });
  assert.equal(igual.unchanged, true);
  assert.equal(igual.collection.id, criada.collection.id);

  const trocada = await cliente.sincronizar({ key, path: 'estoque.swagger.json', content: estoque.replace('Lista os produtos', 'Lista todos os produtos') });
  assert.equal(trocada.created, false);
  assert.equal(trocada.unchanged, false);
  assert.equal(trocada.requests.updated, 1);

  // Renomear: a mesma coleção troca de chave.
  const novaChave = 'file:///projeto/renomeado.swagger.json';
  const renomeada = await cliente.sincronizar({ key: novaChave, previousKey: key, path: 'renomeado.swagger.json', content: estoque });
  assert.equal(renomeada.collection.id, criada.collection.id);
  assert.equal(renomeada.collection.source?.key, novaChave);

  const lista = await cliente.listar();
  assert.deepEqual(
    lista.filter((c) => c.source).map((c) => c.id),
    [criada.collection.id],
  );

  // Coleção sincronizada é somente leitura pela API (403 com a mensagem no idioma pedido).
  type No = { id: string; children?: No[] };
  const arvore = (await (await chamar('GET', `/api/collections/${criada.collection.id}/tree`)).json()) as No[];
  const umaRequisicao = arvore.flatMap((n): No[] => n.children ?? [n])[0].id;
  const recusa = await chamar('PUT', `/api/requests/${umaRequisicao}`, { name: 'outro' });
  assert.equal(recusa.status, 403);
  assert.match(((await recusa.json()) as { error: string }).error, /read-only/);

  // Desvinculada (pela tela, que é quem desvincula), a lista não a mostra
  // mais vinculada e a requisição volta a ser editável.
  assert.equal((await chamar('DELETE', `/api/collections/${criada.collection.id}/source`)).status, 200);
  assert.equal((await cliente.listar()).find((c) => c.id === criada.collection.id)?.source, undefined);
  assert.equal((await chamar('PUT', `/api/requests/${umaRequisicao}`, { name: 'agora pode' })).status, 200);
});

test('documento inválido é 422 com a mensagem do servidor, e nada muda', async () => {
  const cliente = new ClienteDeColecoes(inst.url, inst.token, 'es');
  const key = 'file:///projeto/quebrado.swagger.json';
  for (const content of ['{"swagger": "2.0", "paths": ', '{"info": {"_postman_id": "x"}, "item": []}', 'não é documento']) {
    await assert.rejects(cliente.sincronizar({ key, path: 'quebrado.swagger.json', content }), (e: unknown) => {
      assert.ok(e instanceof ErroDaApi && e.documentoInvalido, content);
      assert.deepEqual(motivoDaFalha(e), { tipo: 'servidor', mensagem: 'el contenido no es un documento Swagger 2.0 u OpenAPI 3 legible' });
      return true;
    });
  }
  assert.ok(!(await cliente.listar()).some((c) => c.source?.key === key));
});

test('chave e chave anterior de coleções diferentes: 409', async () => {
  const cliente = new ClienteDeColecoes(inst.url, inst.token, 'en');
  await cliente.sincronizar({ key: 'file:///a.json', path: 'a.json', content: estoque });
  await cliente.sincronizar({ key: 'file:///b.json', path: 'b.json', content: estoque });
  await assert.rejects(
    cliente.sincronizar({ key: 'file:///a.json', previousKey: 'file:///b.json', path: 'a.json', content: estoque }),
    (e: unknown) => e instanceof ErroDaApi && e.status === 409,
  );
});

test('create false só atualiza: sem coleção, 404 e nada criado', async () => {
  const cliente = new ClienteDeColecoes(inst.url, inst.token, 'en');
  const chave = 'file:///so-atualiza.json';
  await assert.rejects(
    cliente.sincronizar({ key: chave, path: 'so-atualiza.json', content: estoque, create: false }),
    (e: unknown) => e instanceof ErroDaApi && e.status === 404 && e.origem === 'servidor',
  );
  assert.ok(!(await cliente.listar()).some((c) => c.source?.key === chave));
  const criada = await cliente.sincronizar({ key: chave, path: 'so-atualiza.json', content: estoque });
  const depois = await cliente.sincronizar({ key: chave, path: 'so-atualiza.json', content: estoque + ' ', create: false });
  assert.equal(depois.collection.id, criada.collection.id);
  assert.equal(depois.created, false);
});

test('token errado é recusado pelo servidor', async () => {
  const cliente = new ClienteDeColecoes(inst.url, 'outro-token', 'en');
  await assert.rejects(cliente.listar(), (e: unknown) => e instanceof ErroDaApi && e.status === 401);
});

test('toda chamada leva o token, o idioma e o tipo do corpo', async () => {
  const vistos: { metodo: string; url: string; headers: Record<string, string>; corpo: unknown }[] = [];
  const colecao = { id: 'abc123', name: 'C', source: { key: 'file:///x', path: 'x', syncedAt: '' } };
  const buscar: Buscar = async (url, init) => {
    vistos.push({
      metodo: String(init?.method),
      url: String(url),
      headers: init?.headers as Record<string, string>,
      corpo: init?.body === undefined ? undefined : JSON.parse(String(init.body)),
    });
    if (init?.method === 'GET') return new Response(JSON.stringify([colecao]), { status: 200 });
    return new Response(JSON.stringify({ collection: colecao, created: true }), { status: 201 });
  };
  const cliente = new ClienteDeColecoes('http://127.0.0.1:9', 'tok', 'pt-BR', buscar);
  const r = await cliente.sincronizar({ key: 'file:///x', previousKey: 'file:///y', path: 'x', content: 'swagger: "2.0"' });
  assert.equal(r.created, true);
  assert.equal(r.unchanged, false);
  // Campo que o servidor não mandou vem zerado, não undefined.
  assert.deepEqual(r.requests, { added: 0, updated: 0, removed: 0, total: 0 });
  assert.deepEqual(r.orphanFlowSteps, []);
  assert.deepEqual(await cliente.listar(), [colecao]);
  assert.deepEqual(
    vistos.map((v) => `${v.metodo} ${v.url}`),
    ['POST http://127.0.0.1:9/api/collections/sync', 'GET http://127.0.0.1:9/api/collections'],
  );
  assert.deepEqual(vistos[0].corpo, { key: 'file:///x', previousKey: 'file:///y', path: 'x', content: 'swagger: "2.0"' });
  for (const v of vistos) {
    assert.equal(v.headers['X-Resqui-Token'], 'tok', v.metodo);
    assert.equal(v.headers['Accept-Language'], 'pt-BR', v.metodo);
  }
  assert.equal(vistos[0].headers['Content-Type'], 'application/json');
  assert.equal(vistos[1].headers['Content-Type'], undefined);
});

test('resposta fora do formato: id estranho é recusado, coleção estranha sai da lista', async () => {
  const resposta = (corpo: unknown, status = 200): Buscar => async () => new Response(JSON.stringify(corpo), { status });
  const com = (b: Buscar) => new ClienteDeColecoes('http://127.0.0.1:9', 'tok', 'en', b);
  await assert.rejects(com(resposta({ collection: { id: '../../x' } })).sincronizar({ key: 'k', path: 'p', content: 'c' }), ErroDaApi);
  await assert.rejects(com(resposta({ nada: 1 })).listar(), ErroDaApi);
  assert.deepEqual(await com(resposta([{ id: 'ok1', name: 'A' }, { id: 'não ok' }, null, { id: 'ok2', name: 'B', source: { key: '' } }])).listar(), [
    { id: 'ok1', name: 'A' },
    { id: 'ok2', name: 'B' },
  ]);
  // Passos órfãos com contagem que não é número não viram aviso.
  const r = await com(
    resposta({ collection: { id: 'c1', name: 'C' }, orphanFlowSteps: [{ flowId: 'f', flowName: 'Login', steps: 2 }, { flowName: 'x', steps: 'muitos' }] }),
  ).sincronizar({ key: 'k', path: 'p', content: 'c' });
  assert.deepEqual(r.orphanFlowSteps, [{ flowId: 'f', flowName: 'Login', steps: 2 }]);
});

test('documento acima do teto não sai da extensão', async () => {
  let chamadas = 0;
  const buscar: Buscar = async () => {
    chamadas++;
    return new Response('{}');
  };
  const cliente = new ClienteDeColecoes('http://127.0.0.1:9', 'tok', 'en', buscar);
  await assert.rejects(cliente.sincronizar({ key: 'k', path: 'p', content: 'x'.repeat(TETO_DO_DOCUMENTO + 1) }), (e: unknown) => {
    assert.ok(e instanceof ErroDaApi && e.status === 413);
    assert.deepEqual(motivoDaFalha(e), { tipo: 'grande' });
    return true;
  });
  assert.equal(chamadas, 0);
});

test('idDeColecaoValido aceita só o alfabeto dos ids', () => {
  for (const ok of ['a', '0123456789abcdef0123456789abcdef', 'A_b-9']) assert.equal(idDeColecaoValido(ok), true, ok);
  for (const ruim of ['', '../x', 'a b', 'a?b', 'a/b', 'x'.repeat(129), 42, undefined]) assert.equal(idDeColecaoValido(ruim), false, String(ruim));
});
