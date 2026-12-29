package script

import (
	"errors"
	"strconv"
	"strings"
)

// Este arquivo é a análise de URL por trás das classes `URL` e
// `URLSearchParams` que o sandbox oferece como globais. As classes são
// JavaScript (bootstrap); o que mora aqui é a parte que depende de bytes:
// separar os componentes, normalizá-los e codificá-los em UTF-8.
//
// Por que não net/url: a classe URL dos navegadores segue o padrão WHATWG, que
// diverge do RFC 3986 justamente nos casos que aparecem em scripts — aceita
// `%` solto no caminho, aceita chaves no host (`https://{{host}}/x`), troca
// `\` por `/`, omite a porta padrão, completa o caminho com `/`. O net/url
// recusaria metade disso com erro.
//
// É um subconjunto do padrão, e as diferenças são deliberadas: nomes de host
// com caracteres fora do ASCII não são convertidos para punycode, e endereços
// IPv4 em formas exóticas (`0x7f.1`) não são normalizados. Nenhuma das duas
// aparece em script de teste de API.

// errInvalidURL é o único erro que a análise devolve: o script só precisa
// saber que a URL não serve, e o texto dela pode conter segredo.
var errInvalidURL = errors.New("Invalid URL")

// urlParts é uma URL já analisada. Os campos de texto guardam o valor como
// ele aparece na URL serializada, isto é, já codificado.
type urlParts struct {
	scheme   string // sem os dois-pontos, em minúsculas
	user     string
	password string
	host     string
	hasHost  bool // separa `foo:/x` (sem host) de `foo:///x` (host vazio)
	port     string
	path     string
	// opaque marca o caminho que não é hierárquico (`mailto:a@b`, `data:...`):
	// não tem segmentos, não resolve referência relativa, não aceita host.
	opaque   bool
	query    *string // nil quando não há `?`
	fragment *string // nil quando não há `#`
}

// defaultPorts lista os esquemas "especiais" do padrão e a porta de cada um.
// Neles o host é obrigatório (menos em file), `\` vale como `/` e a porta
// padrão some da URL serializada.
var defaultPorts = map[string]string{"http": "80", "https": "443", "ws": "80", "wss": "443", "ftp": "21", "file": ""}

func isSpecialScheme(s string) bool {
	_, ok := defaultPorts[s]
	return ok
}

// parseURL interpreta input, resolvendo-a contra base quando ela é
// relativa. base nulo exige uma URL absoluta.
func parseURL(input string, base *urlParts) (*urlParts, error) {
	// O padrão manda aparar controles e espaços das pontas e remover tabs e
	// quebras de linha de qualquer lugar: é o que torna tolerável uma URL
	// colada de um e-mail.
	input = strings.TrimFunc(input, func(r rune) bool { return r <= 0x20 })
	input = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(input)

	scheme, rest, hasScheme := splitScheme(input)
	if !hasScheme {
		if base == nil {
			return nil, errInvalidURL
		}
		return resolveRelative(input, base)
	}

	u := &urlParts{scheme: scheme}
	special := isSpecialScheme(scheme)
	switch {
	case scheme == "file":
		rest = normalizeSlashes(rest)
		if strings.HasPrefix(rest, "//") {
			authority, after := splitAuthority(rest[2:], true)
			if err := u.setAuthority(authority); err != nil {
				return nil, err
			}
			rest = after
		} else {
			u.hasHost = true // file:/x é file:///x
		}
		return u.finish(rest)
	case special:
		// `http:foo` contra uma base de mesmo esquema é referência relativa; é
		// raro, mas é o que o padrão diz, e ignorar faria `http:foo` virar host.
		if base != nil && base.scheme == scheme && !strings.HasPrefix(rest, "/") && !strings.HasPrefix(rest, `\`) {
			return resolveRelative(rest, base)
		}
		// Qualquer quantidade de barras depois do esquema é aceita.
		rest = strings.TrimLeft(rest, `/\`)
		authority, after := splitAuthority(rest, true)
		if err := u.setAuthority(authority); err != nil {
			return nil, err
		}
		if u.host == "" {
			return nil, errInvalidURL
		}
		return u.finish(after)
	case strings.HasPrefix(rest, "//"):
		authority, after := splitAuthority(rest[2:], false)
		if err := u.setAuthority(authority); err != nil {
			return nil, err
		}
		return u.finish(after)
	case strings.HasPrefix(rest, "/"):
		return u.finish(rest)
	default:
		u.opaque = true
		return u.finish(rest)
	}
}

// splitScheme acha `esquema:` no começo da entrada.
func splitScheme(s string) (scheme, rest string, ok bool) {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case i > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'):
		case c == ':' && i > 0:
			return strings.ToLower(s[:i]), s[i+1:], true
		default:
			return "", s, false
		}
	}
	return "", s, false
}

// normalizeSlashes troca `\` por `/` até o começo da consulta ou do fragmento,
// que é onde a troca vale nos esquemas especiais.
func normalizeSlashes(s string) string {
	end := strings.IndexAny(s, "?#")
	if end < 0 {
		end = len(s)
	}
	return strings.ReplaceAll(s[:end], `\`, "/") + s[end:]
}

// splitAuthority separa `usuario:senha@host:porta` do que vem depois.
func splitAuthority(s string, special bool) (authority, rest string) {
	seps := "/?#"
	if special {
		seps = `/\?#`
	}
	if i := strings.IndexAny(s, seps); i >= 0 {
		return s[:i], s[i:]
	}
	return s, ""
}

// setAuthority preenche credenciais, host e porta.
func (u *urlParts) setAuthority(a string) error {
	u.hasHost = true
	if i := strings.LastIndex(a, "@"); i >= 0 {
		creds := a[:i]
		a = a[i+1:]
		user, pass, hasPass := strings.Cut(creds, ":")
		u.user = percentEncode(user, userinfoSet)
		if hasPass {
			u.password = percentEncode(pass, userinfoSet)
		}
	}
	return u.setHostPort(a)
}

// splitHostPort divide `host:porta`, respeitando os colchetes de um
// literal IPv6, e diz se havia porta escrita (mesmo vazia, como em `host:`).
func splitHostPort(a string) (host, port string, hasPort bool, err error) {
	if strings.HasPrefix(a, "[") {
		end := strings.Index(a, "]")
		if end < 0 {
			return "", "", false, errInvalidURL
		}
		rest := a[end+1:]
		if rest == "" {
			return a, "", false, nil
		}
		if rest[0] != ':' {
			return "", "", false, errInvalidURL
		}
		return a[:end+1], rest[1:], true, nil
	}
	if i := strings.LastIndex(a, ":"); i >= 0 {
		return a[:i], a[i+1:], true, nil
	}
	return a, "", false, nil
}

func (u *urlParts) setHostPort(a string) error {
	host, port, _, err := splitHostPort(a)
	if err != nil {
		return err
	}
	h, err := normalizeHost(host, isSpecialScheme(u.scheme))
	if err != nil {
		return err
	}
	p, err := normalizePort(port, u.scheme)
	if err != nil {
		return err
	}
	if u.scheme == "file" && (p != "" || u.user != "" || u.password != "") {
		return errInvalidURL
	}
	if h == "" && (p != "" || u.user != "" || u.password != "") {
		return errInvalidURL
	}
	if u.scheme == "file" && h == "localhost" {
		h = ""
	}
	u.host, u.port = h, p
	return nil
}

// normalizeHost valida o host e o põe na forma serializada.
func normalizeHost(h string, special bool) (string, error) {
	if strings.HasPrefix(h, "[") {
		// Literal IPv6: só confere os caracteres; a forma canônica (compressão
		// de zeros) não muda para onde a requisição vai.
		inner := h[1 : len(h)-1]
		if inner == "" {
			return "", errInvalidURL
		}
		for i := 0; i < len(inner); i++ {
			c := inner[i]
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' || c == ':' || c == '.') {
				return "", errInvalidURL
			}
		}
		return strings.ToLower(h), nil
	}
	if !special {
		// Host opaco: fica como veio, com os controles codificados.
		if strings.ContainsAny(h, " #/<>?@[\\]^|") {
			return "", errInvalidURL
		}
		return percentEncode(h, controlSet), nil
	}
	h = percentDecode(h)
	for _, r := range h {
		if r <= 0x20 || r == 0x7f || strings.ContainsRune("#%/:<>?@[\\]^|", r) {
			return "", errInvalidURL
		}
	}
	return strings.ToLower(h), nil
}

// normalizePort valida a porta e apaga a que é padrão do esquema.
func normalizePort(p, scheme string) (string, error) {
	if p == "" {
		return "", nil
	}
	for i := 0; i < len(p); i++ {
		if p[i] < '0' || p[i] > '9' {
			return "", errInvalidURL
		}
	}
	n, err := strconv.Atoi(p)
	if err != nil || n > 65535 {
		return "", errInvalidURL
	}
	p = strconv.Itoa(n) // tira zeros à esquerda
	if def, ok := defaultPorts[scheme]; ok && def == p {
		return "", nil
	}
	return p, nil
}

// finish recebe o que sobrou depois da autoridade — caminho, consulta e
// fragmento — e termina a URL.
func (u *urlParts) finish(rest string) (*urlParts, error) {
	if i := strings.Index(rest, "#"); i >= 0 {
		u.setFragment(rest[i+1:])
		rest = rest[:i]
	}
	if i := strings.Index(rest, "?"); i >= 0 {
		u.setQuery(rest[i+1:])
		rest = rest[:i]
	}
	if u.opaque {
		u.path = percentEncode(rest, controlSet)
		return u, nil
	}
	u.path = normalizePath(rest, isSpecialScheme(u.scheme))
	return u, nil
}

func (u *urlParts) setQuery(q string) {
	set := querySet
	if isSpecialScheme(u.scheme) {
		set = specialQuerySet
	}
	q = percentEncode(q, set)
	u.query = &q
}

func (u *urlParts) setFragment(f string) {
	f = percentEncode(f, fragmentSet)
	u.fragment = &f
}

// normalizePath resolve os segmentos `.` e `..` e codifica cada um.
func normalizePath(p string, special bool) string {
	if special {
		p = strings.ReplaceAll(p, `\`, "/")
	}
	if p == "" {
		if special {
			return "/"
		}
		return ""
	}
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	out := make([]string, 0, len(parts))
	for i, seg := range parts {
		last := i == len(parts)-1
		switch strings.ToLower(seg) {
		case ".", "%2e":
			if last {
				out = append(out, "")
			}
		case "..", ".%2e", "%2e.", "%2e%2e":
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			if last {
				out = append(out, "")
			}
		default:
			out = append(out, percentEncode(seg, pathSet))
		}
	}
	return "/" + strings.Join(out, "/")
}

// resolveRelative aplica uma referência sem esquema sobre a base.
func resolveRelative(ref string, base *urlParts) (*urlParts, error) {
	if base.opaque {
		// Sobre uma base opaca só dá para trocar o fragmento.
		if !strings.HasPrefix(ref, "#") {
			return nil, errInvalidURL
		}
		u := *base
		u.setFragment(ref[1:])
		return &u, nil
	}
	special := isSpecialScheme(base.scheme)
	if special {
		ref = normalizeSlashes(ref)
	}
	u := &urlParts{scheme: base.scheme}
	inheritAuthority := func() {
		u.user, u.password, u.host, u.hasHost, u.port = base.user, base.password, base.host, base.hasHost, base.port
	}
	switch {
	case strings.HasPrefix(ref, "//"):
		authority, after := splitAuthority(ref[2:], special)
		if err := u.setAuthority(authority); err != nil {
			return nil, err
		}
		if special && base.scheme != "file" && u.host == "" {
			return nil, errInvalidURL
		}
		return u.finish(after)
	case strings.HasPrefix(ref, "/"):
		inheritAuthority()
		return u.finish(ref)
	case ref == "" || ref[0] == '#':
		inheritAuthority()
		u.path, u.query = base.path, base.query
		if ref != "" {
			u.setFragment(ref[1:])
		}
		return u, nil
	case ref[0] == '?':
		inheritAuthority()
		u.path = base.path
		if i := strings.Index(ref, "#"); i >= 0 {
			u.setFragment(ref[i+1:])
			ref = ref[:i]
		}
		u.setQuery(ref[1:])
		return u, nil
	default:
		inheritAuthority()
		// O último segmento da base cede lugar à referência.
		dir := base.path
		if i := strings.LastIndex(dir, "/"); i >= 0 {
			dir = dir[:i+1]
		} else {
			dir = "/"
		}
		return u.finish(dir + ref)
	}
}

// href serializa a URL.
func (u *urlParts) href() string {
	var b strings.Builder
	b.WriteString(u.scheme)
	b.WriteByte(':')
	if u.hasHost {
		b.WriteString("//")
		if u.user != "" || u.password != "" {
			b.WriteString(u.user)
			if u.password != "" {
				b.WriteByte(':')
				b.WriteString(u.password)
			}
			b.WriteByte('@')
		}
		b.WriteString(u.hostWithPort())
	} else if !u.opaque && strings.HasPrefix(u.path, "//") {
		// Sem isto `web+demo:/.//x` voltaria como `web+demo://x`, e o que era
		// caminho seria lido como host.
		b.WriteString("/.")
	}
	b.WriteString(u.path)
	if u.query != nil {
		b.WriteByte('?')
		b.WriteString(*u.query)
	}
	if u.fragment != nil {
		b.WriteByte('#')
		b.WriteString(*u.fragment)
	}
	return b.String()
}

func (u *urlParts) hostWithPort() string {
	if u.port == "" {
		return u.host
	}
	return u.host + ":" + u.port
}

// origin é a tupla esquema/host/porta dos esquemas de rede; os demais têm
// origem opaca, que se serializa como "null".
func (u *urlParts) origin() string {
	switch u.scheme {
	case "http", "https", "ws", "wss", "ftp":
		return u.scheme + "://" + u.hostWithPort()
	}
	return "null"
}

// set implementa os setters da classe URL. Como nos navegadores, um valor
// que não serve é ignorado em silêncio: só `href` lança.
func (u *urlParts) set(part, value string) {
	special := isSpecialScheme(u.scheme)
	noAuthority := !u.hasHost || u.host == "" || u.scheme == "file"
	switch part {
	case "protocol":
		next, _, ok := splitScheme(value + ":")
		if !ok || isSpecialScheme(next) != special {
			return
		}
		if next == "file" && (u.user != "" || u.password != "" || u.port != "") {
			return
		}
		if u.scheme == "file" && u.host == "" {
			return
		}
		u.scheme = next
		if defaultPorts[next] == u.port {
			u.port = ""
		}
	case "username":
		if !noAuthority {
			u.user = percentEncode(value, userinfoSet)
		}
	case "password":
		if !noAuthority {
			u.password = percentEncode(value, userinfoSet)
		}
	case "host", "hostname":
		if u.opaque {
			return
		}
		value, _ = splitAuthority(value, special)
		_, _, hasPort, err := splitHostPort(value)
		if err != nil || part == "hostname" && hasPort {
			return
		}
		cp := *u
		if err := cp.setHostPort(value); err != nil {
			return
		}
		if !hasPort {
			cp.port = u.port // sem porta no valor, fica a que havia
		}
		if cp.host == "" && (special && u.scheme != "file" || u.user != "" || u.password != "" || cp.port != "") {
			return
		}
		cp.hasHost = true
		*u = cp
	case "port":
		if noAuthority {
			return
		}
		if value == "" {
			u.port = ""
			return
		}
		// Vale o prefixo numérico: `8080abc` define 8080.
		end := 0
		for end < len(value) && value[end] >= '0' && value[end] <= '9' {
			end++
		}
		if p, err := normalizePort(value[:end], u.scheme); err == nil && end > 0 {
			u.port = p
		}
	case "pathname":
		if u.opaque {
			return
		}
		// Num setter de caminho, `?` e `#` são texto do caminho, não
		// separadores; codificados antes, passam pela normalização intactos.
		value = strings.NewReplacer("?", "%3F", "#", "%23").Replace(value)
		if !strings.HasPrefix(value, "/") && !(special && strings.HasPrefix(value, `\`)) {
			value = "/" + value
		}
		u.path = normalizePath(value, special)
	case "search":
		if value == "" {
			u.query = nil
			return
		}
		u.setQuery(strings.ReplaceAll(strings.TrimPrefix(value, "?"), "#", "%23"))
	case "hash":
		if value == "" {
			u.fragment = nil
			return
		}
		u.setFragment(strings.TrimPrefix(value, "#"))
	}
}

// Conjuntos de codificação percentual do padrão: quais bytes ASCII viram %XX
// em cada componente. Os controles e tudo que não é ASCII são sempre
// codificados; o que varia é a pontuação.
type encodeSet [128]bool

func newEncodeSet(extras string) *encodeSet {
	var c encodeSet
	for i := range c {
		c[i] = i < 0x20 || i == 0x7f
	}
	for i := 0; i < len(extras); i++ {
		c[extras[i]] = true
	}
	return &c
}

var (
	controlSet      = newEncodeSet("")
	fragmentSet     = newEncodeSet(" \"<>`")
	querySet        = newEncodeSet(" \"#<>")
	specialQuerySet = newEncodeSet(" \"#<>'")
	pathSet         = newEncodeSet(" \"#<>?^`{}")
	userinfoSet     = newEncodeSet(" \"#<>?^`{}/:;=@[\\]|")
)

const upperHex = "0123456789ABCDEF"

// percentEncode codifica os bytes de s que estão no conjunto. O que já
// está codificado (`%41`) fica como está, e um `%` solto também: reescrevê-lo
// mudaria o que o usuário escreveu.
func percentEncode(s string, set *encodeSet) string {
	needed := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 || set[s[i]] {
			needed = true
			break
		}
	}
	if !needed {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 16)
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch >= 0x80 || set[ch] {
			b.WriteByte('%')
			b.WriteByte(upperHex[ch>>4])
			b.WriteByte(upperHex[ch&0x0f])
		} else {
			b.WriteByte(ch)
		}
	}
	return b.String()
}

// percentDecode desfaz %XX onde a sequência é válida e deixa o resto
// como está. Bytes que não formam UTF-8 viram U+FFFD ao chegar ao script.
func percentDecode(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			hi, ok1 := hexValue(s[i+1])
			lo, ok2 := hexValue(s[i+2])
			if ok1 && ok2 {
				b = append(b, hi<<4|lo)
				i += 2
				continue
			}
		}
		b = append(b, s[i])
	}
	return strings.ToValidUTF8(string(b), "�")
}

func hexValue(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
