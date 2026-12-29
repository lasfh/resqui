package openapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOperationContractExtractsRequestBodyOpenAPI3(t *testing.T) {
	t.Parallel()

	spec := `{
		"openapi": "3.0.3",
		"info": {"title": "Loja", "version": "1.0.0"},
		"paths": {
			"/pedidos": {
				"post": {
					"summary": "Criar pedido",
					"requestBody": {
						"description": "Dados do pedido",
						"required": true,
						"content": {
							"application/json": {
								"schema": {"$ref": "#/components/schemas/NovoPedido"},
								"example": {"clienteId": "c-1", "itens": [{"sku": "A1", "qtd": 2}]},
								"examples": {
									"simples": {"value": {"clienteId": "c-2", "itens": []}},
									"externo": {"externalValue": "https://exemplo.com/a.json"}
								}
							},
							"multipart/form-data": {
								"schema": {
									"type": "object",
									"properties": {
										"nota": {"type": "string", "description": "Observação"},
										"anexo": {"type": "string", "format": "binary"}
									}
								}
							}
						}
					},
					"responses": {
						"201": {"description": "Criado"}
					}
				}
			}
		},
		"components": {
			"schemas": {
				"NovoPedido": {
					"type": "object",
					"required": ["clienteId", "itens"],
					"properties": {
						"clienteId": {"type": "string", "description": "ID do cliente"},
						"itens": {
							"type": "array",
							"items": {
								"type": "object",
								"properties": {
									"sku": {"type": "string"},
									"qtd": {"type": "integer", "minimum": 1}
								}
							}
						}
					}
				}
			}
		}
	}`

	col, _, err := Import([]byte(spec))
	if err != nil {
		t.Fatal(err)
	}
	if len(col.Items) != 1 || col.Items[0].Contract == nil || !col.Items[0].Contract.HasRequestBody() {
		t.Fatalf("esperava RequestBodyContract preenchido, veio %+v", col.Items)
	}
	rb := col.Items[0].Contract.RequestBody
	if !rb.Required || rb.Description != "Dados do pedido" {
		t.Fatalf("metadados inesperados: %+v", rb)
	}
	mt, ok := rb.ContentTypes["application/json"]
	if !ok {
		t.Fatalf("media type application/json ausente: %+v", rb.ContentTypes)
	}
	if !strings.Contains(string(mt.Schema), `"ID do cliente"`) || !strings.Contains(string(mt.Schema), `"minimum":1`) {
		t.Fatalf("schema resolvido inesperado: %s", string(mt.Schema))
	}
	if !strings.Contains(string(mt.Example), `"c-1"`) {
		t.Fatalf("exemplo inesperado: %s", string(mt.Example))
	}
	if len(mt.Examples) != 1 || !json.Valid(mt.Examples["simples"]) {
		t.Fatalf("examples inesperados (externo deveria ser ignorado): %+v", mt.Examples)
	}
	if _, ok := rb.ContentTypes["multipart/form-data"]; !ok {
		t.Fatalf("media type multipart/form-data ausente")
	}
}

func TestOperationContractExtractsRequestBodySwagger2(t *testing.T) {
	t.Parallel()

	spec := `{
		"swagger": "2.0",
		"info": {"title": "Swagger Loja", "version": "1.0.0"},
		"paths": {
			"/produtos": {
				"post": {
					"consumes": ["application/json"],
					"parameters": [
						{
							"name": "body",
							"in": "body",
							"description": "Produto",
							"required": true,
							"schema": {"$ref": "#/definitions/Produto"}
						}
					],
					"responses": {"200": {"description": "ok"}}
				}
			},
			"/upload": {
				"post": {
					"parameters": [
						{"name": "titulo", "in": "formData", "type": "string", "required": true, "description": "Título"},
						{"name": "arquivo", "in": "formData", "type": "file", "required": true}
					]
				}
			}
		},
		"definitions": {
			"Produto": {
				"type": "object",
				"required": ["nome"],
				"properties": {
					"nome": {"type": "string", "description": "Nome do produto"},
					"preco": {"type": "number"}
				}
			}
		}
	}`

	col, _, err := Import([]byte(spec))
	if err != nil {
		t.Fatal(err)
	}
	if len(col.Items) != 2 {
		t.Fatalf("esperava 2 itens, veio %d", len(col.Items))
	}

	prod := col.Items[0].Contract
	if prod == nil || !prod.HasRequestBody() {
		t.Fatalf("esperava requestBody no /produtos: %+v", prod)
	}
	if !strings.Contains(string(prod.RequestBody.ContentTypes["application/json"].Schema), `"Nome do produto"`) {
		t.Fatalf("schema do Swagger 2.0 inesperado: %s", string(prod.RequestBody.ContentTypes["application/json"].Schema))
	}

	upload := col.Items[1].Contract
	if upload == nil || !upload.HasRequestBody() {
		t.Fatalf("esperava requestBody no /upload (mesmo sem responses detalhadas): %+v", upload)
	}
	mp, ok := upload.RequestBody.ContentTypes["multipart/form-data"]
	if !ok {
		t.Fatalf("esperava multipart/form-data no /upload: %+v", upload.RequestBody.ContentTypes)
	}
	if !strings.Contains(string(mp.Schema), `"format":"binary"`) || !strings.Contains(string(mp.Schema), `"Título"`) {
		t.Fatalf("schema formData inesperado: %s", string(mp.Schema))
	}
}
