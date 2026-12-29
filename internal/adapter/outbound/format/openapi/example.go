package openapi

import (
	"encoding/json"
	"strings"
)

// Orçamento de geração/cópia de exemplos, em nós (evita amplificação por $ref).
// bodyBudget limita um corpo gerado; totalBudget limita a importação
// inteira (inclusive exemplos literais repetidos por $ref).
const (
	bodyBudget  = 2_000
	totalBudget = 500_000
	// maxExampleDepth corta schemas aninhados além do que um corpo de
	// verdade tem; o orçamento cuida do tamanho, isto cuida da pilha.
	maxExampleDepth = 64
	// bytesPerNode converte texto em nós: um texto longo pesa como vários nós,
	// senão um exemplo com um texto de 1 MB repetido passaria pelo orçamento.
	bytesPerNode = 16
	// freeScalarBytes isenta escalares curtos (até 64 bytes) do orçamento total,
	// pois não amplificam o documento e evitam perder valores de parâmetros
	// após corpos grandes esgotarem o orçamento.
	freeScalarBytes = 64
)

// memoEntry é um exemplo já gerado para um $ref, com o custo dele em nós.
type memoEntry struct {
	value any
	cost  int
}

// exampleGen produz o exemplo de um corpo. Cada corpo tem o seu, com o seu
// orçamento; a memória por $ref e o orçamento total são da conversão.
type exampleGen struct {
	c          *conversion
	remaining  int
	truncated  bool
	inProgress map[string]bool
}

func (c *conversion) newExampleGen() *exampleGen {
	return &exampleGen{c: c, remaining: bodyBudget, inProgress: map[string]bool{}}
}

// spend desconta n nós do corpo e da importação; falso quando não cabem.
func (g *exampleGen) spend(n int) bool {
	if n > g.c.budgetLeft {
		g.c.exhausted = true
	}
	if n > g.remaining || n > g.c.budgetLeft {
		// Passou uma vez, acabou: sem zerar, um pedaço grande recusado deixaria
		// sobra para milhares de pedaços pequenos, e o corpo seguiria crescendo
		// em marcadores vazios que ninguém conta.
		g.truncated = true
		g.remaining = 0
		return false
	}
	g.remaining -= n
	g.c.budgetLeft -= n
	return true
}

// charge desconta do orçamento da importação um valor que o documento
// escreveu (um exemplo, o valor de um parâmetro). Esses não têm o teto de um
// corpo gerado — são do tamanho que o autor escreveu —, mas um $ref pode
// repeti-los em cada operação, e por isso contam no total. Falso quando não
// cabem; a partir daí, nada mais cabe, exceto o valor simples e curto (ver
// freeScalarBytes).
func (c *conversion) charge(v any) (any, bool) {
	if v == nil {
		return nil, true
	}
	switch v.(type) {
	case *orderedObject, []any:
	default:
		if len(textOf(v)) <= freeScalarBytes {
			return v, true
		}
	}
	cost, ok := valueCost(v, c.budgetLeft)
	if !ok {
		c.budgetLeft = 0
		c.exhausted = true
		return nil, false
	}
	c.budgetLeft -= cost
	return v, true
}

// literal devolve um valor que o documento escreveu dentro de um schema, se
// ele couber no orçamento do corpo.
func (g *exampleGen) literal(v any) (any, bool) {
	cost, ok := valueCost(v, min(g.remaining, g.c.budgetLeft)+1)
	if !ok || !g.spend(cost) {
		g.truncated = true
		return nil, false
	}
	return v, true
}

// example constrói um valor de partida a partir do schema. Percorre $ref,
// allOf, oneOf e anyOf, e para no primeiro exemplo, const ou default que
// encontrar — o que o autor escreveu vale mais que o que dá para inventar.
// Propriedades readOnly ficam de fora: são as que a API devolve e não aceita.
func (g *exampleGen) example(schema *orderedObject, depth int) any {
	if schema == nil {
		return nil
	}
	if depth > maxExampleDepth || g.remaining <= 0 || g.c.budgetLeft <= 0 {
		g.truncated = true
		return emptyValue(schema)
	}
	if ref := schema.text("$ref"); ref != "" {
		return g.reference(ref, depth)
	}
	if !g.spend(1) {
		return emptyValue(schema)
	}

	for _, key := range []string{"example", "const", "default"} {
		if schema.has(key) {
			if v, ok := g.literal(schema.get(key)); ok {
				return v
			}
			return emptyValue(schema)
		}
	}
	for _, key := range []string{"examples", "enum"} {
		if l := schema.list(key); len(l) > 0 {
			if v, ok := g.literal(l[0]); ok {
				return v
			}
			return emptyValue(schema)
		}
	}
	if parts := schema.list("allOf"); len(parts) > 0 {
		return g.mergeAllOf(parts, depth)
	}
	for _, key := range []string{"oneOf", "anyOf"} {
		if parts := schema.list(key); len(parts) > 0 {
			return g.example(asObject(parts[0]), depth+1)
		}
	}

	typ := schemaType(schema)
	props := schema.obj("properties")
	if typ == "object" || props != nil {
		obj := newObject(props.size())
		for _, name := range props.keys() {
			prop := asObject(props.get(name))
			if prop == nil || asBool(prop.get("readOnly")) {
				continue
			}
			obj.set(name, g.example(prop, depth+1))
			if g.remaining <= 0 {
				break // o orçamento acabou: o resto das propriedades fica de fora
			}
		}
		if obj.size() == 0 {
			if extra := schema.obj("additionalProperties"); extra != nil {
				obj.set(g.c.defaultText("chave"), g.example(extra, depth+1))
			}
		}
		return obj
	}
	if typ == "array" {
		return []any{g.example(schema.obj("items"), depth+1)}
	}
	return g.exampleValue(typ, schema.text("format"))
}

// reference gera o exemplo de um $ref, guardando o resultado: o mesmo schema
// referenciado em cem lugares é percorrido uma vez só. Reaproveitar custa o
// tamanho do que foi gerado, para o orçamento contar o corpo que sai, e não o
// trabalho de gerá-lo.
func (g *exampleGen) reference(ref string, depth int) any {
	if g.inProgress[ref] {
		// Um schema que se referencia — uma árvore, um comentário com
		// respostas — pararia aqui em recursão infinita. O campo fica, nulo.
		return nil
	}
	if m, ok := g.c.memo[ref]; ok {
		if !g.spend(m.cost) {
			return &orderedObject{values: map[string]any{}}
		}
		return m.value
	}
	target, ok := g.c.resolve(ref)
	if !ok {
		return nil
	}
	schema := asObject(target)

	before, truncatedBefore := g.remaining, g.truncated
	g.truncated = false
	g.inProgress[ref] = true
	v := g.example(schema, depth+1)
	delete(g.inProgress, ref)
	if !g.truncated {
		g.c.memo[ref] = memoEntry{value: v, cost: before - g.remaining}
	}
	g.truncated = g.truncated || truncatedBefore
	return v
}

// mergeAllOf combina as partes de um allOf: as chaves dos objetos, na ordem das
// partes. Um objeto novo, porque as partes podem vir da memória de $ref, que
// outros corpos estão usando.
func (g *exampleGen) mergeAllOf(parts []any, depth int) any {
	merged := newObject(0)
	var first any
	for _, part := range parts {
		v := g.example(asObject(part), depth+1)
		if sub := asObject(v); sub != nil {
			for _, key := range sub.keysList {
				merged.set(key, sub.values[key])
			}
		} else if first == nil {
			first = v
		}
	}
	if merged.size() == 0 && first != nil {
		return first
	}
	return merged
}

// emptyValue é o que fica no lugar de um schema que o orçamento cortou: objeto e
// referência viram {}, lista vira [], o resto vira nulo. Mantém o JSON válido
// e a forma de cima reconhecível; as propriedades seguintes do mesmo objeto
// nem entram.
func emptyValue(schema *orderedObject) any {
	if schema.has("$ref") || schema.has("properties") {
		return newObject(0)
	}
	switch schemaType(schema) {
	case "object":
		return newObject(0)
	case "array":
		return []any{}
	}
	return nil
}

// valueCost conta os nós de um valor, parando assim que passar de limit.
func valueCost(v any, limit int) (int, bool) {
	total := 0
	var count func(any) bool
	count = func(v any) bool {
		total++
		switch val := v.(type) {
		case *orderedObject:
			for _, key := range val.keys() {
				total += len(key) / bytesPerNode
				if total > limit || !count(val.values[key]) {
					return false
				}
			}
		case []any:
			for _, item := range val {
				if total > limit || !count(item) {
					return false
				}
			}
		case string:
			total += len(val) / bytesPerNode
		}
		return total <= limit
	}
	ok := count(v)
	return total, ok
}

// schemaType lê "type", que no OpenAPI 3.1 também pode ser uma lista.
func schemaType(schema *orderedObject) string {
	if types := schema.list("type"); types != nil {
		for _, t := range types {
			if name := textOf(t); name != "" && name != "null" {
				return name
			}
		}
		return ""
	}
	return schema.text("type")
}

// exampleValue é o valor de partida de um campo sem exemplo declarado. Os
// formatos com sintaxe própria ganham um valor válido, para o corpo importado
// já passar por uma validação de formato.
func (g *exampleGen) exampleValue(typ, format string) any {
	switch format {
	case "date-time":
		return "2024-01-01T00:00:00Z"
	case "date":
		return "2024-01-01"
	case "uuid":
		return "00000000-0000-0000-0000-000000000000"
	case "email":
		return g.c.defaultText("usuario@exemplo.com")
	case "uri", "url":
		return g.c.defaultText("https://exemplo.com")
	}
	switch typ {
	case "integer", "number":
		return json.Number("0")
	case "boolean":
		return false
	case "string", "file":
		return ""
	}
	return nil
}

// exampleText escreve um exemplo como corpo: texto fica como está (um
// documento pode trazer o corpo JSON já escrito como texto), o resto vira
// JSON legível quando o tipo é JSON.
func exampleText(v any, isJSON bool) string {
	if s, ok := v.(string); ok {
		return s
	}
	if isJSON || asObject(v) != nil {
		return indentedJSON(v)
	}
	if _, isList := v.([]any); isList {
		return indentedJSON(v)
	}
	return textOf(v)
}

// isJSONMediaType diz se um tipo de mídia é JSON, inclusive os específicos de uma API
// (application/vnd.api+json, application/problem+json).
func isJSONMediaType(mediaType string) bool {
	return strings.Contains(strings.ToLower(mediaType), "json")
}
