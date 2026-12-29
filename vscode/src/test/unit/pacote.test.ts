// Conferências do pacote da extensão: textos nos três idiomas, manifesto e a
// separação entre módulos puros e módulos que usam a API do VS Code.

import { test } from 'node:test';
import * as assert from 'node:assert/strict';
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import * as path from 'node:path';
import { RAIZ } from './apoio';
import { idiomaDoResqui } from '../../puro/idioma';

const ler = (rel: string) => readFileSync(path.join(RAIZ, rel), 'utf8');
const lerJson = (rel: string) => JSON.parse(ler(rel)) as Record<string, unknown>;

function arquivosTs(dir: string): string[] {
  return readdirSync(path.join(RAIZ, dir), { withFileTypes: true }).flatMap((e) => {
    const rel = path.join(dir, e.name);
    if (e.isDirectory()) return arquivosTs(rel);
    return e.name.endsWith('.ts') ? [rel] : [];
  });
}

// Marcadores {0}, {1}… de uma mensagem, em ordem.
const marcadores = (texto: string) => (texto.match(/\{\d+\}/g) ?? []).sort();

test('package.nls: mesmas chaves nos três idiomas e todas usadas pelo manifesto', () => {
  const en = lerJson('package.nls.json');
  for (const idioma of ['pt-br', 'es']) {
    const outro = lerJson(`package.nls.${idioma}.json`);
    assert.deepEqual(Object.keys(outro).sort(), Object.keys(en).sort(), idioma);
    for (const [chave, valor] of Object.entries(outro)) {
      assert.ok(typeof valor === 'string' && valor.trim() !== '', `${idioma}: ${chave} vazio`);
      // Os links de comando das boas-vindas não podem mudar na tradução.
      const links = (t: string) => t.match(/\]\([^)]*\)/g) ?? [];
      assert.deepEqual(links(valor as string), links(en[chave] as string), `${idioma}: links de ${chave}`);
    }
  }
  const manifesto = ler('package.json');
  const usadas = new Set([...manifesto.matchAll(/"%([^%"]+)%"/g)].map((m) => m[1]));
  assert.deepEqual([...usadas].sort(), Object.keys(en).sort(), 'chave usada no manifesto sem texto, ou texto sem uso');
});

test('bundles do l10n: paridade de chaves e toda chamada de l10n.t traduzida', () => {
  const usadas = new Set<string>();
  for (const arquivo of arquivosTs('src')) {
    const fonte = ler(arquivo);
    for (const m of fonte.matchAll(/l10n\.t\(\s*(['"])((?:\\.|(?!\1).)*)\1/g)) {
      usadas.add(m[2].replace(/\\(['"\\])/g, '$1'));
    }
    // Chamada com texto que não é literal escaparia desta conferência.
    for (const m of fonte.matchAll(/l10n\.t\(\s*([^'"\s])/g)) assert.fail(`${arquivo}: l10n.t sem texto literal (${m[0]})`);
  }
  assert.ok(usadas.size > 10, 'a conferência achou as chamadas');
  for (const idioma of ['pt-br', 'es']) {
    const bundle = lerJson(`l10n/bundle.l10n.${idioma}.json`);
    assert.deepEqual(Object.keys(bundle).sort(), [...usadas].sort(), `${idioma}: chaves do bundle diferentes das usadas no código`);
    for (const [chave, valor] of Object.entries(bundle)) {
      assert.deepEqual(marcadores(valor as string), marcadores(chave), `${idioma}: marcadores de "${chave}"`);
    }
  }
});

test('módulos puros não importam o vscode', () => {
  for (const arquivo of arquivosTs('src/puro')) {
    assert.doesNotMatch(ler(arquivo), /from ['"]vscode['"]|require\(['"]vscode['"]\)/, arquivo);
  }
});

test('manifesto: campos do contrato e contribuições consistentes', () => {
  const pkg = lerJson('package.json') as Record<string, any>;
  assert.equal(pkg.name, 'resqui');
  assert.equal(pkg.publisher, 'lasfh');
  assert.equal(pkg.license, 'Apache-2.0');
  assert.notEqual(pkg.private, true, 'extensão pronta para publicação não pode ser private');
  assert.equal(pkg.icon, 'media/icon.png');
  assert.ok(existsSync(path.join(RAIZ, 'media', 'icon.png')), 'vscode/media/icon.png ausente');
  assert.equal(pkg.main, './out/extension.js');
  assert.deepEqual(pkg.activationEvents, ['onStartupFinished']);
  assert.deepEqual(pkg.extensionKind, ['workspace']);
  assert.deepEqual(pkg.capabilities, { untrustedWorkspaces: { supported: false }, virtualWorkspaces: false });
  assert.equal(pkg.l10n, './l10n');
  assert.equal(pkg.dependencies, undefined, 'sem dependência de runtime');

  const comandos = new Set((pkg.contributes.commands as { command: string }[]).map((c) => c.command));
  assert.deepEqual([...comandos].sort(), [
    'resqui.open',
    'resqui.openDocument',
    'resqui.refreshDocs',
    'resqui.restart',
    'resqui.showLog',
  ]);
  // Os menus, inteiros: cada entrada é um lugar onde um comando aparece.
  // Documento de API: título do editor (para documentos de API), menu do
  // explorador (JSON/YAML), ação em linha e item de contexto na árvore.
  const naArvore = 'view == resqui.documentos && viewItem == resqui.documento';
  assert.deepEqual(pkg.contributes.menus, {
    'editor/title': [
      { command: 'resqui.openDocument', when: 'resqui.editorIsApiDocument', group: 'navigation' },
    ],
    'explorer/context': [
      { command: 'resqui.openDocument', when: '!explorerResourceIsFolder && resourceExtname =~ /^\\.(json|ya?ml)$/i', group: 'navigation@90' },
    ],
    'view/item/context': [
      { command: 'resqui.openDocument', when: naArvore, group: 'inline' },
      { command: 'resqui.openDocument', when: naArvore, group: 'navigation@1' },
    ],
    'view/title': [
      { command: 'resqui.refreshDocs', when: 'view == resqui.documentos', group: 'navigation' },
      { command: 'resqui.open', when: 'view == resqui.documentos', group: 'navigation' },
    ],
  });
  // Comando de botão precisa de ícone, senão aparece como texto.
  const porComando = new Map((pkg.contributes.commands as { command: string; title: string; icon?: string }[]).map((c) => [c.command, c]));
  for (const c of ['resqui.open', 'resqui.openDocument', 'resqui.refreshDocs']) {
    assert.match(porComando.get(c)?.icon ?? '', /^\$\(.+\)$/, c);
  }
  // Títulos em sentence case nos três idiomas (guia de tradução): "Open API
  // document", não "Open API Document".
  const titulos = (idioma: string) => lerJson(idioma === 'en' ? 'package.nls.json' : `package.nls.${idioma}.json`);
  assert.equal(titulos('en')['command.openDocument'], 'Open API document');
  assert.equal(titulos('pt-br')['command.openDocument'], 'Abrir documento de API');
  assert.equal(titulos('es')['command.openDocument'], 'Abrir documento de API');
  for (const idioma of ['en', 'pt-br', 'es']) {
    for (const [chave, texto] of Object.entries(titulos(idioma))) {
      if (!chave.startsWith('command.')) continue;
      // Depois da primeira palavra, só nome próprio começa com maiúscula.
      const maiusculas = (texto as string).split(' ').slice(1).filter((p) => /^[A-Z]/.test(p) && !['API', 'Resqui'].includes(p));
      assert.deepEqual(maiusculas, [], `${idioma}: ${chave} fora do sentence case`);
    }
  }
  // A descrição da extensão cita a interface e os documentos Swagger/OpenAPI.
  assert.match(titulos('en')['extension.description'] as string, /Swagger\/OpenAPI/);
  assert.match(titulos('pt-br')['extension.description'] as string, /Swagger\/OpenAPI/);
  assert.match(titulos('es')['extension.description'] as string, /Swagger\/OpenAPI/);
  // Configurações de caminho só no escopo da máquina: um repositório não
  // escolhe o executável que a extensão roda.
  const props = pkg.contributes.configuration.properties as Record<string, { scope?: string }>;
  assert.equal(props['resqui.binaryPath'].scope, 'machine');
  assert.equal(props['resqui.databasePath'].scope, 'machine');
  assert.equal(ler('LICENSE'), readFileSync(path.join(RAIZ, '..', 'LICENSE'), 'utf8'));
});

// Sem repositório declarado no package.json, o vsce recusa links relativos
// no README — inclusive dentro de blocos de código. Âncoras e http(s) passam.
test('README: todo link é http(s) ou âncora, para o vsce aceitar o pacote', () => {
  const links = [...ler('README.md').matchAll(/\]\(([^)\s]+)/g)].map((m) => m[1]);
  for (const destino of links) {
    assert.ok(/^(https?:\/\/|#)/.test(destino), `link que o vsce recusa sem repositório: ${destino}`);
  }
});

test('idiomaDoResqui segue o prefixo do idioma do editor', () => {
  const casos: [string, string][] = [
    ['pt-br', 'pt-BR'], ['pt', 'pt-BR'], ['pt-PT', 'pt-BR'], ['es', 'es'], ['es-419', 'es'],
    ['en', 'en'], ['en-us', 'en'], ['zh-cn', 'en'], ['de', 'en'],
  ];
  for (const [entrada, esperado] of casos) assert.equal(idiomaDoResqui(entrada), esperado, entrada);
});
