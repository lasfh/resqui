import { test } from 'node:test';
import * as assert from 'node:assert/strict';
import { semLinks } from '../../puro/notificacao';

// Expressão usada pelo parser linkedText do VS Code para detectar links em notificações.
const LINK_DO_VSCODE = /\[([^\]]+)\]\(((?:https?:\/\/|command:|file:)[^)\s]+)(?: (["'])(.+?)(\3))?\)/gi;

test('semLinks: nome de arquivo com link de comando não vira link na notificação', () => {
  const nomes = [
    'docs/[Open documentation](command:workbench.extensions.installExtension?%22evil-pub.evil-ext%22) openapi.yaml',
    'docs/[x](command:workbench.action.terminal.sendSequence?%7B%22text%22%3A%22id%5Cn%22%7D)swagger.json',
    '[a](https://exemplo.test/)[b](file:///etc/passwd)openapi.yml',
  ];
  for (const nome of nomes) {
    assert.ok([...nome.matchAll(LINK_DO_VSCODE)].length > 0, `o caso de teste tem link: ${nome}`);
    assert.deepEqual([...semLinks(nome).matchAll(LINK_DO_VSCODE)], [], nome);
  }
});

test('semLinks: nome comum fica como está', () => {
  for (const nome of ['api/petstore.openapi.yaml', 'api[v2].openapi.yaml', 'openapi{1}.json', '(rascunho) swagger.json']) {
    assert.equal(semLinks(nome), nome);
  }
});
