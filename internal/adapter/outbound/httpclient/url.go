package httpclient

import (
	"net/url"
	"strings"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// resolveSpecURL resolve a URL final — variáveis expandidas, variáveis de
// caminho trocadas, query mesclada, api key de query aplicada — e a
// autenticação em vigor. defaultScheme é o que se assume quando a URL vem sem
// um: `http` numa execução comum, `ws` num socket.
//
// A URL é expandida UMA vez, aqui, e o texto expandido volta junto para quem
// precisa retratá-la mesmo quando ela não se sustenta: com variáveis
// dinâmicas, uma segunda expansão daria outro {{$guid}}, e o retrato mostraria
// uma URL que não foi a tentada.
//
// Nada passa por url.Values: a query sai na ordem escrita, com o que já veio
// codificado intacto e `?flag` sem `=`, como o Postman manda. Assinaturas como
// OAuth 1.0 e AWS SigV4 assinam exatamente o que vai na rede, e uma query
// reordenada no caminho daria assinatura certa para a requisição errada.
func resolveSpecURL(spec Spec, e expander, defaultScheme string) (*url.URL, string, collection.Auth, error) {
	expanded := strings.TrimSpace(e.expand(spec.URL))
	if expanded == "" {
		return nil, expanded, collection.Auth{}, i18n.Errorf("a URL não pode ficar em branco")
	}
	parts, err := splitURL(expanded, defaultScheme)
	if err != nil {
		return nil, expanded, collection.Auth{}, err
	}

	path := substitutePathVars(parts.path, spec.PathVariables, e)
	query := mergeQuery(parts.query, e.expandKV(spec.Query))

	auth := spec.Auth
	if auth.Type == collection.AuthInherit || auth.Type == "" {
		auth = spec.CollectionAuth
	}
	auth = e.expandAuth(auth)
	if isQueryAPIKey(auth) && auth.Key != "" {
		query = query.set(auth.Key, auth.APIValue)
	}

	u := parts.base
	u.RawPath = encodePreservingEscapes(path, needsPathEscape)
	// O Path decodificado tem de corresponder ao RawPath para o net/http usar o
	// RawPath na linha de requisição; o codificador só deixa escapes válidos.
	if p, err := url.PathUnescape(u.RawPath); err == nil {
		u.Path = p
	} else {
		u.Path, u.RawPath = path, ""
	}
	u.RawQuery = query.String()
	u.ForceQuery = parts.hasQuery && u.RawQuery == ""
	if parts.hasFragment {
		u.RawFragment = encodePreservingEscapes(parts.fragment, needsQueryEscape)
		if f, err := url.PathUnescape(u.RawFragment); err == nil {
			u.Fragment = f
		} else {
			u.Fragment, u.RawFragment = parts.fragment, ""
		}
	}
	return u, expanded, auth, nil
}

// urlParts é a URL expandida separada à mão. O caminho, a query e o
// fragmento ficam como texto cru: só o esquema e a autoridade passam pelo
// net/url, porque é ali que ele valida o host e a porta, e é no resto que ele
// reescreveria o que a pessoa escreveu.
type urlParts struct {
	base        *url.URL // esquema, usuário e host
	path        string
	query       string
	hasQuery    bool
	fragment    string
	hasFragment bool
}

func splitURL(raw, defaultScheme string) (urlParts, error) {
	// Só é esquema o `://` que vem antes de qualquer `/`, `?` ou `#`: um
	// `?volta=http://x` na query de uma URL sem esquema não pode ser lido como
	// o esquema dela.
	if i := strings.Index(raw, "://"); i < 0 || strings.ContainsAny(raw[:i], "/?#") {
		raw = defaultScheme + "://" + raw
	}
	var p urlParts
	rest, fragment, hasFragment := strings.Cut(raw, "#")
	p.fragment, p.hasFragment = fragment, hasFragment
	rest, query, hasQuery := strings.Cut(rest, "?")
	p.query, p.hasQuery = query, hasQuery

	scheme, afterScheme, _ := strings.Cut(rest, "://")
	authority := afterScheme
	if i := strings.IndexByte(afterScheme, '/'); i >= 0 {
		authority, p.path = afterScheme[:i], afterScheme[i:]
	}
	base, err := url.Parse(scheme + "://" + authority)
	if err != nil {
		return p, i18n.Errorf("URL inválida: %w", err)
	}
	if base.Host == "" {
		return p, i18n.Errorf("URL inválida: falta o endereço do servidor em %q", scheme+"://"+authority)
	}
	p.base = base
	return p, nil
}

// substitutePathVars aplica as variáveis de caminho com a regra do SDK
// do Postman: só um segmento do caminho que COMEÇA com `:` e tem nome é
// variável; o nome vai até o primeiro `.` (`:arquivo.json` é a variável
// `arquivo` seguida de `.json`). Vale a última linha ligada com aquele nome e
// valor não vazio; sem ela, o segmento segue literal — é o que o Postman manda
// ao servidor, e o que deixa visível no retrato o que faltou definir.
//
// O valor é expandido e codificado como UM segmento: um id com `/` não abre
// um caminho novo.
func substitutePathVars(path string, rows []shared.KeyValue, e expander) string {
	if len(rows) == 0 || !strings.Contains(path, "/:") {
		return path
	}
	values := map[string]string{}
	for _, kv := range rows {
		if kv.Enabled && kv.Key != "" && kv.Value != "" {
			values[kv.Key] = kv.Value
		}
	}
	segments := strings.Split(path, "/")
	for i, seg := range segments {
		if len(seg) < 2 || seg[0] != ':' {
			continue
		}
		name, suffix := seg[1:], ""
		if j := strings.IndexByte(name, '.'); j >= 0 {
			name, suffix = name[:j], name[j:]
		}
		value, ok := values[name]
		if !ok || name == "" {
			continue
		}
		segments[i] = url.PathEscape(e.expand(value)) + suffix
	}
	return strings.Join(segments, "/")
}

// queryPair é um pedaço da query entre dois `&`, como texto cru.
type queryPair struct {
	key, value string
	// noEquals é o `?flag` sem `=`, que não é o mesmo que `?flag=`.
	noEquals bool
}

func (p queryPair) String() string {
	if p.noEquals {
		return p.key
	}
	return p.key + "=" + p.value
}

// queryParams é a query na ordem em que vai para a rede.
type queryParams []queryPair

func (q queryParams) String() string {
	parts := make([]string, len(q))
	for i, p := range q {
		parts[i] = p.String()
	}
	return encodePreservingEscapes(strings.Join(parts, "&"), needsQueryEscape)
}

// parseQuery parte a query crua da URL sem decodificar nada.
func parseQuery(raw string) queryParams {
	if raw == "" {
		return nil
	}
	chunks := strings.Split(raw, "&")
	out := make(queryParams, 0, len(chunks))
	for _, chunk := range chunks {
		key, value, hasEquals := strings.Cut(chunk, "=")
		out = append(out, queryPair{key: key, value: value, noEquals: !hasEquals})
	}
	return out
}

// mergeQuery junta a query escrita na URL com a lista de parâmetros.
//
// Os parâmetros da lista substituem os homônimos que já vinham na URL, em vez
// de somar: a interface mostra os dois lados espelhados, e somar mandaria cada
// parâmetro duas vezes. A substituição acontece no lugar da primeira
// ocorrência, para a ordem escrita sobreviver; chaves só presentes na URL
// ficam, e as só presentes na lista vão para o fim, na ordem da lista.
//
// Os textos da lista são crus, como os da URL (a interface copia um no
// outro): o que já vem codificado fica como está. Só `&` e `#` — e `=` na
// chave — são escapados, porque ali deixariam de ser texto e partiriam a query.
func mergeQuery(raw string, list []shared.KeyValue) queryParams {
	fromURL := parseQuery(raw)
	if len(list) == 0 {
		return fromURL
	}
	byKey := map[string][]shared.KeyValue{}
	var order []string
	for _, kv := range list {
		k := decodedQueryKey(kv.Key)
		if _, seen := byKey[k]; !seen {
			order = append(order, k)
		}
		byKey[k] = append(byKey[k], kv)
	}

	written := map[string]bool{}
	out := make(queryParams, 0, len(fromURL)+len(list))
	for _, p := range fromURL {
		k := decodedQueryKey(p.key)
		rows, inList := byKey[k]
		if !inList {
			out = append(out, p)
			continue
		}
		if written[k] {
			continue
		}
		written[k] = true
		for _, kv := range rows {
			next := queryPairFromKV(kv)
			// A interface reescreve `?flag` como `flag=` na lista; se a URL tinha
			// a forma sem `=` e a lista não deu valor, vale a forma da URL.
			if p.noEquals && kv.Value == "" && len(rows) == 1 {
				next.noEquals = true
			}
			out = append(out, next)
		}
	}
	for _, k := range order {
		if written[k] {
			continue
		}
		for _, kv := range byKey[k] {
			out = append(out, queryPairFromKV(kv))
		}
	}
	return out
}

func queryPairFromKV(kv shared.KeyValue) queryPair {
	return queryPair{
		key:   escapeDelimiters(kv.Key, "&#="),
		value: escapeDelimiters(kv.Value, "&#"),
	}
}

// set troca (ou acrescenta) um parâmetro por um valor literal. Serve à
// api key de query: diferente das linhas da lista, ali o valor é uma
// credencial e não texto de URL, e por isso sai inteiramente codificado — um
// `+` numa chave em base64 chegaria ao servidor como espaço.
func (q queryParams) set(key, value string) queryParams {
	next := queryPair{key: encodeComponent(key), value: encodeComponent(value)}
	target := decodedQueryKey(key)
	out := make(queryParams, 0, len(q)+1)
	placed := false
	for _, p := range q {
		if decodedQueryKey(p.key) != target {
			out = append(out, p)
			continue
		}
		if !placed {
			out = append(out, next)
			placed = true
		}
	}
	if !placed {
		out = append(out, next)
	}
	return out
}

// decodedQueryKey é a forma de comparar chaves: `a%20b`, `a+b` e `a b` são
// o mesmo parâmetro para o servidor. Um escape inválido compara como está.
func decodedQueryKey(k string) string {
	if d, err := url.QueryUnescape(k); err == nil {
		return d
	}
	return k
}

// escapeDelimiters codifica só os bytes de sep, deixando o resto cru.
func escapeDelimiters(s, sep string) string {
	if !strings.ContainsAny(s, sep) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(sep, s[i]) >= 0 {
			writePercentEscape(&b, s[i])
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// needsPathEscape diz se o byte tem de ir codificado num caminho. Fica cru
// tudo que a gramática do RFC 3986 aceita num segmento (e os colchetes, que os
// navegadores deixam passar): o net/http só usa o caminho que recebe se ele
// for uma codificação válida, e senão reescreve o caminho inteiro.
func needsPathEscape(c byte) bool {
	switch {
	case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		return false
	}
	return !strings.ContainsRune("-._~!$&'()*+,;=:@/[]", rune(c))
}

// needsQueryEscape diz se o byte tem de ir codificado na query. É o conjunto
// do Postman (espaço, aspas, apóstrofo, `<`, `>`, `#`) mais o que nenhum
// servidor aceita cru numa linha de requisição: controle, não ASCII e as
// chaves e barras que o RFC 3986 não admite — é por isso que um `{{x}}` sem
// valor vai como `%7B%7Bx%7D%7D`, e não como uma linha que o servidor recusa.
func needsQueryEscape(c byte) bool {
	if c <= ' ' || c >= 0x7f {
		return true
	}
	return strings.IndexByte("\"'<>#\\^`{|}", c) >= 0
}

// encodePreservingEscapes troca por %XX cada byte para o qual needsEscape responde sim, e todo
// `%` que não começa um escape válido. Os escapes que já existiam ficam: o
// que a pessoa codificou à mão é o que ela quer mandar.
func encodePreservingEscapes(s string, needsEscape func(byte) bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' {
			if i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
				b.WriteString(s[i : i+3])
				i += 2
				continue
			}
			writePercentEscape(&b, c)
			continue
		}
		if needsEscape(c) {
			writePercentEscape(&b, c)
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// encodeComponent codifica um valor inteiro, como o encodeURIComponent do
// JavaScript somado aos `!'()*` que o RFC 3986 reserva — a forma que o
// Postman usa para um formulário urlencoded. Espaço vira %20, nunca `+`.
func encodeComponent(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9',
			c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		default:
			writePercentEscape(&b, c)
		}
	}
	return b.String()
}

const upperHex = "0123456789ABCDEF"

func writePercentEscape(b *strings.Builder, c byte) {
	b.WriteByte('%')
	b.WriteByte(upperHex[c>>4])
	b.WriteByte(upperHex[c&0x0f])
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}
