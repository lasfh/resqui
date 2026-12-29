import { test } from 'node:test';
import * as assert from 'node:assert/strict';
import {
  LIMITE_DO_FAREJO,
  agruparDocumentos,
  chaveDeVersaoNaRaizJson,
  descricaoDoGrupo,
  deveFarejar,
  extrairIdentidade,
  formatoPeloNome,
  identidadesCompativeis,
  mesmaIdentidade,
  mesmoParDeFormato,
  pareceDocumentoDeApi,
  partesDoIrmao,
  prioridadeDoFormato,
  rotuloDoDocumento,
  type DocumentoDetectado,
} from '../../puro/deteccao';

test('pareceDocumentoDeApi reconhece YAML e JSON e recusa o resto', () => {
  const casos: { nome: string; texto: string; formato?: 'json' | 'yaml'; esperado: boolean }[] = [
    { nome: 'openapi 3 yaml', texto: 'openapi: 3.0.3\ninfo:\n  title: x\n', formato: 'yaml', esperado: true },
    { nome: 'versão entre aspas', texto: "openapi: '3.1.0'\n", formato: 'yaml', esperado: true },
    { nome: 'swagger 2 yaml com aspas duplas', texto: 'swagger: "2.0"\n', formato: 'yaml', esperado: true },
    { nome: 'chave depois de comentário', texto: '# gerado\n\nopenapi: 3.0.0\n', formato: 'yaml', esperado: true },
    { nome: 'chave indentada não é raiz', texto: 'x:\n  openapi: 3.0.0\n', formato: 'yaml', esperado: false },
    { nome: 'versão não numérica', texto: 'openapi: latest\n', formato: 'yaml', esperado: false },
    { nome: 'swagger 2 json', texto: '{\n  "swagger": "2.0",\n  "info": {}\n}', formato: 'json', esperado: true },
    { nome: 'openapi json compacto', texto: '{"openapi":"3.1.0"}', formato: 'json', esperado: true },
    { nome: 'json com a palavra mas sem a chave', texto: '{"gerador": "openapi-generator"}', formato: 'json', esperado: false },
    { nome: 'yaml no formato json', texto: '{"openapi": "3.0.0"}', formato: 'yaml', esperado: true },
    { nome: 'json não aceita a forma yaml', texto: 'openapi: 3.0.0', formato: 'json', esperado: false },
    { nome: 'com BOM', texto: '\ufeffopenapi: 3.0.0\n', formato: 'yaml', esperado: true },
    { nome: 'sem formato tenta os dois', texto: 'swagger: 2.0\n', esperado: true },
    { nome: 'fim de linha do Windows', texto: '# x\r\nopenapi: 3.0.3\r\ninfo:\r\n', formato: 'yaml', esperado: true },
    { nome: 'marcador de início de documento', texto: '---\nopenapi: 3.1.0\n', formato: 'yaml', esperado: true },
    { nome: 'json compacto com BOM', texto: '﻿{"swagger":"2.0","info":{}}', formato: 'json', esperado: true },
    { nome: 'chave openapi como dependência com faixa de versão', texto: '{"dependencies":{"openapi":"^3.0.0"}}', formato: 'json', esperado: false },
    { nome: 'binário com extensão .json', texto: new TextDecoder().decode(Uint8Array.from({ length: 4096 }, (_, i) => (i * 131) % 256)), formato: 'json', esperado: false },
    { nome: 'vazio', texto: '', esperado: false },
  ];
  for (const c of casos) assert.equal(pareceDocumentoDeApi(c.texto, c.formato), c.esperado, c.nome);
});

test('no JSON, só a chave do objeto raiz conta', () => {
  const casos: { nome: string; texto: string; esperado: boolean }[] = [
    { nome: 'package.json com a dependência openapi', texto: '{\n  "name": "x",\n  "dependencies": {\n    "openapi": "3.0.0"\n  }\n}', esperado: false },
    { nome: 'chave aninhada em array', texto: '{"itens":[{"swagger":"2.0"}]}', esperado: false },
    { nome: 'chave dentro de string', texto: '{"descricao":"\\"openapi\\": \\"3.0.0\\""}', esperado: false },
    { nome: 'chave dentro de string com chaves', texto: '{"x":"{\\"openapi\\":\\"3.1.0\\"}","y":1}', esperado: false },
    { nome: 'valor openapi, não chave', texto: '{"tipo":"openapi","versao":"3.0.0"}', esperado: false },
    { nome: 'minificado, chave depois de objeto aninhado', texto: '{"info":{"title":"a","version":"1"},"paths":{},"openapi":"3.0.3"}', esperado: true },
    { nome: 'minificado, swagger primeiro', texto: '{"swagger":"2.0","info":{"title":"t"}}', esperado: true },
    { nome: 'com BOM', texto: '\ufeff{"openapi":"3.1.0"}', esperado: true },
    { nome: 'versão não numérica', texto: '{"openapi":"latest"}', esperado: false },
    { nome: 'versão numérica sem aspas', texto: '{"openapi":3}', esperado: false },
    { nome: 'versão vazia', texto: '{"openapi":""}', esperado: false },
    { nome: 'array na raiz', texto: '[{"openapi":"3.0.0"}]', esperado: false },
    { nome: 'texto que não é objeto', texto: '"openapi"', esperado: false },
    { nome: 'cortado no meio de uma string antes da chave', texto: '{"info":{"description":"abc \\"openapi\\": \\"3', esperado: false },
    { nome: 'cortado no meio de uma string depois da chave', texto: '{"openapi":"3.0.0","info":{"description":"texto cort', esperado: true },
    { nome: 'cortado logo depois dos dois-pontos', texto: '{"openapi":', esperado: false },
    { nome: 'escape de barra antes da aspa final', texto: '{"a":"c:\\\\","openapi":"3.0.0"}', esperado: true },
    { nome: 'chave depois do fim do objeto raiz', texto: '{"a":1}\n"openapi":"3.0.0"', esperado: false },
    { nome: 'comentário com aspas no jsonc', texto: '{\n  // "openapi": "3.0.0"\n  "x": 1\n}', esperado: false },
    { nome: 'comentário de bloco antes da chave', texto: '{ /* gerado: "a */ "openapi": "3.0.0" }', esperado: true },
  ];
  for (const c of casos) {
    assert.equal(chaveDeVersaoNaRaizJson(c.texto), c.esperado, c.nome);
    assert.equal(pareceDocumentoDeApi(c.texto, 'json'), c.esperado, `${c.nome} (pareceDocumentoDeApi)`);
  }
});

test('pareceDocumentoDeApi fareja só o começo do arquivo', () => {
  const longe = ' '.repeat(LIMITE_DO_FAREJO) + '\nopenapi: 3.0.0\n';
  assert.equal(pareceDocumentoDeApi(longe, 'yaml'), false);
  assert.equal(pareceDocumentoDeApi('openapi: 3.0.0\n' + 'x'.repeat(LIMITE_DO_FAREJO * 2), 'yaml'), true);
});

test('formatoPeloNome e deveFarejar', () => {
  assert.equal(formatoPeloNome('API.JSON'), 'json');
  assert.equal(formatoPeloNome('a/b/openapi.yml'), 'yaml');
  assert.equal(formatoPeloNome('docs.yaml'), 'yaml');
  assert.equal(formatoPeloNome('leia.md'), undefined);
  assert.equal(deveFarejar('jsonc', 'tsconfig'), true);
  assert.equal(deveFarejar('plaintext', 'api.yml'), true);
  assert.equal(deveFarejar('go', 'main.go'), false);
});

test('rotuloDoDocumento separa nome e diretório relativo', () => {
  const casos: { relativo: string; rotulo: string; descricao: string | undefined }[] = [
    // Workspace de uma pasta: asRelativePath não põe o nome dela na frente.
    { relativo: 'swagger.json', rotulo: 'swagger.json', descricao: undefined },
    { relativo: 'api/petstore.openapi.yaml', rotulo: 'petstore.openapi.yaml', descricao: 'api' },
    { relativo: 'servicos/pedidos/docs/openapi.yml', rotulo: 'openapi.yml', descricao: 'servicos/pedidos/docs' },
    // Várias pastas: o nome da pasta vem no caminho e aparece como diretório.
    { relativo: 'w/swagger.json', rotulo: 'swagger.json', descricao: 'w' },
    { relativo: 'w/api/petstore.openapi.yaml', rotulo: 'petstore.openapi.yaml', descricao: 'w/api' },
    { relativo: '/openapi.json', rotulo: 'openapi.json', descricao: undefined },
  ];
  for (const c of casos) assert.deepEqual(rotuloDoDocumento(c.relativo), { rotulo: c.rotulo, descricao: c.descricao }, c.relativo);
});

test('partesDoIrmao, mesmoParDeFormato e prioridadeDoFormato', () => {
  assert.deepEqual(partesDoIrmao('file:///p/docs/swagger.json'), { base: 'file:///p/docs/swagger', extensao: 'json' });
  assert.deepEqual(partesDoIrmao('docs/swagger.YAML'), { base: 'docs/swagger', extensao: 'yaml' });
  assert.deepEqual(partesDoIrmao('api/openapi.yml'), { base: 'api/openapi', extensao: 'yml' });
  assert.equal(partesDoIrmao('.json'), undefined);
  assert.equal(partesDoIrmao('dir/.yaml'), undefined);
  assert.equal(partesDoIrmao('README.md'), undefined);

  assert.equal(mesmoParDeFormato('file:///p/swagger.json', 'file:///p/swagger.yaml'), true);
  assert.equal(mesmoParDeFormato('file:///p/swagger.yaml', 'file:///p/swagger.yml'), true);
  assert.equal(mesmoParDeFormato('file:///p/swagger.json', 'file:///p/swagger.json'), false);
  assert.equal(mesmoParDeFormato('file:///a/swagger.json', 'file:///b/swagger.yaml'), false);
  assert.equal(mesmoParDeFormato('file:///p/api.json', 'file:///p/swagger.yaml'), false);

  assert.ok(prioridadeDoFormato('a.json') < prioridadeDoFormato('a.yaml'));
  assert.ok(prioridadeDoFormato('a.yaml') < prioridadeDoFormato('a.yml'));
  assert.ok(prioridadeDoFormato('a.yml') < prioridadeDoFormato('a.txt'));
});

test('extrairIdentidade em JSON completo e truncado', () => {
  const jsonCompleto = JSON.stringify({
    swagger: '2.0',
    info: { title: 'Loja', version: '1.0' },
    paths: { '/pedidos': {}, '/clientes/{id}': {} },
  });
  assert.deepEqual(extrairIdentidade(jsonCompleto, 'json', true), {
    protocolo: 'swagger',
    versaoSpec: '2.0',
    titulo: 'Loja',
    versaoApi: '1.0',
    caminhos: ['/clientes/{id}', '/pedidos'],
  });

  // Prefixo truncado: lê protocolo e info sem exigir o objeto inteiro nem paths.
  const jsonTruncado = '{"openapi":"3.0.3","info":{"title":"Pedidos","version":2},"paths":{"/a":{"get":';
  assert.deepEqual(extrairIdentidade(jsonTruncado, 'json', false), {
    protocolo: 'openapi',
    versaoSpec: '3.0.3',
    titulo: 'Pedidos',
    versaoApi: '2',
  });
});

test('extrairIdentidade em YAML (swag init, inline, descrição multilinha e truncado)', () => {
  // swag init ordena as chaves em ordem alfabética e deixa swagger por último.
  const swagYaml = `definitions:
  Produto:
    type: object
info:
  description: |
    Descrição longa.
    title: Falso dentro da descrição
    version: 9.9.9
  title: "Loja"
  version: '1.0' # versão da API
paths:
  /pedidos:
    get:
      summary: Lista pedidos
  '/clientes/{id}':
    get:
      summary: Busca cliente
swagger: "2.0"
`;
  assert.deepEqual(extrairIdentidade(swagYaml, 'yaml', true), {
    protocolo: 'swagger',
    versaoSpec: '2.0',
    titulo: 'Loja',
    versaoApi: '1.0',
    caminhos: ['/clientes/{id}', '/pedidos'],
  });

  const inlineYaml = `openapi: 3.1.0 # spec
info: {title: Pagamentos, version: "2.0"}
paths: {}
`;
  assert.deepEqual(extrairIdentidade(inlineYaml, 'yaml', true), {
    protocolo: 'openapi',
    versaoSpec: '3.1.0',
    titulo: 'Pagamentos',
    versaoApi: '2.0',
    caminhos: [],
  });

  // Arquivo truncado não devolve caminhos.
  assert.equal(extrairIdentidade(swagYaml, 'yaml', false).caminhos, undefined);
});

test('identidadesCompativeis compara protocolo, versão, título e paths', () => {
  const swagJson = extrairIdentidade(
    JSON.stringify({ swagger: '2.0', info: { title: 'Loja', version: '1.0' }, paths: { '/a': {}, '/b': {} } }),
    'json',
    true,
  );
  const swagYaml = extrairIdentidade(
    `info:\n  title: Loja\n  version: "1.0"\npaths:\n  /b:\n    get: {}\n  /a:\n    get: {}\nswagger: "2.0"\n`,
    'yaml',
    true,
  );
  assert.equal(identidadesCompativeis(swagJson, swagYaml), true);
  assert.equal(mesmaIdentidade(swagJson, swagYaml), true);

  const oa3Json = extrairIdentidade(
    JSON.stringify({ openapi: '3.0.3', info: { title: 'Pets', version: '1.0.0' }, paths: { '/pets': {} } }),
    'json',
    true,
  );
  const oa3Yaml = extrairIdentidade(
    `openapi: 3.0.3\ninfo:\n  title: Pets\n  version: 1.0.0\npaths:\n  "/pets":\n    get: {}\n`,
    'yaml',
    true,
  );
  assert.equal(identidadesCompativeis(oa3Json, oa3Yaml), true);

  // Divergências explícitas separam os arquivos.
  assert.equal(identidadesCompativeis(swagJson, { ...swagYaml, titulo: 'Outra' }), false);
  assert.equal(identidadesCompativeis(swagJson, { ...swagYaml, versaoApi: '2.0' }), false);
  assert.equal(identidadesCompativeis(swagJson, { ...swagYaml, protocolo: 'openapi', versaoSpec: '3.0.3' }), false);
  assert.equal(identidadesCompativeis(swagJson, { ...swagYaml, caminhos: ['/a'] }), false);
  assert.equal(identidadesCompativeis({}, swagYaml), false);
});

test('agruparDocumentos e descricaoDoGrupo', () => {
  const doc = (chave: string, identidade: DocumentoDetectado['identidade']): DocumentoDetectado => ({ chave, valor: chave, identidade });
  const idA = extrairIdentidade(
    JSON.stringify({ swagger: '2.0', info: { title: 'Loja', version: '1.0' }, paths: { '/pedidos': {} } }),
    'json',
    true,
  );
  const idB = extrairIdentidade(
    JSON.stringify({ swagger: '2.0', info: { title: 'Outra', version: '1.0' }, paths: { '/x': {} } }),
    'json',
    true,
  );

  // Par equivalente sem vínculo: prefere .json.
  const padrao = agruparDocumentos([
    doc('file:///p/docs/swagger.yaml', idA),
    doc('file:///p/docs/swagger.json', idA),
  ]);
  assert.equal(padrao.length, 1);
  assert.equal(padrao[0].principal.chave, 'file:///p/docs/swagger.json');
  assert.equal(padrao[0].arquivos.length, 2);

  // Par equivalente com .yaml já vinculado: mantém .yaml como principal.
  const yamlVinculado = agruparDocumentos(
    [doc('file:///p/docs/swagger.json', idA), doc('file:///p/docs/swagger.yaml', idA)],
    new Set(['file:///p/docs/swagger.yaml']),
  );
  assert.equal(yamlVinculado.length, 1);
  assert.equal(yamlVinculado[0].principal.chave, 'file:///p/docs/swagger.yaml');

  // Ambos já vinculados (banco antigo): não esconde duplicata.
  const ambosVinculados = agruparDocumentos(
    [doc('file:///p/docs/swagger.json', idA), doc('file:///p/docs/swagger.yaml', idA)],
    new Set(['file:///p/docs/swagger.json', 'file:///p/docs/swagger.yaml']),
  );
  assert.equal(ambosVinculados.length, 2);

  // Pastas diferentes, nomes-base diferentes ou specs divergentes ficam separados.
  const separados = agruparDocumentos([
    doc('file:///p/docs/swagger.json', idA),
    doc('file:///p/other/swagger.yaml', idA),
    doc('file:///p/docs/api.yaml', idA),
    doc('file:///p/docs/swagger.yml', idB),
  ]);
  assert.equal(separados.length, 4);

  assert.equal(descricaoDoGrupo('docs/swagger.json', []), 'docs');
  assert.equal(descricaoDoGrupo('docs/swagger.json', ['yaml']), 'docs (+ .yaml)');
  assert.equal(descricaoDoGrupo('docs/swagger.json', ['yaml', 'yml']), 'docs (+ .yaml, .yml)');
  assert.equal(descricaoDoGrupo('swagger.json', ['yaml']), '(+ .yaml)');
  assert.equal(descricaoDoGrupo('swagger.json', []), undefined);
});
