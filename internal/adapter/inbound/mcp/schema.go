package mcp

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// paramDescriptions são as descrições dos argumentos de uma tool, pelo nome JSON,
// já no idioma do servidor.
type paramDescriptions map[string]string

// registerTool adiciona uma tool cujo resultado é serializado em JSON.
//
// O schema de entrada sai do tipo In, como o SDK o derivaria, mas montado
// aqui: o SDK só conhece a descrição escrita na tag `jsonschema`, que é uma
// constante do código, e as descrições precisam sair no idioma do servidor.
// Por isso o tipo dá nomes, tipos e obrigatoriedade, e desc dá o texto.
//
// O handler recebe um contexto com o idioma (i18n.WithLocale), e o erro que
// ele devolve sai traduzido: é texto para o agente ler e corrigir a própria
// chamada.
func registerTool[In any](s *mcp.Server, l i18n.Locale, t *mcp.Tool, desc paramDescriptions, h func(context.Context, In) (any, error)) {
	t.InputSchema = schemaOf[In](desc)
	mcp.AddTool(s, t, func(ctx context.Context, _ *mcp.CallToolRequest, input In) (*mcp.CallToolResult, any, error) {
		ctx = i18n.WithLocale(ctx, l)
		val, err := h(ctx, input)
		if err != nil {
			// Devolvido como erro da tool, e não do protocolo: o agente precisa
			// ler o que deu errado para corrigir a própria chamada.
			return nil, nil, localizeError(err, l)
		}
		b, err := json.Marshal(val)
		if err != nil {
			return nil, nil, localizeError(i18n.Errorf("serializar o resultado: %w", err), l)
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil, nil
	})
}

// localizedError é um erro com o texto já traduzido. Continua embrulhando o
// original, para quem o examina com errors.Is e errors.As.
type localizedError struct {
	err  error
	text string
}

func (e *localizedError) Error() string { return e.text }
func (e *localizedError) Unwrap() error { return e.err }

// localizeError devolve err com o texto no idioma l. Em pt-BR, ou quando nada muda
// (o erro da API, que já veio no idioma pedido; o de rede, que não se
// traduz), devolve o próprio err.
func localizeError(err error, l i18n.Locale) error {
	text := i18n.Localize(err, l)
	if text == err.Error() {
		return err
	}
	return &localizedError{err: err, text: text}
}

// schemaOf monta o JSON Schema dos argumentos de tipo In com as regras que o
// SDK (jsonschema-go) usaria para derivá-lo — nome pela tag json, obrigatório
// sem omitempty, objeto fechado (additionalProperties: false), fatia que
// aceita null —, para o agente receber o mesmo contrato de antes, só que com
// as descrições de desc.
func schemaOf[In any](desc paramDescriptions) map[string]any {
	return schemaOfType(reflect.TypeFor[In](), desc)
}

func schemaOfType(t reflect.Type, desc paramDescriptions) map[string]any {
	switch t.Kind() {
	case reflect.Pointer:
		return schemaOfType(t.Elem(), desc)
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Slice:
		return map[string]any{"type": []string{"null", "array"}, "items": schemaOfType(t.Elem(), nil)}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": schemaOfType(t.Elem(), nil)}
	case reflect.Struct:
		s := map[string]any{"type": "object", "additionalProperties": false}
		properties := map[string]any{}
		var required []string
		for _, field := range reflect.VisibleFields(t) {
			if !field.IsExported() || field.Anonymous {
				continue
			}
			name, opts, _ := strings.Cut(field.Tag.Get("json"), ",")
			if name == "-" {
				continue
			}
			if name == "" {
				name = field.Name
			}
			p := schemaOfType(field.Type, nil)
			if d := desc[name]; d != "" {
				p["description"] = d
			}
			properties[name] = p
			if !strings.Contains(","+opts+",", ",omitempty,") && !strings.Contains(","+opts+",", ",omitzero,") {
				required = append(required, name)
			}
		}
		if len(properties) > 0 {
			s["properties"] = properties
		}
		if len(required) > 0 {
			s["required"] = required
		}
		return s
	}
	// Os argumentos das tools só usam os tipos acima; o resto fica sem
	// restrição, como o jsonschema-go faz com interface.
	return map[string]any{}
}
