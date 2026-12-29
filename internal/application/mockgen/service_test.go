package mockgen

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

func testPresets() []service.ServicePreset {
	return []service.ServicePreset{
		{ID: "node", Name: "Node.js", Image: "node:lts-alpine", Port: 8080, MemoryMiB: 512, ReadyTimeoutSec: 30,
			Env:   []service.ServiceEnv{{Name: "NODE_ENV", Value: "development"}},
			Files: []service.ServiceFile{{Path: "server.js", Content: "// exemplo do node\nrequire('node:http');\n"}}},
		{ID: "python", Name: "Python", Image: "python:3-alpine", Port: 8080, MemoryMiB: 512, ReadyTimeoutSec: 30,
			Files: []service.ServiceFile{{Path: "server.py", Content: "# exemplo do python\n"}}},
		{ID: "bun", Name: "Bun", Image: "oven/bun:1-alpine", Port: 8080, MemoryMiB: 512, ReadyTimeoutSec: 30,
			Files: []service.ServiceFile{{Path: "server.ts", Content: "// exemplo do bun\n"}}},
		{ID: "php", Name: "PHP", Image: "php:8-cli-alpine", Port: 8080, MemoryMiB: 256, ReadyTimeoutSec: 30,
			Files: []service.ServiceFile{{Path: "router.php", Content: "<?php // exemplo do php\n"}}},
		{ID: "go", Name: "Go", Image: "golang:1-alpine", Port: 8080, MemoryMiB: 1024, ReadyTimeoutSec: 120,
			Files: []service.ServiceFile{{Path: "go.mod", Content: "module example.com/service\n\ngo 1.22\n"}, {Path: "main.go", Content: "package main\n"}}},
	}
}

// savedService é um serviço de predefinição desta coleção (c1), como o
// banco o devolve com o conteúdo.
func savedService(id, name, preset, prefix string, files ...service.ServiceFile) service.MockService {
	return service.MockService{ID: id, CollectionID: "c1", Name: name, Mode: service.MockServiceModePreset, Preset: preset,
		Image: preset + ":teste", Port: 8080, PathPrefix: prefix, CORS: service.MockServiceCORSResqui, Workdir: "/app",
		BuildNetwork: service.MockServiceBuildNetworkAuto, MemoryMiB: 512, CPUs: 1,
		ReadyTimeoutSec: 30, Approved: true, Files: files}
}

// newServiceInput é singleRequest no destino serviço novo.
func newServiceInput(preset string) Input {
	in := singleRequest()
	in.Request.Service = &ai.ServiceGeneration{Preset: preset}
	in.Presets = testPresets()
	return in
}

// revisionInput é singleRequest revendo svc, sem alvos.
func revisionInput(svc service.MockService, console string) Input {
	in := singleRequest()
	in.Request.RequestIDs = nil
	in.Request.Service = &ai.ServiceGeneration{ServiceID: svc.ID, Console: console}
	in.Services = []service.MockService{svc}
	in.Presets = testPresets()
	return in
}

func buildContext(t *testing.T, in Input) Context {
	t.Helper()
	c, err := Build(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func assertContains(t *testing.T, text string, substrs ...string) {
	t.Helper()
	for _, s := range substrs {
		if !strings.Contains(text, s) {
			t.Errorf("faltou %q em:\n%s", s, text)
		}
	}
}

func assertNotContains(t *testing.T, text string, substrs ...string) {
	t.Helper()
	for _, s := range substrs {
		if strings.Contains(text, s) {
			t.Errorf("não devia ter %q em:\n%s", s, text)
		}
	}
}

// Serviço novo com a linguagem automática: a seção # Service diz que o
// modelo escolhe, o prefixo é a raiz e o CORS é do Resqui; os alvos são rotas
// que o servidor implementa; o estado compartilhado (ctx.state) some. O
// prompt e o esquema são os do serviço.
func TestNewServiceContext(t *testing.T) {
	c := buildContext(t, newServiceInput(""))
	assertContains(t, c.Text,
		"\n# Service\nkind: new service\n",
		"runtime: your choice among node, python, bun, php, go (the developer did not choose one)\n",
		"path prefix: / (requests reach the server with the collection's paths unchanged)\n",
		"CORS: Resqui answers preflight requests and sets the Access-Control-* headers; do not set them\n",
		"# Targets\nThe server must implement each target below.\n",
		"## T1: GET /itens/{{id}}\nkind: route the server implements\n",
		"path parameters: id\n")
	assertNotContains(t, c.Text, "# Shared state", "req.params", "kind: new code mock", "starting point", "current files")
	if strings.Index(c.Text, "# Service") > strings.Index(c.Text, "# Targets") {
		t.Error("a seção do serviço tem de vir antes dos alvos (o corte do teto é no fim)")
	}
	if !c.IsService() || c.SystemPrompt() != ServiceSystemPrompt() {
		t.Error("o prompt de sistema não é o do serviço")
	}
	var schema struct {
		Properties struct {
			Runtime struct {
				Enum []string `json:"enum"`
			} `json:"runtime"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(c.OutputSchema(), &schema); err != nil || !slices.Equal(schema.Properties.Runtime.Enum, service.ServicePresetIDs()) {
		t.Errorf("enum = %v (%v)", schema.Properties.Runtime.Enum, err)
	}

	// Com a linguagem escolhida: o nome por extenso, o exemplo como molde e
	// os nomes das variáveis da predefinição (nunca os valores).
	c = buildContext(t, newServiceInput("node"))
	assertContains(t, c.Text, "runtime: node (Node.js)\n", "starting point (the example Resqui ships for this runtime; adapt it or start over):\n### server.js\n```js\n// exemplo do node",
		"environment variable names: NODE_ENV\n")
	assertNotContains(t, c.Text, "development")

	// Com um serviço na raiz, o novo nasce num prefixo próprio, tirado antes
	// de encaminhar; o outro serviço aparece com o prefixo.
	in := newServiceInput("")
	in.Services = []service.MockService{savedService("s9", "pagamentos", "python", "/")}
	c = buildContext(t, in)
	assertContains(t, c.Text, "path prefix: /<the service name>, removed before forwarding",
		"other services in this collection: pagamentos (prefix /)\n")
}

// A revisão: os arquivos atuais, o prefixo com stripPrefix, os nomes das
// variáveis (os valores não), o estado lido do gerente e o console que a
// tela mandou. Zero alvos é aceito.
func TestRevisionContext(t *testing.T) {
	svc := savedService("s1", "loja-1", "node", "/loja",
		service.ServiceFile{Path: "server.js", Content: "const env = process.env.NODE_ENV || 'development';\n"},
		service.ServiceFile{Path: "package.json", Content: `{"dependencies":{"expresss":"^4"}}`})
	svc.StripPrefix = true
	svc.Env = []service.ServiceEnv{{Name: "NODE_ENV", Value: "development"}, {Name: "API_TOKEN", Value: "um-token-bem-secreto", Secret: true}}
	in := revisionInput(svc, "[resqui] Construindo as dependências…\n[stderr] npm error 404 Not Found - GET https://registry.npmjs.org/expresss\n[resqui] Falhou")
	exitCode := 1
	in.ServiceStatus = &service.ServiceStatus{ServiceID: "s1", State: service.ServiceStateFailed, Reason: service.ServiceReasonBuild,
		Detail: `RUN ["npm","install","--omit=dev"] exited with 1`, ExitCode: &exitCode}
	c := buildContext(t, in)
	assertContains(t, c.Text,
		"kind: revise the existing service \"loja-1\"\n",
		"runtime: node (Node.js)\n",
		"path prefix: /loja, removed before forwarding (a request to /loja/items reaches the server as /items)\n",
		"environment variable names: NODE_ENV, API_TOKEN\n",
		"current files:\n### server.js\n```js\nconst env = process.env.NODE_ENV || 'development';\n```\n### package.json\n```json\n",
		"status of the last run: failed (reason: build)\nexit code: 1\ndetail: RUN [\"npm\",\"install\",\"--omit=dev\"] exited with 1\n",
		"console (last lines, oldest first):\n```text\n[resqui] Construindo as dependências…\n[stderr] npm error 404 Not Found",
		"# Targets\nNo targets were chosen: the request is about the current files of the service.\n")
	// A pasta de trabalho e a rede só entram quando diferem do padrão que o
	// prompt de sistema descreve (/app, sem rede).
	assertNotContains(t, c.Text, "um-token-bem-secreto", "starting point", "# Shared state", "working directory:", "network:")
	if len(c.Targets) != 0 {
		t.Errorf("alvos = %v", c.Targets)
	}
	var schema struct {
		Properties struct {
			Runtime struct {
				Enum []string `json:"enum"`
			} `json:"runtime"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(c.OutputSchema(), &schema); err != nil || !slices.Equal(schema.Properties.Runtime.Enum, []string{"node"}) {
		t.Errorf("enum da revisão = %v (%v)", schema.Properties.Runtime.Enum, err)
	}

	// O prefixo mantido e o CORS do servidor.
	svc.StripPrefix, svc.CORS = false, service.MockServiceCORSService
	c = buildContext(t, revisionInput(svc, ""))
	assertContains(t, c.Text, "path prefix: /loja, kept (a request to /loja/items reaches the server as /loja/items)\n",
		"CORS: the server handles it: answer preflight requests and set the Access-Control-* headers\n")
	assertNotContains(t, c.Text, "console (")

	// Outra pasta de trabalho: o contexto diz, porque o prompt de sistema fala
	// em /app.
	svc.Workdir = "/srv/loja"
	c = buildContext(t, revisionInput(svc, ""))
	assertContains(t, c.Text, "working directory: /srv/loja (the files are copied there, not to /app)\n")
}

// Nenhum segredo sai: nem o valor de uma variável Secret de um serviço (o
// revisto ou outro) colado num arquivo atual, no console ou no detalhe do
// estado, nem os segredos da coleção, do ambiente e o token da API ali.
func TestServiceRedactsAllSecrets(t *testing.T) {
	in := collectionWithSecrets()
	revised := savedService("s1", "loja", "node", "/",
		service.ServiceFile{Path: "server.js", Content: strings.Join([]string{
			"const token = 'VAZOU-segredo-do-servico';",
			"const outro = 'VAZOU-segredo-de-outro-servico';",
			"const col = 'VAZOU-variavel-secreta';",
			"const amb = 'VAZOU-segredo-do-ambiente';",
			"const api = 'VAZOU-token-da-api-do-resqui';",
			"const h = 'Authorization: Bearer VAZOUbearernoarquivo123';",
		}, "\n")})
	revised.Env = []service.ServiceEnv{{Name: "API_TOKEN", Value: "VAZOU-segredo-do-servico", Secret: true}}
	other := savedService("s2", "pagamentos", "python", "/pagamentos")
	other.Env = []service.ServiceEnv{{Name: "CHAVE", Value: "VAZOU-segredo-de-outro-servico", Secret: true}}
	in.Services = []service.MockService{revised, other}
	in.Presets = testPresets()
	in.Request.Service = &ai.ServiceGeneration{ServiceID: "s1", Console: strings.Join([]string{
		"[stderr] token inválido: VAZOU-segredo-do-servico",
		"[stderr] outro: VAZOU-segredo-de-outro-servico",
		"[request] GET /x?api_key=VAZOU-chave-na-query 401 2ms",
		"[stderr] Authorization: Bearer VAZOUbearernoconsole123",
		"[stdout] ambiente VAZOU-segredo-do-ambiente global VAZOU-segredo-global",
		"[stdout] eco VAZOU-token-da-api-do-resqui",
	}, "\n")}
	in.ServiceStatus = &service.ServiceStatus{ServiceID: "s1", State: service.ServiceStateExited, Reason: service.ServiceReasonExit,
		Detail: "saiu com VAZOU-segredo-do-servico"}
	text := assertNoLeak(t, "revisão", in)
	assertContains(t, text, "current files:", "console (last lines", "status of the last run: exited")

	// O serviço novo também oculta os segredos dos serviços da coleção.
	in.Request.Service = &ai.ServiceGeneration{}
	in.Services = []service.MockService{other}
	in.Requests[0].Description = "a chave é VAZOU-segredo-de-outro-servico"
	assertNoLeak(t, "novo", in)
}

// Os tetos: os arquivos atuais somam até 128 KiB (o resto vai só com nome e
// tamanho, com aviso), e o console fica com o fim, em 32 KiB, começando numa
// linha inteira.
func TestFilesAndConsoleLimits(t *testing.T) {
	big := strings.Repeat("// linha de código\n", (60<<10)/19)
	svc := savedService("s1", "loja", "node", "/",
		service.ServiceFile{Path: "a.js", Content: big},
		service.ServiceFile{Path: "b.js", Content: big},
		service.ServiceFile{Path: "c.js", Content: big})
	var console strings.Builder
	for i := 0; console.Len() < 40<<10; i++ {
		fmt.Fprintf(&console, "[stdout] linha %05d do console\n", i)
	}
	console.WriteString("[stderr] a última linha")
	in := revisionInput(svc, console.String())
	c, err := Build(i18n.WithLocale(context.Background(), i18n.PtBR), in)
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, c.Text, "### a.js\n", "### b.js\n", "other current files (content omitted for size): c.js (", "earlier lines omitted",
		"[stderr] a última linha\n```")
	assertNotContains(t, c.Text, "### c.js", "linha 00000 do console")
	if !slices.ContainsFunc(c.Warnings, func(a string) bool { return strings.Contains(a, "128 KiB") }) {
		t.Errorf("sem o aviso do teto dos arquivos: %v", c.Warnings)
	}
	// O console começa numa linha inteira.
	idx := strings.Index(c.Text, "earlier lines omitted):\n```text\n")
	if idx < 0 {
		t.Fatal("sem o console")
	}
	firstLine := c.Text[idx+len("earlier lines omitted):\n```text\n"):]
	if !strings.HasPrefix(firstLine, "[stdout] linha ") {
		t.Errorf("o console começa no meio de uma linha: %q", firstLine[:40])
	}
	start, end := strings.Index(c.Text, "```text\n"), strings.LastIndex(c.Text, "[stderr] a última linha")
	if end-start > ai.MaxServiceGenerationConsoleBytes+64 {
		t.Errorf("o console passou do teto: %d bytes", end-start)
	}
}

// O alvo cuja rota tem um mock ligado (de resposta fixa ou com código) ganha
// o aviso de que o mock responde antes do serviço; o desligado não.
func TestEnabledMockOnTargetRouteWarns(t *testing.T) {
	for _, tc := range []struct {
		mock mock.Mock
		warn bool
	}{
		{mock.Mock{ID: "m1", CollectionID: "c1", Name: "Fixo", Method: "GET", Path: "/itens/:id", Enabled: true}, true},
		{mock.Mock{ID: "m2", CollectionID: "c1", Name: "Com código", Method: "GET", Path: "/itens/{{x}}", Kind: mock.MockKindCode, Code: "function handle(){}", Enabled: true}, true},
		{mock.Mock{ID: "m3", CollectionID: "c1", Name: "Desligado", Method: "GET", Path: "/itens/:id"}, false},
		{mock.Mock{ID: "m4", CollectionID: "c1", Name: "Outro método", Method: "POST", Path: "/itens/:id", Enabled: true}, false},
	} {
		in := newServiceInput("")
		mk := tc.mock
		in.Mocks = []*mock.Mock{&mk}
		c, err := Build(i18n.WithLocale(context.Background(), i18n.PtBR), in)
		if err != nil {
			t.Fatal(err)
		}
		has := slices.ContainsFunc(c.Warnings, func(a string) bool { return strings.Contains(a, "responde antes do serviço") })
		if has != tc.warn {
			t.Errorf("%s: aviso = %v, avisos %v", mk.Name, has, c.Warnings)
		}
		// O aviso de "escolha o mock em vez da requisição" é dos mocks.
		if slices.ContainsFunc(c.Warnings, func(a string) bool {
			return strings.Contains(a, "escolha o mock") || strings.Contains(a, "X-Resqui-Mock")
		}) {
			t.Errorf("%s: aviso dos mocks no destino serviço: %v", mk.Name, c.Warnings)
		}
	}
}

// As recusas do destino serviço são erro de entrada (400 na rota).
func TestServiceRejections(t *testing.T) {
	full := func() []service.MockService {
		var out []service.MockService
		for i := range service.MaxServicesPerCollection {
			out = append(out, savedService(fmt.Sprintf("s%d", i), fmt.Sprintf("svc-%d", i), "node", fmt.Sprintf("/p%d", i)))
		}
		return out
	}
	imageSvc := savedService("img", "imagem", "", "/img")
	imageSvc.Mode, imageSvc.Preset = service.MockServiceModeImage, ""
	otherCol := savedService("fora", "fora", "node", "/fora")
	otherCol.CollectionID = "c2"
	cases := map[string]func(in *Input){
		"mocks entre os alvos": func(in *Input) {
			in.Mocks = []*mock.Mock{{ID: "m1", CollectionID: "c1", Name: "x", Method: "GET", Path: "/y", Kind: mock.MockKindCode, Code: "function handle(){}"}}
			in.Request.MockIDs = []string{"m1"}
		},
		"serviço que não existe": func(in *Input) { in.Request.Service.ServiceID = "nada" },
		"serviço de outra coleção": func(in *Input) {
			in.Services = []service.MockService{otherCol}
			in.Request.Service.ServiceID = "fora"
		},
		"serviço no modo imagem": func(in *Input) {
			in.Services = []service.MockService{imageSvc}
			in.Request.Service.ServiceID = "img"
		},
		"predefinição desconhecida": func(in *Input) { in.Request.Service.Preset = "ruby" },
		"coleção no teto":           func(in *Input) { in.Services = full() },
	}
	for name, mutate := range cases {
		in := newServiceInput("")
		mutate(&in)
		if _, err := Build(context.Background(), in); err == nil {
			t.Errorf("%s: aceito", name)
		}
	}
	// A revisão numa coleção no teto é aceita: não cria serviço.
	in := newServiceInput("")
	in.Services = full()
	in.Request.Service.ServiceID = "s0"
	if _, err := Build(context.Background(), in); err != nil {
		t.Errorf("revisão na coleção cheia: %v", err)
	}
	// Serviço novo sem alvo é recusado (a regra de sempre); só a revisão
	// aceita zero alvos.
	in = newServiceInput("")
	in.Request.RequestIDs = nil
	if _, err := Build(context.Background(), in); err == nil {
		t.Error("serviço novo sem alvos aceito")
	}
}

// Duas requisições na mesma rota são erro nos mocks (um alvo por rota) e
// aceitas no serviço: o servidor implementa a rota uma vez.
func TestDuplicateRouteInService(t *testing.T) {
	in := newServiceInput("")
	in.Requests = append(in.Requests, &collection.Request{ID: "r2", CollectionID: "c1", Name: "Buscar outro", Method: "GET", URL: "/itens/:codigo"})
	in.Request.RequestIDs = []string{"r1", "r2"}
	c := buildContext(t, in)
	if len(c.Targets) != 2 {
		t.Errorf("alvos = %v", c.Targets)
	}
	in.Request.Service = nil
	if _, err := Build(context.Background(), in); err == nil {
		t.Error("rota repetida aceita nos mocks")
	}
}

// Sem service, o contexto, o prompt e o esquema são os de sempre.
func TestWithoutServiceNothingChanges(t *testing.T) {
	c := buildContext(t, singleRequest())
	if c.IsService() || c.SystemPrompt() != SystemPrompt() || string(c.OutputSchema()) != string(OutputSchema(c.Targets)) {
		t.Error("o destino dos mocks mudou")
	}
	assertContains(t, c.Text, "Write one handler for each target below.", "kind: new code mock for this request", "# Shared state")
	assertNotContains(t, c.Text, "# Service")
}
