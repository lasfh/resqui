package ai

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

func requestWithJSONSpec() *collection.Request {
	return &collection.Request{
		ID:           "r-spec",
		CollectionID: "c1",
		Name:         "Criar cliente",
		Method:       "POST",
		URL:          "{{baseUrl}}/clientes",
		Description:  "Token interno de exemplo: segredo-super-123",
		Contract: &collection.ResponseContract{
			Operation: "POST /clientes",
			RequestBody: &collection.RequestBodyContract{
				Description: "Payload de cadastro",
				Required:    true,
				ContentTypes: map[string]collection.RequestMediaTypeContract{
					"application/json": {
						Schema:  json.RawMessage(`{"type":"object","required":["nome","email"],"properties":{"nome":{"type":"string"},"email":{"type":"string","format":"email"},"idade":{"type":"integer","minimum":18}}}`),
						Example: json.RawMessage(`{"nome":"Ana","email":"ana@exemplo.com"}`),
					},
					"multipart/form-data": {
						Schema: json.RawMessage(`{"type":"object","properties":{"nome":{"type":"string","description":"Nome completo"},"foto":{"type":"string","format":"binary","description":"Foto do perfil"}}}`),
					},
				},
			},
		},
	}
}

func newBodyService(t *testing.T, repo *fakeRepo, cli aiClient, slots *Slots) *Service {
	t.Helper()
	if slots == nil {
		slots = NewSlots()
	}
	return NewService(repo, cli, nil, nil, slots, "token-api-999", slog.New(slog.DiscardHandler))
}

func TestGenerateBodyJSON(t *testing.T) {
	t.Parallel()

	reg := &callLog{}
	repo := &fakeRepo{
		callLog:    reg,
		active:     ai.AIProviderAnthropic,
		collection: &collection.Collection{ID: "c1", Name: "Clientes API"},
		requests:   []*collection.Request{requestWithJSONSpec()},
	}
	cli := &fakeClient{
		callLog: reg,
		secrets: []string{"segredo-super-123"},
		generate: func(context.Context, ai.AIProviderSettings, llm.GenerateRequest, func(llm.Progress)) (llm.GenerateResult, error) {
			return llm.GenerateResult{
				Text:  "{\"body\":\"```json\\n{\\\"nome\\\":\\\"Maria\\\",\\\"email\\\":\\\"maria@exemplo.com\\\",\\\"idade\\\":12}\\n```\",\"notes\":\"Gerado com dados válidos.\"}",
				Model: "claude-test",
				Usage: ai.MockGenerationUsage{InputTokens: 100, OutputTokens: 40},
			}, nil
		},
	}
	svc := newBodyService(t, repo, cli, nil)

	res, err := svc.GenerateBody(i18n.WithLocale(t.Context(), i18n.PtBR), "r-spec", ai.BodyGenerationRequest{
		Prompt:   "use um nome brasileiro",
		Provider: ai.AIProviderAnthropic,
	}, false)
	if err != nil {
		t.Fatalf("GenerateBody erro = %v", err)
	}
	if res.MediaType != "application/json" || res.Body.Mode != collection.BodyRaw || res.Body.RawType != "json" {
		t.Fatalf("resultado inesperado: %+v", res)
	}
	if !strings.Contains(res.Body.Raw, "\n  \"nome\": \"Maria\"") {
		t.Fatalf("JSON deveria vir formatado: %q", res.Body.Raw)
	}
	if res.Notes != "Gerado com dados válidos." || res.Model != "claude-test" {
		t.Fatalf("metadados inesperados: %+v", res)
	}
	// idade=12 viola minimum: 18 -> deve vir como warning não bloqueante.
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "idade") {
		t.Fatalf("esperava warning de schema para idade, veio %+v", res.Warnings)
	}
	// Segredos não podem vazar no contexto enviado ao LLM.
	if len(cli.requests) != 1 || strings.Contains(cli.requests[0].Context, "segredo-super-123") {
		t.Fatalf("segredo vazou no contexto ou pedido ausente: %+v", cli.requests)
	}
}

func TestGenerateBodyMultipartAndFileFields(t *testing.T) {
	t.Parallel()

	reg := &callLog{}
	repo := &fakeRepo{
		callLog:    reg,
		active:     ai.AIProviderOllama,
		settings:   map[string]ai.AIProviderSettings{ai.AIProviderOllama: {Provider: ai.AIProviderOllama, Model: "llama3"}},
		collection: &collection.Collection{ID: "c1", Name: "Clientes API"},
		requests:   []*collection.Request{requestWithJSONSpec()},
	}
	cli := &fakeClient{
		callLog: reg,
		generate: func(context.Context, ai.AIProviderSettings, llm.GenerateRequest, func(llm.Progress)) (llm.GenerateResult, error) {
			return llm.GenerateResult{
				Text:  `{"fields":[{"key":"nome","value":"João"},{"key":"foto","value":"deve-sumir"}],"notes":"Formulário pronto."}`,
				Model: "llama3",
			}, nil
		},
	}
	svc := newBodyService(t, repo, cli, nil)

	res, err := svc.GenerateBody(i18n.WithLocale(t.Context(), i18n.PtBR), "r-spec", ai.BodyGenerationRequest{
		MediaType: "multipart/form-data",
	}, false)
	if err != nil {
		t.Fatalf("GenerateBody erro = %v", err)
	}
	if res.Body.Mode != collection.BodyMultipart || len(res.Body.Fields) != 2 {
		t.Fatalf("corpo multipart inesperado: %+v", res.Body)
	}
	if res.Body.Fields[0].Description != "Nome completo" || res.Body.Fields[0].Value != "João" {
		t.Fatalf("campo texto inesperado: %+v", res.Body.Fields[0])
	}
	if res.Body.Fields[1].Type != collection.FieldFile || res.Body.Fields[1].Value != "" {
		t.Fatalf("campo de arquivo deveria ter type=file e value vazio: %+v", res.Body.Fields[1])
	}
	if !strings.Contains(strings.Join(res.Warnings, " "), "modelo local") {
		t.Fatalf("esperava aviso de modelo local, veio %+v", res.Warnings)
	}
}

func TestGenerateBodyErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		setup    func() (*Service, string, ai.BodyGenerationRequest, bool, context.Context)
		wantKind apperr.Kind
		wantAI   string
		aborted  bool
	}{
		{
			name: "MCP recusado",
			setup: func() (*Service, string, ai.BodyGenerationRequest, bool, context.Context) {
				r := &fakeRepo{callLog: &callLog{}, requests: []*collection.Request{requestWithJSONSpec()}}
				return newBodyService(t, r, nil, nil), "r-spec", ai.BodyGenerationRequest{}, true, t.Context()
			},
			wantKind: apperr.Forbidden,
		},
		{
			name: "requisição inexistente",
			setup: func() (*Service, string, ai.BodyGenerationRequest, bool, context.Context) {
				r := &fakeRepo{callLog: &callLog{}}
				return newBodyService(t, r, nil, nil), "nao-existe", ai.BodyGenerationRequest{}, false, t.Context()
			},
			wantKind: apperr.NotFound,
		},
		{
			name: "requisição sem spec de corpo",
			setup: func() (*Service, string, ai.BodyGenerationRequest, bool, context.Context) {
				r := &fakeRepo{callLog: &callLog{}, requests: []*collection.Request{{ID: "r1", CollectionID: "c1"}}}
				return newBodyService(t, r, nil, nil), "r1", ai.BodyGenerationRequest{}, false, t.Context()
			},
			wantKind: apperr.InvalidInput,
		},
		{
			name: "media type não declarado",
			setup: func() (*Service, string, ai.BodyGenerationRequest, bool, context.Context) {
				r := &fakeRepo{callLog: &callLog{}, requests: []*collection.Request{requestWithJSONSpec()}}
				return newBodyService(t, r, nil, nil), "r-spec", ai.BodyGenerationRequest{MediaType: "text/csv"}, false, t.Context()
			},
			wantKind: apperr.InvalidInput,
		},
		{
			name: "servidor sem cliente de IA",
			setup: func() (*Service, string, ai.BodyGenerationRequest, bool, context.Context) {
				r := &fakeRepo{callLog: &callLog{}, requests: []*collection.Request{requestWithJSONSpec()}}
				return newBodyService(t, r, nil, nil), "r-spec", ai.BodyGenerationRequest{}, false, t.Context()
			},
			wantKind: apperr.ExternalFailure,
			wantAI:   ai.AIErrorUpstream,
		},
		{
			name: "provedor mudou desde a abertura da tela",
			setup: func() (*Service, string, ai.BodyGenerationRequest, bool, context.Context) {
				reg := &callLog{}
				r := &fakeRepo{callLog: reg, active: ai.AIProviderOpenAI, requests: []*collection.Request{requestWithJSONSpec()}}
				return newBodyService(t, r, &fakeClient{callLog: reg}, nil), "r-spec", ai.BodyGenerationRequest{Provider: ai.AIProviderAnthropic}, false, t.Context()
			},
			wantKind: apperr.Conflict,
			wantAI:   ai.AIErrorChanged,
		},
		{
			name: "vagas cheias",
			setup: func() (*Service, string, ai.BodyGenerationRequest, bool, context.Context) {
				reg := &callLog{}
				v := NewSlots()
				for range MaxConcurrentGenerations {
					v.Acquire()
				}
				r := &fakeRepo{callLog: reg, active: ai.AIProviderAnthropic, requests: []*collection.Request{requestWithJSONSpec()}}
				return newBodyService(t, r, &fakeClient{callLog: reg}, v), "r-spec", ai.BodyGenerationRequest{}, false, t.Context()
			},
			wantKind: apperr.TooManyRequests,
			wantAI:   ai.AIErrorBusy,
		},
		{
			name: "IA devolve JSON inválido",
			setup: func() (*Service, string, ai.BodyGenerationRequest, bool, context.Context) {
				reg := &callLog{}
				r := &fakeRepo{callLog: reg, active: ai.AIProviderAnthropic, requests: []*collection.Request{requestWithJSONSpec()}}
				cli := &fakeClient{
					callLog: reg,
					generate: func(context.Context, ai.AIProviderSettings, llm.GenerateRequest, func(llm.Progress)) (llm.GenerateResult, error) {
						return llm.GenerateResult{Text: `{"body":"{quebrado","notes":""}`}, nil
					},
				}
				return newBodyService(t, r, cli, nil), "r-spec", ai.BodyGenerationRequest{}, false, t.Context()
			},
			wantKind: apperr.ExternalFailure,
			wantAI:   ai.AIErrorUpstream,
		},
		{
			name: "cancelamento devolve AbortedError",
			setup: func() (*Service, string, ai.BodyGenerationRequest, bool, context.Context) {
				reg := &callLog{}
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				r := &fakeRepo{callLog: reg, active: ai.AIProviderAnthropic, requests: []*collection.Request{requestWithJSONSpec()}}
				cli := &fakeClient{
					callLog: reg,
					generate: func(context.Context, ai.AIProviderSettings, llm.GenerateRequest, func(llm.Progress)) (llm.GenerateResult, error) {
						return llm.GenerateResult{}, errors.New("canceled")
					},
				}
				return newBodyService(t, r, cli, nil), "r-spec", ai.BodyGenerationRequest{}, false, ctx
			},
			aborted: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			svc, id, req, mcp, ctx := tc.setup()
			_, err := svc.GenerateBody(ctx, id, req, mcp)
			if err == nil {
				t.Fatal("esperava erro, veio nil")
			}
			if tc.aborted {
				if _, ok := errors.AsType[*AbortedError](err); !ok {
					t.Fatalf("esperava AbortedError, veio %T: %v", err, err)
				}
				return
			}
			if got := apperr.KindOf(err); got != tc.wantKind {
				t.Fatalf("KindOf(err) = %v, queria %v (%v)", got, tc.wantKind, err)
			}
			if tc.wantAI != "" {
				var aiErr *Error
				if !errors.As(err, &aiErr) || aiErr.Kind != tc.wantAI {
					t.Fatalf("esperava Error{%q}, veio %v", tc.wantAI, err)
				}
			}
		})
	}
}
