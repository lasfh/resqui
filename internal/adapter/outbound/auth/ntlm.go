package auth

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"encoding/base64"
	"encoding/binary"
	"net/http"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Flags de negociação do [MS-NLMP] §2.2.2.5 que interessam aqui.
const (
	ntlmUnicode         = 0x00000001 // NTLMSSP_NEGOTIATE_UNICODE
	ntlmOEM             = 0x00000002 // NTLM_NEGOTIATE_OEM
	ntlmRequestTarget   = 0x00000004 // NTLMSSP_REQUEST_TARGET
	ntlmSign            = 0x00000010 // NTLMSSP_NEGOTIATE_SIGN
	ntlmSeal            = 0x00000020 // NTLMSSP_NEGOTIATE_SEAL
	ntlmLMKey           = 0x00000080 // NTLMSSP_NEGOTIATE_LM_KEY
	ntlmNTLM            = 0x00000200 // NTLMSSP_NEGOTIATE_NTLM
	ntlmAlwaysSign      = 0x00008000 // NTLMSSP_NEGOTIATE_ALWAYS_SIGN
	ntlmExtendedSession = 0x00080000 // NTLMSSP_NEGOTIATE_EXTENDED_SESSIONSECURITY
	ntlmTargetInfo      = 0x00800000 // NTLMSSP_NEGOTIATE_TARGET_INFO
	ntlmVersion         = 0x02000000 // NTLMSSP_NEGOTIATE_VERSION
	ntlm128             = 0x20000000 // NTLMSSP_NEGOTIATE_128
	ntlmKeyExch         = 0x40000000 // NTLMSSP_NEGOTIATE_KEY_EXCH
	ntlm56              = 0x80000000 // NTLMSSP_NEGOTIATE_56
)

// Ids dos pares AV do TargetInfo ([MS-NLMP] §2.2.2.1).
const (
	avEOL       = 0
	avTimestamp = 7 // MsvAvTimestamp: FILETIME do servidor
)

var ntlmSignature = []byte("NTLMSSP\x00")

// utf16le é o UNICODE() do [MS-NLMP]: UTF-16 little-endian, sem BOM. A
// conversão é de verdade (UTF-8 → runas → UTF-16): alargar cada byte do UTF-8
// para 16 bits, como o curl faz, só funciona com senha em ASCII.
func utf16le(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u))
	for i, v := range u {
		binary.LittleEndian.PutUint16(b[2*i:], v)
	}
	return b
}

func fromUTF16LE(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

func hmacMD5(key []byte, parts ...[]byte) []byte {
	m := hmac.New(md5.New, key)
	for _, p := range parts {
		m.Write(p)
	}
	return m.Sum(nil)
}

// ntowfV1 é o "hash NT": MD4(UNICODE(senha)). Para quem o captura ele vale
// tanto quanto a senha — é calculado a cada handshake e nunca guardado.
func ntowfV1(password string) []byte {
	h := md4(utf16le(password))
	return h[:]
}

// ntowfV2 é HMAC_MD5(NTOWFv1(senha), UNICODE(Uppercase(usuário) + domínio)).
// Só o usuário vai em maiúsculas; o domínio entra como foi escrito.
func ntowfV2(password, user, domain string) []byte {
	return hmacMD5(ntowfV1(password), utf16le(strings.ToUpper(user)+domain))
}

// ntlmFiletime converte para FILETIME: intervalos de 100 ns desde 1601-01-01.
// A conta parte dos segundos, e não de UnixNano, que só é definido entre 1678
// e 2262 e devolveria lixo fora disso.
func ntlmFiletime(t time.Time) uint64 {
	const secondsBetween1601And1970 = 11644473600
	return uint64(t.Unix()+secondsBetween1601And1970)*10_000_000 + uint64(t.Nanosecond()/100)
}

// ntlmV2Temp monta o "temp" (o blob do cliente) do §3.3.2. targetInfo é a
// lista de pares AV que veio no desafio, copiada byte a byte.
func ntlmV2Temp(filetime uint64, clientChallenge, targetInfo []byte) []byte {
	b := []byte{1, 1, 0, 0, 0, 0, 0, 0} // RespType, HiRespType, Z(6)
	b = binary.LittleEndian.AppendUint64(b, filetime)
	b = append(b, clientChallenge...)
	b = append(b, 0, 0, 0, 0)
	b = append(b, targetInfo...)
	return append(b, 0, 0, 0, 0)
}

// ntlmV2Responses calcula NtChallengeResponse, LmChallengeResponse e a
// SessionBaseKey (§3.3.2).
func ntlmV2Responses(key, serverChallenge, clientChallenge, temp []byte) (nt, lm, sessionBaseKey []byte) {
	proof := hmacMD5(key, serverChallenge, temp) // NTProofStr
	nt = append(append([]byte{}, proof...), temp...)
	lm = append(hmacMD5(key, serverChallenge, clientChallenge), clientChallenge...)
	return nt, lm, hmacMD5(key, proof)
}

// ntlmField escreve um campo (Len, MaxLen, Offset) de 8 bytes.
func ntlmField(dst []byte, length, offset int) {
	binary.LittleEndian.PutUint16(dst[0:], uint16(length))
	binary.LittleEndian.PutUint16(dst[2:], uint16(length))
	binary.LittleEndian.PutUint32(dst[4:], uint32(offset))
}

// ntlmClientFlags é o que se oferece no tipo 1. De propósito sem SIGN, SEAL
// nem KEY_EXCH: em HTTP a sessão não é assinada, e pedir isso obrigaria a
// tratar chave de sessão. Também não vão domínio nem estação em OEM, para não
// depender de página de código.
const ntlmClientFlags = ntlmUnicode | ntlmRequestTarget | ntlmNTLM | ntlmAlwaysSign |
	ntlmExtendedSession | ntlmTargetInfo | ntlm128 | ntlm56

// ntlmNegotiate é a NEGOTIATE_MESSAGE (tipo 1) mínima: 32 bytes, sem payload.
func ntlmNegotiate() []byte {
	m := make([]byte, 32)
	copy(m, ntlmSignature)
	binary.LittleEndian.PutUint32(m[8:], 1)
	binary.LittleEndian.PutUint32(m[12:], ntlmClientFlags)
	ntlmField(m[16:], 0, 32) // DomainNameFields
	ntlmField(m[24:], 0, 32) // WorkstationFields
	return m
}

// ntlmChallenge é a CHALLENGE_MESSAGE (tipo 2) já lida.
type ntlmChallenge struct {
	Flags           uint32
	ServerChallenge []byte // 8 bytes
	TargetName      string
	TargetInfo      []byte // pares AV crus, com o terminador
	Timestamp       []byte // MsvAvTimestamp (8 bytes) quando o servidor manda
}

// ntlmSlice lê um campo (Len, MaxLen, Offset) e devolve o pedaço do payload.
// A mensagem vem da rede: todos os limites são conferidos antes de fatiar.
func ntlmSlice(m []byte, pos int) ([]byte, error) {
	if pos+8 > len(m) {
		return nil, i18n.New("ntlm: mensagem do servidor curta demais")
	}
	length := int(binary.LittleEndian.Uint16(m[pos:]))
	offset := int(binary.LittleEndian.Uint32(m[pos+4:]))
	if length == 0 {
		return nil, nil
	}
	if offset < 0 || offset > len(m) || length > len(m)-offset {
		return nil, i18n.New("ntlm: campo da mensagem do servidor aponta para fora dela")
	}
	return m[offset : offset+length], nil
}

// ntlmParseChallenge lê a mensagem tipo 2.
func ntlmParseChallenge(m []byte) (ntlmChallenge, error) {
	var c ntlmChallenge
	if len(m) < 32 || !bytes.Equal(m[:8], ntlmSignature) {
		return c, i18n.New("ntlm: o servidor não mandou uma mensagem NTLMSSP")
	}
	if binary.LittleEndian.Uint32(m[8:]) != 2 {
		return c, i18n.New("ntlm: esperava a mensagem tipo 2 (desafio)")
	}
	c.Flags = binary.LittleEndian.Uint32(m[20:])
	c.ServerChallenge = append([]byte{}, m[24:32]...)
	name, err := ntlmSlice(m, 12)
	if err != nil {
		return c, err
	}
	if c.Flags&ntlmUnicode != 0 {
		c.TargetName = fromUTF16LE(name)
	} else {
		c.TargetName = string(name)
	}
	if c.Flags&ntlmTargetInfo != 0 && len(m) >= 48 {
		if c.TargetInfo, err = ntlmSlice(m, 40); err != nil {
			return c, err
		}
		// Percorre os pares só para achar o carimbo de tempo.
		for p := c.TargetInfo; len(p) >= 4; {
			id, length := binary.LittleEndian.Uint16(p), int(binary.LittleEndian.Uint16(p[2:]))
			if id == avEOL || 4+length > len(p) {
				break
			}
			if id == avTimestamp && length == 8 {
				c.Timestamp = append([]byte{}, p[4:12]...)
			}
			p = p[4+length:]
		}
	}
	return c, nil
}

// ntlmAuthParams é o que entra na AUTHENTICATE_MESSAGE (tipo 3).
type ntlmAuthParams struct {
	User, Domain, Workstation string
	Flags                     uint32
	NT, LM                    []byte
	// SessionKey e Version só existem para reproduzir o exemplo do
	// [MS-NLMP]; em HTTP ficam vazios.
	SessionKey []byte
	Version    []byte // 8 bytes
}

// ntlmAuthenticate monta a mensagem tipo 3. Ordem do payload: domínio,
// usuário, estação, LM, NT, chave de sessão — a mesma do exemplo da
// especificação (a ordem é livre; os campos apontam os deslocamentos).
func ntlmAuthenticate(p ntlmAuthParams) []byte {
	hdr := 64
	if len(p.Version) == 8 {
		hdr = 72
	}
	dom, usr, ws := utf16le(p.Domain), utf16le(p.User), utf16le(p.Workstation)
	m := make([]byte, hdr)
	copy(m, ntlmSignature)
	binary.LittleEndian.PutUint32(m[8:], 3)
	binary.LittleEndian.PutUint32(m[60:], p.Flags)
	copy(m[64:], p.Version)

	pos := hdr
	put := func(field int, data []byte) {
		ntlmField(m[field:], len(data), pos)
		pos += len(data)
	}
	put(28, dom)
	put(36, usr)
	put(44, ws)
	put(12, p.LM)
	put(20, p.NT)
	put(52, p.SessionKey)
	for _, part := range [][]byte{dom, usr, ws, p.LM, p.NT, p.SessionKey} {
		m = append(m, part...)
	}
	return m
}

// ntlmCredentials é o que o usuário informa.
type ntlmCredentials struct {
	User, Password, Domain, Workstation string
}

// ntlmSplitUser aceita DOMINIO\usuario. usuario@dominio (UPN) fica
// inteiro no nome, com domínio vazio, que é como o Windows trata UPN.
func ntlmSplitUser(c ntlmCredentials) (user, domain string) {
	if c.Domain != "" {
		return c.User, c.Domain
	}
	if d, u, ok := strings.Cut(c.User, `\`); ok && d != "" && u != "" {
		return u, d
	}
	return c.User, ""
}

// ntlmRespond gera a mensagem tipo 3 para um desafio. now e
// clientChallenge entram por parâmetro para o teste poder fixá-los.
func ntlmRespond(c ntlmCredentials, type2 []byte, now time.Time, clientChallenge []byte) ([]byte, error) {
	ch, err := ntlmParseChallenge(type2)
	if err != nil {
		return nil, err
	}
	if ch.Flags&ntlmExtendedSession == 0 || len(ch.TargetInfo) == 0 {
		// Sem TargetInfo o servidor só fala NTLMv1 (DES + MD4 puro), que é
		// quebrável. Recusar é mais honesto do que mandar uma resposta fraca
		// sem avisar.
		return nil, i18n.New("ntlm: o servidor só oferece NTLMv1, que o Resqui não fala por ser inseguro")
	}
	user, domain := ntlmSplitUser(c)
	key := ntowfV2(c.Password, user, domain)

	var filetime uint64
	if len(ch.Timestamp) == 8 {
		// Com MsvAvTimestamp usa-se o relógio do SERVIDOR e a resposta LM vai
		// zerada ([MS-NLMP] §3.1.5.1.2).
		filetime = binary.LittleEndian.Uint64(ch.Timestamp)
	} else {
		filetime = ntlmFiletime(now)
	}
	temp := ntlmV2Temp(filetime, clientChallenge, ch.TargetInfo)
	nt, lm, _ := ntlmV2Responses(key, ch.ServerChallenge, clientChallenge, temp)
	if len(ch.Timestamp) == 8 {
		lm = make([]byte, 24)
	}
	// As flags da tipo 3 são as que o servidor aceitou, menos o que não fazemos.
	flags := ch.Flags &^ (ntlmSign | ntlmSeal | ntlmKeyExch | ntlmVersion | ntlmOEM | ntlmLMKey)
	return ntlmAuthenticate(ntlmAuthParams{User: user, Domain: domain, Workstation: c.Workstation, Flags: flags, NT: nt, LM: lm}), nil
}

// ntlmFromHeader acha o token NTLM entre os desafios de WWW-Authenticate.
// hasNTLM diz se o servidor ao menos ofereceu o esquema.
func ntlmFromHeader(values []string) (token []byte, hasNTLM bool, err error) {
	for _, c := range parseChallenges(values) {
		if !strings.EqualFold(c.Scheme, "NTLM") {
			continue
		}
		hasNTLM = true
		if c.Token68 == "" {
			continue
		}
		if token, err = base64.StdEncoding.DecodeString(c.Token68); err != nil {
			return nil, true, i18n.New("ntlm: o token do servidor não é base64 válido")
		}
		return token, true, nil
	}
	return nil, hasNTLM, nil
}

// ntlm é o esquema NTLM (só a versão 2). Ele autentica a conexão, e não a
// requisição: não há o que Sign possa fazer.
type ntlm struct {
	user        string // aceita DOMINIO\usuario
	password    Secret
	domain      string
	workstation string
	// noRetry desliga a negociação (disableRetryRequest).
	noRetry bool
	opts    Options
}

func newNTLM(r *reader, opts Options) *ntlm {
	n := &ntlm{
		user: r.raw("username"), password: r.secret("password"),
		domain: r.text("domain"), workstation: r.text("workstation"),
		noRetry: r.boolean("disableRetryRequest"), opts: opts,
	}
	if n.user == "" {
		r.missing("username")
	}
	return n
}

func (n *ntlm) sign(*http.Request) error { return ErrNeedsChallenge }

func (n *ntlm) wrap(base http.RoundTripper, o WrapOptions) http.RoundTripper {
	// O handshake clona a configuração do transporte (TLS, proxy, discagem)
	// num transporte particular. Com outro tipo de transporte — o de HTTP/2 ou
	// HTTP/3 fixado — não há o que clonar, e a explicação precisa chegar a quem
	// enviar.
	tr, ok := base.(*http.Transport)
	if !ok {
		return failingTransport{i18n.New("autenticar com NTLM: só funciona sobre HTTP/1.1; troque a versão do HTTP da requisição")}
	}
	return &ntlmTransport{base: tr, n: n, o: o, sc: scope{follow: o.FollowAuth}}
}
