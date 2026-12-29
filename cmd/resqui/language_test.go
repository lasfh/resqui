package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/containerservice"
	"github.com/lasfh/resqui/internal/adapter/outbound/mockjs"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// TestMain fixa o idioma em pt-BR, isola a configuração do usuário em diretório
// temporário e despacha subcomandos internos quando o binário de teste é reexecutado.
func TestMain(m *testing.M) {
	if os.Getenv(testMainEnvVar) != "" {
		os.Unsetenv(testMainEnvVar)
		main()
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == mockjs.WorkerCommand {
		os.Exit(runMockWorker())
	}
	if len(os.Args) > 1 && os.Args[1] == containerservice.ReaperCommand {
		os.Exit(containerservice.RunReaper(os.Stdin))
	}
	os.Setenv("RESQUI_LANG", "pt-BR")
	cleanup, err := isolateConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, "isolar a configuração dos testes:", err)
		os.Exit(1)
	}
	code := m.Run()
	cleanup()
	os.Exit(code)
}

func TestSelectLocale(t *testing.T) {
	cases := []struct {
		args []string
		env  string
		want i18n.Locale
	}{
		{nil, "", i18n.PtBR},
		{nil, "es_MX.UTF-8", i18n.Es},
		{[]string{"-lang", "en"}, "es", i18n.En},
		{[]string{"--lang=es-AR"}, "", i18n.Es},
		{[]string{"-lang", "pt"}, "en", i18n.PtBR},
		{[]string{"-lang", "de"}, "", i18n.En},
		{[]string{"-lang", "es", "-addr", ":0", "-lang", "en"}, "", i18n.En},
		{[]string{"--", "-lang", "es"}, "", i18n.PtBR},
	}
	for _, c := range cases {
		t.Setenv("RESQUI_LANG", c.env)
		t.Setenv("LANG", "")
		t.Setenv("LC_ALL", "")
		t.Setenv("LC_MESSAGES", "")
		if got := localeFromArgs(c.args, "lang"); got != c.want {
			t.Errorf("localeFromArgs(%q) com RESQUI_LANG=%q = %s, quer %s", c.args, c.env, got, c.want)
		}
	}
	if got := localeFromArgs([]string{"mcp", "-lang", "es"}, "lang"); got != i18n.Es {
		t.Errorf("-lang es = %s", got)
	}
	if got := localeFromArgs([]string{"-addr", ":0", "--lang=en"}, "lang"); got != i18n.En {
		t.Errorf("--lang=en = %s", got)
	}
}

// Cobre o fallback para idiomas do sistema (Resqui.app aberto pelo Finder sem LANG).
func TestTrayLocale(t *testing.T) {
	noEnv := func() (i18n.Locale, bool) { return i18n.PtBR, false }
	env := func(l i18n.Locale) func() (i18n.Locale, bool) {
		return func() (i18n.Locale, bool) { return l, true }
	}
	system := func(tags ...string) func() []string {
		return func() []string { return tags }
	}
	cases := []struct {
		name      string
		args      []string
		lookupEnv func() (i18n.Locale, bool)
		system    func() []string
		want      i18n.Locale
	}{
		{"Finder num Mac em espanhol", nil, noEnv, system("es-419", "en-US"), i18n.Es},
		{"Finder num Mac em inglês", nil, noEnv, system("en-GB"), i18n.En},
		{"primeiro idioma do sistema que o Resqui fala", nil, noEnv, system("fr-FR", "es-ES", "en-US"), i18n.Es},
		{"sistema em língua que o Resqui não fala", nil, noEnv, system("de-DE", "fr-FR"), i18n.En},
		{"fora do macOS, sem nada", nil, noEnv, system(), i18n.PtBR},
		{"o ambiente vence o sistema", nil, env(i18n.En), system("es-ES"), i18n.En},
		{"ambiente em português vence o sistema", nil, env(i18n.PtBR), system("es-ES"), i18n.PtBR},
		{"-lang vence o ambiente e o sistema", []string{"-lang", "es"}, env(i18n.En), system("en-US"), i18n.Es},
		{"--lang=pt vence o sistema", []string{"-addr", ":0", "--lang=pt"}, noEnv, system("es-ES"), i18n.PtBR},
		{"-lang vazio é opção ausente", []string{"-lang="}, noEnv, system("es-ES"), i18n.Es},
		{"-lang que o Resqui não fala dá inglês", []string{"-lang", "de"}, noEnv, system("es-ES"), i18n.En},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := trayLocale(c.args, c.lookupEnv, c.system); got != c.want {
				t.Errorf("trayLocale(%q) = %s, quer %s", c.args, got, c.want)
			}
		})
	}

	// Com -lang ou com preferência no ambiente, o sistema nem é consultado.
	consulted := false
	spy := func() []string { consulted = true; return []string{"es-ES"} }
	trayLocale([]string{"-lang", "en"}, noEnv, spy)
	trayLocale(nil, env(i18n.En), spy)
	if consulted {
		t.Error("o idioma do sistema foi consultado mesmo com -lang ou ambiente definidos")
	}
}

func TestPrintUsageLocalized(t *testing.T) {
	var b bytes.Buffer
	flag.CommandLine.SetOutput(&b)
	defer flag.CommandLine.SetOutput(nil)
	for l, want := range map[i18n.Locale]string{
		i18n.PtBR: "uso: resqui [opções]",
		i18n.En:   "usage: resqui [options]",
		i18n.Es:   "uso: resqui [opciones]",
	} {
		b.Reset()
		printUsage(l)
		if !strings.HasPrefix(b.String(), want) {
			t.Errorf("%s: %.40q, quer %q", l, b.String(), want)
		}
	}
}
