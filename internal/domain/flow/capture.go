package flow

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Extract tira da resposta o valor da captura; valor ausente é erro para não
// propagar vazio silenciosamente aos passos seguintes.
func Extract(c FlowCapture, resp *execution.Response) (string, error) {
	value, err := fromResponse(c, resp)
	if err != nil {
		return "", err
	}
	if c.QueryParam == "" {
		return value, nil
	}
	return urlParam(c, value)
}

// fromResponse acha o valor bruto na parte da resposta que a captura aponta.
func fromResponse(c FlowCapture, resp *execution.Response) (string, error) {
	switch c.From {
	case CaptureStatus:
		return strconv.Itoa(resp.Status), nil

	case CaptureHeader:
		name := c.Path
		if name == "" {
			return "", i18n.Errorf("captura %q: informe o nome do header", c.Var)
		}
		value := headerValue(resp.Headers, name)
		if value == "" {
			return "", i18n.Errorf("captura %q: a resposta não trouxe o header %s", c.Var, name)
		}
		return value, nil

	case CaptureCookie:
		name := c.Path
		if name == "" {
			return "", i18n.Errorf("captura %q: informe o nome do cookie", c.Var)
		}
		for _, cookie := range resp.Cookies {
			if cookie.Name == name {
				return cookie.Value, nil
			}
		}
		return "", i18n.Errorf("captura %q: a resposta não trouxe o cookie %s", c.Var, name)

	default: // corpo
		if resp.BodyBase64 {
			return "", i18n.Errorf("captura %q: o corpo da resposta não é texto", c.Var)
		}
		if c.Path == "" {
			return resp.Body, nil
		}
		value, err := jsonValue(resp.Body, c.Path)
		if err != nil {
			return "", i18n.Errorf("captura %q: %w", c.Var, err)
		}
		return value, nil
	}
}

// urlParam trata raw como URL e devolve o parâmetro pedido (query ou
// fragmento, comum em fluxos OAuth).
func urlParam(c FlowCapture, raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", i18n.Errorf("captura %q: %s não é uma URL: %w", c.Var, summarize(raw), err)
	}
	if values, ok := u.Query()[c.QueryParam]; ok && len(values) > 0 {
		return values[0], nil
	}
	// Sem o parâmetro na query, vale procurá-lo no fragmento: é ali que alguns
	// fluxos OAuth devolvem o que interessa (`#access_token=...`), e quem olha
	// a URL na tela não distingue um do outro.
	if u.Fragment != "" {
		if values, err := url.ParseQuery(u.Fragment); err == nil {
			if v, ok := values[c.QueryParam]; ok && len(v) > 0 {
				return v[0], nil
			}
		}
	}
	return "", i18n.Errorf("captura %q: %s não traz o parâmetro %s",
		c.Var, summarize(raw), c.QueryParam)
}

// summarize encurta um valor para caber na mensagem de erro. Texto vazio volta
// como erro i18n para ser traduzido junto com a frase.
func summarize(value string) any {
	const limit = 80
	value = strings.TrimSpace(value)
	if value == "" {
		return i18n.New("o valor capturado (vazio)")
	}
	if len(value) > limit {
		value = value[:limit] + "…"
	}
	return strconv.Quote(value)
}

// jsonValue percorre o corpo por caminho simples de chaves e índices
// (ex.: `dados.itens[0].id`), sem implementar JSONPath completo.
func jsonValue(body, path string) (string, error) {
	parts, err := parseSegments(path)
	if err != nil {
		return "", err
	}

	var current any
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &current); err != nil {
		return "", i18n.Errorf("o corpo da resposta não é um JSON válido")
	}

	// O percurso guarda até onde deu certo: dizer "parei em dados.itens" ajuda
	// mais do que repetir o caminho inteiro que o usuário acabou de escrever.
	walked := ""
	for _, part := range parts {
		switch target := current.(type) {
		case map[string]any:
			if part.index >= 0 {
				return "", i18n.Errorf("%s é um objeto, e não uma lista", whereStopped(walked))
			}
			value, ok := target[part.key]
			if !ok {
				return "", i18n.Errorf("não achei %q em %s", part.key, whereStopped(walked))
			}
			current = value
		case []any:
			if part.index < 0 {
				return "", i18n.Errorf("%s é uma lista: use um índice, como [0]", whereStopped(walked))
			}
			if part.index >= len(target) {
				return "", i18n.Errorf("%s tem %d itens, e o caminho pede o de índice %d",
					whereStopped(walked), len(target), part.index)
			}
			current = target[part.index]
		default:
			return "", i18n.Errorf("%s não é objeto nem lista", whereStopped(walked))
		}
		walked = joinPath(walked, part)
	}
	return asText(current), nil
}

// whereStopped diz até onde o percurso chegou: o caminho andado ou, antes do
// primeiro passo, o próprio corpo — descrição que muda de idioma, e por isso
// vai como erro do i18n (ver summarize).
func whereStopped(walked string) any {
	if walked == "" {
		return i18n.New("o corpo da resposta")
	}
	return walked
}

func joinPath(walked string, s pathSegment) string {
	if s.index >= 0 {
		return walked + "[" + strconv.Itoa(s.index) + "]"
	}
	if walked == "" {
		return s.key
	}
	return walked + "." + s.key
}

// pathSegment é um passo do caminho: uma chave de objeto ou um índice de lista.
type pathSegment struct {
	key string
	// index é -1 quando o segmento é uma chave.
	index int
}

// parseSegments reparte o caminho. Aceita o `$` inicial do JSONPath por ser o que
// se copia de qualquer documentação, mas ele não muda nada aqui.
func parseSegments(path string) ([]pathSegment, error) {
	rest := strings.TrimSpace(path)
	rest = strings.TrimPrefix(rest, "$")
	rest = strings.TrimPrefix(rest, ".")

	var out []pathSegment
	for rest != "" {
		if rest[0] == '[' {
			end := strings.IndexByte(rest, ']')
			if end < 0 {
				return nil, i18n.Errorf("caminho inválido: falta fechar o colchete em %q", path)
			}
			inside := strings.TrimSpace(rest[1:end])
			rest = strings.TrimPrefix(rest[end+1:], ".")
			// ["chave"] é a saída para nomes com ponto, que o . não alcançaria.
			if isQuoted(inside) {
				out = append(out, pathSegment{key: inside[1 : len(inside)-1], index: -1})
				continue
			}
			index, err := strconv.Atoi(inside)
			if err != nil || index < 0 {
				return nil, i18n.Errorf("caminho inválido: %q não é um índice", inside)
			}
			out = append(out, pathSegment{index: index})
			continue
		}

		end := strings.IndexAny(rest, ".[")
		if end < 0 {
			out = append(out, pathSegment{key: rest, index: -1})
			break
		}
		key := rest[:end]
		if rest[end] == '.' {
			rest = rest[end+1:]
		} else {
			rest = rest[end:]
		}
		if key == "" {
			return nil, i18n.Errorf("caminho inválido: %q tem um trecho vazio", path)
		}
		out = append(out, pathSegment{key: key, index: -1})
	}
	if len(out) == 0 {
		return nil, i18n.Errorf("caminho inválido: %q", path)
	}
	return out, nil
}

func isQuoted(s string) bool {
	if len(s) < 2 {
		return false
	}
	return (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')
}

// asText converte o valor achado no que vai para dentro de uma {{variável}}.
// Um número volta sem notação científica e sem `.0`, porque o que se captura de
// um JSON quase sempre é um id que vai direto para uma URL.
func asText(v any) string {
	switch value := v.(type) {
	case nil:
		return ""
	case string:
		return value
	case bool:
		return strconv.FormatBool(value)
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	default:
		// Objeto ou lista voltam como JSON: é o que serve para reenviar o
		// trecho inteiro no corpo do próximo passo.
		return shared.JSONOr(value, "")
	}
}

// headerValue busca um header sem diferenciar maiúsculas de minúsculas,
// evitando dependência de net/http na camada de domínio.
func headerValue(headers map[string][]string, name string) string {
	for k, vals := range headers {
		if strings.EqualFold(k, name) && len(vals) > 0 {
			return vals[0]
		}
	}
	return ""
}
