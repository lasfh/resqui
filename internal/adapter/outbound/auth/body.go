package auth

import (
	"bytes"
	"hash"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// hasBody diz se a requisição leva corpo.
func hasBody(req *http.Request) bool { return req.Body != nil && req.Body != http.NoBody }

// openBody devolve uma leitura nova do corpo, sem consumir a que vai para a
// rede. Sem corpo devolve nil; com corpo e sem GetBody, ErrBodyNotReplayable.
func openBody(req *http.Request) (io.ReadCloser, error) {
	if !hasBody(req) {
		return nil, nil
	}
	if req.GetBody == nil {
		return nil, ErrBodyNotReplayable
	}
	return req.GetBody()
}

// readBody devolve o corpo inteiro. É para os esquemas que precisam dos bytes
// (o formulário do OAuth 1, o corte do EdgeGrid); quem só quer o hash usa
// hashBody, que não guarda uma segunda cópia na memória.
func readBody(req *http.Request) ([]byte, error) {
	rc, err := openBody(req)
	if rc == nil || err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// hashBody escreve o corpo em h. Requisição sem corpo não escreve nada, e
// o resumo que sai é o da sequência vazia — que é o que todos os esquemas
// pedem nesse caso.
func hashBody(req *http.Request, h hash.Hash) error {
	rc, err := openBody(req)
	if rc == nil || err != nil {
		return err
	}
	defer rc.Close()
	_, err = io.Copy(h, rc)
	return err
}

// replaceBody substitui o corpo da requisição. Body, GetBody e ContentLength
// mudam juntos: um Content-Length do corpo antigo faria o transporte recusar o
// envio, e um GetBody antigo reenviaria, num redirecionamento, o que não foi
// assinado.
func replaceBody(req *http.Request, next []byte) {
	closeBody(req)
	req.Body = io.NopCloser(bytes.NewReader(next))
	req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(next)), nil }
	req.ContentLength = int64(len(next))
}

func closeBody(req *http.Request) {
	if req.Body != nil {
		req.Body.Close()
	}
}

// signedURL devolve a URL como os assinadores a enxergam: a da requisição,
// com o host que de fato vai no header Host. O cliente do Go ignora um "Host"
// posto no mapa de headers — o que vale é req.Host —, e é ele que o servidor
// usa para refazer a assinatura.
func signedURL(req *http.Request) *url.URL {
	u := *req.URL
	if req.Host != "" {
		u.Host = req.Host
	}
	return &u
}

// isForm diz se o Content-Type é application/x-www-form-urlencoded,
// ignorando parâmetros (charset) e maiúsculas.
func isForm(req *http.Request) bool {
	ct, _, _ := strings.Cut(req.Header.Get("Content-Type"), ";")
	return strings.EqualFold(strings.TrimSpace(ct), "application/x-www-form-urlencoded")
}

// removePairs devolve uma query (ou um corpo de formulário) sem os pares cujo
// nome é um dos dados. Os que ficam não são tocados: a ordem, o que já veio
// codificado e um `flag` sem `=` continuam byte a byte como o usuário
// escreveu — reordenar ou recodificar aqui quebraria as assinaturas, que
// cobrem exatamente o que vai na rede.
func removePairs(raw string, names ...string) string {
	if raw == "" {
		return ""
	}
	var kept []string
	for p := range strings.SplitSeq(raw, "&") {
		name, _, _ := strings.Cut(p, "=")
		if d, err := url.QueryUnescape(name); err == nil {
			name = d
		}
		if !slices.Contains(names, name) {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, "&")
}

// setPair tira os pares de mesmo nome e acrescenta name=value no fim.
func setPair(raw, name, value string) string {
	return joinPairs(removePairs(raw, name), percentEncode(name)+"="+percentEncode(value))
}

// joinPairs concatena dois trechos de query, qualquer um podendo ser vazio.
func joinPairs(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + "&" + b
}

// pair é um par nome/valor ainda NÃO codificado. As listas são de pares, e não
// mapas, porque nome repetido é legal e entra todas as vezes numa assinatura.
type pair struct{ name, value string }

// percentEncode é a codificação da RFC 3986 que a RFC 5849 §3.6 exige: só
// ALPHA, DIGIT, "-", ".", "_" e "~" passam; todo o resto vira %XX em
// maiúsculas, byte a byte do UTF-8. Nada da biblioteca padrão serve:
// url.QueryEscape troca espaço por "+", e url.PathEscape deixa passar
// "$&+,/:;=@".
func percentEncode(s string) string { return encode(s, false) }

// encode é o percent-encode estrito; slash decide se "/" também passa, que
// é o que o caminho da AWS pede.
func encode(s string, slash bool) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' ||
			c == '-' || c == '.' || c == '_' || c == '~' || (slash && c == '/') {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hexDigits[c>>4])
		b.WriteByte(hexDigits[c&15])
	}
	return b.String()
}

// parseForm separa um application/x-www-form-urlencoded preservando ordem e
// repetições, com "+" lido como espaço. Um par que não decodifica fica como
// veio, em vez de derrubar a requisição inteira.
func parseForm(s string) []pair {
	var out []pair
	for part := range strings.SplitSeq(s, "&") {
		if part == "" {
			continue
		}
		name, value, _ := strings.Cut(part, "=")
		if d, err := url.QueryUnescape(name); err == nil {
			name = d
		}
		if d, err := url.QueryUnescape(value); err == nil {
			value = d
		}
		out = append(out, pair{name, value})
	}
	return out
}
