package openapi

import (
	"fmt"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// operationParams junta os parâmetros do caminho com os da operação,
// resolvendo $ref. O da operação vence o do caminho quando os dois descrevem
// o mesmo parâmetro, como manda a especificação. Parâmetro que não é objeto,
// ou sem nome ou sem "in", vai para os campos inválidos da operação.
func (c *conversion) operationParams(o *operation) []*orderedObject {
	out := []*orderedObject{}
	index := map[string]int{}
	add := func(fromPath bool, i int, raw any) {
		p := c.follow(raw)
		if p == nil || p.text("name") == "" || p.text("in") == "" {
			// Um $ref para outro arquivo já é avisado pela referência.
			if ref := asObject(raw).text("$ref"); ref == "" || strings.HasPrefix(ref, "#") {
				if fromPath {
					o.invalid = append(o.invalid, i18n.Errorf("parameters do caminho[%d]", i))
				} else {
					o.invalid = append(o.invalid, docField(fmt.Sprintf("parameters[%d]", i)))
				}
			}
			return
		}
		key := strings.ToLower(p.text("in")) + "\x00" + p.text("name")
		if j, exists := index[key]; exists {
			out[j] = p
			return
		}
		index[key] = len(out)
		out = append(out, p)
	}
	if v := o.item.get("parameters"); v != nil {
		if _, ok := v.([]any); !ok {
			o.invalid = append(o.invalid, i18n.New("parameters do caminho"))
		}
	}
	for i, p := range o.item.list("parameters") {
		add(true, i, p)
	}
	for i, p := range o.op.list("parameters") {
		add(false, i, p)
	}
	return out
}

// paramRows devolve as linhas de query, header ou cookie de um
// parâmetro. Quase sempre é uma; uma lista em query que a especificação manda
// "explodir" (`ids=1&ids=2`) vira uma linha por item, que é como ela vai na URL.
func (c *conversion) paramRows(p *orderedObject, in string) []shared.KeyValue {
	val := c.paramValue(p)
	name, desc := p.text("name"), p.text("description")
	// O que a API exige nasce ligado; o que é opcional vem desligado, visível
	// para quem quiser usar sem sujar a chamada mais simples.
	required := asBool(p.get("required"))

	list, isList := val.([]any)
	if !isList || in != "query" || !c.shouldExplode(p) {
		text := c.joinListValue(p, val)
		return []shared.KeyValue{{
			Key: name, Value: text, Description: desc, Enabled: required || text != "",
		}}
	}
	if len(list) == 0 {
		return []shared.KeyValue{{Key: name, Description: desc, Enabled: required}}
	}
	out := make([]shared.KeyValue, 0, len(list))
	for _, item := range list {
		out = append(out, shared.KeyValue{Key: name, Value: textOf(item), Description: desc, Enabled: true})
	}
	return out
}

// shouldExplode diz se uma lista em query vai repetindo a chave. No Swagger 2.0 é o
// collectionFormat multi; no OpenAPI 3 é o padrão (style form, explode
// verdadeiro), a menos que o documento diga o contrário.
func (c *conversion) shouldExplode(p *orderedObject) bool {
	if c.swagger {
		return p.text("collectionFormat") == "multi"
	}
	style := p.text("style")
	if style != "" && style != "form" {
		return false
	}
	if p.has("explode") {
		return asBool(p.get("explode"))
	}
	return true
}

// joinListValue escreve o valor de um parâmetro com o separador que o estilo
// dele pede: vírgula por padrão, espaço, tabulação ou barra vertical.
func (c *conversion) joinListValue(p *orderedObject, val any) string {
	list, ok := val.([]any)
	if !ok {
		return textOf(val)
	}
	sep := ","
	switch {
	case p.text("collectionFormat") == "ssv", p.text("style") == "spaceDelimited":
		sep = " "
	case p.text("collectionFormat") == "tsv":
		sep = "\t"
	case p.text("collectionFormat") == "pipes", p.text("style") == "pipeDelimited":
		sep = "|"
	}
	parts := make([]string, 0, len(list))
	for _, item := range list {
		parts = append(parts, textOf(item))
	}
	return strings.Join(parts, sep)
}

// paramValue busca exemplo, default ou primeiro enum declarado no
// parâmetro, schema ou content. Não inventa valor por tipo para não alterar a
// chamada (ex.: enviar limit=0).
func (c *conversion) paramValue(p *orderedObject) any {
	v, _ := c.paramValueWithCut(p)
	return v
}

// paramValueWithCut é paramValue dizendo também se o documento
// declarava um valor que o orçamento cortou: aí o valor vazio não é falta do
// documento, e o aviso de "sem exemplo" seria falso (o aviso do documento já
// fala do corte).
func (c *conversion) paramValueWithCut(p *orderedObject) (any, bool) {
	v, ok := c.charge(c.declaredParamValue(p))
	return v, !ok
}

func (c *conversion) declaredParamValue(p *orderedObject) any {
	if v, ok := c.declaredExample(p); ok {
		return v
	}
	if p.has("default") {
		return p.get("default")
	}
	if enum := p.list("enum"); len(enum) > 0 {
		return enum[0]
	}
	if v := c.declaredValue(p.obj("schema"), 0); v != nil {
		return v
	}
	// No 3.x, um parâmetro pode trazer content no lugar de schema (um filtro
	// em JSON na query, por exemplo).
	if content := p.obj("content"); content.size() > 0 {
		media := asObject(content.get(content.keysList[0]))
		if v, ok := c.declaredExample(media); ok {
			return v
		}
		return c.declaredValue(media.obj("schema"), 0)
	}
	return nil
}

// declaredExample lê "example" ou o primeiro de "examples" (na ordem do
// documento, seguindo $ref para components/examples) de um parâmetro ou de um
// media type.
func (c *conversion) declaredExample(o *orderedObject) (any, bool) {
	if o.has("example") {
		return o.get("example"), true
	}
	examples := o.obj("examples")
	for _, name := range examples.keys() {
		ex := c.follow(examples.get(name))
		if ex.has("value") {
			return ex.get("value"), true
		}
		if ex.has("externalValue") {
			c.externalExamples++
		}
	}
	return nil, false
}

// declaredValue devolve o exemplo, o const, o default ou o primeiro enum de
// um schema, seguindo $ref e allOf; nulo quando o documento não declara nenhum.
func (c *conversion) declaredValue(schema *orderedObject, depth int) any {
	if schema == nil || depth > maxRefHops {
		return nil
	}
	if schema.has("$ref") {
		return c.declaredValue(c.follow(schema), depth+1)
	}
	for _, key := range []string{"example", "const", "default"} {
		if schema.has(key) {
			return schema.get(key)
		}
	}
	// "examples" no schema é do 3.1: uma lista, e não um mapa.
	if l := schema.list("examples"); len(l) > 0 {
		return l[0]
	}
	if enum := schema.list("enum"); len(enum) > 0 {
		return enum[0]
	}
	for _, part := range schema.list("allOf") {
		if v := c.declaredValue(asObject(part), depth+1); v != nil {
			return v
		}
	}
	return nil
}

// operationURL monta a URL e as variáveis de caminho da requisição.
// Segmentos inteiros `{id}` (ou `{nome}.json`) viram `:id` por requisição,
// evitando colisão de nomes entre operações; `{x}` no meio de um segmento
// continua virando variável de coleção `{{x}}`.
func (c *conversion) operationURL(o *operation, params []*orderedObject) (string, []shared.KeyValue) {
	base := "{{baseUrl}}"
	// Um servidor declarado só para este caminho ou operação não cabe na
	// variável da coleção: entra literal, senão a chamada iria para outro lugar.
	for _, src := range []*orderedObject{o.op, o.item} {
		if servers := src.list("servers"); len(servers) > 0 {
			if serverURL := expandServer(asObject(servers[0])); serverURL != "" {
				base = serverURL
			}
			break
		}
	}

	pathParams := map[string]*orderedObject{}
	for _, p := range params {
		if strings.EqualFold(p.text("in"), "path") {
			pathParams[p.text("name")] = p
		}
	}

	var (
		vars     []shared.KeyValue
		missing  []string
		segments = strings.Split(o.path, "/")
		seen     = map[string]bool{}
	)
	for i, seg := range segments {
		name, rest, ok := segmentVar(seg)
		if !ok {
			segments[i] = c.replaceBraces(seg, pathParams)
			continue
		}
		segments[i] = ":" + name + c.replaceBraces(rest, pathParams)
		if seen[name] {
			continue
		}
		seen[name] = true
		p := pathParams[name]
		rawVal, cut := c.paramValueWithCut(p)
		val := c.joinListValue(p, rawVal)
		if val == "" && !cut {
			missing = append(missing, ":"+name)
		}
		vars = append(vars, shared.KeyValue{
			Key: name, Value: val, Description: p.text("description"), Enabled: true,
		})
	}
	if len(missing) > 0 {
		list := strings.Join(missing, ", ")
		if len(missing) > 1 {
			c.warn(CodePathVariableEmpty, o.where,
				"As variáveis de caminho %s não têm exemplo no documento: preencha o valor nas variáveis de caminho da requisição antes de enviar.",
				list)
		} else {
			c.warn(CodePathVariableEmpty, o.where,
				"A variável de caminho %s não tem exemplo no documento: preencha o valor nas variáveis de caminho da requisição antes de enviar.",
				list)
		}
	}
	return base + strings.Join(segments, "/"), vars
}

// segmentVar reconhece um trecho que começa com `{nome}` e termina ali
// ou num sufixo que começa por ponto (`{nome}.json`).
func segmentVar(seg string) (name, rest string, ok bool) {
	if !strings.HasPrefix(seg, "{") {
		return "", "", false
	}
	closeIdx := strings.IndexByte(seg, '}')
	if closeIdx < 0 {
		return "", "", false
	}
	name, rest = strings.TrimSpace(seg[1:closeIdx]), seg[closeIdx+1:]
	if name == "" || strings.ContainsAny(name, ".{}/:") || (rest != "" && rest[0] != '.') {
		return "", "", false
	}
	return name, rest, true
}

// replaceBraces converte os `{nome}` que sobraram num trecho em `{{nome}}`, e
// registra cada um como variável da coleção, com o valor do parâmetro quando
// ele declara um.
func (c *conversion) replaceBraces(seg string, pathParams map[string]*orderedObject) string {
	var b strings.Builder
	for {
		openIdx := strings.IndexByte(seg, '{')
		if openIdx < 0 {
			b.WriteString(seg)
			return b.String()
		}
		closeIdx := strings.IndexByte(seg[openIdx:], '}')
		if closeIdx < 0 {
			b.WriteString(seg)
			return b.String()
		}
		closeIdx += openIdx
		name := strings.TrimSpace(seg[openIdx+1 : closeIdx])
		b.WriteString(seg[:openIdx])
		b.WriteString("{{" + name + "}}")
		if name != "" && !c.usedNames[name] {
			p := pathParams[name]
			rawVal, cut := c.paramValueWithCut(p)
			if val := c.joinListValue(p, rawVal); val != "" {
				c.setVarWithDesc(name, val, p.text("description"))
			} else if cut {
				// O valor existia e o orçamento o cortou: a variável entra vazia, e
				// o aviso do documento já explica por quê.
				c.setVarWithDesc(name, "", p.text("description"))
			} else {
				c.collectionPathVars[name] = true
			}
		}
		seg = seg[closeIdx+1:]
	}
}
