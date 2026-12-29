package postman

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/domain/shared"
)

// URLs são mantidas em texto (com {{variáveis}} e :param) e query à parte; na
// escrita do Postman, raw e componentes saem da mesma fonte. Não usa net/url
// para preservar placeholders e evitar codificação prematura.

// urlParts é uma URL decomposta à maneira do Postman.
type urlParts struct {
	Protocol string
	User     string
	Password string
	HasAuth  bool
	Host     []string
	Port     string
	// Path são os segmentos sem a barra inicial. Nulo é "sem caminho"; [""] é
	// a barra sozinha.
	Path     []string
	Query    []queryPair
	HasQuery bool
	Hash     string
}

// markerOpen e markerClose envolvem cada {{...}} por um caractere de uso privado do Unicode
// enquanto a URL é partida, para que um ".", ":", "/", "?", "#" ou "@" dentro
// do nome de uma variável não seja lido como separador. É o que o parser do
// Postman faz.
const (
	markerOpen  = ''
	markerClose = ''
)

// protectVars devolve s com as variáveis trocadas por marcadores, e a função
// que as devolve a um pedaço qualquer do texto.
func protectVars(s string) (string, func(string) string) {
	// Texto que já traz os marcadores (improvável, mas vem de fora) é partido
	// sem proteção: melhor errar um separador do que trocar um trecho por outro.
	if !strings.Contains(s, "{{") || strings.ContainsRune(s, markerOpen) || strings.ContainsRune(s, markerClose) {
		return s, func(p string) string { return p }
	}
	var saved []string
	var b strings.Builder
	for {
		i := strings.Index(s, "{{")
		if i < 0 {
			break
		}
		j := strings.Index(s[i+2:], "}}")
		if j < 0 {
			break
		}
		end := i + 2 + j + 2
		b.WriteString(s[:i])
		b.WriteRune(markerOpen)
		b.WriteString(strconv.Itoa(len(saved)))
		b.WriteRune(markerClose)
		saved = append(saved, s[i:end])
		s = s[end:]
	}
	b.WriteString(s)
	restore := func(p string) string {
		if !strings.ContainsRune(p, markerOpen) {
			return p
		}
		var out strings.Builder
		for {
			i := strings.IndexRune(p, markerOpen)
			if i < 0 {
				break
			}
			j := strings.IndexRune(p[i:], markerClose)
			if j < 0 {
				break
			}
			num := p[i+len(string(markerOpen)) : i+j]
			out.WriteString(p[:i])
			if n, err := strconv.Atoi(num); err == nil && n >= 0 && n < len(saved) {
				out.WriteString(saved[n])
			} else {
				out.WriteString(p[i : i+j+len(string(markerClose))])
			}
			p = p[i+j+len(string(markerClose)):]
		}
		out.WriteString(p)
		return out.String()
	}
	return b.String(), restore
}

// splitURL decompõe um texto de URL pelos passos do parser do Postman: tira
// os espaços da esquerda, isola o fragmento (depois do primeiro #) e a query
// (depois do primeiro ?), troca \ por /, separa o protocolo (antes de ://), o
// caminho (a partir da primeira /), o usuário (até o último @), a porta
// (depois do último :, se não for parte de um IPv6) e o host, partido em ".".
// Uma diferença deliberada: sem protocolo, a barra inicial é do caminho.
func splitURL(raw string) urlParts {
	s, restore := protectVars(strings.TrimLeft(raw, " \t\r\n"))
	var p urlParts

	if before, after, ok := strings.Cut(s, "#"); ok {
		s, p.Hash = before, restore(after)
	}
	if before, after, ok := strings.Cut(s, "?"); ok {
		s, p.HasQuery = before, true
		for _, pair := range parseQuery(after) {
			pair.key, pair.value = restore(pair.key), restore(pair.value)
			p.Query = append(p.Query, pair)
		}
	}
	s = strings.ReplaceAll(s, `\`, "/")
	// Protocolo vazio ("://h") não é protocolo: a recomposição não escreveria
	// o "://" sem ele.
	if before, after, ok := strings.Cut(s, "://"); ok && before != "" {
		// As barras que sobram depois do protocolo ("http:///x") não são
		// caminho, como no SDK.
		p.Protocol, s = restore(before), strings.TrimLeft(after, "/")
	}
	// Sem protocolo, uma barra no começo é caminho sem host ("/users/:id"), e
	// fica: o SDK a descarta e lê "users" como host, mas aí o raw que ele mesmo
	// recompõe ("/users/:id", de host vazio e caminho) já não é o texto lido,
	// e a URL mudaria a cada ida e volta.

	authority := s
	if i := strings.IndexByte(s, '/'); i >= 0 {
		authority = s[:i]
		for segment := range strings.SplitSeq(s[i+1:], "/") {
			p.Path = append(p.Path, restore(segment))
		}
	}
	// Userinfo sem usuário nem senha ("@h", ":@h") fica no host: a
	// recomposição não escreve userinfo vazio, e a URL mudaria a cada volta.
	if i := strings.LastIndexByte(authority, '@'); i >= 0 {
		if name, password, _ := strings.Cut(authority[:i], ":"); name != "" || password != "" {
			p.User, p.Password, p.HasAuth = restore(name), restore(password), true
			authority = authority[i+1:]
		}
	}
	// Dois-pontos no fim, sem porta depois, fica no host: o SDK o tomaria por
	// porta vazia e a recomposição o perderia, mudando a URL a cada volta.
	if i := strings.LastIndexByte(authority, ':'); i >= 0 && i < len(authority)-1 && !strings.Contains(authority[i+1:], "]") {
		p.Port = restore(authority[i+1:])
		authority = authority[:i]
	}
	if authority != "" {
		for part := range strings.SplitSeq(authority, ".") {
			p.Host = append(p.Host, restore(part))
		}
	}
	return p
}

// base recompõe a URL sem a query, que no Resqui mora numa lista à parte. O
// fragmento fica, no fim. É o toString do SDK do Postman sem o passo da query.
func (p urlParts) base() string {
	var b strings.Builder
	if p.Protocol != "" {
		b.WriteString(p.Protocol)
		b.WriteString("://")
	}
	if p.HasAuth && (p.User != "" || p.Password != "") {
		b.WriteString(p.User)
		if p.Password != "" {
			b.WriteString(":")
			b.WriteString(p.Password)
		}
		b.WriteString("@")
	}
	b.WriteString(strings.Join(p.Host, "."))
	if p.Port != "" {
		b.WriteString(":")
		b.WriteString(p.Port)
	}
	if len(p.Path) > 0 {
		b.WriteString("/")
		b.WriteString(strings.Join(p.Path, "/"))
	}
	// Fragmento vazio ("x#") não se escreve, como no toString do SDK: o url.hash
	// sai vazio na exportação, e um raw com o "#" solto diria outra coisa que os
	// componentes.
	if p.Hash != "" {
		b.WriteString("#")
		b.WriteString(p.Hash)
	}
	return b.String()
}

// String recompõe a URL inteira, com os parâmetros dados (só os ligados) entre
// o caminho e o fragmento. O "?" aparece se houver ao menos um parâmetro.
func (p urlParts) String(query []queryPair) string {
	base := p.base()
	if len(query) == 0 {
		return base
	}
	frag := ""
	if p.Hash != "" {
		base, frag = strings.TrimSuffix(base, "#"+p.Hash), "#"+p.Hash
	}
	return base + "?" + joinQuery(query) + frag
}

// joinQuery escreve pares de query: "chave" (valor nulo), "chave=" ou
// "chave=valor". Como no SDK, só o que partiria o texto em outro lugar é
// codificado — "&", "#" e "=" na chave, "&" e "#" no valor —, e nada dentro
// de {{variáveis}}.
func joinQuery(pairs []queryPair) string {
	var b strings.Builder
	for i, pair := range pairs {
		if i > 0 {
			b.WriteString("&")
		}
		b.WriteString(encodeQueryPart(pair.key, "&#="))
		if !pair.null {
			b.WriteString("=")
			b.WriteString(encodeQueryPart(pair.value, "&#"))
		}
	}
	return b.String()
}

// encodeQueryPart troca por %XX os caracteres de special que aparecem em s
// fora de {{...}}.
func encodeQueryPart(s, special string) string {
	if !strings.ContainsAny(s, special) {
		return s
	}
	var b strings.Builder
	for s != "" {
		if strings.HasPrefix(s, "{{") {
			if end := strings.Index(s[2:], "}}"); end >= 0 {
				b.WriteString(s[:end+4])
				s = s[end+4:]
				continue
			}
		}
		c := s[0]
		if strings.IndexByte(special, c) >= 0 {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
		s = s[1:]
	}
	return b.String()
}

// cutQuery separa a query de um texto de URL, fora de {{variáveis}}: devolve a
// URL sem ela (com o fragmento, se houver) e os pares.
func cutQuery(raw string) (string, []queryPair) {
	p := splitURL(raw)
	if !p.HasQuery {
		return raw, nil
	}
	s, restore := protectVars(raw)
	before, after, _ := strings.Cut(s, "#")
	base, _, _ := strings.Cut(before, "?")
	out := restore(base)
	if strings.Contains(s, "#") {
		out += "#" + restore(after)
	}
	return out, p.Query
}

// partsFromPostman monta a URL decomposta a partir de um url objeto do arquivo.
func partsFromPostman(u pmURL) urlParts {
	p := urlParts{
		Protocol: u.Protocol, User: u.User, Password: u.Password, HasAuth: u.HasAuth,
		Host: u.Host, Port: u.Port, Hash: u.Hash,
	}
	if u.HasPath {
		p.Path = []string(u.Path)
		if p.Path == nil {
			p.Path = []string{}
		}
	}
	return p
}

// PathVariable separa o nome de uma variável de caminho do segmento, pela
// regra do SDK do Postman: o segmento precisa começar com ":" e ter ao menos
// mais um caractere; o nome vai até o primeiro "." (o resto, como ".json", é
// sufixo). "a:id" e ":" não são variáveis. Exportada porque o runner e o
// servidor mock precisam da mesma regra para casar e trocar segmentos.
func PathVariable(segment string) (name, suffix string, ok bool) {
	rest, hasColon := strings.CutPrefix(segment, ":")
	if !hasColon {
		return "", "", false
	}
	if i := strings.IndexByte(rest, '.'); i >= 0 {
		name, suffix = rest[:i], rest[i:]
	} else {
		name = rest
	}
	if name == "" {
		return "", "", false
	}
	return name, suffix, true
}

// PathVariableNames lista, sem repetição e na ordem do caminho, as variáveis
// de caminho de uma URL. Só o caminho é examinado: ":8080" é porta, e
// "?a=:b" é query.
func PathVariableNames(rawURL string) []string {
	var names []string
	seen := map[string]bool{}
	for _, segment := range splitURL(rawURL).Path {
		if name, _, ok := PathVariable(segment); ok && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	return names
}

// completePathVariables acrescenta, com valor vazio, as variáveis que o
// caminho cita e a lista não tem. É o que o Postman faz ao ler uma URL em
// texto, e o que deixa a tela mostrar a linha para a pessoa preencher.
func completePathVariables(rawURL string, vars []shared.KeyValue) []shared.KeyValue {
	present := make(map[string]bool, len(vars))
	for _, v := range vars {
		present[v.Key] = true
	}
	for _, name := range PathVariableNames(rawURL) {
		if !present[name] {
			vars = append(vars, shared.KeyValue{Key: name, Enabled: true})
		}
	}
	return vars
}

// applyPathVariables troca os segmentos :nome pelo valor, como o Postman faz
// ao montar a URL de envio: só quando a variável existe e tem valor; o sufixo
// (".json") fica. Devolve uma cópia.
func applyPathVariables(p urlParts, vars pmParams) urlParts {
	if len(vars) == 0 || len(p.Path) == 0 {
		return p
	}
	values := make(map[string]string, len(vars))
	for _, v := range vars {
		values[v.Key] = v.Value
	}
	path := make([]string, len(p.Path))
	for i, segment := range p.Path {
		path[i] = segment
		if name, suffix, ok := PathVariable(segment); ok && values[name] != "" {
			path[i] = values[name] + suffix
		}
	}
	p.Path = path
	return p
}
