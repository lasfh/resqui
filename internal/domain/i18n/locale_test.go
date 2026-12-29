package i18n

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestParseMatchesPrimaryLanguage(t *testing.T) {
	cases := []struct {
		tag  string
		want Locale
		ok   bool
	}{
		{"pt", PtBR, true},
		{"pt-BR", PtBR, true},
		{"pt-PT", PtBR, true},
		{"PT_br", PtBR, true},
		{"  pt-BR  ", PtBR, true},
		{"en", En, true},
		{"en-US", En, true},
		{"EN-gb", En, true},
		{"es", Es, true},
		{"es-MX", Es, true},
		{"es-419", Es, true},
		{"es_ES", Es, true},
		{"fr", "", false},
		{"fr-CA", "", false},
		{"*", "", false},
		{"", "", false},
		{"   ", "", false},
		{"e", "", false},
		{"eng", "", false},
		{"enx-US", "", false},
		{"en" + strings.Repeat("-x", 40), "", false},
	}
	for _, c := range cases {
		l, ok := Parse(c.tag)
		if l != c.want || ok != c.ok {
			t.Errorf("Parse(%q) = %q, %v; quer %q, %v", c.tag, l, ok, c.want, c.ok)
		}
	}
}

func TestMatchRules(t *testing.T) {
	cases := []struct {
		name   string
		header string
		want   Locale
	}{
		// Sem preferência declarada: o português de sempre.
		{"sem header", "", PtBR},
		{"só espaços", "   \t ", PtBR},
		{"só vírgulas", " , ,, ", PtBR},

		// Casamento direto e por prefixo.
		{"pt-BR", "pt-BR", PtBR},
		{"pt", "pt", PtBR},
		{"pt-PT", "pt-PT", PtBR},
		{"en", "en", En},
		{"en-US", "en-US", En},
		{"es", "es", Es},
		{"es-MX", "es-MX", Es},
		{"maiúsculas", "ES-mx", Es},

		// Preferência declarada sem nenhum suportado: inglês.
		{"francês", "fr", En},
		{"francês regional", "fr-CA, de;q=0.8", En},
		{"malformado", "@@@", En},
		{"faixa longa demais", "abcdefghi", En},
		{"subetiqueta longa demais", "en-abcdefghi", En},
		{"dígito no primário", "e1", En},

		// Ordem e q-values (RFC 9110, seção 12.4.2).
		{"primeiro suportado da lista", "fr, es, en", Es},
		{"q maior vence a ordem", "en;q=0.5, es;q=0.9", Es},
		{"empate fica com o primeiro", "es;q=0.8, en;q=0.8", Es},
		{"navegador típico", "pt-BR,pt;q=0.9,en-US;q=0.8,en;q=0.7", PtBR},
		{"navegador em espanhol", "es-MX,es;q=0.9,en;q=0.8", Es},
		{"q=0 recusa", "es;q=0, en", En},
		{"só recusas", "es;q=0, en;q=0", En},
		{"q com três casas", "en;q=0.001, es;q=0.002", Es},
		{"q=1.000", "en;q=0.9, es;q=1.000", Es},
		{"q=1.", "en;q=0.9, es;q=1.", Es},
		{"q=0.", "es;q=0., en;q=0.1", En},
		{"Q maiúsculo", "en;q=0.5, es;Q=0.6", Es},
		{"espaços em volta", " es ; q = 0.4 ,\ten ;q=0.3", Es},

		// q malformado invalida só aquele item.
		{"q acima de 1", "es;q=1.5, en;q=0.1", En},
		{"q com quatro casas", "es;q=0.0001, en;q=0.1", En},
		{"q negativo", "es;q=-1, en;q=0.1", En},
		{"q vazio", "es;q=, en;q=0.1", En},
		{"q sem valor", "es;q, en;q=0.1", En},
		{"q não numérico", "es;q=abc, en;q=0.1", En},
		{"parâmetro desconhecido é ignorado", "es;x=1, en;q=0.5", Es},

		// Curinga.
		{"só curinga", "*", En},
		{"curinga depois de um suportado", "es, *;q=0.5", Es},
		{"curinga depois de um não suportado", "fr, *;q=0.5", En},
		{"curinga com inglês recusado", "en;q=0, *", PtBR},
		{"curinga com inglês e português recusados", "en;q=0, pt;q=0, *", Es},
		{"curinga com q=0", "fr, *;q=0", En},
		{"curinga perde para o suportado de q maior", "*;q=0.1, es;q=0.9", Es},
		{"curinga vence o suportado de q menor", "es;q=0.1, *;q=0.9", En},

		{"elementos vazios na lista", ",,es,,", Es},
		{"bytes não ASCII", "ñ-ES, es;q=0.5", Es},
		{"UTF-8 inválido", "\xff\xfe, es-\xc3;q=0.9, en;q=0.1", En},
		{"byte nulo", "es\x00, en;q=0.2", En},
		{"q com espaço no meio", "es;q=0. 5, en;q=0.1", En},
		{"sem faixa, só parâmetro", ";q=0.9, es;q=0.1", Es},
		{"item malformado no meio", "fr, en_US, es", Es},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Match(c.header); got != c.want {
				t.Errorf("Match(%q) = %q, quer %q", c.header, got, c.want)
			}
		})
	}
}

// Accept-Language vem de fora: um header enorme tem de custar o mesmo que um
// normal, e o item que vem depois do limite não conta.
func TestMatchLimitsHugeHeader(t *testing.T) {
	cases := []struct {
		name   string
		header string
		want   Locale
	}{
		{"muitos itens antes do suportado", strings.Repeat("fr;q=0.9,", 100_000) + "es", En},
		{"suportado no começo", "es," + strings.Repeat("fr,", 1_000_000), Es},
		{"um item gigante", strings.Repeat("a", 10<<20), En},
		{"uma faixa gigante que começa com es", "es-" + strings.Repeat("x", 10<<20), En},
		{"espaços demais", strings.Repeat(" ", 10<<20), PtBR},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			start := time.Now()
			got := Match(c.header)
			if got != c.want {
				t.Errorf("Match(header de %d bytes) = %q, quer %q", len(c.header), got, c.want)
			}
			// Folgado de propósito: com -race e máquina ocupada o tempo
			// varia, mas ler megabytes inteiros passaria disso.
			if d := time.Since(start); d > 50*time.Millisecond {
				t.Errorf("Match levou %v num header de %d bytes", d, len(c.header))
			}
		})
	}
}

// O item que passa do limite de itens não é lido, mesmo que seja suportado.
func TestMatchReadsAtMostMaxItems(t *testing.T) {
	header := strings.Repeat("fr,", maxLanguageItems) + "es"
	if got := Match(header); got != En {
		t.Errorf("Match com o suportado depois do limite = %q, quer %q", got, En)
	}
	header = strings.Repeat("fr,", maxLanguageItems-1) + "es"
	if got := Match(header); got != Es {
		t.Errorf("Match com o suportado no limite = %q, quer %q", got, Es)
	}
}

func FuzzMatch(f *testing.F) {
	for _, s := range []string{"", "pt-BR", "en;q=0.5, es", "*;q=0", "es;q=1.000", ",;=,", "en-\x00", "ñ"} {
		f.Add(s)
	}
	supported := map[Locale]bool{PtBR: true, En: true, Es: true}
	f.Fuzz(func(t *testing.T, h string) {
		if l := Match(h); !supported[l] {
			t.Errorf("Match(%q) = %q, que não é suportado", h, l)
		}
	})
}

func TestFromEnvFollowsPOSIXPrecedence(t *testing.T) {
	// declared é o segundo valor de LookupEnv: falso só quando nada está
	// preenchido ou quando quem decide é o locale neutro.
	cases := []struct {
		name     string
		env      map[string]string
		want     Locale
		declared bool
	}{
		{"nada definido", nil, PtBR, false},
		{"LANG em espanhol", map[string]string{"LANG": "es_ES.UTF-8"}, Es, true},
		{"LANG em inglês", map[string]string{"LANG": "en_US.UTF-8"}, En, true},
		{"LANG em português", map[string]string{"LANG": "pt_BR.UTF-8"}, PtBR, true},
		{"LANG com modificador", map[string]string{"LANG": "es_ES@euro"}, Es, true},
		{"LANG só com idioma", map[string]string{"LANG": "es"}, Es, true},
		{"LANG não suportado", map[string]string{"LANG": "fr_FR.UTF-8"}, En, true},
		{"LANG=C", map[string]string{"LANG": "C"}, PtBR, false},
		{"LANG=C.UTF-8", map[string]string{"LANG": "C.UTF-8"}, PtBR, false},
		{"LANG=POSIX", map[string]string{"LANG": "POSIX"}, PtBR, false},
		{"LC_MESSAGES vence LANG", map[string]string{"LC_MESSAGES": "es_ES", "LANG": "en_US"}, Es, true},
		{"LC_ALL vence LC_MESSAGES", map[string]string{"LC_ALL": "en_US.UTF-8", "LC_MESSAGES": "es_ES"}, En, true},
		{"LC_ALL=C vence LANG", map[string]string{"LC_ALL": "C", "LANG": "es_ES.UTF-8"}, PtBR, false},
		{"RESQUI_LANG vence todos", map[string]string{"RESQUI_LANG": "es", "LC_ALL": "en_US.UTF-8"}, Es, true},
		{"RESQUI_LANG em BCP 47", map[string]string{"RESQUI_LANG": "es-MX"}, Es, true},
		{"RESQUI_LANG não suportado", map[string]string{"RESQUI_LANG": "fr", "LANG": "es_ES"}, En, true},
		{"variável vazia é ignorada", map[string]string{"LC_ALL": "  ", "LANG": "es_ES"}, Es, true},
		{"só variáveis vazias", map[string]string{"RESQUI_LANG": " ", "LANG": ""}, PtBR, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			getenv := func(k string) string { return c.env[k] }
			if got := fromEnvWith(getenv); got != c.want {
				t.Errorf("fromEnvWith(%v) = %q, quer %q", c.env, got, c.want)
			}
			if got, declared := lookupEnvWith(getenv); got != c.want || declared != c.declared {
				t.Errorf("lookupEnvWith(%v) = %q, %v; quer %q, %v", c.env, got, declared, c.want, c.declared)
			}
		})
	}
}

// FromEnv lê o ambiente de verdade: o caso de ponta a ponta do fromEnvWith.
func TestFromEnvReadsEnv(t *testing.T) {
	for _, k := range localeEnvVars {
		t.Setenv(k, "")
	}
	t.Setenv("LANG", "es_AR.UTF-8")
	if got := FromEnv(); got != Es {
		t.Errorf("FromEnv() com LANG=es_AR.UTF-8 = %q, quer %q", got, Es)
	}
	t.Setenv("RESQUI_LANG", "en")
	if got := FromEnv(); got != En {
		t.Errorf("FromEnv() com RESQUI_LANG=en = %q, quer %q", got, En)
	}
	if got, declared := LookupEnv(); got != En || !declared {
		t.Errorf("LookupEnv() com RESQUI_LANG=en = %q, %v; quer %q, true", got, declared, En)
	}
	for _, k := range localeEnvVars {
		t.Setenv(k, "")
	}
	if got, declared := LookupEnv(); got != PtBR || declared {
		t.Errorf("LookupEnv() sem variável nenhuma = %q, %v; quer %q, false", got, declared, PtBR)
	}
}

func TestContextCarriesLocale(t *testing.T) {
	if got := FromContext(context.Background()); got != PtBR {
		t.Errorf("FromContext(vazio) = %q, quer %q", got, PtBR)
	}
	var nilCtx context.Context
	if got := FromContext(nilCtx); got != PtBR {
		t.Errorf("FromContext(nil) = %q, quer %q", got, PtBR)
	}
	ctx := WithLocale(context.Background(), Es)
	if got := FromContext(ctx); got != Es {
		t.Errorf("FromContext(WithLocale(Es)) = %q, quer %q", got, Es)
	}
	// O contexto filho herda; o pai não muda.
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	if got := FromContext(WithLocale(child, En)); got != En {
		t.Errorf("FromContext(filho com En) = %q, quer %q", got, En)
	}
	if got := FromContext(child); got != Es {
		t.Errorf("FromContext(filho) = %q, quer %q", got, Es)
	}
	if got := FromContext(WithLocale(ctx, "")); got != PtBR {
		t.Errorf("FromContext(WithLocale(vazio)) = %q, quer %q", got, PtBR)
	}
}

func TestSupportedReturnsCopy(t *testing.T) {
	s := Supported()
	if len(s) != 3 || s[0] != PtBR || s[1] != En || s[2] != Es {
		t.Fatalf("Supported() = %v", s)
	}
	s[0] = "xx"
	if Supported()[0] != PtBR {
		t.Error("alterar a fatia de Supported() mudou a próxima chamada")
	}
}
