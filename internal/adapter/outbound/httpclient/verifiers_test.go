package httpclient

// Verificadores do lado do servidor reescritos a partir das especificações,
// sem reutilizar internal/adapter/outbound/auth, para conferir independentemente
// o que chegou pela rede.

import (
	"crypto/ecdsa"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"math/big"
	"math/bits"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf16"
)

// parseQuotedPairs lê `a="1", b=2` — o formato de Digest, OAuth 1 e Hawk.
func parseQuotedPairs(s string) map[string]string {
	out := map[string]string{}
	for len(s) > 0 {
		s = strings.TrimLeft(s, " ,")
		name, rest, ok := strings.Cut(s, "=")
		if !ok {
			break
		}
		name = strings.TrimSpace(name)
		var value string
		if strings.HasPrefix(rest, `"`) {
			var b strings.Builder
			i := 1
			for ; i < len(rest) && rest[i] != '"'; i++ {
				if rest[i] == '\\' && i+1 < len(rest) {
					i++
				}
				b.WriteByte(rest[i])
			}
			value, s = b.String(), rest[min(i+1, len(rest)):]
		} else {
			value, s, _ = strings.Cut(rest, ",")
			value = strings.TrimSpace(value)
		}
		out[name] = value
	}
	return out
}

func md5hex(s string) string {
	h := md5.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

// digestResponse é a conta da RFC 2617 §3.2.2.1 com qop=auth e MD5.
func digestResponse(username, realm, password, method, uri, nonce, nc, cnonce string) string {
	ha1 := md5hex(username + ":" + realm + ":" + password)
	ha2 := md5hex(method + ":" + uri)
	return md5hex(ha1 + ":" + nonce + ":" + nc + ":" + cnonce + ":auth:" + ha2)
}

// strictEncode é o percent-encode da RFC 3986 (só ALPHA, DIGIT, -._~ passam), o
// que a AWS e o OAuth 1 pedem.
func strictEncode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

// queryPairs decodifica uma query (ou um corpo urlencoded) em pares.
func queryPairs(raw string) [][2]string {
	var out [][2]string
	for p := range strings.SplitSeq(raw, "&") {
		if p == "" {
			continue
		}
		k, v, _ := strings.Cut(p, "=")
		dk, _ := url.QueryUnescape(k)
		dv, _ := url.QueryUnescape(v)
		out = append(out, [2]string{dk, dv})
	}
	return out
}

// normalizedPairs codifica e ordena os pares e os junta com `&`: a forma da
// AWS (query canônica) e do OAuth 1 (parâmetros normalizados).
func normalizedPairs(pairs [][2]string) string {
	encoded := make([]string, len(pairs))
	for i, p := range pairs {
		encoded[i] = strictEncode(p[0]) + "=" + strictEncode(p[1])
	}
	slices.Sort(encoded)
	return strings.Join(encoded, "&")
}

func computeHMAC(newHash func() hash.Hash, key []byte, data string) []byte {
	m := hmac.New(newHash, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// verifySigV4 refaz a assinatura AWS Signature Version 4 de uma requisição
// recebida (documentação da AWS, "Create a signed AWS API request").
func verifySigV4(r *http.Request, body []byte, secret string) error {
	authz, ok := strings.CutPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ")
	if !ok {
		return errors.New("sem Authorization AWS4-HMAC-SHA256")
	}
	fields := map[string]string{}
	for part := range strings.SplitSeq(authz, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		fields[k] = v
	}
	_, scope, _ := strings.Cut(fields["Credential"], "/")
	signed := strings.Split(fields["SignedHeaders"], ";")
	var canon strings.Builder
	for _, name := range signed {
		value := strings.Join(r.Header.Values(name), ",")
		if name == "host" {
			value = r.Host
		}
		canon.WriteString(name + ":" + strings.Join(strings.Fields(value), " ") + "\n")
	}
	sum := sha256.Sum256(body)
	bodyHash := hex.EncodeToString(sum[:])
	if h := r.Header.Get("X-Amz-Content-Sha256"); h != "" && h != bodyHash {
		return errors.New("X-Amz-Content-Sha256 não é o hash do corpo recebido")
	}
	path := r.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	canonicalReq := strings.Join([]string{r.Method, path, normalizedPairs(queryPairs(r.URL.RawQuery)),
		canon.String(), fields["SignedHeaders"], bodyHash}, "\n")
	reqSum := sha256.Sum256([]byte(canonicalReq))
	stringToSign := "AWS4-HMAC-SHA256\n" + r.Header.Get("X-Amz-Date") + "\n" + scope + "\n" + hex.EncodeToString(reqSum[:])

	parts := strings.Split(scope, "/") // data/região/serviço/aws4_request
	if len(parts) != 4 {
		return fmt.Errorf("escopo malformado")
	}
	key := []byte("AWS4" + secret)
	for _, p := range parts {
		key = computeHMAC(sha256.New, key, p)
	}
	if want := hex.EncodeToString(computeHMAC(sha256.New, key, stringToSign)); want != fields["Signature"] {
		return errors.New("assinatura AWS não confere")
	}
	return nil
}

// verifyOAuth1 refaz o HMAC-SHA1 da RFC 5849 §3.4, com os parâmetros do
// header, da query e — num formulário — do corpo.
func verifyOAuth1(r *http.Request, body []byte, consumerSecret, tokenSecret string) error {
	var pairs [][2]string
	var signature string
	if authz, ok := strings.CutPrefix(r.Header.Get("Authorization"), "OAuth "); ok {
		for k, v := range parseQuotedPairs(authz) {
			dv, _ := url.PathUnescape(v)
			switch k {
			case "realm":
			case "oauth_signature":
				signature = dv
			default:
				pairs = append(pairs, [2]string{k, dv})
			}
		}
	}
	extract := func(src [][2]string) {
		for _, p := range src {
			if p[0] == "oauth_signature" {
				signature = p[1]
				continue
			}
			pairs = append(pairs, p)
		}
	}
	extract(queryPairs(r.URL.RawQuery))
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		extract(queryPairs(string(body)))
	}
	if signature == "" {
		return errors.New("sem oauth_signature")
	}
	base := strings.ToUpper(r.Method) + "&" + strictEncode("http://"+strings.ToLower(r.Host)+r.URL.EscapedPath()) + "&" + strictEncode(normalizedPairs(pairs))
	want := base64.StdEncoding.EncodeToString(computeHMAC(sha1.New, []byte(strictEncode(consumerSecret)+"&"+strictEncode(tokenSecret)), base))
	if want != signature {
		return errors.New("assinatura OAuth 1 não confere")
	}
	return nil
}

// verifyHawk refaz o mac do Hawk (documentação do Hawk, API.md) com
// SHA-256, e o hash do corpo quando ele vem.
func verifyHawk(r *http.Request, body []byte, key string) error {
	authz, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Hawk ")
	if !ok {
		return errors.New("sem Authorization Hawk")
	}
	p := parseQuotedPairs(authz)
	if p["hash"] != "" {
		mediaType, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
		h := sha256.Sum256([]byte("hawk.1.payload\n" + strings.ToLower(strings.TrimSpace(mediaType)) + "\n" + string(body) + "\n"))
		if base64.StdEncoding.EncodeToString(h[:]) != p["hash"] {
			return errors.New("hash do corpo do Hawk não confere")
		}
	}
	host, port, _ := net.SplitHostPort(r.Host)
	normalized := "hawk.1.header\n" + p["ts"] + "\n" + p["nonce"] + "\n" + r.Method + "\n" + r.RequestURI + "\n" +
		strings.ToLower(host) + "\n" + port + "\n" + p["hash"] + "\n" + p["ext"] + "\n"
	if base64.StdEncoding.EncodeToString(computeHMAC(sha256.New, []byte(key), normalized)) != p["mac"] {
		return errors.New("mac do Hawk não confere")
	}
	return nil
}

// splitJWT separa um JWT compacto e devolve o payload decodificado.
func splitJWT(tok string) (parts []string, payload map[string]any, err error) {
	parts = strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil, nil, errors.New("JWT não tem três partes")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, nil, err
	}
	err = json.Unmarshal(raw, &payload)
	return parts, payload, err
}

// verifyJWTHS256 confere um JWT HS256 (RFC 7515 §5.2).
func verifyJWTHS256(tok, secret string) (map[string]any, error) {
	parts, payload, err := splitJWT(tok)
	if err != nil {
		return nil, err
	}
	if base64.RawURLEncoding.EncodeToString(computeHMAC(sha256.New, []byte(secret), parts[0]+"."+parts[1])) != parts[2] {
		return nil, errors.New("assinatura do JWT não confere")
	}
	return payload, nil
}

// verifyES256 confere um JWT ES256: a assinatura é R||S, 32 bytes cada
// (RFC 7518 §3.4).
func verifyES256(tok string, pub *ecdsa.PublicKey) (header, payload map[string]any, err error) {
	parts, payload, err := splitJWT(tok)
	if err != nil {
		return nil, nil, err
	}
	raw, _ := base64.RawURLEncoding.DecodeString(parts[0])
	if err := json.Unmarshal(raw, &header); err != nil {
		return nil, nil, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		return nil, nil, errors.New("assinatura ES256 malformada")
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return nil, nil, errors.New("assinatura ES256 não confere")
	}
	return header, payload, nil
}

// verifyEdgeGrid refaz o EG1-HMAC-SHA256 da Akamai: a chave de assinatura é
// o TEXTO base64 do HMAC do segredo com o timestamp.
func verifyEdgeGrid(r *http.Request, body []byte, secret string) error {
	authz := r.Header.Get("Authorization")
	base, signature, ok := strings.Cut(authz, "signature=")
	if !ok || !strings.HasPrefix(base, "EG1-HMAC-SHA256 ") {
		return errors.New("sem Authorization EG1-HMAC-SHA256")
	}
	fields := map[string]string{}
	for part := range strings.SplitSeq(strings.TrimPrefix(base, "EG1-HMAC-SHA256 "), ";") {
		k, v, _ := strings.Cut(part, "=")
		fields[k] = v
	}
	bodyHash := ""
	if r.Method == http.MethodPost && len(body) > 0 {
		h := sha256.Sum256(body)
		bodyHash = base64.StdEncoding.EncodeToString(h[:])
	}
	data := strings.Join([]string{r.Method, "http", strings.ToLower(r.Host), r.RequestURI, "", bodyHash, base}, "\t")
	key := base64.StdEncoding.EncodeToString(computeHMAC(sha256.New, []byte(secret), fields["timestamp"]))
	if base64.StdEncoding.EncodeToString(computeHMAC(sha256.New, []byte(key), data)) != signature {
		return errors.New("assinatura EdgeGrid não confere")
	}
	return nil
}

// md4 é o MD4 da RFC 1320, só para o servidor NTLM de teste conferir a
// resposta: a biblioteca padrão não tem MD4.
func md4(msg []byte) []byte {
	a, b, c, d := uint32(0x67452301), uint32(0xefcdab89), uint32(0x98badcfe), uint32(0x10325476)
	bitLen := uint64(len(msg)) * 8
	msg = append(append([]byte(nil), msg...), 0x80)
	for len(msg)%64 != 56 {
		msg = append(msg, 0)
	}
	msg = binary.LittleEndian.AppendUint64(msg, bitLen)
	f := func(x, y, z uint32) uint32 { return x&y | ^x&z }
	g := func(x, y, z uint32) uint32 { return x&y | x&z | y&z }
	h := func(x, y, z uint32) uint32 { return x ^ y ^ z }
	for block := 0; block < len(msg); block += 64 {
		var x [16]uint32
		for i := range x {
			x[i] = binary.LittleEndian.Uint32(msg[block+4*i:])
		}
		aa, bb, cc, dd := a, b, c, d
		round := func(fn func(x, y, z uint32) uint32, add uint32, order [16]int, s [4]int) {
			for i, k := range order {
				switch i % 4 {
				case 0:
					a = bits.RotateLeft32(a+fn(b, c, d)+x[k]+add, s[0])
				case 1:
					d = bits.RotateLeft32(d+fn(a, b, c)+x[k]+add, s[1])
				case 2:
					c = bits.RotateLeft32(c+fn(d, a, b)+x[k]+add, s[2])
				case 3:
					b = bits.RotateLeft32(b+fn(c, d, a)+x[k]+add, s[3])
				}
			}
		}
		round(f, 0, [16]int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}, [4]int{3, 7, 11, 19})
		round(g, 0x5A827999, [16]int{0, 4, 8, 12, 1, 5, 9, 13, 2, 6, 10, 14, 3, 7, 11, 15}, [4]int{3, 5, 9, 13})
		round(h, 0x6ED9EBA1, [16]int{0, 8, 4, 12, 2, 10, 6, 14, 1, 9, 5, 13, 3, 11, 7, 15}, [4]int{3, 9, 11, 15})
		a, b, c, d = a+aa, b+bb, c+cc, d+dd
	}
	out := binary.LittleEndian.AppendUint32(nil, a)
	out = binary.LittleEndian.AppendUint32(out, b)
	out = binary.LittleEndian.AppendUint32(out, c)
	return binary.LittleEndian.AppendUint32(out, d)
}

func utf16le(s string) []byte {
	var out []byte
	for _, u := range utf16.Encode([]rune(s)) {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}

func fromUTF16LE(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

// ntlmField lê um campo `Len(2) MaxLen(2) Offset(4)` de uma mensagem NTLM.
func ntlmField(m []byte, pos int) []byte {
	if len(m) < pos+8 {
		return nil
	}
	size, offset := int(binary.LittleEndian.Uint16(m[pos:])), int(binary.LittleEndian.Uint32(m[pos+4:]))
	if offset+size > len(m) {
		return nil
	}
	return m[offset : offset+size]
}

// ntlmChallenge monta a mensagem tipo 2 ([MS-NLMP] §2.2.1.2) com o desafio e
// um TargetInfo mínimo (domínio, servidor e o fim da lista).
func ntlmChallenge(challenge []byte) []byte {
	pair := func(id uint16, v []byte) []byte {
		b := binary.LittleEndian.AppendUint16(nil, id)
		return append(binary.LittleEndian.AppendUint16(b, uint16(len(v))), v...)
	}
	target := utf16le("SERVIDOR")
	info := append(append(pair(2, utf16le("CORP")), pair(1, utf16le("SERVIDOR"))...), 0, 0, 0, 0)
	const flags = 0x00000001 | 0x00000200 | 0x00008000 | 0x00080000 | 0x00020000 | 0x00800000 | 0x20000000 | 0x80000000
	m := make([]byte, 48)
	copy(m, "NTLMSSP\x00")
	binary.LittleEndian.PutUint32(m[8:], 2)
	binary.LittleEndian.PutUint16(m[12:], uint16(len(target)))
	binary.LittleEndian.PutUint16(m[14:], uint16(len(target)))
	binary.LittleEndian.PutUint32(m[16:], 48)
	binary.LittleEndian.PutUint32(m[20:], flags)
	copy(m[24:], challenge)
	binary.LittleEndian.PutUint16(m[40:], uint16(len(info)))
	binary.LittleEndian.PutUint16(m[42:], uint16(len(info)))
	binary.LittleEndian.PutUint32(m[44:], uint32(48+len(target)))
	return append(append(m, target...), info...)
}

// verifyNTLMv2 confere a mensagem tipo 3 ([MS-NLMP] §3.3.2): NTProofStr =
// HMAC-MD5(NTOWFv2, desafio do servidor ‖ resto da resposta NT).
func verifyNTLMv2(type3, challenge []byte, username, password string) (domain string, err error) {
	if len(type3) < 64 || string(type3[:8]) != "NTLMSSP\x00" || binary.LittleEndian.Uint32(type3[8:]) != 3 {
		return "", errors.New("não é uma mensagem tipo 3")
	}
	nt := ntlmField(type3, 20)
	if len(nt) <= 24 {
		return "", errors.New("resposta NT não é NTLMv2")
	}
	domain, user := fromUTF16LE(ntlmField(type3, 28)), fromUTF16LE(ntlmField(type3, 36))
	if !strings.EqualFold(user, username) {
		return "", errors.New("usuário errado")
	}
	ntowf := computeHMAC(md5.New, md4(utf16le(password)), string(utf16le(strings.ToUpper(user)+domain)))
	proof := computeHMAC(md5.New, ntowf, string(challenge)+string(nt[16:]))
	if !hmac.Equal(proof, nt[:16]) {
		return "", errors.New("NTProofStr não confere")
	}
	return domain, nil
}
