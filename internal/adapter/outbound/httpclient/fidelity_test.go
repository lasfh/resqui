package httpclient

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// receivedRequest guarda a requisição como o servidor de teste a viu, com a linha
// de requisição crua e os headers em lista (para contar as repetições).
type receivedRequest struct {
	method     string
	requestURI string
	path       string
	rawQuery   string
	host       string
	header     http.Header
	body       string
}

func recordingServer(t *testing.T, got *receivedRequest, responder http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b bytes.Buffer
		_, _ = b.ReadFrom(r.Body)
		*got = receivedRequest{
			method: r.Method, requestURI: r.RequestURI, path: r.URL.Path,
			rawQuery: r.URL.RawQuery, host: r.Host, header: r.Header.Clone(), body: b.String(),
		}
		if responder != nil {
			responder(w, r)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func runOK(t *testing.T, spec Spec) *execution.Response {
	t.Helper()
	resp := New().Run(context.Background(), spec)
	if resp.Error != "" {
		t.Fatalf("erro inesperado: %s", resp.Error)
	}
	return resp
}

// R1: a query sai na ordem escrita, `flag` sem `=`, espaço como %20, o que já
// vinha codificado intacto, e a lista entra no fim. Antes: tudo reordenado por
// url.Values, `flag=` e `+`. E o Accept: */* que o Postman manda.
func TestRunR1QueryOrderAndDefaultAccept(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)

	runOK(t, Spec{
		Method: "GET",
		URL:    srv.URL + "/x?b=2&a=1&flag&vazio=&esp=a b&mais=a+b&pct=%2F",
		Query: []shared.KeyValue{
			kv("z", "1", true), kv("y", "c d", true), kv("lista", "1", true), kv("lista", "2", true),
		},
	})

	want := "b=2&a=1&flag&vazio=&esp=a%20b&mais=a+b&pct=%2F&z=1&y=c%20d&lista=1&lista=2"
	if got.rawQuery != want {
		t.Errorf("query = %q\n          quer %q", got.rawQuery, want)
	}
	if a := got.header.Get("Accept"); a != "*/*" {
		t.Errorf("Accept = %q, quer */*", a)
	}
}

// Um Accept escrito à mão vence o padrão.
func TestRunWrittenAcceptOverridesDefault(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	runOK(t, Spec{Method: "GET", URL: srv.URL,
		Headers: []shared.KeyValue{kv("accept", "application/xml", true)}})
	if v := got.header.Values("Accept"); len(v) != 1 || v[0] != "application/xml" {
		t.Errorf("Accept = %v, quer só application/xml", v)
	}
}

// R2: duas linhas de mesmo nome escritas na requisição são duas linhas na rede.
func TestRunR2RepeatedHeadersAllSent(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	resp := runOK(t, Spec{Method: "GET", URL: srv.URL, Headers: []shared.KeyValue{
		kv("X-Dup", "1", true), kv("X-Dup", "2", true), kv("x-minusculo", "v", true),
	}})
	if v := got.header.Values("X-Dup"); len(v) != 2 || v[0] != "1" || v[1] != "2" {
		t.Errorf("X-Dup = %v, quer [1 2]", v)
	}
	if v := resp.Request.Headers["X-Dup"]; len(v) != 2 {
		t.Errorf("o retrato perdeu a repetição: %v", v)
	}
}

// R2, entre níveis: dentro de um nível herdado as linhas repetidas vão todas;
// um nível mais interno troca todas as linhas daquele nome.
func TestRunR2HeaderLevels(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	runOK(t, Spec{Method: "GET", URL: srv.URL,
		InheritedHeaderLevels: [][]shared.KeyValue{
			{kv("X-Colecao", "a", true), kv("X-Colecao", "b", true), kv("X-Trocado", "da-colecao", true)},
			{kv("X-Trocado", "da-pasta-1", true), kv("X-Trocado", "da-pasta-2", true)},
		},
		Headers: []shared.KeyValue{kv("X-Proprio", "r", true)},
	})
	if v := got.header.Values("X-Colecao"); len(v) != 2 {
		t.Errorf("X-Colecao = %v, quer as duas linhas da coleção", v)
	}
	if v := got.header.Values("X-Trocado"); len(v) != 2 || v[0] != "da-pasta-1" || v[1] != "da-pasta-2" {
		t.Errorf("X-Trocado = %v, quer as duas linhas da pasta", v)
	}

	// A requisição troca tudo que foi herdado com o nome.
	runOK(t, Spec{Method: "GET", URL: srv.URL,
		InheritedHeaderLevels: [][]shared.KeyValue{{kv("X-Colecao", "a", true), kv("X-Colecao", "b", true)}},
		Headers:               []shared.KeyValue{kv("x-colecao", "da-requisicao", true)},
	})
	if v := got.header.Values("X-Colecao"); len(v) != 1 || v[0] != "da-requisicao" {
		t.Errorf("X-Colecao = %v, quer só a da requisição", v)
	}
}

// R3: um Host escrito à mão é o Host que o servidor recebe.
func TestRunR3ManualHostHeader(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	resp := runOK(t, Spec{Method: "GET", URL: srv.URL,
		Headers: []shared.KeyValue{kv("Host", "virtual.exemplo.test", true)}})
	if got.host != "virtual.exemplo.test" {
		t.Errorf("Host = %q, quer virtual.exemplo.test", got.host)
	}
	if h := resp.Request.Headers["Host"]; len(h) != 1 || h[0] != "virtual.exemplo.test" {
		t.Errorf("o retrato deveria mostrar o Host enviado: %v", resp.Request.Headers)
	}
}

func gzipString(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// R4: com o Accept-Encoding copiado do navegador, a resposta em gzip chega à
// tela descomprimida — e o br, que não se sabe desfazer, nem é anunciado.
func TestRunR4ManualAcceptEncodingStillDecompresses(t *testing.T) {
	var got receivedRequest
	body := gzipString(t, `{"ok":true}`)
	srv := recordingServer(t, &got, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(body)
	})

	for _, written := range []string{"gzip, deflate, br", ""} {
		spec := Spec{Method: "GET", URL: srv.URL}
		if written != "" {
			spec.Headers = []shared.KeyValue{kv("Accept-Encoding", written, true)}
		}
		resp := runOK(t, spec)
		if resp.Body != `{"ok":true}` || resp.BodyBase64 {
			t.Errorf("%q: corpo = %q (base64=%v), quer o JSON descomprimido", written, resp.Body, resp.BodyBase64)
		}
		if ae := got.header.Get("Accept-Encoding"); ae != "gzip, deflate" {
			t.Errorf("%q: Accept-Encoding enviado = %q, quer gzip, deflate", written, ae)
		}
		if resp.Size != int64(len(`{"ok":true}`)) {
			t.Errorf("%q: tamanho = %d, quer o do corpo descomprimido", written, resp.Size)
		}
	}
}

// R5: valor que cita outra variável é resolvido, em cadeia.
func TestR5NestedVariables(t *testing.T) {
	v := Vars{"a": "{{b}}", "b": "x", "url": "{{host}}/v1", "host": "http://h"}
	if got := v.Expand("{{a}}"); got != "x" {
		t.Errorf("Expand({{a}}) = %q, quer x", got)
	}
	if got := v.Expand("{{url}}/p"); got != "http://h/v1/p" {
		t.Errorf("Expand({{url}}/p) = %q, quer http://h/v1/p", got)
	}
}

var guid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// R6: as dinâmicas geram valor; `{{ b }}` continua achando b (tolerância que
// o Resqui já tinha e mantém), e uma variável do usuário chamada $guid vence
// a dinâmica.
func TestR6DynamicVariables(t *testing.T) {
	v := Vars{"b": "x"}
	if got := v.Expand("{{ b }}"); got != "x" {
		t.Errorf("{{ b }} = %q, quer x", got)
	}
	if got := v.Expand("{{$guid}}"); !guid.MatchString(got) {
		t.Errorf("{{$guid}} = %q, quer um UUID", got)
	}
	n, err := strconv.Atoi(v.Expand("{{$randomInt}}"))
	if err != nil || n < 0 || n > 1000 {
		t.Errorf("{{$randomInt}} = %d (%v), quer de 0 a 1000", n, err)
	}
	if got := (Vars{"$guid": "meu"}).Expand("{{$guid}}"); got != "meu" {
		t.Errorf("variável do usuário deveria vencer a dinâmica, veio %q", got)
	}
	if got := v.Expand("{{$naoExiste}}"); got != "{{$naoExiste}}" {
		t.Errorf("dinâmica desconhecida deveria ficar literal, veio %q", got)
	}
}

// R7: GET com corpo continua levando o corpo (decisão deliberada, diferente
// da poda do Postman), com o Content-Type de sempre.
func TestRunR7GetWithBodyStillSent(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	runOK(t, Spec{Method: "GET", URL: srv.URL,
		Body: collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: `{"a":1}`}})
	if got.body != `{"a":1}` {
		t.Errorf("corpo = %q", got.body)
	}
	if ct := got.header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
}

// R8: o formulário urlencoded sai na ordem escrita, com %20 e com os
// reservados do RFC 3986 codificados.
func TestRunR8FormPreservesOrder(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	resp := runOK(t, Spec{Method: "POST", URL: srv.URL, Body: collection.Body{Mode: collection.BodyForm,
		Fields: []collection.BodyField{field("z", "1", true), field("a", "x y", true), field("a", "~*()'!", true),
			field("pct", "100%", true)}}})
	want := "z=1&a=x%20y&a=~%2A%28%29%27%21&pct=100%25"
	if got.body != want {
		t.Errorf("corpo = %q\n     quer %q", got.body, want)
	}
	if resp.Request.Body != want {
		t.Errorf("retrato = %q", resp.Request.Body)
	}
}

// R9: comentários saem de um raw JSON; o que parece comentário dentro de uma
// string fica.
func TestRunR9StripsJSONComments(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	raw := "{\n  // comentário\n  \"url\": \"http://x/*nao*/\", /* outro */\n  \"n\": 1\n}"
	runOK(t, Spec{Method: "POST", URL: srv.URL,
		Body: collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: raw}})
	want := "{\n  \n  \"url\": \"http://x/*nao*/\", \n  \"n\": 1\n}"
	if got.body != want {
		t.Errorf("corpo = %q\n     quer %q", got.body, want)
	}
	if !json.Valid([]byte(got.body)) {
		t.Error("o corpo enviado deveria ser JSON válido")
	}
}

func TestStripJSONComments(t *testing.T) {
	cases := []struct{ in, want string }{
		{`{"a":1}`, `{"a":1}`},
		{"{\"a\":1} // fim", `{"a":1} `},
		{"{\"a\":1}\r\n// x\r\n", "{\"a\":1}\r\n\r\n"},
		{`{"a":"\"//nao"}`, `{"a":"\"//nao"}`},
		{`{"a":1 /* sem fim`, `{"a":1 `},
		{`/**/{}`, `{}`},
		{`{"a":"x\\"}//c`, `{"a":"x\\"}`},
	}
	for _, c := range cases {
		if got := stripJSONComments(c.in); got != c.want {
			t.Errorf("stripJSONComments(%q) = %q, quer %q", c.in, got, c.want)
		}
	}
}

// R9, as condições: só raw JSON, ou raw sem tipo com Content-Type de JSON.
func TestShouldStripCommentsOnlyInJSON(t *testing.T) {
	cases := []struct {
		rawType, ct string
		want        bool
	}{
		{"json", "", true},
		{"", "application/json", true},
		{"", "application/vnd.api+json; charset=utf-8", true},
		{"", "text/plain", false},
		{"text", "application/json", false},
		{"javascript", "", false},
	}
	for _, c := range cases {
		if got := shouldStripComments(c.rawType, c.ct, "// x"); got != c.want {
			t.Errorf("shouldStripComments(%q, %q) = %v, quer %v", c.rawType, c.ct, got, c.want)
		}
	}
	if shouldStripComments("json", "", `{"a":1}`) {
		t.Error("texto sem // nem /* não tem o que tirar")
	}
}

// R10: `:id` vira o valor da variável de caminho; a variável sem valor fica
// literal e codificada, no caminho e na query.
func TestRunR10PathVariables(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	resp := runOK(t, Spec{Method: "GET",
		URL:           srv.URL + "/users/:id/itens/{{nao_definida}}?q={{nao_definida}}",
		PathVariables: []shared.KeyValue{kv("id", "{{usuario}}", true)},
		Vars:          Vars{"usuario": "42"},
	})
	want := "/users/42/itens/%7B%7Bnao_definida%7D%7D?q=%7B%7Bnao_definida%7D%7D"
	if got.requestURI != want {
		t.Errorf("linha de requisição = %q\n                quer %q", got.requestURI, want)
	}
	if !strings.HasSuffix(resp.Request.URL, want) {
		t.Errorf("retrato = %q", resp.Request.URL)
	}
}

func TestPathVariablesPostmanRule(t *testing.T) {
	e := Vars{"v": "x"}.expander()
	rows := []shared.KeyValue{
		kv("arquivo", "contrato", true),
		kv("id", "a/b c", true),
		kv("off", "nao", false),
		kv("vazio", "", true),
		kv("dup", "primeiro", true), kv("dup", "{{v}}", true),
	}
	cases := []struct{ in, want string }{
		{"/a/:arquivo.json", "/a/contrato.json"},
		{"/u/:id", "/u/a%2Fb%20c"},
		{"/u/:off", "/u/:off"},
		{"/u/:vazio", "/u/:vazio"},
		{"/u/:sem-linha", "/u/:sem-linha"},
		{"/u/:dup", "/u/x"},
		{"/u/a:id", "/u/a:id"},
		{"/u/:", "/u/:"},
	}
	for _, c := range cases {
		if got := substitutePathVars(c.in, rows, e); got != c.want {
			t.Errorf("%q = %q, quer %q", c.in, got, c.want)
		}
	}
}

// R11: método fora da lista da interface passa; raw sem tipo é text/plain.
func TestRunR11CustomMethodAndUntypedRaw(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	runOK(t, Spec{Method: "propfind", URL: srv.URL, Body: collection.Body{Mode: collection.BodyRaw, Raw: "x"}})
	if got.method != "PROPFIND" {
		t.Errorf("método = %q", got.method)
	}
	if ct := got.header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
}

// R12: o Content-Type escrito à mão vence o do tipo do raw.
func TestRunR12WrittenContentTypeOverrides(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	runOK(t, Spec{Method: "POST", URL: srv.URL,
		Headers: []shared.KeyValue{kv("Content-Type", "application/vnd.api+json", true)},
		Body:    collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: `{}`}})
	if v := got.header.Values("Content-Type"); len(v) != 1 || v[0] != "application/vnd.api+json" {
		t.Errorf("Content-Type = %v", v)
	}
}

// R13: basic só com usuário.
func TestRunR13BasicUsernameOnly(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	runOK(t, Spec{Method: "GET", URL: srv.URL, Auth: collection.Auth{Type: collection.AuthBasic, Username: "u"}})
	if a := got.header.Get("Authorization"); a != "Basic "+base64.StdEncoding.EncodeToString([]byte("u:")) {
		t.Errorf("Authorization = %q", a)
	}
}

// R14: a baseUrl composta de outras variáveis — o desenho mais comum de uma
// coleção real — chega ao servidor. Antes a execução nem saía.
func TestRunR14CompositeBaseURL(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	runOK(t, Spec{Method: "GET", URL: "{{baseUrl}}/users", Vars: Vars{
		"baseUrl":   "{{protocolo}}://{{host}}/v1",
		"protocolo": "http",
		"host":      strings.TrimPrefix(srv.URL, "http://"),
	}})
	if got.path != "/v1/users" {
		t.Errorf("caminho = %q, quer /v1/users", got.path)
	}
}
