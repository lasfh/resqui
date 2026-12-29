import { test } from 'node:test';
import * as assert from 'node:assert/strict';
import { ErroDoPronto, LIMITE_DA_LINHA, LeitorDoPronto, interpretarPronto } from '../../puro/pronto';

test('LeitorDoPronto junta a linha que chega em pedaços', () => {
  const leitor = new LeitorDoPronto();
  assert.equal(leitor.receber('{"event":"ready","url":"http://127.0.0.1:'), undefined);
  assert.equal(leitor.receber('53211","vers'), undefined);
  const pronto = leitor.receber('ion":"1.0"}\nlixo depois\n');
  assert.deepEqual(pronto, { url: 'http://127.0.0.1:53211', porta: 53211, versao: '1.0' });
  // Depois da linha, o resto é ignorado.
  assert.equal(leitor.receber('{"event":"ready"}\n'), undefined);
});

test('LeitorDoPronto recusa saída sem quebra de linha além do limite', () => {
  const leitor = new LeitorDoPronto();
  assert.throws(() => leitor.receber('x'.repeat(LIMITE_DA_LINHA + 1)), ErroDoPronto);
});

test('interpretarPronto aceita só http no loopback com porta', () => {
  const validos: [string, string, number][] = [
    ['{"event":"ready","url":"http://127.0.0.1:1","version":"1.0"}', 'http://127.0.0.1:1', 1],
    ['{"event":"ready","url":"http://[::1]:8080/"}\r', 'http://[::1]:8080', 8080],
  ];
  for (const [linha, url, porta] of validos) {
    const p = interpretarPronto(linha);
    assert.equal(p.url, url);
    assert.equal(p.porta, porta);
  }
  const invalidos = [
    'não é json',
    '[]',
    '{"event":"started","url":"http://127.0.0.1:1"}',
    '{"event":"ready"}',
    '{"event":"ready","url":"https://127.0.0.1:1"}',
    '{"event":"ready","url":"http://localhost:1"}',
    '{"event":"ready","url":"http://10.0.0.2:1"}',
    '{"event":"ready","url":"http://127.0.0.1"}',
    '{"event":"ready","url":"http://127.0.0.1:1/caminho"}',
    '{"event":"ready","url":"http://usuario@127.0.0.1:1"}',
    '{"event":"ready","url":"http://127.0.0.1:1/?token=x"}',
  ];
  for (const linha of invalidos) assert.throws(() => interpretarPronto(linha), ErroDoPronto, linha);
});
