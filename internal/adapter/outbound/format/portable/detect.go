package portable

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Kind é o que um arquivo é. Saber isso antes de converter é o que permite
// recusar com a mensagem certa o que o Resqui reconhece mas não importa como
// coleção — um ambiente do Postman, um comando cURL — em vez de criar uma
// coleção vazia com o nome que estava no arquivo.
type Kind string

// Os tipos que a detecção reconhece. Os valores são os da rota de detecção da
// API, que a interface usa para escolher por onde o arquivo entra.
const (
	KindResqui            Kind = "resqui"
	KindPostmanCollection Kind = "postman-collection"
	// KindPostmanCollectionV1 é o formato antigo do Postman, que o Resqui não
	// lê: tem nome próprio para a mensagem poder dizer como exportar de novo.
	KindPostmanCollectionV1 Kind = "postman-collection-v1"
	KindPostmanEnvironment  Kind = "postman-environment"
	KindPostmanGlobals      Kind = "postman-globals"
	KindOpenAPI             Kind = "openapi"
	KindCurl                Kind = "curl"
	KindUnknown             Kind = "unknown"
)

// IsCollection diz se o tipo entra pela importação de coleção.
func (k Kind) IsCollection() bool {
	return k == KindResqui || k == KindPostmanCollection || k == KindOpenAPI
}

// Detection é o resultado de Detect.
type Detection struct {
	Kind Kind
	// Name é o nome que o próprio arquivo declara (nome da coleção, do ambiente,
	// título da API), quando há um. Serve para a interface confirmar o que vai
	// entrar antes de entrar.
	Name string
	// Document é o conteúdo pronto para o conversor: JSON, já sem BOM,
	// convertido de YAML quando era o caso e tirado do envelope da API do
	// Postman ({"collection": {...}}). Vazio para cURL e para o que não é
	// objeto.
	Document []byte
}

// ErrNotStructured é devolvido por Detect quando o conteúdo não é JSON, não é
// YAML e não é um comando cURL: não há o que classificar.
var ErrNotStructured = i18n.New("o arquivo não é um JSON nem um YAML válido")

// utf8BOM é a marca que alguns editores no Windows põem no começo do arquivo.
// encoding/json a recusa; tirá-la evita que o arquivo caia no caminho do YAML
// por acidente e perca a ordem das chaves.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// Detect classifica o conteúdo de um arquivo. cURL sai primeiro; ambiente e
// globais do Postman vêm antes da coleção (também têm "name"); Resqui fica por
// último. Só retorna erro se não for JSON, YAML nem cURL.
func Detect(raw []byte) (Detection, error) {
	raw = bytes.TrimPrefix(raw, utf8BOM)
	if isCurl(raw) {
		return Detection{Kind: KindCurl}, nil
	}
	if !json.Valid(raw) {
		// Documentos OpenAPI costumam ser escritos em YAML; convertê-lo aqui
		// faz o resto do caminho continuar sendo um só.
		converted, err := yamlToJSON(raw)
		if err != nil {
			return Detection{}, ErrNotStructured
		}
		raw = converted
	}

	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		// Lista, texto ou número no topo: nenhum formato conhecido é assim.
		return Detection{Kind: KindUnknown}, nil
	}
	// A API do Postman devolve a coleção (e o ambiente) dentro de um envelope.
	if len(top) == 1 {
		for _, key := range []string{"collection", "environment"} {
			inner, ok := top[key]
			if !ok {
				continue
			}
			var innerObj map[string]json.RawMessage
			if json.Unmarshal(inner, &innerObj) == nil && innerObj != nil {
				top, raw = innerObj, inner
				break
			}
		}
	}

	d := Detection{Kind: classify(top), Document: raw}
	d.Name = declaredName(d.Kind, top)
	return d, nil
}

// isCurl reconhece um comando cURL colado como arquivo, com ou sem o prompt.
func isCurl(raw []byte) bool {
	start := bytes.TrimLeft(raw, " \t\r\n")
	text := strings.TrimPrefix(string(start[:min(len(start), 16)]), "$ ")
	text = strings.ToLower(text)
	for _, prefix := range []string{"curl ", "curl\t", "curl\n", "curl\r", "curl.exe "} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

// classify decide o tipo a partir das chaves de topo.
func classify(top map[string]json.RawMessage) Kind {
	switch {
	case isPostmanVariables(top):
		var scope string
		_ = json.Unmarshal(top["_postman_variable_scope"], &scope)
		if scope == "globals" {
			return KindPostmanGlobals
		}
		return KindPostmanEnvironment
	case isPostmanV1(top):
		return KindPostmanCollectionV1
	case isPostman(top):
		return KindPostmanCollection
	case isOpenAPI(top):
		return KindOpenAPI
	case isResqui(top):
		return KindResqui
	}
	return KindUnknown
}

// isPostmanVariables reconhece os arquivos de ambiente e de globais do
// Postman: uma lista "values" e a marca de escopo — ou, em arquivos antigos
// sem a marca, itens com "key".
func isPostmanVariables(top map[string]json.RawMessage) bool {
	var values []map[string]json.RawMessage
	if json.Unmarshal(top["values"], &values) != nil {
		return false
	}
	if _, ok := top["_postman_variable_scope"]; ok {
		return true
	}
	if len(values) == 0 {
		return false
	}
	_, hasKey := values[0]["key"]
	return hasKey
}

// postmanInfo é o bloco info de uma coleção do Postman, só com o que a
// detecção olha.
type postmanInfo struct {
	Schema    string `json:"schema"`
	PostmanID string `json:"_postman_id"`
	Name      string `json:"name"`
}

func parseInfo(top map[string]json.RawMessage) (postmanInfo, bool) {
	var info postmanInfo
	rawVal, ok := top["info"]
	if !ok || json.Unmarshal(rawVal, &info) != nil {
		return postmanInfo{}, false
	}
	return info, true
}

// isPostmanV1 reconhece a coleção v1 do Postman: "requests" no topo, sem
// "item". A forma real não tem "info" (id, name, order e requests no topo);
// a com "info" e "requests" também é tratada como v1, porque sem "item" não
// há árvore v2 para ler.
func isPostmanV1(top map[string]json.RawMessage) bool {
	if _, ok := top["requests"]; !ok {
		return false
	}
	if _, ok := top["item"]; ok {
		return false
	}
	if _, ok := parseInfo(top); ok {
		return true
	}
	_, hasOrder := top["order"]
	_, hasID := top["id"]
	return hasOrder || hasID
}

// isPostman reconhece uma coleção v2.0 ou v2.1 do Postman: pelo schema (o
// host antigo, getpostman.com, e o atual, postman.com), pelo _postman_id, ou
// por info.name junto de item.
func isPostman(top map[string]json.RawMessage) bool {
	info, ok := parseInfo(top)
	if !ok {
		return false
	}
	if strings.Contains(info.Schema, "getpostman.com") || strings.Contains(info.Schema, "postman.com") {
		return true
	}
	if info.PostmanID != "" {
		return true
	}
	_, hasItem := top["item"]
	return info.Name != "" && hasItem
}

// isOpenAPI reconhece um documento OpenAPI 3.x ou Swagger 2.0: a versão
// declarada (texto ou número, que é como um YAML sem aspas a entrega) e paths.
func isOpenAPI(top map[string]json.RawMessage) bool {
	version := scalar(top["swagger"]) + scalar(top["openapi"])
	_, hasPaths := top["paths"]
	return version != "" && hasPaths
}

// isResqui reconhece o formato portátil: pelo format, ou — nos arquivos de
// antes de ele ser conferido — por name e items juntos.
func isResqui(top map[string]json.RawMessage) bool {
	if rawVal, ok := top["format"]; ok {
		var format string
		return json.Unmarshal(rawVal, &format) == nil && strings.HasPrefix(format, FormatPrefix)
	}
	var name string
	var items []json.RawMessage
	return json.Unmarshal(top["name"], &name) == nil && name != "" &&
		top["items"] != nil && json.Unmarshal(top["items"], &items) == nil
}

// declaredName devolve o nome que o arquivo declara para si.
func declaredName(k Kind, top map[string]json.RawMessage) string {
	var name string
	switch k {
	case KindPostmanCollection, KindPostmanCollectionV1:
		if info, ok := parseInfo(top); ok && info.Name != "" {
			return info.Name
		}
		_ = json.Unmarshal(top["name"], &name)
	case KindOpenAPI:
		var info struct {
			Title string `json:"title"`
		}
		_ = json.Unmarshal(top["info"], &info)
		name = info.Title
	case KindResqui, KindPostmanEnvironment, KindPostmanGlobals:
		_ = json.Unmarshal(top["name"], &name)
	}
	return name
}

// scalar devolve o texto de um valor JSON que é texto ou número; o resto
// (ausente, null, objeto, lista) vira "".
func scalar(rawVal json.RawMessage) string {
	var v any
	if json.Unmarshal(rawVal, &v) != nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case float64:
		return fmt.Sprint(val)
	}
	return ""
}

// yamlToJSON reescreve um documento YAML como JSON, para que os conversores
// leiam um formato só. Chaves que não são texto — YAML as permite — viram
// texto, que é o que o JSON aceita.
func yamlToJSON(raw []byte) ([]byte, error) {
	var content any
	if err := yaml.Unmarshal(raw, &content); err != nil {
		return nil, err
	}
	converted := stringifyKeys(content)
	if _, ok := converted.(map[string]any); !ok {
		return nil, i18n.New("o YAML não descreve um documento")
	}
	return json.Marshal(converted)
}

func stringifyKeys(v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for key, item := range val {
			out[key] = stringifyKeys(item)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(val))
		for key, item := range val {
			out[fmt.Sprint(key)] = stringifyKeys(item)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = stringifyKeys(item)
		}
		return out
	case float64:
		// .inf e .nan são YAML válido (`maximum: .inf` num schema), e o JSON não
		// os escreve: sem isto o arquivo inteiro seria recusado como ilegível.
		if math.IsInf(val, 0) || math.IsNaN(val) {
			return fmt.Sprint(val)
		}
		return val
	default:
		return v
	}
}
