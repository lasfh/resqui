package postman

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Escrita da Collection v2.1. A regra é escrever o que o aplicativo do Postman
// escreve, e não o mínimo do schema: é o único conjunto que se sabe que as
// ferramentas dele aceitam. Parte da árvore portátil, e não do banco, para que
// Import(Export(x)) seja a ida e volta que os testes conferem.

// ExportOptions ajusta a exportação de uma coleção.
type ExportOptions struct {
	// ID é o id da coleção no Resqui. Dele sai o _postman_id, sempre o mesmo
	// para a mesma coleção: é o que deixa o Postman reconhecer uma segunda
	// importação como a mesma coleção. Vazio, o nome faz esse papel.
	ID string
	// FileName dá o nome de um arquivo enviado, pelo id, para o src dos campos
	// de arquivo — o Postman guarda ali um caminho ou um nome, nunca o
	// conteúdo. Nula, o src sai null.
	FileName func(fileID string) string
}

// Tipos de escrita, separados dos de leitura: os de leitura aceitam tudo e
// achatam, e escrever com eles produziria arquivos estranhos.
type (
	pmCollectionOut struct {
		Info     pmInfoOut      `json:"info"`
		Item     []pmItemOut    `json:"item"`
		Auth     *pmAuthOut     `json:"auth,omitempty"`
		Event    []pmEventOut   `json:"event,omitempty"`
		Variable []pmKVOut      `json:"variable,omitempty"`
		Behavior map[string]any `json:"protocolProfileBehavior,omitempty"`
	}
	pmInfoOut struct {
		PostmanID   string `json:"_postman_id"`
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
		Schema      string `json:"schema"`
	}
	// pmItemOut é pasta quando Item não é nulo, e requisição quando Request
	// não é. Item é ponteiro para uma pasta vazia sair como "item": [] e uma
	// requisição não ganhar a chave.
	pmItemOut struct {
		Name        string           `json:"name"`
		Description string           `json:"description,omitempty"`
		Item        *[]pmItemOut     `json:"item,omitempty"`
		Auth        *pmAuthOut       `json:"auth,omitempty"`
		Event       []pmEventOut     `json:"event,omitempty"`
		Behavior    map[string]any   `json:"protocolProfileBehavior,omitempty"`
		Request     *pmRequestOut    `json:"request,omitempty"`
		Response    *[]pmResponseOut `json:"response,omitempty"`
	}
	pmRequestOut struct {
		Auth        *pmAuthOut `json:"auth,omitempty"`
		Method      string     `json:"method"`
		Header      []pmKVOut  `json:"header"`
		Body        *pmBodyOut `json:"body,omitempty"`
		URL         pmURLOut   `json:"url"`
		Description string     `json:"description,omitempty"`
	}
	// pmKVOut é header, variável, linha de urlencoded ou variável de caminho.
	pmKVOut struct {
		Key         string `json:"key"`
		Value       string `json:"value"`
		Type        string `json:"type,omitempty"`
		Description string `json:"description,omitempty"`
		Disabled    bool   `json:"disabled,omitempty"`
	}
	// pmQueryOut tem o valor nulo para a chave sem "=" (?flag).
	pmQueryOut struct {
		Key         string  `json:"key"`
		Value       *string `json:"value"`
		Description string  `json:"description,omitempty"`
		Disabled    bool    `json:"disabled,omitempty"`
	}
	pmURLOut struct {
		Raw      string        `json:"raw"`
		Protocol string        `json:"protocol,omitempty"`
		Auth     *pmURLAuthOut `json:"auth,omitempty"`
		Host     []string      `json:"host,omitempty"`
		Port     string        `json:"port,omitempty"`
		Path     []string      `json:"path,omitempty"`
		Query    []pmQueryOut  `json:"query,omitempty"`
		Hash     string        `json:"hash,omitempty"`
		Variable []pmKVOut     `json:"variable,omitempty"`
	}
	pmURLAuthOut struct {
		User     string `json:"user"`
		Password string `json:"password,omitempty"`
	}
	pmBodyOut struct {
		Mode       string         `json:"mode"`
		Raw        *string        `json:"raw,omitempty"`
		URLEncoded []pmKVOut      `json:"urlencoded,omitempty"`
		FormData   []pmFieldOut   `json:"formdata,omitempty"`
		File       *pmFileOut     `json:"file,omitempty"`
		GraphQL    *pmGraphQLOut  `json:"graphql,omitempty"`
		Options    *pmBodyOptsOut `json:"options,omitempty"`
	}
	pmFieldOut struct {
		Key         string          `json:"key"`
		Value       *string         `json:"value,omitempty"`
		Type        string          `json:"type"`
		Src         json.RawMessage `json:"src,omitempty"`
		ContentType string          `json:"contentType,omitempty"`
		Description string          `json:"description,omitempty"`
		Disabled    bool            `json:"disabled,omitempty"`
	}
	pmFileOut struct {
		Src json.RawMessage `json:"src"`
	}
	pmGraphQLOut struct {
		Query         string `json:"query"`
		Variables     string `json:"variables"`
		OperationName string `json:"operationName,omitempty"`
	}
	pmBodyOptsOut struct {
		Raw struct {
			Language string `json:"language"`
		} `json:"raw"`
	}
	pmEventOut struct {
		Listen string      `json:"listen"`
		Script pmScriptOut `json:"script"`
	}
	pmScriptOut struct {
		Type string   `json:"type"`
		Exec []string `json:"exec"`
	}
	pmResponseOut struct {
		Name            string         `json:"name"`
		OriginalRequest *pmOriginalOut `json:"originalRequest,omitempty"`
		Status          string         `json:"status,omitempty"`
		Code            int            `json:"code"`
		PreviewLanguage string         `json:"_postman_previewlanguage,omitempty"`
		Header          []pmKVOut      `json:"header"`
		Cookie          []any          `json:"cookie"`
		Body            string         `json:"body"`
	}
	pmOriginalOut struct {
		Method string    `json:"method,omitempty"`
		Header []pmKVOut `json:"header"`
		URL    pmURLOut  `json:"url"`
	}
)

// exporter acumula os avisos e as contagens que viram um aviso só no fim.
type exporter struct {
	w    warnings
	opts ExportOptions
	// inherited conta os headers de coleção e de pasta ligados, e disabled os
	// que não saem: o Postman não tem onde guardá-los, e um header desligado
	// não muda o envio para valer uma cópia em cada requisição.
	inherited int
	disabled  int
	files     int
}

// Export escreve a coleção no formato Postman Collection v2.1 (_postman_id
// estável, auth tipada, event[], response[] e header[] sempre presentes).
// Retorna avisos não-nil para o que mudou de forma ou ficou de fora.
func Export(c portable.Collection, opts ExportOptions) ([]byte, []portable.Warning, error) {
	e := &exporter{opts: opts}
	idBase := opts.ID
	if idBase == "" {
		idBase = "nome:" + c.Name
	}
	out := pmCollectionOut{
		Info: pmInfoOut{
			PostmanID: stableUUID("collection", idBase), Name: c.Name,
			Description: c.Description, Schema: SchemaV21,
		},
		Event:    eventsOut(c.Scripts),
		Variable: variablesOut(c.Variables),
	}
	if c.Auth != nil {
		out.Auth = authToPostman(*c.Auth, true)
	}
	// Sem opções valem as padrão, como em ToCollection: o guarda-cookies
	// desligado do Resqui precisa ir escrito, porque o padrão do Postman é o
	// contrário.
	runOpts := collection.DefaultRunOptions()
	if c.Options != nil {
		runOpts = *c.Options
	}
	out.Behavior = e.collectionBehavior(runOpts)
	e.countInherited(c.Headers)
	out.Item = e.items(c.Items, nil, enabledOnly(c.Headers))

	if e.inherited > 0 || e.disabled > 0 {
		msg := plural(e.inherited,
			i18n.New("O header da coleção e das pastas foi copiado para cada requisição: o Postman não tem headers herdados."),
			i18n.Errorf("Os %d headers da coleção e das pastas foram copiados para cada requisição: o Postman não tem headers herdados.", e.inherited))
		if e.inherited == 0 {
			msg = i18n.New("O Postman não tem headers herdados.")
		}
		if e.disabled > 0 {
			// Duas frases inteiras lado a lado, cada uma traduzida por si: o
			// espaço entre frases é o mesmo nas três línguas.
			msg = i18n.Errorf("%s %s", msg, plural(e.disabled,
				i18n.New("1 desligado ficou de fora."),
				i18n.Errorf("%d desligados ficaram de fora.", e.disabled)))
		}
		e.w.addMsg(CodeExportHeadersInherited, "", msg)
	}
	// As frases inteiras vão no plural(), e não só o sujeito: o verbo
	// concorda com ele, e "O mock não existem" é o que sairia do contrário.
	if e.files > 0 {
		e.w.addMsg(CodeExportFileContent, "", plural(e.files,
			i18n.New("O conteúdo de 1 arquivo não vai no arquivo; do outro lado, escolha-o de novo."),
			i18n.Errorf("O conteúdo de %d arquivos não vai no arquivo; do outro lado, escolha-os de novo.", e.files)))
	}
	if len(c.Environments) > 0 {
		e.w.addMsg(CodeExportEnvironments, "", plural(len(c.Environments),
			i18n.New("O ambiente da coleção não cabe numa coleção do Postman: exporte-o como arquivo de ambiente."),
			i18n.Errorf("Os %d ambientes da coleção não cabem numa coleção do Postman: exporte cada um como arquivo de ambiente.", len(c.Environments))))
	}
	if len(c.Mocks) > 0 {
		e.w.addMsg(CodeExportMocks, "", plural(len(c.Mocks),
			i18n.New("O mock não existe numa coleção do Postman e ficou de fora."),
			i18n.Errorf("Os %d mocks não existem numa coleção do Postman e ficaram de fora.", len(c.Mocks))))
	}
	if len(c.Services) > 0 {
		e.w.addMsg(CodeExportServices, "", plural(len(c.Services),
			i18n.New("O serviço em contêiner não existe numa coleção do Postman e ficou de fora."),
			i18n.Errorf("Os %d serviços em contêiner não existem numa coleção do Postman e ficaram de fora.", len(c.Services))))
	}
	if len(c.Flows) > 0 {
		e.w.addMsg(CodeExportFlows, "", plural(len(c.Flows),
			i18n.New("O fluxo não existe no Postman e ficou de fora."),
			i18n.Errorf("Os %d fluxos não existem no Postman e ficaram de fora.", len(c.Flows))))
	}

	b, err := encodeIndent(out)
	if err != nil {
		return nil, nil, i18n.Errorf("escrever a coleção do Postman: %w", err)
	}
	return b, e.w.result(), nil
}

// encodeIndent escreve o JSON com tabulação, como o Postman, e sem escapar
// <, > e &: scripts e corpos estão cheios deles, e diffs de arquivos
// exportados ficam legíveis.
func encodeIndent(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "\t")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// stableUUID deriva um UUID com cara de v4 (versão 4, variante RFC 4122) de
// um texto: a mesma coleção sai sempre com o mesmo id, sem coluna nova no
// banco. O tipo entra no hash para uma coleção e um ambiente de mesmo id não
// ganharem o mesmo UUID.
func stableUUID(kind, base string) string {
	h := sha256.Sum256([]byte("resqui/" + kind + "/" + base))
	b := h[:16]
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// items escreve um nível da árvore. inherited são os headers ligados que
// descem da coleção e das pastas de cima.
func (e *exporter) items(nodes []portable.Node, parents []string, inherited []shared.KeyValue) []pmItemOut {
	out := make([]pmItemOut, 0, len(nodes))
	for _, n := range nodes {
		names := append(parents[:len(parents):len(parents)], n.Name)
		path := portable.JoinPath(names...)
		if n.Type == portable.TypeFolder {
			e.countInherited(n.Headers)
			children := e.items(n.Children, names, mergeHeaders(inherited, enabledOnly(n.Headers)))
			item := pmItemOut{Name: n.Name, Description: n.Description, Item: &children, Event: eventsOut(n.Scripts)}
			if n.Auth != nil {
				item.Auth = authToPostman(*n.Auth, false)
			}
			out = append(out, item)
			continue
		}
		out = append(out, e.request(n, path, inherited))
	}
	return out
}

// request escreve uma requisição.
func (e *exporter) request(n portable.Node, path string, inherited []shared.KeyValue) pmItemOut {
	r := n.ToRequest()
	headers := e.materialize(inherited, r.Headers)
	headers = e.cookieHeader(headers, r.Cookies, path)
	req := pmRequestOut{
		Method:      methodOut(r.Method),
		Header:      kvOut(headers),
		Body:        e.bodyOut(r.Body),
		URL:         urlOut(r.URL, r.Query, r.PathVariables),
		Description: r.Description,
		Auth:        authToPostman(r.Auth, false),
	}
	responses := make([]pmResponseOut, 0, len(r.Examples))
	for _, ex := range r.Examples {
		responses = append(responses, exampleOut(ex))
	}
	return pmItemOut{
		Name:     n.Name,
		Event:    eventsOut(r.Scripts),
		Behavior: e.requestBehavior(r, path),
		Request:  &req,
		Response: &responses,
	}
}

// methodOut escreve o método como o aplicativo do Postman: em maiúsculas, e
// GET quando falta — que é como a leitura o entende de volta.
func methodOut(m string) string {
	m = strings.ToUpper(strings.TrimSpace(m))
	if m == "" {
		return "GET"
	}
	return m
}

// materialize põe os headers herdados na requisição, menos os que ela mesma
// define (pelo nome, sem caixa, ligado ou não): o que a requisição escreve
// vence, como no envio.
func (e *exporter) materialize(inherited, own []shared.KeyValue) []shared.KeyValue {
	if len(inherited) == 0 {
		return own
	}
	defined := map[string]bool{}
	for _, h := range own {
		defined[strings.ToLower(h.Key)] = true
	}
	out := make([]shared.KeyValue, 0, len(inherited)+len(own))
	for _, h := range inherited {
		if !defined[strings.ToLower(h.Key)] {
			out = append(out, h)
		}
	}
	return append(out, own...)
}

// countInherited conta os headers de um nível de coleção ou pasta para o
// aviso: os ligados, que vão copiados, e os desligados, que ficam de fora.
func (e *exporter) countInherited(kvs []shared.KeyValue) {
	for _, kv := range kvs {
		switch {
		case strings.TrimSpace(kv.Key) == "":
		case kv.Enabled:
			e.inherited++
		default:
			e.disabled++
		}
	}
}

// mergeHeaders junta os headers de um nível aos que vêm de cima; o de dentro
// substitui o de fora de mesmo nome.
func mergeHeaders(outer, inner []shared.KeyValue) []shared.KeyValue {
	if len(inner) == 0 {
		return outer
	}
	overridden := map[string]bool{}
	for _, h := range inner {
		overridden[strings.ToLower(h.Key)] = true
	}
	out := make([]shared.KeyValue, 0, len(outer)+len(inner))
	for _, h := range outer {
		if !overridden[strings.ToLower(h.Key)] {
			out = append(out, h)
		}
	}
	return append(out, inner...)
}

// enabledOnly filtra as linhas ligadas: só elas mudam o envio, e só elas
// valem a pena copiar para cada requisição.
func enabledOnly(kvs []shared.KeyValue) []shared.KeyValue {
	var out []shared.KeyValue
	for _, kv := range kvs {
		if kv.Enabled && strings.TrimSpace(kv.Key) != "" {
			out = append(out, shared.KeyValue{Key: kv.Key, Value: kv.Value, Description: kv.Description, Enabled: true})
		}
	}
	return out
}

// cookieHeader transforma os cookies da requisição — que o Postman não tem —
// num header Cookie com os ligados, que é o que o envio faz.
func (e *exporter) cookieHeader(headers, cookies []shared.KeyValue, path string) []shared.KeyValue {
	if len(cookies) == 0 {
		return headers
	}
	var parts []string
	disabled := 0
	for _, c := range cookies {
		if !c.Enabled || strings.TrimSpace(c.Key) == "" {
			disabled++
			continue
		}
		parts = append(parts, c.Key+"="+c.Value)
	}
	where := e.w.where(path)
	switch disabled {
	case 0:
		e.w.add(CodeExportCookies, path,
			"%s, os cookies viraram um header Cookie: o Postman não tem uma lista de cookies na requisição.", where)
	case 1:
		e.w.add(CodeExportCookies, path, "%s, os cookies viraram um header Cookie, e 1 desligado ficou de fora.", where)
	default:
		e.w.add(CodeExportCookies, path,
			"%s, os cookies viraram um header Cookie, e %d desligados ficaram de fora.", where, disabled)
	}
	if len(parts) == 0 {
		return headers
	}
	return append(headers, shared.KeyValue{Key: "Cookie", Value: strings.Join(parts, "; "), Enabled: true})
}

// kvOut escreve linhas de header ou de urlencoded.
func kvOut(kvs []shared.KeyValue) []pmKVOut {
	out := make([]pmKVOut, 0, len(kvs))
	for _, kv := range kvs {
		if strings.TrimSpace(kv.Key) == "" && kv.Value == "" {
			continue
		}
		out = append(out, pmKVOut{Key: kv.Key, Value: kv.Value, Description: kv.Description, Disabled: !kv.Enabled})
	}
	return out
}

// variablesOut escreve as variáveis da coleção, com o tipo que o Postman
// espera ("string", ou "secret" para as marcadas como segredo).
func variablesOut(kvs []shared.KeyValue) []pmKVOut {
	out := make([]pmKVOut, 0, len(kvs))
	for _, kv := range kvs {
		if strings.TrimSpace(kv.Key) == "" {
			continue
		}
		typ := "string"
		if kv.Secret {
			typ = "secret"
		}
		out = append(out, pmKVOut{Key: kv.Key, Value: kv.Value, Type: typ, Description: kv.Description, Disabled: !kv.Enabled})
	}
	return out
}

// urlOut decompõe a URL do Resqui no objeto do Postman. A query sai com os
// pares escritos no texto da URL e depois as linhas da lista; o raw é
// recomposto das partes, só com os parâmetros ligados — é o que o aplicativo
// escreve, e é o que garante que raw e componentes dizem a mesma coisa.
func urlOut(raw string, query, pathVars []shared.KeyValue) pmURLOut {
	p := splitURL(raw)
	var (
		queryOut []pmQueryOut
		enabled  []queryPair
	)
	for _, pair := range p.Query {
		q := pmQueryOut{Key: pair.key}
		if !pair.null {
			v := pair.value
			q.Value = &v
		}
		queryOut = append(queryOut, q)
		enabled = append(enabled, pair)
	}
	for _, kv := range query {
		if kv.Key == "" && kv.Value == "" {
			continue
		}
		v := kv.Value
		queryOut = append(queryOut, pmQueryOut{Key: kv.Key, Value: &v, Description: kv.Description, Disabled: !kv.Enabled})
		if kv.Enabled {
			enabled = append(enabled, queryPair{key: kv.Key, value: kv.Value})
		}
	}
	out := pmURLOut{
		Raw: p.String(enabled), Protocol: p.Protocol, Host: p.Host, Port: p.Port,
		Path: p.Path, Query: queryOut, Hash: p.Hash,
	}
	if p.HasAuth && (p.User != "" || p.Password != "") {
		out.Auth = &pmURLAuthOut{User: p.User, Password: p.Password}
	}
	for _, v := range pathVars {
		if strings.TrimSpace(v.Key) == "" {
			continue
		}
		out.Variable = append(out.Variable, pmKVOut{Key: v.Key, Value: v.Value, Description: v.Description, Disabled: !v.Enabled})
	}
	return out
}

// bodyOut escreve o corpo; none não tem chave.
func (e *exporter) bodyOut(b collection.Body) *pmBodyOut {
	switch b.Mode {
	case collection.BodyRaw:
		raw := b.Raw
		out := &pmBodyOut{Mode: "raw", Raw: &raw, Options: &pmBodyOptsOut{}}
		// Sem tipo o Resqui envia text/plain, e é "text" que diz isso ao
		// Postman. Sem a chave, a volta deduziria o tipo pelo conteúdo e um
		// corpo que é JSON passaria a sair como application/json.
		out.Options.Raw.Language = b.RawType
		if out.Options.Raw.Language == "" {
			out.Options.Raw.Language = "text"
		}
		return out
	case collection.BodyForm:
		var rows []pmKVOut
		for _, f := range b.Fields {
			if strings.TrimSpace(f.Key) == "" {
				continue
			}
			rows = append(rows, pmKVOut{Key: f.Key, Value: f.Value, Description: f.Description, Disabled: !f.Enabled})
		}
		if rows == nil {
			rows = []pmKVOut{}
		}
		return &pmBodyOut{Mode: "urlencoded", URLEncoded: rows}
	case collection.BodyMultipart:
		fields := []pmFieldOut{}
		for _, f := range b.Fields {
			if strings.TrimSpace(f.Key) == "" {
				continue
			}
			field := pmFieldOut{
				Key: f.Key, Type: collection.FieldText, ContentType: f.ContentType,
				Description: f.Description, Disabled: !f.Enabled,
			}
			if f.IsFile() {
				field.Type, field.Src = collection.FieldFile, e.fileSrc(f.FileID)
			} else {
				v := f.Value
				field.Value = &v
			}
			fields = append(fields, field)
		}
		return &pmBodyOut{Mode: "formdata", FormData: fields}
	case collection.BodyBinary:
		return &pmBodyOut{Mode: "file", File: &pmFileOut{Src: e.fileSrc(b.FileID)}}
	case collection.BodyGraphQL:
		g := collection.GraphQLBody{}
		if b.GraphQL != nil {
			g = *b.GraphQL
		}
		return &pmBodyOut{Mode: "graphql", GraphQL: &pmGraphQLOut{
			Query: g.Query, Variables: g.Variables, OperationName: g.OperationName,
		}}
	}
	return nil
}

// fileSrc é o src de um arquivo: o nome dele, se quem exporta souber dizer,
// ou null. Conta o arquivo para o aviso de que o conteúdo não viaja.
func (e *exporter) fileSrc(fileID string) json.RawMessage {
	e.files++
	if fileID == "" || e.opts.FileName == nil {
		return json.RawMessage("null")
	}
	name := e.opts.FileName(fileID)
	if name == "" {
		return json.RawMessage("null")
	}
	b, _ := marshalNoEscape(name)
	return b
}

// eventsOut escreve os scripts como event[]; sem script, sem evento.
func eventsOut(s script.Scripts) []pmEventOut {
	var out []pmEventOut
	for _, phase := range []struct{ listen, code string }{
		{script.PhasePreRequest, s.PreRequest}, {script.PhaseTest, s.Test},
	} {
		if strings.TrimSpace(phase.code) == "" {
			continue
		}
		out = append(out, pmEventOut{
			Listen: phase.listen,
			Script: pmScriptOut{Type: "text/javascript", Exec: strings.Split(phase.code, "\n")},
		})
	}
	return out
}

// httpVersionToPostman traduz a versão do HTTP para protocolVersion. O Postman
// só aceita http1, http2 e auto, e com outro valor o envio falharia lá: o
// HTTP/3 sai como auto, e quem chama avisa.
func httpVersionToPostman(v string) string {
	switch v {
	case collection.HTTPVersion11:
		return "http1"
	case collection.HTTPVersion2:
		return "http2"
	}
	return "auto"
}

// collectionBehavior escreve as opções da coleção que diferem do padrão.
// disableCookies sai sempre que o guarda-cookies está desligado (o padrão do
// Resqui), porque no Postman o padrão é o contrário: sem a chave, a coleção
// passaria a guardar cookies do outro lado.
func (e *exporter) collectionBehavior(o collection.RunOptions) map[string]any {
	defaults := collection.DefaultRunOptions()
	out := map[string]any{}
	if o.FollowRedirects != defaults.FollowRedirects {
		out["followRedirects"] = o.FollowRedirects
	}
	if o.SkipTLSVerify {
		out["strictSSL"] = false
	}
	if v := httpVersionToPostman(o.HTTPVersion); v != "auto" {
		out["protocolVersion"] = v
	}
	if o.HTTPVersion == collection.HTTPVersion3 {
		e.w.add(CodeExportHTTPVersion, "",
			"A versão do HTTP da coleção foi exportada como automática: o formato do Postman não tem HTTP/3.")
	}
	out["disableCookies"] = !o.CookieJar
	if o.TimeoutSeconds != defaults.TimeoutSeconds && o.TimeoutSeconds != 0 {
		e.w.add(CodeExportTimeout, "",
			"O tempo limite da coleção (%d s) não tem equivalente no arquivo do Postman e ficou de fora.", o.TimeoutSeconds)
	}
	return out
}

// requestBehavior escreve as sobrescritas da requisição. Requisição GET (e
// afins) com corpo ganha disableBodyPruning: sem ele o Postman descartaria o
// corpo que o Resqui envia.
func (e *exporter) requestBehavior(r collection.Request, path string) map[string]any {
	out := map[string]any{}
	o := r.Options
	if o.FollowRedirects != nil {
		out["followRedirects"] = *o.FollowRedirects
	}
	if o.SkipTLSVerify != nil {
		out["strictSSL"] = !*o.SkipTLSVerify
	}
	if o.HTTPVersion != nil {
		// O auto vai escrito: sem a chave, a requisição herdaria a versão que a
		// coleção fixou.
		out["protocolVersion"] = httpVersionToPostman(*o.HTTPVersion)
		if *o.HTTPVersion == collection.HTTPVersion3 {
			e.w.add(CodeExportHTTPVersion, path,
				"%s, a versão do HTTP foi exportada como automática: o formato do Postman não tem HTTP/3.", e.w.where(path))
		}
	}
	if o.CookieJar != nil {
		out["disableCookies"] = !*o.CookieJar
	}
	if o.TimeoutSeconds != nil {
		e.w.add(CodeExportTimeout, path,
			"%s, o tempo limite próprio (%d s) não tem equivalente no arquivo do Postman e ficou de fora.",
			e.w.where(path), *o.TimeoutSeconds)
	}
	if hasBody(r.Body) && slices.Contains(bodylessMethods, methodOut(r.Method)) {
		out["disableBodyPruning"] = true
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// exampleOut escreve um exemplo como response[].
func exampleOut(ex collection.Example) pmResponseOut {
	out := pmResponseOut{
		Name: ex.Name, Status: ex.StatusText, Code: ex.Status, PreviewLanguage: ex.Language,
		Header: kvOut(ex.Headers), Cookie: []any{}, Body: ex.Body,
	}
	if ex.Method != "" || ex.URL != "" {
		out.OriginalRequest = &pmOriginalOut{Method: ex.Method, Header: []pmKVOut{}, URL: urlOut(ex.URL, nil, nil)}
	}
	return out
}
