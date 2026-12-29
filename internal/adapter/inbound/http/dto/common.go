// Package dto define objetos de transferência HTTP de entrada e saída e
// mapeadores explícitos para/de modelos de domínio. Os handlers HTTP
// decodificam e codificam apenas tipos deste pacote (ou DTOs de aplicação),
// mantendo as entidades internas desacopladas da serialização HTTP.
package dto

import (
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// KeyValue é a representação JSON HTTP de um par chave-valor (headers, query,
// cookies ou variáveis).
type KeyValue struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
	Secret      bool   `json:"secret,omitempty"`
}

// KeyValuesFromDomain converte pares chave-valor do domínio para DTOs HTTP, preservando nil vs vazio.
func KeyValuesFromDomain(src []shared.KeyValue) []KeyValue {
	if src == nil {
		return nil
	}
	out := make([]KeyValue, len(src))
	for i, kv := range src {
		out[i] = KeyValue{
			Key: kv.Key, Value: kv.Value, Description: kv.Description,
			Enabled: kv.Enabled, Secret: kv.Secret,
		}
	}
	return out
}

// KeyValuesToDomain converte DTOs HTTP chave-valor para o domínio, preservando nil vs vazio.
func KeyValuesToDomain(src []KeyValue) []shared.KeyValue {
	if src == nil {
		return nil
	}
	out := make([]shared.KeyValue, len(src))
	for i, kv := range src {
		out[i] = shared.KeyValue{
			Key: kv.Key, Value: kv.Value, Description: kv.Description,
			Enabled: kv.Enabled, Secret: kv.Secret,
		}
	}
	return out
}

// Scripts é a representação JSON HTTP de scripts de pré-requisição e de teste.
type Scripts struct {
	PreRequest string `json:"preRequest,omitempty"`
	Test       string `json:"test,omitempty"`
}

// ScriptsFromDomain converte Scripts do domínio para DTO HTTP.
func ScriptsFromDomain(s script.Scripts) Scripts {
	return Scripts{PreRequest: s.PreRequest, Test: s.Test}
}

// ScriptsToDomain converte um DTO HTTP Scripts para o domínio.
func ScriptsToDomain(s Scripts) script.Scripts {
	return script.Scripts{PreRequest: s.PreRequest, Test: s.Test}
}

// Timestamp é um alias para shared.Timestamp (serialização RFC3339 ou vazio em rascunho).
type Timestamp = shared.Timestamp
