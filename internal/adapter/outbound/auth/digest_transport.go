package auth

import (
	"net/http"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// digestTransport faz a ida e volta do Digest por baixo do http.Client: manda
// sem credencial, lê o desafio, responde uma vez. Com realm e nonce
// pré-preenchidos, assina já na primeira ida.
type digestTransport struct {
	base http.RoundTripper
	d    *digest
	o    WrapOptions
	sc   scope
}

// isChallenged diz se a resposta pode trazer um desafio a responder. O 401 é o
// status da RFC; o 403 entra porque há servidor que desafia com ele, e o
// Postman responde aos dois. O 407 fica de fora de propósito: quem desafia ali
// é o proxy, e a senha configurada é a do servidor de destino.
func isChallenged(resp *http.Response) bool {
	return resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden
}

// RoundTrip conduz a conversa de uma requisição. Como todo RoundTripper, não
// altera req: cada ida é um clone, e é isso que impede o cliente de levar a
// credencial adiante num redirecionamento.
func (t *digestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	first := req.Clone(req.Context())
	if !t.sc.allows(req.URL) {
		// Outra origem: a senha (mesmo em forma de hash) não é para ela.
		t.o.onOutgoing(first)
		return t.base.RoundTrip(first)
	}
	// usedNonce é o nonce da última ida assinada; vazio enquanto nenhuma foi.
	var usedNonce string
	if t.d.prefilled() {
		if err := signDigest(first, t.d.fromUser()); err != nil {
			closeBody(req)
			return nil, i18n.Errorf("assinar requisição (digest): %w", err)
		}
		usedNonce = t.d.nonce
	}
	t.o.onOutgoing(first)
	resp, err := t.base.RoundTrip(first)
	if err != nil || t.d.noRetry {
		return resp, err
	}

	// No máximo duas respostas a desafio: a do desafio inicial e, se o servidor
	// disser stale=true, mais uma com o nonce novo. Sem stale, um desafio
	// depois de uma resposta assinada é senha errada — insistir só serviria
	// para bloquear a conta.
	for attempt := range 2 {
		if !isChallenged(resp) {
			return resp, nil
		}
		ch, ok := pickDigest(parseChallenges(resp.Header.Values("WWW-Authenticate")))
		if !ok {
			return resp, nil
		}
		stale := strings.EqualFold(ch.Params["stale"], "true")
		if attempt == 1 && !stale {
			return resp, nil
		}
		// Com realm e nonce pré-preenchidos a primeira ida já foi assinada. Se
		// o servidor desafia com o MESMO nonce e sem stale, ele recusou a
		// senha, e não o nonce: responder de novo seria a segunda tentativa
		// com a mesma senha errada. É a guarda do Postman ("não repete se nada
		// mudou"). Um nonce diferente quer dizer que o pré-preenchido envelheceu.
		if usedNonce != "" && !stale && ch.Params["nonce"] == usedNonce {
			return resp, nil
		}
		if hasBody(req) && req.GetBody == nil {
			return resp, nil // corpo que não dá para repetir: devolve o desafio como veio
		}
		t.o.onConsumed(first, resp)
		drain(resp)

		next := req.Clone(req.Context())
		if req.GetBody != nil {
			if next.Body, err = req.GetBody(); err != nil {
				return nil, i18n.Errorf("reabrir o corpo para responder ao desafio (digest): %w", err)
			}
		}
		challengeCookies(t.o.Jar, req.URL, resp, next)
		if err := signDigest(next, t.d.fromChallenge(ch)); err != nil {
			closeBody(next)
			return nil, i18n.Errorf("assinar requisição (digest): %w", err)
		}
		t.o.onOutgoing(next)
		first, usedNonce = next, ch.Params["nonce"]
		if resp, err = t.base.RoundTrip(next); err != nil {
			return nil, err
		}
	}
	return resp, nil
}
