package auth

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// ntlmServer faz o papel do IIS: guarda o desafio POR CONEXÃO (a chave é o
// endereço remoto, único por socket) e só aceita a tipo 3 que chegar pelo
// mesmo socket da tipo 1. Confere a resposta com as contas validadas pelos
// vetores do [MS-NLMP] em ntlm_test.go (e compatíveis com curl --ntlm).
type ntlmServer struct {
	user, domain, password string
	withTimestamp          bool
	closeAfterChallenge    bool
	negotiateOnly          bool
	withCookie             bool

	mu         sync.Mutex
	challenges map[string][]byte
	exchanges  []string // "endereço tipo"
	cookies    []string // header Cookie de cada ida
	reason     string
	bodies     []string
	version    string // "v2" ou "v1", conforme a resposta NT recebida
	lmZeroed   bool
}

func avPair(id uint16, value []byte) []byte {
	b := binary.LittleEndian.AppendUint16(nil, id)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(value)))
	return append(b, value...)
}

func (s *ntlmServer) type2(clientFlags uint32, challenge []byte) []byte {
	const targetTypeServer = 0x00020000 // NTLMSSP_TARGET_TYPE_SERVER
	target := utf16le("Server")
	info := append(avPair(2, utf16le("Domain")), avPair(1, utf16le("Server"))...)
	if s.withTimestamp {
		info = append(info, avPair(avTimestamp, binary.LittleEndian.AppendUint64(nil, ntlmFiletime(time.Now())))...)
	}
	info = append(info, 0, 0, 0, 0)
	flags := clientFlags&(ntlmUnicode|ntlmNTLM|ntlmAlwaysSign|ntlmExtendedSession|ntlm128|ntlm56|ntlmRequestTarget) |
		targetTypeServer | ntlmTargetInfo
	m := make([]byte, 48)
	copy(m, ntlmSignature)
	binary.LittleEndian.PutUint32(m[8:], 2)
	ntlmField(m[12:], len(target), 48)
	binary.LittleEndian.PutUint32(m[20:], flags)
	copy(m[24:], challenge)
	ntlmField(m[40:], len(info), 48+len(target))
	return append(append(m, target...), info...)
}

func (s *ntlmServer) deny(w http.ResponseWriter, reason string) {
	s.reason = reason
	w.Header().Add("WWW-Authenticate", "Negotiate")
	if !s.negotiateOnly {
		w.Header().Add("WWW-Authenticate", "NTLM")
	}
	w.WriteHeader(http.StatusUnauthorized)
	io.WriteString(w, "401 - "+reason)
}

func (s *ntlmServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	s.cookies = append(s.cookies, r.Header.Get("Cookie"))
	scheme, b64, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "NTLM") {
		s.exchanges = append(s.exchanges, r.RemoteAddr+" sem-credencial")
		if s.withCookie {
			http.SetCookie(w, &http.Cookie{Name: "sessao", Value: "do-primeiro-401", Path: "/"})
		}
		s.deny(w, "sem credencial")
		return
	}
	m, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(m) < 12 || !bytes.Equal(m[:8], ntlmSignature) {
		s.deny(w, "token inválido")
		return
	}
	switch binary.LittleEndian.Uint32(m[8:]) {
	case 1:
		s.exchanges = append(s.exchanges, r.RemoteAddr+" tipo1")
		challenge := make([]byte, 8)
		rand.Read(challenge)
		s.challenges[r.RemoteAddr] = challenge
		w.Header().Set("WWW-Authenticate", "NTLM "+base64.StdEncoding.EncodeToString(s.type2(binary.LittleEndian.Uint32(m[12:]), challenge)))
		if s.closeAfterChallenge {
			w.Header().Set("Connection", "close")
		}
		if s.withCookie {
			http.SetCookie(w, &http.Cookie{Name: "desafio", Value: "do-segundo-401", Path: "/"})
		}
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, "401 - desafio")
	case 3:
		s.exchanges = append(s.exchanges, r.RemoteAddr+" tipo3")
		challenge, ok := s.challenges[r.RemoteAddr]
		if !ok {
			s.deny(w, "tipo 3 numa conexão que não recebeu desafio")
			return
		}
		delete(s.challenges, r.RemoteAddr)
		lm, _ := ntlmSlice(m, 12)
		nt, _ := ntlmSlice(m, 20)
		dom, _ := ntlmSlice(m, 28)
		usr, _ := ntlmSlice(m, 36)
		// Quem decide a codificação das strings são as flags da própria tipo 3.
		user, domain := string(usr), string(dom)
		if len(m) >= 64 && binary.LittleEndian.Uint32(m[60:])&ntlmUnicode != 0 {
			user, domain = fromUTF16LE(usr), fromUTF16LE(dom)
		}
		if len(nt) <= 24 {
			s.version = "v1"
			s.deny(w, "resposta NTLMv1/NTLM2-session não aceita")
			return
		}
		s.version = "v2"
		s.lmZeroed = bytes.Equal(lm, make([]byte, 24))
		if !strings.EqualFold(user, s.user) {
			s.deny(w, "usuário desconhecido")
			return
		}
		// A conta de referência, do lado de quem confere.
		proof := hmacMD5(ntowfV2(s.password, user, domain), challenge, nt[16:])
		if !hmac.Equal(proof, nt[:16]) {
			s.deny(w, "NTProofStr não confere")
			return
		}
		s.reason = ""
		s.bodies = append(s.bodies, string(body))
		io.WriteString(w, "ok "+domain+`\`+user)
	default:
		s.deny(w, "tipo de mensagem inesperado")
	}
}

func (s *ntlmServer) addrs() []string {
	var out []string
	for _, ex := range s.exchanges {
		addr, _, _ := strings.Cut(ex, " ")
		out = append(out, addr)
	}
	return out
}

func newNTLMServer() *ntlmServer {
	return &ntlmServer{user: "ana", domain: "CORP", password: "S3nh@ com espaço", challenges: map[string][]byte{}}
}

func TestNTLMTransport(t *testing.T) {
	for _, withTimestamp := range []bool{false, true} {
		t.Run(fmt.Sprintf("handshake completo (MsvAvTimestamp=%v)", withTimestamp), func(t *testing.T) {
			s := newNTLMServer()
			s.withTimestamp = withTimestamp
			srv := httptest.NewServer(s)
			defer srv.Close()

			var outgoing []string
			var intermediate []int
			sch := newScheme(t, KindNTLM, Params{"username": `CORP\ana`, "password": s.password, "workstation": "RESQUI"}, Options{})
			cli := &http.Client{Transport: sch.Wrap(testTransport(t), WrapOptions{
				OnRequest: func(r *http.Request) {
					kind, _, _ := strings.Cut(r.Header.Get("Authorization"), " ")
					outgoing = append(outgoing, kind)
				},
				OnResponse: func(_ *http.Request, r *http.Response) { intermediate = append(intermediate, r.StatusCode) },
			})}
			resp, err := cli.Post(srv.URL+"/api/itens?x=1", "application/json", strings.NewReader(`{"a":1}`))
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != 200 || string(body) != `ok CORP\ana` {
				t.Fatalf("status %d corpo %q motivo %q", resp.StatusCode, body, s.reason)
			}
			if fmt.Sprint(outgoing) != "[ NTLM NTLM]" || fmt.Sprint(intermediate) != "[401 401]" {
				t.Errorf("idas %q, intermediárias %v; quer três idas e os dois 401", outgoing, intermediate)
			}
			// O ponto do transporte particular: as três idas pelo MESMO socket.
			addrs := s.addrs()
			if len(addrs) != 3 || addrs[0] != addrs[1] || addrs[1] != addrs[2] {
				t.Errorf("as três idas deveriam sair pela mesma conexão: %v", s.exchanges)
			}
			if len(s.bodies) != 1 || s.bodies[0] != `{"a":1}` {
				t.Errorf("corpo recebido na ida final: %q", s.bodies)
			}
			// Com o carimbo de tempo do servidor a resposta LM vai zerada
			// ([MS-NLMP] §3.1.5.1.2).
			if s.version != "v2" || s.lmZeroed != withTimestamp {
				t.Errorf("versão %s, LM zerada=%v (esperado %v)", s.version, s.lmZeroed, withTimestamp)
			}
		})
	}

	send := func(t *testing.T, s *ntlmServer, p Params, o WrapOptions) (*http.Response, error) {
		t.Helper()
		srv := httptest.NewServer(s)
		t.Cleanup(srv.Close)
		cli := &http.Client{Transport: newScheme(t, KindNTLM, p, Options{}).Wrap(testTransport(t), o)}
		resp, err := cli.Get(srv.URL)
		if err == nil {
			resp.Body.Close()
		}
		return resp, err
	}

	// Insistir com senha errada é o que bloqueia conta.
	t.Run("senha errada: devolve o 401 final, sem insistir", func(t *testing.T) {
		s := newNTLMServer()
		resp, err := send(t, s, Params{"username": "ana", "domain": "CORP", "password": "errada"}, WrapOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 401 || len(s.exchanges) != 3 || s.reason != "NTProofStr não confere" {
			t.Errorf("status %d, %d idas, motivo %q", resp.StatusCode, len(s.exchanges), s.reason)
		}
	})

	t.Run("servidor fecha a conexão depois do desafio: erro explícito", func(t *testing.T) {
		s := newNTLMServer()
		s.closeAfterChallenge = true
		_, err := send(t, s, Params{"username": "ana", "domain": "CORP", "password": s.password}, WrapOptions{})
		if !errors.Is(err, ErrNTLMConnection) {
			t.Fatalf("erro = %v, quer ErrNTLMConnection", err)
		}
		if strings.Contains(err.Error(), s.password) {
			t.Error("a mensagem de erro traz a senha")
		}
	})

	t.Run("servidor só oferece Negotiate: o 401 volta como veio", func(t *testing.T) {
		s := newNTLMServer()
		s.negotiateOnly = true
		resp, err := send(t, s, Params{"username": "ana", "password": s.password}, WrapOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 401 || len(s.exchanges) != 1 {
			t.Errorf("status %d, %d idas", resp.StatusCode, len(s.exchanges))
		}
	})

	t.Run("disableRetryRequest: uma ida só", func(t *testing.T) {
		s := newNTLMServer()
		resp, err := send(t, s, Params{"username": "ana", "password": s.password, "disableRetryRequest": "true"}, WrapOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 401 || len(s.exchanges) != 1 {
			t.Errorf("status %d, %d idas", resp.StatusCode, len(s.exchanges))
		}
	})

	// Os cookies que vêm com os dois 401 intermediários nunca chegariam ao jar
	// do cliente: o transporte os guarda e os devolve nas idas seguintes.
	t.Run("cookies das respostas intermediárias", func(t *testing.T) {
		s := newNTLMServer()
		s.withCookie = true
		srv := httptest.NewServer(s)
		defer srv.Close()
		jar, _ := cookiejar.New(nil)
		sch := newScheme(t, KindNTLM, Params{"username": "ana", "domain": "CORP", "password": s.password}, Options{})
		cli := &http.Client{Jar: jar, Transport: sch.Wrap(testTransport(t), WrapOptions{Jar: jar})}
		resp, err := cli.Get(srv.URL + "/x")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("status %d: %s", resp.StatusCode, s.reason)
		}
		if fmt.Sprintf("%q", s.cookies) != `["" "sessao=do-primeiro-401" "sessao=do-primeiro-401; desafio=do-segundo-401"]` {
			t.Errorf("cookies de cada ida: %q", s.cookies)
		}
		u, _ := url.Parse(srv.URL)
		if len(jar.Cookies(u)) != 2 {
			t.Errorf("jar = %v", jar.Cookies(u))
		}
	})

	t.Run("TLS com HTTP/2 disponível: o handshake força HTTP/1.1", func(t *testing.T) {
		s := newNTLMServer()
		var mu sync.Mutex
		var protos []string
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			protos = append(protos, r.Proto)
			mu.Unlock()
			s.ServeHTTP(w, r)
		}))
		srv.EnableHTTP2 = true
		srv.StartTLS()
		defer srv.Close()

		// Controle: o transporte do cliente do servidor de teste negocia
		// HTTP/2 mesmo. É ele que serve de base ao esquema.
		base := srv.Client().Transport.(*http.Transport)
		resp, err := (&http.Client{Transport: base}).Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.Proto != "HTTP/2.0" {
			t.Fatalf("o controle deveria ter ido por HTTP/2, foi %s", resp.Proto)
		}
		mu.Lock()
		protos, s.exchanges = nil, nil
		mu.Unlock()

		sch := newScheme(t, KindNTLM, Params{"username": "ana", "domain": "CORP", "password": s.password}, Options{})
		resp, err = (&http.Client{Transport: sch.Wrap(base, WrapOptions{})}).Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 || fmt.Sprint(protos) != "[HTTP/1.1 HTTP/1.1 HTTP/1.1]" {
			t.Errorf("status %d, protocolos %v, motivo %q", resp.StatusCode, protos, s.reason)
		}
		// O transporte de base não foi alterado: continua falando HTTP/2.
		resp, err = (&http.Client{Transport: base}).Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.Proto != "HTTP/2.0" {
			t.Errorf("o transporte de base passou a falar %s", resp.Proto)
		}
	})
}

// TestNTLMTransportBodyAndOrigin: o corpo vai três vezes, e por isso precisa
// de GetBody; e a conversa só acontece com a origem da primeira requisição.
func TestNTLMTransportBodyAndOrigin(t *testing.T) {
	s := newNTLMServer()
	srv := httptest.NewServer(s)
	defer srv.Close()
	sch := newScheme(t, KindNTLM, Params{"username": "ana", "domain": "CORP", "password": s.password}, Options{})

	body := &trackedBody{Reader: strings.NewReader("corpo")}
	req, _ := http.NewRequest("POST", srv.URL+"/", body)
	_, err := sch.Wrap(testTransport(t), WrapOptions{}).RoundTrip(req)
	if !errors.Is(err, ErrBodyNotReplayable) || !body.closed || len(s.exchanges) != 0 {
		t.Errorf("erro = %v, corpo fechado = %v, %d idas", err, body.closed, len(s.exchanges))
	}

	// Redirecionado para outra origem, o esquema não negocia com ela.
	dest := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/fim"
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dest, http.StatusFound)
	}))
	defer src.Close()
	for _, follow := range []bool{false, true} {
		s.mu.Lock()
		s.exchanges = nil
		s.mu.Unlock()
		cli := &http.Client{Transport: sch.Wrap(testTransport(t), WrapOptions{FollowAuth: follow})}
		resp, err := cli.Get(src.URL + "/inicio")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		wantStatus, wantTrips := 401, 1
		if follow {
			wantStatus, wantTrips = 200, 3
		}
		if resp.StatusCode != wantStatus || len(s.exchanges) != wantTrips {
			t.Errorf("FollowAuth=%v: status %d em %d idas; queria %d em %d", follow, resp.StatusCode, len(s.exchanges), wantStatus, wantTrips)
		}
	}
}
