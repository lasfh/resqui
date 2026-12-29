package httpclient

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/variable"
)

func TestRunGraphQLBody(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	resp := runOK(t, Spec{Method: "POST", URL: srv.URL, Vars: Vars{"id": "7"},
		Body: collection.Body{Mode: collection.BodyGraphQL, GraphQL: &collection.GraphQLBody{
			Query:         "query U($id: ID!) { usuario(id: $id) { nome } }",
			Variables:     `{ "id": {{id}}, "tag": "<a&b>" }`,
			OperationName: "U",
		}}})

	want := `{"query":"query U($id: ID!) { usuario(id: $id) { nome } }","operationName":"U","variables":{"id":7,"tag":"<a&b>"}}`
	if got.body != want {
		t.Errorf("corpo = %s\n     quer %s", got.body, want)
	}
	if ct := got.header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	if resp.Request.Body != want {
		t.Errorf("retrato = %s", resp.Request.Body)
	}
}

// As variáveis do GraphQL são interpretadas depois de resolvidas: inválidas,
// a requisição nem sai, e o erro não repete o texto (que pode trazer segredo).
func TestRunGraphQLInvalidVariablesNotSent(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer srv.Close()

	for _, vars := range []string{`{"token": {{segredo}}}`, `[1, 2]`} {
		resp := New().Run(context.Background(), Spec{Method: "POST", URL: srv.URL,
			Vars: Vars{"segredo": "abc-secreto"},
			Body: collection.Body{Mode: collection.BodyGraphQL, GraphQL: &collection.GraphQLBody{Query: "{ a }", Variables: vars}}})
		if !strings.Contains(resp.Error, "GraphQL") {
			t.Errorf("%s: erro = %q, quer um erro que fale do GraphQL", vars, resp.Error)
		}
		if strings.Contains(resp.Error, "abc-secreto") {
			t.Errorf("o erro repetiu o valor da variável: %q", resp.Error)
		}
	}
	if called {
		t.Error("a requisição não deveria ter saído")
	}
}

func TestRunGraphQLWithoutVariablesAndNil(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	runOK(t, Spec{Method: "POST", URL: srv.URL,
		Body: collection.Body{Mode: collection.BodyGraphQL, GraphQL: &collection.GraphQLBody{Query: "{ a }", Variables: "  "}}})
	if got.body != `{"query":"{ a }"}` {
		t.Errorf("corpo = %s", got.body)
	}
	// GraphQL nulo é uma operação vazia: corpo nenhum.
	runOK(t, Spec{Method: "POST", URL: srv.URL, Body: collection.Body{Mode: collection.BodyGraphQL}})
	if got.body != "" {
		t.Errorf("operação vazia deveria ir sem corpo, foi %q", got.body)
	}
}

func TestRunMultipartWithPerPartContentType(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	runOK(t, Spec{Method: "POST", URL: srv.URL, Vars: Vars{"t": "application/json"},
		Body: collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{
			{Key: "meta", Value: `{"a":1}`, ContentType: "{{t}}", Enabled: true},
			{Key: "texto", Value: "puro", Enabled: true},
			{Key: "foto", Type: collection.FieldFile, FileID: "f", ContentType: "image/webp", Enabled: true},
			{Key: "doc", Type: collection.FieldFile, FileID: "g", Enabled: true},
		}},
		Files: map[string]File{
			"f": {Name: "a.png", ContentType: "image/png", Content: []byte("P")},
			"g": {Name: "b.pdf", ContentType: "application/pdf", Content: []byte("D")},
		}})

	_, params, err := mime.ParseMediaType(got.header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]string{}
	order := []string{}
	mr := multipart.NewReader(strings.NewReader(got.body), params["boundary"])
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		types[p.FormName()] = p.Header.Get("Content-Type")
		order = append(order, p.FormName())
	}
	want := map[string]string{"meta": "application/json", "texto": "", "foto": "image/webp", "doc": "application/pdf"}
	for name, contentType := range want {
		if types[name] != contentType {
			t.Errorf("parte %q: Content-Type = %q, quer %q", name, types[name], contentType)
		}
	}
	if strings.Join(order, ",") != "meta,texto,foto,doc" {
		t.Errorf("ordem das partes = %v", order)
	}
}

func TestRunDecompressesDeflateZlibAndRaw(t *testing.T) {
	var zb, rawBuf bytes.Buffer
	zw := zlib.NewWriter(&zb)
	_, _ = zw.Write([]byte("zlib ok"))
	_ = zw.Close()
	fw, _ := flate.NewWriter(&rawBuf, flate.DefaultCompression)
	_, _ = fw.Write([]byte("cru ok"))
	_ = fw.Close()

	for want, body := range map[string][]byte{"zlib ok": zb.Bytes(), "cru ok": rawBuf.Bytes()} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Encoding", "deflate")
			_, _ = w.Write(body)
		}))
		resp := runOK(t, Spec{Method: "GET", URL: srv.URL})
		srv.Close()
		if resp.Body != want {
			t.Errorf("corpo = %q, quer %q", resp.Body, want)
		}
		if len(resp.Warnings) > 0 || resp.Script != nil {
			t.Errorf("descompressão bem-sucedida não deveria avisar: %+v", resp.Warnings)
		}
	}
}

// Uma codificação sem decodificador não vira texto corrompido em silêncio: o
// corpo vem como chegou e a resposta traz o aviso.
func TestRunUnknownEncodingWarns(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "br")
		_, _ = w.Write([]byte{0x8b, 0x00, 0x80})
	}))
	defer srv.Close()
	resp := runOK(t, Spec{Method: "GET", URL: srv.URL})
	if len(resp.Warnings) != 1 || !strings.Contains(resp.Warnings[0], "br") {
		t.Fatalf("faltou o aviso: %+v", resp.Warnings)
	}
	// O aviso é do transporte: o relato dos scripts fica para quem os roda.
	if resp.Script != nil {
		t.Errorf("o aviso de transporte não devia criar relato de scripts: %+v", resp.Script)
	}
	if !resp.BodyBase64 {
		t.Error("os bytes comprimidos deveriam vir em base64")
	}
}

func TestRunCorruptGzipWarnsAndShowsRaw(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write([]byte("isto não é gzip"))
	}))
	defer srv.Close()
	resp := runOK(t, Spec{Method: "GET", URL: srv.URL})
	if resp.Body != "isto não é gzip" {
		t.Errorf("corpo = %q", resp.Body)
	}
	if len(resp.Warnings) != 1 {
		t.Errorf("faltou o aviso: %+v", resp.Warnings)
	}
}

// Um gzip pequeno que se expande além do limite é cortado como uma resposta
// grande: a bomba de descompressão não enche a memória.
func TestRunGzipExceedingLimitIsTruncated(t *testing.T) {
	body := gzipString(t, strings.Repeat("a", maxBodyBytes+1024))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	resp := runOK(t, Spec{Method: "GET", URL: srv.URL})
	if !resp.BodyTruncated || len(resp.Body) != maxBodyBytes {
		t.Errorf("truncada = %v, corpo = %d bytes", resp.BodyTruncated, len(resp.Body))
	}
}

func TestFilterAcceptEncoding(t *testing.T) {
	cases := map[string]string{
		"gzip, deflate, br":         "gzip, deflate",
		"br":                        "",
		"zstd;q=1.0, gzip;q=0.5":    "gzip;q=0.5",
		"identity":                  "identity",
		" Gzip , BR , compress ":    "Gzip, compress",
		"deflate,gzip,zstd,br,,   ": "deflate, gzip",
	}
	for in, want := range cases {
		if got := filterAcceptEncoding(in); got != want {
			t.Errorf("filterAcceptEncoding(%q) = %q, quer %q", in, got, want)
		}
	}
}

// Fases de tempo: numa conexão nova há conexão e espera; na reaproveitada só
// espera e download. Endereço IP literal não passa por DNS.
func TestRunTimings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(5 * time.Millisecond)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	r := New()
	first := r.Run(context.Background(), Spec{Method: "GET", URL: srv.URL})
	if first.Timings == nil {
		t.Fatal("a resposta deveria trazer as fases")
	}
	if first.Timings.Connect <= 0 || first.Timings.DNS != 0 || first.Timings.TLS != 0 {
		t.Errorf("conexão nova: %+v", first.Timings)
	}
	if first.Timings.FirstByte < 4 {
		t.Errorf("a espera deveria incluir os 5 ms do servidor: %+v", first.Timings)
	}

	second := r.Run(context.Background(), Spec{Method: "GET", URL: srv.URL})
	if second.Network == nil || !second.Network.Reused {
		t.Skip("o transporte não reaproveitou a conexão; nada a conferir")
	}
	if second.Timings == nil || second.Timings.Connect != 0 || second.Timings.FirstByte <= 0 {
		t.Errorf("conexão reaproveitada: %+v", second.Timings)
	}
}

func TestRunTimingsWithTLS(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	resp := runOK(t, Spec{Method: "GET", URL: srv.URL, Options: Options{SkipTLSVerify: true}})
	if resp.Timings == nil || resp.Timings.TLS <= 0 {
		t.Errorf("o TLS deveria ter sido medido: %+v", resp.Timings)
	}
}

// Num redirecionamento valem as fases do último salto.
func TestRunTimingsFromLastHop(t *testing.T) {
	dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("cheguei"))
	}))
	defer dst.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(20 * time.Millisecond)
		http.Redirect(w, r, dst.URL, http.StatusFound)
	}))
	defer origin.Close()

	resp := runOK(t, Spec{Method: "GET", URL: origin.URL, Options: Options{FollowRedirects: true}})
	if resp.Body != "cheguei" || resp.Timings == nil {
		t.Fatalf("corpo = %q, fases = %+v", resp.Body, resp.Timings)
	}
	if resp.Timings.FirstByte >= 20 {
		t.Errorf("a espera é a do destino, não a da origem: %+v", resp.Timings)
	}
}

// Sem resposta não há fases a mostrar.
func TestRunNoResponseNoTimings(t *testing.T) {
	resp := New().Run(context.Background(), Spec{Method: "GET", URL: "http://127.0.0.1:1"})
	if resp.Timings != nil {
		t.Errorf("fases = %+v", resp.Timings)
	}
}

func TestRequestTimeoutZeroOrNegativeMeansNoLimit(t *testing.T) {
	for _, s := range []int{0, -5} {
		if _, ok := requestTimeout(Options{TimeoutSeconds: s}); ok {
			t.Errorf("%d segundos deveria ser sem limite", s)
		}
	}
	if d, ok := requestTimeout(Options{TimeoutSeconds: 7}); !ok || d != 7*time.Second {
		t.Errorf("7 segundos = %v %v", d, ok)
	}
}

func TestRunTimeoutStillApplies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer srv.Close()
	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL, Options: Options{TimeoutSeconds: 1}})
	if !strings.Contains(resp.Error, "tempo limite") {
		t.Errorf("erro = %q, quer tempo limite", resp.Error)
	}
}

// Cada texto é expandido uma vez só por execução: com dinâmicas, uma segunda
// expansão sortearia outro valor, e o retrato mostraria outra requisição.
func TestEachTextExpandedOnce(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	lookups := map[string]int{}
	values := map[string]string{"base": srv.URL, "h": "1", "c": "2", "q": "3", "p": "4"}
	resp := runOK(t, Spec{Method: "POST", URL: "{{base}}/x/:id/{{$guid}}",
		PathVariables: []shared.KeyValue{kv("id", "{{p}}", true)},
		Query:         []shared.KeyValue{kv("q", "{{q}}", true)},
		Headers:       []shared.KeyValue{kv("X-H", "{{h}}", true)},
		Body:          collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: "{{c}}"},
		Lookup: func(name string) (string, bool) {
			lookups[name]++
			v, ok := values[name]
			return v, ok
		}})
	for name := range values {
		if lookups[name] != 1 {
			t.Errorf("%q consultada %d vezes, quer 1", name, lookups[name])
		}
	}
	if !strings.HasSuffix(resp.Request.URL, got.requestURI) {
		t.Errorf("o retrato (%q) não é a URL que saiu (%q)", resp.Request.URL, got.requestURI)
	}
}

// Spec.Dynamic fixa o gerador: com a mesma semente, o mesmo valor.
func TestSpecDynamicUsesGivenGenerator(t *testing.T) {
	generate := func() string {
		g := &variable.Generator{Rand: rand.New(rand.NewPCG(1, 2))}
		r, err := New().Resolve(context.Background(), Spec{Method: "GET", URL: "http://h/{{$randomInt}}", Dynamic: g})
		if err != nil {
			t.Fatal(err)
		}
		return r.URL
	}
	if a, b := generate(), generate(); a != b {
		t.Errorf("mesma semente, URLs diferentes: %q e %q", a, b)
	}
}

// Lookup vale no lugar de Vars.
func TestSpecLookupOverridesVars(t *testing.T) {
	r, err := New().Resolve(context.Background(), Spec{Method: "GET", URL: "http://h/{{x}}",
		Vars:   Vars{"x": "do-mapa"},
		Lookup: func(string) (string, bool) { return "", false }})
	if err != nil {
		t.Fatal(err)
	}
	if r.URL != "http://h/%7B%7Bx%7D%7D" {
		t.Errorf("URL = %q", r.URL)
	}
}

// O retrato estruturado é o que vai para a rede: headers em ordem, com as
// repetições, e corpo campo a campo.
func TestResolveSnapshotsAssembly(t *testing.T) {
	r, err := New().Resolve(context.Background(), Spec{
		Method: "post", URL: "http://api.exemplo.test/a b?x=1", Vars: Vars{"v": "2"},
		InheritedHeaders: []shared.KeyValue{kv("X-Herdado", "h", true)},
		Headers:          []shared.KeyValue{kv("X-Dup", "1", true), kv("X-Dup", "{{v}}", true), kv("Host", "outro.test", true)},
		Body: collection.Body{Mode: collection.BodyForm, Fields: []collection.BodyField{
			field("b", "{{v}}", true), field("a", "1", true), field("off", "x", false)}},
		Auth: collection.Auth{Type: collection.AuthBearer, Token: "t"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.Method != "POST" || r.URL != "http://api.exemplo.test/a%20b?x=1" {
		t.Errorf("método/URL = %s %s", r.Method, r.URL)
	}
	var names []string
	for _, h := range r.Headers {
		names = append(names, h.Name+"="+h.Value)
	}
	want := "X-Herdado=h,X-Dup=1,X-Dup=2,Host=outro.test,Content-Type=application/x-www-form-urlencoded," +
		"Authorization=Bearer t,User-Agent=" + UserAgent() + ",Accept=*/*"
	if strings.Join(names, ",") != want {
		t.Errorf("headers = %s\n   quer %s", strings.Join(names, ","), want)
	}
	if r.Body.Mode != collection.BodyForm || len(r.Body.Fields) != 2 ||
		r.Body.Fields[0] != (ResolvedField{Name: "b", Value: "2"}) {
		t.Errorf("corpo = %+v", r.Body)
	}
}

func TestResolveMultipartAndBinaryBody(t *testing.T) {
	files := map[string]File{"f": {Name: "a.png", ContentType: "image/png", Content: []byte("P")}}
	r, err := New().Resolve(context.Background(), Spec{Method: "POST", URL: "http://h", Files: files,
		Body: collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{
			{Key: "arq", Type: collection.FieldFile, FileID: "f", Enabled: true}}}})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Body.Fields
	if len(f) != 1 || !f[0].IsFile || f[0].FileName != "a.png" || f[0].ContentType != "image/png" || f[0].FileID != "f" {
		t.Errorf("campos = %+v", f)
	}
	if !strings.HasPrefix(r.Body.ContentType, "multipart/form-data; boundary=") {
		t.Errorf("tipo = %q", r.Body.ContentType)
	}

	r, err = New().Resolve(context.Background(), Spec{Method: "POST", URL: "http://h", Files: files,
		Body: collection.Body{Mode: collection.BodyBinary, FileID: "f"}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Body.Mode != collection.BodyBinary || r.Body.FileName != "a.png" || r.Body.FileID != "f" {
		t.Errorf("binário = %+v", r.Body)
	}
}

// Preview e Run saem do mesmo build: o retrato do Preview é o do Run.
func TestPreviewMatchesRun(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	spec := Spec{Method: "PUT", URL: srv.URL + "/p/:id?q=a b", PathVariables: []shared.KeyValue{kv("id", "9", true)},
		Headers: []shared.KeyValue{kv("X-A", "1", true), kv("X-A", "2", true)},
		Body:    collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: "{\"a\":1 // c\n}"}}
	preview, err := New().Preview(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	resp := runOK(t, spec)
	pj, _ := json.Marshal(preview)
	rj, _ := json.Marshal(resp.Request)
	if string(pj) != string(rj) {
		t.Errorf("Preview e Run divergem:\n%s\n%s", pj, rj)
	}
	if got.requestURI != "/p/9?q=a%20b" || got.body != "{\"a\":1 \n}" {
		t.Errorf("enviado: %q %q", got.requestURI, got.body)
	}
}

// A api key de query é credencial, não texto de URL: vai inteira codificada,
// e um `+` de base64 não chega ao servidor como espaço.
func TestRunQueryAPIKeyEncoded(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	runOK(t, Spec{Method: "GET", URL: srv.URL + "/?a=1&k=velho&b=2",
		Auth: collection.Auth{Type: collection.AuthAPIKey, Key: "k", APIValue: "ab+c/d=", In: "query"}})
	if got.rawQuery != "a=1&k=ab%2Bc%2Fd%3D&b=2" {
		t.Errorf("query = %q", got.rawQuery)
	}
}

func TestMergeQuery(t *testing.T) {
	cases := []struct {
		url  string
		list []shared.KeyValue
		want string
	}{
		// A interface reescreve `?flag` como `flag=`: a forma da URL vale.
		{"flag&a=1", []shared.KeyValue{kv("flag", "", true), kv("a", "1", true)}, "flag&a=1"},
		{"a=1", []shared.KeyValue{kv("a", "x&y#z", true)}, "a=x%26y%23z"},
		{"", []shared.KeyValue{kv("k=v", "1", true)}, "k%3Dv=1"},
		{"a%20b=1&c=2", []shared.KeyValue{kv("a b", "3", true)}, "a b=3&c=2"},
		{"é=ç", nil, "é=ç"},
		{"a=1&&b=2", nil, "a=1&&b=2"},
	}
	for _, c := range cases {
		if got := mergeQuery(c.url, c.list).String(); got != encodePreservingEscapes(c.want, needsQueryEscape) {
			t.Errorf("%q + %v = %q, quer %q", c.url, c.list, got, encodePreservingEscapes(c.want, needsQueryEscape))
		}
	}
}

// Espaço e não ASCII nunca vão crus na linha de requisição — o net/http
// mandaria a query como está, e a linha sairia inválida.
func TestRunQueryAndNonASCIIValidInRequestLine(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	runOK(t, Spec{Method: "GET", URL: srv.URL + "/ação/x y?nome=joão silva&p=100%&ok=%41"})
	want := "/a%C3%A7%C3%A3o/x%20y?nome=jo%C3%A3o%20silva&p=100%25&ok=%41"
	if got.requestURI != want {
		t.Errorf("linha = %q\n  quer %q", got.requestURI, want)
	}
}

func TestSplitSchemelessURL(t *testing.T) {
	r, err := New().Resolve(context.Background(), Spec{Method: "GET", URL: "h.test/x?volta=http://y#frag"})
	if err != nil {
		t.Fatal(err)
	}
	if r.URL != "http://h.test/x?volta=http://y#frag" {
		t.Errorf("URL = %q", r.URL)
	}
	if _, err := New().Resolve(context.Background(), Spec{Method: "GET", URL: "{{host}}/x"}); err == nil {
		t.Error("host sem valor deveria ser erro de URL")
	}
}

func TestExpandAuthResolvesParamsWithoutMutatingOriginal(t *testing.T) {
	original := collection.Auth{Type: "awsv4", Params: map[string]string{"accessKey": "{{k}}", "region": "sa-east-1"}}
	resolved := Vars{"k": "AKIA"}.ExpandAuth(original)
	if resolved.Params["accessKey"] != "AKIA" || resolved.Params["region"] != "sa-east-1" {
		t.Errorf("params = %v", resolved.Params)
	}
	if original.Params["accessKey"] != "{{k}}" {
		t.Error("resolver não pode escrever no mapa do Auth de origem")
	}
}

func TestMissingIgnoresDynamicVars(t *testing.T) {
	got := Vars{"a": "1"}.Missing("{{a}}/{{$guid}}/{{$naoExiste}}/{{ b }}")
	if strings.Join(got, ",") != "$naoExiste,b" {
		t.Errorf("faltantes = %v", got)
	}
}
