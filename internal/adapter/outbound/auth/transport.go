package auth

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// WrapOptions ajusta o transporte devolvido por Signer.Wrap.
type WrapOptions struct {
	// FollowAuth manda a credencial também para outra origem num
	// redirecionamento — o "Follow Authorization header" do Postman. O padrão
	// é não mandar: quem escolhe o destino de um redirecionamento é o servidor.
	FollowAuth bool

	// Jar é o mesmo jar do http.Client. Só os esquemas com conversa (Digest e
	// NTLM) o usam: o cookie que vem junto com o desafio nunca chega ao jar do
	// cliente, porque a resposta intermediária é consumida dentro do
	// transporte, e há servidor que amarra a sessão a esse cookie.
	Jar http.CookieJar

	// OnRequest recebe cada requisição imediatamente antes de sair, já com a
	// credencial. É de onde se tira o retrato do que foi enviado; num esquema
	// com conversa, é chamado uma vez por ida. Quem recebe não pode ler o
	// corpo (use GetBody) nem alterar a requisição.
	OnRequest func(*http.Request)

	// OnResponse recebe as respostas intermediárias que o esquema consumiu — o
	// 401 do desafio —, junto da requisição que as provocou, para o console
	// mostrar a conversa inteira. O corpo já não pode ser lido.
	OnResponse func(*http.Request, *http.Response)
}

func (o WrapOptions) onOutgoing(req *http.Request) {
	if o.OnRequest != nil {
		o.OnRequest(req)
	}
}

func (o WrapOptions) onConsumed(req *http.Request, resp *http.Response) {
	if o.OnResponse != nil {
		o.OnResponse(req, resp)
	}
}

// origin é o trio que decide para onde a credencial pode ir.
type origin struct{ scheme, host, port string }

func originOf(u *url.URL) origin {
	o := origin{scheme: strings.ToLower(u.Scheme), host: strings.ToLower(u.Hostname()), port: u.Port()}
	if o.port == "" {
		switch o.scheme {
		case "http", "ws":
			o.port = "80"
		case "https", "wss":
			o.port = "443"
		}
	}
	return o
}

// scope guarda a origem da primeira requisição e responde, para as
// seguintes, se a credencial pode acompanhá-las.
type scope struct {
	follow  bool
	once    sync.Once
	initial origin
}

// allows diz se u é destino legítimo da credencial. Vale a mesma origem —
// esquema, host e porta, com a porta padrão subentendida — e a promoção para
// TLS no mesmo host (http na 80 para https na 443), que é o redirecionamento
// mais comum de todos e não entrega a credencial a ninguém que já não a
// tivesse visto. O caminho inverso, de https para http, não vale.
func (s *scope) allows(u *url.URL) bool {
	s.once.Do(func() { s.initial = originOf(u) })
	if s.follow {
		return true
	}
	current := originOf(u)
	if current == s.initial {
		return true
	}
	upgrade := map[string]string{"http": "https", "ws": "wss"}
	return current.host == s.initial.host && s.initial.port == "80" && current.port == "443" &&
		upgrade[s.initial.scheme] == current.scheme
}

// transport aplica um esquema de uma ida só a cada requisição que passa.
type transport struct {
	base http.RoundTripper
	s    *Signer
	o    WrapOptions
	sc   scope
}

// RoundTrip assina um clone de req, se o destino estiver no alcance, e o envia.
func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Um RoundTripper não pode alterar a requisição que recebe, e é dessa
	// regra que sai a proteção: o cliente reaproveita a requisição original
	// nos saltos seguintes, e ela nunca viu a credencial.
	out := req.Clone(req.Context())
	if t.sc.allows(req.URL) {
		if err := t.s.Sign(out); err != nil {
			closeBody(req) // RoundTrip fecha o corpo também quando falha
			return nil, err
		}
	}
	t.o.onOutgoing(out)
	return t.base.RoundTrip(out)
}

// failingTransport é um transporte que devolve sempre o mesmo erro. É o que Wrap entrega
// quando o esquema não tem como funcionar sobre o transporte recebido: Wrap
// não devolve erro, e a explicação tem de chegar a quem enviar.
type failingTransport struct{ err error }

// RoundTrip fecha o corpo, como o contrato do RoundTripper manda mesmo em
// erro, e devolve a explicação.
func (f failingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	closeBody(req)
	return nil, f.err
}

// drain esvazia e fecha o corpo de uma resposta intermediária. Esvaziar é
// o que devolve a conexão ao pool: fechar sem ler faz o transporte derrubá-la,
// e a ida seguinte sairia por outra — o que mata o handshake do NTLM. O teto
// existe porque a resposta é do servidor: um 401 com corpo sem fim não pode
// prender a requisição.
func drain(resp *http.Response) {
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
}

// challengeCookies guarda no jar os cookies de uma resposta intermediária e
// atualiza o header Cookie da ida seguinte. Só mexe nos nomes que a resposta
// tocou: os demais pares — os do jar que o cliente já tinha posto e os que o
// usuário escreveu à mão — ficam byte a byte como estavam.
func challengeCookies(jar http.CookieJar, u *url.URL, resp *http.Response, next *http.Request) {
	if jar == nil {
		return
	}
	received := resp.Cookies()
	if len(received) == 0 {
		return
	}
	jar.SetCookies(u, received)
	touched := map[string]bool{}
	for _, c := range received {
		touched[c.Name] = true
	}
	var pairs []string
	for _, line := range next.Header.Values("Cookie") {
		for p := range strings.SplitSeq(line, ";") {
			p = strings.TrimSpace(p)
			name, _, _ := strings.Cut(p, "=")
			if p != "" && !touched[name] {
				pairs = append(pairs, p)
			}
		}
	}
	// O que o jar tem agora para esses nomes é o que vale; um cookie que a
	// resposta apagou simplesmente não volta.
	for _, c := range jar.Cookies(u) {
		if touched[c.Name] {
			pairs = append(pairs, (&http.Cookie{Name: c.Name, Value: c.Value}).String())
		}
	}
	if len(pairs) == 0 {
		next.Header.Del("Cookie")
		return
	}
	next.Header.Set("Cookie", strings.Join(pairs, "; "))
}
