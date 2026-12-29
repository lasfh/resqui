package openapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// A árvore genérica preserva a ordem das chaves do JSON/YAML (map do Go não
// preserva), usada para manter a ordem de caminhos, operações e propriedades.
// Números ficam como json.Number para preservar a grafia original (ex.: "1.0").

// MaxNesting é o aninhamento máximo de objetos e listas aceito num documento.
// Schema real não passa de algumas dezenas de níveis; o teto existe porque o
// arquivo vem de fora e a leitura e o gerador de exemplos são recursivos.
const MaxNesting = 512

// orderedObject é um objeto JSON (ou mapa YAML) com as chaves na ordem do arquivo.
type orderedObject struct {
	keysList []string
	values   map[string]any
}

func newObject(capacity int) *orderedObject {
	return &orderedObject{keysList: make([]string, 0, capacity), values: make(map[string]any, capacity)}
}

// set grava uma chave. A repetida fica com o último valor e a primeira posição,
// que é o que encoding/json faz com o valor e o que o leitor espera da ordem.
func (o *orderedObject) set(key string, value any) {
	if _, exists := o.values[key]; !exists {
		o.keysList = append(o.keysList, key)
	}
	o.values[key] = value
}

// get devolve o valor de uma chave; nil quando o objeto é nil ou não a tem.
func (o *orderedObject) get(key string) any {
	if o == nil {
		return nil
	}
	return o.values[key]
}

func (o *orderedObject) has(key string) bool {
	if o == nil {
		return false
	}
	_, ok := o.values[key]
	return ok
}

func (o *orderedObject) obj(key string) *orderedObject { return asObject(o.get(key)) }

func (o *orderedObject) list(key string) []any {
	l, _ := o.get(key).([]any)
	return l
}

func (o *orderedObject) text(key string) string { return textOf(o.get(key)) }

// keys devolve as chaves na ordem do arquivo; nenhuma quando o objeto é nil.
func (o *orderedObject) keys() []string {
	if o == nil {
		return nil
	}
	return o.keysList
}

func (o *orderedObject) size() int {
	if o == nil {
		return 0
	}
	return len(o.keysList)
}

// MarshalJSON escreve as chaves na ordem guardada: é o que mantém o corpo
// gerado com os campos na ordem do schema.
func (o *orderedObject) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	if err := writeJSON(&b, o); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// writeJSON escreve a árvore direto no buffer. Os contêineres são escritos
// aqui, e não por json.Marshal, porque ele confere de novo a saída de cada
// MarshalJSON aninhado: num exemplo profundo, isso relê o texto uma vez por
// nível.
func writeJSON(b *bytes.Buffer, v any) error {
	switch val := v.(type) {
	case *orderedObject:
		if val == nil {
			b.WriteString("null")
			return nil
		}
		b.WriteByte('{')
		for i, key := range val.keysList {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeJSON(b, key); err != nil {
				return err
			}
			b.WriteByte(':')
			if err := writeJSON(b, val.values[key]); err != nil {
				return err
			}
		}
		b.WriteByte('}')
		return nil
	case []any:
		b.WriteByte('[')
		for i, item := range val {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeJSON(b, item); err != nil {
				return err
			}
		}
		b.WriteByte(']')
		return nil
	}
	out, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b.Write(out)
	return nil
}

func asObject(v any) *orderedObject {
	o, _ := v.(*orderedObject)
	return o
}

// errTooDeep é devolvido quando o documento passa de MaxNesting níveis.
var errTooDeep = i18n.Errorf("o documento passa de %d níveis de aninhamento", MaxNesting)

// readDocument lê JSON ou YAML para a árvore ordenada. JSON é tentado primeiro
// porque é o caso comum e o leitor dele é mais estrito; o que não é JSON é lido
// como YAML, que é a forma em que a maioria dos documentos é escrita à mão.
func readDocument(raw []byte) (any, error) {
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	if json.Valid(raw) {
		return readJSON(raw)
	}
	return readYAML(raw)
}

// readJSON percorre os tokens do JSON montando a árvore ordenada.
func readJSON(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	v, err := readJSONValue(dec, 0)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, i18n.New("há conteúdo depois do fim do JSON")
	}
	return v, nil
}

func readJSONValue(dec *json.Decoder, depth int) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return tok, nil // string, json.Number, bool ou nil
	}
	if depth >= MaxNesting {
		return nil, errTooDeep
	}
	switch delim {
	case '{':
		o := newObject(4)
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			name, _ := key.(string)
			val, err := readJSONValue(dec, depth+1)
			if err != nil {
				return nil, err
			}
			o.set(name, val)
		}
		_, err := dec.Token() // fecha o objeto
		return o, err
	case '[':
		l := []any{}
		for dec.More() {
			val, err := readJSONValue(dec, depth+1)
			if err != nil {
				return nil, err
			}
			l = append(l, val)
		}
		_, err := dec.Token()
		return l, err
	}
	return nil, i18n.Errorf("JSON inesperado: %v", delim)
}

// yamlReader converte os nós do yaml.v3 na árvore ordenada. Converter pelo nó,
// e não por yaml.Unmarshal num map, é o que preserva a ordem das chaves e o
// texto dos escalares: `version: 1.0` continua "1.0", e `example: 2024-01-31`
// continua a data escrita, e não um instante com fuso.
type yamlReader struct {
	// remaining limita quantos nós a leitura produz. Uma âncora pode ser usada
	// muitas vezes, e âncoras dentro de âncoras multiplicam o documento (o
	// "billion laughs"): ler o nó em vez do valor tira a proteção que o yaml.v3
	// tem para isso, então ela é refeita aqui.
	remaining int
}

func readYAML(raw []byte) (any, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	// Um documento sem alias produz no máximo um nó por byte; o múltiplo deixa
	// folga para o uso legítimo de âncoras (respostas e parâmetros repetidos).
	r := &yamlReader{remaining: 4*len(raw) + 100_000}
	return r.value(&root, 0)
}

func (r *yamlReader) value(n *yaml.Node, depth int) (any, error) {
	if depth >= MaxNesting {
		return nil, errTooDeep
	}
	r.remaining--
	if r.remaining < 0 {
		return nil, i18n.New("o YAML expande âncoras demais")
	}
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil, nil
		}
		return r.value(n.Content[0], depth)
	case yaml.AliasNode:
		if n.Alias == nil {
			return nil, nil
		}
		return r.value(n.Alias, depth+1)
	case yaml.SequenceNode:
		out := make([]any, 0, len(n.Content))
		for _, child := range n.Content {
			v, err := r.value(child, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case yaml.MappingNode:
		return r.mapping(n, depth)
	case yaml.ScalarNode:
		return yamlScalar(n), nil
	}
	return nil, nil
}

// mapping converte um mapeamento, aplicando as chaves de mescla (`<<: *base`). As
// chaves escritas no próprio mapa vencem as mescladas, como manda o YAML.
func (r *yamlReader) mapping(n *yaml.Node, depth int) (*orderedObject, error) {
	o := newObject(len(n.Content) / 2)
	var merges []*orderedObject
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, val := n.Content[i], n.Content[i+1]
		if key.Kind == yaml.ScalarNode && key.Tag == "!!merge" {
			v, err := r.value(val, depth+1)
			if err != nil {
				return nil, err
			}
			switch m := v.(type) {
			case *orderedObject:
				merges = append(merges, m)
			case []any:
				for _, item := range m {
					if mo := asObject(item); mo != nil {
						merges = append(merges, mo)
					}
				}
			}
			continue
		}
		v, err := r.value(val, depth+1)
		if err != nil {
			return nil, err
		}
		o.set(keyText(key), v)
	}
	for _, m := range merges {
		for _, key := range m.keysList {
			if !o.has(key) {
				o.set(key, m.values[key])
			}
		}
	}
	return o, nil
}

// keyText devolve a chave como texto: YAML aceita número, booleano e até
// mapa como chave, e o JSON só texto. O caso real é o status de resposta sem
// aspas (`200:`), que tem de virar "200".
func keyText(n *yaml.Node) string {
	for n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
	if n.Kind == yaml.ScalarNode {
		return n.Value
	}
	return fmt.Sprintf("%v", n.Value)
}

// yamlScalar converte um escalar pelo tipo que o YAML resolveu, guardando o
// texto quando ele cabe num número JSON.
func yamlScalar(n *yaml.Node) any {
	switch n.ShortTag() {
	case "!!null":
		return nil
	case "!!bool":
		var b bool
		if n.Decode(&b) == nil {
			return b
		}
		return n.Value
	case "!!int", "!!float":
		// O que já é número em JSON vai como número, com o texto escrito. O
		// resto — 0x1F, 1_000, .inf, um CEP com zero à esquerda — fica como
		// texto: reinterpretar daria um valor que o autor não escreveu.
		if isJSONNumber(n.Value) {
			return json.Number(n.Value)
		}
		return n.Value
	}
	// !!str, !!timestamp, !!binary e marcas próprias: o texto como foi escrito.
	return n.Value
}

// isJSONNumber diz se o texto já é um número válido em JSON.
func isJSONNumber(s string) bool {
	if s == "" {
		return false
	}
	var n json.Number
	return json.Unmarshal([]byte(s), &n) == nil && n.String() == s
}

// textOf escreve um valor da árvore como texto de campo. Número sai como foi
// escrito no documento; lista vira os itens separados por vírgula, o formato
// mais comum de lista em query string e o padrão do Swagger 2.0.
func textOf(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return val
	case bool:
		return strconv.FormatBool(val)
	case json.Number:
		return val.String()
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case int:
		return strconv.Itoa(val)
	case []any:
		parts := make([]string, 0, len(val))
		for _, item := range val {
			parts = append(parts, textOf(item))
		}
		return strings.Join(parts, ",")
	default:
		b, err := json.Marshal(val)
		if err != nil {
			return ""
		}
		return string(b)
	}
}

// asBool lê um booleano tolerando o texto "true": é o erro mais comum em
// documento escrito à mão (`required: "true"`), e recusar por ele faria a
// operação inteira sumir.
func asBool(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return strings.EqualFold(strings.TrimSpace(b), "true")
	}
	return false
}

// asStrings lê uma lista de textos, aceitando também um texto solto no lugar da
// lista (`tags: Pedidos`), que é o que o autor quis dizer.
func asStrings(v any) []string {
	switch l := v.(type) {
	case string:
		if strings.TrimSpace(l) == "" {
			return nil
		}
		return []string{l}
	case []any:
		out := make([]string, 0, len(l))
		for _, item := range l {
			if t := textOf(item); t != "" {
				out = append(out, t)
			}
		}
		return out
	case json.Number, bool:
		return []string{textOf(l)}
	}
	return nil
}

// indentedJSON escreve um valor como JSON legível, para o corpo da requisição
// e dos exemplos.
func indentedJSON(v any) string {
	if v == nil {
		return ""
	}
	var compact, out bytes.Buffer
	if writeJSON(&compact, v) != nil || json.Indent(&out, compact.Bytes(), "", "  ") != nil {
		return ""
	}
	return out.String()
}
