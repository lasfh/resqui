package openapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// responseExamples converte exemplos declarados no documento em exemplos
// salvos da requisição (na ordem: status, mídia, nome), sem inventar exemplos
// a partir do schema.
func (c *conversion) responseExamples(o *operation, method, reqURL string) []collection.Example {
	var (
		out      []collection.Example
		excess   int
		noBudget bool
	)
	add := func(name, status, desc, mediaType string, val any) {
		if len(out) >= collection.MaxExamples {
			excess++
			return
		}
		v, ok := c.charge(val)
		if !ok {
			noBudget = true
			return
		}
		code := statusCode(status)
		if name == "" {
			name = strings.TrimSpace(status + " " + desc)
		}
		ex := collection.Example{
			Name:       name,
			Status:     code,
			StatusText: http.StatusText(code),
			Headers:    []shared.KeyValue{},
			Body:       exampleText(v, isJSONMediaType(mediaType)),
			Language:   language(mediaType),
			Method:     method,
			URL:        reqURL,
		}
		if mediaType != "" {
			ex.Headers = append(ex.Headers, shared.KeyValue{Key: "Content-Type", Value: mediaType, Enabled: true})
		}
		out = append(out, ex)
	}

	responses := o.op.obj("responses")
	for _, status := range responses.keys() {
		resp := c.follow(responses.get(status))
		desc := strings.TrimSpace(resp.text("description"))

		// OpenAPI 3: content → tipo → example ou examples.
		content := resp.obj("content")
		for _, mediaType := range content.keys() {
			media := content.obj(mediaType)
			if media.has("example") {
				add("", status, desc, mediaType, media.get("example"))
			}
			examples := media.obj("examples")
			for _, name := range examples.keys() {
				ex := c.follow(examples.get(name))
				switch {
				case ex.has("value"):
					label := strings.TrimSpace(ex.text("summary"))
					if label == "" {
						label = name
					}
					add(label, status, desc, mediaType, ex.get("value"))
				case ex.has("externalValue"):
					c.externalExamples++
				}
			}
		}

		// Swagger 2.0: examples é um mapa de tipo de mídia para o valor.
		if c.swagger {
			examples := resp.obj("examples")
			for _, mediaType := range examples.keys() {
				add("", status, desc, mediaType, examples.get(mediaType))
			}
		}
	}

	if excess > 0 {
		c.warn(portable.CodeExamplesTruncated, o.where,
			"%s traz mais de %d exemplos de resposta: só os primeiros %d foram guardados.",
			o.label, collection.MaxExamples, collection.MaxExamples)
	}
	if noBudget {
		// Só acontece com o orçamento da importação esgotado: entra na conta do
		// aviso do documento, como os corpos cortados (ver warnTruncated).
		c.droppedNoBudget++
	}
	return out
}

// statusCode lê a chave de uma resposta. "2XX" vira 200, o primeiro da
// faixa. "default" descreve qualquer status não listado — na prática, o erro
// genérico —, e por isso vira 500; um exemplo precisa de um número para ser
// servido por um mock.
func statusCode(status string) int {
	if n, err := strconv.Atoi(status); err == nil && n >= 100 && n <= 599 {
		return n
	}
	if len(status) == 3 && strings.EqualFold(status[1:], "XX") && status[0] >= '1' && status[0] <= '5' {
		return int(status[0]-'0') * 100
	}
	return http.StatusInternalServerError
}

// language é a dica de realce do exemplo, nos nomes que o Postman usa.
func language(mediaType string) string {
	lower := strings.ToLower(mediaType)
	switch {
	case isJSONMediaType(lower):
		return "json"
	case strings.Contains(lower, "xml"):
		return "xml"
	case strings.Contains(lower, "html"):
		return "html"
	}
	return "text"
}
