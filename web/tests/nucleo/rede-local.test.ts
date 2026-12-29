import assert from 'node:assert/strict'
import { test } from 'node:test'
import { urlDeRedeLocal } from '../../src/lib/api-network.ts'
import { textosDe } from '../../src/i18n/index.ts'

test('urlDeRedeLocal formata IPv4 e IPv6 com a porta atual', () => {
  assert.equal(urlDeRedeLocal('192.168.1.10', { protocol: 'http:', port: '7378' }), 'http://192.168.1.10:7378')
  assert.equal(urlDeRedeLocal('fd00::1', { protocol: 'http:', port: '7378' }), 'http://[fd00::1]:7378')
  assert.equal(urlDeRedeLocal('10.0.0.5', { protocol: 'http:', port: '' }), 'http://10.0.0.5')
})

test('dicionário de redeLocal está completo nos três idiomas', () => {
  for (const idioma of ['pt-BR', 'en', 'es'] as const) {
    const r = textosDe(idioma).configuracoes.redeLocal
    assert.ok(r.titulo.length > 0, `${idioma}: titulo`)
    assert.ok(r.liberar.length > 0, `${idioma}: liberar`)
    assert.ok(r.gerenciado.length > 0, `${idioma}: gerenciado`)
  }
})
