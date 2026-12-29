package auth

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// ntlmTransport faz o handshake do NTLM. O NTLM autentica a CONEXÃO: a
// mensagem tipo 3 tem de sair pelo mesmo socket em que chegou a tipo 2, porque
// o servidor guarda o desafio por conexão. O http.Transport não promete reusar
// conexão nenhuma — outra goroutine pode pegá-la no meio do caminho, e com
// HTTP/2 a ideia de "conexão autenticada" nem existe. Por isso cada RoundTrip
// usa um transporte particular, HTTP/1.1, com uma única conexão por host.
type ntlmTransport struct {
	base *http.Transport
	n    *ntlm
	o    WrapOptions
	sc   scope
}

// privateTransport clona o transporte da requisição — TLS, proxy, discagem, tempos —
// e o estreita para HTTP/1.1 com uma conexão só. O pool do clone nasce vazio e
// morre com a requisição.
func (t *ntlmTransport) privateTransport() *http.Transport {
	tr := t.base.Clone()
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{}
	}
	// HTTP/2 multiplexa várias requisições numa conexão, e o IIS responde
	// HTTP_1_1_REQUIRED a um handshake NTLM. As três formas de o Go chegar ao
	// HTTP/2 ficam fechadas: o ALPN, a promoção automática e Protocols.
	tr.TLSClientConfig.NextProtos = []string{"http/1.1"}
	tr.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	tr.ForceAttemptHTTP2 = false
	h11Only := new(http.Protocols)
	h11Only.SetHTTP1(true)
	tr.Protocols = h11Only

	tr.DisableKeepAlives = false // sem keep-alive não há segunda ida pela mesma conexão
	tr.MaxConnsPerHost = 1
	tr.MaxIdleConnsPerHost = 1
	tr.IdleConnTimeout = 30 * time.Second
	return tr
}

// usedConn guarda qual conexão atendeu a última ida.
type usedConn struct {
	mu     sync.Mutex
	conn   net.Conn
	reused bool
}

func (c *usedConn) trace() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.conn, c.reused = i.Conn, i.Reused
	}}
}

func (c *usedConn) current() (net.Conn, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn, c.reused
}

// RoundTrip faz as três idas do handshake por um transporte particular e
// devolve a resposta da última. Falha com erro explícito, em vez de um 401
// mudo, quando a terceira ida não sai pela conexão que trouxe o desafio.
func (t *ntlmTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if allowed := t.sc.allows(req.URL); !allowed || t.n.noRetry {
		out := req.Clone(req.Context())
		t.o.onOutgoing(out)
		return t.base.RoundTrip(out)
	}
	// A requisição vai três vezes, corpo incluído.
	if hasBody(req) && req.GetBody == nil {
		closeBody(req)
		return nil, i18n.Errorf("autenticar com NTLM: %w", ErrBodyNotReplayable)
	}
	closeBody(req) // cada ida abre a própria cópia

	tr := t.privateTransport()
	cleanup := true
	defer func() {
		if cleanup {
			tr.CloseIdleConnections()
		}
	}()

	var used usedConn
	// template acumula os cookies que as respostas intermediárias derem.
	template := req.Clone(req.Context())
	send := func(authz string) (*http.Request, *http.Response, error) {
		r := template.Clone(httptrace.WithClientTrace(req.Context(), used.trace()))
		if req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, nil, i18n.Errorf("reabrir o corpo para o handshake NTLM: %w", err)
			}
			r.Body = body
		}
		if authz != "" {
			r.Header.Set("Authorization", authz)
		}
		t.o.onOutgoing(r)
		resp, err := tr.RoundTrip(r)
		return r, resp, err
	}
	consume := func(r *http.Request, resp *http.Response) {
		t.o.onConsumed(r, resp)
		challengeCookies(t.o.Jar, req.URL, resp, template)
		drain(resp)
	}
	// returnFinal entrega a resposta final e desmonta o transporte particular
	// quando o corpo dela for fechado.
	returnFinal := func(resp *http.Response) (*http.Response, error) {
		cleanup = false
		resp.Body = &onCloseBody{ReadCloser: resp.Body, onClose: tr.CloseIdleConnections}
		return resp, nil
	}

	// 1ª ida: sem credencial. Se o servidor não pedir NTLM, é a resposta
	// final — inclusive quando ele só oferece Negotiate, que não falamos.
	r, resp, err := send("")
	if err != nil {
		return nil, err
	}
	if !isChallenged(resp) {
		return returnFinal(resp)
	}
	if _, hasNTLM, _ := ntlmFromHeader(resp.Header.Values("WWW-Authenticate")); !hasNTLM {
		return returnFinal(resp)
	}
	consume(r, resp)

	// 2ª ida: tipo 1. A resposta tem de ser o desafio, com a tipo 2.
	r, resp, err = send("NTLM " + base64.StdEncoding.EncodeToString(ntlmNegotiate()))
	if err != nil {
		return nil, err
	}
	if !isChallenged(resp) {
		return returnFinal(resp)
	}
	type2, _, err := ntlmFromHeader(resp.Header.Values("WWW-Authenticate"))
	consume(r, resp)
	if err != nil {
		return nil, err
	}
	if type2 == nil {
		return nil, i18n.New("ntlm: o servidor não mandou o desafio (mensagem tipo 2)")
	}
	challengeConn, _ := used.current()

	// O desafio do cliente não se injeta: os vetores do [MS-NLMP] o fixam
	// chamando ntlmRespond direto, e aqui ele só precisa ser aleatório.
	challenge := make([]byte, 8)
	rand.Read(challenge)
	type3, err := ntlmRespond(
		ntlmCredentials{User: t.n.user, Password: t.n.password.Reveal(), Domain: t.n.domain, Workstation: t.n.workstation},
		type2, t.n.opts.now(), challenge)
	if err != nil {
		return nil, err
	}

	// 3ª ida: tipo 3, obrigatoriamente pela conexão que trouxe o desafio. Se
	// não foi, um 401 do servidor não diria por quê: o erro diz.
	_, resp, err = send("NTLM " + base64.StdEncoding.EncodeToString(type3))
	if err != nil {
		return nil, err
	}
	if conn, reused := used.current(); !reused || conn != challengeConn {
		drain(resp)
		return nil, ErrNTLMConnection
	}
	return returnFinal(resp)
}

// onCloseBody roda onClose uma vez, quando o corpo da resposta é fechado.
type onCloseBody struct {
	io.ReadCloser
	onClose func()
	once    sync.Once
}

// Close fecha o corpo e, na primeira vez, desmonta o transporte particular: é
// o último momento em que a conexão do handshake ainda pode servir a alguém.
func (c *onCloseBody) Close() error {
	err := c.ReadCloser.Close()
	c.once.Do(c.onClose)
	return err
}
