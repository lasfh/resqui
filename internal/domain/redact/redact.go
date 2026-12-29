package redact

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// Placeholder é a marca padrão usada pela geração de mocks com IA; o MCP usa •••.
const Placeholder = "‹oculto›"

// Ocultação por nome: valores compostos apenas por {{referências}} permanecem
// visíveis; qualquer outro valor em campo sensível é substituído por mark.

var variableRE = regexp.MustCompile(`\{\{[^{}]*\}\}`)

// OnlyReferences diz se o valor é feito apenas de {{variáveis}} e espaços.
// `{{token}}` passa; `Bearer {{token}}` não, porque o que sobra pode ser
// qualquer coisa, e não é papel desta função julgar o que sobrou.
func OnlyReferences(v string) bool {
	return strings.TrimSpace(variableRE.ReplaceAllString(v, "")) == ""
}

// sensitiveSubstrings são os nomes que costumam carregar credencial. A lista é
// generosa de propósito: ocultar um `Idempotency-Key` ou um `design` à toa não
// custa nada, deixar passar um `X-Empresa-Auth` custa a credencial.
var sensitiveSubstrings = []string{
	"auth", "token", "key", "chave", "secret", "segredo", "senha", "password",
	"cookie", "session", "sessao", "credential", "credencial", "signature", "assinatura",
	"pass", "pwd", "jwt", "assertion", "verifier", "otp", "hmac", "sig", "bearer", "nonce",
}

// exactSensitiveNames só valem pelo nome inteiro: `code` é o código de
// autorização do OAuth na URL de retorno, mas como pedaço pegaria `zipcode` e
// `encoding`; `pin` pegaria `pinned` e `spin`.
var exactSensitiveNames = map[string]bool{"code": true, "pin": true, "sid": true}

// SensitiveName diz se o nome de um campo, header, parâmetro ou variável
// indica um segredo (senha, token, segredo, authorization, cookie, api key…).
func SensitiveName(name string) bool {
	n := strings.ToLower(name)
	for _, p := range sensitiveSubstrings {
		if strings.Contains(n, p) {
			return true
		}
	}
	return exactSensitiveNames[alnumLower(n)]
}

// alnumLower tira separadores e caixa: `X-Code`, `x_code` e `xCode` são
// o mesmo nome escrito por três ferramentas.
func alnumLower(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// Value devolve o valor como está quando ele não passa de referência a
// variável, e mark em qualquer outro caso.
func Value(v, mark string) string {
	if OnlyReferences(v) {
		return v
	}
	return mark
}

// writtenPairRE acha um par chave: valor num corpo escrito à mão — JSON
// (`"password": "x"`), argumentos de GraphQL (`login(senha: "x")`) ou um
// objeto JavaScript —, com o valor em aspas ou numérico.
var writtenPairRE = regexp.MustCompile(`("(?:[^"\\]|\\.)*"|\b[A-Za-z_$][A-Za-z0-9_$-]*)(\s*:\s*)("(?:[^"\\]|\\.)*"|-?[0-9][0-9.eE+-]*)`)

// WrittenBody esconde, num corpo como foi salvo, o valor dos pares de chave
// sensível. O corpo volta como escrito porque quem lê precisa ver a forma do
// que a requisição manda; mas uma requisição de login com `{"senha":
// "hunter2"}` digitado é a senha, e a forma continua legível com `{"senha":
// "•••"}`. Referências {{assim}} continuam como estão.
func WrittenBody(text, mark string) string {
	if text == "" {
		return text
	}
	return writtenPairRE.ReplaceAllStringFunc(text, func(m string) string {
		parts := writtenPairRE.FindStringSubmatch(m)
		key, sep, val := parts[1], parts[2], parts[3]
		if !SensitiveName(strings.Trim(key, `"`)) || OnlyReferences(strings.Trim(val, `"`)) {
			return m
		}
		// Um número oculto vira texto: o que se mostra é a forma, e um PIN
		// numérico não deixa de ser PIN.
		return key + sep + `"` + mark + `"`
	})
}

// formPairRE acha um par nome=valor solto num texto: o corpo de um
// formulário (`usuario=ana&senha=x`), uma query sem a URL em volta
// (`/cb?token=x`), um parâmetro de Content-Type (`; api_key=x`), um cookie
// citado (`"sid=x"`). O valor vai até o separador seguinte (&, ;, espaço) e
// nunca atravessa uma aspa — dentro de uma string JSON o par continua dentro
// dela; a vírgula fica no valor, porque uma senha pode tê-la.
var formPairRE = regexp.MustCompile(`(^|[&;?\s"'(])([^&;=\s"'<>()]+)=([^&;\s"'<>]*)`)

// FormPairs esconde, num texto qualquer, o valor dos pares nome=valor de nome
// sensível — o que WrittenBody (pares chave: valor) e URL (só com esquema) não
// alcançam: um exemplo de resposta em application/x-www-form-urlencoded, um
// caminho relativo com o token na query. Referências {{assim}} e valores
// vazios ficam como estão.
func FormPairs(text, mark string) string {
	if !strings.Contains(text, "=") {
		return text
	}
	return formPairRE.ReplaceAllStringFunc(text, func(m string) string {
		parts := formPairRE.FindStringSubmatch(m)
		prefix, name, val := parts[1], parts[2], parts[3]
		if val == "" || OnlyReferences(val) || !SensitiveName(unescape(name)) {
			return m
		}
		return prefix + name + "=" + mark
	})
}

// URL oculta userinfo, query/fragmento sensíveis e trechos suspeitos do caminho.
// Não usa url.Parse porque URLs com {{baseUrl}} no esquema ou malformadas
// falhariam no parse e vazariam cruas; o corte manual preserva ordem e encoding.
func URL(raw, mark string) string {
	rest, fragment, hasFragment := strings.Cut(raw, "#")
	base, query, hasQuery := strings.Cut(rest, "?")
	var b strings.Builder
	b.WriteString(redactBase(base, mark))
	if hasQuery {
		b.WriteByte('?')
		b.WriteString(redactParamsSep(query, "&", mark))
	}
	if hasFragment {
		b.WriteByte('#')
		if strings.Contains(fragment, "=") {
			b.WriteString(redactParamsSep(fragment, "&", mark))
		} else {
			b.WriteString(redactSegment("", fragment, mark))
		}
	}
	return b.String()
}

// redactBase trata esquema, autoridade e caminho. As credenciais antes do
// host (`https://usuario:senha@host`) somem inteiras: o usuário de uma URL de
// git é, muitas vezes, o próprio token.
func redactBase(base, mark string) string {
	scheme, after, hasAuthority := "", base, false
	switch {
	case strings.Contains(base, "://"):
		i := strings.Index(base, "://")
		scheme, after, hasAuthority = base[:i+3], base[i+3:], true
	case strings.HasPrefix(base, "//"):
		// Relativa ao esquema: `//usuario:senha@host/x`.
		scheme, after, hasAuthority = "//", base[2:], true
	case !strings.HasPrefix(base, "/") && strings.Contains(strings.SplitN(base, "/", 2)[0], "@"):
		// Sem esquema: o Resqui, como o Postman, completa `usuario:senha@host`
		// com http:// na hora de enviar, e o primeiro pedaço é a autoridade.
		hasAuthority = true
	}
	if !hasAuthority {
		return Path(base, mark)
	}
	authority, rest := after, ""
	if j := strings.IndexByte(after, '/'); j >= 0 {
		authority, rest = after[:j], after[j:]
	}
	if k := strings.LastIndexByte(authority, '@'); k >= 0 {
		// Usuário e senha, cada um pela regra de Value: `{{u}}:{{p}}` não
		// revela nada e fica; o literal some, o usuário inclusive.
		user, pass, hasPass := strings.Cut(authority[:k], ":")
		info := Value(user, mark)
		if hasPass {
			info += ":" + Value(pass, mark)
		}
		authority = info + authority[k:]
	}
	return scheme + authority + Path(rest, mark)
}

// sensitiveSegmentNames anunciam que o segmento seguinte é a credencial:
// `/token/abc123`, `/api_key/xyz`. Só pelo nome inteiro — como pedaço, `auth`
// esconderia o id de `/authors/42`.
var sensitiveSegmentNames = map[string]bool{
	"token": true, "apikey": true, "key": true, "secret": true, "password": true,
	"senha": true, "chave": true, "accesstoken": true, "authtoken": true,
	"sessiontoken": true, "session": true, "sessao": true, "segredo": true,
}

// Path esconde do caminho o que tem cara de credencial. A defesa de verdade
// contra o `/bot{{token}}/enviar` resolvido é a ocultação por valor
// (Redactor), que conhece o token; esta pega o que ela não conhece — um token
// escrito à mão, um caminho vindo de uma resposta — por heurística, e por
// isso erra para o lado de esconder.
func Path(p, mark string) string {
	if p == "" {
		return p
	}
	segments := strings.Split(p, "/")
	prev := ""
	for i, s := range segments {
		segments[i] = redactSegment(prev, s, mark)
		prev = s
	}
	return strings.Join(segments, "/")
}

// jwtRE reconhece um JWT (ou JWS compacto): três pedaços em base64url, o
// primeiro começando por `eyJ`, que é `{"` codificado.
var jwtRE = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]*`)

// redactSegment decide um segmento do caminho, sabendo qual veio antes.
func redactSegment(prev, s, mark string) string {
	if s == "" || OnlyReferences(s) {
		return s
	}
	if sensitiveSegmentNames[alnumLower(unescape(prev))] {
		return Value(s, mark)
	}
	// Parâmetros de matriz (`;jsessionid=...`) seguem a regra da query.
	if name, params, ok := strings.Cut(s, ";"); ok && strings.Contains(params, "=") {
		return redactSegment(prev, name, mark) + ";" + redactParamsSep(params, ";", mark)
	}
	if jwtRE.MatchString(s) {
		return jwtRE.ReplaceAllString(s, mark)
	}
	// `bot123456:AAE...` — o formato do Telegram, e de quem imita: um prefixo
	// curto, dois-pontos, e a credencial comprida depois.
	if pre, after, ok := strings.Cut(s, ":"); ok && len(after) >= 16 && looksLikeToken(after) {
		return pre + ":" + mark
	}
	if len(s) >= 32 && looksLikeToken(s) && hasMixedCaseAndDigit(s) {
		return mark
	}
	return s
}

// looksLikeToken diz se o texto só tem os caracteres de um token opaco (base64,
// base64url, hex), sem espaço nem pontuação de frase.
func looksLikeToken(s string) bool {
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("-_.~+=%", r):
		default:
			return false
		}
	}
	return true
}

// hasMixedCaseAndDigit separa um token aleatório em base62 ou base64
// dos ids que aparecem em caminho de verdade: um UUID ou um hash em hex não
// têm maiúsculas, um slug não tem a mistura.
func hasMixedCaseAndDigit(s string) bool {
	var hasUpper, hasLower, hasDigit bool
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z':
			hasUpper = true
		case r >= 'a' && r <= 'z':
			hasLower = true
		case r >= '0' && r <= '9':
			hasDigit = true
		}
	}
	return hasUpper && hasLower && hasDigit
}

// redactParamsSep trata uma query (ou um fragmento, ou os parâmetros de
// matriz) como `a=1&b=2`, preservando a ordem, a codificação e o `?flag` sem
// `=`.
func redactParamsSep(query, sep, mark string) string {
	parts := strings.Split(query, sep)
	for i, p := range parts {
		key, val, hasVal := strings.Cut(p, "=")
		switch {
		case !hasVal:
		case SensitiveName(unescape(key)):
			parts[i] = key + "=" + Value(val, mark)
		case jwtRE.MatchString(unescape(val)):
			parts[i] = key + "=" + mark
		}
	}
	return strings.Join(parts, sep)
}

// unescape lê a forma decodificada de um pedaço de URL para julgar o nome; o
// que não decodifica é julgado como está.
func unescape(s string) string {
	if d, err := url.QueryUnescape(s); err == nil {
		return d
	}
	return s
}
