package auth

import "strings"

// challenge é um desafio de WWW-Authenticate já separado (RFC 9110 §11.6.1).
// Params tem as chaves em minúsculas; Token68 só vem preenchido nos esquemas
// que mandam um blob em vez de pares (NTLM, Negotiate).
type challenge struct {
	Scheme  string
	Token68 string
	Params  map[string]string
}

// parseChallenges separa todos os desafios de todas as linhas do header.
//
// O caso difícil é que a vírgula separa tanto parâmetros quanto desafios:
// `Digest realm="a", nonce="b", Basic realm="c"`. A regra que desfaz a
// ambiguidade: depois de uma vírgula, `token =` é parâmetro do desafio
// corrente; `token` seguido de espaço (ou de fim, ou de outra vírgula) abre
// outro desafio.
//
// A entrada vem do servidor e não é confiável: o parser não falha, não entra
// em laço e, do que não entende, aproveita o que der.
func parseChallenges(values []string) []challenge {
	var out []challenge
	for _, v := range values {
		out = append(out, parseChallengeLine(v)...)
	}
	return out
}

func parseChallengeLine(s string) []challenge {
	var out []challenge
	p := &cursor{s: s}
	for {
		p.skipSeparators()
		if p.eof() {
			return out
		}
		scheme := p.token()
		if scheme == "" {
			// Lixo que não é token: pula um byte para não girar em falso.
			p.i++
			continue
		}
		c := challenge{Scheme: scheme, Params: map[string]string{}}
		// Depois do esquema vem 1*SP e então token68 ou a lista de parâmetros.
		if !p.skipSpaces() {
			out = append(out, c)
			continue
		}
		// token68 só é reconhecível olhando adiante: se o que vem é um token68
		// seguido de fim ou vírgula, é ele; se há `=` seguido de valor, é
		// parâmetro.
		if t, ok := p.tryToken68(); ok {
			c.Token68 = t
			out = append(out, c)
			continue
		}
		for {
			p.skipSeparators()
			if p.eof() {
				break
			}
			saved := p.i
			name := p.token()
			if name == "" {
				p.i++
				continue
			}
			p.skipSpaces()
			if p.eof() || p.s[p.i] != '=' {
				// Não era parâmetro: é o esquema do próximo desafio.
				p.i = saved
				break
			}
			p.i++
			p.skipSpaces()
			var value string
			if !p.eof() && p.s[p.i] == '"' {
				value = p.quoted()
			} else {
				value = p.untilSeparator()
			}
			key := strings.ToLower(name)
			// A RFC proíbe repetir parâmetro; o primeiro vence, como nos
			// navegadores.
			if _, seen := c.Params[key]; !seen {
				c.Params[key] = value
			}
		}
		out = append(out, c)
	}
}

type cursor struct {
	s string
	i int
}

func (p *cursor) eof() bool { return p.i >= len(p.s) }

func (p *cursor) skipSpaces() bool {
	start := p.i
	for !p.eof() && (p.s[p.i] == ' ' || p.s[p.i] == '\t') {
		p.i++
	}
	return p.i > start
}

func (p *cursor) skipSeparators() {
	for !p.eof() && (p.s[p.i] == ' ' || p.s[p.i] == '\t' || p.s[p.i] == ',') {
		p.i++
	}
}

// isTchar é o tchar da RFC 9110 §5.6.2.
func isTchar(b byte) bool {
	switch {
	case b >= '0' && b <= '9', b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z':
		return true
	}
	return strings.IndexByte("!#$%&'*+-.^_`|~", b) >= 0
}

func (p *cursor) token() string {
	start := p.i
	for !p.eof() && isTchar(p.s[p.i]) {
		p.i++
	}
	return p.s[start:p.i]
}

// untilSeparator lê um valor sem aspas. Servidores reais mandam valores que
// não são token estrito (`nonce=abc/def==`), então o corte é na vírgula ou no
// espaço, e não no primeiro byte fora de tchar.
func (p *cursor) untilSeparator() string {
	start := p.i
	for !p.eof() && p.s[p.i] != ',' && p.s[p.i] != ' ' && p.s[p.i] != '\t' {
		p.i++
	}
	return p.s[start:p.i]
}

func (p *cursor) quoted() string {
	var b strings.Builder
	p.i++ // aspa de abertura
	for !p.eof() {
		ch := p.s[p.i]
		switch ch {
		case '\\':
			if p.i+1 < len(p.s) {
				b.WriteByte(p.s[p.i+1])
				p.i += 2
				continue
			}
		case '"':
			p.i++
			return b.String()
		}
		b.WriteByte(ch)
		p.i++
	}
	return b.String() // aspa nunca fechada: devolve o que havia
}

// tryToken68 reconhece `token68 = 1*( ALPHA / DIGIT / "-" / "." / "_" / "~" /
// "+" / "/" ) *"="` quando ele ocupa o resto do desafio. `realm="x"` não é
// token68 porque depois do `=` vem um valor, e não fim ou vírgula.
func (p *cursor) tryToken68() (string, bool) {
	start := p.i
	j := p.i
	for j < len(p.s) {
		b := p.s[j]
		if (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') ||
			strings.IndexByte("-._~+/", b) >= 0 {
			j++
			continue
		}
		break
	}
	if j == start {
		return "", false
	}
	for j < len(p.s) && p.s[j] == '=' {
		j++
	}
	k := j
	for k < len(p.s) && (p.s[k] == ' ' || p.s[k] == '\t') {
		k++
	}
	if k < len(p.s) && p.s[k] != ',' {
		return "", false
	}
	p.i = k
	return p.s[start:j], true
}

// pickDigest escolhe o desafio Digest a responder: o primeiro cujo algoritmo é
// suportado (RFC 7616 §3.7 — o servidor lista em ordem de preferência, um
// algoritmo por desafio).
func pickDigest(cs []challenge) (challenge, bool) {
	for _, c := range cs {
		if !strings.EqualFold(c.Scheme, "Digest") {
			continue
		}
		if _, _, ok := digestHash(c.Params["algorithm"]); ok {
			return c, true
		}
	}
	return challenge{}, false
}
