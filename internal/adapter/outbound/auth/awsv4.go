package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
)

// awsRequest é a requisição como o assinador a enxerga. Path é o caminho COMO
// VAI NA REDE (em Go, u.EscapedPath()), e não o caminho decodificado — é daí
// que sai a "dupla codificação" dos serviços que não são o S3.
type awsRequest struct {
	Method   string
	Path     string
	RawQuery string
	// Headers é lista, e não mapa, para manter a ordem dos valores repetidos.
	Headers []pair
}

// awsCreds são as credenciais; SessionToken fica vazio quando elas não são
// temporárias.
type awsCreds struct {
	AccessKey    string
	SecretKey    string
	SessionToken string
}

// awsUnsignedPayload é o literal que substitui o hash do corpo quando ele não
// entra na assinatura (URL pré-assinada do S3).
const awsUnsignedPayload = "UNSIGNED-PAYLOAD"

const (
	awsDateTime = "20060102T150405Z"
	awsDate     = "20060102"
)

// awsNormalizePath tira "." e ".." e junta barras repetidas (RFC 3986 §5.2.4
// mais a regra da AWS para "//"), preservando a barra final. A suíte oficial
// tem um diretório inteiro para isto; o SDK de Go não normaliza, e por isso
// não serve de árbitro.
func awsNormalizePath(p string) string {
	if p == "" {
		return "/"
	}
	trailing := strings.HasSuffix(p, "/")
	var stack []string
	for seg := range strings.SplitSeq(p, "/") {
		switch seg {
		case "", ".":
		case "..":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		default:
			stack = append(stack, seg)
		}
	}
	out := "/" + strings.Join(stack, "/")
	if trailing && out != "/" {
		out += "/"
	}
	return out
}

// awsCanonicalURI é a regra que mais derruba implementações. Fora do S3 o
// caminho da rede, que já vem codificado uma vez, é normalizado e codificado
// DE NOVO (`/pasta um/` vai na rede como `/pasta%20um/` e na canônica como
// `/pasta%2520um/`). No S3 ele entra exatamente como está na rede: a chave do
// objeto pode ter "//" e "..", e o serviço compara com uma codificação só.
func awsCanonicalURI(path string, s3 bool) string {
	if path == "" {
		return "/"
	}
	if s3 {
		return path
	}
	return encode(awsNormalizePath(path), true)
}

// awsCanonicalQuery decodifica cada nome e valor, recodifica no formato
// estrito ("/" vira %2F, espaço vira %20) e ordena por nome e depois por
// valor, já codificados. Parâmetro sem valor (`?lifecycle`) vira `lifecycle=`.
func awsCanonicalQuery(rawQuery string) string {
	var pairs [][2]string
	for _, p := range parseForm(rawQuery) {
		pairs = append(pairs, [2]string{percentEncode(p.name), percentEncode(p.value)})
	}
	slices.SortFunc(pairs, func(a, b [2]string) int {
		if c := strings.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return strings.Compare(a[1], b[1])
	})
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = p[0] + "=" + p[1]
	}
	return strings.Join(parts, "&")
}

// awsHeaders devolve o bloco canônico (cada linha termina em \n) e a lista
// SignedHeaders. include diz quais nomes entram; nil assina todos.
func awsHeaders(headers []pair, include func(name string) bool) (canonical, signed string) {
	values := map[string][]string{}
	var names []string
	for _, h := range headers {
		name := strings.ToLower(strings.TrimSpace(h.name))
		if include != nil && !include(name) {
			continue
		}
		if _, seen := values[name]; !seen {
			names = append(names, name)
		}
		// Espaços nas pontas saem e sequências internas viram um espaço só —
		// inclusive dentro de aspas, como no caso get-header-value-trim.
		values[name] = append(values[name], strings.Join(strings.Fields(h.value), " "))
	}
	slices.Sort(names)
	var b strings.Builder
	for _, n := range names {
		b.WriteString(n + ":" + strings.Join(values[n], ",") + "\n")
	}
	return b.String(), strings.Join(names, ";")
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// awsCanonicalRequest monta a requisição canônica. payloadHash é o hex do
// SHA-256 do corpo ou o literal UNSIGNED-PAYLOAD.
func awsCanonicalRequest(r awsRequest, s3 bool, payloadHash string, include func(string) bool) (canonical, signed string) {
	headers, signed := awsHeaders(r.Headers, include)
	return strings.Join([]string{
		strings.ToUpper(r.Method),
		awsCanonicalURI(r.Path, s3),
		awsCanonicalQuery(r.RawQuery),
		headers, // já termina em \n: é o que produz a linha em branco
		signed,
		payloadHash,
	}, "\n"), signed
}

// awsScope é data/região/serviço/aws4_request.
func awsScope(t time.Time, region, service string) string {
	return t.UTC().Format(awsDate) + "/" + region + "/" + service + "/aws4_request"
}

// awsStringToSign é a segunda etapa. Não contém segredo: é o que vale mostrar
// a quem está depurando um SignatureDoesNotMatch.
func awsStringToSign(t time.Time, region, service, canonical string) string {
	return "AWS4-HMAC-SHA256\n" + t.UTC().Format(awsDateTime) + "\n" +
		awsScope(t, region, service) + "\n" + sha256Hex([]byte(canonical))
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// awsSigningKey deriva a chave do dia para a região e o serviço. Vale tanto
// quanto o segredo até a meia-noite: é calculada a cada assinatura e nunca
// guardada.
func awsSigningKey(secret string, t time.Time, region, service string) []byte {
	k := hmacSHA256([]byte("AWS4"+secret), t.UTC().Format(awsDate))
	k = hmacSHA256(k, region)
	k = hmacSHA256(k, service)
	return hmacSHA256(k, "aws4_request")
}

// awsSignature junta as etapas e devolve a assinatura em hexadecimal.
func awsSignature(c awsCreds, t time.Time, region, service, canonical string) string {
	return hex.EncodeToString(hmacSHA256(awsSigningKey(c.SecretKey, t, region, service),
		awsStringToSign(t, region, service, canonical)))
}

// awsAuthorization devolve o valor do header Authorization. Quem chama já pôs
// em r.Headers tudo que deve ser assinado (host, x-amz-date...). Não há
// vírgula entre o algoritmo e Credential.
func awsAuthorization(r awsRequest, c awsCreds, t time.Time, region, service, payloadHash string, include func(string) bool) string {
	canonical, signed := awsCanonicalRequest(r, service == "s3", payloadHash, include)
	return "AWS4-HMAC-SHA256 Credential=" + c.AccessKey + "/" + awsScope(t, region, service) +
		", SignedHeaders=" + signed + ", Signature=" + awsSignature(c, t, region, service, canonical)
}

// awsPresignParams devolve, já codificados e na ordem em que entram na URL,
// os parâmetros X-Amz-* de uma URL pré-assinada — todos menos a assinatura,
// que é calculada sobre a query que os contém. expires é a validade em
// segundos, em texto.
func awsPresignParams(c awsCreds, t time.Time, region, service, signed, expires string) string {
	q := []pair{
		{"X-Amz-Algorithm", "AWS4-HMAC-SHA256"},
		{"X-Amz-Credential", c.AccessKey + "/" + awsScope(t, region, service)},
		{"X-Amz-Date", t.UTC().Format(awsDateTime)},
		{"X-Amz-Expires", expires},
	}
	if c.SessionToken != "" {
		q = append(q, pair{"X-Amz-Security-Token", c.SessionToken})
	}
	q = append(q, pair{"X-Amz-SignedHeaders", signed})
	parts := make([]string, len(q))
	for i, p := range q {
		parts[i] = percentEncode(p.name) + "=" + percentEncode(p.value)
	}
	return strings.Join(parts, "&")
}

// awsPresign devolve a query completa de uma URL pré-assinada: a que já
// existia, os X-Amz-* e, por último e fora da requisição canônica, a
// assinatura.
func awsPresign(r awsRequest, c awsCreds, t time.Time, region, service, expires, payloadHash string, include func(string) bool) string {
	_, signed := awsHeaders(r.Headers, include)
	r.RawQuery = joinPairs(r.RawQuery, awsPresignParams(c, t, region, service, signed, expires))
	canonical, _ := awsCanonicalRequest(r, service == "s3", payloadHash, include)
	return r.RawQuery + "&X-Amz-Signature=" + awsSignature(c, t, region, service, canonical)
}

// awsNeverSign são os headers que proxies e o próprio transporte mexem;
// assiná-los faz a requisição falhar por motivo alheio a ela. É a união da
// lista da biblioteca que o Postman usa com a da documentação da AWS, mais os
// que o cliente do Go escreve por conta própria (um Content-Length no mapa de
// headers, por exemplo, é ignorado: vale o tamanho de verdade do corpo).
var awsNeverSign = []string{
	"authorization", "connection", "content-length", "expect", "keep-alive", "presigned-expires",
	"proxy-authenticate", "proxy-authorization", "range", "te", "trailer", "transfer-encoding", "upgrade",
	"user-agent", "x-amzn-trace-id",
}

func awsSignable(name string) bool { return !slices.Contains(awsNeverSign, name) }

// awsSchemeHeaders e awsSchemeParams são os headers e parâmetros que pertencem
// ao esquema: o que houver deles na requisição, escrito à mão ou de uma
// assinatura anterior, sai antes de assinar.
var (
	awsSchemeHeaders = []string{"Authorization", "X-Amz-Date", "X-Amz-Security-Token", "X-Amz-Content-Sha256"}
	awsSchemeParams  = []string{"X-Amz-Algorithm", "X-Amz-Credential", "X-Amz-Date", "X-Amz-Expires", "X-Amz-SignedHeaders", "X-Amz-Signature", "X-Amz-Security-Token"}
)

// awsDefaultExpires é a validade de uma URL pré-assinada quando o usuário não
// escolhe outra: 24 horas, em segundos.
const awsDefaultExpires = "86400"

// awsv4 é o esquema AWS Signature Version 4.
type awsv4 struct {
	accessKey    string
	secret       Secret
	sessionToken Secret
	region       string
	service      string
	// inQuery põe a assinatura na query (URL pré-assinada) em vez do header.
	inQuery bool
	opts    Options
}

func newAWSv4(r *reader, opts Options) *awsv4 {
	a := &awsv4{
		accessKey: r.require("accessKey"), secret: r.requireSecret("secretKey"),
		sessionToken: r.secret("sessionToken"),
		region:       r.text("region"), service: r.text("service"),
		inQuery: r.boolean("addAuthDataToQuery"), opts: opts,
	}
	// Os padrões são os do Postman.
	if a.region == "" {
		a.region = "us-east-1"
	}
	if a.service == "" {
		a.service = "execute-api"
	}
	r.headerSafe("accessKey", "sessionToken", "region", "service")
	return a
}

// awsHost devolve o host a assinar e a mandar: o da requisição, sem a porta
// padrão do esquema. O Go manda `Host: exemplo:443` quando a porta está
// escrita na URL, e os SDKs da AWS a tiram dos dois lados; assinar um valor e
// mandar outro é SignatureDoesNotMatch sem pista nenhuma.
func awsHost(req *http.Request) string {
	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	h, port, err := net.SplitHostPort(host)
	if err != nil {
		return host
	}
	if (req.URL.Scheme == "http" && port == "80") || (req.URL.Scheme == "https" && port == "443") {
		if strings.Contains(h, ":") { // IPv6 literal
			return "[" + h + "]"
		}
		return h
	}
	return host
}

func (a *awsv4) sign(req *http.Request) error {
	t := a.opts.now().UTC()
	creds := awsCreds{AccessKey: a.accessKey, SecretKey: a.secret.Reveal(), SessionToken: a.sessionToken.Reveal()}

	digest := sha256.New()
	if err := hashBody(req, digest); err != nil {
		return err
	}
	hash := hex.EncodeToString(digest.Sum(nil))

	// O host assinado tem de ser, byte a byte, o que vai no header Host:
	// grava-se em req.Host o mesmo valor que entra na conta.
	host := awsHost(req)
	req.Host = host
	for _, h := range awsSchemeHeaders {
		req.Header.Del(h)
	}
	// Um X-Amz-Expires que o usuário escreveu na query é respeitado, como no
	// Postman: o valor fica, só muda de lugar para junto dos outros X-Amz-*.
	expires := awsDefaultExpires
	for _, p := range parseForm(req.URL.RawQuery) {
		if p.name == "X-Amz-Expires" && p.value != "" {
			expires = p.value
			break
		}
	}
	req.URL.RawQuery = removePairs(req.URL.RawQuery, awsSchemeParams...)
	r := awsRequest{Method: req.Method, Path: req.URL.EscapedPath(), RawQuery: req.URL.RawQuery}

	if a.inQuery {
		// Na URL pré-assinada só o host é assinado: ela serve justamente para
		// ser usada por outro cliente, que não mandará os mesmos headers.
		r.Headers = []pair{{"host", host}}
		if a.service == "s3" {
			hash = awsUnsignedPayload
		}
		req.URL.RawQuery = awsPresign(r, creds, t, a.region, a.service, expires, hash, nil)
		return nil
	}

	req.Header.Set("X-Amz-Date", t.Format(awsDateTime))
	if creds.SessionToken != "" {
		req.Header.Set("X-Amz-Security-Token", creds.SessionToken)
	}
	// O S3 exige o header; nos outros serviços ele é opcional e inofensivo
	// (vai assinado), e o Postman o manda sempre que há corpo.
	if a.service == "s3" || hasBody(req) {
		req.Header.Set("X-Amz-Content-Sha256", hash)
	}
	r.Headers = []pair{{"host", host}}
	for name, values := range req.Header {
		// Um "Host" no mapa de headers é ignorado pelo cliente do Go (vale
		// req.Host); assiná-lo duplicaria o host na canônica.
		if strings.EqualFold(name, "Host") {
			continue
		}
		for _, v := range values {
			r.Headers = append(r.Headers, pair{name, v})
		}
	}
	req.Header.Set("Authorization", awsAuthorization(r, creds, t, a.region, a.service, hash, awsSignable))
	return nil
}
