package postman

import (
	"bytes"
	"os"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
)

// addSeeds junta os arquivos de testdata e alguns casos de borda.
func addSeeds(f *testing.F, files []string, extras ...string) {
	f.Helper()
	for _, name := range files {
		raw, err := os.ReadFile("testdata/" + name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(raw)
	}
	for _, e := range extras {
		f.Add([]byte(e))
	}
}

// FuzzImport: nenhum JSON derruba a leitura nem a faz demorar além dos
// limites. O que ela aceita passa pela validação de quem grava, sai pela
// exportação e volta pela leitura.
func FuzzImport(f *testing.F) {
	addSeeds(f, []string{"exemplo.postman_collection.json", "completo.postman_collection.json", "exportado.postman_collection.json"},
		`{"info":{"name":"X"},"item":[{"name":"r","request":"http://x/:id?a#b"}]}`,
		`{"info":{"name":"X"},"item":[{"name":"p","item":[{"name":"q","item":null,"request":{"url":{"host":"h","port":1,"path":"a"}}}]}]}`,
		`{"collection":{"info":{"name":"X"},"item":[]}}`,
		`{"info":{"name":"X"},"auth":{"type":"jwt","jwt":{"payload":{"a":[1,{"b":null}]}}},"item":[]}`,
		`{"info":{"name":"X"},"item":[{"name":"r","request":{"body":{"mode":"graphql","graphql":{"variables":[1]}}},"response":[{"code":"201","header":"A: b"}]}]}`,
		`{"info":{"name":"X"},"protocolProfileBehavior":{"protocolVersion":"http3"},"item":[{"name":"r","protocolProfileBehavior":{"protocolVersion":"http3"},"request":"https://x"}]}`,
	)
	f.Fuzz(func(t *testing.T, raw []byte) {
		doc, ws, err := Import(raw)
		if err != nil {
			return
		}
		if ws == nil {
			t.Fatal("avisos nulos")
		}
		if _, err := portable.Validate(doc); err != nil {
			t.Fatalf("a leitura produziu uma árvore inválida: %v", err)
		}
		out, ws, err := Export(doc, ExportOptions{ID: "fuzz"})
		if err != nil || ws == nil {
			t.Fatalf("exportar o que foi importado: %v", err)
		}
		back, _, err := Import(out)
		if err != nil {
			t.Fatalf("reimportar o que foi exportado: %v\n%s", err, out)
		}
		f1, r1 := portable.CountNodes(doc.Items)
		f2, r2 := portable.CountNodes(back.Items)
		if f1 != f2 || r1 != r2 {
			t.Fatalf("a ida e volta mudou a árvore: %d/%d → %d/%d", f1, r1, f2, r2)
		}
		// Ponto fixo: o que o Resqui escreve, lido e escrito de novo, sai byte
		// a byte igual. Qualquer campo que a leitura entenda diferente do que a
		// escrita quis dizer (raw e componentes, tipo de valor, fragmento
		// vazio) quebra aqui.
		again, _, err := Export(back, ExportOptions{ID: "fuzz"})
		if err != nil {
			t.Fatalf("exportar de novo: %v", err)
		}
		if !bytes.Equal(out, again) {
			t.Fatalf("a exportação não é ponto fixo:\n%s\n---\n%s", out, again)
		}
	})
}

// FuzzReadScope: arquivos de ambiente e de globais nunca derrubam a leitura,
// e o que é lido sai e volta.
func FuzzReadScope(f *testing.F) {
	addSeeds(f, []string{"exemplo.postman_environment.json", "exemplo.postman_globals.json"},
		`[{"key":"a","value":{"b":1},"enabled":false}]`,
		`{"globals":{"values":[{"id":"x","value":null,"disabled":true}]}}`,
	)
	f.Fuzz(func(t *testing.T, raw []byte) {
		if env, ws, err := ReadEnvironment(raw); err == nil {
			if ws == nil {
				t.Fatal("avisos nulos")
			}
			out, err := WriteEnvironment(env, WriteOptions{})
			if err != nil {
				t.Fatalf("escrever o que foi lido: %v", err)
			}
			if _, _, err := ReadEnvironment(out); err != nil {
				t.Fatalf("ler o que foi escrito: %v", err)
			}
		}
		if vars, _, err := ReadGlobals(raw); err == nil {
			if _, err := WriteGlobals(vars, WriteOptions{}); err != nil {
				t.Fatalf("escrever as globais lidas: %v", err)
			}
		}
	})
}

// FuzzRequestFromJSON: a saída de um script é dado não confiável. Nenhuma
// forma derruba a leitura, e o que é lido sai e volta.
func FuzzRequestFromJSON(f *testing.F) {
	f.Add([]byte(`{"method":"post","url":{"raw":"http://h/1","host":["h"],"path":[":id"],"variable":[{"key":"id","value":"1"}]},"header":"A: 1","body":{"mode":"formdata","formdata":[{"key":"f","type":"file","src":"resqui-file:x"}]},"auth":{"type":"oauth1","oauth1":{"addParamsToHeader":true}}}`))
	f.Add([]byte(`"http://h/x?a=1"`))
	f.Add([]byte(`{"url":{"query":"a=1&b"},"body":{"mode":"file","file":"resqui-file:y"},"auth":null}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		_, _, _ = AuthFromJSON(raw)
		r, ws, err := RequestFromJSON(raw)
		if err != nil {
			return
		}
		if ws == nil {
			t.Fatal("avisos nulos")
		}
		out, err := RequestToJSON(r)
		if err != nil {
			t.Fatalf("escrever o que foi lido: %v", err)
		}
		back, _, err := RequestFromJSON(out)
		if err != nil {
			t.Fatalf("ler o que foi escrito: %v\n%s", err, out)
		}
		// Ponto fixo, como em FuzzImport: a requisição que volta de um script
		// sem mudança nenhuma não pode sair diferente da que foi.
		again, err := RequestToJSON(back)
		if err != nil {
			t.Fatalf("escrever de novo: %v", err)
		}
		if !bytes.Equal(out, again) {
			t.Fatalf("a escrita não é ponto fixo:\n%s\n---\n%s", out, again)
		}
	})
}
