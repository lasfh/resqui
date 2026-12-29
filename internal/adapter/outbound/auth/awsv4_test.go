package auth

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// Credenciais e instante da suíte oficial aws-sig-v4-test-suite. São públicas
// e só servem para teste.
var (
	suiteCreds = awsCreds{AccessKey: "AKIDEXAMPLE", SecretKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"}
	suiteTime  = time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC)
)

// emptyHash é o SHA-256 da sequência vazia.
const emptyHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// TestAWSv4GetVanillaStepByStep confere cada etapa do caso get-vanilla da
// suíte oficial: requisição canônica, string para assinar e header.
func TestAWSv4GetVanillaStepByStep(t *testing.T) {
	r := awsRequest{Method: "GET", Path: "/", Headers: []pair{
		{"Host", "example.amazonaws.com"}, {"X-Amz-Date", "20150830T123600Z"},
	}}
	canonical, signed := awsCanonicalRequest(r, false, sha256Hex(nil), nil)
	wantCanonical := "GET\n/\n\nhost:example.amazonaws.com\nx-amz-date:20150830T123600Z\n\nhost;x-amz-date\n" + emptyHash
	if canonical != wantCanonical {
		t.Fatalf("canônica =\n%q\nquer\n%q", canonical, wantCanonical)
	}
	if signed != "host;x-amz-date" {
		t.Fatalf("assinados = %q", signed)
	}
	sts := awsStringToSign(suiteTime, "us-east-1", "service", canonical)
	wantSTS := "AWS4-HMAC-SHA256\n20150830T123600Z\n20150830/us-east-1/service/aws4_request\n" +
		"bb579772317eb040ac9ed261061d46c1f17a8133879d6129b6e1c25292927e63"
	if sts != wantSTS {
		t.Fatalf("string para assinar =\n%q\nquer\n%q", sts, wantSTS)
	}
	authz := awsAuthorization(r, suiteCreds, suiteTime, "us-east-1", "service", sha256Hex(nil), nil)
	want := "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, " +
		"SignedHeaders=host;x-amz-date, Signature=5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"
	if authz != want {
		t.Fatalf("Authorization =\n%s\nquer\n%s", authz, want)
	}
}

// TestAWSv4OfficialSuite reproduz 22 casos da aws-sig-v4-test-suite. Todos
// assinam todos os headers dados; o corpo, quando há, é o do arquivo .req.
func TestAWSv4OfficialSuite(t *testing.T) {
	base := []pair{{"Host", "example.amazonaws.com"}, {"X-Amz-Date", "20150830T123600Z"}}
	with := func(extra ...pair) []pair { return append(append([]pair{}, extra...), base...) }
	// Token do arquivo post-sts-header-before.req.
	token := "AQoDYXdzEPT//////////wEXAMPLEtc764bNrC9SAPBSM22wDOk4x4HIZ8j4FZTwdQWLWsKWHGBuFqwAeMicRXmxfpSPfIeoIYRqTflfKD8YUuwthAx7mSEI/qkPpKPi/kMcGdQrmGdeehM4IC1NtBmUpp2wUE8phUZampKsburEDy0KPkyQDYwT7WZ0wq5VSXDvp75YU9HFvlRd8Tx6q6fE8YQcHNVXAkiY9q6d+xo0rKwT38xVqr7ZD0u0iPPkUL64lIZbqBAz+scqKmlzm8FDrypNC9Yjc8fPOLn9FX9KSYvKTr4rvx3iSIlTJabIQwj2ICCR/oLxBA=="
	cases := []struct {
		name string
		r    awsRequest
		body string
		sig  string
	}{
		{"get-vanilla", awsRequest{Method: "GET", Path: "/", Headers: base}, "",
			"5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"},
		{"get-vanilla-query-order-key-case", awsRequest{Method: "GET", Path: "/", RawQuery: "Param2=value2&Param1=value1", Headers: base}, "",
			"b97d918cfa904a5beff61c982a1b6f458b799221646efd99d3219ec94cdf2500"},
		{"get-vanilla-empty-query-key", awsRequest{Method: "GET", Path: "/", RawQuery: "Param1=value1", Headers: base}, "",
			"a67d582fa61cc504c4bae71f336f98b97f1ea3c7a6bfe1b6e45aec72011b9aeb"},
		{"get-unreserved", awsRequest{Method: "GET", Path: "/-._~0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz", Headers: base}, "",
			"07ef7494c76fa4850883e2b006601f940f8a34d404d0cfa977f52a65bbf5f24f"},
		// Na suíte o caminho vai CRU na linha da requisição; a canônica o
		// codifica uma vez.
		{"get-utf8", awsRequest{Method: "GET", Path: "/ሴ", Headers: base}, "",
			"8318018e0b0f223aa2bbf98705b62bb787dc9c0e678f255a891fd03141be5d85"},
		{"normalize-path/get-space", awsRequest{Method: "GET", Path: "/example space/", Headers: base}, "",
			"652487583200325589f1fba4c7e578f72c47cb61beeca81406b39ddec1366741"},
		{"normalize-path/get-relative", awsRequest{Method: "GET", Path: "/example/..", Headers: base}, "",
			"5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"},
		{"normalize-path/get-relative-relative", awsRequest{Method: "GET", Path: "/example1/example2/../..", Headers: base}, "",
			"5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"},
		{"normalize-path/get-slash", awsRequest{Method: "GET", Path: "//", Headers: base}, "",
			"5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"},
		{"normalize-path/get-slash-dot-slash", awsRequest{Method: "GET", Path: "/./", Headers: base}, "",
			"5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"},
		{"normalize-path/get-slash-pointless-dot", awsRequest{Method: "GET", Path: "/./example", Headers: base}, "",
			"ef75d96142cf21edca26f06005da7988e4f8dc83a165a80865db7089db637ec5"},
		{"normalize-path/get-slashes", awsRequest{Method: "GET", Path: "//example//", Headers: base}, "",
			"9a624bd73a37c9a373b5312afbebe7a714a789de108f0bdfe846570885f57e84"},
		{"get-header-key-duplicate", awsRequest{Method: "GET", Path: "/", Headers: []pair{
			{"Host", "example.amazonaws.com"}, {"My-Header1", "value2"}, {"My-Header1", "value2"},
			{"My-Header1", "value1"}, {"X-Amz-Date", "20150830T123600Z"}}}, "",
			"c9d5ea9f3f72853aea855b47ea873832890dbdd183b4468f858259531a5138ea"},
		{"get-header-value-order", awsRequest{Method: "GET", Path: "/", Headers: []pair{
			{"Host", "example.amazonaws.com"}, {"My-Header1", "value4"}, {"My-Header1", "value1"},
			{"My-Header1", "value3"}, {"My-Header1", "value2"}, {"X-Amz-Date", "20150830T123600Z"}}}, "",
			"08c7e5a9acfcfeb3ab6b2185e75ce8b1deb5e634ec47601a50643f830c755c01"},
		{"get-header-value-trim", awsRequest{Method: "GET", Path: "/", Headers: []pair{
			{"Host", "example.amazonaws.com"}, {"My-Header1", " value1"}, {"My-Header2", ` "a   b   c"`},
			{"X-Amz-Date", "20150830T123600Z"}}}, "",
			"acc3ed3afb60bb290fc8d2dd0098b9911fcaa05412b367055dee359757a9c736"},
		{"post-vanilla", awsRequest{Method: "POST", Path: "/", Headers: base}, "",
			"5da7c1a2acd57cee7505fc6676e4e544621c30862966e37dddb68e92efbe5d6b"},
		{"post-vanilla-query", awsRequest{Method: "POST", Path: "/", RawQuery: "Param1=value1", Headers: base}, "",
			"28038455d6de14eafc1f9222cf5aa6f1a96197d7deb8263271d420d138af7f11"},
		{"post-header-key-sort", awsRequest{Method: "POST", Path: "/", Headers: with(pair{"My-Header1", "value1"})}, "",
			"c5410059b04c1ee005303aed430f6e6645f61f4dc9e1461ec8f8916fdf18852c"},
		{"post-header-value-case", awsRequest{Method: "POST", Path: "/", Headers: with(pair{"My-Header1", "VALUE1"})}, "",
			"cdbc9802e29d2942e5e10b5bccfdd67c5f22c7c4e8ae67b53629efa58b974b7d"},
		{"post-x-www-form-urlencoded", awsRequest{Method: "POST", Path: "/",
			Headers: with(pair{"Content-Type", "application/x-www-form-urlencoded"})}, "Param1=value1",
			"ff11897932ad3f4e8b18135d722051e5ac45fc38421b1da7b9d196a0fe09473a"},
		{"post-x-www-form-urlencoded-parameters", awsRequest{Method: "POST", Path: "/",
			Headers: with(pair{"Content-Type", "application/x-www-form-urlencoded; charset=utf8"})}, "Param1=value1",
			"1a72ec8f64bd914b0e42e42607c7fbce7fb2c7465f63e3092b3b0d39fa77a6fe"},
		{"post-sts-header-before (token assinado)", awsRequest{Method: "POST", Path: "/",
			Headers: with(pair{"X-Amz-Security-Token", token})}, "",
			"85d96828115b5dc0cfc3bd16ad9e210dd772bbebba041836c64533a82be05ead"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			canonical, _ := awsCanonicalRequest(c.r, false, sha256Hex([]byte(c.body)), nil)
			got := awsSignature(suiteCreds, suiteTime, "us-east-1", "service", canonical)
			if got != c.sig {
				t.Errorf("assinatura = %s\n          quer %s\ncanônica:\n%s", got, c.sig, canonical)
			}
		})
	}
}

// TestAWSv4IAMExample é o exemplo ListUsers da documentação da AWS ("Create a
// signed AWS API request"): chave de assinatura, hash da canônica e assinatura.
func TestAWSv4IAMExample(t *testing.T) {
	key := awsSigningKey(suiteCreds.SecretKey, suiteTime, "us-east-1", "iam")
	if got, want := hex.EncodeToString(key), "c4afb1cc5771d871763a393e44b703571b55cc28424d1a5e86da6ed3c154a4b9"; got != want {
		t.Errorf("chave de assinatura = %s, quer %s", got, want)
	}
	r := awsRequest{Method: "GET", Path: "/", RawQuery: "Action=ListUsers&Version=2010-05-08", Headers: []pair{
		{"Content-Type", "application/x-www-form-urlencoded; charset=utf-8"},
		{"Host", "iam.amazonaws.com"}, {"X-Amz-Date", "20150830T123600Z"},
	}}
	canonical, _ := awsCanonicalRequest(r, false, sha256Hex(nil), nil)
	if got, want := sha256Hex([]byte(canonical)), "f536975d06c0309214f805bb90ccff089219ecd68b2577efef23edd43b7e1a59"; got != want {
		t.Errorf("hash da canônica = %s, quer %s", got, want)
	}
	if got, want := awsSignature(suiteCreds, suiteTime, "us-east-1", "iam", canonical), "5d672d79c15b13162d9279b0855cfba6789a8edb4c82c400e06b5924a6f2b5d7"; got != want {
		t.Errorf("assinatura = %s, quer %s", got, want)
	}
}

// TestAWSv4S3Examples reproduz os exemplos da documentação do S3: "Signature
// Calculations for the Authorization Header: Transferring Payload in a Single
// Chunk" e "Authenticating Requests: Using Query Parameters". Repare que o
// segredo do S3 tem "/" onde o da suíte tem "+".
func TestAWSv4S3Examples(t *testing.T) {
	creds := awsCreds{AccessKey: "AKIAIOSFODNN7EXAMPLE", SecretKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"}
	now := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	host := pair{"Host", "examplebucket.s3.amazonaws.com"}
	date := pair{"x-amz-date", "20130524T000000Z"}

	body := []byte("Welcome to Amazon S3.")
	bodyHash := sha256Hex(body)
	if want := "44ce7dd67c959e0d3524ffac1771dfbba87d2b6b4b4e99e42034a8b803f8b072"; bodyHash != want {
		t.Fatalf("hash do corpo = %s, quer %s", bodyHash, want)
	}
	cases := []struct {
		name string
		r    awsRequest
		hash string
		want string
	}{
		// O Range é assinado NO VETOR; a regra de produção não o assina (a
		// função pura aceita a lista de headers, e é isso que se confere aqui).
		{"GET Object com Range", awsRequest{Method: "GET", Path: "/test.txt", Headers: []pair{
			host, {"Range", "bytes=0-9"}, {"x-amz-content-sha256", emptyHash}, date}}, emptyHash,
			"AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request, SignedHeaders=host;range;x-amz-content-sha256;x-amz-date, Signature=f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"},
		// O caminho na rede é /test%24file.text: no S3 ele entra na canônica
		// como está.
		{"PUT Object", awsRequest{Method: "PUT", Path: "/test%24file.text", Headers: []pair{
			{"Date", "Fri, 24 May 2013 00:00:00 GMT"}, host, {"x-amz-content-sha256", bodyHash}, date,
			{"x-amz-storage-class", "REDUCED_REDUNDANCY"}}}, bodyHash,
			"AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request, SignedHeaders=date;host;x-amz-content-sha256;x-amz-date;x-amz-storage-class, Signature=98ad721746da40c64f1a55b78f14c238d841ea1380cd77a1b5971af0ece108bd"},
		{"GET Bucket Lifecycle (?lifecycle sem valor)", awsRequest{Method: "GET", Path: "/", RawQuery: "lifecycle", Headers: []pair{
			host, {"x-amz-content-sha256", emptyHash}, date}}, emptyHash,
			"AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request, SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=fea454ca298b7da1c68078a5d1bdbfbbe0d65c699e0f91ac7a200a0136783543"},
		{"GET Bucket (List Objects)", awsRequest{Method: "GET", Path: "/", RawQuery: "max-keys=2&prefix=J", Headers: []pair{
			host, {"x-amz-content-sha256", emptyHash}, date}}, emptyHash,
			"AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request, SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := awsAuthorization(c.r, creds, now, "us-east-1", "s3", c.hash, nil); got != c.want {
				canonical, _ := awsCanonicalRequest(c.r, true, c.hash, nil)
				t.Errorf("Authorization =\n%s\nquer\n%s\ncanônica:\n%s", got, c.want, canonical)
			}
		})
	}

	t.Run("URL pré-assinada", func(t *testing.T) {
		r := awsRequest{Method: "GET", Path: "/test.txt", Headers: []pair{host}}
		q := awsPresign(r, creds, now, "us-east-1", "s3", "86400", awsUnsignedPayload, nil)
		want := "X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=AKIAIOSFODNN7EXAMPLE%2F20130524%2Fus-east-1%2Fs3%2Faws4_request" +
			"&X-Amz-Date=20130524T000000Z&X-Amz-Expires=86400&X-Amz-SignedHeaders=host" +
			"&X-Amz-Signature=aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404"
		if q != want {
			t.Errorf("query =\n%s\nquer\n%s", q, want)
		}
	})
}

// TestAWSv4DoubleEncoding mostra a diferença que derruba implementações: o
// mesmo caminho de rede dá canônicas diferentes dentro e fora do S3. Os dois
// primeiros valores conferem com aws-sdk-go-v2; a normalização segue a suíte
// oficial, que o SDK de Go não aplica.
func TestAWSv4DoubleEncoding(t *testing.T) {
	for _, c := range []struct{ wire, nonS3, s3 string }{
		{"/pasta%20um/arquivo%2Bmais", "/pasta%2520um/arquivo%252Bmais", "/pasta%20um/arquivo%2Bmais"},
		{"/a/../b//c/", "/b/c/", "/a/../b//c/"},
		{"/documentos%20e%20notas/a%2Fb/../x//y", "/documentos%2520e%2520notas/x/y", "/documentos%20e%20notas/a%2Fb/../x//y"},
		{"", "/", "/"},
	} {
		if got := awsCanonicalURI(c.wire, false); got != c.nonS3 {
			t.Errorf("fora do S3: %q → %q, quer %q", c.wire, got, c.nonS3)
		}
		if got := awsCanonicalURI(c.wire, true); got != c.s3 {
			t.Errorf("no S3: %q → %q, quer %q", c.wire, got, c.s3)
		}
	}
	// O caminho de rede é o que o Go escreve na linha da requisição.
	u, _ := url.Parse("https://exemplo.amazonaws.com/documentos%20e%20notas/a%2Fb/../x//y")
	if wire := u.EscapedPath(); wire != "/documentos%20e%20notas/a%2Fb/../x//y" {
		t.Fatalf("caminho de rede inesperado: %s", wire)
	}
	// Query: "+" na rede é espaço e vira %20; "~" passa; "*" vira %2A; a
	// repetição entra toda, ordenada pelo valor; sem valor vira "c=".
	if got, want := awsCanonicalQuery("b=x+y&a=~*&a=%7E&c"), "a=~&a=~%2A&b=x%20y&c="; got != want {
		t.Errorf("query canônica: %s, quer %s", got, want)
	}
	if strings.Contains(awsCanonicalQuery("k=a/b"), "/") {
		t.Error("barra na query tem de virar %2F")
	}
}

// awsField extrai um campo (Credential, SignedHeaders, Signature) do header.
func awsField(authz, field string) string {
	_, rest, ok := strings.Cut(authz, field+"=")
	if !ok {
		return ""
	}
	value, _, _ := strings.Cut(rest, ",")
	return strings.TrimSpace(value)
}

// verifyAWS refaz, do lado do servidor, a assinatura de uma requisição
// recebida, assinando exatamente os headers que o cliente listou. Entende as
// duas formas: header Authorization e URL pré-assinada.
func verifyAWS(r *http.Request, body []byte, c awsCreds) (received, recomputed string) {
	req := awsRequest{Method: r.Method, Path: r.URL.EscapedPath(), RawQuery: r.URL.RawQuery, Headers: []pair{{"host", r.Host}}}
	for name, values := range r.Header {
		for _, v := range values {
			req.Headers = append(req.Headers, pair{name, v})
		}
	}
	authz := r.Header.Get("Authorization")
	q := r.URL.Query()
	list, credential, when := awsField(authz, "SignedHeaders"), awsField(authz, "Credential"), r.Header.Get("X-Amz-Date")
	received = awsField(authz, "Signature")
	hash := sha256Hex(body)
	if h := r.Header.Get("X-Amz-Content-Sha256"); h != "" {
		hash = h
	}
	if authz == "" {
		list, credential, when = q.Get("X-Amz-SignedHeaders"), q.Get("X-Amz-Credential"), q.Get("X-Amz-Date")
		received = q.Get("X-Amz-Signature")
		req.RawQuery = removePairs(req.RawQuery, "X-Amz-Signature")
	}
	signed := strings.Split(list, ";")
	cred := strings.Split(credential, "/") // chave/data/região/serviço/aws4_request
	if len(cred) != 5 {
		return received, "credencial ilegível"
	}
	if authz == "" && cred[3] == "s3" {
		hash = awsUnsignedPayload
	}
	t, _ := time.Parse(awsDateTime, when)
	canonical, _ := awsCanonicalRequest(req, cred[3] == "s3", hash, func(n string) bool { return slices.Contains(signed, n) })
	c.AccessKey = cred[0]
	return received, awsSignature(c, t, cred[2], cred[3], canonical)
}

// awsServer guarda a última requisição e o veredito da assinatura dela.
type awsServer struct {
	creds                awsCreds
	seen                 *http.Request
	host                 string
	received, recomputed string
}

func (s *awsServer) ServeHTTP(_ http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.seen, s.host = r, r.Host
	s.received, s.recomputed = verifyAWS(r, body, s.creds)
}

func (s *awsServer) valid() bool { return s.received != "" && s.received == s.recomputed }

var awsParams = Params{"accessKey": "AKIDEXAMPLE", "secretKey": "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"}

func withParams(base Params, extra ...string) Params {
	p := Params{}
	for k, v := range base {
		p[k] = v
	}
	for i := 0; i < len(extra); i += 2 {
		p[extra[i]] = extra[i+1]
	}
	return p
}

// TestAWSv4OverNetwork assina uma requisição de verdade e deixa um servidor refazer
// a conta a partir do que recebeu: caminho com espaço e acento codificados,
// query fora de ordem e repetida, corpo, token de sessão.
func TestAWSv4OverNetwork(t *testing.T) {
	s := &awsServer{creds: awsCreds{SecretKey: awsParams["secretKey"]}}
	srv := httptest.NewServer(s)
	defer srv.Close()

	sch := newScheme(t, KindAWSv4, withParams(awsParams, "region", "sa-east-1", "sessionToken", "token/de+sessao=="), Options{})
	body := []byte(`{"nome":"João"}`)
	req, _ := http.NewRequest("POST", srv.URL+"/pasta%20com%20espa%C3%A7o/a+b?z=1&a=x+y&a=%7E", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "resqui/1.0")
	// O que o esquema possui sai antes de assinar, venha de onde vier.
	req.Header.Set("Authorization", "Bearer escrito-a-mao")
	req.Header.Set("X-Amz-Security-Token", "token-velho")
	req.Header.Set("X-Amz-Date", "19990101T000000Z")
	if err := sch.Sign(req); err != nil {
		t.Fatal(err)
	}
	resp, err := (&http.Client{Transport: testTransport(t)}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	if !s.valid() {
		t.Fatalf("o servidor refez %s, veio %s", s.recomputed, s.received)
	}
	authz := s.seen.Header.Get("Authorization")
	if got, want := awsField(authz, "SignedHeaders"), "content-type;host;x-amz-content-sha256;x-amz-date;x-amz-security-token"; got != want {
		t.Errorf("SignedHeaders = %s, quer %s", got, want)
	}
	if !strings.Contains(authz, "/sa-east-1/execute-api/aws4_request") {
		t.Errorf("escopo inesperado: %s", authz)
	}
	if got := s.seen.Header.Get("X-Amz-Security-Token"); got != "token/de+sessao==" {
		t.Errorf("X-Amz-Security-Token = %q", got)
	}
	if got := s.seen.URL.RawQuery; got != "z=1&a=x+y&a=%7E" {
		t.Errorf("a query foi reescrita: %s", got)
	}
	// Accept-Encoding e Content-Length são postos pelo transporte DEPOIS da
	// assinatura: chegam ao servidor sem estar em SignedHeaders, e isso é
	// válido.
	if s.seen.Header.Get("Accept-Encoding") == "" {
		t.Error("esperava o Accept-Encoding automático do transporte")
	}
}

// TestAWSv4DefaultPort: com a porta padrão escrita na URL, o que chega ao
// servidor no header Host e o que foi assinado têm de ser a mesma coisa.
func TestAWSv4DefaultPort(t *testing.T) {
	s := &awsServer{creds: awsCreds{SecretKey: awsParams["secretKey"]}}
	srv := httptest.NewServer(s)
	defer srv.Close()
	// Todo destino cai no servidor de teste, seja qual for o host da URL.
	tr := &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}}
	defer tr.CloseIdleConnections()
	cli := &http.Client{Transport: tr}

	// Sem o esquema, o Go manda a porta padrão que estiver escrita na URL.
	req, _ := http.NewRequest("GET", "http://exemplo.interno:80/x", nil)
	resp, err := cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if s.host != "exemplo.interno:80" {
		t.Fatalf("o Go deixou de mandar a porta padrão explícita no Host (mandou %q): rever awsHost", s.host)
	}

	// Com ele, a porta sai do Host e da assinatura.
	req, _ = http.NewRequest("GET", "http://exemplo.interno:80/x", nil)
	if err := newScheme(t, KindAWSv4, awsParams, Options{}).Sign(req); err != nil {
		t.Fatal(err)
	}
	resp, err = cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if s.host != "exemplo.interno" || !s.valid() {
		t.Errorf("Host = %q, assinatura recebida %s, refeita %s", s.host, s.received, s.recomputed)
	}

	// Porta que não é a padrão fica; Host sobrescrito é o que se assina.
	for _, c := range []struct{ target, host, want string }{
		{"https://exemplo.interno:8443/x", "", "exemplo.interno:8443"},
		{"https://exemplo.interno:443/x", "", "exemplo.interno"},
		{"https://[::1]:443/x", "", "[::1]"},
		{"https://exemplo.interno/x", "outro.interno:443", "outro.interno"},
	} {
		req, _ := http.NewRequest("GET", c.target, nil)
		req.Host = c.host
		if got := awsHost(req); got != c.want {
			t.Errorf("awsHost(%s, Host=%q) = %q, quer %q", c.target, c.host, got, c.want)
		}
	}
}

// TestAWSv4ViaAPI aciona os vetores oficiais por uma *http.Request, com os
// parâmetros do Postman.
func TestAWSv4ViaAPI(t *testing.T) {
	opts := Options{Now: func() time.Time { return suiteTime }}
	sch := newScheme(t, KindAWSv4, withParams(awsParams, "region", "us-east-1", "service", "service"), opts)
	for _, c := range []struct{ name, method, target, sig string }{
		{"get-vanilla", "GET", "https://example.amazonaws.com/", "5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"},
		{"post-vanilla", "POST", "https://example.amazonaws.com/", "5da7c1a2acd57cee7505fc6676e4e544621c30862966e37dddb68e92efbe5d6b"},
		{"get-vanilla-query-order-key-case", "GET", "https://example.amazonaws.com/?Param2=value2&Param1=value1", "b97d918cfa904a5beff61c982a1b6f458b799221646efd99d3219ec94cdf2500"},
		{"porta padrão explícita sai do host assinado", "GET", "https://example.amazonaws.com:443/", "5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"},
	} {
		req, _ := http.NewRequest(c.method, c.target, nil)
		// Nenhum destes é assinado: proxies e o próprio transporte os mexem.
		req.Header.Set("User-Agent", "resqui/1.0")
		req.Header.Set("Range", "bytes=0-9")
		req.Header.Set("Content-Length", "999")
		req.Header.Set("Host", "ignorado.example")
		if err := sch.Sign(req); err != nil {
			t.Fatal(err)
		}
		want := "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, SignedHeaders=host;x-amz-date, Signature=" + c.sig
		if got := req.Header.Get("Authorization"); got != want {
			t.Errorf("%s:\n got %s\nquer %s", c.name, got, want)
		}
		if req.Header.Get("X-Amz-Date") != "20150830T123600Z" || req.Host != "example.amazonaws.com" {
			t.Errorf("%s: X-Amz-Date = %q, Host = %q", c.name, req.Header.Get("X-Amz-Date"), req.Host)
		}
	}

	// URL pré-assinada do exemplo do S3 — e assinar de novo dá na mesma.
	s3 := newScheme(t, KindAWSv4, Params{"accessKey": "AKIAIOSFODNN7EXAMPLE", "secretKey": "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		"region": "us-east-1", "service": "s3", "addAuthDataToQuery": "true"},
		Options{Now: func() time.Time { return time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC) }})
	req, _ := http.NewRequest("GET", "https://examplebucket.s3.amazonaws.com/test.txt", nil)
	req.Header.Set("Authorization", "Bearer escrito-a-mao")
	want := "https://examplebucket.s3.amazonaws.com/test.txt?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=AKIAIOSFODNN7EXAMPLE%2F20130524%2Fus-east-1%2Fs3%2Faws4_request&X-Amz-Date=20130524T000000Z&X-Amz-Expires=86400&X-Amz-SignedHeaders=host&X-Amz-Signature=aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404"
	for range 2 {
		if err := s3.Sign(req); err != nil {
			t.Fatal(err)
		}
		if got := req.URL.String(); got != want {
			t.Errorf("URL pré-assinada:\n got %s\nquer %s", got, want)
		}
	}
	if req.Header.Get("Authorization") != "" {
		t.Error("URL pré-assinada não leva Authorization")
	}
}

// TestAWSv4PresignedOverNetwork: a query do usuário fica como ele escreveu, o
// X-Amz-Expires dele é respeitado e o token de sessão entra assinado.
func TestAWSv4PresignedOverNetwork(t *testing.T) {
	s := &awsServer{creds: awsCreds{SecretKey: awsParams["secretKey"]}}
	srv := httptest.NewServer(s)
	defer srv.Close()
	cli := &http.Client{Transport: testTransport(t)}

	for _, c := range []struct{ name, service, query, userExpires, wantExpires string }{
		{"execute-api com corpo", "execute-api", "b=2&a=1&flag", "", "86400"},
		{"s3 com expiração do usuário", "s3", "prefix=a%2Fb", "&X-Amz-Expires=300", "300"},
	} {
		t.Run(c.name, func(t *testing.T) {
			sch := newScheme(t, KindAWSv4, withParams(awsParams, "service", c.service,
				"addAuthDataToQuery", "true", "sessionToken", "tok/sessao="), Options{})
			req, _ := http.NewRequest("PUT", srv.URL+"/obj%20um?"+c.query+c.userExpires, strings.NewReader("corpo"))
			if err := sch.Sign(req); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(req.URL.RawQuery, c.query+"&X-Amz-Algorithm=AWS4-HMAC-SHA256&") {
				t.Errorf("a query do usuário foi reescrita: %s", req.URL.RawQuery)
			}
			resp, err := cli.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if !s.valid() {
				t.Errorf("o servidor refez %s, veio %s", s.recomputed, s.received)
			}
			q := s.seen.URL.Query()
			if q.Get("X-Amz-Expires") != c.wantExpires || len(q["X-Amz-Expires"]) != 1 ||
				q.Get("X-Amz-Security-Token") != "tok/sessao=" || q.Get("X-Amz-SignedHeaders") != "host" {
				t.Errorf("parâmetros inesperados: %v", q)
			}
		})
	}
}

func TestAWSv4RequiresGetBody(t *testing.T) {
	sch := newScheme(t, KindAWSv4, awsParams, Options{})
	req, _ := http.NewRequest("POST", "https://example.amazonaws.com/", io.NopCloser(strings.NewReader("corpo")))
	if err := sch.Sign(req); !errors.Is(err, ErrBodyNotReplayable) {
		t.Errorf("erro = %v, quer ErrBodyNotReplayable", err)
	}
	if req.Header.Get("Authorization") != "" {
		t.Error("nada deveria ter sido assinado")
	}
}
