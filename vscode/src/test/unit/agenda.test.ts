import { test } from 'node:test';
import * as assert from 'node:assert/strict';
import { Adiador, Fila, Serializador } from '../../puro/agenda';

const dormir = (ms: number) => new Promise((r) => setTimeout(r, ms));

test('Adiador chama uma vez depois da última batida', async () => {
  let chamadas = 0;
  const a = new Adiador(30, () => chamadas++);
  a.pedir();
  await dormir(10);
  a.pedir();
  await dormir(10);
  a.pedir();
  assert.equal(a.pendente, true);
  await dormir(60);
  assert.equal(chamadas, 1);
  a.pedir();
  a.dispose();
  await dormir(60);
  assert.equal(chamadas, 1, 'dispose cancela');
  // Uma rodada que estava em andamento quando o vínculo foi solto ainda pode
  // pedir (a leitura estável reagenda): depois do dispose, nenhum relógio.
  a.pedir();
  assert.equal(a.pendente, false, 'depois do dispose não agenda');
  await dormir(60);
  assert.equal(chamadas, 1);
});

test('Serializador roda uma por vez e junta os pedidos do meio numa rodada só', async () => {
  let emVoo = 0;
  let maximo = 0;
  let rodadas = 0;
  const s = new Serializador(async () => {
    emVoo++;
    maximo = Math.max(maximo, emVoo);
    rodadas++;
    await dormir(20);
    emVoo--;
  });
  const p1 = s.pedir();
  const p2 = s.pedir();
  const p3 = s.pedir();
  await Promise.all([p1, p2, p3]);
  assert.equal(maximo, 1);
  assert.equal(rodadas, 2, 'a primeira e uma repetição para os dois pedidos do meio');
});

test('Serializador segue depois de uma tarefa que falha', async () => {
  let rodadas = 0;
  const s = new Serializador(async () => {
    rodadas++;
    throw new Error('falhou');
  });
  await s.pedir();
  await s.pedir();
  await s.ocioso();
  assert.equal(rodadas, 2);
});

test('Fila roda uma tarefa por vez, na ordem, e devolve o resultado de cada uma', async () => {
  const fila = new Fila();
  const ordem: string[] = [];
  let simultaneas = 0;
  let maximo = 0;
  const tarefa = (nome: string, ms: number) => async () => {
    simultaneas++;
    maximo = Math.max(maximo, simultaneas);
    ordem.push(`início ${nome}`);
    await dormir(ms);
    ordem.push(`fim ${nome}`);
    simultaneas--;
    return nome;
  };
  assert.equal(fila.ocupada, false);
  const a = fila.rodar(tarefa('a', 30));
  const b = fila.rodar(async () => {
    throw new Error('falhou');
  });
  const c = fila.rodar(tarefa('c', 5));
  assert.equal(fila.ocupada, true);
  assert.equal(await a, 'a');
  await assert.rejects(b, /falhou/);
  assert.equal(await c, 'c', 'a falha de uma não para a fila');
  assert.equal(maximo, 1);
  assert.deepEqual(ordem, ['início a', 'fim a', 'início c', 'fim c']);
  assert.equal(fila.ocupada, false);
});
