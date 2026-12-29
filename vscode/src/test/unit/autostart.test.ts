// Testes unitários da decisão de auto-start do servidor na ativação.

import * as assert from 'node:assert/strict';
import { test } from 'node:test';
import { deveAutoIniciar, normalizarModoAutoStart } from '../../puro/autostart';

test('normalizarModoAutoStart aceita modos válidos e cai em always nos demais', () => {
  assert.equal(normalizarModoAutoStart('always'), 'always');
  assert.equal(normalizarModoAutoStart('whenUsed'), 'whenUsed');
  assert.equal(normalizarModoAutoStart('never'), 'never');
  assert.equal(normalizarModoAutoStart(undefined), 'always');
  assert.equal(normalizarModoAutoStart(''), 'always');
  assert.equal(normalizarModoAutoStart('sometimes'), 'always');
  assert.equal(normalizarModoAutoStart(true), 'always');
  assert.equal(normalizarModoAutoStart(123), 'always');
});

test('deveAutoIniciar respeita modo always', () => {
  assert.equal(
    deveAutoIniciar({ modo: 'always', temWorkspace: true, bancoExiste: false, portaSalva: 0 }),
    true,
  );
  assert.equal(
    deveAutoIniciar({ modo: 'always', temWorkspace: false, bancoExiste: false, portaSalva: 0 }),
    false,
  );
});

test('deveAutoIniciar respeita modo never', () => {
  assert.equal(
    deveAutoIniciar({ modo: 'never', temWorkspace: true, bancoExiste: true, portaSalva: 43210 }),
    false,
  );
});

test('deveAutoIniciar respeita modo whenUsed', () => {
  assert.equal(
    deveAutoIniciar({ modo: 'whenUsed', temWorkspace: false, bancoExiste: true, portaSalva: 43210 }),
    false,
  );
  assert.equal(
    deveAutoIniciar({ modo: 'whenUsed', temWorkspace: true, bancoExiste: false, portaSalva: 0 }),
    false,
  );
  assert.equal(
    deveAutoIniciar({ modo: 'whenUsed', temWorkspace: true, bancoExiste: true, portaSalva: 0 }),
    true,
  );
  assert.equal(
    deveAutoIniciar({ modo: 'whenUsed', temWorkspace: true, bancoExiste: false, portaSalva: 43210 }),
    true,
  );
  assert.equal(
    deveAutoIniciar({ modo: 'whenUsed', temWorkspace: true, bancoExiste: false, portaSalva: -1 }),
    false,
  );
  assert.equal(
    deveAutoIniciar({ modo: 'whenUsed', temWorkspace: true, bancoExiste: false, portaSalva: Number.NaN }),
    false,
  );
  assert.equal(
    deveAutoIniciar({ modo: 'whenUsed', temWorkspace: true, bancoExiste: false, portaSalva: 65536 }),
    false,
  );
});
