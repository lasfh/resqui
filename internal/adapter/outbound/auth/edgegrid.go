package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// edgeGridParams é o que entra num Authorization: EG1-HMAC-SHA256 (Akamai).
type edgeGridParams struct {
	ClientToken   string
	AccessToken   string
	ClientSecret  string
	HeadersToSign []string
	MaxBody       int    // padrão 131072
	Timestamp     string // yyyyMMddTHH:mm:ss+0000
	Nonce         string // UUID
	// Host troca o host assinado (baseURL no Postman); a requisição continua
	// indo para a URL original.
	Host string
}

// edgeGridMaxBody é o padrão do Postman e das bibliotecas da Akamai.
const edgeGridMaxBody = 131072

// edgeGridTimestamp formata o instante como o EdgeGrid quer, sempre em UTC.
func edgeGridTimestamp(t time.Time) string { return t.UTC().Format("20060102T15:04:05+0000") }

func b64HMAC256(key, data string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(data))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

// edgeGridSigningKey é base64(HMAC-SHA256(clientSecret, timestamp)). Na etapa
// seguinte a chave é o TEXTO base64, e não os bytes decodificados — decodificar
// antes é o erro mais comum de quem implementa.
func edgeGridSigningKey(clientSecret, timestamp string) string {
	return b64HMAC256(clientSecret, timestamp)
}

// edgeGridContentHash só existe para POST com corpo: base64(SHA-256) do corpo
// cortado em maxBody. PUT e PATCH não assinam o corpo.
func edgeGridContentHash(method string, body []byte, maxBody int) string {
	if method != http.MethodPost || len(body) == 0 {
		return ""
	}
	if maxBody <= 0 {
		maxBody = edgeGridMaxBody
	}
	if len(body) > maxBody {
		body = body[:maxBody]
	}
	s := sha256.Sum256(body)
	return base64.StdEncoding.EncodeToString(s[:])
}

// edgeGridAuthorization monta o header. u é a URL final; headers, os da
// requisição; body pode vir já cortado em MaxBody.
func edgeGridAuthorization(p edgeGridParams, method string, u *url.URL, headers http.Header, body []byte) string {
	base := "EG1-HMAC-SHA256 client_token=" + p.ClientToken + ";access_token=" + p.AccessToken +
		";timestamp=" + p.Timestamp + ";nonce=" + p.Nonce + ";"

	// Headers na ordem de HeadersToSign (não na da requisição, nem alfabética):
	// nome em minúsculas, valor sem espaços nas pontas e com sequências de
	// espaço reduzidas a um.
	var canon []string
	for _, name := range p.HeadersToSign {
		name = strings.TrimSpace(name)
		if v := headers.Get(name); v != "" {
			canon = append(canon, strings.ToLower(name)+":"+strings.Join(strings.Fields(v), " "))
		}
	}
	host := u.Host
	if p.Host != "" {
		host = p.Host
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	data := strings.Join([]string{
		strings.ToUpper(method), strings.ToLower(u.Scheme), strings.ToLower(host), path,
		strings.Join(canon, "\t"), edgeGridContentHash(strings.ToUpper(method), body, p.MaxBody), base,
	}, "\t")
	return base + "signature=" + b64HMAC256(edgeGridSigningKey(p.ClientSecret, p.Timestamp), data)
}

// edgeGrid é o esquema EG1-HMAC-SHA256.
type edgeGrid struct {
	clientToken  Secret
	accessToken  Secret
	clientSecret Secret
	headers      []string
	maxBody      int
	host         string
	timestamp    string
	nonce        string
	opts         Options
}

func newEdgeGrid(r *reader, opts Options) *edgeGrid {
	e := &edgeGrid{
		clientToken: r.requireSecret("clientToken"), accessToken: r.requireSecret("accessToken"),
		clientSecret: r.requireSecret("clientSecret"),
		maxBody:      int(r.integer("maxBodySize", edgeGridMaxBody)),
		timestamp:    r.text("timestamp"), nonce: r.text("nonce"),
		opts: opts,
	}
	if e.maxBody <= 0 {
		e.maxBody = edgeGridMaxBody
	}
	var ok bool
	if e.headers, ok = stringList(r.raw("headersToSign")); !ok {
		r.invalid("headersToSign", "tem de ser uma lista de nomes separados por vírgula")
	}
	// De baseURL só interessa o host, venha ela como URL ou como nome solto.
	if base := r.text("baseURL"); base != "" {
		target := base
		if !strings.Contains(target, "://") {
			target = "https://" + target
		}
		if u, err := url.Parse(target); err != nil || u.Host == "" {
			r.invalid("baseURL", "não é uma URL nem um nome de host")
		} else {
			e.host = u.Host
		}
	}
	r.headerSafe("clientToken", "accessToken", "timestamp", "nonce")
	return e
}

func (e *edgeGrid) sign(req *http.Request) error {
	p := edgeGridParams{
		ClientToken: e.clientToken.Reveal(), AccessToken: e.accessToken.Reveal(), ClientSecret: e.clientSecret.Reveal(),
		HeadersToSign: e.headers, MaxBody: e.maxBody, Timestamp: e.timestamp, Nonce: e.nonce, Host: e.host,
	}
	if p.Timestamp == "" {
		p.Timestamp = edgeGridTimestamp(e.opts.now())
	}
	if p.Nonce == "" {
		p.Nonce = e.opts.nonce(newUUID)
	}
	// Só o POST assina o corpo, e só até o teto: não há por que ler o resto.
	var body []byte
	if strings.EqualFold(req.Method, http.MethodPost) {
		rc, err := openBody(req)
		if err != nil {
			return err
		}
		if rc != nil {
			body, err = io.ReadAll(io.LimitReader(rc, int64(e.maxBody)))
			rc.Close()
			if err != nil {
				return err
			}
		}
	}
	req.Header.Set("Authorization", edgeGridAuthorization(p, req.Method, signedURL(req), req.Header, body))
	return nil
}
