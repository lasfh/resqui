package redact

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Ocultação por valor: Redactor substitui ocorrências de segredos conhecidos
// em nove formas (cru, percent-encoding, base64 e string JSON).

// MinSecret evita falsos positivos em palavras comuns (valores mais curtos
// ficam cobertos apenas pela ocultação por nome).
const MinSecret = 6

// Redactor troca pela marca toda ocorrência dos valores que conhece. O
// ponteiro nulo não conhece nenhum e devolve o texto como veio. Não é seguro
// para uso concorrente: monte um por texto a limpar (ou por pedido).
type Redactor struct {
	mark     string
	patterns map[string]bool
	replacer *strings.Replacer
	// sorted são os padrões, do mais longo ao mais curto, montados junto
	// com o trocador.
	sorted []string
}

// New monta um redator que troca cada segredo por placeholder.
func New(placeholder string) *Redactor {
	return &Redactor{mark: placeholder, patterns: map[string]bool{}}
}

// Mark devolve a marca deste redator.
func (r *Redactor) Mark() string { return r.mark }

// Add registra segredos e suas codificações comuns (URL, base64 e string JSON).
// base64("usuario:senha") não contém base64("senha") pelo alinhamento de 3 bytes,
// por isso o header completo precisa ser registrado via AddResponse.
func (r *Redactor) Add(values ...string) {
	if r.patterns == nil {
		r.patterns = map[string]bool{}
	}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if len(v) < MinSecret || OnlyReferences(v) {
			continue
		}
		for _, form := range []string{
			v,
			url.QueryEscape(v),
			url.PathEscape(v),
			base64.StdEncoding.EncodeToString([]byte(v)),
			base64.RawStdEncoding.EncodeToString([]byte(v)),
			base64.URLEncoding.EncodeToString([]byte(v)),
			base64.RawURLEncoding.EncodeToString([]byte(v)),
			JSONString(v, true),
			JSONString(v, false),
		} {
			if len(form) >= MinSecret && !r.patterns[form] {
				r.patterns[form] = true
				r.replacer, r.sorted = nil, nil
			}
		}
	}
}

// JSONString é v como aparece dentro das aspas de uma string JSON, com ou sem
// o escape de <, > e & que o encoding/json do Go faz por padrão.
func JSONString(v string, escapeHTML bool) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(escapeHTML)
	if err := enc.Encode(v); err != nil {
		return v
	}
	out := strings.TrimSuffix(b.String(), "\n")
	return strings.TrimSuffix(strings.TrimPrefix(out, `"`), `"`)
}

// Text devolve s com os segredos conhecidos trocados pela marca. Os padrões
// mais longos vêm primeiro: um segredo que contém outro sai inteiro, em vez de
// deixar o pedaço que sobra à vista.
func (r *Redactor) Text(s string) string {
	if r == nil || len(r.patterns) == 0 || s == "" {
		return s
	}
	if r.replacer == nil {
		patterns := make([]string, 0, len(r.patterns))
		for p := range r.patterns {
			patterns = append(patterns, p)
		}
		slices.SortFunc(patterns, func(a, b string) int {
			if len(a) != len(b) {
				return len(b) - len(a)
			}
			return strings.Compare(a, b)
		})
		pairs := make([]string, 0, 2*len(patterns))
		for _, p := range patterns {
			pairs = append(pairs, p, r.mark)
		}
		r.replacer = strings.NewReplacer(pairs...)
		r.sorted = patterns
	}
	return r.redactBeforeCut(r.replacer.Replace(s))
}

// CutMark é a reticência com que o runtime dos scripts encurta o nome de um
// teste e o chai encurta o valor citado numa asserção.
const CutMark = "…"

// MinCutPrefix é o menor pedaço de um segredo cortado que vale esconder. Duas
// letras soltas antes de uma reticência não dizem nada; três já começam a
// dizer, e esconder à toa custa pouco.
const MinCutPrefix = 3

const (
	cutMark   = CutMark
	minPrefix = MinCutPrefix
)

// redactBeforeCut esconde o começo de um segredo que outro cortou ao meio. O
// nome de um teste chega encurtado pelo runtime dos scripts — `corpo
// {"x":"gmar…` —, e ali o segredo inteiro não está para ser trocado: só o
// começo dele, que sem isto sairia em claro. Vale também o fim de um texto
// que se sabe cortado (ver TextCut).
func (r *Redactor) redactBeforeCut(text string) string {
	if !strings.Contains(text, cutMark) {
		return text
	}
	parts := strings.Split(text, cutMark)
	for i := 0; i < len(parts)-1; i++ {
		parts[i] = r.redactSecretTail(parts[i])
	}
	return strings.Join(parts, cutMark)
}

// TextCut é Text para um texto que alguém cortou no fim — o corpo que a
// execução leu só até o teto, o exemplo encurtado para caber no contexto: o
// fim que é começo de um segredo conhecido também vira a marca.
func (r *Redactor) TextCut(s string) string {
	return r.redactSecretTail(r.Text(s))
}

// redactSecretTail troca pela marca o fim do texto quando ele é o começo de
// um segredo conhecido.
func (r *Redactor) redactSecretTail(text string) string {
	if r == nil || len(r.sorted) == 0 {
		return text
	}
	longest := 0
	for _, p := range r.sorted {
		if len(p) <= minPrefix {
			continue
		}
		// O começo do segredo só pode estar nos últimos len(p)-1 bytes, e a
		// primeira posição em que o resto do texto é começo de p dá o pedaço
		// mais longo. Procurar pela cabeça de p evita comparar posição por
		// posição: uma chave privada tem milhares de bytes.
		head := p[:minPrefix]
		for i := max(0, len(text)-(len(p)-1)); i <= len(text)-minPrefix; {
			j := strings.Index(text[i:], head)
			if j < 0 {
				break
			}
			pos := i + j
			if strings.HasPrefix(p, text[pos:]) {
				longest = max(longest, len(text)-pos)
				break
			}
			i = pos + 1
		}
	}
	if longest == 0 {
		return text
	}
	return text[:len(text)-longest] + r.mark
}

// urlInTextRE acha uma URL no meio de uma frase — o erro de rede do Go
// cita a URL inteira, já resolvida: `Get "https://api/x?api_key=...": dial
// tcp ...`.
var urlInTextRE = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>]+`)

// authSchemeRE acha uma credencial escrita depois do nome do esquema,
// como aparece num header copiado para uma mensagem.
var authSchemeRE = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`)

// Clean é a passada completa sobre um texto livre que vai sair: os segredos
// conhecidos, as URLs que ele cita (pela regra de URL), os JWT e as
// credenciais depois de `Bearer` ou `Basic`, que o redator não conhecia mas
// que se reconhecem pela forma.
func (r *Redactor) Clean(s string) string {
	if s == "" {
		return s
	}
	s = r.Text(s)
	s = urlInTextRE.ReplaceAllStringFunc(s, func(u string) string { return URL(u, r.mark) })
	s = jwtRE.ReplaceAllString(s, r.mark)
	return authSchemeRE.ReplaceAllStringFunc(s, func(m string) string {
		scheme, _, _ := strings.Cut(m, " ")
		return scheme + " " + r.mark
	})
}
