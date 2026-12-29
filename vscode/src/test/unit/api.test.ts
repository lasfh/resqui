// Testes da chamada comum à API do resqui (puro/api.ts).

import { test } from 'node:test';
import * as assert from 'node:assert/strict';
import { ErroDaApi, UltimoEnvio, chamarApi, criarSessaoDeInterface, motivoDaFalha, type Buscar } from '../../puro/api';

test('toda chamada leva o token, o idioma e o tipo do corpo', async () => {
  const vistos: { metodo: string; url: string; headers: Record<string, string> }[] = [];
  const buscar: Buscar = async (url, init) => {
    vistos.push({ metodo: String(init?.method), url: String(url), headers: init?.headers as Record<string, string> });
    if (init?.method === 'DELETE') return new Response(null, { status: 204 });
    return new Response(JSON.stringify({ ok: true }), { status: 200 });
  };
  const destino = { base: 'http://127.0.0.1:9', token: 'tok', idioma: 'es', buscar };
  await chamarApi(destino, 'POST', '/api/collections/sync', 'sincronização', '{"key":"k"}');
  await chamarApi(destino, 'GET', '/api/collections', 'coleções');
  await chamarApi(destino, 'DELETE', '/api/collections/c1', 'coleção');
  assert.deepEqual(vistos.map((v) => v.metodo), ['POST', 'GET', 'DELETE']);
  for (const v of vistos) {
    assert.equal(v.headers['X-Resqui-Token'], 'tok', v.metodo);
    assert.equal(v.headers['Accept-Language'], 'es', v.metodo);
  }
  assert.equal(vistos[0].headers['Content-Type'], 'application/json');
  assert.equal(vistos[1].headers['Content-Type'], undefined);
  assert.equal(vistos[2].headers['Content-Type'], undefined);
});

test('chamarApi devolve ErroDaApi para respostas inválidas e erros do servidor', async () => {
  const falhar = async (buscar: Buscar) => {
    try {
      await chamarApi({ base: 'http://127.0.0.1:9', token: 'tok', idioma: 'en', buscar }, 'POST', '/api/x', 'teste', '{}');
    } catch (err) {
      return motivoDaFalha(err);
    }
    throw new Error('a chamada deveria falhar');
  };
  assert.deepEqual(await falhar(async () => new Response('{"error":"invalid document"}', { status: 422 })), {
    tipo: 'servidor',
    mensagem: 'invalid document',
  });
  assert.deepEqual(await falhar(async () => new Response('<html>oops</html>', { status: 500 })), { tipo: 'status', status: 500 });
  assert.deepEqual(await falhar(async () => new Response('não é json', { status: 201 })), { tipo: 'inesperado' });
  assert.deepEqual(
    await falhar(async () => {
      throw new TypeError('fetch failed');
    }),
    { tipo: 'rede' },
  );
  assert.deepEqual(
    await falhar(async () => {
      throw new DOMException('The operation was aborted due to timeout', 'TimeoutError');
    }),
    { tipo: 'prazo' },
  );
  assert.deepEqual(motivoDaFalha(new ErroDaApi(413, 'enviar documento: maior que o limite de 32 MiB')), { tipo: 'grande' });
  assert.deepEqual(motivoDaFalha(new Error('qualquer')), { tipo: 'inesperado' });
});

test('UltimoEnvio: voltar ao conteúdo enviado devolve a faixa daquela resposta', () => {
  const a = { pid: 1 };
  const b = { pid: 2 };
  const ultimo = new UltimoEnvio<object>();
  assert.equal(ultimo.avisoSeRepetido(a, 'A'), undefined, 'nada enviado ainda');
  ultimo.registrar(a, 'A', '');
  assert.equal(ultimo.avisoSeRepetido(a, 'A'), '');
  assert.equal(ultimo.avisoSeRepetido(a, 'A + bloco enorme'), undefined);
  assert.equal(ultimo.avisoSeRepetido(b, 'A'), undefined, 'outro processo');
  ultimo.registrar(a, 'quebrado', 'Este documento tem erros');
  assert.equal(ultimo.avisoSeRepetido(a, 'quebrado'), 'Este documento tem erros');
  ultimo.esquecer();
  assert.equal(ultimo.avisoSeRepetido(a, 'quebrado'), undefined);
});

test('criarSessaoDeInterface troca o token mestre por sessionToken efêmero', async () => {
  let recebido: { url: string; method?: string; headers?: Record<string, string>; body?: string } | undefined;
  const buscar: Buscar = async (url, init) => {
    recebido = {
      url: String(url),
      method: init?.method,
      headers: init?.headers as Record<string, string>,
      body: String(init?.body ?? ''),
    };
    return new Response(JSON.stringify({ authenticated: true, sessionToken: 'sessao-efemera-1' }), { status: 200 });
  };
  const tok = await criarSessaoDeInterface({ base: 'http://127.0.0.1:9', token: 'mestre', idioma: 'pt-BR', buscar });
  assert.equal(tok, 'sessao-efemera-1');
  assert.equal(recebido?.url, 'http://127.0.0.1:9/api/auth/session');
  assert.equal(recebido?.method, 'POST');
  assert.equal(recebido?.headers?.['X-Resqui-Token'], 'mestre');
  assert.deepEqual(JSON.parse(recebido?.body ?? '{}'), { mode: 'token' });
});
