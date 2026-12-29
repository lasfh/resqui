package postman

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Arquivos de ambiente e de globais do Postman: diferem pela marca de escopo
// (_postman_variable_scope). A leitura aceita tanto enabled: false quanto
// disabled: true para linhas desativadas.

// Marcas de escopo de _postman_variable_scope.
const (
	ScopeEnvironment = "environment"
	ScopeGlobals     = "globals"
)

// WriteOptions ajusta a escrita de um arquivo de ambiente ou de globais.
type WriteOptions struct {
	// ID é o id do ambiente no Resqui. Dele sai o id do arquivo, sempre o
	// mesmo para o mesmo ambiente. Vazio, o nome faz esse papel.
	ID string
	// ExportedAt é a data gravada em _postman_exported_at. Zero usa agora;
	// existe para os testes fixarem o arquivo.
	ExportedAt time.Time
	// ExportedUsing vai em _postman_exported_using; vazio escreve "Resqui".
	ExportedUsing string
}

// pmScopeOut é o arquivo escrito, na ordem de chaves do aplicativo.
type pmScopeOut struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Values        []pmValueOut `json:"values"`
	Scope         string       `json:"_postman_variable_scope"`
	ExportedAt    string       `json:"_postman_exported_at"`
	ExportedUsing string       `json:"_postman_exported_using"`
}

// pmValueOut é uma variável de ambiente: enabled, e não disabled.
type pmValueOut struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
}

// ReadEnvironment lê um arquivo de ambiente do Postman — também embrulhado
// em {"environment": ...}, como a API dele devolve. Um arquivo de globais é
// recusado com o motivo, para não virar um ambiente por engano.
func ReadEnvironment(raw []byte) (portable.Environment, []portable.Warning, error) {
	return ReadEnvironmentLocalized(raw, i18n.PtBR)
}

// ReadEnvironmentLocalized é ReadEnvironment com o nome dado ao ambiente sem
// nome no idioma l, o de quem importa: ele fica gravado e aparece na lista de
// ambientes.
func ReadEnvironmentLocalized(raw []byte, l i18n.Locale) (portable.Environment, []portable.Warning, error) {
	name, vars, ws, err := readScope(raw, ScopeEnvironment)
	if err != nil {
		return portable.Environment{}, nil, err
	}
	if strings.TrimSpace(name) == "" {
		name = i18n.T(l, "Ambiente importado")
	}
	return portable.Environment{Name: name, Variables: vars}, ws, nil
}

// ReadGlobals lê um arquivo de variáveis globais do Postman — também
// embrulhado em {"globals": ...}. Um arquivo de ambiente é recusado com o
// motivo.
func ReadGlobals(raw []byte) ([]shared.KeyValue, []portable.Warning, error) {
	_, vars, ws, err := readScope(raw, ScopeGlobals)
	return vars, ws, err
}

// readScope lê o que os dois arquivos têm em comum. Aceita também a lista de
// variáveis solta, que o SDK do Postman aceita.
func readScope(raw []byte, scope string) (string, []shared.KeyValue, []portable.Warning, error) {
	raw = bytes.TrimPrefix(bytes.TrimSpace(raw), utf8BOM)
	// É daqui também o teto de variáveis: values não passa de MaxElements.
	if err := checkShape(raw); err != nil {
		return "", nil, nil, i18n.Errorf("ler o arquivo de %s do Postman: %w", readableScope(scope), err)
	}
	var (
		name   string
		values json.RawMessage
	)
	if len(raw) > 0 && raw[0] == '[' {
		values = raw
	} else {
		top, err := topLevel(raw, scope)
		if err != nil {
			return "", nil, nil, i18n.Errorf("ler o arquivo de %s do Postman: %w", readableScope(scope), err)
		}
		if tag := rawText(top["_postman_variable_scope"]); tag != "" && tag != scope {
			return "", nil, nil, i18n.Errorf("este arquivo é de %s do Postman, não de %s",
				readableScope(tag), readableScope(scope))
		}
		name, values = rawText(top["name"]), top["values"]
	}
	var list []json.RawMessage
	if err := json.Unmarshal(values, &list); err != nil || list == nil {
		return "", nil, nil, i18n.Errorf("o arquivo de %s do Postman não traz a lista values", readableScope(scope))
	}
	var w warnings
	vars := make([]shared.KeyValue, 0, len(list))
	unnamed := 0
	for i, item := range list {
		var p pmParam
		if err := p.UnmarshalJSON(item); err != nil {
			w.add(CodeVariableInvalid, "", "A variável %d não pôde ser lida e foi ignorada.", i+1)
			continue
		}
		if strings.TrimSpace(p.Key) == "" {
			// Sem nome não há como referenciá-la; a linha em branco não conta.
			if p.Value != "" {
				unnamed++
			}
			continue
		}
		vars = append(vars, shared.KeyValue{
			Key: p.Key, Value: p.Value, Description: p.Description,
			Enabled: !p.Disabled, Secret: p.Type == "secret",
		})
	}
	if unnamed > 0 {
		w.addMsg(CodeRowUnnamed, "", plural(unnamed,
			i18n.New("1 variável sem nome foi ignorada."),
			i18n.Errorf("%d variáveis sem nome foram ignoradas.", unnamed)))
	}
	return name, vars, w.result(), nil
}

// readableScope dá nome ao escopo nas mensagens. Volta como erro do i18n,
// que entra na frase pelo %s e é traduzido junto com ela.
func readableScope(scope string) error {
	switch scope {
	case ScopeEnvironment:
		return i18n.New("ambiente")
	case ScopeGlobals:
		return i18n.New("variáveis globais")
	}
	return i18n.Errorf("escopo %q", scope)
}

// WriteEnvironment escreve um ambiente no formato do Postman. O valor das
// variáveis vai em texto puro, como em qualquer arquivo de ambiente do
// Postman — a marca de segredo vira type: secret, que só mascara na tela dele.
// Quem oferece a exportação deve deixar isso claro a quem exporta.
func WriteEnvironment(env portable.Environment, opts WriteOptions) ([]byte, error) {
	if strings.TrimSpace(env.Name) == "" {
		return nil, i18n.New("escrever o ambiente do Postman: o ambiente não tem nome")
	}
	base := opts.ID
	if base == "" {
		base = "nome:" + env.Name
	}
	return writeScope(stableUUID(ScopeEnvironment, base), env.Name, ScopeEnvironment, env.Variables, opts)
}

// WriteGlobals escreve as variáveis globais no formato do Postman, com o nome
// que o aplicativo dá a elas.
func WriteGlobals(vars []shared.KeyValue, opts WriteOptions) ([]byte, error) {
	base := opts.ID
	if base == "" {
		base = "globals"
	}
	return writeScope(stableUUID(ScopeGlobals, base), "Globals", ScopeGlobals, vars, opts)
}

func writeScope(id, name, scope string, vars []shared.KeyValue, opts WriteOptions) ([]byte, error) {
	when := opts.ExportedAt
	if when.IsZero() {
		when = time.Now()
	}
	using := opts.ExportedUsing
	if using == "" {
		using = "Resqui"
	}
	out := pmScopeOut{
		ID: id, Name: name, Values: make([]pmValueOut, 0, len(vars)), Scope: scope,
		ExportedAt: when.UTC().Format("2006-01-02T15:04:05.000Z"), ExportedUsing: using,
	}
	for _, v := range vars {
		if strings.TrimSpace(v.Key) == "" {
			continue
		}
		typ := "default"
		if v.Secret {
			typ = "secret"
		}
		out.Values = append(out.Values, pmValueOut{
			Key: v.Key, Value: v.Value, Type: typ, Description: v.Description, Enabled: v.Enabled,
		})
	}
	b, err := encodeIndent(out)
	if err != nil {
		return nil, i18n.Errorf("escrever o arquivo de %s do Postman: %w", readableScope(scope), err)
	}
	return b, nil
}
