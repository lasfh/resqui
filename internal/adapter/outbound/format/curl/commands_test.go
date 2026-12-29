package curl

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
)

// updateGolden regrava os arquivos-ouro em vez de comparar com eles:
// `go test ./internal/curl -update`. Confira o diff antes de aceitar.
var updateGolden = flag.Bool("update", false, "regrava os arquivos-ouro de testdata")

// formatSnapshot escreve o rascunho num texto estável, com um campo por linha. É o que
// vai para o arquivo-ouro, no lugar do JSON da requisição: assim um campo novo
// no modelo, que não tem a ver com a importação, não muda os arquivos todos.
func formatSnapshot(req collection.Request, warns []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n", req.Method, req.URL)
	fmt.Fprintf(&b, "nome: %s\n", req.Name)
	for _, h := range req.Headers {
		fmt.Fprintf(&b, "header %s: %q\n", h.Key, h.Value)
	}
	for _, c := range req.Cookies {
		fmt.Fprintf(&b, "cookie %s: %q\n", c.Key, c.Value)
	}
	for _, q := range req.Query {
		fmt.Fprintf(&b, "query %s: %q\n", q.Key, q.Value)
	}

	fmt.Fprintf(&b, "auth: %s\n", req.Auth.Type)
	for _, key := range req.Auth.ParamKeys() {
		fmt.Fprintf(&b, "  %s: %q\n", key, req.Auth.Param(key))
	}

	o := req.Options
	if o.TimeoutSeconds != nil {
		fmt.Fprintf(&b, "opção timeoutSeconds: %d\n", *o.TimeoutSeconds)
	}
	if o.FollowRedirects != nil {
		fmt.Fprintf(&b, "opção followRedirects: %v\n", *o.FollowRedirects)
	}
	if o.SkipTLSVerify != nil {
		fmt.Fprintf(&b, "opção skipTlsVerify: %v\n", *o.SkipTLSVerify)
	}
	if o.HTTPVersion != nil {
		fmt.Fprintf(&b, "opção httpVersion: %s\n", *o.HTTPVersion)
	}
	if o.CookieJar != nil {
		fmt.Fprintf(&b, "opção cookieJar: %v\n", *o.CookieJar)
	}

	fmt.Fprintf(&b, "corpo: %s\n", req.Body.Mode)
	switch req.Body.Mode {
	case collection.BodyRaw:
		fmt.Fprintf(&b, "  tipo: %s\n  texto: %q\n", req.Body.RawType, req.Body.Raw)
	case collection.BodyGraphQL:
		g := req.Body.GraphQL
		fmt.Fprintf(&b, "  consulta: %q\n  variáveis: %q\n  operação: %q\n", g.Query, g.Variables, g.OperationName)
	}
	for _, f := range req.Body.Fields {
		kind := "texto"
		if f.IsFile() {
			kind = "arquivo"
		}
		fmt.Fprintf(&b, "  campo %s (%s): %q", f.Key, kind, f.Value)
		if f.ContentType != "" {
			fmt.Fprintf(&b, " [%s]", f.ContentType)
		}
		if f.Description != "" {
			fmt.Fprintf(&b, " — %s", f.Description)
		}
		b.WriteByte('\n')
	}

	for _, w := range warns {
		fmt.Fprintf(&b, "aviso: %s\n", w)
	}
	return b.String()
}

// TestRealCommands importa os comandos de testdata/comandos — o que os
// navegadores copiam, nos formatos de bash e de Windows, e o que as
// documentações de API costumam trazer — e compara cada resultado com o
// arquivo-ouro ao lado.
func TestRealCommands(t *testing.T) {
	files, err := filepath.Glob("testdata/comandos/*.txt")
	if err != nil || len(files) == 0 {
		t.Fatalf("sem comandos em testdata/comandos: %v", err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".txt")
		t.Run(name, func(t *testing.T) {
			command, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			req, warns, err := Parse(string(command))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			got := formatSnapshot(req, warns)

			golden := strings.TrimSuffix(file, ".txt") + ".golden"
			if *updateGolden {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (rode com -update para criar)", err)
			}
			if got != string(want) {
				t.Errorf("resultado diferente de %s\n--- deu\n%s--- quer\n%s", golden, got, want)
			}
		})
	}
}
