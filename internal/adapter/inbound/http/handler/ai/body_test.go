package ai

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	svcai "github.com/lasfh/resqui/internal/application/ai"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

func TestGenerateBodyHandler(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		body     string
		fromMCP  bool
		errs     map[string]error
		after    error
		status   int
		contains string
		calls    int
	}{
		{
			name:     "sucesso",
			body:     `{"mediaType":"application/json","prompt":"dados BR"}`,
			status:   http.StatusOK,
			contains: `"mediaType":"application/json"`,
			calls:    2,
		},
		{
			name:     "MCP recusado antes de ler o corpo",
			body:     `{malformado`,
			fromMCP:  true,
			errs:     map[string]error{"CheckClient": apperr.Fail(apperr.Forbidden, i18n.New("o cliente MCP não pode usar a integração com a IA"))},
			status:   http.StatusForbidden,
			contains: `MCP`,
			calls:    1,
		},
		{
			name:     "corpo inválido",
			body:     `{"campoDesconhecido":true}`,
			status:   http.StatusBadRequest,
			contains: `unknown field`,
			calls:    1,
		},
		{
			name:     "erro da IA preserva kind",
			body:     `{}`,
			after:    &svcai.Error{Err: apperr.Fail(apperr.Conflict, i18n.New("sem chave")), Kind: ai.AIErrorNoCredential},
			status:   http.StatusConflict,
			contains: `"kind":"no-credential"`,
			calls:    2,
		},
		{
			name:   "desistência não escreve erro",
			body:   `{}`,
			after:  &svcai.AbortedError{Err: context.Canceled},
			status: http.StatusOK,
			calls:  2,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := &recorder{errs: tc.errs}
			var log bytes.Buffer
			h := buildHandler(rec, false, &log)
			h.gen = &fakeGeneration{recorder: rec, after: tc.after}

			r := httptest.NewRequest(http.MethodPost, "/api/requests/r1/body/generate", strings.NewReader(tc.body))
			r.SetPathValue("id", "r1")
			if tc.fromMCP {
				r.Header.Set(handler.ClientHeader, handler.ClientMCP)
			}
			rr := httptest.NewRecorder()
			h.GenerateBody(rr, r)

			if rr.Code != tc.status {
				t.Fatalf("status = %d, queria %d; corpo = %s", rr.Code, tc.status, rr.Body.String())
			}
			if tc.contains != "" && !strings.Contains(rr.Body.String(), tc.contains) {
				t.Fatalf("corpo = %q, queria conter %q", rr.Body.String(), tc.contains)
			}
			if len(rec.calls) != tc.calls {
				t.Fatalf("chamadas = %v, queria %d", rec.calls, tc.calls)
			}
		})
	}
}
