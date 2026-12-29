package curl

import (
	"encoding/base64"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// toRequest traduz o que o comando pede para uma requisição do Resqui.
func (c *parsedCommand) toRequest(split splitResult, warn *warnings) (collection.Request, error) {
	rawURL, err := c.resolveURL(warn)
	if err != nil {
		return collection.Request{}, err
	}

	hs := c.parseHeaders(warn)
	body := c.buildBody(split, hs, &rawURL, warn)
	method := c.resolveMethod(warn)
	// Os cookies saem dos headers antes da autenticação só por ordem de
	// leitura: nenhum dos dois depende do outro.
	cookies := c.parseCookies(hs, warn)
	auth := c.buildAuth(hs, warn)

	return collection.Request{
		Name:    requestNameLocalized(rawURL, warn.locale),
		Method:  method,
		URL:     rawURL,
		Headers: hs.list,
		Cookies: cookies,
		Body:    body,
		Auth:    auth,
		Options: c.buildOptions(warn),
	}, nil
}

// resolveURL escolhe a URL. O curl aceita várias e faz uma requisição para cada
// uma; uma requisição do Resqui tem um endereço só, e fica com o primeiro.
func (c *parsedCommand) resolveURL(warn *warnings) (string, error) {
	var urls []string
	for _, u := range c.urls {
		if u = strings.TrimSpace(u); u != "" {
			urls = append(urls, u)
		}
	}
	if len(urls) == 0 {
		return "", ErrNoURL
	}
	rawURL := urls[0]
	if len(urls) > 1 {
		// O argumento de uma opção que o importador não conhece vem antes da
		// URL e é lido como uma; entre as candidatas, a que tem esquema é
		// quase sempre a de verdade.
		if i := slices.IndexFunc(urls, func(u string) bool { return strings.Contains(u, "://") }); i >= 0 {
			rawURL = urls[i]
		}
		warn.add("O comando tem mais de uma URL (ou um argumento solto que foi lido como URL): só uma foi importada, a primeira com esquema (http://...) ou, sem nenhuma, a primeira.")
	}

	if !c.globOff && hasGlobPattern(rawURL) {
		warn.add("A URL tem um padrão que o curl expandiria em várias requisições ({a,b} ou [1-3]): ele ficou como texto.")
	}

	// `--url-query` acrescenta à query, com a mesma sintaxe de
	// `--data-urlencode`; um `+` na frente manda o resto sem codificar.
	var parts []string
	for _, q := range c.queries {
		if raw, ok := strings.CutPrefix(q, "+"); ok {
			parts = append(parts, raw)
			continue
		}
		p := parseURLEncodedPart(q)
		if p.file != "" {
			warn.add("Um --url-query lê o valor do arquivo %s, que o Resqui não abre: ele foi ignorado.", quoteForWarning(p.file))
			continue
		}
		parts = append(parts, p.encoded())
	}
	return appendQuery(rawURL, strings.Join(parts, "&")), nil
}

// appendQuery acrescenta query à URL, antes do fragmento, com `?` ou `&` conforme
// ela já tenha query ou não — é o que o curl faz com `-G` e `--url-query`.
func appendQuery(rawURL, query string) string {
	if query == "" {
		return rawURL
	}
	fragment := ""
	if i := strings.IndexByte(rawURL, '#'); i >= 0 {
		rawURL, fragment = rawURL[:i], rawURL[i:]
	}
	sep := "?"
	switch {
	case strings.HasSuffix(rawURL, "?") || strings.HasSuffix(rawURL, "&"):
		sep = ""
	case strings.Contains(rawURL, "?"):
		sep = "&"
	}
	return rawURL + sep + query + fragment
}

// hasGlobPattern diz se a URL tem um padrão de globbing do curl: `{a,b}` ou `[1-3]`.
// As chaves duplas das variáveis do Resqui e os colchetes de um endereço IPv6
// não contam.
func hasGlobPattern(rawURL string) bool {
	noVars := strings.NewReplacer("{{", "", "}}", "").Replace(rawURL)
	if openIdx := strings.IndexByte(noVars, '{'); openIdx >= 0 {
		if closeIdx := strings.IndexByte(noVars[openIdx:], '}'); closeIdx > 0 &&
			strings.Contains(noVars[openIdx:openIdx+closeIdx], ",") {
			return true
		}
	}
	for rest := rawURL; ; {
		openIdx := strings.IndexByte(rest, '[')
		if openIdx < 0 {
			return false
		}
		rest = rest[openIdx+1:]
		// Uma faixa do curl é curta (`[001-100:5]`); procurar o `]` só por
		// perto evita varrer a URL inteira a cada colchete aberto.
		closeIdx := strings.IndexByte(window(rest, 0, 64), ']')
		if closeIdx < 0 {
			continue
		}
		inner := rest[:closeIdx]
		from, to, ok := strings.Cut(inner, "-")
		if ok && from != "" && to != "" && !strings.Contains(inner, ":") {
			return true
		}
		if ok && from != "" && to != "" {
			// `[1-10:2]` tem passo depois dos dois-pontos; um IPv6 não tem hífen.
			if _, _, hasStep := strings.Cut(to, ":"); hasStep && !strings.Contains(from, ":") {
				return true
			}
		}
	}
}

// headerList é a lista de headers em montagem, na ordem do comando.
type headerList struct {
	list []shared.KeyValue
}

func (h *headerList) get(name string) (string, bool) {
	for _, kv := range h.list {
		if strings.EqualFold(kv.Key, name) {
			return kv.Value, true
		}
	}
	return "", false
}

func (h *headerList) has(name string) bool {
	_, ok := h.get(name)
	return ok
}

func (h *headerList) remove(name string) {
	kept := h.list[:0]
	for _, kv := range h.list {
		if !strings.EqualFold(kv.Key, name) {
			kept = append(kept, kv)
		}
	}
	h.list = kept
}

func (h *headerList) append(name, value string) {
	h.list = append(h.list, shared.KeyValue{Key: name, Value: value, Enabled: true})
}

// parseHeaders interpreta cada `-H`, mais as opções que são atalho para um
// header (`-A`, `-e`, `-r`). Os avisos nunca repetem o texto de um header que
// não pôde ser lido: mal dividido, ele pode ser justamente o token.
func (c *parsedCommand) parseHeaders(warn *warnings) *headerList {
	hs := &headerList{list: []shared.KeyValue{}}

	for _, arg := range c.headers {
		if strings.HasPrefix(arg, "@") {
			warn.add("Um -H lê os headers de um arquivo (%s), que o Resqui não abre: eles não foram importados.", quoteForWarning(arg[1:]))
			continue
		}

		colon := strings.IndexByte(arg, ':')
		if colon < 0 {
			// `Nome;` é como o curl escreve um header de valor vazio.
			if name, ok := strings.CutSuffix(strings.TrimSpace(arg), ";"); ok && isToken(name) {
				hs.append(name, "")
			} else {
				warn.add("Um -H sem dois-pontos não é um header e foi ignorado.")
			}
			continue
		}
		if colon == 0 {
			warn.add("Os pseudo-headers do HTTP/2 (como :authority e :method) não são headers de verdade e foram ignorados.")
			continue
		}

		name := strings.TrimSpace(arg[:colon])
		value := strings.TrimSpace(arg[colon+1:])
		if !isToken(name) {
			warn.add("Um -H com nome de header inválido foi ignorado.")
			continue
		}
		if strings.ContainsAny(value, "\r\n") {
			warn.add("O header %s tinha quebra de linha no valor, o que o HTTP não permite: ela foi trocada por espaço.", name)
			value = strings.Join(strings.FieldsFunc(value, func(r rune) bool { return r == '\r' || r == '\n' }), " ")
		}
		if value == "" {
			// `Nome:` não manda header vazio: pede ao curl que deixe de mandar
			// o header que ele mandaria por conta própria.
			warn.add("O header %s veio sem valor, que é como se pede ao curl para não enviá-lo: foi ignorado.", name)
			continue
		}

		switch {
		case strings.EqualFold(name, "Accept-Encoding"):
			// Com o header escrito à mão o transporte deixa de descomprimir a
			// resposta sozinho, e o corpo apareceria como bytes embaralhados.
			warn.add("O header Accept-Encoding foi descartado: o Resqui negocia a compressão sozinho, e com ele escrito à mão a resposta chegaria comprimida.")
			continue
		case strings.EqualFold(name, "Content-Length"):
			warn.add("O header Content-Length foi descartado: o tamanho do corpo é calculado no envio.")
			continue
		}
		hs.append(name, value)
	}

	// Um header escrito com -H vence o atalho, como no curl.
	if c.userAgent != nil && *c.userAgent != "" && !hs.has("User-Agent") {
		hs.append("User-Agent", stripNewlines(*c.userAgent))
	}
	if c.referer != nil && !hs.has("Referer") {
		// `;auto` pede ao curl que atualize o Referer a cada redirecionamento.
		if referer := strings.TrimSpace(strings.TrimSuffix(*c.referer, ";auto")); referer != "" {
			hs.append("Referer", stripNewlines(referer))
		}
	}
	if c.byteRange != nil && *c.byteRange != "" && !hs.has("Range") {
		hs.append("Range", "bytes="+stripNewlines(*c.byteRange))
	}
	if c.compressed {
		warn.add("A opção --compressed foi descartada: o Resqui já pede e desfaz a compressão sozinho.")
	}
	return hs
}

// stripNewlines tira as quebras de linha de um valor que vai virar header.
func stripNewlines(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}

// isToken diz se s é um token do HTTP (RFC 9110, 5.6.2): o formato de um nome
// de header e de um método.
func isToken(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		c := s[i]
		alnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !alnum && strings.IndexByte("!#$%&'*+-.^_`|~", c) < 0 {
			return false
		}
	}
	return true
}

// quoteForWarning prepara um nome vindo do comando — de arquivo, de campo — para entrar
// num aviso: entre aspas, sem caracteres de controle e com tamanho limitado.
func quoteForWarning(s string) string {
	const maxLen = 120
	clean := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	if utf8.RuneCountInString(clean) > maxLen {
		clean = string([]rune(clean)[:maxLen]) + "…"
	}
	return `"` + clean + `"`
}

// resolveMethod deduz o método. `-X` vence; sem ele vale a ordem do curl: `-T` é
// PUT, `-I` é HEAD, `-G` é GET, dados ou formulário são POST, e o resto é GET.
func (c *parsedCommand) resolveMethod(warn *warnings) string {
	hasData := len(c.data) > 0 || len(c.fields) > 0

	if raw := strings.TrimSpace(c.method); raw != "" {
		if isToken(raw) {
			return strings.ToUpper(raw)
		}
		warn.add("O método pedido com -X não é um método HTTP válido e foi ignorado.")
	}
	switch {
	case c.upload != nil:
		return "PUT"
	case c.head:
		if hasData && !c.get {
			warn.add("O comando pede HEAD (-I) e também envia dados, o que o curl recusa: ficou HEAD, com o corpo.")
		}
		return "HEAD"
	case c.get:
		return "GET"
	case hasData:
		return "POST"
	}
	return "GET"
}

// parseCookies monta a lista de cookies. Eles têm lugar próprio na requisição do
// Resqui, fora dos headers, e é para lá que vão os de `-b` e os de um header
// Cookie escrito à mão.
func (c *parsedCommand) parseCookies(hs *headerList, warn *warnings) []shared.KeyValue {
	cookies := []shared.KeyValue{}

	// Com um header Cookie no comando o curl não manda os de `-b`.
	if val, ok := hs.get("Cookie"); ok {
		if pairs, complete := parseCookiePairs(val); complete {
			hs.remove("Cookie")
			return append(cookies, pairs...)
		}
		// Um par sem `=` não cabe na lista sem mudar o que é enviado: o header
		// fica como header.
		return cookies
	}

	for _, arg := range c.cookies {
		if !strings.Contains(arg, "=") {
			// Sem `=`, o argumento é o nome de um arquivo de cookies.
			warn.add("Um -b aponta para um arquivo de cookies, que o Resqui não lê: para guardar os cookies entre uma execução e outra, ligue o guarda-cookies nas opções.")
			continue
		}
		pairs, _ := parseCookiePairs(arg)
		cookies = append(cookies, pairs...)
	}
	if len(cookies) > maxFields {
		cookies = cookies[:maxFields]
	}
	return cookies
}

// parseCookiePairs separa `a=1; b=2`. O segundo valor diz se todo par tinha `=`.
func parseCookiePairs(s string) ([]shared.KeyValue, bool) {
	var pairs []shared.KeyValue
	complete := true
	for pair := range strings.SplitSeq(s, ";") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		name, val, hasEq := strings.Cut(pair, "=")
		if !hasEq {
			complete = false
		}
		pairs = append(pairs, shared.KeyValue{Key: strings.TrimSpace(name), Value: strings.TrimSpace(val), Enabled: true})
	}
	return pairs, complete && len(pairs) > 0
}

// buildAuth decide o bloco de autenticação.
//
// Um header Authorization escrito no comando vence `-u`, como no curl. Quando
// ele é Bearer, ou um Basic que se deixa decodificar, vira autenticação do
// Resqui — o token passa a morar no lugar em que a interface o mascara e em
// que uma variável o substitui. Qualquer outro esquema fica como header, e
// então o tipo é `none`: com `inherit`, a autenticação da coleção onde a
// requisição for salva passaria por cima dele no envio.
func (c *parsedCommand) buildAuth(hs *headerList, warn *warnings) collection.Auth {
	if val, ok := hs.get("Authorization"); ok {
		if c.user != nil || c.bearer != nil {
			warn.add("O comando traz um header Authorization e também credenciais em opção (-u ou --oauth2-bearer): o curl manda o header, e foi ele o importado.")
		}
		scheme, credential, _ := strings.Cut(strings.TrimSpace(val), " ")
		credential = strings.TrimSpace(credential)
		switch {
		case strings.EqualFold(scheme, "Bearer") && credential != "":
			hs.remove("Authorization")
			return collection.Auth{Type: collection.AuthBearer, Token: credential}
		case strings.EqualFold(scheme, "Basic"):
			if user, pass, ok := decodeBasicAuth(credential); ok {
				hs.remove("Authorization")
				return collection.Auth{Type: collection.AuthBasic, Username: user, Password: pass}
			}
		}
		return collection.Auth{Type: collection.AuthNone}
	}

	if c.awsSigV4 != nil {
		return c.buildAWSAuth(warn)
	}
	if c.bearer != nil && *c.bearer != "" {
		return collection.Auth{Type: collection.AuthBearer, Token: *c.bearer}
	}
	if c.user == nil {
		return collection.Auth{Type: collection.AuthInherit}
	}

	// A senha pode ter dois-pontos: só o primeiro separa.
	user, pass, _ := strings.Cut(*c.user, ":")
	auth := collection.Auth{Type: collection.AuthBasic, Username: user, Password: pass}
	switch c.authScheme {
	case optDigest:
		auth.Type = collection.AuthDigest
	case optNTLM:
		auth.Type = collection.AuthNTLM
	case optNegotiate:
		warn.add("O Resqui não faz autenticação Negotiate (Kerberos): as credenciais de -u não foram importadas.")
		return collection.Auth{Type: collection.AuthInherit}
	case optAnyAuth:
		warn.add("Com --anyauth o curl escolhe o esquema pela resposta do servidor: as credenciais foram importadas como Basic; troque o tipo se o servidor pedir outro.")
	}
	return auth
}

// buildAWSAuth traduz `--aws-sigv4 "aws:amz:região:serviço"` com
// `-u chave:segredo`. Os nomes dos parâmetros são os do Postman.
func (c *parsedCommand) buildAWSAuth(warn *warnings) collection.Auth {
	if c.user == nil {
		warn.add("O comando pede assinatura AWS (--aws-sigv4) sem as credenciais em -u: a autenticação não foi importada.")
		return collection.Auth{Type: collection.AuthInherit}
	}
	accessKey, secretKey, _ := strings.Cut(*c.user, ":")
	auth := collection.Auth{Type: collection.AuthAWSv4}
	auth.SetParam("accessKey", accessKey)
	auth.SetParam("secretKey", secretKey)

	// provedor1[:provedor2[:região[:serviço]]]
	parts := strings.Split(*c.awsSigV4, ":")
	if len(parts) > 2 {
		auth.SetParam("region", parts[2])
	}
	if len(parts) > 3 {
		auth.SetParam("service", parts[3])
	}
	if len(parts) < 4 {
		warn.add("O comando deixa o curl deduzir a região ou o serviço da AWS pelo endereço: confira os dois na autenticação.")
	}
	return auth
}

// decodeBasicAuth abre o `usuário:senha` de um Authorization: Basic. Só
// aceita o que, codificado de novo, dá exatamente o texto original: assim o
// header que o Resqui monta no envio é idêntico ao do comando.
func decodeBasicAuth(credential string) (string, string, bool) {
	raw, err := base64.StdEncoding.DecodeString(credential)
	if err != nil || !utf8.Valid(raw) {
		return "", "", false
	}
	if base64.StdEncoding.EncodeToString(raw) != credential {
		return "", "", false
	}
	user, pass, ok := strings.Cut(string(raw), ":")
	if !ok || strings.ContainsAny(string(raw), "\x00\r\n") {
		return "", "", false
	}
	return user, pass, true
}

// buildOptions traduz as opções de execução. Só entra o que o comando disse: campo
// que ele não mencionou fica nulo, e a requisição segue a coleção.
//
// Em particular, a falta de `-L` não desliga os redirecionamentos. No curl
// não seguir é o padrão, e no Resqui seguir é; gravar `false` seria a tradução
// ao pé da letra, e surpreenderia quem cola um comando copiado do navegador.
func (c *parsedCommand) buildOptions(warn *warnings) collection.RequestOptions {
	var o collection.RequestOptions
	o.FollowRedirects = c.follow
	o.SkipTLSVerify = c.insecure
	if c.httpVersion != "" {
		o.HTTPVersion = new(c.httpVersion)
	}
	if c.timeout != nil {
		seconds, err := strconv.ParseFloat(strings.TrimSpace(*c.timeout), 64)
		// A faixa é a das opções de execução do Resqui (collection.RunOptions.Sanitized).
		const minSec, maxSec = 1, 600
		if errors.Is(err, strconv.ErrRange) && seconds > 0 {
			err = nil // número grande demais para um float: é só "muito tempo"
		}
		switch {
		case err != nil || math.IsNaN(seconds) || seconds < 0:
			warn.add("O tempo limite pedido com --max-time não é um número e foi ignorado.")
		case seconds == 0:
			// Zero, no curl, é "sem limite": não há como dizer isso aqui.
		case seconds > maxSec:
			warn.add("O tempo limite pedido passa do máximo do Resqui e ficou em %d segundos.", maxSec)
			o.TimeoutSeconds = new(maxSec)
		default:
			o.TimeoutSeconds = new(max(minSec, int(math.Ceil(seconds))))
		}
	}
	return o
}

// requestName dá ao rascunho um nome legível: o endereço sem esquema, sem
// query e sem fragmento. Um nome é obrigatório para salvar, e "host/caminho" é
// o que a pessoa procuraria na árvore.
func requestName(rawURL string) string {
	return requestNameLocalized(rawURL, i18n.PtBR)
}

// requestNameLocalized é requestName com o nome padrão — o do endereço
// que não dá nome nenhum — no idioma l, o de quem importa: ele vira o nome da
// requisição na árvore.
func requestNameLocalized(rawURL string, l i18n.Locale) string {
	name := rawURL
	if i := strings.Index(name, "://"); i >= 0 {
		name = name[i+3:]
	}
	if i := strings.IndexAny(name, "?#"); i >= 0 {
		name = name[:i]
	}
	// Credenciais na URL (usuário:senha@host) não têm por que aparecer no nome.
	if slash := strings.IndexByte(name, '/'); slash < 0 {
		if at := strings.LastIndexByte(name, '@'); at >= 0 {
			name = name[at+1:]
		}
	} else if at := strings.LastIndexByte(name[:slash], '@'); at >= 0 {
		name = name[at+1:]
	}
	name = strings.TrimRight(name, "/")

	const maxLen = 80
	if utf8.RuneCountInString(name) > maxLen {
		name = string([]rune(name)[:maxLen]) + "…"
	}
	if name == "" {
		return i18n.T(l, "Requisição importada")
	}
	return name
}
