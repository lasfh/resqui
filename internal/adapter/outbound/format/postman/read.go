package postman

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
)

// Tipos de leitura. Cada campo que o Postman (ou quem escreve no formato dele)
// grava de mais de uma forma tem aqui um tipo com UnmarshalJSON próprio, que
// aceita todas e não devolve erro por forma inesperada: devolve o que der para
// aproveitar. O que sobra como erro de decodificação é só o que não tem
// leitura possível — uma requisição que é um número —, e quem chama trata isso
// pulando o item, nunca o arquivo.

// pmText é texto livre: string, objeto {content, type} (descrições), número,
// booleano, null ou qualquer outro valor JSON.
type pmText string

// UnmarshalJSON lê as formas de texto. Objeto sem "content" e lista viram o
// JSON compacto deles, e não texto vazio: um valor de variável que é objeto
// continua inteiro, e quem lê o texto ainda pode interpretá-lo.
func (t *pmText) UnmarshalJSON(b []byte) error {
	*t = pmText(rawText(b))
	return nil
}

// rawText converte um valor JSON qualquer em texto: string como está, null
// vazio, objeto de descrição pelo content, e o resto pelo JSON compacto.
func rawText(b []byte) string {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return ""
	}
	switch b[0] {
	case '"':
		var s string
		if json.Unmarshal(b, &s) == nil {
			return s
		}
	case '{':
		var obj map[string]json.RawMessage
		if json.Unmarshal(b, &obj) == nil {
			if content, ok := obj["content"]; ok {
				var s string
				if json.Unmarshal(content, &s) == nil {
					return s
				}
			}
		}
	}
	return compactJSON(b)
}

// compactJSON devolve o valor sem espaços, ou como veio se não for JSON.
func compactJSON(b []byte) string {
	var out bytes.Buffer
	if json.Compact(&out, b) != nil {
		return string(b)
	}
	return out.String()
}

// pmBool é verdadeiro só para o true do JSON. Qualquer outra coisa — a string
// "true" inclusive — é falso: é o que o Postman faz com disabled.
type pmBool bool

// UnmarshalJSON nunca falha.
func (v *pmBool) UnmarshalJSON(b []byte) error {
	*v = pmBool(string(bytes.TrimSpace(b)) == "true")
	return nil
}

// pmInt é um inteiro que pode vir como número ou como texto ("201").
type pmInt int

// UnmarshalJSON nunca falha; o que não é inteiro vira zero.
func (v *pmInt) UnmarshalJSON(b []byte) error {
	text := strings.TrimSpace(rawText(b))
	if f, err := strconv.ParseFloat(text, 64); err == nil && f >= -1<<31 && f <= 1<<31-1 {
		*v = pmInt(int(f))
		return nil
	}
	*v = 0
	return nil
}

// pmLines é o código de um script: lista de linhas ou um texto só. As linhas
// são unidas por "\n" e perdem o "\r" do fim, que os arquivos salvos no
// Windows trazem.
type pmLines string

// UnmarshalJSON aceita lista (elementos que não são texto viram texto) e
// texto.
func (l *pmLines) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	var lines []string
	if len(b) > 0 && b[0] == '[' {
		var parts []json.RawMessage
		if err := json.Unmarshal(b, &parts); err != nil {
			return nil
		}
		for _, p := range parts {
			lines = append(lines, rawText(p))
		}
	} else {
		lines = []string{rawText(b)}
	}
	*l = pmLines(joinLines(lines))
	return nil
}

// joinLines une as linhas tirando os \r de fim de linha — também os que
// vêm no meio de um texto único, partido aqui em \r?\n como faz o Postman.
func joinLines(lines []string) string {
	text := strings.Join(lines, "\n")
	if !strings.Contains(text, "\r") {
		return text
	}
	parts := strings.Split(text, "\n")
	for i, p := range parts {
		parts[i] = strings.TrimSuffix(p, "\r")
	}
	return strings.Join(parts, "\n")
}

// pmParam é uma linha de lista: header, query, variável, campo de formulário.
// O Postman e quem escreve no formato dele usam chaves diferentes para a mesma
// coisa (id no lugar de key, enabled no lugar de disabled), e todas valem.
type pmParam struct {
	Key         string
	Value       string
	ValueRaw    json.RawMessage
	Description string
	// Disabled junta as duas marcas: disabled: true (coleção) e
	// enabled: false (ambiente).
	Disabled    bool
	Type        string
	ContentType string
	// Src é o arquivo de um campo de formulário: texto, lista ou null.
	Src json.RawMessage
}

// UnmarshalJSON lê um objeto de linha. Só falha se não for objeto.
func (p *pmParam) UnmarshalJSON(b []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil {
		return err
	}
	*p = pmParam{
		Key:         rawText(fields["key"]),
		Value:       rawText(fields["value"]),
		ValueRaw:    fields["value"],
		Description: rawText(fields["description"]),
		Type:        rawText(fields["type"]),
		ContentType: rawText(fields["contentType"]),
		Src:         fields["src"],
	}
	if p.Key == "" {
		// Exports antigos nomeiam a linha por id; o SDK do Postman copia id
		// para key. O name repetido de headers antigos também serve.
		p.Key = rawText(fields["id"])
		if p.Key == "" {
			p.Key = rawText(fields["name"])
		}
	}
	// Só os literais contam: "disabled": "true" em texto não desliga nada, como
	// no Postman.
	disabled := string(bytes.TrimSpace(fields["disabled"])) == "true"
	enabled := string(bytes.TrimSpace(fields["enabled"])) != "false"
	p.Disabled = disabled || !enabled
	return nil
}

// pmParams é uma lista de linhas, que também pode vir como texto no formato
// de query string ("a=1&b=2") — o SDK aceita assim em urlencoded. Elementos
// que não são objeto são descartados: não há o que aproveitar de um número
// solto numa lista de headers.
type pmParams []pmParam

// UnmarshalJSON nunca falha.
func (l *pmParams) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	*l = nil
	switch {
	case len(b) == 0 || string(b) == "null":
	case b[0] == '"':
		for _, pair := range parseQuery(rawText(b)) {
			*l = append(*l, pmParam{Key: pair.key, Value: pair.value})
		}
	case b[0] == '[':
		var parts []json.RawMessage
		if json.Unmarshal(b, &parts) != nil {
			return nil
		}
		for _, part := range parts {
			var p pmParam
			if p.UnmarshalJSON(part) == nil {
				*l = append(*l, p)
			}
		}
	}
	return nil
}

// pmHeaders é a lista de headers, que o schema também admite como um texto
// de headers crus, uma linha por header; e cujos elementos, em exemplos de
// resposta, podem ser eles mesmos linhas de texto.
type pmHeaders []pmParam

// UnmarshalJSON nunca falha.
func (h *pmHeaders) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	*h = nil
	switch {
	case len(b) == 0 || string(b) == "null":
	case b[0] == '"':
		*h = parseHeaderBlock(rawText(b))
	case b[0] == '[':
		var parts []json.RawMessage
		if json.Unmarshal(b, &parts) != nil {
			return nil
		}
		for _, part := range parts {
			part = bytes.TrimSpace(part)
			if len(part) > 0 && part[0] == '"' {
				*h = append(*h, parseHeaderBlock(rawText(part))...)
				continue
			}
			var p pmParam
			if p.UnmarshalJSON(part) == nil {
				*h = append(*h, p)
			}
		}
	}
	return nil
}

// parseHeaderBlock lê headers crus como o SDK do Postman: desfaz as dobras
// (quebra seguida de espaço ou tab), e cada linha é "nome: valor", com o nome
// sendo o trecho sem espaços antes do primeiro ":". Linha sem ":" é
// descartada.
func parseHeaderBlock(text string) []pmParam {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\n ", " ")
	text = strings.ReplaceAll(text, "\n\t", " ")
	var out []pmParam
	for line := range strings.SplitSeq(text, "\n") {
		name, value, ok := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if !ok || name == "" || strings.ContainsAny(name, " \t") {
			continue
		}
		out = append(out, pmParam{Key: name, Value: strings.TrimSpace(value)})
	}
	return out
}

// pmSegments é o host ou o path de uma URL decomposta: lista ou texto único;
// os elementos podem ser texto ou objetos {type, value}.
type pmSegments []string

// UnmarshalJSON nunca falha.
func (s *pmSegments) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	*s = nil
	switch {
	case len(b) == 0 || string(b) == "null":
	case b[0] == '[':
		var parts []json.RawMessage
		if json.Unmarshal(b, &parts) != nil {
			return nil
		}
		out := make([]string, 0, len(parts))
		for _, part := range parts {
			part = bytes.TrimSpace(part)
			if len(part) > 0 && part[0] == '{' {
				var obj map[string]json.RawMessage
				if json.Unmarshal(part, &obj) == nil {
					out = append(out, rawText(obj["value"]))
				}
				continue
			}
			out = append(out, rawText(part))
		}
		*s = out
	default:
		*s = []string{rawText(b)}
	}
	return nil
}

// pmURL é a URL: texto, ou objeto decomposto.
type pmURL struct {
	// Object diz se veio como objeto. Texto puro é o que o usuário digitou;
	// objeto pode ter componentes, e então são eles que valem.
	Object   bool
	Raw      string
	Protocol string
	User     string
	Password string
	HasAuth  bool
	Host     pmSegments
	Port     string
	Path     pmSegments
	HasPath  bool
	Query    pmParams
	Hash     string
	Variable pmParams
}

// UnmarshalJSON aceita texto e objeto; outra coisa vira URL vazia.
func (u *pmURL) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	*u = pmURL{}
	if len(b) == 0 || b[0] != '{' {
		u.Raw = rawText(b)
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &fields) != nil {
		return nil
	}
	u.Object = true
	u.Raw = rawText(fields["raw"])
	u.Protocol = rawText(fields["protocol"])
	u.Port = rawText(fields["port"])
	u.Hash = rawText(fields["hash"])
	_ = u.Host.UnmarshalJSON(fields["host"])
	if raw, ok := fields["path"]; ok && string(bytes.TrimSpace(raw)) != "null" {
		u.HasPath = true
		_ = u.Path.UnmarshalJSON(raw)
	}
	_ = u.Query.UnmarshalJSON(fields["query"])
	_ = u.Variable.UnmarshalJSON(fields["variable"])
	if raw, ok := fields["auth"]; ok {
		var auth map[string]json.RawMessage
		if json.Unmarshal(raw, &auth) == nil {
			u.User, u.Password = rawText(auth["user"]), rawText(auth["password"])
			u.HasAuth = u.User != "" || u.Password != ""
		}
	}
	return nil
}

// hasComponents diz se o objeto traz a URL decomposta. É o que decide, como no
// Postman, que os componentes valem e o raw não.
func (u pmURL) hasComponents() bool {
	return u.Object && (len(u.Host) > 0 || u.HasPath || u.Protocol != "")
}

// pmAttr é um atributo de autenticação, com o valor JSON cru: booleano,
// número e listas (os tokenRequestParams do OAuth 2.0) não podem virar texto
// antes de se saber o que fazer com eles.
type pmAttr struct {
	Key   string
	Value json.RawMessage
}

// pmAuth é o bloco de autenticação: o tipo e os atributos do bloco de mesmo
// nome, que vem como lista {key, value, type} (v2.1) ou como objeto (v2.0).
type pmAuth struct {
	Type  string
	Attrs []pmAttr
}

// UnmarshalJSON lê as duas formas. Falha só se não for objeto.
func (a *pmAuth) UnmarshalJSON(b []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil {
		return err
	}
	*a = pmAuth{Type: strings.TrimSpace(rawText(fields["type"]))}
	block := bytes.TrimSpace(fields[a.Type])
	if len(block) == 0 {
		// O tipo é lido sem caixa ("Bearer" é bearer); o bloco também.
		block = bytes.TrimSpace(fields[strings.ToLower(a.Type)])
	}
	switch {
	case len(block) == 0:
	case block[0] == '[':
		var list []json.RawMessage
		if json.Unmarshal(block, &list) != nil {
			return nil
		}
		for _, item := range list {
			var attr map[string]json.RawMessage
			if json.Unmarshal(item, &attr) != nil {
				continue
			}
			a.Attrs = append(a.Attrs, pmAttr{Key: rawText(attr["key"]), Value: attr["value"]})
		}
	case block[0] == '{':
		var obj map[string]json.RawMessage
		if json.Unmarshal(block, &obj) != nil {
			return nil
		}
		for key, val := range obj {
			a.Attrs = append(a.Attrs, pmAttr{Key: key, Value: val})
		}
	}
	return nil
}

// readAuth lê um bloco de auth que pode faltar ou ser null; os dois são
// "herdar". Bloco ilegível também, e quem chama avisa.
func readAuth(raw json.RawMessage) (*pmAuth, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, true
	}
	var a pmAuth
	if a.UnmarshalJSON(raw) != nil {
		return nil, false
	}
	return &a, true
}

// pmScript é o script de um evento: objeto, ou só o código (texto ou lista de
// linhas), que o SDK aceita e transforma em {exec: ...}.
type pmScript struct {
	Exec     pmLines
	HasSrc   bool
	Packages int
}

// UnmarshalJSON aceita as três formas; outra coisa vira script vazio.
func (s *pmScript) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	*s = pmScript{}
	if len(b) == 0 {
		return nil
	}
	if b[0] != '{' {
		return s.Exec.UnmarshalJSON(b)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &fields) != nil {
		return nil
	}
	if raw, ok := fields["exec"]; ok {
		_ = s.Exec.UnmarshalJSON(raw)
	}
	if src := rawText(fields["src"]); src != "" {
		s.HasSrc = true
	}
	var packages map[string]json.RawMessage
	if json.Unmarshal(fields["packages"], &packages) == nil {
		s.Packages = len(packages)
	}
	return nil
}

// pmEvent é um evento: o momento (listen) e o script.
type pmEvent struct {
	Listen   pmText   `json:"listen"`
	Disabled pmBool   `json:"disabled"`
	Script   pmScript `json:"script"`
}

// pmEvents é a lista de eventos de um nível.
type pmEvents []pmEvent

// readEvents lê a lista de eventos. Devolve também quantos não puderam ser
// lidos — um elemento que não é objeto, ou o bloco inteiro quando event não é
// lista —, para quem chama avisar: ali podia haver um script.
func readEvents(raw json.RawMessage) (pmEvents, int) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, 0
	}
	var parts []json.RawMessage
	if json.Unmarshal(raw, &parts) != nil {
		return nil, 1
	}
	var (
		out        pmEvents
		unreadable int
	)
	for _, part := range parts {
		var e pmEvent
		if json.Unmarshal(part, &e) != nil {
			unreadable++
			continue
		}
		out = append(out, e)
	}
	return out, unreadable
}

// pmGraphQL é o corpo GraphQL. variables é um texto com JSON dentro, mas há
// quem grave um objeto; os dois valem, e o objeto vira texto.
type pmGraphQL struct {
	Query         pmText          `json:"query"`
	Variables     json.RawMessage `json:"variables"`
	OperationName pmText          `json:"operationName"`
}

// pmBody é o corpo da requisição.
type pmBody struct {
	Mode       pmText          `json:"mode"`
	Raw        pmText          `json:"raw"`
	URLEncoded pmParams        `json:"urlencoded"`
	FormData   pmParams        `json:"formdata"`
	File       json.RawMessage `json:"file"`
	GraphQL    json.RawMessage `json:"graphql"`
	Options    json.RawMessage `json:"options"`
	Disabled   pmBool          `json:"disabled"`
}

// language é o options.raw.language, em minúsculas.
func (b pmBody) language() string {
	var opts struct {
		Raw struct {
			Language pmText `json:"language"`
		} `json:"raw"`
	}
	if json.Unmarshal(b.Options, &opts) != nil {
		return ""
	}
	return strings.ToLower(string(opts.Raw.Language))
}

// pmRequest é a requisição: objeto, ou só a URL em texto (método GET).
type pmRequest struct {
	Method      string
	URL         pmURL
	Header      pmHeaders
	Body        *pmBody
	Auth        *pmAuth
	AuthInvalid bool
	Description string
	// Unsupported lista as chaves presentes que o Resqui não guarda (proxy,
	// certificate).
	Unsupported []string
}

// UnmarshalJSON aceita texto e objeto; falha com outra coisa.
func (r *pmRequest) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	*r = pmRequest{}
	if len(b) > 0 && b[0] == '"' {
		r.Method = "GET"
		return r.URL.UnmarshalJSON(b)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil {
		return err
	}
	r.Method = strings.ToUpper(strings.TrimSpace(rawText(fields["method"])))
	if r.Method == "" {
		r.Method = "GET"
	}
	_ = r.URL.UnmarshalJSON(fields["url"])
	_ = r.Header.UnmarshalJSON(fields["header"])
	r.Description = rawText(fields["description"])
	if raw := bytes.TrimSpace(fields["body"]); len(raw) > 0 && raw[0] == '{' {
		var body pmBody
		if json.Unmarshal(raw, &body) == nil {
			r.Body = &body
		}
	}
	auth, ok := readAuth(fields["auth"])
	r.Auth, r.AuthInvalid = auth, !ok
	for _, key := range []string{"proxy", "certificate"} {
		if raw := bytes.TrimSpace(fields[key]); len(raw) > 0 && string(raw) != "null" {
			r.Unsupported = append(r.Unsupported, key)
		}
	}
	return nil
}

// pmResponse é um exemplo salvo (response[]).
type pmResponse struct {
	Name            pmText          `json:"name"`
	OriginalRequest json.RawMessage `json:"originalRequest"`
	Status          pmText          `json:"status"`
	Code            pmInt           `json:"code"`
	Header          pmHeaders       `json:"header"`
	Cookie          json.RawMessage `json:"cookie"`
	Body            pmText          `json:"body"`
	Language        pmText          `json:"_postman_previewlanguage"`
}

// pmItem é um elemento de item[]: pasta quando tem "item" (lista, mesmo
// vazia), requisição quando não tem. Os filhos ficam crus e são lidos um a
// um, para um filho estragado não levar os irmãos junto.
type pmItem struct {
	Name        string
	Description string
	IsFolder    bool
	Children    []json.RawMessage
	Request     json.RawMessage
	Responses   []json.RawMessage
	// ResponsesInvalid diz que response existia e não era lista: os exemplos
	// dali não puderam ser lidos.
	ResponsesInvalid bool
	Events           pmEvents
	// EventsDropped conta os eventos que não puderam ser lidos.
	EventsDropped int
	Auth          *pmAuth
	AuthInvalid   bool
	HasVariable   bool
	Behavior      map[string]json.RawMessage
	// BehaviorInvalid diz que protocolProfileBehavior existia e não era objeto.
	BehaviorInvalid bool
}

// UnmarshalJSON lê o item. Falha se não for objeto, ou se "item" existir e não
// for lista.
func (it *pmItem) UnmarshalJSON(b []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil {
		return err
	}
	*it = pmItem{
		Name:        rawText(fields["name"]),
		Description: rawText(fields["description"]),
		Request:     fields["request"],
	}
	if raw, ok := fields["item"]; ok && string(bytes.TrimSpace(raw)) != "null" {
		if err := json.Unmarshal(raw, &it.Children); err != nil {
			return err
		}
		it.IsFolder = true
		if it.Children == nil {
			it.Children = []json.RawMessage{}
		}
	}
	if raw := bytes.TrimSpace(fields["response"]); len(raw) > 0 && string(raw) != "null" {
		it.ResponsesInvalid = json.Unmarshal(raw, &it.Responses) != nil
	}
	it.Events, it.EventsDropped = readEvents(fields["event"])
	auth, ok := readAuth(fields["auth"])
	it.Auth, it.AuthInvalid = auth, !ok
	var variables []json.RawMessage
	it.HasVariable = json.Unmarshal(fields["variable"], &variables) == nil && len(variables) > 0
	it.Behavior, it.BehaviorInvalid = readBehavior(fields["protocolProfileBehavior"])
	return nil
}

// queryPair é um par da query string. Value nulo é a chave sem "=" (?flag).
type queryPair struct {
	key   string
	value string
	null  bool
}

// parseQuery parte uma query string como o Postman: em "&", e cada pedaço no
// primeiro "=". Nada é decodificado — %XX fica como está, porque a URL do
// Resqui guarda o que a pessoa escreveu, e a codificação é da hora do envio.
// Pedaço vazio (de "&&") some.
func parseQuery(q string) []queryPair {
	if q == "" {
		return nil
	}
	var out []queryPair
	for part := range strings.SplitSeq(q, "&") {
		if part == "" {
			continue
		}
		key, val, hasEq := strings.Cut(part, "=")
		out = append(out, queryPair{key: key, value: val, null: !hasEq})
	}
	return out
}

// readBehavior lê um protocolProfileBehavior. O segundo valor diz que ele
// existia e não era objeto — e quem chama avisa, porque ali podia haver um
// strictSSL: false.
func readBehavior(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, false
	}
	var b map[string]json.RawMessage
	if json.Unmarshal(raw, &b) != nil {
		return nil, true
	}
	return b, false
}
