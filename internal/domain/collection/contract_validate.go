package collection

import (
	"encoding/json"
	"fmt"
	"math"
	"net/mail"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
)

const maxSchemaErrors = 12

// ValidateResponseContract valida status, headers obrigatórios, Content-Type e
// corpo JSON da resposta contra o contrato OpenAPI da operação.
func ValidateResponseContract(
	c *ResponseContract,
	status int,
	headers map[string][]string,
	contentType, body string,
	bodyBase64, bodyTruncated bool,
	locale i18n.Locale,
) []script.TestResult {
	if c == nil || len(c.Responses) == 0 {
		return nil
	}
	if locale == "" {
		locale = i18n.PtBR
	}

	var results []script.TestResult
	key, expected, ok := lookupExpectedResponse(c.Responses, status)
	if !ok {
		results = append(results, script.TestResult{
			Name:   i18n.T(locale, "Contrato: status %d declarado no OpenAPI", status),
			Passed: false,
			Error:  i18n.T(locale, "status %d não está declarado (esperados: %s)", status, sortedKeys(c.Responses)),
			Phase:  script.PhaseContract,
		})
		return results
	}
	results = append(results, script.TestResult{
		Name:   i18n.T(locale, "Contrato: status %d declarado (%s)", status, key),
		Passed: true,
		Phase:  script.PhaseContract,
	})

	// Headers obrigatórios.
	if len(expected.RequiredHeaders) > 0 {
		var missing []string
		for _, reqName := range expected.RequiredHeaders {
			if !hasHeader(headers, reqName) {
				missing = append(missing, reqName)
			}
		}
		if len(missing) > 0 {
			results = append(results, script.TestResult{
				Name:   i18n.T(locale, "Contrato: headers obrigatórios"),
				Passed: false,
				Error:  i18n.T(locale, "headers ausentes: %s", strings.Join(missing, ", ")),
				Phase:  script.PhaseContract,
			})
		} else {
			results = append(results, script.TestResult{
				Name:   i18n.T(locale, "Contrato: headers obrigatórios"),
				Passed: true,
				Phase:  script.PhaseContract,
			})
		}
	}

	// Sem corpo em 204/304.
	if status == 204 || status == 304 || len(expected.ContentTypes) == 0 {
		return results
	}

	media := mediaTypeBase(contentType)
	matchedMedia, schemaRaw, ctOK := matchContentType(expected.ContentTypes, media)
	if !ctOK {
		results = append(results, script.TestResult{
			Name:   i18n.T(locale, "Contrato: Content-Type"),
			Passed: false,
			Error:  i18n.T(locale, "Content-Type %q não está declarado (esperados: %s)", media, sortedKeysRaw(expected.ContentTypes)),
			Phase:  script.PhaseContract,
		})
		return results
	}
	results = append(results, script.TestResult{
		Name:   i18n.T(locale, "Contrato: Content-Type (%s)", matchedMedia),
		Passed: true,
		Phase:  script.PhaseContract,
	})

	if len(schemaRaw) == 0 || string(schemaRaw) == "null" {
		return results
	}
	if !isJSONMediaType(media) && !isJSONMediaType(matchedMedia) {
		return results
	}
	if bodyBase64 || bodyTruncated {
		results = append(results, script.TestResult{
			Name:    i18n.T(locale, "Contrato: schema JSON"),
			Skipped: true,
			Error:   i18n.T(locale, "corpo binário ou truncado; validação de schema pulada"),
			Phase:   script.PhaseContract,
		})
		return results
	}
	if strings.TrimSpace(body) == "" {
		results = append(results, script.TestResult{
			Name:   i18n.T(locale, "Contrato: schema JSON"),
			Passed: false,
			Error:  i18n.T(locale, "corpo vazio; era esperado JSON compatível com o schema"),
			Phase:  script.PhaseContract,
		})
		return results
	}

	var value any
	if err := json.Unmarshal([]byte(body), &value); err != nil {
		results = append(results, script.TestResult{
			Name:   i18n.T(locale, "Contrato: schema JSON"),
			Passed: false,
			Error:  i18n.T(locale, "resposta não é JSON válido: %v", err),
			Phase:  script.PhaseContract,
		})
		return results
	}

	var schema map[string]any
	if err := json.Unmarshal(schemaRaw, &schema); err != nil {
		return results
	}

	var errs []string
	validateSchemaValue(value, schema, "$", &errs, 0)
	if len(errs) > 0 {
		msg := strings.Join(errs, "; ")
		results = append(results, script.TestResult{
			Name:   i18n.T(locale, "Contrato: schema JSON"),
			Passed: false,
			Error:  msg,
			Phase:  script.PhaseContract,
		})
	} else {
		results = append(results, script.TestResult{
			Name:   i18n.T(locale, "Contrato: schema JSON"),
			Passed: true,
			Phase:  script.PhaseContract,
		})
	}
	return results
}

// ValidateJSONAgainstSchema confere um corpo JSON contra um JSON Schema já
// resolvido e devolve até maxSchemaErrors divergências legíveis. Retorna nil
// quando não há schema ou quando o JSON atende às restrições.
func ValidateJSONAgainstSchema(schemaRaw json.RawMessage, body string, locale i18n.Locale) []string {
	if len(schemaRaw) == 0 || string(schemaRaw) == "null" {
		return nil
	}
	if locale == "" {
		locale = i18n.PtBR
	}
	var schema map[string]any
	if err := json.Unmarshal(schemaRaw, &schema); err != nil || len(schema) == 0 {
		return nil
	}
	var value any
	if err := json.Unmarshal([]byte(body), &value); err != nil {
		return []string{i18n.T(locale, "resposta não é JSON válido: %v", err)}
	}
	var errs []string
	validateSchemaValue(value, schema, "$", &errs, 0)
	return errs
}

func lookupExpectedResponse(responses map[string]ExpectedResponse, status int) (string, ExpectedResponse, bool) {
	exact := strconv.Itoa(status)
	if r, ok := responses[exact]; ok {
		return exact, r, true
	}
	class := fmt.Sprintf("%dXX", status/100)
	for k, r := range responses {
		if strings.EqualFold(k, class) {
			return k, r, true
		}
	}
	if r, ok := responses["default"]; ok {
		return "default", r, true
	}
	return "", ExpectedResponse{}, false
}

func hasHeader(headers map[string][]string, name string) bool {
	for k, vals := range headers {
		if strings.EqualFold(k, name) && len(vals) > 0 {
			return true
		}
	}
	return false
}

func mediaTypeBase(ct string) string {
	base, _, _ := strings.Cut(ct, ";")
	return strings.ToLower(strings.TrimSpace(base))
}

func isJSONMediaType(mt string) bool {
	return mt == "application/json" || strings.HasSuffix(mt, "+json") || mt == "text/json"
}

func matchContentType(declared map[string]json.RawMessage, actual string) (string, json.RawMessage, bool) {
	if raw, ok := declared[actual]; ok {
		return actual, raw, true
	}
	mediaType, _, _ := strings.Cut(actual, "/")
	if mediaType != "" {
		wild := mediaType + "/*"
		if raw, ok := declared[wild]; ok {
			return wild, raw, true
		}
	}
	if raw, ok := declared["*/*"]; ok {
		return "*/*", raw, true
	}
	return "", nil, false
}

func validateSchemaValue(val any, schema map[string]any, path string, errs *[]string, depth int) {
	if depth > 64 || len(*errs) >= maxSchemaErrors || len(schema) == 0 {
		return
	}
	addErr := func(format string, args ...any) {
		if len(*errs) < maxSchemaErrors {
			*errs = append(*errs, path+": "+fmt.Sprintf(format, args...))
		}
	}

	if val == nil {
		if nullable, ok := schema["nullable"].(bool); ok && nullable {
			return
		}
	}

	if constVal, ok := schema["const"]; ok {
		if !jsonEqual(val, constVal) {
			addErr("expected const %v, got %v", constVal, val)
		}
	}
	if enumRaw, ok := schema["enum"].([]any); ok && len(enumRaw) > 0 {
		if !slices.ContainsFunc(enumRaw, func(e any) bool { return jsonEqual(val, e) }) {
			addErr("value %v is not in enum", val)
		}
	}

	if allOf, ok := schema["allOf"].([]any); ok {
		for _, sub := range allOf {
			if m, ok := sub.(map[string]any); ok {
				validateSchemaValue(val, m, path, errs, depth+1)
			}
		}
	}
	if anyOf, ok := schema["anyOf"].([]any); ok && len(anyOf) > 0 {
		matched := false
		for _, sub := range anyOf {
			if m, ok := sub.(map[string]any); ok {
				var subErrs []string
				validateSchemaValue(val, m, path, &subErrs, depth+1)
				if len(subErrs) == 0 {
					matched = true
					break
				}
			}
		}
		if !matched {
			addErr("value does not match any schema in anyOf")
		}
	}
	if oneOf, ok := schema["oneOf"].([]any); ok && len(oneOf) > 0 {
		matches := 0
		for _, sub := range oneOf {
			if m, ok := sub.(map[string]any); ok {
				var subErrs []string
				validateSchemaValue(val, m, path, &subErrs, depth+1)
				if len(subErrs) == 0 {
					matches++
				}
			}
		}
		if matches != 1 {
			addErr("value matched %d schemas in oneOf (expected 1)", matches)
		}
	}
	if notRaw, ok := schema["not"].(map[string]any); ok {
		var subErrs []string
		validateSchemaValue(val, notRaw, path, &subErrs, depth+1)
		if len(subErrs) == 0 {
			addErr("value must not match 'not' schema")
		}
	}

	if rawType, ok := schema["type"]; ok {
		if !matchesType(val, rawType) {
			addErr("expected type %v, got %s", rawType, jsonTypeName(val))
			return
		}
	}

	switch v := val.(type) {
	case map[string]any:
		if reqRaw, ok := schema["required"].([]any); ok {
			for _, r := range reqRaw {
				if name, ok := r.(string); ok {
					if _, exists := v[name]; !exists {
						addErr("missing required property %q", name)
					}
				}
			}
		}
		props, _ := schema["properties"].(map[string]any)
		for k, propVal := range v {
			if propSchema, ok := props[k].(map[string]any); ok {
				validateSchemaValue(propVal, propSchema, path+"."+k, errs, depth+1)
				continue
			}
			if ap, hasAP := schema["additionalProperties"]; hasAP {
				switch apv := ap.(type) {
				case bool:
					if !apv {
						addErr("unexpected property %q", k)
					}
				case map[string]any:
					validateSchemaValue(propVal, apv, path+"."+k, errs, depth+1)
				}
			}
		}
	case []any:
		if minI, ok := asFloat(schema["minItems"]); ok && float64(len(v)) < minI {
			addErr("array has %d items, minimum is %.0f", len(v), minI)
		}
		if maxI, ok := asFloat(schema["maxItems"]); ok && float64(len(v)) > maxI {
			addErr("array has %d items, maximum is %.0f", len(v), maxI)
		}
		if uniq, ok := schema["uniqueItems"].(bool); ok && uniq {
			for i := 0; i < len(v); i++ {
				for j := i + 1; j < len(v); j++ {
					if jsonEqual(v[i], v[j]) {
						addErr("array items at [%d] and [%d] must be unique", i, j)
						break
					}
				}
			}
		}
		if itemSchema, ok := schema["items"].(map[string]any); ok {
			for i, item := range v {
				validateSchemaValue(item, itemSchema, fmt.Sprintf("%s[%d]", path, i), errs, depth+1)
				if len(*errs) >= maxSchemaErrors {
					return
				}
			}
		}
	case float64:
		if minV, ok := asFloat(schema["minimum"]); ok && v < minV {
			addErr("number %v < minimum %v", v, minV)
		}
		if maxV, ok := asFloat(schema["maximum"]); ok && v > maxV {
			addErr("number %v > maximum %v", v, maxV)
		}
		if exMin, ok := asFloat(schema["exclusiveMinimum"]); ok && v <= exMin {
			addErr("number %v <= exclusiveMinimum %v", v, exMin)
		}
		if exMax, ok := asFloat(schema["exclusiveMaximum"]); ok && v >= exMax {
			addErr("number %v >= exclusiveMaximum %v", v, exMax)
		}
		if mult, ok := asFloat(schema["multipleOf"]); ok && mult > 0 {
			q := v / mult
			if math.Abs(q-math.Round(q)) > 1e-9 {
				addErr("number %v is not a multiple of %v", v, mult)
			}
		}
	case string:
		length := utf8.RuneCountInString(v)
		if minL, ok := asFloat(schema["minLength"]); ok && float64(length) < minL {
			addErr("string length %d < minLength %.0f", length, minL)
		}
		if maxL, ok := asFloat(schema["maxLength"]); ok && float64(length) > maxL {
			addErr("string length %d > maxLength %.0f", length, maxL)
		}
		if pat, ok := schema["pattern"].(string); ok && pat != "" {
			if re, err := regexp.Compile(pat); err == nil && !re.MatchString(v) {
				addErr("string does not match pattern %q", pat)
			}
		}
		if format, ok := schema["format"].(string); ok && format != "" {
			if !matchesFormat(v, format) {
				addErr("string does not match format %q", format)
			}
		}
	}
}

func matchesType(val any, rawType any) bool {
	switch t := rawType.(type) {
	case string:
		return matchesSingleType(val, t)
	case []any:
		for _, item := range t {
			if s, ok := item.(string); ok && matchesSingleType(val, s) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

func matchesSingleType(val any, expected string) bool {
	switch expected {
	case "null":
		return val == nil
	case "boolean":
		_, ok := val.(bool)
		return ok
	case "string":
		_, ok := val.(string)
		return ok
	case "number":
		_, ok := val.(float64)
		return ok
	case "integer":
		n, ok := val.(float64)
		return ok && math.Trunc(n) == n
	case "array":
		_, ok := val.([]any)
		return ok
	case "object":
		_, ok := val.(map[string]any)
		return ok
	default:
		return true
	}
}

func jsonTypeName(val any) string {
	switch v := val.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case float64:
		if math.Trunc(v) == v {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return fmt.Sprintf("%T", val)
	}
}

var uuidRE = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func matchesFormat(v, format string) bool {
	switch format {
	case "email":
		_, err := mail.ParseAddress(v)
		return err == nil && strings.Contains(v, "@")
	case "uuid":
		return uuidRE.MatchString(v)
	case "date":
		_, err := time.Parse("2006-01-02", v)
		return err == nil
	case "date-time":
		_, err := time.Parse(time.RFC3339Nano, v)
		return err == nil
	case "uri", "url":
		u, err := url.Parse(v)
		return err == nil && u.Scheme != "" && u.Host != ""
	case "ipv4":
		ip, err := netip.ParseAddr(v)
		return err == nil && ip.Is4()
	case "ipv6":
		ip, err := netip.ParseAddr(v)
		return err == nil && ip.Is6()
	default:
		return true
	}
}

func asFloat(v any) (float64, bool) {
	n, ok := v.(float64)
	return n, ok
}

func jsonEqual(a, b any) bool {
	ba, ea := json.Marshal(a)
	bb, eb := json.Marshal(b)
	return ea == nil && eb == nil && string(ba) == string(bb)
}

func sortedKeys(m map[string]ExpectedResponse) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return strings.Join(keys, ", ")
}

func sortedKeysRaw(m map[string]json.RawMessage) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return strings.Join(keys, ", ")
}
