package curl

import (
	"slices"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// parsedCommand é o que o comando pede, ainda nos termos do curl: cada opção
// guardada como foi escrita, na ordem. Traduzir para a requisição do Resqui é
// um segundo passo (request.go), porque quase toda regra do curl depende do
// conjunto — `-d` muda de sentido com `-G`, o `Content-Type` decide o modo do
// corpo, `-u` muda de tipo com `--digest` — e não da opção isolada.
type parsedCommand struct {
	urls    []string
	method  string
	headers []string
	data    []dataItem
	fields  []formField
	// queries são os `--url-query`, que vão para a query da URL.
	queries []string
	cookies []string

	user      *string
	bearer    *string
	userAgent *string
	referer   *string
	byteRange *string
	upload    *string // -T
	awsSigV4  *string
	timeout   *string

	// authScheme é o que as opções `--basic`, `--digest`, `--ntlm`... pedem para
	// as credenciais de `-u`. Vale a última escrita.
	authScheme optionEffect

	get, head   bool
	follow      *bool
	insecure    *bool
	httpVersion string // http1.1 | http2 | http3
	compressed  bool
	globOff     bool
}

// dataKind distingue as cinco opções que alimentam o corpo.
type dataKind int

const (
	dataCommon    dataKind = iota // -d, --data, --data-ascii
	dataRaw                       // --data-raw
	dataBinary                    // --data-binary
	dataURLEncode                 // --data-urlencode
	dataJSON                      // --json
)

type dataItem struct {
	kind dataKind
	text string
}

// formField é um `-F` (interpretado) ou um `--form-string` (literal).
type formField struct {
	text    string
	literal bool
}

// Tetos do que um comando pode pedir. Um comando de verdade não chega perto;
// o teto existe para que um texto de 1 MiB feito de `-H a:b` não vire um
// rascunho com cem mil linhas para a interface desenhar.
const (
	maxHeaders = 500
	maxFields  = 1000
	maxURLs    = 16
)

// parseOptions percorre as palavras depois de `curl` e guarda o que cada opção
// pede. Não falha: opção desconhecida, argumento que faltou e excesso viram
// aviso, e a leitura segue.
func parseOptions(split splitResult, warn *warnings) *parsedCommand {
	c := &parsedCommand{}
	p := optionParser{cmd: c, warn: warn, ignored: map[optionEffect][]string{}}

	words := split.words
	onlyURLs := false // depois de `--`, tudo é URL
	for i := 1; i < len(words) && !p.stop; i++ {
		w := words[i]

		// Um `curl` no começo de outra linha é um segundo comando colado junto.
		if w.newLine && isCurlBinary(w.text) {
			warn.add("Só o primeiro comando foi importado; importe os outros um de cada vez.")
			break
		}

		next := func() (string, bool) {
			if i+1 < len(words) {
				i++
				return words[i].text, true
			}
			return "", false
		}

		switch {
		case onlyURLs || len(w.text) < 2 || w.text[0] != '-':
			p.url(w.text)

		case w.text == "--":
			onlyURLs = true

		case strings.HasPrefix(w.text, "--"):
			p.parseLong(w.text[2:], next)

		default:
			p.parseShort(w.text[1:], next)
		}
	}

	p.warnIgnored()
	return c
}

// optionParser guarda o estado da leitura das opções.
type optionParser struct {
	cmd  *parsedCommand
	warn *warnings
	// ignored junta, por motivo, as opções que mudariam a conexão e que o
	// Resqui não reproduz, para sair um aviso por motivo e não um por opção.
	ignored map[optionEffect][]string
	unknown []string
	stop    bool
}

func (p *optionParser) url(text string) {
	if len(p.cmd.urls) < maxURLs {
		p.cmd.urls = append(p.cmd.urls, text)
	}
}

// parseLong trata uma opção `--nome`.
func (p *optionParser) parseLong(name string, next func() (string, bool)) {
	// O curl não tem a forma `--opção=valor`, mas quem vem de outras
	// ferramentas escreve assim, e o sentido não deixa dúvida.
	inlineVal, hasInlineVal := "", false
	if before, after, ok := strings.Cut(name, "="); ok {
		if m, exists := lookupLongOption(before); exists && m.spec.takesArg {
			name, inlineVal, hasInlineVal = before, after, true
		}
	}

	m, ok := lookupLongOption(name)
	if !ok {
		p.addUnknown("--" + name)
		return
	}
	rawFlag := "--" + m.spec.long

	arg := ""
	if m.spec.takesArg {
		if hasInlineVal {
			arg = inlineVal
		} else if arg, ok = next(); !ok {
			p.warn.add("A opção %s ficou sem o argumento dela e foi ignorada.", rawFlag)
			return
		}
	}
	if m.expanded {
		p.warn.add("A opção --expand-%s usa variáveis do curl (--variable): os {{nomes}} ficaram como estão e precisam existir como variáveis do Resqui.", m.spec.long)
	}
	p.apply(m.spec, arg, m.negated, rawFlag)
}

// parseShort trata um grupo de opções de uma letra: `-sSL`, `-XPOST`, `-H'A: 1'`.
// A que leva argumento fica com o resto do grupo, ou com a palavra seguinte.
func (p *optionParser) parseShort(group string, next func() (string, bool)) {
	for j := 0; j < len(group) && !p.stop; j++ {
		o, ok := shortOptions[group[j]]
		if !ok {
			p.addUnknown("-" + group[j:j+1])
			continue
		}
		rawFlag := "-" + group[j:j+1]
		if !o.takesArg {
			p.apply(o, "", false, rawFlag)
			continue
		}
		arg := group[j+1:]
		if arg == "" {
			if arg, ok = next(); !ok {
				p.warn.add("A opção %s ficou sem o argumento dela e foi ignorada.", rawFlag)
				return
			}
		}
		p.apply(o, arg, false, rawFlag)
		return
	}
}

// addUnknown anota uma opção fora da tabela. Ela é tratada como sem
// argumento — o palpite que erra menos — e o aviso diz isso, porque, se ela
// levava um, é ele que vai aparecer no lugar da URL.
func (p *optionParser) addUnknown(rawFlag string) {
	// O nome vem do texto colado, e um texto mal dividido pode pôr aqui um
	// pedaço de token ou de senha: só nomes com cara de opção são repetidos.
	if !looksLikeFlag(rawFlag) {
		rawFlag = i18n.T(p.warn.locale, "(nome ilegível)")
	}
	if !slices.Contains(p.unknown, rawFlag) && len(p.unknown) < 20 {
		p.unknown = append(p.unknown, rawFlag)
	}
}

func looksLikeFlag(s string) bool {
	name := strings.TrimLeft(s, "-")
	if name == "" || len(name) > 40 {
		return false
	}
	for i := range len(name) {
		c := name[i]
		ok := c == '-' || c == '.' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !ok {
			return false
		}
	}
	return true
}

// apply guarda o que uma opção pede.
func (p *optionParser) apply(o *optionSpec, arg string, negated bool, rawFlag string) {
	c := p.cmd
	switch o.effect {
	case effectNone:

	case warnProxy, warnCert, warnTarget, warnFile:
		if !slices.Contains(p.ignored[o.effect], rawFlag) {
			p.ignored[o.effect] = append(p.ignored[o.effect], rawFlag)
		}

	case optMethod:
		c.method = arg
	case optURL:
		p.url(arg)
	case optHeader:
		if len(c.headers) < maxHeaders {
			c.headers = append(c.headers, arg)
		} else {
			p.warn.add("O comando tem mais de %d headers: os que passaram disso foram ignorados.", maxHeaders)
		}
	case optUserAgent:
		c.userAgent = &arg
	case optReferer:
		c.referer = &arg
	case optRange:
		c.byteRange = &arg
	case optCookie:
		if len(c.cookies) < maxHeaders {
			c.cookies = append(c.cookies, arg)
		}

	case optData:
		p.addData(dataCommon, arg)
	case optDataRaw:
		p.addData(dataRaw, arg)
	case optDataBinary:
		p.addData(dataBinary, arg)
	case optDataURLEncode:
		p.addData(dataURLEncode, arg)
	case optJSON:
		p.addData(dataJSON, arg)
	case optForm, optFormString:
		if len(c.fields) < maxFields {
			c.fields = append(c.fields, formField{text: arg, literal: o.effect == optFormString})
		} else {
			p.warn.add("O comando tem mais de %d campos de formulário: os que passaram disso foram ignorados.", maxFields)
		}
	case optUpload:
		c.upload = &arg
	case optQuery:
		if len(c.queries) < maxFields {
			c.queries = append(c.queries, arg)
		}

	case optGet:
		c.get = !negated
	case optHead:
		c.head = !negated

	case optUser:
		c.user = &arg
	case optBearer:
		c.bearer = &arg
	case optAWSSigV4:
		c.awsSigV4 = &arg
	case optBasic, optDigest, optNTLM, optNegotiate, optAnyAuth:
		if !negated {
			c.authScheme = o.effect
		}

	case optFollow:
		c.follow = new(!negated)
	case optInsecure:
		c.insecure = new(!negated)
	case optTimeout:
		c.timeout = &arg
	case optCompressed:
		c.compressed = !negated

	// A forma negada (`--no-http3`) fica sem efeito nas três versões: o curl nem a
	// aceita, e sem olhar `negated` ela fixaria a versão que diz recusar.
	case optHTTP11:
		if !negated {
			c.httpVersion = "http1.1"
		}
	case optHTTP2:
		if !negated {
			c.httpVersion = "http2"
		}
	case optHTTP3:
		// O `--http3` do curl cai para as versões anteriores, e o Resqui, com a
		// versão fixada, não. Fica sem aviso, como o `--http2`, que também cai: se
		// o servidor não falar HTTP/3, o erro da execução já diz isso.
		if !negated {
			c.httpVersion = "http3"
		}
	case optHTTP10:
		p.warn.add("O Resqui não fala HTTP/1.0: a opção %s foi ignorada.", rawFlag)

	case optGlobOff:
		c.globOff = true

	case optConfig:
		p.warn.add("A opção %s lê opções de um arquivo, que o Resqui não abre: o que estiver nele não foi importado.", rawFlag)

	case optNext:
		// `--next` começa outra requisição, com opções próprias.
		p.warn.add("O comando descreve mais de uma requisição (--next): só a primeira foi importada.")
		p.stop = true
	}
}

func (p *optionParser) addData(kind dataKind, text string) {
	if len(p.cmd.data) < maxFields {
		p.cmd.data = append(p.cmd.data, dataItem{kind: kind, text: text})
	} else {
		p.warn.add("O comando tem mais de %d opções de dados: as que passaram disso foram ignoradas.", maxFields)
	}
}

// warnIgnored escreve um aviso por motivo, com as opções que caíram nele.
func (p *optionParser) warnIgnored() {
	// A frase de cada motivo fica na chamada, e não numa tabela: é o texto
	// literal ali que o catálogo de traduções reconhece.
	for _, e := range []optionEffect{warnProxy, warnCert, warnTarget, warnFile} {
		names := p.ignored[e]
		if len(names) == 0 {
			continue
		}
		list := strings.Join(names, ", ")
		switch e {
		case warnProxy:
			p.warn.add("O Resqui não reproduz o proxy do comando: %s.", list)
		case warnCert:
			p.warn.add("Os certificados indicados no comando não foram importados: %s.", list)
		case warnTarget:
			p.warn.add("O comando muda para onde a conexão vai, o que o Resqui não reproduz: %s.", list)
		case warnFile:
			p.warn.add("Estas opções dependem de arquivos ou do ambiente da máquina de origem e foram ignoradas: %s.", list)
		}
	}
	if len(p.unknown) > 0 {
		p.warn.add("Opções que o importador não conhece foram ignoradas, como se não levassem argumento: %s. "+
			"Se alguma levava, confira a URL.", strings.Join(p.unknown, ", "))
	}
}
