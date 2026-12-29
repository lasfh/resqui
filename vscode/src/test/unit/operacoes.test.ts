import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { chaveDaOperacao, extrairOperacoesComLinha } from '../../puro/operacoes';

describe('operacoes (CodeLens)', () => {
  it('normaliza parâmetros na chave igual ao Go', () => {
    assert.equal(chaveDaOperacao('get', '/pets/{petId}/owners/{id}'), 'GET /pets/{}/owners/{}');
    assert.equal(chaveDaOperacao('POST', '/users'), 'POST /users');
  });

  it('extrai operações YAML sob paths: ignorando components/schemas e comentários', () => {
    const yaml = `
openapi: 3.0.3
info:
  title: Petstore
  description: |
    get: exemplo dentro de bloco escalar
paths:
  /pets:
    get:
      summary: Listar
    post:
      summary: Criar
  /pets/{id}:
    delete:
      summary: Remover
components:
  schemas:
    /nao-e-rota:
      get:
        type: string
`;
    const ops = extrairOperacoesComLinha(yaml, 'yaml');
    assert.deepEqual(
      ops.map((o) => ({ metodo: o.metodo, caminho: o.caminho, sourceKey: o.sourceKey, linha: o.linha })),
      [
        { metodo: 'GET', caminho: '/pets', sourceKey: 'GET /pets', linha: 8 },
        { metodo: 'POST', caminho: '/pets', sourceKey: 'POST /pets', linha: 10 },
        { metodo: 'DELETE', caminho: '/pets/{id}', sourceKey: 'DELETE /pets/{}', linha: 13 },
      ],
    );
  });

  it('extrai operações JSON com numeração de linha precisa', () => {
    const json = `{
  "openapi": "3.0.3",
  "paths": {
    "/items/{itemId}": {
      "get": {
        "summary": "Buscar"
      },
      "patch": {
        "summary": "Atualizar"
      }
    }
  }
}`;
    const ops = extrairOperacoesComLinha(json, 'json');
    assert.deepEqual(
      ops.map((o) => ({ metodo: o.metodo, caminho: o.caminho, sourceKey: o.sourceKey, linha: o.linha })),
      [
        { metodo: 'GET', caminho: '/items/{itemId}', sourceKey: 'GET /items/{}', linha: 4 },
        { metodo: 'PATCH', caminho: '/items/{itemId}', sourceKey: 'PATCH /items/{}', linha: 7 },
      ],
    );
  });
});
