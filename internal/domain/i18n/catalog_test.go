package i18n

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestSignatureMatchesFmt(t *testing.T) {
	cases := []struct {
		format  string
		want    string
		wantErr bool
	}{
		{"sem verbo", "", false},
		{"100%% pronto", "", false},
		{"ler %q: %w", "1:%q 2:%w", false},
		{"%[2]s de %[1]s", "1:%s 2:%s", false},
		{"%[1]s e %[1]s", "1:%s", false},
		{"%[1]d em hexa %[1]x", "1:%d 1:%x", false},
		{"%-10s|%+.2f|%#v|% x|%05d", "1:%s 2:%f 3:%v 4:%x 5:%d", false},
		{"%*d", "1:%* 2:%d", false},
		{"%.*f", "1:%* 2:%f", false},
		{"%[2]*[1]d", "1:%d 2:%*", false},
		{"%[3]s %s", "3:%s 4:%s", false},
		{"ação %s é %d", "1:%s 2:%d", false},
		{"%ç", "1:%ç", false},
		{"%", "", true},
		{"fim %-", "", true},
		{"%[x]d", "", true},
		{"%[0]d", "", true},
		{"%[2d", "", true},
	}
	for _, c := range cases {
		got, err := signature(c.format)
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("signature(%q) = %q, %v; quer %q, erro %v", c.format, got, err, c.want, c.wantErr)
		}
	}
}

func TestRegisterRejectsUnsafeTranslation(t *testing.T) {
	c := &catalog{translations: map[Locale]map[string]string{}}
	c.register(En, map[string]string{
		"ok %s":                            "ok %s",
		"ordem %s de %s":                   "order %[2]s of %[1]s",
		"largura muda %5d":                 "width changes %d",
		"porcento %d%%":                    "percent %d%%",
		"verbo trocado %d":                 "swapped verb %s",
		"argumento a menos %s":             "one argument fewer",
		"argumento a mais %s":              "one argument more %s %s",
		"índice errado %s":                 "wrong index %[2]s",
		"vazia":                            "",
		"original quebrado %":              "broken original %",
		"tradução quebrada %s":             "broken translation %[s",
		"%w perdido":                       "lost %v",
		"porcento a mais %d":               "extra percent %d %",
		"sem verbo nenhum":                 "no verb at all",
		"sem verbo, ganhou um":             "no verb, got one %s",
		"mesmo arg duas vezes %[1]s %[1]s": "same arg once %s",
	})
	// A mesma chave de novo: com a mesma tradução passa, com outra não.
	c.register(En, map[string]string{"ok %s": "ok %s"})
	c.register(En, map[string]string{"sem verbo nenhum": "something else"})
	c.register(PtBR, map[string]string{"x": "y"})
	c.register("fr", map[string]string{"x": "y"})

	accepted := []string{"ok %s", "ordem %s de %s", "largura muda %5d", "porcento %d%%", "sem verbo nenhum", "mesmo arg duas vezes %[1]s %[1]s"}
	for _, key := range accepted {
		if _, ok := c.lookup(En, key); !ok {
			t.Errorf("%q foi recusada", key)
		}
	}
	if got, _ := c.lookup(En, "sem verbo nenhum"); got != "no verb at all" {
		t.Errorf("a segunda tradução substituiu a primeira: %q", got)
	}
	rejected := []string{
		"verbo trocado %d", "argumento a menos %s", "argumento a mais %s", "índice errado %s",
		"vazia", "original quebrado %", "tradução quebrada %s", "%w perdido", "porcento a mais %d",
		"sem verbo, ganhou um",
	}
	for _, key := range rejected {
		if got, ok := c.lookup(En, key); ok {
			t.Errorf("%q entrou no catálogo como %q", key, got)
		}
	}
	// Uma recusa por entrada recusada, mais a chave repetida e os dois
	// idiomas que não são de tradução; cada uma diz qual é a chave.
	var texts []string
	for _, r := range c.rejected() {
		texts = append(texts, r.String())
	}
	all := strings.Join(texts, "\n")
	if len(texts) != len(rejected)+3 {
		t.Errorf("%d recusas, quer %d:\n%s", len(texts), len(rejected)+3, all)
	}
	for _, key := range append(rejected, "sem verbo nenhum") {
		if !strings.Contains(all, fmt.Sprintf("%q", key)) {
			t.Errorf("a recusa de %q não aparece em:\n%s", key, all)
		}
	}
	for _, part := range []string{`idioma "pt-BR"`, `idioma "fr"`} {
		if !strings.Contains(all, part) {
			t.Errorf("faltou a recusa %s em:\n%s", part, all)
		}
	}
}

// O catálogo é escrito no init e lido por todas as goroutines da API; o
// -race confere que registrar e ler ao mesmo tempo não corrompe nada.
func TestCatalogConcurrentUse(t *testing.T) {
	registerTestTranslations()
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 50 {
				key := fmt.Sprintf("teste i18n concorrente %d-%d: %%s", g, i)
				Register(En, map[string]string{key: "concurrent test: %s"})
				if got := T(En, key, "x"); got != "concurrent test: x" {
					t.Errorf("T(%q) = %q", key, got)
				}
			}
		})
		wg.Go(func() {
			err := Errorf("teste i18n: abrir %q: %w", "a", New("teste i18n: interrompido"))
			for range 200 {
				if got := Localize(err, En); got != `test i18n: open "a": test i18n: interrupted` {
					t.Errorf("Localize = %q", got)
				}
				_ = Tc(WithLocale(t.Context(), Es), "teste i18n: %d resultados", 1)
			}
		})
	}
	wg.Wait()
}
