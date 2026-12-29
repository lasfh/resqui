package redact

import (
	"regexp"
	"strings"
	"unicode"
)

// Regras por forma usadas na geração de mocks (fora do caminho do MCP).

// pairLineRE casa pares YAML/.ini/.env/Markdown (nome de até 4 palavras).
var pairLineRE = regexp.MustCompile("^([ \\t]*(?:[-*+>][ \\t]+)?(?:export[ \\t]+)?[*`\"']*)" +
	"([A-Za-z_][A-Za-z0-9_.-]*(?:[ \\t][A-Za-z0-9_.-]+){0,3})" +
	"([*`\"']*[ \\t]*[:=][*`]*[ \\t]*)(.*?)([ \\t]*)$")

// TextPairs oculta, linha a linha, valores de chaves sensíveis em YAML, .ini,
// .env ou Markdown (incluindo blocos indentados sob nome de uma palavra).
// Nomes com espaço só ocultam valores de uma palavra para preservar prosa.
func TextPairs(text, mark string) string {
	if text == "" {
		return text
	}
	lines := strings.Split(text, "\n")
	out := lines[:0:0]
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		noCR := strings.TrimSuffix(line, "\r")
		cr := line[len(noCR):]
		p := pairLineRE.FindStringSubmatch(noCR)
		if p == nil || !SensitiveName(p[2]) || isFormBody(p[3], p[4]) {
			out = append(out, line)
			continue
		}
		if strings.ContainsAny(p[2], " \t") {
			// Nome de várias palavras: só um valor de uma palavra, sem bloco.
			if v := strings.Trim(p[4], `"', `); v != "" && v != mark && !strings.ContainsAny(v, " \t") && !OnlyReferences(v) {
				line = p[1] + p[2] + p[3] + mark + p[5] + cr
			}
			out = append(out, line)
			continue
		}
		val := p[4]
		// O valor sem as aspas e a vírgula de um JSON escrito à mão: o
		// `"{{chave}}",` de um corpo com variável fora de aspas é só
		// referência, e fica.
		trimmed := strings.Trim(val, `"', `)
		if trimmed != mark && (val == "" || !OnlyReferences(trimmed)) {
			if val != "" {
				val = mark
			}
			line = p[1] + p[2] + p[3] + val + p[5] + cr
		}
		out = append(out, line)
		// As linhas mais indentadas que vêm depois são o valor deste nome (o
		// objeto sob `auth:`, o bloco de `senha: |`, a continuação de um
		// escalar): somem numa marca só, com a indentação da primeira.
		indent := len(noCR) - len(strings.TrimLeft(noCR, " \t"))
		j, first := i+1, -1
		for ; j < len(lines); j++ {
			l := strings.TrimSuffix(lines[j], "\r")
			if strings.TrimSpace(l) == "" {
				continue
			}
			if len(l)-len(strings.TrimLeft(l, " \t")) <= indent {
				break
			}
			if first < 0 {
				first = j
			}
		}
		if first < 0 {
			continue
		}
		block := strings.Join(lines[i+1:j], "\n")
		if OnlyReferences(block) {
			continue
		}
		l := lines[first]
		out = append(out, l[:len(l)-len(strings.TrimLeft(l, " \t"))]+mark)
		i = j - 1
	}
	return strings.Join(out, "\n")
}

// nextFormPairRE acha o começo do par seguinte de um corpo de
// formulário: `&nome=`.
var nextFormPairRE = regexp.MustCompile(`&[^&=\s]+=`)

// isFormBody diz se a linha é um corpo de formulário (`senha=x&lembrar=1`):
// ali o valor vai até o &, e quem esconde é FormPairs, que mantém os outros
// pares à vista.
func isFormBody(sep, val string) bool {
	return strings.TrimSpace(sep) == "=" && nextFormPairRE.MatchString(val)
}

// authorizationRE acha o valor de um header Authorization (ou
// Proxy-Authorization) citado num texto, de qualquer esquema: `Token abc`,
// `Digest username="a", response="b"`, `AWS4-HMAC-SHA256 Credential=…`. O
// valor vai até o fim da linha, ou até uma aspa que fecha o texto em volta
// (a de uma string JSON, a de um -H '…' de curl); uma aspa logo depois de =
// abre o parâmetro de um Digest e faz parte do valor. Só com dois-pontos, a
// forma de header: `authorization=…` é um par de query ou de formulário, e
// quem o esconde é FormPairs, que para no &.
var authorizationRE = regexp.MustCompile(`(?i)\b((?:proxy-)?authori[sz]ation)([ \t]*:[ \t]*)((?:\\.|=[ \t]*"[^"\r\n]*"|[^"'\r\n\\])*)`)

// looseSchemeRE acha a credencial depois do nome de um esquema de
// Authorization que não é Bearer nem Basic (esses Clean já pega), solta num
// texto: `Token 9f8e7d…`. Para não esconder prosa (`token expirado`), a
// credencial precisa ter a cara de um token: 16 caracteres ou mais, com ao
// menos um dígito.
var looseSchemeRE = regexp.MustCompile(`(?i)\b(token|digest|negotiate|ntlm|hmac|dpop|apikey|api-key|sso-key)([ \t]+)([A-Za-z0-9._~+/=-]{16,})`)

// AuthSchemes esconde a credencial de um header Authorization citado num
// texto, de qualquer esquema, e a que vem depois do nome de um esquema solto
// (Token, Digest, Negotiate, NTLM, HMAC, DPoP, ApiKey) — o que o padrão de
// Clean, só Bearer e Basic, não alcança. O nome do esquema fica: diz ao
// modelo como a API autentica.
func AuthSchemes(text, mark string) string {
	text = authorizationRE.ReplaceAllStringFunc(text, func(m string) string {
		p := authorizationRE.FindStringSubmatch(m)
		val := strings.TrimRight(p[3], " \t")
		if val == "" || strings.HasPrefix(val, mark) || OnlyReferences(val) {
			return m
		}
		scheme := ""
		if name, rest, ok := strings.Cut(val, " "); ok && strings.TrimSpace(rest) != "" && schemeNameRE.MatchString(name) && !strings.Contains(name, "=") {
			if strings.HasPrefix(strings.TrimSpace(rest), mark) {
				return m
			}
			scheme = name + " "
		}
		return p[1] + p[2] + scheme + mark + p[3][len(val):]
	})
	return looseSchemeRE.ReplaceAllStringFunc(text, func(m string) string {
		p := looseSchemeRE.FindStringSubmatch(m)
		if !strings.ContainsAny(p[3], "0123456789") {
			return m
		}
		return p[1] + p[2] + mark
	})
}

var schemeNameRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]*$`)

// quotedHeaderREs acham um header escrito entre aspas, como num curl:
// `-H 'X-Api-Key: abc'`, `-H "Authorization: Token abc"`. Um por aspa: o
// valor vai até a aspa que fecha.
var quotedHeaderREs = []*regexp.Regexp{
	regexp.MustCompile(`(')([A-Za-z][A-Za-z0-9_.-]*)([ \t]*:[ \t]*)([^'\r\n]+)(')`),
	regexp.MustCompile(`(")([A-Za-z][A-Za-z0-9_.-]*)([ \t]*:[ \t]*)([^"\r\n]+)(")`),
}

// QuotedHeaders esconde o valor de um header de nome sensível escrito entre
// aspas num texto — o curl colado numa descrição.
func QuotedHeaders(text, mark string) string {
	for _, re := range quotedHeaderREs {
		text = re.ReplaceAllStringFunc(text, func(m string) string {
			p := re.FindStringSubmatch(m)
			if !SensitiveName(p[2]) || OnlyReferences(p[4]) || strings.TrimSpace(p[4]) == mark {
				return m
			}
			return p[1] + p[2] + p[3] + mark + p[5]
		})
	}
	return text
}

// anthropicKeyRE é a forma das credenciais da Anthropic: chave de API
// (sk-ant-api03-…), de administrador (sk-ant-admin01-…) e token OAuth
// (sk-ant-oat01-…).
var anthropicKeyRE = regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{8,}`)

// AnthropicKeys esconde as credenciais da Anthropic pela forma. A credencial
// em uso o Resqui conhece e registra no Redactor; esta pega a de outra conta
// colada num texto da coleção, que o modelo poderia copiar para um mock.
func AnthropicKeys(text, mark string) string {
	if !strings.Contains(text, "sk-ant-") {
		return text
	}
	return anthropicKeyRE.ReplaceAllString(text, mark)
}

// openAIKeyRE usa a mesma regra de internal/adapter/outbound/llm/aihttp
// para que contexto enviado ao modelo e mensagens de erro ocultem o mesmo formato.
var openAIKeyRE = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`)

// OpenAIKeys esconde as chaves da OpenAI pela forma, como AnthropicKeys faz
// com as da Anthropic: a salva no Resqui e a de OPENAI_API_KEY o Redactor já
// conhece; esta pega a de outra conta colada num texto da coleção. Só o que
// tem ao menos uma letra e um dígito depois de "sk-" é tomado por chave —
// toda chave gerada tem os dois, e um nome escrito por gente, como o pacote
// sk-learn-compatible-models-and-tools, raramente tem. Uma chave da
// Anthropic também casa com a forma; esconder as duas é o mesmo resultado.
func OpenAIKeys(text, mark string) string {
	if !strings.Contains(text, "sk-") {
		return text
	}
	return openAIKeyRE.ReplaceAllStringFunc(text, func(k string) string {
		rest := k[len("sk-"):]
		if strings.ContainsFunc(rest, unicode.IsLetter) && strings.ContainsFunc(rest, unicode.IsDigit) {
			return mark
		}
		return k
	})
}

// geminiKeyRE usa a mesma regra de internal/adapter/outbound/llm/aihttp para
// ocultar chaves de API do Google AI Studio / Gemini (AIza...).
var geminiKeyRE = regexp.MustCompile(`\bAIza[A-Za-z0-9_-]{25,}`)

// GeminiKeys esconde as chaves do Gemini pela forma, como AnthropicKeys e
// OpenAIKeys: a salva no Resqui e as de GOOGLE_API_KEY/GEMINI_API_KEY o
// Redactor já conhece; esta pega a de outra conta colada num texto da coleção.
func GeminiKeys(text, mark string) string {
	if !strings.Contains(text, "AIza") {
		return text
	}
	return geminiKeyRE.ReplaceAllString(text, mark)
}
