package openapi

import (
	"net/url"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// servers devolve a URL base, as variáveis do servidor principal e um
// ambiente por servidor quando há mais de um. `{variáveis}` viram `{{nome}}`
// com default como valor e enum na descrição.
func (c *conversion) servers() (string, []shared.KeyValue, []portable.Environment) {
	list := c.root.list("servers")
	if len(list) > 0 {
		base, vars := c.serverTemplate(asObject(list[0]))
		if len(list) == 1 {
			return base, vars, nil
		}
		environments := make([]portable.Environment, 0, len(list))
		for i, raw := range list {
			s := asObject(raw)
			serverURL, envVars := c.serverTemplate(s)
			name := strings.TrimSpace(s.text("description"))
			if name == "" {
				name = expandServer(s)
			}
			if name == "" {
				name = c.defaultText("servidor %d", i+1)
			}
			environments = append(environments, portable.Environment{
				Name: name,
				Variables: append([]shared.KeyValue{{Key: "baseUrl", Value: serverURL, Enabled: true}},
					envVars...),
			})
		}
		return base, vars, environments
	}
	if !c.swagger {
		return "", nil, nil
	}

	// Swagger 2.0: o endereço é montado de host, schemes e basePath.
	basePath := strings.TrimSuffix(c.root.text("basePath"), "/")
	host := strings.TrimSpace(c.root.text("host"))
	if host == "" {
		return basePath, nil, nil
	}
	schemes := asStrings(c.root.get("schemes"))
	scheme := "https"
	if len(schemes) > 0 {
		scheme = schemes[0]
		for _, s := range schemes {
			if s == "https" {
				scheme = s
				break
			}
		}
	}
	return scheme + "://" + host + basePath, nil, nil
}

// serverTemplate devolve a URL de um servidor com as variáveis dele como
// `{{nome}}`, e as variáveis com o valor padrão.
func (c *conversion) serverTemplate(s *orderedObject) (string, []shared.KeyValue) {
	rawURL := s.text("url")
	declared := s.obj("variables")
	var vars []shared.KeyValue
	for _, name := range declared.keys() {
		placeholder := "{" + name + "}"
		if !strings.Contains(rawURL, placeholder) {
			continue
		}
		v := declared.obj(name)
		if name == "baseUrl" {
			// A URL inteira já mora em {{baseUrl}}: uma variável do servidor com
			// esse nome faria a variável conter a si mesma. Entra o valor.
			rawURL = strings.ReplaceAll(rawURL, placeholder, serverVarValue(v))
			continue
		}
		desc := strings.TrimSpace(v.text("description"))
		if enum := asStrings(v.get("enum")); len(enum) > 1 {
			// Uma frase inteira para cada caso: a descrição vira texto na tela,
			// no idioma de quem importa.
			options := strings.Join(enum, ", ")
			if desc == "" {
				desc = c.defaultText("valores possíveis: %s", options)
			} else {
				desc = c.defaultText("%s (valores possíveis: %s)", desc, options)
			}
		}
		rawURL = strings.ReplaceAll(rawURL, placeholder, "{{"+name+"}}")
		vars = append(vars, shared.KeyValue{
			Key: name, Value: serverVarValue(v), Description: desc, Enabled: true,
		})
	}
	return strings.TrimSuffix(rawURL, "/"), vars
}

// expandServer troca as `{variáveis}` da URL do servidor pelos defaults
// que o próprio documento declara. É o que vale para um servidor de uma
// operação só, que não tem onde guardar variáveis.
func expandServer(s *orderedObject) string {
	rawURL := s.text("url")
	declared := s.obj("variables")
	for _, name := range declared.keys() {
		rawURL = strings.ReplaceAll(rawURL, "{"+name+"}", serverVarValue(declared.obj(name)))
	}
	return strings.TrimSuffix(rawURL, "/")
}

func serverVarValue(v *orderedObject) string {
	if val := v.text("default"); val != "" {
		return val
	}
	if enum := asStrings(v.get("enum")); len(enum) > 0 {
		return enum[0]
	}
	return ""
}

// isAbsoluteURL verifica se a URL tem esquema e host para evitar URLs inválidas
// como `http:///api/v1/casos` no envio.
func isAbsoluteURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme != "" && u.Host != ""
}
