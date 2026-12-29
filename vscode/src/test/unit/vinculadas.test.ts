// Decisões das coleções sincronizadas: o que acompanhar, com que chave e o
// que avisar.

import { test } from 'node:test';
import * as assert from 'node:assert/strict';
import type { ColecaoResumida, ResultadoDaSincronizacao } from '../../puro/colecoes';
import { ErroDaApi } from '../../puro/api';
import {
  avisoDepoisDoSucesso,
  binarioSemSincronizacao,
  chaveCabe,
  chaveDentroDasPastas,
  chaveDepoisDeRenomear,
  colecaoDoVinculo,
  colecoesIrmasVinculadas,
  destinoDaFalhaDeFundo,
  interfaceDeveRecarregar,
  juntarAvisos,
  mudancasParaAInterface,
  pedidoDeSincronizacao,
  precisaEnviar,
  reconciliar,
  renomearVinculo,
  rotuloDoCaminho,
} from '../../puro/vinculadas';

const PASTA = 'file:///home/ana/projeto';
const vinculada = (id: string, key: string): ColecaoResumida => ({ id, name: id, source: { key, path: '', syncedAt: '' } });

function resultado(extra: Partial<ResultadoDaSincronizacao> = {}): ResultadoDaSincronizacao {
  return {
    collection: { id: 'c1', name: 'C' },
    created: false,
    unchanged: false,
    requests: { added: 0, updated: 0, removed: 0, total: 0 },
    folders: { added: 0, removed: 0, total: 0 },
    variablesAdded: [],
    orphanFlowSteps: [],
    warnings: [],
    ...extra,
  };
}

test('chaveDentroDasPastas: só arquivo dentro de uma pasta do workspace', () => {
  const pastas = [PASTA, 'file:///outra/raiz/'];
  const dentro = [
    `${PASTA}/swagger.json`,
    `${PASTA}/api/v1/openapi.yaml`,
    `${PASTA}/api/api%5Bv2%5D.openapi.yaml`,
    'file:///outra/raiz/x.json',
  ];
  for (const c of dentro) assert.equal(chaveDentroDasPastas(c, pastas), true, c);
  const fora = [
    'file:///home/ana/projeto-irmao/swagger.json', // prefixo sem a barra
    'file:///home/ana/swagger.json',
    PASTA, // a própria pasta
    `${PASTA}/`,
    `${PASTA}/../segredo.json`,
    `${PASTA}/api/%2E%2E/%2e%2e/segredo.json`,
    `${PASTA}/api/%2Fetc%2Fpasswd`,
    `${PASTA}/a//b.json`,
    `${PASTA}/a.json?x=1`,
    `${PASTA}/a.json#frag`,
    `${PASTA}/%E0%A4%A.json`, // escape quebrado
    'https://exemplo.com/swagger.json',
    'vscode-remote://ssh/home/ana/projeto/swagger.json',
  ];
  for (const c of fora) assert.equal(chaveDentroDasPastas(c, pastas), false, c);
  assert.equal(chaveDentroDasPastas(`${PASTA}/a.json`, []), false, 'sem workspace aberto, nada');
});

test('reconciliar: a lista do servidor manda', () => {
  const lista = [
    vinculada('c1', `${PASTA}/a.json`),
    vinculada('c2', `${PASTA}/b.json`),
    vinculada('c3', 'file:///fora/c.json'),
    { id: 'c4', name: 'comum' },
    vinculada('c5', `${PASTA}/renomeado-no-servidor.json`),
  ];
  const r = reconciliar(lista, [PASTA], [
    { chave: `${PASTA}/a.json` }, // já acompanhada: nada a fazer
    { chave: `${PASTA}/apagada.json` }, // sumiu da lista: para
    { chave: `${PASTA}/novo-nome.json`, anterior: `${PASTA}/renomeado-no-servidor.json` }, // renomeada, troca pendente
  ]);
  assert.deepEqual(r.acompanhar, [{ chave: `${PASTA}/b.json`, id: 'c2' }]);
  assert.deepEqual(r.parar, [`${PASTA}/apagada.json`]);
});

test('reconciliar: coleção desvinculada pela tela deixa de ser acompanhada e nada é recriado', () => {
  // A coleção continua no banco, mas sem source: não está mais vinculada.
  const r = reconciliar([{ id: 'c1', name: 'agora comum' }], [PASTA], [{ chave: `${PASTA}/a.json` }]);
  assert.deepEqual(r, { acompanhar: [], parar: [`${PASTA}/a.json`] });
});

test('reconciliar: duas coleções com a mesma chave viram um vínculo só', () => {
  const r = reconciliar([vinculada('c1', `${PASTA}/a.json`), vinculada('c2', `${PASTA}/a.json`)], [PASTA], []);
  assert.deepEqual(r.acompanhar, [{ chave: `${PASTA}/a.json`, id: 'c1' }]);
});

test('colecaoDoVinculo acha pela chave ou, com a troca pendente, pela anterior', () => {
  const lista = [vinculada('c1', `${PASTA}/a.json`), { id: 'c2', name: 'comum' }];
  assert.equal(colecaoDoVinculo(lista, { chave: `${PASTA}/a.json` })?.id, 'c1');
  assert.equal(colecaoDoVinculo(lista, { chave: `${PASTA}/b.json`, anterior: `${PASTA}/a.json` })?.id, 'c1');
  assert.equal(colecaoDoVinculo(lista, { chave: `${PASTA}/b.json` }), undefined, 'apagada: a sincronização de fundo para');
  assert.equal(colecaoDoVinculo([], { chave: `${PASTA}/a.json` }), undefined);
});

test('colecoesIrmasVinculadas acha irmãos na mesma pasta por prioridade de formato', () => {
  const lista = [
    vinculada('yml', `${PASTA}/docs/swagger.yml`),
    vinculada('json', `${PASTA}/docs/swagger.json`),
    vinculada('yaml', `${PASTA}/docs/swagger.yaml`),
    vinculada('outra-pasta', `${PASTA}/api/swagger.json`),
    vinculada('outro-nome', `${PASTA}/docs/openapi.json`),
    { id: 'comum', name: 'sem source' },
  ];
  assert.deepEqual(
    colecoesIrmasVinculadas(lista, `${PASTA}/docs/swagger.yaml`).map((c) => c.id),
    ['json', 'yml'],
  );
  assert.deepEqual(
    colecoesIrmasVinculadas(lista, `${PASTA}/docs/swagger.json`).map((c) => c.id),
    ['yaml', 'yml'],
  );
});

test('chaveDepoisDeRenomear: o arquivo e o que está dentro de uma pasta renomeada', () => {
  assert.equal(chaveDepoisDeRenomear(`${PASTA}/a.json`, `${PASTA}/a.json`, `${PASTA}/b.json`), `${PASTA}/b.json`);
  assert.equal(chaveDepoisDeRenomear(`${PASTA}/api/a.json`, `${PASTA}/api`, `${PASTA}/docs`), `${PASTA}/docs/a.json`);
  assert.equal(chaveDepoisDeRenomear(`${PASTA}/api/v1/a.json`, `${PASTA}/api/`, `${PASTA}/docs/`), `${PASTA}/docs/v1/a.json`);
  assert.equal(chaveDepoisDeRenomear(`${PASTA}/api2/a.json`, `${PASTA}/api`, `${PASTA}/docs`), undefined, 'prefixo sem a barra não é a pasta');
  assert.equal(chaveDepoisDeRenomear(`${PASTA}/x.json`, `${PASTA}/a.json`, `${PASTA}/b.json`), undefined);
});

test('renomearVinculo guarda a chave que o servidor conhece', () => {
  const a = `${PASTA}/a.json`;
  const b = `${PASTA}/b.json`;
  const c = `${PASTA}/c.json`;
  assert.deepEqual(renomearVinculo({ chave: a }, a, b), { chave: b, anterior: a });
  // Duas renomeações antes de o servidor saber da primeira: vai a original.
  assert.deepEqual(renomearVinculo({ chave: b, anterior: a }, b, c), { chave: c, anterior: a });
  // Voltou ao nome que o servidor conhece: não há troca a mandar.
  assert.deepEqual(renomearVinculo({ chave: b, anterior: a }, b, a), { chave: a });
  assert.equal(renomearVinculo({ chave: a }, c, b), undefined);
});

test('pedidoDeSincronizacao leva previousKey só com troca pendente', () => {
  assert.deepEqual(pedidoDeSincronizacao({ chave: 'k' }, 'api/a.json', 'conteudo', true), { key: 'k', path: 'api/a.json', content: 'conteudo' });
  assert.deepEqual(pedidoDeSincronizacao({ chave: 'k', anterior: 'antiga' }, 'a.json', 'c', true), {
    key: 'k',
    previousKey: 'antiga',
    path: 'a.json',
    content: 'c',
  });
  assert.equal(pedidoDeSincronizacao({ chave: 'k', anterior: 'k' }, 'a', 'c', true).previousKey, undefined);
});

test('pedidoDeSincronizacao: só o comando cria; o fundo manda create false', () => {
  assert.equal(pedidoDeSincronizacao({ chave: 'k' }, 'a', 'c', true).create, undefined);
  assert.deepEqual(pedidoDeSincronizacao({ chave: 'k', anterior: 'j' }, 'a', 'c', false), {
    key: 'k',
    previousKey: 'j',
    path: 'a',
    content: 'c',
    create: false,
  });
});

test('precisaEnviar: conteúdo repetido só vai se a chave mudou', () => {
  assert.equal(precisaEnviar({ chave: 'k' }, false), true);
  assert.equal(precisaEnviar({ chave: 'k' }, true), false);
  assert.equal(precisaEnviar({ chave: 'k', anterior: 'j' }, true), true);
  // A faixa diz que o arquivo não pôde ser sincronizado (409, 413, 500…) e
  // ele voltou ao conteúdo aceito antes da falha: vai, e o sucesso tira o
  // aviso (avisoDepoisDoSucesso) — senão a faixa ficaria errada para sempre.
  assert.equal(precisaEnviar({ chave: 'k', aviso: { tipo: 'erro', mensagem: 'conflito' } }, true), true);
  // Documento inválido fica registrado como último envio: repetir não muda nada.
  assert.equal(precisaEnviar({ chave: 'k', aviso: { tipo: 'invalido', mensagem: 'x' } }, true), false);
  assert.equal(precisaEnviar({ chave: 'k', aviso: { tipo: 'orfaos', fluxos: [] } }, true), false);
});

test('chaveCabe e rotuloDoCaminho respeitam os tetos do servidor', () => {
  assert.equal(chaveCabe('file:///a'), true);
  assert.equal(chaveCabe(''), false);
  assert.equal(chaveCabe('x'.repeat(2048)), true);
  assert.equal(chaveCabe('x'.repeat(2049)), false);
  assert.equal(chaveCabe('ç'.repeat(1025)), false, 'o teto é em bytes');
  assert.equal(rotuloDoCaminho('api/a.json'), 'api/a.json');
  const longo = 'pasta/'.repeat(300) + 'documentação.json';
  const r = rotuloDoCaminho(longo);
  assert.ok(Buffer.byteLength(r, 'utf8') <= 1024, 'cabe no teto');
  assert.ok(r.startsWith('…') && r.endsWith('documentação.json'), 'corta o começo e mantém o nome');
  // Não parte um caractere de vários bytes ao meio.
  const r2 = rotuloDoCaminho('ção'.repeat(20), 10);
  assert.ok(Buffer.byteLength(r2, 'utf8') <= 10);
  assert.doesNotMatch(r2, /�/);
});

test('interfaceDeveRecarregar: só quando algo mudou', () => {
  assert.equal(interfaceDeveRecarregar(resultado({ unchanged: true })), false);
  assert.equal(interfaceDeveRecarregar(resultado()), true);
  assert.equal(interfaceDeveRecarregar(resultado({ created: true })), true);
});

test('avisoDepoisDoSucesso: órfãos ficam até a próxima mudança; documento inválido sai com o primeiro válido', () => {
  const orfaos = [{ flowId: 'f1', flowName: 'Login', steps: 2 }];
  const comOrfaos = avisoDepoisDoSucesso(undefined, resultado({ orphanFlowSteps: orfaos }));
  assert.deepEqual(comOrfaos, { tipo: 'orfaos', fluxos: orfaos });
  assert.deepEqual(avisoDepoisDoSucesso(comOrfaos, resultado({ unchanged: true })), comOrfaos, 'sem mudança não diz que passou');
  assert.equal(avisoDepoisDoSucesso(comOrfaos, resultado()), undefined);
  const invalido = { tipo: 'invalido' as const, mensagem: 'x' };
  assert.equal(avisoDepoisDoSucesso(invalido, resultado({ unchanged: true })), undefined, 'voltou ao último conteúdo válido');
  assert.equal(avisoDepoisDoSucesso(invalido, resultado()), undefined);
  // O erro do servidor (409…) sai com a primeira sincronização que dá certo.
  const erro = { tipo: 'erro' as const, mensagem: 'conflito' };
  assert.equal(avisoDepoisDoSucesso(erro, resultado({ unchanged: true })), undefined);
  assert.equal(avisoDepoisDoSucesso(erro, resultado()), undefined);
});

test('binarioSemSincronizacao: 404 ou 405 do servidor no comando é binário antigo sem sincronização', () => {
  // O Go antigo responde 405 em texto ("Method Not Allowed"): origem status.
  assert.equal(binarioSemSincronizacao(new ErroDaApi(405, 'post sincronização da coleção: status 405', 'status')), true);
  assert.equal(binarioSemSincronizacao(new ErroDaApi(404, 'rota desconhecida', 'servidor')), true);
  assert.equal(binarioSemSincronizacao(new ErroDaApi(404, 'post: status 404', 'status')), true);
  for (const outro of [
    new ErroDaApi(422, 'documento inválido', 'servidor'),
    new ErroDaApi(409, 'conflito', 'servidor'),
    new ErroDaApi(404, 'local', 'local'),
    new ErroDaApi(405, 'resposta estranha', 'resposta'),
    new TypeError('fetch failed'),
  ]) {
    assert.equal(binarioSemSincronizacao(outro), false, String(outro));
  }
});

test('destinoDaFalhaDeFundo: 404 solta, 422 já está na faixa, outro erro do servidor vai para a faixa', () => {
  const casos: [unknown, string][] = [
    [new ErroDaApi(404, 'nenhuma coleção está sincronizada', 'servidor'), 'soltar'],
    [new ErroDaApi(422, 'documento inválido', 'servidor'), 'invalido'],
    [new ErroDaApi(409, 'key e previousKey são de coleções diferentes', 'servidor'), 'faixa'],
    [new ErroDaApi(500, 'erro interno', 'servidor'), 'faixa'],
    [new ErroDaApi(502, 'post: status 502', 'status'), 'faixa'],
    // Grande demais, conferido aqui (leitura ou envio) ou no servidor.
    [new ErroDaApi(413, 'ler documento: maior que 32 MiB'), 'faixa'],
    [new ErroDaApi(413, 'grande demais', 'servidor'), 'faixa'],
    // Rede, prazo e resposta estranha: a próxima mudança ou subida tenta de novo.
    [new TypeError('fetch failed'), 'log'],
    [Object.assign(new Error('timeout'), { name: 'TimeoutError' }), 'log'],
    [new ErroDaApi(200, 'resposta não é JSON', 'resposta'), 'log'],
  ];
  for (const [err, esperado] of casos) assert.equal(destinoDaFalhaDeFundo(err), esperado, String(err));
});

test('mudancasParaAInterface: contagens só no fundo e só com mudança', () => {
  const mudou = resultado({ requests: { added: 1, updated: 2, removed: 3, total: 9 } });
  assert.deepEqual(mudancasParaAInterface(mudou, true), { added: 1, updated: 2, removed: 3 });
  assert.equal(mudancasParaAInterface(mudou, false), undefined, 'o comando, que a pessoa pediu, não leva contagens');
  assert.equal(mudancasParaAInterface(resultado({ unchanged: true }), true), undefined);
  // Renomeado com o mesmo conteúdo: mudou (a chave), com as contagens zeradas.
  assert.deepEqual(mudancasParaAInterface(resultado(), true), { added: 0, updated: 0, removed: 0 });
  // O que não é inteiro ≥ 0 vira zero.
  const estranho = resultado({ requests: { added: -1, updated: 1.5, removed: Number.MAX_SAFE_INTEGER + 2, total: 0 } });
  assert.deepEqual(mudancasParaAInterface(estranho, true), { added: 0, updated: 0, removed: 0 });
});

test('juntarAvisos: uma linha por aviso, sem repetição nem linha vazia', () => {
  assert.equal(juntarAvisos([]), '');
  assert.equal(juntarAvisos(['a', '', 'b', 'a']), 'a\nb');
});
