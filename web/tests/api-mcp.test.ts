import assert from 'node:assert/strict'
import { test } from 'node:test'
import { montarSnippetMCP } from '../src/lib/api-mcp.ts'

test('montarSnippetMCP gera JSON válido com command e args', () => {
  const texto = montarSnippetMCP('/opt/resqui/resqui', ['mcp', '-read-only'])
  const parsed = JSON.parse(texto) as {
    mcpServers: { resqui: { command: string; args: string[] } }
  }
  assert.deepEqual(parsed, {
    mcpServers: {
      resqui: {
        command: '/opt/resqui/resqui',
        args: ['mcp', '-read-only'],
      },
    },
  })
})
