package openapi

import (
	"encoding/json"
	"strings"

	"github.com/lasfh/resqui/internal/domain/collection"
)

const (
	maxContractDepth    = 16
	maxContractNodes    = 2000
	maxContractExamples = 3
)

type cachedContractRef struct {
	raw       json.RawMessage
	truncated bool
}

// operationContract extrai o contrato de resposta e o schema do corpo de
// requisição (status, headers obrigatórios, media types, JSON Schemas resolvidos
// localmente e exemplos) de uma operação OpenAPI 3.x ou Swagger 2.0. Devolve
// nil se não houver dados úteis ou se passar do teto collection.MaxContractBytes.
func (c *conversion) operationContract(o *operation, params []*orderedObject, sourceKey string) *collection.ResponseContract {
	out := &collection.ResponseContract{
		Operation:   sourceKey,
		RequestBody: c.operationRequestBodyContract(o, params, true),
	}

	if responses := o.op.obj("responses"); responses.size() > 0 {
		out.Responses = make(map[string]collection.ExpectedResponse, responses.size())
		produces := c.docStringList(o.op, "produces")
		for _, status := range responses.keys() {
			resp := c.follow(responses.get(status))
			if resp == nil {
				continue
			}
			var expected collection.ExpectedResponse

			if hdrs := resp.obj("headers"); hdrs != nil {
				for _, hName := range hdrs.keys() {
					hObj := c.follow(hdrs.get(hName))
					if req, _ := hObj.get("required").(bool); req {
						expected.RequiredHeaders = append(expected.RequiredHeaders, hName)
					}
				}
			}

			// OpenAPI 3.x: content -> mediaType -> schema.
			if content := resp.obj("content"); content.size() > 0 {
				expected.ContentTypes = make(map[string]json.RawMessage, content.size())
				for _, mt := range content.keys() {
					media := content.obj(mt)
					var rawSchema json.RawMessage
					if media != nil && media.has("schema") {
						rawSchema, _ = c.marshalSchemaCached(media.get("schema"), false)
					}
					expected.ContentTypes[strings.ToLower(strings.TrimSpace(mt))] = rawSchema
				}
			} else if c.swagger && resp.has("schema") {
				// Swagger 2.0: schema direto na resposta + produces.
				if b, ok := c.marshalSchemaCached(resp.get("schema"), false); ok {
					mts := produces
					if len(mts) == 0 {
						mts = []string{"application/json"}
					}
					expected.ContentTypes = make(map[string]json.RawMessage, len(mts))
					for _, mt := range mts {
						expected.ContentTypes[strings.ToLower(strings.TrimSpace(mt))] = b
					}
				}
			}

			if len(expected.ContentTypes) > 0 || len(expected.RequiredHeaders) > 0 {
				out.Responses[status] = expected
			} else {
				out.Responses[status] = collection.ExpectedResponse{}
			}
		}
	}

	if !out.HasData() {
		return nil
	}
	if fitsContractLimit(out) {
		return out
	}

	// Se o contrato passou do teto com descrições e exemplos, tenta manter o
	// requestBody compacto (apenas tipos e restrições) antes de descartá-lo.
	if out.RequestBody != nil {
		out.RequestBody = c.operationRequestBodyContract(o, params, false)
		if fitsContractLimit(out) {
			return out
		}
		out.RequestBody = nil
	}
	if !out.HasData() || !fitsContractLimit(out) {
		return nil
	}
	return out
}

// fitsContractLimit evita serializar o contrato inteiro quando a soma dos
// pedaços já deixa claro que ele cabe com folga (ou que estoura o limite),
// preservando desempenho em especificações com dezenas de milhares de rotas.
func fitsContractLimit(out *collection.ResponseContract) bool {
	if out == nil {
		return true
	}
	total := len(out.Operation) + 64
	if rb := out.RequestBody; rb != nil {
		total += len(rb.Description) + 64
		for mt, entry := range rb.ContentTypes {
			total += len(mt) + len(entry.Schema) + len(entry.Example) + 64
			for name, ex := range entry.Examples {
				total += len(name) + len(ex) + 16
			}
		}
	}
	for status, resp := range out.Responses {
		total += len(status) + 32
		for _, h := range resp.RequiredHeaders {
			total += len(h) + 8
		}
		for mt, raw := range resp.ContentTypes {
			total += len(mt) + len(raw) + 16
		}
	}
	if total <= collection.MaxContractBytes/2 {
		return true
	}
	if total > collection.MaxContractBytes*2 {
		return false
	}
	b, err := json.Marshal(out)
	return err == nil && len(b) <= collection.MaxContractBytes
}

// marshalSchemaCached resolve e serializa um schema respeitando teto de
// nós (contra bombas de $ref) e memorizando referências puras `#/...` para que
// documentos gigantes com milhares de operações não reexpandam o mesmo schema.
func (c *conversion) marshalSchemaCached(v any, includeText bool) (json.RawMessage, bool) {
	if v == nil {
		return nil, false
	}
	obj := asObject(v)
	key := ""
	if obj != nil && obj.size() == 1 {
		if ref := obj.text("$ref"); ref != "" && strings.HasPrefix(ref, "#/") {
			mode := "0"
			if includeText {
				mode = "1"
			}
			key = ref + "\x00" + mode
			if cached, ok := c.contractRefCache[key]; ok {
				if cached.truncated || len(cached.raw) == 0 {
					return nil, false
				}
				return cached.raw, true
			}
		}
	}

	budget := maxContractNodes
	truncated := false
	resolved := c.resolveRequestSchema(v, map[string]bool{}, 0, includeText, &budget, &truncated)
	if truncated {
		if key != "" && c.contractRefCache != nil {
			c.contractRefCache[key] = cachedContractRef{truncated: true}
		}
		return nil, false
	}
	b, err := json.Marshal(resolved)
	if err != nil {
		return nil, false
	}
	if len(b) > collection.MaxContractBytes {
		if key != "" && c.contractRefCache != nil {
			c.contractRefCache[key] = cachedContractRef{truncated: true}
		}
		return nil, false
	}
	if key != "" && c.contractRefCache != nil {
		c.contractRefCache[key] = cachedContractRef{raw: b}
	}
	return b, true
}

// operationRequestBodyContract extrai os schemas e exemplos do corpo de requisição
// em OpenAPI 3.x (requestBody.content) ou Swagger 2.0 (in: body / in: formData).
func (c *conversion) operationRequestBodyContract(o *operation, params []*orderedObject, includeText bool) *collection.RequestBodyContract {
	// OpenAPI 3.x: requestBody.content.
	if rb := c.follow(o.op.get("requestBody")); rb != nil {
		if content := rb.obj("content"); content.size() > 0 {
			out := &collection.RequestBodyContract{
				Required:     asBool(rb.get("required")),
				ContentTypes: make(map[string]collection.RequestMediaTypeContract, content.size()),
			}
			if includeText {
				out.Description = strings.TrimSpace(rb.text("description"))
			}
			for _, mt := range content.keys() {
				media := content.obj(mt)
				if media == nil {
					continue
				}
				key := strings.ToLower(strings.TrimSpace(mt))
				if key == "" {
					continue
				}
				var entry collection.RequestMediaTypeContract
				if media.has("schema") {
					if b, ok := c.marshalSchemaCached(media.get("schema"), includeText); ok {
						entry.Schema = b
					}
				}
				if includeText {
					if media.has("example") {
						if b, err := json.Marshal(c.valueToJSON(media.get("example"), 0)); err == nil {
							entry.Example = b
						}
					}
					if exs := media.obj("examples"); exs.size() > 0 {
						extracted := make(map[string]json.RawMessage, min(exs.size(), maxContractExamples))
						for _, name := range exs.keys() {
							if len(extracted) >= maxContractExamples {
								break
							}
							item := c.follow(exs.get(name))
							if item == nil || !item.has("value") || item.text("externalValue") != "" {
								continue
							}
							if b, err := json.Marshal(c.valueToJSON(item.get("value"), 0)); err == nil {
								extracted[name] = b
							}
						}
						if len(extracted) > 0 {
							entry.Examples = extracted
						}
					}
				}
				out.ContentTypes[key] = entry
			}
			if len(out.ContentTypes) > 0 {
				return out
			}
		}
	}

	// Swagger 2.0: parâmetro in: body ou parâmetros in: formData.
	consumes := c.docStringList(o.op, "consumes")
	var formData []*orderedObject
	for _, p := range params {
		switch strings.ToLower(p.text("in")) {
		case "body":
			mts := consumes
			if len(mts) == 0 {
				mts = []string{"application/json"}
			}
			var entry collection.RequestMediaTypeContract
			if p.has("schema") {
				if b, ok := c.marshalSchemaCached(p.get("schema"), includeText); ok {
					entry.Schema = b
				}
			}
			if includeText && p.has("example") {
				if b, err := json.Marshal(c.valueToJSON(p.get("example"), 0)); err == nil {
					entry.Example = b
				}
			}
			out := &collection.RequestBodyContract{
				Required:     asBool(p.get("required")),
				ContentTypes: make(map[string]collection.RequestMediaTypeContract, len(mts)),
			}
			if includeText {
				out.Description = strings.TrimSpace(p.text("description"))
			}
			for _, mt := range mts {
				key := strings.ToLower(strings.TrimSpace(mt))
				if key != "" {
					out.ContentTypes[key] = entry
				}
			}
			if len(out.ContentTypes) > 0 {
				return out
			}
		case "formdata":
			formData = append(formData, p)
		}
	}

	if len(formData) > 0 {
		props := make(map[string]any, len(formData))
		var reqs []string
		hasFile := false
		for _, p := range formData {
			name := p.text("name")
			if name == "" {
				continue
			}
			prop := map[string]any{}
			typ := strings.ToLower(p.text("type"))
			if typ == "file" {
				hasFile = true
				prop["type"] = "string"
				prop["format"] = "binary"
			} else if typ != "" {
				prop["type"] = typ
			}
			for _, k := range []string{"format", "enum", "default", "items", "minimum", "maximum", "minLength", "maxLength", "pattern"} {
				if p.has(k) {
					prop[k] = c.valueToJSON(p.get(k), 0)
				}
			}
			if includeText {
				if desc := strings.TrimSpace(p.text("description")); desc != "" {
					prop["description"] = desc
				}
				if p.has("x-example") {
					prop["example"] = c.valueToJSON(p.get("x-example"), 0)
				}
			}
			props[name] = prop
			if asBool(p.get("required")) {
				reqs = append(reqs, name)
			}
		}
		if len(props) == 0 {
			return nil
		}
		schema := map[string]any{
			"type":       "object",
			"properties": props,
		}
		if len(reqs) > 0 {
			schema["required"] = reqs
		}
		rawSchema, err := json.Marshal(schema)
		if err != nil {
			return nil
		}
		mediaType := "application/x-www-form-urlencoded"
		if hasFile || strings.Contains(strings.ToLower(preferred(consumes)), "multipart/") {
			mediaType = "multipart/form-data"
		}
		return &collection.RequestBodyContract{
			Required: len(reqs) > 0,
			ContentTypes: map[string]collection.RequestMediaTypeContract{
				mediaType: {Schema: rawSchema},
			},
		}
	}
	return nil
}

// resolveRequestSchema expande $ref locais com proteção contra ciclos,
// profundidade e teto de nós, preservando metadados úteis à IA (description,
// example, examples) quando includeText é verdadeiro.
func (c *conversion) resolveRequestSchema(v any, seen map[string]bool, depth int, includeText bool, budget *int, truncated *bool) any {
	if depth > maxContractDepth || v == nil {
		return nil
	}
	if *budget <= 0 {
		*truncated = true
		return nil
	}
	*budget--

	switch x := v.(type) {
	case *orderedObject:
		if ref := x.text("$ref"); ref != "" && strings.HasPrefix(ref, "#/") {
			if seen[ref] {
				return map[string]any{}
			}
			target := c.resolveLocalPointer(ref)
			if target == nil {
				return map[string]any{}
			}
			seen[ref] = true
			res := c.resolveRequestSchema(target, seen, depth+1, includeText, budget, truncated)
			delete(seen, ref)
			return res
		}
		m := make(map[string]any, x.size())
		for _, k := range x.keysList {
			switch k {
			case "xml", "externalDocs", "deprecated":
				continue
			case "description", "example", "examples":
				if !includeText {
					continue
				}
			}
			m[k] = c.resolveRequestSchema(x.values[k], seen, depth+1, includeText, budget, truncated)
			if *truncated {
				return nil
			}
		}
		return m
	case []any:
		out := make([]any, 0, len(x))
		for _, item := range x {
			out = append(out, c.resolveRequestSchema(item, seen, depth+1, includeText, budget, truncated))
			if *truncated {
				return nil
			}
		}
		return out
	default:
		return v
	}
}

// valueToJSON converte objetos internos (*orderedObject) em map[string]any para
// serialização JSON de exemplos e valores padrão do schema.
func (c *conversion) valueToJSON(v any, depth int) any {
	if depth > maxContractDepth || v == nil {
		return nil
	}
	switch x := v.(type) {
	case *orderedObject:
		m := make(map[string]any, x.size())
		for _, k := range x.keysList {
			m[k] = c.valueToJSON(x.values[k], depth+1)
		}
		return m
	case []any:
		out := make([]any, 0, len(x))
		for _, item := range x {
			out = append(out, c.valueToJSON(item, depth+1))
		}
		return out
	default:
		return v
	}
}

func (c *conversion) resolveLocalPointer(ref string) any {
	parts := strings.Split(strings.TrimPrefix(ref, "#/"), "/")
	var cur any = c.root
	for _, p := range parts {
		p = strings.ReplaceAll(strings.ReplaceAll(p, "~1", "/"), "~0", "~")
		obj := asObject(cur)
		if obj == nil || !obj.has(p) {
			return nil
		}
		cur = obj.get(p)
	}
	return cur
}
