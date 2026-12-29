// Gerente do processo contra o "resqui de mentira" (fixtures/resqui-falso.mjs).

import { after, before, test } from 'node:test';
import * as assert from 'node:assert/strict';
import { chmod, readFile, rm, writeFile } from 'node:fs/promises';
import * as net from 'node:net';
import * as path from 'node:path';
import {
  ErroDeSubida,
  GerenteDoServidor,
  formatoExecutavelLinux,
  type Instancia,
  type OpcoesDoGerente,
} from '../../puro/processo';
import { criarResquiFalso, esperarAte, vivo } from './apoio';

let dir = '';
let binario = '';
let contador = 0;
const gerentes: GerenteDoServidor[] = [];

before(async () => {
  ({ dir, binario } = await criarResquiFalso());
});

after(async () => {
  // Nenhum processo do teste sobrevive a ele, passe ou falhe.
  await Promise.all(gerentes.map((g) => g.dispose()));
  await rm(dir, { recursive: true, force: true });
});

interface Montagem {
  gerente: GerenteDoServidor;
  logs: string[];
  registro: string;
  inicios(): Promise<{ pid: number; args: string[]; lang: string; workspaces: string }[]>;
}

function montar(extra: { porta?: number; modo?: string; workspaces?: string[] } & Partial<OpcoesDoGerente> = {}): Montagem {
  const registro = path.join(dir, `registro-${++contador}.jsonl`);
  const logs: string[] = [];
  const gerente = new GerenteDoServidor({
    preparar: async () => ({
      binario,
      banco: path.join(dir, 'com espaço', 'banco do teste.db'),
      porta: extra.porta ?? 0,
      idioma: 'es',
      workspaces: extra.workspaces,
    }),
    log: (_nivel, m) => logs.push(m),
    ambiente: { ...process.env, RESQUI_FALSO_REGISTRO: registro, RESQUI_FALSO_MODO: extra.modo ?? '' },
    ...extra,
  });
  gerentes.push(gerente);
  return {
    gerente,
    logs,
    registro,
    inicios: async () => {
      try {
        return (await readFile(registro, 'utf8')).trim().split('\n').filter(Boolean).map((l) => JSON.parse(l));
      } catch {
        return [];
      }
    },
  };
}

test('garantir sobe o processo com as flags do contrato e o token só no ambiente', async () => {
  const m = montar();
  const i = await m.gerente.garantir();
  assert.match(i.url, /^http:\/\/127\.0\.0\.1:\d+$/);
  assert.equal(i.versao, '0.0.0-falso');
  assert.ok(i.token.length >= 40);
  const [inicio] = await m.inicios();
  assert.deepEqual(inicio.args, [
    '-addr', '127.0.0.1:0',
    '-db', path.join(dir, 'com espaço', 'banco do teste.db'),
    '-managed', '-embed', 'vscode',
  ]);
  assert.equal(inicio.lang, 'es');
  assert.ok(!inicio.args.join(' ').includes(i.token), 'token na linha de comando');
  // O dublê escreve o token na saída de erro, como o resqui com -v: o log não pode tê-lo.
  await esperarAte(() => m.logs.some((l) => l.includes('token de acesso')));
  assert.ok(m.logs.every((l) => !l.includes(i.token)), 'token vazou para o log');
  assert.ok(m.logs.some((l) => l.includes('valor=***')));
  await m.gerente.parar();
});

test('token partido entre dois pedaços do pipe também é apagado do log', async () => {
  const m = montar({ modo: 'token-partido' });
  const i = await m.gerente.garantir();
  await esperarAte(() => m.logs.some((l) => l.includes('token partido')));
  const pedaco = i.token.slice(0, 20);
  assert.ok(m.logs.every((l) => !l.includes(pedaco) && !l.includes(i.token.slice(20))), 'pedaço do token vazou para o log');
  assert.ok(m.logs.some((l) => l.includes('token partido') && l.includes('valor=*** fim=1')));
  await m.gerente.parar();
});

test('linha longa sem quebra não leva o token ao log nem à saída de erro guardada', async () => {
  // O dublê escreve mais que o teto sem "\n", com o token inteiro no meio e
  // outro partido bem na fronteira do despejo, e sai antes do ready: a
  // ErroDeSubida traz a saída de erro guardada.
  const m = montar({ modo: 'linha-longa' });
  const err = await m.gerente.garantir().then(
    () => assert.fail('o dublê sai antes do ready'),
    (e: unknown) => e,
  );
  assert.ok(err instanceof ErroDeSubida && err.tipo === 'saiu', String(err));
  const [inicio] = await m.inicios();
  assert.ok(inicio, 'o dublê começou');
  const token = (await readFile(m.registro + '.token', 'utf8')).trim();
  assert.equal(token.length, 43);
  const textos = [...m.logs, err.saidaDeErro];
  for (const pedaco of [token, token.slice(0, 20), token.slice(20)]) {
    assert.ok(textos.every((t) => !t.includes(pedaco)), `pedaço do token vazou: ${pedaco.length} caracteres`);
  }
  assert.ok(m.logs.join('').includes('valor=*** meio'), 'o token do meio foi apagado, não descartado com o resto');
  assert.ok(m.logs.some((l) => l.includes('valor=*** fim=2')), 'o token partido na fronteira foi apagado');
  assert.ok(err.saidaDeErro.length <= 8 * 1024 + 1, 'a saída de erro guardada respeita o teto');
});

test('executável que o sistema não roda vira falha de início com o código do sistema', async () => {
  const semInterpretador = path.join(dir, 'sem interpretador');
  await writeFile(semInterpretador, '#!/nao/existe/interpretador\n');
  const naoExecutavel = path.join(dir, 'lixo executavel');
  await writeFile(naoExecutavel, Buffer.from(Array.from({ length: 1000 }, (_, i) => (i * 37 + 11) % 256)));
  for (const [binario, codigos] of [
    [naoExecutavel, ['ENOEXEC', 'EBADARCH', 'EFTYPE']],
    [semInterpretador, ['ENOENT']],
  ] as const) {
    await chmod(binario, 0o755);
    const gerente = new GerenteDoServidor({
      preparar: async () => ({ binario, banco: path.join(dir, 'x.db'), porta: 0, idioma: 'en' }),
    });
    gerentes.push(gerente);
    const err = await gerente.garantir().then(
      () => assert.fail('não devia subir'),
      (e: unknown) => e,
    );
    assert.ok(err instanceof ErroDeSubida && err.tipo === 'inicio', String(err));
    assert.ok((codigos as readonly string[]).includes(err.sistema?.codigo ?? ''), `código ${err.sistema?.codigo}`);
    assert.equal(err.sistema?.binario, binario);
  }
});

test('formatoExecutavelLinux reconhece shebang e ELF executável e recusa formatos inválidos', () => {
  const criarElf64LE = (tipo: number, maquina: number): Uint8Array => {
    const buf = new Uint8Array(64);
    buf.set([0x7f, 0x45, 0x4c, 0x46, 2, 1, 1, 0]);
    buf[16] = tipo & 0xff;
    buf[17] = (tipo >> 8) & 0xff;
    buf[18] = maquina & 0xff;
    buf[19] = (maquina >> 8) & 0xff;
    return buf;
  };

  assert.equal(formatoExecutavelLinux(Buffer.from('#!/usr/bin/env node\n'), 'x64'), 'valido');
  assert.equal(formatoExecutavelLinux(criarElf64LE(2, 62), 'x64'), 'valido'); // ET_EXEC x86_64
  assert.equal(formatoExecutavelLinux(criarElf64LE(3, 62), 'x64'), 'valido'); // ET_DYN x86_64
  assert.equal(formatoExecutavelLinux(criarElf64LE(2, 183), 'x64'), 'elf-outra-arquitetura'); // arm64 em x64
  assert.equal(formatoExecutavelLinux(criarElf64LE(2, 62), 'arm64'), 'elf-outra-arquitetura'); // x64 em arm64
  assert.equal(formatoExecutavelLinux(criarElf64LE(1, 62), 'x64'), 'invalido'); // ET_REL
  assert.equal(
    formatoExecutavelLinux(Uint8Array.from([0xcf, 0xfa, 0xed, 0xfe, 7, 0, 0, 1, 3, 0, 0, 0, 2, 0, 0, 0]), 'x64'),
    'invalido',
  ); // Mach-O
  assert.equal(formatoExecutavelLinux(Buffer.from('MZ' + '\0'.repeat(62)), 'x64'), 'invalido'); // PE Windows
  assert.equal(
    formatoExecutavelLinux(Uint8Array.from({ length: 64 }, (_, i) => (i * 37 + 11) % 256), 'x64'),
    'invalido',
  );
  assert.equal(formatoExecutavelLinux(new Uint8Array(0), 'x64'), 'invalido');
});

test('chamadas simultâneas sobem um processo só', async () => {
  const m = montar();
  const [a, b, c] = await Promise.all([m.gerente.garantir(), m.gerente.garantir(), m.gerente.garantir()]);
  assert.equal(a, b);
  assert.equal(b, c);
  assert.equal((await m.inicios()).length, 1);
  assert.equal(await m.gerente.garantir(), a, 'com o processo de pé, garantir devolve o mesmo');
  await m.gerente.parar();
});

test('parar fecha a entrada padrão e o processo encerra sem ser "inesperado"', async () => {
  const m = montar();
  let inesperadas = 0;
  m.gerente.onSaidaInesperada(() => inesperadas++);
  const i = await m.gerente.garantir();
  assert.ok(vivo(i.pid));
  const inicio = Date.now();
  await m.gerente.parar();
  assert.ok(Date.now() - inicio < 2500, 'saiu pelo fechamento da entrada, não pelo kill');
  assert.equal(vivo(i.pid), false);
  assert.equal(m.gerente.instancia, undefined);
  assert.equal(inesperadas, 0);
});

test('parar mata o processo que ignora o fechamento da entrada depois do prazo', async () => {
  const m = montar({ modo: 'teimoso', prazoDaParadaMs: 300 });
  const i = await m.gerente.garantir();
  await m.gerente.parar();
  assert.equal(vivo(i.pid), false);
  assert.ok(m.logs.some((l) => l.includes('matando')));
});

test('falhas de subida viram ErroDeSubida com o tipo certo', async () => {
  const casos: { modo: string; tipo: string; prazo?: number; trecho?: string }[] = [
    { modo: 'antigo', tipo: 'antigo', trecho: 'flag provided but not defined' },
    { modo: 'falha', tipo: 'saiu', trecho: 'arquivo travado' },
    { modo: 'sem-pronto', tipo: 'prazo', prazo: 600 },
    { modo: 'lixo', tipo: 'protocolo' },
  ];
  for (const c of casos) {
    const m = montar({ modo: c.modo, prazoDoProntoMs: c.prazo });
    await assert.rejects(m.gerente.garantir(), (e: unknown) => {
      assert.ok(e instanceof ErroDeSubida, c.modo);
      assert.equal(e.tipo, c.tipo, c.modo);
      if (c.trecho) assert.ok(e.saidaDeErro.includes(c.trecho), `${c.modo}: ${e.saidaDeErro}`);
      return true;
    });
    // Nada fica para trás: cada início registrado já morreu.
    for (const { pid } of await m.inicios()) await esperarAte(() => !vivo(pid), 3000);
  }
});

test('binário inexistente vira falha de início', async () => {
  const m = montar();
  const g = new GerenteDoServidor({
    preparar: async () => ({ binario: path.join(dir, 'não existe', 'resqui'), banco: 'x.db', porta: 0, idioma: 'en' }),
  });
  gerentes.push(g);
  await assert.rejects(g.garantir(), (e: unknown) => e instanceof ErroDeSubida && e.tipo === 'inicio');
  assert.equal((await m.inicios()).length, 0);
});

test('porta lembrada ocupada cai para uma porta livre', async () => {
  const ocupante = net.createServer();
  await new Promise<void>((r) => ocupante.listen(0, '127.0.0.1', r));
  const porta = (ocupante.address() as net.AddressInfo).port;
  try {
    const m = montar({ porta });
    const i = await m.gerente.garantir();
    assert.notEqual(i.porta, porta);
    const inicios = await m.inicios();
    assert.equal(inicios.length, 2);
    assert.equal(inicios[0].args[1], `127.0.0.1:${porta}`);
    assert.equal(inicios[1].args[1], '127.0.0.1:0');
    await m.gerente.parar();
  } finally {
    ocupante.close();
  }
});

test('saída inesperada avisa, e o próximo garantir sobe outro processo', async () => {
  const m = montar();
  const saidas: (number | null)[] = [];
  m.gerente.onSaidaInesperada((s) => saidas.push(s.codigo));
  const prontos: Instancia[] = [];
  m.gerente.onPronto((i) => prontos.push(i));
  const a = await m.gerente.garantir();
  process.kill(a.pid, 'SIGKILL');
  await esperarAte(() => saidas.length === 1);
  assert.equal(m.gerente.instancia, undefined);
  const b = await m.gerente.garantir();
  assert.notEqual(b.pid, a.pid);
  assert.notEqual(b.token, a.token, 'token novo por execução');
  assert.deepEqual(prontos, [a, b]);
  await m.gerente.parar();
});

test('reiniciar para o atual e sobe outro', async () => {
  const m = montar();
  const a = await m.gerente.garantir();
  const [b, c] = await Promise.all([m.gerente.reiniciar(), m.gerente.reiniciar()]);
  assert.equal(b, c, 'reinícios simultâneos sobem um processo só');
  assert.notEqual(b.pid, a.pid);
  assert.equal(vivo(a.pid), false);
  assert.equal((await m.inicios()).length, 2);
  await m.gerente.parar();
});

test('garantir durante uma parada não devolve o processo que está morrendo', async () => {
  const m = montar({ modo: 'teimoso', prazoDaParadaMs: 300 });
  const a = await m.gerente.garantir();
  const parada = m.gerente.parar();
  const b = await m.gerente.garantir();
  await parada;
  assert.notEqual(b.pid, a.pid);
  assert.equal(vivo(a.pid), false);
  assert.equal(m.gerente.instancia, b);
  await m.gerente.parar();
});

test('dispose no meio da subida não deixa processo órfão e recusa subidas novas', async () => {
  const m = montar();
  const subida = m.gerente.garantir();
  const descarte = m.gerente.dispose();
  await assert.rejects(subida, (e: unknown) => e instanceof ErroDeSubida && e.tipo === 'descartado');
  await descarte;
  for (const { pid } of await m.inicios()) await esperarAte(() => !vivo(pid), 3000);
  await assert.rejects(m.gerente.garantir(), (e: unknown) => e instanceof ErroDeSubida && e.tipo === 'descartado');
});

test('workspaces seguem em RESQUI_WORKSPACES sem alterar as flags', async () => {
  const pastas = ['/proj/api', '/proj/web'];
  const m = montar({ workspaces: pastas });
  await m.gerente.garantir();
  const [inicio] = await m.inicios();
  assert.deepEqual(inicio.args, [
    '-addr', '127.0.0.1:0',
    '-db', path.join(dir, 'com espaço', 'banco do teste.db'),
    '-managed', '-embed', 'vscode',
  ]);
  assert.deepEqual(JSON.parse(inicio.workspaces), pastas);
  await m.gerente.parar();
});
