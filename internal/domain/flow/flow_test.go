package flow

import (
	"context"
	"errors"
	"github.com/lasfh/resqui/internal/domain/execution"
	"strings"
	"testing"
)

func jsonResponse(status int, body string) *execution.Response {
	return &execution.Response{Status: status, Body: body, ContentType: "application/json"}
}

func TestExecuteChainsCaptures(t *testing.T) {
	f := &Flow{
		Name: "Login e consulta",
		Steps: []FlowStep{
			{
				ID: "p1", RequestID: "login",
				Captures: []FlowCapture{{Var: "token", From: CaptureBody, Path: "dados.token"}},
			},
			{ID: "p2", RequestID: "perfil"},
		},
	}

	var seen []map[string]string
	report := Execute(context.Background(), f, nil,
		func(_ context.Context, step FlowStep, vars map[string]string) (Result, error) {
			seen = append(seen, vars)
			if step.RequestID == "login" {
				return Result{Name: "Login", Response: jsonResponse(200, `{"dados":{"token":"abc"}}`)}, nil
			}
			return Result{Name: "Perfil", Response: jsonResponse(200, `{"ok":true}`)}, nil
		})

	if report.Error != "" {
		t.Fatalf("fluxo parou: %s", report.Error)
	}
	if len(report.Steps) != 2 {
		t.Fatalf("passos = %d, quer 2", len(report.Steps))
	}
	if got := report.Variables["token"]; got != "abc" {
		t.Errorf("token capturado = %q, quer abc", got)
	}
	if len(seen) != 2 || seen[0]["token"] != "" {
		t.Errorf("o primeiro passo não deveria ver o token: %v", seen)
	}
	if seen[1]["token"] != "abc" {
		t.Errorf("o segundo passo não recebeu o token: %v", seen)
	}
	// O nome do passo sem apelido é o da requisição executada.
	if report.Steps[0].Name != "Login" {
		t.Errorf("nome do passo = %q", report.Steps[0].Name)
	}
	if len(report.Steps[0].Captured) != 1 || report.Steps[0].Captured[0].Value != "abc" {
		t.Errorf("captura do passo = %+v", report.Steps[0].Captured)
	}
}

func TestExecuteStopsOnFailingStep(t *testing.T) {
	f := &Flow{
		Steps: []FlowStep{
			{ID: "p1", RequestID: "a", Name: "Primeiro"},
			{ID: "p2", RequestID: "b", Name: "Segundo"},
			{ID: "p3", RequestID: "c", Name: "Terceiro"},
		},
	}

	executed := 0
	report := Execute(context.Background(), f, nil,
		func(_ context.Context, step FlowStep, _ map[string]string) (Result, error) {
			executed++
			if step.RequestID == "b" {
				return Result{Response: &execution.Response{Error: "conexão recusada"}}, nil
			}
			return Result{Response: jsonResponse(200, `{}`)}, nil
		})

	if executed != 2 {
		t.Fatalf("passos executados = %d, quer 2: o terceiro não deveria rodar", executed)
	}
	if !strings.Contains(report.Error, "Segundo") {
		t.Errorf("erro do fluxo = %q, quer citar o passo que falhou", report.Error)
	}
	if !report.Steps[2].Skipped {
		t.Error("o passo depois da falha deveria aparecer como pulado")
	}
}

func TestExecuteContinuesWithContinueOnError(t *testing.T) {
	f := &Flow{
		Steps: []FlowStep{
			{ID: "p1", RequestID: "limpar", ContinueOnError: true},
			{ID: "p2", RequestID: "criar"},
		},
	}

	executed := 0
	report := Execute(context.Background(), f, nil,
		func(_ context.Context, step FlowStep, _ map[string]string) (Result, error) {
			executed++
			if step.RequestID == "limpar" {
				return Result{}, errors.New("não deu")
			}
			return Result{Response: jsonResponse(201, `{}`)}, nil
		})

	if executed != 2 {
		t.Fatalf("passos executados = %d, quer 2", executed)
	}
	// O fluxo chegou ao fim: o erro fica no passo, e não no fluxo.
	if report.Error != "" {
		t.Errorf("erro do fluxo = %q, quer vazio", report.Error)
	}
	if report.Steps[0].Error == "" {
		t.Error("o passo que falhou deveria registrar o erro")
	}
}

func TestExecuteSkipsDisabledStep(t *testing.T) {
	f := &Flow{Steps: []FlowStep{
		{ID: "p1", RequestID: "a", Disabled: true},
		{ID: "p2", RequestID: "b"},
	}}

	executed := []string{}
	report := Execute(context.Background(), f, nil,
		func(_ context.Context, step FlowStep, _ map[string]string) (Result, error) {
			executed = append(executed, step.RequestID)
			return Result{Response: jsonResponse(200, `{}`)}, nil
		})

	if len(executed) != 1 || executed[0] != "b" {
		t.Fatalf("executados = %v, quer só o b", executed)
	}
	if !report.Steps[0].Skipped || report.Steps[1].Skipped {
		t.Errorf("passos = %+v", report.Steps)
	}
}

func TestMissingCaptureFailsStep(t *testing.T) {
	f := &Flow{Steps: []FlowStep{{
		ID: "p1", RequestID: "login", Name: "Login",
		Captures: []FlowCapture{{Var: "token", Path: "dados.token"}},
	}}}

	report := Execute(context.Background(), f, nil,
		func(context.Context, FlowStep, map[string]string) (Result, error) {
			return Result{Response: jsonResponse(401, `{"erro":"credenciais inválidas"}`)}, nil
		})

	if report.Steps[0].Error == "" {
		t.Fatal("a captura sem valor deveria falhar o passo")
	}
	if _, found := report.Variables["token"]; found {
		t.Error("nenhuma variável deveria ter sido guardada")
	}
}

func TestExecuteSeedsInitialVariables(t *testing.T) {
	f := &Flow{Steps: []FlowStep{{ID: "p1", RequestID: "a"}}}

	var received map[string]string
	report := Execute(context.Background(), f, map[string]string{"id": "42"},
		func(_ context.Context, _ FlowStep, vars map[string]string) (Result, error) {
			received = vars
			return Result{Response: jsonResponse(200, `{}`)}, nil
		})

	if received["id"] != "42" {
		t.Errorf("variáveis do passo = %v", received)
	}
	if report.Variables["id"] != "42" {
		t.Errorf("variáveis do relato = %v", report.Variables)
	}
}

func TestExecuteCanceledByContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	f := &Flow{Steps: []FlowStep{{ID: "p1", RequestID: "a", DelayMS: 30_000}}}
	report := Execute(ctx, f, nil,
		func(context.Context, FlowStep, map[string]string) (Result, error) {
			t.Error("o passo não deveria rodar com o fluxo cancelado")
			return Result{}, nil
		})

	if report.Error == "" {
		t.Error("o fluxo cancelado deveria dizer que foi interrompido")
	}
}

func TestExecuteReportsStepSkippedByScript(t *testing.T) {
	cases := []struct {
		name     string
		captures []FlowCapture
		wantErr  bool
		wantRun  int
	}{
		{"sem capturas segue", nil, false, 2},
		{"com capturas para", []FlowCapture{{Var: "id", From: CaptureBody, Path: "id"}}, true, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &Flow{Steps: []FlowStep{
				{ID: "p1", RequestID: "pula", Captures: c.captures},
				{ID: "p2", RequestID: "segue"},
			}}
			executed := 0
			report := Execute(context.Background(), f, nil,
				func(_ context.Context, step FlowStep, _ map[string]string) (Result, error) {
					executed++
					if step.RequestID == "pula" {
						return Result{Name: "Pula", Response: &execution.Response{}, Skipped: true}, nil
					}
					return Result{Response: jsonResponse(200, `{}`)}, nil
				})
			if executed != c.wantRun {
				t.Errorf("passos executados = %d, quer %d", executed, c.wantRun)
			}
			s := report.Steps[0]
			if !s.Skipped || s.Response == nil {
				t.Errorf("o passo deveria vir pulado e com a resposta do script: %+v", s)
			}
			if (s.Error != "") != c.wantErr || (c.wantErr && !strings.Contains(s.Error, "skipRequest")) {
				t.Errorf("erro do passo = %q", s.Error)
			}
			if strings.Contains(s.Error, "não encontr") {
				t.Errorf("o erro não deveria falar de captura não encontrada: %q", s.Error)
			}
			if (report.Error != "") != c.wantErr {
				t.Errorf("erro do fluxo = %q", report.Error)
			}
		})
	}
}
