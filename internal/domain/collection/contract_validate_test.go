package collection

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
)

func TestValidateResponseContract(t *testing.T) {
	t.Parallel()
	contract := &ResponseContract{
		Operation: "GET /users/{}",
		Responses: map[string]ExpectedResponse{
			"200": {
				RequiredHeaders: []string{"X-Request-Id"},
				ContentTypes: map[string]json.RawMessage{
					"application/json": json.RawMessage(`{
						"type": "object",
						"required": ["id", "email"],
						"additionalProperties": false,
						"properties": {
							"id": {"type": "integer", "minimum": 1},
							"email": {"type": "string", "format": "email"},
							"tags": {"type": "array", "uniqueItems": true, "items": {"type": "string"}}
						}
					}`),
				},
			},
			"4XX": {
				ContentTypes: map[string]json.RawMessage{
					"application/json": json.RawMessage(`{"type":"object","required":["error"]}`),
				},
			},
		},
	}

	cases := []struct {
		name     string
		status   int
		headers  map[string][]string
		ct       string
		body     string
		wantFail bool
		contains string
	}{
		{
			name:    "resposta valida",
			status:  200,
			headers: map[string][]string{"x-request-id": {"abc"}},
			ct:      "application/json; charset=utf-8",
			body:    `{"id": 10, "email": "ana@exemplo.com", "tags": ["a", "b"]}`,
		},
		{
			name:     "status nao declarado",
			status:   500,
			ct:       "application/json",
			body:     `{}`,
			wantFail: true,
			contains: "500",
		},
		{
			name:     "header obrigatorio ausente",
			status:   200,
			ct:       "application/json",
			body:     `{"id": 1, "email": "a@b.com"}`,
			wantFail: true,
			contains: "X-Request-Id",
		},
		{
			name:     "content type inesperado",
			status:   200,
			headers:  map[string][]string{"X-Request-Id": {"1"}},
			ct:       "text/html",
			body:     `<h1>oi</h1>`,
			wantFail: true,
			contains: "text/html",
		},
		{
			name:     "violacao de schema",
			status:   200,
			headers:  map[string][]string{"X-Request-Id": {"1"}},
			ct:       "application/json",
			body:     `{"id": 0, "email": "invalido", "extra": true, "tags": ["a", "a"]}`,
			wantFail: true,
			contains: "minimum",
		},
		{
			name:   "faixa 4XX valida",
			status: 404,
			ct:     "application/json",
			body:   `{"error":"not found"}`,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			res := ValidateResponseContract(contract, c.status, c.headers, c.ct, c.body, false, false, i18n.PtBR)
			if len(res) == 0 {
				t.Fatal("esperava resultados de contrato")
			}
			anyFailed := false
			var errs []string
			for _, r := range res {
				if r.Phase != script.PhaseContract {
					t.Errorf("phase = %q, queria %q", r.Phase, script.PhaseContract)
				}
				if !r.Passed && !r.Skipped {
					anyFailed = true
					errs = append(errs, r.Error)
				}
			}
			if anyFailed != c.wantFail {
				t.Fatalf("falha=%v (erros=%v), wantFail=%v", anyFailed, errs, c.wantFail)
			}
			if c.contains != "" && !strings.Contains(strings.Join(errs, " "), c.contains) {
				t.Errorf("erros %v não contêm %q", errs, c.contains)
			}
		})
	}
}
