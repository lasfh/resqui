package flow

import (
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

func TestTitleInFollowsLocale(t *testing.T) {
	var unnamed FlowStep
	cases := map[i18n.Locale]string{i18n.PtBR: "passo sem nome", i18n.En: "unnamed step", i18n.Es: "paso sin nombre"}
	for l, want := range cases {
		if got := unnamed.TitleIn("", l); got != want {
			t.Errorf("%s: %q, quer %q", l, got, want)
		}
	}
	if got := unnamed.Title(""); got != "passo sem nome" {
		t.Errorf("Title = %q", got)
	}
	if got := (FlowStep{Name: " Login "}).TitleIn("Entrar", i18n.En); got != "Login" {
		t.Errorf("apelido = %q", got)
	}
	if got := unnamed.TitleIn("Entrar", i18n.Es); got != "Entrar" {
		t.Errorf("nome da requisição = %q", got)
	}
}
