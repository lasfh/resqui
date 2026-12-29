package httpclient

import (
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// captured guarda o que o servidor de teste recebeu.
type captured struct {
	method string
	path   string
	query  string
	header http.Header
	body   string
}

func serverEcho(t *testing.T, got *captured) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.method, got.path, got.query = r.Method, r.URL.Path, r.URL.RawQuery
		got.header, got.body = r.Header.Clone(), string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRunBuildsURLHeadersAndBody(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)

	resp := New().Run(context.Background(), Spec{
		Method: "post",
		URL:    "{{base}}/users",
		Vars:   Vars{"base": srv.URL, "nome": "ana"},
		Query:  []shared.KeyValue{kv("f", "{{nome}}", true), kv("ignorado", "x", false)},
		InheritedHeaders: []shared.KeyValue{
			kv("X-Herdado", "col", true),
			kv("X-Sobrescrito", "da-colecao", true),
		},
		Headers: []shared.KeyValue{kv("X-Sobrescrito", "da-request", true)},
		Body:    collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: `{"nome":"{{nome}}"}`},
		Auth:    collection.Auth{Type: collection.AuthBearer, Token: "tok"},
	})

	if resp.Error != "" {
		t.Fatalf("erro inesperado: %s", resp.Error)
	}
	if resp.Status != http.StatusCreated {
		t.Errorf("status = %d, quer 201", resp.Status)
	}
	if got.method != "POST" {
		t.Errorf("método = %q, quer POST", got.method)
	}
	if got.path != "/users" {
		t.Errorf("caminho = %q", got.path)
	}
	if got.query != "f=ana" {
		t.Errorf("query = %q, quer f=ana", got.query)
	}
	if got.body != `{"nome":"ana"}` {
		t.Errorf("body = %q", got.body)
	}
	if h := got.header.Get("X-Herdado"); h != "col" {
		t.Errorf("header herdado = %q", h)
	}
	if h := got.header.Get("X-Sobrescrito"); h != "da-request" {
		t.Errorf("a request deveria sobrescrever a herança, veio %q", h)
	}
	if h := got.header.Get("Authorization"); h != "Bearer tok" {
		t.Errorf("authorization = %q", h)
	}
	if ct := got.header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("content-type = %q", ct)
	}
	if resp.Request.Body != `{"nome":"ana"}` {
		t.Errorf("o corpo enviado devolvido ao frontend não confere: %q", resp.Request.Body)
	}
}

func TestRunInheritedAuthFromCollection(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)

	New().Run(context.Background(), Spec{
		Method:         "GET",
		URL:            srv.URL,
		Auth:           collection.Auth{Type: collection.AuthInherit},
		CollectionAuth: collection.Auth{Type: collection.AuthBasic, Username: "u", Password: "p"},
	})
	user, pass, ok := (&http.Request{Header: got.header}).BasicAuth()
	if !ok || user != "u" || pass != "p" {
		t.Errorf("basic auth herdada não aplicada: %v %q %q", ok, user, pass)
	}
}

func TestRunAPIKeyInQuery(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)

	New().Run(context.Background(), Spec{
		Method: "GET",
		URL:    srv.URL,
		Auth:   collection.Auth{Type: collection.AuthAPIKey, Key: "api_key", APIValue: "{{k}}", In: "query"},
		Vars:   Vars{"k": "secreto"},
	})
	if got.query != "api_key=secreto" {
		t.Errorf("query = %q, quer api_key=secreto", got.query)
	}
}

func TestRunFormURLEncoded(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)

	New().Run(context.Background(), Spec{
		Method: "POST", URL: srv.URL,
		Body: collection.Body{Mode: collection.BodyForm, Fields: []collection.BodyField{field("a", "1", true), field("b", "2", true)}},
	})
	if got.body != "a=1&b=2" {
		t.Errorf("body = %q", got.body)
	}
	if ct := got.header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
		t.Errorf("content-type = %q", ct)
	}
}

func TestRunMultipart(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)

	New().Run(context.Background(), Spec{
		Method: "POST", URL: srv.URL,
		Body: collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{field("campo", "valor", true)}},
	})
	if !strings.HasPrefix(got.header.Get("Content-Type"), "multipart/form-data; boundary=") {
		t.Errorf("content-type = %q", got.header.Get("Content-Type"))
	}
	if !strings.Contains(got.body, `name="campo"`) || !strings.Contains(got.body, "valor") {
		t.Errorf("corpo multipart inesperado: %q", got.body)
	}
}

func TestRunDoesNotFollowRedirectsByDefault(t *testing.T) {
	dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("cheguei"))
	}))
	defer dst.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dst.URL, http.StatusFound)
	}))
	defer origin.Close()

	r := New()
	resp := r.Run(context.Background(), Spec{Method: "GET", URL: origin.URL})
	if resp.Status != http.StatusFound {
		t.Errorf("sem follow, status = %d, quer 302", resp.Status)
	}

	resp = r.Run(context.Background(), Spec{Method: "GET", URL: origin.URL,
		Options: Options{FollowRedirects: true}})
	if resp.Status != http.StatusOK || resp.Body != "cheguei" {
		t.Errorf("com follow, status = %d body = %q", resp.Status, resp.Body)
	}
}

func TestRunSchemelessAndBlankURL(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)
	noScheme := strings.TrimPrefix(srv.URL, "http://")

	resp := New().Run(context.Background(), Spec{Method: "GET", URL: noScheme})
	if resp.Error != "" {
		t.Errorf("http:// deveria ser assumido, veio erro: %s", resp.Error)
	}

	resp = New().Run(context.Background(), Spec{Method: "GET", URL: "   "})
	if resp.Error == "" {
		t.Error("URL em branco deveria produzir erro")
	}
}

func TestRunBinaryResponseBecomesBase64(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte{0xff, 0xfe, 0x00, 0x01})
	}))
	defer srv.Close()

	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL})
	if !resp.BodyBase64 {
		t.Fatal("corpo binário deveria vir em base64")
	}
	if resp.Body != "//4AAQ==" {
		t.Errorf("base64 = %q", resp.Body)
	}
	if resp.BodyCharset != "" {
		t.Errorf("conteúdo binário não deveria anunciar charset, veio %q", resp.BodyCharset)
	}
}

func TestRunNetworkErrorDoesNotPanic(t *testing.T) {
	resp := New().Run(context.Background(), Spec{Method: "GET", URL: "http://127.0.0.1:1/nada"})
	if resp.Error == "" {
		t.Error("esperava erro de conexão")
	}
	if resp.Status != 0 {
		t.Errorf("status deveria ficar em 0, veio %d", resp.Status)
	}
}

// echoProto responde com a versão do protocolo que o servidor enxergou.
var echoProto = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	_, _ = io.WriteString(w, r.Proto)
})

func TestRunHTTPVersionOverTLS(t *testing.T) {
	srv := httptest.NewUnstartedServer(echoProto)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	cases := []struct {
		version HTTPVersion
		want    string
	}{
		{HTTPAuto, "HTTP/2.0"},
		{HTTP11, "HTTP/1.1"},
		{HTTP2, "HTTP/2.0"},
		{"desconhecida", "HTTP/2.0"}, // cai em auto
	}

	r := New()
	for _, c := range cases {
		resp := r.Run(context.Background(), Spec{Method: "GET", URL: srv.URL,
			Options: Options{SkipTLSVerify: true, HTTPVersion: c.version}})
		if resp.Error != "" {
			t.Fatalf("%s: erro inesperado: %s", c.version, resp.Error)
		}
		if resp.Body != c.want {
			t.Errorf("%s: servidor viu %q, quer %q", c.version, resp.Body, c.want)
		}
	}
}

func TestRunHTTP2Cleartext(t *testing.T) {
	srv := httptest.NewServer(h2c.NewHandler(echoProto, &http2.Server{}))
	defer srv.Close()

	r := New()
	resp := r.Run(context.Background(), Spec{Method: "GET", URL: srv.URL,
		Options: Options{HTTPVersion: HTTP2}})
	if resp.Error != "" || resp.Body != "HTTP/2.0" {
		t.Errorf("h2c: body = %q erro = %q, quer HTTP/2.0", resp.Body, resp.Error)
	}

	// O mesmo servidor, sem fixar a versão, continua atendendo em HTTP/1.1.
	if resp := r.Run(context.Background(), Spec{Method: "GET", URL: srv.URL}); resp.Body != "HTTP/1.1" {
		t.Errorf("auto: body = %q, quer HTTP/1.1", resp.Body)
	}
}

func TestRunHTTP2DoesNotFallBackToHTTP11(t *testing.T) {
	srv := httptest.NewServer(echoProto) // só fala HTTP/1.1
	defer srv.Close()

	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL,
		Options: Options{HTTPVersion: HTTP2}})
	if resp.Error == "" {
		t.Errorf("forçar HTTP/2 deveria falhar, veio status %d body %q", resp.Status, resp.Body)
	}
}

func TestRunBinaryBody(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)

	content := []byte{0x00, 0x01, 0xff, 0xfe, 'o', 'i'}
	resp := New().Run(context.Background(), Spec{
		Method: "POST", URL: srv.URL,
		Body:  collection.Body{Mode: collection.BodyBinary, FileID: "f1"},
		Files: map[string]File{"f1": {Name: "dados.bin", ContentType: "image/png", Content: content}},
	})
	if resp.Error != "" {
		t.Fatalf("erro inesperado: %s", resp.Error)
	}
	if got.body != string(content) {
		t.Errorf("o corpo deveria ir cru, veio %q", got.body)
	}
	if ct := got.header.Get("Content-Type"); ct != "image/png" {
		t.Errorf("Content-Type = %q, quer image/png", ct)
	}
	// O que foi enviado não vira texto no painel: são bytes.
	if resp.Request.Body != "<6 bytes binários>" {
		t.Errorf("prévia do corpo = %q", resp.Request.Body)
	}
}

func TestRunBinaryBodyWithoutFile(t *testing.T) {
	resp := New().Run(context.Background(), Spec{
		Method: "POST", URL: "http://localhost:1",
		Body: collection.Body{Mode: collection.BodyBinary},
	})
	if resp.Error == "" {
		t.Error("binário sem arquivo escolhido deveria falhar antes de sair pela rede")
	}
}

func TestRunMultipartWithFile(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)

	resp := New().Run(context.Background(), Spec{
		Method: "POST", URL: srv.URL,
		Body: collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{
			field("nome", "{{quem}}", true),
			{Key: "anexo", Type: collection.FieldFile, FileID: "f1", Enabled: true},
			{Key: "desligado", Type: collection.FieldFile, FileID: "f1"},
		}},
		Vars:  Vars{"quem": "ana"},
		Files: map[string]File{"f1": {Name: "foto.png", ContentType: "image/png", Content: []byte("PNG")}},
	})
	if resp.Error != "" {
		t.Fatalf("erro inesperado: %s", resp.Error)
	}
	if ct := got.header.Get("Content-Type"); !strings.HasPrefix(ct, "multipart/form-data; boundary=") {
		t.Fatalf("Content-Type = %q", ct)
	}

	_, params, err := mime.ParseMediaType(ct(got))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]string{}
	names := map[string]string{}
	mr := multipart.NewReader(strings.NewReader(got.body), params["boundary"])
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(p)
		if err != nil {
			t.Fatal(err)
		}
		parts[p.FormName()] = string(content)
		names[p.FormName()] = p.FileName()
		if p.FormName() == "anexo" && p.Header.Get("Content-Type") != "image/png" {
			t.Errorf("a parte de arquivo perdeu o Content-Type: %q", p.Header.Get("Content-Type"))
		}
	}

	if parts["nome"] != "ana" {
		t.Errorf("campo de texto = %q, quer ana (variável expandida)", parts["nome"])
	}
	if parts["anexo"] != "PNG" || names["anexo"] != "foto.png" {
		t.Errorf("campo de arquivo = %q, filename %q", parts["anexo"], names["anexo"])
	}
	if _, ok := parts["desligado"]; ok {
		t.Error("campo desligado não deveria ter sido enviado")
	}
}

// ct devolve o Content-Type que o servidor de teste recebeu.
func ct(c captured) string { return c.header.Get("Content-Type") }

func TestRunMultipartWithEmptyFileField(t *testing.T) {
	resp := New().Run(context.Background(), Spec{
		Method: "POST", URL: "http://localhost:1",
		Body: collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{
			{Key: "anexo", Type: collection.FieldFile, Enabled: true},
		}},
	})
	if !strings.Contains(resp.Error, "anexo") {
		t.Errorf("o erro deveria citar o campo sem arquivo, veio %q", resp.Error)
	}
}

func TestRunQueryListDoesNotDuplicateURL(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)

	// A interface espelha URL e lista, então o mesmo par chega pelos dois lados.
	resp := New().Run(context.Background(), Spec{
		Method: "GET", URL: srv.URL + "/x?a=1&sozinho=z",
		Query: []shared.KeyValue{kv("a", "1", true)},
	})
	if resp.Error != "" {
		t.Fatal(resp.Error)
	}
	if got.query != "a=1&sozinho=z" {
		t.Errorf("query = %q, quer a=1&sozinho=z", got.query)
	}

	// Repetir a chave na lista continua valendo: são valores diferentes do mesmo campo.
	resp = New().Run(context.Background(), Spec{
		Method: "GET", URL: srv.URL + "/x?tag=antigo",
		Query: []shared.KeyValue{kv("tag", "a", true), kv("tag", "b", true)},
	})
	if resp.Error != "" {
		t.Fatal(resp.Error)
	}
	if got.query != "tag=a&tag=b" {
		t.Errorf("query = %q, quer tag=a&tag=b", got.query)
	}
}

func TestNetworkDescribesConnection(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)

	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL})
	if resp.Error != "" {
		t.Fatalf("erro inesperado: %s", resp.Error)
	}
	if resp.Network == nil {
		t.Fatal("a resposta deveria descrever a conexão")
	}
	if resp.Network.HTTPVersion != "HTTP/1.1" {
		t.Errorf("versão = %q, quer HTTP/1.1", resp.Network.HTTPVersion)
	}
	if resp.Network.RemoteAddress != strings.TrimPrefix(srv.URL, "http://") {
		t.Errorf("endereço remoto = %q, quer %q", resp.Network.RemoteAddress, srv.URL)
	}
	if resp.Network.LocalAddress == "" {
		t.Error("o endereço local deveria estar preenchido")
	}
	// Sem TLS não há o que contar sobre certificado nenhum.
	if resp.Network.TLSVersion != "" || resp.Network.CertificateCN != "" {
		t.Errorf("conexão em texto claro não tem TLS: %+v", resp.Network)
	}
}

func TestNetworkDescribesTLSAndCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)

	// O certificado do httptest é autoassinado, como o de tantos ambientes
	// internos onde esta tela é usada.
	resp := New().Run(context.Background(), Spec{
		Method: "GET", URL: srv.URL, Options: Options{SkipTLSVerify: true},
	})
	if resp.Error != "" {
		t.Fatalf("erro inesperado: %s", resp.Error)
	}
	netInfo := resp.Network
	if netInfo == nil || !strings.HasPrefix(netInfo.TLSVersion, "TLS") {
		t.Fatalf("versão do TLS = %+v", netInfo)
	}
	if !strings.Contains(netInfo.TLSCipher, "TLS_") {
		t.Errorf("cifra = %q", netInfo.TLSCipher)
	}
	if netInfo.CertificateCN == "" || netInfo.IssuerCN == "" || netInfo.CertExpiresAt.IsZero() {
		t.Errorf("o certificado deveria vir descrito: %+v", netInfo)
	}
}

// O retrato é o da conexão por onde a resposta veio. Num redirecionamento de
// https para http, o TLS de quem redirecionou não pode aparecer na resposta
// que chegou em texto claro; e se o salto seguinte nem conecta, o endereço do
// anterior não é o de quem falhou.
func TestNetworkResetsOnEachHop(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("fim"))
	}))
	t.Cleanup(plain.Close)
	var target atomic.Value
	target.Store(plain.URL)
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.Load().(string), http.StatusFound)
	}))
	t.Cleanup(secure.Close)
	opts := Options{SkipTLSVerify: true, FollowRedirects: true}

	resp := New().Run(context.Background(), Spec{Method: "GET", URL: secure.URL, Options: opts})
	if resp.Error != "" || resp.Body != "fim" || resp.Network == nil {
		t.Fatalf("corpo %q, erro %q, rede %+v", resp.Body, resp.Error, resp.Network)
	}
	if n := resp.Network; n.TLSVersion != "" || n.CertificateCN != "" || n.RemoteAddress != strings.TrimPrefix(plain.URL, "http://") {
		t.Errorf("a resposta veio em texto claro, de %s: rede = %+v", plain.URL, *n)
	}

	// O segundo salto não conecta: não há conexão dele para descrever.
	target.Store("http://127.0.0.1:1")
	resp = New().Run(context.Background(), Spec{Method: "GET", URL: secure.URL, Options: opts})
	if resp.Error == "" {
		t.Fatal("a execução deveria ter falhado no segundo salto")
	}
	if n := resp.Network; n != nil && (n.RemoteAddress != "" || n.TLSVersion != "") {
		t.Errorf("a falha foi no segundo salto, e a rede descreve o primeiro: %+v", *n)
	}
}

func TestNetworkSurvivesNetworkFailure(t *testing.T) {
	// Porta fechada: a resposta é um erro, mas a URL já foi resolvida e o que
	// se sabe da tentativa continua valendo para quem está depurando.
	resp := New().Run(context.Background(), Spec{Method: "GET", URL: "http://127.0.0.1:1"})
	if resp.Error == "" {
		t.Fatal("a execução deveria ter falhado")
	}
	if resp.Network != nil && resp.Network.HTTPVersion != "" {
		t.Errorf("sem resposta não há versão de protocolo: %+v", resp.Network)
	}
}

// Uma resposta que passa do limite é cortada para caber na memória. O corte
// precisa vir marcado — senão um JSON pela metade parece defeito do servidor —
// e não pode partir um caractere, o que faria o texto todo virar binário.
func TestRunMarksTruncatedResponse(t *testing.T) {
	// O "é" ocupa dois bytes e cai exatamente em cima do limite.
	body := strings.Repeat("a", maxBodyBytes-1) + "é" + strings.Repeat("b", 100)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()

	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL})
	if resp.Error != "" {
		t.Fatalf("erro inesperado: %s", resp.Error)
	}
	if !resp.BodyTruncated {
		t.Error("a resposta cortada deveria vir marcada")
	}
	if resp.BodyBase64 || resp.BodyCharset != "" {
		t.Errorf("o corte não deveria mudar a leitura do texto: base64=%v charset=%q",
			resp.BodyBase64, resp.BodyCharset)
	}
	if len(resp.Body) != maxBodyBytes-1 || resp.Size != maxBodyBytes-1 {
		t.Errorf("corpo = %d bytes, tamanho = %d, quer %d nos dois", len(resp.Body), resp.Size, maxBodyBytes-1)
	}
}

func TestRunResponseAtLimitIsNotTruncated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("a", maxBodyBytes))
	}))
	defer srv.Close()

	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL})
	if resp.BodyTruncated || len(resp.Body) != maxBodyBytes {
		t.Errorf("truncada = %v, corpo = %d bytes", resp.BodyTruncated, len(resp.Body))
	}
}

// O User-Agent padrão é o que o binário definir na subida; sem isso, "resqui"
// sem versão. Um header escrito pela pessoa continua valendo por cima.
func TestDefaultUserAgentFollowsConfiguration(t *testing.T) {
	t.Cleanup(func() { SetUserAgent("") })
	var received []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = append(received, r.Header.Get("User-Agent"))
	}))
	t.Cleanup(srv.Close)

	send := func(headers []shared.KeyValue) {
		t.Helper()
		resp := New().Run(context.Background(), Spec{Method: http.MethodGet, URL: srv.URL, Headers: headers})
		if resp.Error != "" {
			t.Fatalf("executar: %s", resp.Error)
		}
	}
	if UserAgent() != "resqui" {
		t.Fatalf("padrão sem versão = %q, quer resqui", UserAgent())
	}
	SetUserAgent("resqui/2.3.4")
	send(nil)
	send([]shared.KeyValue{{Key: "User-Agent", Value: "meu-agente", Enabled: true}})
	SetUserAgent("  ")
	send(nil)
	if strings.Join(received, ",") != "resqui/2.3.4,meu-agente,resqui" {
		t.Errorf("User-Agents recebidos = %v", received)
	}
}
