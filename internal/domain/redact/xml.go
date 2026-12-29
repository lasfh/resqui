package redact

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// XMLBody usa leitura tolerante (não é parser XML estrito) para lidar com
// corpos truncados, HTML misturado ou "<" soltos sem deixar o texto passar cru.
// Oculta conteúdo inteiro de elementos sensíveis (pelo nome local, sem prefixo
// de namespace), atributos sensíveis (exceto xmlns*) e value/content de tags
// HTML identificadas por name/id/property/http-equiv sensível ou type=password.
// Usada apenas pela geração de mocks (fora do caminho do MCP).
func XMLBody(text, mark string) (string, bool) {
	start := strings.TrimLeft(strings.TrimPrefix(text, "\ufeff"), " \t\r\n")
	if start == "" || start[0] != '<' {
		return "", false
	}
	if t := readToken(text, strings.IndexByte(text, '<')); t.kind == tokText {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < len(text); {
		t := readToken(text, i)
		switch t.kind {
		case tokOpen:
			b.WriteString(cleanTag(text[i:t.end], mark))
			if t.empty || !SensitiveName(localName(t.name)) {
				i = t.end
				continue
			}
			contentEnd, closeEnd, found := findClosing(text, t.end, t.name)
			switch {
			case strings.TrimSpace(text[t.end:contentEnd]) == "", OnlyReferences(text[t.end:contentEnd]):
				b.WriteString(text[t.end:contentEnd])
			default:
				b.WriteString(mark)
			}
			if !found {
				return b.String(), true
			}
			b.WriteString(text[contentEnd:closeEnd])
			i = closeEnd
		default:
			b.WriteString(text[i:t.end])
			i = t.end
		}
	}
	return b.String(), true
}

// Os tipos de token da leitura tolerante.
const (
	tokText  = iota // texto, ou um < que não abre tag
	tokOpen         // <nome ...> ou <nome .../>
	tokClose        // </nome>
	tokOther        // comentário, CDATA, instrução, DOCTYPE
)

type xmlToken struct {
	kind  int
	end   int // índice logo depois do token
	name  string
	empty bool // <nome/>
}

// readToken lê o token que começa em i. Um token que o fim do texto cortou vai
// até o fim.
func readToken(s string, i int) xmlToken {
	if s[i] != '<' {
		end := strings.IndexByte(s[i:], '<')
		if end < 0 {
			return xmlToken{kind: tokText, end: len(s)}
		}
		return xmlToken{kind: tokText, end: i + end}
	}
	until := func(closer string, from int) int {
		if j := strings.Index(s[from:], closer); j >= 0 {
			return from + j + len(closer)
		}
		return len(s)
	}
	rest := s[i:]
	switch {
	case strings.HasPrefix(rest, "<!--"):
		return xmlToken{kind: tokOther, end: until("-->", i+4)}
	case strings.HasPrefix(rest, "<![CDATA["):
		return xmlToken{kind: tokOther, end: until("]]>", i+9)}
	case strings.HasPrefix(rest, "<?"):
		return xmlToken{kind: tokOther, end: until("?>", i+2)}
	case strings.HasPrefix(rest, "<!"):
		return xmlToken{kind: tokOther, end: until(">", i+2)}
	case strings.HasPrefix(rest, "</"):
		name, after := readName(s, i+2)
		if name == "" {
			return xmlToken{kind: tokText, end: i + 1}
		}
		return xmlToken{kind: tokClose, end: until(">", after), name: name}
	}
	name, after := readName(s, i+1)
	if name == "" {
		return xmlToken{kind: tokText, end: i + 1}
	}
	end, empty := tagEnd(s, after)
	return xmlToken{kind: tokOpen, end: end, name: name, empty: empty}
}

// readName lê um nome de tag ou atributo a partir de i: começa por letra, _ ou
// :, e vai até um espaço, =, / ou >.
func readName(s string, i int) (string, int) {
	if i >= len(s) {
		return "", i
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	if !unicode.IsLetter(r) && r != '_' && r != ':' {
		return "", i
	}
	j := i
	for j < len(s) && !strings.ContainsRune(" \t\r\n=/>'\"<", rune(s[j])) {
		j++
	}
	return s[i:j], j
}

// tagEnd acha o > que fecha uma tag de abertura, pulando o que está entre
// aspas, e diz se ela é vazia (/>).
func tagEnd(s string, i int) (int, bool) {
	for i < len(s) {
		switch c := s[i]; c {
		case '"', '\'':
			j := strings.IndexByte(s[i+1:], c)
			if j < 0 {
				return len(s), false
			}
			i += j + 2
		case '>':
			return i + 1, i > 0 && s[i-1] == '/'
		default:
			i++
		}
	}
	return len(s), false
}

// findClosing acha, a partir do fim da abertura de um elemento de nome
// name, onde o conteúdo dele termina e onde a tag de fechamento termina. Só
// contam as tags do mesmo nome local (sem caixa, como o HTML): um elemento
// igual aninhado dentro dele, e o fechamento que o encerra. found é falso
// quando o texto acabou antes.
func findClosing(s string, i int, name string) (contentEnd, closeEnd int, found bool) {
	local := localName(name)
	depth := 1
	for i < len(s) {
		t := readToken(s, i)
		same := (t.kind == tokOpen || t.kind == tokClose) && strings.EqualFold(localName(t.name), local)
		switch {
		case same && t.kind == tokOpen && !t.empty:
			depth++
		case same && t.kind == tokClose:
			depth--
			if depth == 0 {
				return i, t.end, true
			}
		}
		i = t.end
	}
	return len(s), len(s), false
}

// xmlAttr é um atributo lido de uma tag de abertura: o nome e, quando
// há =, onde o valor começa e termina (sem as aspas).
type xmlAttr struct {
	name     string
	start    int
	end      int
	hasValue bool
}

// readAttrs lê os atributos de uma tag de abertura, tolerante como
// readToken: o valor vai entre aspas (simples ou duplas) ou solto até um
// espaço, e a aspa que o fim da tag cortou vai até o fim.
func readAttrs(tag string) []xmlAttr {
	var attrs []xmlAttr
	_, i := readName(tag, 1)
	for i < len(tag) {
		name, after := readName(tag, i)
		if name == "" {
			i++
			continue
		}
		i = after
		j := i
		for j < len(tag) && strings.ContainsRune(" \t\r\n", rune(tag[j])) {
			j++
		}
		if j >= len(tag) || tag[j] != '=' {
			attrs = append(attrs, xmlAttr{name: name})
			continue
		}
		j++
		for j < len(tag) && strings.ContainsRune(" \t\r\n", rune(tag[j])) {
			j++
		}
		a := xmlAttr{name: name, start: j, end: j, hasValue: true}
		if j < len(tag) && (tag[j] == '"' || tag[j] == '\'') {
			a.start, a.end = j+1, len(tag)
			if k := strings.IndexByte(tag[j+1:], tag[j]); k >= 0 {
				a.end = j + 1 + k
			}
			i = min(a.end+1, len(tag))
		} else {
			for a.end < len(tag) && !strings.ContainsRune(" \t\r\n>", rune(tag[a.end])) && !strings.HasPrefix(tag[a.end:], "/>") {
				a.end++
			}
			i = a.end
		}
		attrs = append(attrs, a)
	}
	return attrs
}

// cleanTag devolve a tag de abertura com o valor dos atributos de nome
// sensível trocado pela marca, mantendo as aspas e os espaços como vieram; e,
// num campo HTML que se identifica por um nome sensível (name, id, property
// ou http-equiv) ou que é de senha (type=password), também o value e o
// content.
func cleanTag(tag, mark string) string {
	attrs := readAttrs(tag)
	sensitiveField := false
	for _, a := range attrs {
		v := strings.TrimSpace(tag[a.start:a.end])
		switch strings.ToLower(localName(a.name)) {
		case "name", "id", "property", "http-equiv":
			sensitiveField = sensitiveField || SensitiveName(v)
		case "type":
			sensitiveField = sensitiveField || strings.EqualFold(v, "password")
		}
	}
	var b strings.Builder
	pos := 0
	for _, a := range attrs {
		local := strings.ToLower(localName(a.name))
		if !a.hasValue || !(isSensitiveAttr(a.name) || sensitiveField && (local == "value" || local == "content")) {
			continue
		}
		b.WriteString(tag[pos:a.start])
		b.WriteString(Value(tag[a.start:a.end], mark))
		pos = a.end
	}
	b.WriteString(tag[pos:])
	return b.String()
}

// isSensitiveAttr julga o nome local de um atributo; as declarações de
// namespace não são campo.
func isSensitiveAttr(name string) bool {
	if name == "xmlns" || strings.HasPrefix(name, "xmlns:") {
		return false
	}
	return SensitiveName(localName(name))
}

// localName tira o prefixo do namespace: `soap:Body` é Body.
func localName(name string) string {
	if i := strings.LastIndexByte(name, ':'); i >= 0 && i < len(name)-1 {
		return name[i+1:]
	}
	return name
}
