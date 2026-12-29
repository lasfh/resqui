package openapi

import (
	"strings"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// operationBody traduz o corpo das duas versões e devolve, junto, os headers
// que o corpo exige e o resqui não deduz sozinho.
func (c *conversion) operationBody(o *operation, params []*orderedObject) (collection.Body, []shared.KeyValue) {
	if rb := c.follow(o.op.get("requestBody")); rb != nil {
		content := rb.obj("content")
		if mediaType, media, ok := pickMedia(content); ok {
			if content.size() > 1 {
				others := make([]string, 0, content.size()-1)
				for _, t := range content.keysList {
					if t != mediaType {
						others = append(others, t)
					}
				}
				c.warn(CodeBodyContentTypes, o.where,
					"O corpo de %s aceita %d tipos de mídia: foi importado %s; %s ficou de fora.",
					o.label, content.size(), mediaType, strings.Join(others, ", "))
			}
			return c.bodyFromMedia(o, mediaType, media)
		}
	}

	// Swagger 2.0: o corpo vem como parâmetro, em "body" ou em "formData".
	var formData []*orderedObject
	for _, p := range params {
		switch strings.ToLower(p.text("in")) {
		case "body":
			mediaType := preferred(c.docStringList(o.op, "consumes"))
			if mediaType == "" {
				mediaType = "application/json"
			}
			media := newObject(2)
			media.set("schema", p.get("schema"))
			if p.has("example") {
				media.set("example", p.get("example"))
			}
			return c.bodyFromMedia(o, mediaType, media)
		case "formdata":
			formData = append(formData, p)
		}
	}
	if len(formData) > 0 {
		return c.formDataBody(o, formData), nil
	}
	return collection.Body{Mode: collection.BodyNone}, nil
}

// docStringList lê consumes ou produces da operação e, no Swagger 2.0, do
// documento, que vale para todas as operações que não declaram a sua.
func (c *conversion) docStringList(op *orderedObject, field string) []string {
	if l := asStrings(op.get(field)); len(l) > 0 {
		return l
	}
	if c.swagger {
		return asStrings(c.root.get(field))
	}
	return nil
}

// pickMedia escolhe qual dos tipos aceitos vira o corpo. A requisição do
// Resqui tem um corpo só, e a preferência segue o que é mais provável de se
// querer disparar à mão: JSON, formulário, multipart, XML, texto; entre dois
// do mesmo grupo, o que o documento escreveu primeiro.
func pickMedia(content *orderedObject) (string, *orderedObject, bool) {
	if content.size() == 0 {
		return "", nil, false
	}
	preferences := []func(string) bool{
		isJSONMediaType,
		func(t string) bool { return strings.Contains(t, "x-www-form-urlencoded") },
		func(t string) bool { return strings.Contains(t, "multipart/") },
		func(t string) bool { return strings.Contains(t, "xml") },
		func(t string) bool { return strings.HasPrefix(t, "text/") },
	}
	for _, matches := range preferences {
		for _, mediaType := range content.keysList {
			if matches(strings.ToLower(mediaType)) {
				return mediaType, content.obj(mediaType), true
			}
		}
	}
	first := content.keysList[0]
	return first, content.obj(first), true
}

// bodyFromMedia monta o corpo de um tipo de mídia, com o exemplo do documento
// ou um gerado a partir do schema.
func (c *conversion) bodyFromMedia(o *operation, mediaType string, media *orderedObject) (collection.Body, []shared.KeyValue) {
	lower := strings.ToLower(mediaType)
	header := []shared.KeyValue{{Key: "Content-Type", Value: mediaType, Enabled: true}}
	switch {
	case isJSONMediaType(lower):
		body := collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: c.mediaExample(o, media)}
		// `application/json` o resqui já manda sozinho pelo modo do corpo; um
		// tipo específico da API (`application/vnd.api+json`) precisa ir escrito.
		if lower != "application/json" {
			return body, header
		}
		return body, nil

	case strings.Contains(lower, "x-www-form-urlencoded"):
		return collection.Body{Mode: collection.BodyForm, Fields: c.schemaFields(o, media.obj("schema"), false)}, nil

	case strings.Contains(lower, "multipart/"):
		return collection.Body{Mode: collection.BodyMultipart, Fields: c.schemaFields(o, media.obj("schema"), true)}, nil

	case strings.Contains(lower, "xml"):
		return collection.Body{Mode: collection.BodyRaw, RawType: "xml", Raw: c.declaredText(media)}, nil

	case strings.HasPrefix(lower, "text/"):
		body := collection.Body{Mode: collection.BodyRaw, RawType: "text", Raw: c.declaredText(media)}
		if lower != "text/plain" {
			return body, header
		}
		return body, nil

	case strings.Contains(lower, "octet-stream") || strings.Contains(lower, "application/pdf") ||
		strings.Contains(lower, "application/zip") || strings.HasPrefix(lower, "image/"):
		// O arquivo em si não está no documento: fica esperando a escolha.
		c.files++
		return collection.Body{Mode: collection.BodyBinary}, header

	default:
		return collection.Body{Mode: collection.BodyRaw, RawType: "text", Raw: c.declaredText(media)}, header
	}
}

// mediaExample devolve o corpo JSON pronto: o exemplo do documento quando
// existe, senão um gerado a partir do schema.
func (c *conversion) mediaExample(o *operation, media *orderedObject) string {
	if v, ok := c.declaredExample(media); ok {
		if v, ok := c.charge(v); ok {
			return exampleText(v, true)
		}
		c.warnTruncated(o)
		return ""
	}
	schema := media.obj("schema")
	if schema == nil {
		return ""
	}
	g := c.newExampleGen()
	v := g.example(schema, 0)
	if g.truncated {
		c.warnTruncated(o)
	}
	return indentedJSON(v)
}

// declaredText é o corpo de um tipo textual (XML, CSV): só o exemplo que o
// documento escreveu, porque gerar XML de um schema pede regras (atributos,
// nomes de elemento) que o schema quase nunca traz.
func (c *conversion) declaredText(media *orderedObject) string {
	v, ok := c.declaredExample(media)
	if !ok {
		return ""
	}
	if v, ok := c.charge(v); ok {
		return exampleText(v, false)
	}
	return ""
}

// warnTruncated avisa, no item, que o corpo dele foi cortado. Depois que o
// orçamento da importação inteira acabou, todo corpo seguinte sai cortado, e um
// aviso por item viraria uma enxurrada — cem mil operações, cem mil frases na
// resposta —: a partir daí o item só é contado, e o aviso do documento diz
// quantos foram.
func (c *conversion) warnTruncated(o *operation) {
	if c.exhausted {
		c.droppedNoBudget++
		return
	}
	c.warn(CodeBodyExampleTruncated, o.where,
		"O corpo de exemplo de %s passou do limite de tamanho da importação e foi cortado: as partes que não couberam ficaram vazias.",
		o.label)
}

// formDataBody monta o corpo dos parâmetros `in: formData` do Swagger 2.0.
func (c *conversion) formDataBody(o *operation, params []*orderedObject) collection.Body {
	fields := make([]collection.BodyField, 0, len(params))
	hasFile := false
	for _, p := range params {
		field := collection.BodyField{
			Key: p.text("name"), Value: c.joinListValue(p, c.paramValue(p)),
			Description: p.text("description"), Enabled: true,
		}
		if strings.EqualFold(p.text("type"), "file") {
			field.Type, field.Value = collection.FieldFile, ""
			hasFile = true
			c.files++
		}
		fields = append(fields, field)
	}

	mode := collection.BodyForm
	consumes := strings.ToLower(preferred(c.docStringList(o.op, "consumes")))
	if hasFile || strings.Contains(consumes, "multipart/") {
		mode = collection.BodyMultipart
	}
	return collection.Body{Mode: mode, Fields: fields}
}

// schemaFields traduz as propriedades de um schema em campos de formulário,
// na ordem em que o schema as declara.
func (c *conversion) schemaFields(o *operation, schema *orderedObject, multipart bool) []collection.BodyField {
	schema = c.follow(schema)
	props := schema.obj("properties")
	g := c.newExampleGen()
	fields := make([]collection.BodyField, 0, props.size())
	for _, name := range props.keys() {
		prop := asObject(props.get(name))
		resolved := c.follow(prop)
		if prop == nil || asBool(resolved.get("readOnly")) {
			continue
		}
		// Objeto vai como JSON compacto, que é como uma API espera um campo
		// estruturado num formulário.
		field := collection.BodyField{
			Key:         name,
			Value:       textOf(g.example(prop, 0)),
			Description: resolved.text("description"),
			Enabled:     true,
		}
		format := resolved.text("format")
		if multipart && (format == "binary" || format == "byte" || schemaType(resolved) == "file") {
			field.Type, field.Value = collection.FieldFile, ""
			c.files++
		}
		fields = append(fields, field)
	}
	if g.truncated {
		c.warnTruncated(o)
	}
	return fields
}

// operationAccept devolve o tipo que a resposta traz, para o header Accept.
func (c *conversion) operationAccept(op *orderedObject) string {
	if produces := c.docStringList(op, "produces"); len(produces) > 0 {
		return preferred(produces)
	}
	var types []string
	responses := op.obj("responses")
	for _, status := range responses.keys() {
		if !strings.HasPrefix(status, "2") {
			continue
		}
		types = append(types, c.follow(responses.get(status)).obj("content").keys()...)
	}
	return preferred(types)
}

// preferred escolhe JSON quando ele está entre as opções: é o que a maioria
// das APIs devolve, e o que o resqui formata melhor na resposta.
func preferred(types []string) string {
	for _, mediaType := range types {
		if isJSONMediaType(mediaType) {
			return mediaType
		}
	}
	if len(types) == 0 {
		return ""
	}
	return types[0]
}
