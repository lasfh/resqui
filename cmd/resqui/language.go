package main

import (
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// selectLocale interpreta -lang ou cai no ambiente. Locale não suportado
// é preferência declarada e resulta em inglês, como no Accept-Language.
func selectLocale(value string) i18n.Locale {
	if strings.TrimSpace(value) == "" {
		return i18n.FromEnv()
	}
	if l, ok := i18n.Parse(value); ok {
		return l
	}
	return i18n.En
}

// localeFromArgs lê -lang antes de flag.Parse para que ajuda e erros
// de uso já saiam no idioma escolhido.
func localeFromArgs(args []string, name string) i18n.Locale {
	return selectLocale(flagValue(args, name))
}

// trayLocale prioriza -lang, ambiente e idiomas do sistema (macOS);
// sem nenhum, usa pt-BR. O passo do sistema atende o Resqui.app aberto pelo
// Finder, que não herda LANG. As fontes são injetadas para facilitar testes.
func trayLocale(args []string, lookupEnv func() (i18n.Locale, bool), systemLocales func() []string) i18n.Locale {
	if value := flagValue(args, "lang"); strings.TrimSpace(value) != "" {
		return selectLocale(value)
	}
	if l, ok := lookupEnv(); ok {
		return l
	}
	if preferred := systemLocales(); len(preferred) > 0 {
		return i18n.Match(strings.Join(preferred, ", "))
	}
	return i18n.PtBR
}

// flagValue extrai o valor de name respeitando a última ocorrência e "--".
func flagValue(args []string, name string) string {
	value := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		opt, v, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !strings.HasPrefix(a, "-") || opt != name {
			continue
		}
		if !hasValue {
			if i+1 >= len(args) {
				break
			}
			i++
			v = args[i]
		}
		value = v
	}
	return value
}
