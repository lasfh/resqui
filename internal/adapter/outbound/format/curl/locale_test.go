package curl

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// Parse é ParseLocalized em português: a mesma requisição e os mesmos avisos.
// Em outro idioma, só a frase dos avisos muda — inclusive o pedaço que diz de
// onde o conteúdo viria, que entra traduzido junto com a frase.
func TestParseLocalizedWarnings(t *testing.T) {
	const command = `curl https://api.example.com -b cookies.txt -d @corpo.json`
	req, pt, err := Parse(command)
	if err != nil {
		t.Fatal(err)
	}
	reqPt, ptLocalized, err := ParseLocalized(command, i18n.PtBR)
	if err != nil || !slices.Equal(pt, ptLocalized) || reqPt.URL != req.URL {
		t.Fatalf("Parse e ParseLocalized(pt-BR) divergem: %q × %q (%v)", pt, ptLocalized, err)
	}
	want := map[i18n.Locale][]string{
		i18n.PtBR: {
			`O corpo viria do arquivo "corpo.json", que o Resqui não lê: escolha o arquivo no corpo da requisição.`,
			"Um -b aponta para um arquivo de cookies, que o Resqui não lê: para guardar os cookies entre uma execução e outra, ligue o guarda-cookies nas opções.",
		},
		i18n.En: {
			`The body would come from the file "corpo.json", which Resqui does not read: choose the file in the request body.`,
			"A -b points to a cookie file, which Resqui does not read: to keep cookies between runs, turn on the cookie jar in the options.",
		},
		i18n.Es: {
			`El cuerpo vendría del archivo "corpo.json", que Resqui no lee: elige el archivo en el cuerpo de la solicitud.`,
			"Un -b apunta a un archivo de cookies, que Resqui no lee: para guardar las cookies entre una ejecución y otra, activa el cookie jar en las opciones.",
		},
	}
	for l, w := range want {
		_, warns, err := ParseLocalized(command, l)
		if err != nil {
			t.Fatal(err)
		}
		for _, msg := range w {
			if !slices.Contains(warns, msg) {
				t.Errorf("%s: falta %q em %q", l, msg, warns)
			}
		}
		if len(warns) != len(pt) {
			t.Errorf("%s: %d avisos, em português são %d", l, len(warns), len(pt))
		}
	}
}

// Os erros de Parse continuam reconhecidos por errors.Is, com o mesmo
// Error(), e saem traduzidos por i18n.Localize.
func TestParseErrorsLocalized(t *testing.T) {
	_, _, err := ParseLocalized(`wget https://example.com`, i18n.En)
	if !errors.Is(err, ErrNotCurl) {
		t.Fatalf("err = %v", err)
	}
	want := map[i18n.Locale]string{
		i18n.PtBR: "importar cURL: o texto não é um comando cURL: parece um comando do wget",
		i18n.En:   "import cURL: the text is not a cURL command: it looks like a wget command",
		i18n.Es:   "importar cURL: el texto no es un comando cURL: parece un comando de wget",
	}
	if err.Error() != want[i18n.PtBR] {
		t.Errorf("Error() mudou: %q", err)
	}
	for l, w := range want {
		if got := i18n.Localize(err, l); got != w {
			t.Errorf("%s: %q", l, got)
		}
	}

	_, _, err = Parse(`curl 'https://example.com`)
	if got := i18n.Localize(err, i18n.Es); got != "importar cURL: leer el comando: hay una comilla simple (') sin cerrar" {
		t.Errorf("aspa sem fechar em es: %q", got)
	}
}

// O que o importador inventa também segue o idioma de quem importa: o nome da
// requisição sem endereço legível, que vira nome na árvore, e o rótulo da
// opção ilegível no aviso. Parse continua dando o português de sempre.
func TestGeneratedNamesLocalized(t *testing.T) {
	names := map[i18n.Locale]string{
		i18n.PtBR: "Requisição importada",
		i18n.En:   "Imported request",
		i18n.Es:   "Solicitud importada",
	}
	labels := map[i18n.Locale]string{
		i18n.PtBR: "(nome ilegível)",
		i18n.En:   "(unreadable name)",
		i18n.Es:   "(nombre ilegible)",
	}
	for l, name := range names {
		req, _, err := ParseLocalized("curl http://", l)
		if err != nil || req.Name != name {
			t.Errorf("%s: nome = %q, err = %v; quer %q", l, req.Name, err, name)
		}
		_, warns, err := ParseLocalized("curl --x@y https://example.com", l)
		if err != nil || len(warns) != 1 || !strings.Contains(warns[0], labels[l]) {
			t.Errorf("%s: avisos = %q, err = %v; quer o rótulo %q", l, warns, err, labels[l])
		}
	}
	if req, _, _ := Parse("curl http://"); req.Name != names[i18n.PtBR] {
		t.Errorf("Parse: nome = %q", req.Name)
	}
}
