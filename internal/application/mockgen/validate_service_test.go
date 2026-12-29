package mockgen

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/service"
)

type generatedFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// serviceModelOutput monta o JSON que o modelo devolveria.
func serviceModelOutput(t *testing.T, runtime, name string, files []generatedFile, remove []string, notes string) string {
	t.Helper()
	if files == nil {
		files = []generatedFile{}
	}
	if remove == nil {
		remove = []string{}
	}
	b, err := json.Marshal(map[string]any{"runtime": runtime, "name": name, "files": files, "remove": remove, "notes": notes})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// parseService valida a saída no contexto montado de in, em português.
func parseService(t *testing.T, in Input, output string) (ai.MockGenerationResult, error) {
	t.Helper()
	c := buildContext(t, in)
	return c.Validate(i18n.WithLocale(context.Background(), i18n.PtBR), output, nil)
}

func hasWarning(res ai.MockGenerationResult, substr string) bool {
	return slices.ContainsFunc(res.Warnings, func(a string) bool { return strings.Contains(a, substr) })
}

func filePaths(files []ai.GeneratedServiceFile) []string {
	out := []string{}
	for _, f := range files {
		out = append(out, f.Path)
	}
	return out
}

const nodeServer = "const http = require('node:http');\n"

// O caso feliz: o serviço novo sai com a linguagem, o nome normalizado e os
// arquivos; mocks e estado vazios; a saída limpa para o próximo turno.
func TestNewServiceFromOutput(t *testing.T) {
	output := serviceModelOutput(t, "node", "Loja API!!", []generatedFile{{"server.js", nodeServer}}, nil, "Implementei GET /itens/:id.\x07")
	res, err := parseService(t, newServiceInput(""), output)
	if err != nil {
		t.Fatal(err)
	}
	s := res.Service
	if s == nil || s.ServiceID != "" || s.Preset != "node" || s.Name != "loja-api" || !slices.Equal(filePaths(s.Files), []string{"server.js"}) ||
		s.Files[0].Content != nodeServer || s.Remove == nil || len(s.Remove) != 0 {
		t.Fatalf("serviço = %+v", s)
	}
	if res.Mocks == nil || len(res.Mocks) != 0 || res.State != "" || res.Notes != "Implementei GET /itens/:id." || res.Output != output {
		t.Errorf("resultado = %+v", res)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("avisos = %v", res.Warnings)
	}
	// O JSON do evento result traz service com os nomes do contrato.
	b, _ := json.Marshal(res)
	for _, field := range []string{`"service":{"serviceId":"","preset":"node","name":"loja-api","files":[{"path":"server.js","content":`, `"remove":[]`, `"mocks":[]`} {
		if !strings.Contains(string(b), field) {
			t.Errorf("o JSON não tem %s: %s", field, b)
		}
	}
	if strings.Contains(string(b), `"error"`) {
		t.Errorf("o arquivo do rascunho não tem error (sem conferência de sintaxe): %s", b)
	}
}

// A linguagem: o nome por extenso casa sem aviso; fora das permitidas, a do
// arquivo de entrada presente, senão a primeira permitida, com aviso; na
// revisão fica a do serviço.
func TestServiceOutputRuntime(t *testing.T) {
	cases := []struct {
		name    string
		in      Input
		runtime string
		files   []generatedFile
		want    string
		warning string
	}{
		{"nome por extenso", newServiceInput(""), "Node.js", []generatedFile{{"server.js", nodeServer}}, "node", ""},
		{"caixa trocada", newServiceInput(""), "PYTHON", []generatedFile{{"server.py", "print(1)"}}, "python", ""},
		{"desconhecida pelo arquivo", newServiceInput(""), "ruby", []generatedFile{{"server.py", "print(1)"}}, "python", "fora"},
		{"desconhecida sem arquivo de entrada", newServiceInput(""), "ruby", []generatedFile{{"app.rb", "puts 1"}}, "node", "não está entre as permitidas"},
		{"vazia", newServiceInput(""), "", []generatedFile{{"server.ts", "Bun.serve({})"}}, "bun", "não disse a linguagem"},
		{"outra que a escolhida", newServiceInput("python"), "node", []generatedFile{{"server.js", nodeServer}}, "python", "não está entre as permitidas"},
		{"revisão em outra", revisionInput(savedService("s1", "loja", "node", "/", service.ServiceFile{Path: "server.js", Content: "x"}), ""),
			"python", []generatedFile{{"server.js", nodeServer}}, "node", "o serviço continua em Node.js"},
	}
	for _, c := range cases {
		res, err := parseService(t, c.in, serviceModelOutput(t, c.runtime, "x", c.files, nil, ""))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if res.Service.Preset != c.want {
			t.Errorf("%s: linguagem = %s, queria %s", c.name, res.Service.Preset, c.want)
		}
		switch {
		case c.warning == "" && slices.ContainsFunc(res.Warnings, func(a string) bool { return strings.Contains(a, "linguagem") }):
			t.Errorf("%s: aviso inesperado: %v", c.name, res.Warnings)
		case c.warning != "" && c.warning != "fora" && !hasWarning(res, c.warning):
			t.Errorf("%s: faltou o aviso %q: %v", c.name, c.warning, res.Warnings)
		case c.warning == "fora" && !hasWarning(res, "\"ruby\""):
			t.Errorf("%s: o aviso não diz o que o modelo pediu: %v", c.name, res.Warnings)
		}
	}
}

// O nome: normalizado; vazio vira a linguagem; na revisão é ignorado.
func TestServiceOutputName(t *testing.T) {
	for written, want := range map[string]string{
		"Store API":             "store-api",
		"  --Ação__Loja--  ":    "a-o-loja",
		"":                      "node",
		"!!!":                   "node",
		strings.Repeat("a", 60): strings.Repeat("a", maxGeneratedName),
	} {
		res, err := parseService(t, newServiceInput(""), serviceModelOutput(t, "node", written, []generatedFile{{"server.js", nodeServer}}, nil, ""))
		if err != nil || res.Service.Name != want {
			t.Errorf("%q: nome = %q (%v), queria %q", written, res.Service.Name, err, want)
		}
	}
	res, err := parseService(t, revisionInput(savedService("s1", "loja", "node", "/", service.ServiceFile{Path: "server.js", Content: "x"}), ""),
		serviceModelOutput(t, "node", "outro-nome", []generatedFile{{"server.js", nodeServer}}, nil, ""))
	if err != nil || res.Service.Name != "" || res.Service.ServiceID != "s1" {
		t.Errorf("revisão: %+v (%v)", res.Service, err)
	}
}

// Os caminhos: normalizados (\, ./, /app/, / no começo); os inválidos, os
// grandes e as travas saem com aviso; o repetido fica o
// último; o marcador ‹oculto› é avisado.
func TestServiceOutputFiles(t *testing.T) {
	big := strings.Repeat("x", service.MaxServiceFileBytes+1)
	files := []generatedFile{
		{"./server.js", "primeiro"},
		{`lib\dados.js`, "dados"},
		{"/app/lib/util.js", "util"},
		{"/raiz.js", "raiz"},
		{"../fora.js", "fora"},
		{"a/./b.js", "ponto"},
		{"grande.js", big},
		{"package-lock.json", "{}"},
		{"go.sum", "x"},
		{"segredo.js", "const t = '‹oculto›';"},
		{"SERVER.js", "o último"},
	}
	output := serviceModelOutput(t, "node", "loja", files, nil, "")
	res, err := parseService(t, newServiceInput(""), output)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"SERVER.js", "lib/dados.js", "lib/util.js", "raiz.js", "segredo.js"}
	if got := filePaths(res.Service.Files); !slices.Equal(got, want) {
		t.Errorf("arquivos = %v, queria %v", got, want)
	}
	if res.Service.Files[0].Content != "o último" {
		t.Errorf("o repetido não ficou o último: %q", res.Service.Files[0].Content)
	}
	for _, warning := range []string{"caminho inválido (../fora.js)", "caminho inválido (a/./b.js)", "grande.js que o modelo escreveu passa do limite",
		"package-lock.json, que ficou de fora", "go.sum, que ficou de fora", "mais de uma vez", "segredo.js tem o marcador ‹oculto›",
		"falta server.js"} {
		if !hasWarning(res, warning) {
			t.Errorf("faltou o aviso %q: %v", warning, res.Warnings)
		}
	}
}

// O Go sem go.mod ganha o do exemplo, com aviso; com go.mod (escrito ou
// atual), nada muda.
func TestMissingGoMod(t *testing.T) {
	res, err := parseService(t, newServiceInput("go"), serviceModelOutput(t, "go", "api", []generatedFile{{"main.go", "package main\n"}}, nil, ""))
	if err != nil {
		t.Fatal(err)
	}
	if got := filePaths(res.Service.Files); !slices.Equal(got, []string{"main.go", "go.mod"}) || !hasWarning(res, "faltava o go.mod") {
		t.Errorf("arquivos = %v, avisos %v", got, res.Warnings)
	}
	if res.Service.Files[1].Content != "module example.com/service\n\ngo 1.22\n" {
		t.Errorf("go.mod = %q", res.Service.Files[1].Content)
	}
	svc := savedService("s1", "api", "go", "/", service.ServiceFile{Path: "go.mod", Content: "module x\n"}, service.ServiceFile{Path: "main.go", Content: "package main\n"})
	res, err = parseService(t, revisionInput(svc, ""), serviceModelOutput(t, "go", "", []generatedFile{{"main.go", "package main\n// novo\n"}}, nil, ""))
	if err != nil || hasWarning(res, "go.mod") || !slices.Equal(filePaths(res.Service.Files), []string{"main.go"}) {
		t.Errorf("revisão com go.mod: %+v %v (%v)", res.Service, res.Warnings, err)
	}
}

// A remoção: só na revisão, só o que existe hoje (pelo caminho de hoje) e
// nunca o que o modelo também escreveu; a revisão sem mudança é aviso.
func TestServiceOutputRemove(t *testing.T) {
	svc := savedService("s1", "loja", "node", "/",
		service.ServiceFile{Path: "server.js", Content: "x"}, service.ServiceFile{Path: "lib/velho.js", Content: "v"}, service.ServiceFile{Path: "Dados.json", Content: "{}"})
	output := serviceModelOutput(t, "node", "", []generatedFile{{"server.js", "y"}},
		[]string{"lib/velho.js", "/app/dados.json", "server.js", "nao-existe.js", "lib/velho.js"}, "")
	res, err := parseService(t, revisionInput(svc, ""), output)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Service.Remove, []string{"lib/velho.js", "Dados.json"}) {
		t.Errorf("remove = %v", res.Service.Remove)
	}
	// Serviço novo: remove ignorado.
	res, err = parseService(t, newServiceInput(""), serviceModelOutput(t, "node", "x", []generatedFile{{"server.js", "y"}}, []string{"server.js"}, ""))
	if err != nil || len(res.Service.Remove) != 0 {
		t.Errorf("novo: remove = %v (%v)", res.Service.Remove, err)
	}
	// Revisão sem mudança: aviso, sem erro.
	res, err = parseService(t, revisionInput(svc, ""), serviceModelOutput(t, "node", "", nil, []string{"nao-existe.js"}, "Nada a mudar."))
	if err != nil || !hasWarning(res, "não mudou nenhum arquivo") || len(res.Service.Files) != 0 {
		t.Errorf("sem mudança: %+v %v (%v)", res.Service, res.Warnings, err)
	}
	// O arquivo de entrada removido na revisão é avisado.
	res, err = parseService(t, revisionInput(svc, ""), serviceModelOutput(t, "node", "", nil, []string{"server.js"}, ""))
	if err != nil || !hasWarning(res, "falta server.js") {
		t.Errorf("entrada removida: %v (%v)", res.Warnings, err)
	}
}

// Na revisão, o arquivo que o modelo reescreve com outra caixa no caminho
// ("Server.js", "LIB/Util.js") é o de hoje e vai com o caminho de hoje: a
// tela mescla pelo caminho exato, e os dois caminhos juntos fariam o salvar
// falhar ("aparece mais de uma vez"). Num serviço novo, a caixa do modelo fica.
func TestRevisionWithDifferentPathCase(t *testing.T) {
	svc := savedService("s1", "loja", "node", "/",
		service.ServiceFile{Path: "server.js", Content: "x"}, service.ServiceFile{Path: "lib/util.js", Content: "u"})
	output := serviceModelOutput(t, "node", "", []generatedFile{{"Server.js", "novo"}, {"LIB/Util.js", "u2"}, {"Novo.js", "n"}}, nil, "")
	res, err := parseService(t, revisionInput(svc, ""), output)
	if err != nil {
		t.Fatal(err)
	}
	if got := filePaths(res.Service.Files); !slices.Equal(got, []string{"server.js", "lib/util.js", "Novo.js"}) {
		t.Errorf("arquivos = %v", got)
	}
	if res.Service.Files[0].Content != "novo" || res.Service.Files[1].Content != "u2" {
		t.Errorf("conteúdo = %+v", res.Service.Files)
	}
	if hasWarning(res, "falta server.js") {
		t.Errorf("aviso falso do arquivo de entrada: %v", res.Warnings)
	}
	res, err = parseService(t, newServiceInput(""), serviceModelOutput(t, "node", "x", []generatedFile{{"Server.js", "y"}}, nil, ""))
	if err != nil || !slices.Equal(filePaths(res.Service.Files), []string{"Server.js"}) {
		t.Errorf("novo: %v (%v)", filePaths(res.Service.Files), err)
	}
	// A trava escrita com outra caixa é a mesma trava: fica de fora, com o
	// aviso, e não vai por cima da trava de verdade do serviço revisto.
	withLock := savedService("s2", "loja", "node", "/",
		service.ServiceFile{Path: "server.js", Content: "x"}, service.ServiceFile{Path: "package-lock.json", Content: "{}"})
	res, err = parseService(t, revisionInput(withLock, ""), serviceModelOutput(t, "node", "", []generatedFile{{"server.js", "y"}, {"Package-Lock.json", "inventada"}}, nil, ""))
	if err != nil || !slices.Equal(filePaths(res.Service.Files), []string{"server.js"}) || !hasWarning(res, "ficou de fora") {
		t.Errorf("trava com outra caixa: %v %v (%v)", filePaths(res.Service.Files), res.Warnings, err)
	}
}

// Os erros: sem JSON, serviço novo sem arquivo aproveitável e serviço
// montado que MockService.Validate recusa (o motivo vai na mensagem).
func TestServiceOutputErrors(t *testing.T) {
	cases := map[string]struct {
		in     Input
		output string
		substr string
	}{
		"sem JSON":        {newServiceInput(""), "não é JSON", "não é o JSON esperado"},
		"texto antes":     {newServiceInput(""), `Aqui: {"runtime":"node"}`, "não é o JSON esperado"},
		"tipo errado":     {newServiceInput(""), `{"runtime":"node","files":"server.js"}`, "não é o JSON esperado"},
		"grande demais":   {newServiceInput(""), `{"notes":"` + strings.Repeat("x", maxOutput) + `"}`, "não é o JSON esperado"},
		"sem arquivo":     {newServiceInput(""), serviceModelOutput(t, "node", "x", []generatedFile{{"../fora.js", "x"}}, nil, ""), "nenhum arquivo aproveitável"},
		"arquivo e pasta": {newServiceInput(""), serviceModelOutput(t, "node", "x", []generatedFile{{"server.js", "x"}, {"lib", "x"}, {"lib/a.js", "x"}}, nil, ""), "é arquivo e também a pasta"},
		"revisão estoura": {revisionInput(savedService("s1", "loja", "node", "/", service.ServiceFile{Path: "lib", Content: "x"}), ""), serviceModelOutput(t, "node", "", []generatedFile{{"lib/a.js", "x"}}, nil, ""), "recusado"},
	}
	for name, c := range cases {
		_, err := parseService(t, c.in, c.output)
		if err == nil || !strings.Contains(i18n.Localize(err, i18n.PtBR), c.substr) {
			t.Errorf("%s: erro = %v", name, err)
		}
	}
}

// As tolerâncias de hoje valem no destino serviço: BOM, raciocínio, cerca e
// texto depois do JSON, cada um com o seu aviso; a saída guardada é o JSON
// limpo.
func TestServiceOutputTolerances(t *testing.T) {
	raw := serviceModelOutput(t, "node", "x", []generatedFile{{"server.js", nodeServer}}, nil, "")
	for name, wrapped := range map[string]string{
		"BOM":        "\uFEFF" + raw,
		"raciocínio": "<think>vou escrever</think>\n" + raw,
		"cerca":      "```json\n" + raw + "\n```",
		"sobra":      raw + "\nPronto!",
	} {
		res, err := parseService(t, newServiceInput(""), wrapped)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if res.Output != raw || len(res.Warnings) != 1 || res.Service == nil || len(res.Service.Files) != 1 {
			t.Errorf("%s: %+v", name, res)
		}
	}
}

// Os avisos novos saem nos três idiomas.
func TestServiceWarningsInThreeLanguages(t *testing.T) {
	output := serviceModelOutput(t, "ruby", "x", []generatedFile{{"app.rb", "x"}, {"go.sum", "x"}}, nil, "")
	c := buildContext(t, newServiceInput(""))
	byLocale := map[i18n.Locale][]string{}
	for _, l := range i18n.Supported() {
		res, err := c.Validate(i18n.WithLocale(context.Background(), l), output, nil)
		if err != nil {
			t.Fatal(err)
		}
		byLocale[l] = res.Warnings
	}
	if slices.Equal(byLocale[i18n.PtBR], byLocale[i18n.En]) || slices.Equal(byLocale[i18n.PtBR], byLocale[i18n.Es]) || len(byLocale[i18n.En]) != 3 {
		t.Errorf("avisos por idioma: %v", byLocale)
	}
}
