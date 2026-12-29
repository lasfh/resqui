// Package i18n traduz as mensagens do Resqui para o idioma de quem as lê.
//
// O desenho é o do gettext: a chave de cada mensagem é o próprio texto em
// português, com os verbos de formato. As traduções ficam em
// internal/infrastructure/i18n/catalog; na ausência de tradução, retorna o
// original em português.
//
// Três peças: o idioma (Locale, escolhido por Match, Parse ou FromEnv e levado
// no contexto), os erros (Errorf e New, que guardam o formato e os argumentos
// para Localize remontar a frase em outra língua) e os textos que não são erro
// (T e Tc).
package i18n

import (
	"context"
	"os"
	"strings"
)

// Locale é um idioma suportado, na forma de uma etiqueta BCP 47.
type Locale string

const (
	// PtBR é o idioma de origem: o texto do código, e o padrão quando ninguém
	// declarou preferência.
	PtBR Locale = "pt-BR"
	// En é o inglês americano, e também o idioma de quem declarou uma
	// preferência que o Resqui não fala.
	En Locale = "en"
	// Es é o espanhol neutro.
	Es Locale = "es"
)

// Supported devolve os idiomas suportados, o de origem primeiro. A fatia é
// nova a cada chamada: quem a altera não mexe na de ninguém.
func Supported() []Locale { return []Locale{PtBR, En, Es} }

// maxTagLen limita a etiqueta que Parse aceita. Uma etiqueta BCP 47 real
// raramente passa de 20 caracteres; o valor vem de header e de variável de
// ambiente, e não há por que olhar além disso.
const maxTagLen = 64

// Parse casa uma etiqueta de idioma com um dos suportados, só pelo idioma
// primário: "pt", "pt-BR" e "pt-PT" dão PtBR; "en-GB" dá En; "es-MX" dá Es.
// Aceita maiúsculas e o sublinhado do POSIX ("pt_BR"). O segundo valor é
// falso quando o idioma não é suportado ou a etiqueta não é uma.
func Parse(tag string) (Locale, bool) {
	tag = strings.TrimSpace(tag)
	if tag == "" || len(tag) > maxTagLen {
		return "", false
	}
	primary := tag
	if i := strings.IndexAny(tag, "-_"); i >= 0 {
		primary = tag[:i]
	}
	switch {
	case strings.EqualFold(primary, "pt"):
		return PtBR, true
	case strings.EqualFold(primary, "en"):
		return En, true
	case strings.EqualFold(primary, "es"):
		return Es, true
	}
	return "", false
}

// Limites de Match. Accept-Language vem de fora: um header de megabytes ou com
// milhares de itens não pode custar mais que um normal. Navegador nenhum manda
// mais que uma dezena de idiomas.
const (
	maxAcceptLanguage = 4 << 10
	maxLanguageItems  = 64
)

// wildcardOrder é a ordem em que o curinga "*" escolhe: quem aceita qualquer
// idioma recebe o inglês, como quem declarou uma preferência que o Resqui não
// fala; os outros só se o inglês foi recusado com q=0.
var wildcardOrder = [...]Locale{En, PtBR, Es}

// Match escolhe o idioma de um header Accept-Language (RFC 9110, seção
// 12.5.4): o de maior q entre os suportados, e no empate o que vem antes.
//
// Header vazio é ninguém ter declarado preferência: PtBR, o que mantém o
// comportamento de antes da tradução para quem não manda o header. Preferência
// declarada sem nenhum idioma suportado — inclusive quando todo item é
// malformado — dá En: é a língua que mais gente lê entre as que o Resqui fala.
func Match(acceptLanguage string) Locale {
	h := acceptLanguage
	if len(h) > maxAcceptLanguage {
		// Corta numa vírgula, para não sobrar um item pela metade que case
		// por acaso.
		cut := h[:maxAcceptLanguage]
		switch i := strings.LastIndexByte(cut, ','); {
		case i >= 0:
			h = cut[:i]
		case strings.Trim(cut, " \t") == "":
			return PtBR
		default:
			// Um único item gigante: houve preferência, só que ilegível.
			return En
		}
	}

	var (
		declared  bool
		best      Locale
		bestQ     = 0
		wildcardQ = 0
		rejected  = map[Locale]bool{}
		items     int
	)
	for rest := h; rest != "" && items < maxLanguageItems; {
		var item string
		item, rest, _ = strings.Cut(rest, ",")
		item = strings.Trim(item, " \t")
		if item == "" {
			// A lista do HTTP tolera elementos vazios ("en,,es").
			continue
		}
		items++
		declared = true
		langRange, q, ok := parseLanguageItem(item)
		if !ok {
			continue
		}
		if langRange == "*" {
			wildcardQ = max(wildcardQ, q)
			continue
		}
		l, ok := Parse(langRange)
		if !ok {
			continue
		}
		if q == 0 {
			rejected[l] = true
			continue
		}
		if q > bestQ {
			best, bestQ = l, q
		}
	}
	switch {
	case !declared:
		return PtBR
	case wildcardQ > bestQ:
		for _, l := range wildcardOrder {
			if !rejected[l] {
				return l
			}
		}
	case bestQ > 0:
		return best
	}
	return En
}

// parseLanguageItem lê um item de Accept-Language: a faixa de idioma e o peso,
// em milésimos (sem peso, 1000). Parâmetro que não é q é ignorado; q
// malformado invalida o item, como faixa malformada.
func parseLanguageItem(item string) (langRange string, q int, ok bool) {
	langRange, params, _ := strings.Cut(item, ";")
	langRange = strings.Trim(langRange, " \t")
	if !validRange(langRange) {
		return "", 0, false
	}
	q = 1000
	for params != "" {
		var p string
		p, params, _ = strings.Cut(params, ";")
		name, value, hasValue := strings.Cut(strings.Trim(p, " \t"), "=")
		if !strings.EqualFold(strings.Trim(name, " \t"), "q") {
			continue
		}
		if !hasValue {
			return "", 0, false
		}
		if q, ok = parseWeight(strings.Trim(value, " \t")); !ok {
			return "", 0, false
		}
	}
	return langRange, q, true
}

// validRange confere a gramática da faixa de idioma (RFC 4647, seção 2.1):
// "*", ou 1 a 8 letras seguidas de subetiquetas de 1 a 8 letras ou dígitos.
func validRange(langRange string) bool {
	if langRange == "*" {
		return true
	}
	if langRange == "" {
		return false
	}
	first := true
	for sub := range strings.SplitSeq(langRange, "-") {
		if len(sub) == 0 || len(sub) > 8 {
			return false
		}
		for i := range len(sub) {
			c := sub[i]
			isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
			isDigit := c >= '0' && c <= '9'
			if !isLetter && (first || !isDigit) {
				return false
			}
		}
		first = false
	}
	return true
}

// parseWeight lê um qvalue da RFC 9110 (seção 12.4.2) em milésimos: "0" a "1",
// com até três casas, e "1" só com zeros depois da vírgula.
func parseWeight(v string) (int, bool) {
	if v == "" || len(v) > 5 {
		return 0, false
	}
	whole, frac, hasDot := strings.Cut(v, ".")
	if (whole != "0" && whole != "1") || (hasDot && len(frac) > 3) {
		return 0, false
	}
	thousandths := 0
	for i := range 3 {
		thousandths *= 10
		if i < len(frac) {
			c := frac[i]
			if c < '0' || c > '9' {
				return 0, false
			}
			thousandths += int(c - '0')
		}
	}
	if whole == "1" {
		if thousandths != 0 {
			return 0, false
		}
		return 1000, true
	}
	return thousandths, true
}

// localeEnvVars são lidas em ordem, e a primeira preenchida decide.
// RESQUI_LANG é a escolha explícita para o Resqui; as outras são as do POSIX,
// na precedência dele (LC_ALL vence LC_MESSAGES, que vence LANG).
var localeEnvVars = [...]string{"RESQUI_LANG", "LC_ALL", "LC_MESSAGES", "LANG"}

// FromEnv escolhe o idioma pelas variáveis de ambiente, para o que roda fora
// de um navegador (a linha de comando, o MCP, o indicador da barra de menu).
func FromEnv() Locale { return fromEnvWith(os.Getenv) }

// LookupEnv é o FromEnv que também conta se o ambiente declarou alguma
// preferência. Falso quando nenhuma das variáveis está preenchida, ou quando
// a que decide é o locale neutro (C, POSIX) — os dois casos em que FromEnv
// cai no pt-BR por falta de preferência, e não por escolha. É a deixa para
// quem tem outra fonte de preferência consultá-la antes do pt-BR: o
// indicador da barra de menu no macOS, que o Finder abre sem LANG, lê a do
// sistema.
func LookupEnv() (Locale, bool) { return lookupEnvWith(os.Getenv) }

// fromEnvWith é o FromEnv com a leitura do ambiente injetada, para os testes
// não dependerem do ambiente de quem os roda.
func fromEnvWith(getenv func(string) string) Locale {
	l, _ := lookupEnvWith(getenv)
	return l
}

// lookupEnvWith é o LookupEnv com a leitura do ambiente injetada. A
// primeira variável preenchida decide, mesmo quando diz C: LC_ALL=C vence um
// LANG em espanhol, como no POSIX.
func lookupEnvWith(getenv func(string) string) (Locale, bool) {
	for _, name := range localeEnvVars {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			return fromPOSIXLocale(v)
		}
	}
	return PtBR, false
}

// fromPOSIXLocale traduz um locale do POSIX ("pt_BR.UTF-8", "es_ES@euro") ou
// uma etiqueta BCP 47 ("es-MX") num idioma suportado, e diz se havia ali um
// idioma declarado. C e POSIX são o locale neutro, sem idioma escolhido:
// valem como nenhuma preferência declarada.
func fromPOSIXLocale(v string) (Locale, bool) {
	if i := strings.IndexAny(v, ".@"); i >= 0 {
		v = v[:i]
	}
	if v == "" || v == "C" || v == "POSIX" {
		return PtBR, false
	}
	if l, ok := Parse(v); ok {
		return l, true
	}
	return En, true
}

// localeContextKey guarda o idioma no contexto; o tipo próprio impede colisão
// com a chave de qualquer outro pacote.
type localeContextKey struct{}

// WithLocale devolve um contexto que leva o idioma l a quem o recebe: é por
// ele que a API faz o idioma do pedido chegar ao runner, ao engine e aos
// scripts sem mudar a assinatura de cada função no caminho.
func WithLocale(ctx context.Context, l Locale) context.Context {
	return context.WithValue(ctx, localeContextKey{}, l)
}

// FromContext devolve o idioma guardado por WithLocale, ou PtBR quando não há
// nenhum — o mesmo texto de antes para quem ainda não passa o idioma adiante.
func FromContext(ctx context.Context) Locale {
	if ctx == nil {
		return PtBR
	}
	if l, ok := ctx.Value(localeContextKey{}).(Locale); ok && l != "" {
		return l
	}
	return PtBR
}
