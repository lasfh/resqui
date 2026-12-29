package postman

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Uma requisição só, no formato que os scripts enxergam: pm.request.toJSON()
// é um item de coleção do Postman (v2.1) sem nome, scripts nem exemplos. O
// motor de scripts recebe a requisição assim antes do pré-script e, se o
// script a alterou, a devolve assim para virar o que será enviado.

// FileSrcPrefix marca, no src de um campo ou corpo de arquivo, o id de um
// arquivo enviado ao Resqui. No Postman o src é um caminho na máquina de quem
// salvou; aqui o arquivo mora no banco, e o script precisa carregar a
// referência de ida e volta sem que ela se confunda com um caminho.
const FileSrcPrefix = "resqui-file:"

// pmScriptRequestOut é a forma de pm.request.toJSON().
type pmScriptRequestOut struct {
	Method      string         `json:"method"`
	URL         pmScriptURLOut `json:"url"`
	Header      []pmKVOut      `json:"header"`
	Body        *pmBodyOut     `json:"body,omitempty"`
	Auth        *pmAuthOut     `json:"auth,omitempty"`
	Description string         `json:"description,omitempty"`
}

// pmScriptURLOut é a URL como o script a recebe: o texto, com os parâmetros
// ligados, mais a lista completa da query (desligados inclusive) e as
// variáveis de caminho.
type pmScriptURLOut struct {
	Raw      string       `json:"raw"`
	Query    []pmQueryOut `json:"query,omitempty"`
	Variable []pmKVOut    `json:"variable,omitempty"`
}

// RequestToJSON serializa a requisição como pm.request.toJSON(), mesclando
// headers herdados e cookies como header Cookie. Quem chama deve aplicar a
// herança uma vez só (RequestFromJSON já devolve os headers mesclados).
func RequestToJSON(r collection.Request, inherited ...[]shared.KeyValue) ([]byte, error) {
	r.Normalize()
	e := &exporter{opts: ExportOptions{FileName: func(id string) string { return FileSrcPrefix + id }}}
	var inheritedHeaders []shared.KeyValue
	for _, level := range inherited {
		inheritedHeaders = mergeHeaders(inheritedHeaders, enabledOnly(level))
	}
	headers := e.materialize(inheritedHeaders, r.Headers)
	headers = e.cookieHeader(headers, r.Cookies, "")
	u := urlOut(r.URL, r.Query, r.PathVariables)
	out := pmScriptRequestOut{
		Method:      methodOut(r.Method),
		URL:         pmScriptURLOut{Raw: u.Raw, Query: u.Query, Variable: u.Variable},
		Header:      kvOut(headers),
		Body:        e.bodyOut(r.Body),
		Auth:        authToPostman(r.Auth, false),
		Description: r.Description,
	}
	b, err := marshalNoEscape(out)
	if err != nil {
		return nil, i18n.Errorf("escrever a requisição para o script: %w", err)
	}
	return b, nil
}

// RequestFromJSON lê uma requisição no formato pm.request.toJSON() (ou item
// request de coleção, ou URL em texto). A saída de script é dado não confiável:
// um src com FileSrcPrefix vira FileID, e quem chama deve aceitar apenas ids
// já pertencentes à requisição original.
func RequestFromJSON(raw []byte) (collection.Request, []portable.Warning, error) {
	raw = bytes.TrimSpace(raw)
	if err := checkShape(raw); err != nil {
		return collection.Request{}, nil, i18n.Errorf("ler a requisição: %w", err)
	}
	var req pmRequest
	if err := req.UnmarshalJSON(raw); err != nil {
		return collection.Request{}, nil, i18n.Errorf("ler a requisição: %w", err)
	}
	c := &converter{resquiFiles: true, w: warnings{root: i18n.New("Na requisição")}}
	r := c.requestFields(req, "")
	r.Normalize()
	return r, c.w.result(), nil
}

// fileIDFromSrc lê o id de arquivo de um src escrito por RequestToJSON.
func fileIDFromSrc(src json.RawMessage) string {
	id, ok := strings.CutPrefix(rawText(src), FileSrcPrefix)
	if !ok {
		return ""
	}
	return id
}
