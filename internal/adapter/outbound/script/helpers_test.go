package script

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestMain compila o bootstrap e as bibliotecas antes de qualquer teste. Sem
// isso, o primeiro teste a usar cada biblioteca pagaria a compilação dela
// dentro do próprio prazo — e com -race, que deixa tudo várias vezes mais
// lento, um prazo curto de teste estouraria por um motivo que não é o que o
// teste mede.
func TestMain(m *testing.M) {
	New(Options{}).Warm()
	os.Exit(m.Run())
}

func ptr[T any](v T) *T { return &v }

// testGenerator atende DynamicVars com valores previsíveis, para os testes
// não dependerem do gerador de verdade (que é de outro pacote).
type testGenerator struct{ calls atomic.Int64 }

func (g *testGenerator) Generate(name string) (string, bool) {
	n := g.calls.Add(1)
	switch name {
	case "$guid", "$randomUUID":
		return fmt.Sprintf("00000000-0000-4000-8000-%012d", n), true
	case "$timestamp":
		return strconv.FormatInt(time.Now().Unix(), 10), true
	case "$randomInt":
		return strconv.FormatInt(n%1001, 10), true
	}
	return "", false
}

// testEngine é o Engine que os testes usam quando não precisam de nada de
// especial: sem Sender, sem jar, com o gerador previsível.
var testEngine = New(Options{Dynamic: &testGenerator{}})

// testInput é uma execução de pós-resposta com um pouco de tudo.
func testInput(code string) Input {
	return Input{
		Event: EventTest, Name: "teste", Code: code,
		Info: Info{RequestName: "Buscar usuário", RequestID: "req-1", Iteration: 0, IterationCount: 1,
			Path: []string{"API", "Usuários", "Buscar usuário"}, Current: "Buscar usuário"},
		Request: Request{
			Method: "GET", URL: URL{Raw: "https://api.exemplo.com:8443/v1/users/:id/posts?ativo=true&tag=a&tag=b#topo"},
			Header: []Header{{Key: "Accept", Value: "application/json"}, {Key: "X-Trace", Value: "1"}, {Key: "X-Trace", Value: "2"}, {Key: "X-Off", Value: "x", Disabled: true}},
		},
		Response: &Response{
			Code: 200, Status: "OK", ResponseTime: 42, ResponseSize: 61,
			Header: []Header{{Key: "Content-Type", Value: "application/json; charset=utf-8"}, {Key: "X-Rate-Limit", Value: "100"}},
			Body:   `{"id": 7, "nome": "Ana", "tags": ["a", "b"], "perfil": {"ativo": true}}`,
		},
		Cookies: []Cookie{{Name: "sessao", Value: "abc%20123", Domain: "api.exemplo.com", Path: "/"}},
		Scopes: Scopes{
			Globals:     []Variable{{Key: "host", Value: "global.exemplo.com"}, {Key: "soGlobal", Value: "g"}},
			Collection:  []Variable{{Key: "host", Value: "colecao.exemplo.com"}, {Key: "versao", Value: "v1"}},
			Environment: []Variable{{Key: "host", Value: "ambiente.exemplo.com"}, {Key: "token", Value: "t-123"}, {Key: "desligada", Value: "x", Disabled: true}},
			Data:        []Variable{{Key: "usuario", Value: "ana"}},
		},
		Timeout: 10 * time.Second,
	}
}

// preInput é a mesma execução, antes do envio.
func preInput(code string) Input {
	in := testInput(code)
	in.Event, in.Response = EventPrerequest, nil
	return in
}

// runScript executa o código como script de pós-resposta no motor de teste.
func runScript(code string) *Output {
	return testEngine.Run(context.Background(), testInput(code))
}

// runPreScript executa o código como script de pré-requisição.
func runPreScript(code string) *Output {
	return testEngine.Run(context.Background(), preInput(code))
}

// runScriptWith executa o código com um prazo curto e devolve a saída e a duração.
func runScriptWith(timeout time.Duration, code string) (*Output, time.Duration) {
	in := testInput(code)
	in.Timeout = timeout
	started := time.Now()
	out := testEngine.Run(context.Background(), in)
	return out, time.Since(started)
}

// requireTests confere que os testes do script deram exatamente o esperado.
// Cada item é "nome=ok", "nome=FALHA" ou "nome=pulado".
func requireTests(t *testing.T, out *Output, expected ...string) {
	t.Helper()
	if out.Err != nil {
		t.Fatalf("o script falhou: %v\n%s", out.Err, out.Err.Stack)
	}
	var got []string
	for _, r := range out.Tests {
		status := "ok"
		switch {
		case r.Skipped:
			status = "pulado"
		case !r.Passed:
			status = "FALHA"
		}
		got = append(got, r.Name+"="+status)
	}
	if strings.Join(got, "\n") != strings.Join(expected, "\n") {
		t.Errorf("testes:\n--- obtido ---\n%s\n--- esperado ---\n%s", strings.Join(got, "\n"), strings.Join(expected, "\n"))
		for _, r := range out.Tests {
			if r.Error != nil {
				t.Logf("  %s: %s: %s", r.Name, r.Error.Name, r.Error.Message)
			}
		}
	}
}

// requireAllPassed é a forma mais usada de teste de conformidade: o próprio script
// afirma o comportamento com pm.test, e o Go só confere que existem pelo menos
// `minCount` testes e que todos passaram. O mínimo existe para que um script que
// para no meio (ou um pm.test esquecido) não passe por omissão.
func requireAllPassed(t *testing.T, out *Output, minCount int) {
	t.Helper()
	if out.Err != nil {
		t.Fatalf("o script falhou: %v\n%s", out.Err, out.Err.Stack)
	}
	if len(out.Tests) < minCount {
		t.Errorf("o script registrou %d testes; esperava pelo menos %d", len(out.Tests), minCount)
	}
	for _, r := range out.Tests {
		if !r.Passed || r.Skipped {
			msg := ""
			if r.Error != nil {
				msg = r.Error.Name + ": " + r.Error.Message
			}
			t.Errorf("teste %q não passou: %s", r.Name, msg)
		}
	}
}

// consoleLines junta as mensagens de console na ordem em que aconteceram.
func consoleLines(out *Output) string {
	var b []string
	for _, c := range out.Console {
		b = append(b, c.Message)
	}
	return strings.Join(b, ",")
}
