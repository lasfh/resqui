package ai

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	svcai "github.com/lasfh/resqui/internal/application/ai"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

const (
	settingsJSON = `{"provider":"anthropic","credential":{"source":"saved","hint":"…0001"},"model":"claude-opus-5-5","effort":"medium",` +
		`"testEndpoint":false,"baseURL":"","endpoint":"api.anthropic.com","destination":"internet","effortSupported":true,"local":false,` + providersJSON + `}`
	withTokenRemovedJSON = `{"provider":"anthropic","credential":{"source":"saved","hint":"…0001"},"model":"claude-opus-5-5","effort":"medium",` +
		`"testEndpoint":false,"baseURL":"","endpoint":"api.anthropic.com","destination":"internet","effortSupported":true,"local":false,"tokenRemoved":true,` + providersJSON + `}`
	providersJSON = `"providers":[{"id":"anthropic","model":"claude-opus-5-5","effort":"medium","baseURL":"","endpoint":"api.anthropic.com",` +
		`"destination":"internet","effortSupported":true,"local":false,"testEndpoint":false,"keyAllowed":true,"keyRequired":true,` +
		`"credential":{"source":"saved","hint":"…0001"}},{"id":"ollama","model":"","effort":"","baseURL":"http://127.0.0.1:11434",` +
		`"endpoint":"http://127.0.0.1:11434","destination":"this-machine","effortSupported":false,"local":true,"testEndpoint":true,` +
		`"keyAllowed":false,"keyRequired":false,"credential":{"source":"none","profile":"p","detail":"d","variable":"V"}}]`
	emptySettingsJSON = `{"provider":"","credential":{"source":""},"model":"","effort":"","testEndpoint":false,"baseURL":"","endpoint":"",` +
		`"destination":"","effortSupported":false,"local":false,"providers":null}`
	modelsJSON = `{"provider":"ollama","models":[{"id":"qwen3:0.6b","name":"Qwen","contextLength":8192,"loaded":true,"detail":"d","unavailable":"u"},` +
		`{"id":"x","name":"X"}],"live":true,"detail":"motivo"}`
	emptyModelsJSON = `{"provider":"","models":null,"live":false}`
)

type fakeService struct {
	*recorder
	empty bool
}

func sampleSettings() ai.AIStatus {
	saved := ai.AICredential{Source: ai.AICredentialSaved, Hint: "…0001"}
	return ai.AIStatus{
		Provider: "anthropic", Credential: saved, Model: "claude-opus-5-5", Effort: "medium",
		Endpoint: "api.anthropic.com", Destination: "internet", EffortSupported: true,
		Providers: []ai.AIProviderStatus{
			{ID: "anthropic", Model: "claude-opus-5-5", Effort: "medium", Endpoint: "api.anthropic.com", Destination: "internet",
				EffortSupported: true, KeyAllowed: true, KeyRequired: true, Credential: saved},
			{ID: "ollama", BaseURL: "http://127.0.0.1:11434", Endpoint: "http://127.0.0.1:11434", Destination: "this-machine",
				Local: true, TestEndpoint: true, Credential: ai.AICredential{Source: "none", Profile: "p", Detail: "d", Variable: "V"}},
		},
	}
}

func (s *fakeService) status() ai.AIStatus {
	if s.empty {
		return ai.AIStatus{}
	}
	return sampleSettings()
}

func (s *fakeService) CheckClient(ctx context.Context, fromMCP bool) error {
	return s.record(ctx, "CheckClient fromMCP=%t", fromMCP)
}

func (s *fakeService) Get(ctx context.Context, fromMCP bool) (ai.AIStatus, error) {
	if err := s.record(ctx, "Get fromMCP=%t", fromMCP); err != nil {
		return ai.AIStatus{}, err
	}
	return s.status(), nil
}

func presentStr(field *string) string {
	if field == nil {
		return "<absent>"
	}
	return `"` + *field + `"`
}

func (s *fakeService) Update(ctx context.Context, body ai.AISettingsUpdate, fromMCP bool) (ai.AIStatus, error) {
	if err := s.record(ctx, "Update provider=%s model=%s effort=%s baseURL=%s fromMCP=%t",
		presentStr(body.Provider), presentStr(body.Model), presentStr(body.Effort), presentStr(body.BaseURL), fromMCP); err != nil {
		return ai.AIStatus{}, err
	}
	st := s.status()
	st.TokenRemoved = body.BaseURL != nil
	return st, nil
}

func (s *fakeService) SaveKey(ctx context.Context, body ai.AIKeyUpdate, fromMCP bool) (ai.AIStatus, error) {
	if err := s.record(ctx, "SaveKey provider=%q apiKey=%q fromMCP=%t", body.Provider, body.APIKey, fromMCP); err != nil {
		return ai.AIStatus{}, err
	}
	return s.status(), nil
}

func (s *fakeService) DeleteKey(ctx context.Context, provider string, fromMCP bool) (ai.AIStatus, error) {
	if err := s.record(ctx, "DeleteKey %q fromMCP=%t", provider, fromMCP); err != nil {
		return ai.AIStatus{}, err
	}
	return s.status(), nil
}

func (s *fakeService) ListModels(ctx context.Context, provider string, live, fromMCP bool) (ai.AIModelList, error) {
	if err := s.record(ctx, "ListModels %q live=%t fromMCP=%t", provider, live, fromMCP); err != nil || s.empty {
		return ai.AIModelList{}, err
	}
	return ai.AIModelList{Provider: "ollama", Live: true, Detail: "motivo", Models: []ai.AIModel{
		{ID: "qwen3:0.6b", Name: "Qwen", ContextLength: 8192, Loaded: true, Detail: "d", Unavailable: "u"},
		{ID: "x", Name: "X"},
	}}, nil
}

func (s *fakeService) Test(ctx context.Context, provider string, fromMCP bool) (ai.AITestResult, error) {
	if err := s.record(ctx, "Test %q fromMCP=%t", provider, fromMCP); err != nil || s.empty {
		return ai.AITestResult{}, err
	}
	return ai.AITestResult{OK: true}, nil
}

func TestRoutes(t *testing.T) {
	const (
		checked  = "CheckClient fromMCP=false"
		noFields = "Update provider=<absent> model=<absent> effort=<absent> baseURL=<absent> fromMCP=false"
	)
	runCases(t, []testCase{
		{
			name: "ler a configuração", handle: (*Handler).Get, method: http.MethodGet,
			status: http.StatusOK, wantBody: settingsJSON, wantCalls: []string{"Get fromMCP=false"},
		},
		{
			name: "ler a configuração vazia", handle: (*Handler).Get, method: http.MethodGet, empty: true,
			status: http.StatusOK, wantBody: emptySettingsJSON, wantCalls: []string{"Get fromMCP=false"},
		},
		{
			name: "mudar só o modelo", handle: (*Handler).Update, method: http.MethodPut, body: `{"model":"claude-sonnet-5-5"}`,
			status: http.StatusOK, wantBody: settingsJSON,
			wantCalls: []string{checked, `Update provider=<absent> model="claude-sonnet-5-5" effort=<absent> baseURL=<absent> fromMCP=false`},
		},
		{
			name: "mudar tudo, com o endereço", handle: (*Handler).Update, method: http.MethodPut,
			body:   `{"provider":"lmstudio","model":"m","effort":"","baseURL":"http://127.0.0.1:1299"}`,
			status: http.StatusOK, wantBody: withTokenRemovedJSON,
			wantCalls: []string{checked, `Update provider="lmstudio" model="m" effort="" baseURL="http://127.0.0.1:1299" fromMCP=false`},
		},
		{
			name: "mudar nada", handle: (*Handler).Update, method: http.MethodPut, body: `{}`,
			status: http.StatusOK, wantBody: settingsJSON, wantCalls: []string{checked, noFields},
		},
		{
			name: "gravar a chave de um provedor", handle: (*Handler).SaveKey, method: http.MethodPut, body: `{"apiKey":"sk-1","provider":"openai"}`,
			status: http.StatusOK, wantBody: settingsJSON,
			wantCalls: []string{checked, `SaveKey provider="openai" apiKey="sk-1" fromMCP=false`},
		},
		{
			name: "gravar a chave sem dizer o provedor", handle: (*Handler).SaveKey, method: http.MethodPut, body: `{"apiKey":"sk-1"}`, empty: true,
			status: http.StatusOK, wantBody: emptySettingsJSON,
			wantCalls: []string{checked, `SaveKey provider="" apiKey="sk-1" fromMCP=false`},
		},
		{
			name: "apagar a chave", handle: (*Handler).DeleteKey, method: http.MethodDelete,
			status: http.StatusOK, wantBody: settingsJSON, wantCalls: []string{`DeleteKey "" fromMCP=false`},
		},
		{
			name: "apagar a chave de um provedor, com corpo", handle: (*Handler).DeleteKey, method: http.MethodDelete, query: "?provider=openai", body: malformedJSON,
			status: http.StatusOK, wantBody: settingsJSON, wantCalls: []string{`DeleteKey "openai" fromMCP=false`},
		},
		{
			name: "listar os modelos do ativo", handle: (*Handler).ListModels, method: http.MethodGet,
			status: http.StatusOK, wantBody: modelsJSON, wantCalls: []string{`ListModels "" live=false fromMCP=false`},
		},
		{
			name: "listar ao vivo os modelos de um provedor", handle: (*Handler).ListModels, method: http.MethodGet, query: "?provider=ollama&live=1",
			status: http.StatusOK, wantBody: modelsJSON, wantCalls: []string{`ListModels "ollama" live=true fromMCP=false`},
		},
		{
			name: "live que não é 1", handle: (*Handler).ListModels, method: http.MethodGet, query: "?live=true", empty: true,
			status: http.StatusOK, wantBody: emptyModelsJSON, wantCalls: []string{`ListModels "" live=false fromMCP=false`},
		},
		{
			name: "testar o ativo", handle: (*Handler).Test, method: http.MethodPost,
			status: http.StatusOK, wantBody: `{"ok":true}`, wantCalls: []string{`Test "" fromMCP=false`},
		},
		{
			name: "testar um provedor, com corpo", handle: (*Handler).Test, method: http.MethodPost, query: "?provider=lmstudio", body: malformedJSON, empty: true,
			status: http.StatusOK, wantBody: `{"ok":false}`, wantCalls: []string{`Test "lmstudio" fromMCP=false`},
		},

		{
			name: "ler a configuração pelo MCP", handle: (*Handler).Get, method: http.MethodGet, fromMCP: true,
			errs:   map[string]error{"Get": mcpForbidden()},
			status: http.StatusForbidden, wantBody: mcpErrJSON, wantCalls: []string{"Get fromMCP=true"},
		},
		{
			name: "mudar a configuração pelo MCP, com corpo malformado", handle: (*Handler).Update, method: http.MethodPut, body: malformedJSON, fromMCP: true,
			errs:   map[string]error{"CheckClient": mcpForbidden()},
			status: http.StatusForbidden, wantBody: mcpErrJSON, wantCalls: []string{"CheckClient fromMCP=true"},
		},
		{
			name: "gravar a chave pelo MCP, com corpo grande demais", handle: (*Handler).SaveKey, method: http.MethodPut, body: oversizedBody, fromMCP: true,
			errs:   map[string]error{"CheckClient": mcpForbidden()},
			status: http.StatusForbidden, wantBody: mcpErrJSON, wantCalls: []string{"CheckClient fromMCP=true"},
		},
		{
			name: "o header do MCP chega à operação", handle: (*Handler).Update, method: http.MethodPut, body: `{}`, fromMCP: true,
			status: http.StatusOK, wantBody: settingsJSON,
			wantCalls: []string{"CheckClient fromMCP=true", "Update provider=<absent> model=<absent> effort=<absent> baseURL=<absent> fromMCP=true"},
		},
		{
			name: "gravar a chave: o header do MCP chega à operação", handle: (*Handler).SaveKey, method: http.MethodPut, body: `{"apiKey":"k"}`, fromMCP: true,
			status: http.StatusOK, wantBody: settingsJSON,
			wantCalls: []string{"CheckClient fromMCP=true", `SaveKey provider="" apiKey="k" fromMCP=true`},
		},
		{
			name: "apagar a chave pelo MCP", handle: (*Handler).DeleteKey, method: http.MethodDelete, fromMCP: true,
			errs:   map[string]error{"DeleteKey": mcpForbidden()},
			status: http.StatusForbidden, wantBody: mcpErrJSON, wantCalls: []string{`DeleteKey "" fromMCP=true`},
		},
		{
			name: "listar os modelos pelo MCP", handle: (*Handler).ListModels, method: http.MethodGet, query: "?live=1", fromMCP: true,
			errs:   map[string]error{"ListModels": mcpForbidden()},
			status: http.StatusForbidden, wantBody: mcpErrJSON, wantCalls: []string{`ListModels "" live=true fromMCP=true`},
		},
		{
			name: "testar pelo MCP", handle: (*Handler).Test, method: http.MethodPost, fromMCP: true,
			errs:   map[string]error{"Test": mcpForbidden()},
			status: http.StatusForbidden, wantBody: mcpErrJSON, wantCalls: []string{`Test "" fromMCP=true`},
		},

		{
			name: "ler a configuração com o banco fora", handle: (*Handler).Get, method: http.MethodGet,
			errs:   map[string]error{"Get": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Get fromMCP=false"},
		},
		{
			name: "mudar para um provedor desconhecido", handle: (*Handler).Update, method: http.MethodPut, body: `{"provider":"mistral"}`,
			errs:   map[string]error{"Update": failErr(apperr.InvalidInput, "provedor de IA desconhecido")},
			status: http.StatusBadRequest, wantBody: `{"error":"provedor de IA desconhecido"}`,
			wantCalls: []string{checked, `Update provider="mistral" model=<absent> effort=<absent> baseURL=<absent> fromMCP=false`},
		},
		{
			name: "mudar a configuração com falha na gravação", handle: (*Handler).Update, method: http.MethodPut, body: `{}`,
			errs:   map[string]error{"Update": failErr(apperr.Internal, "gravar configuração da IA: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{checked, noFields},
		},
		{
			name: "a conferência de antes do corpo com falha do servidor", handle: (*Handler).Update, method: http.MethodPut, body: `{}`,
			errs:   map[string]error{"CheckClient": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{checked},
		},
		{
			name: "gravar uma chave que a regra recusa", handle: (*Handler).SaveKey, method: http.MethodPut, body: `{"apiKey":""}`,
			errs:   map[string]error{"SaveKey": failErr(apperr.InvalidInput, "informe a chave de API")},
			status: http.StatusBadRequest, wantBody: `{"error":"informe a chave de API"}`,
			wantCalls: []string{checked, `SaveKey provider="" apiKey="" fromMCP=false`},
		},
		{
			name: "apagar a chave de um provedor sem chave", handle: (*Handler).DeleteKey, method: http.MethodDelete, query: "?provider=ollama",
			errs:   map[string]error{"DeleteKey": failErr(apperr.InvalidInput, "o Ollama local não usa chave de API")},
			status: http.StatusBadRequest, wantBody: `{"error":"o Ollama local não usa chave de API"}`, wantCalls: []string{`DeleteKey "ollama" fromMCP=false`},
		},
		{
			name: "apagar a chave com falha do servidor", handle: (*Handler).DeleteKey, method: http.MethodDelete,
			errs:   map[string]error{"DeleteKey": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{`DeleteKey "" fromMCP=false`},
		},
		{
			name: "listar os modelos de um provedor desconhecido", handle: (*Handler).ListModels, method: http.MethodGet, query: "?provider=mistral",
			errs:   map[string]error{"ListModels": failErr(apperr.InvalidInput, "provedor de IA desconhecido")},
			status: http.StatusBadRequest, wantBody: `{"error":"provedor de IA desconhecido"}`, wantCalls: []string{`ListModels "mistral" live=false fromMCP=false`},
		},
		{
			name: "listar os modelos com falha do servidor", handle: (*Handler).ListModels, method: http.MethodGet,
			errs:   map[string]error{"ListModels": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{`ListModels "" live=false fromMCP=false`},
		},
		{
			name: "testar um provedor desconhecido", handle: (*Handler).Test, method: http.MethodPost, query: "?provider=mistral",
			errs:   map[string]error{"Test": failErr(apperr.InvalidInput, "provedor de IA desconhecido")},
			status: http.StatusBadRequest, wantBody: `{"error":"provedor de IA desconhecido"}`, wantCalls: []string{`Test "mistral" fromMCP=false`},
		},
		{
			name: "testar com falha do servidor", handle: (*Handler).Test, method: http.MethodPost,
			errs:   map[string]error{"Test": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{`Test "" fromMCP=false`},
		},

		{
			name: "testar sem credencial", handle: (*Handler).Test, method: http.MethodPost,
			errs:   map[string]error{"Test": aiFailErr(ai.AIErrorNoCredential, apperr.Conflict)},
			status: http.StatusConflict, wantBody: `{"error":"` + reasonPt + `","kind":"no-credential"}`, wantCalls: []string{`Test "" fromMCP=false`},
		},
		{
			name: "testar com o provedor fora do ar, em inglês", handle: (*Handler).Test, method: http.MethodPost, locale: i18n.En,
			errs:   map[string]error{"Test": aiFailErr(ai.AIErrorNetwork, apperr.ExternalFailure)},
			status: http.StatusBadGateway, wantBody: `{"error":"` + reasonEn + `","kind":"network"}`, wantCalls: []string{`Test "" fromMCP=false`},
		},
		{
			name: "testar com o contexto que não cabe, em espanhol", handle: (*Handler).Test, method: http.MethodPost, locale: i18n.Es,
			errs:   map[string]error{"Test": aiFailErr(ai.AIErrorContext, apperr.Unprocessable)},
			status: http.StatusUnprocessableEntity, wantBody: `{"error":"` + reasonEs + `","kind":"context"}`, wantCalls: []string{`Test "" fromMCP=false`},
		},
		{
			name: "uma falha da IA na leitura da configuração", handle: (*Handler).Get, method: http.MethodGet,
			errs:   map[string]error{"Get": aiFailErr(ai.AIErrorBusy, apperr.TooManyRequests)},
			status: http.StatusTooManyRequests, wantBody: `{"error":"` + reasonPt + `","kind":"busy"}`, wantCalls: []string{"Get fromMCP=false"},
		},

		{
			name: "mudar a configuração com corpo malformado", handle: (*Handler).Update, method: http.MethodPut, body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON, wantCalls: []string{checked},
		},
		{
			name: "mudar a configuração com corpo vazio", handle: (*Handler).Update, method: http.MethodPut,
			status: http.StatusBadRequest, wantBody: emptyErrJSON, wantCalls: []string{checked},
		},
		{
			name: "mudar a configuração com campo desconhecido", handle: (*Handler).Update, method: http.MethodPut, body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON, wantCalls: []string{checked},
		},
		{
			name: "mudar a configuração com campo de tipo errado", handle: (*Handler).Update, method: http.MethodPut, body: `{"model":7}`,
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"corpo inválido: json: cannot unmarshal number into Go struct field AISettingsUpdate.model of type string"}`,
			wantCalls: []string{checked},
		},
		{
			name: "mudar a configuração com corpo que não é objeto", handle: (*Handler).Update, method: http.MethodPut, body: `[1]`,
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"corpo inválido: json: cannot unmarshal array into Go value of type dto.AISettingsUpdate"}`,
			wantCalls: []string{checked},
		},
		{
			name: "mudar a configuração com corpo grande demais", handle: (*Handler).Update, method: http.MethodPut, body: oversizedBody,
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{checked},
		},
		{
			name: "gravar a chave com corpo malformado", handle: (*Handler).SaveKey, method: http.MethodPut, body: `{"apiKey":`,
			status: http.StatusBadRequest, wantBody: eofErrJSON, wantCalls: []string{checked},
		},
		{
			name: "gravar a chave com corpo vazio", handle: (*Handler).SaveKey, method: http.MethodPut,
			status: http.StatusBadRequest, wantBody: emptyErrJSON, wantCalls: []string{checked},
		},
		{
			name: "gravar a chave com campo desconhecido", handle: (*Handler).SaveKey, method: http.MethodPut, body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON, wantCalls: []string{checked},
		},
		{
			name: "gravar a chave com campo de tipo errado", handle: (*Handler).SaveKey, method: http.MethodPut, body: `{"apiKey":7}`,
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"corpo inválido: json: cannot unmarshal number into Go struct field AIKeyUpdate.apiKey of type string"}`,
			wantCalls: []string{checked},
		},
		{
			name: "gravar a chave com corpo grande demais", handle: (*Handler).SaveKey, method: http.MethodPut, body: `{"apiKey":"` + strings.Repeat("k", handler.MaxRequestBody) + `"}`,
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{checked},
		},

		// Decodifica apenas o primeiro valor JSON; o restante não é lido.
		{
			name: "mudar a configuração com lixo depois do corpo", handle: (*Handler).Update, method: http.MethodPut, body: `{} lixo`,
			status: http.StatusOK, wantBody: settingsJSON, wantCalls: []string{checked, noFields},
		},
		{
			name: "mudar a configuração com enchimento além do teto", handle: (*Handler).Update, method: http.MethodPut, body: withPadding(`{}`, handler.MaxRequestBody),
			status: http.StatusOK, wantBody: settingsJSON, wantCalls: []string{checked, noFields},
		},
		{
			name: "gravar a chave com enchimento além do teto", handle: (*Handler).SaveKey, method: http.MethodPut, body: withPadding(`{"apiKey":"k"}`, handler.MaxRequestBody),
			status: http.StatusOK, wantBody: settingsJSON, wantCalls: []string{checked, `SaveKey provider="" apiKey="k" fromMCP=false`},
		},
	})
}

func TestAIErrorIncludesKindAndStatus(t *testing.T) {
	h := NewHandler(nil, nil, nil, slog.New(slog.DiscardHandler), 0)
	cases := []struct {
		kind   string
		status int
	}{
		{ai.AIErrorNoCredential, http.StatusConflict},
		{ai.AIErrorBusy, http.StatusTooManyRequests},
		{ai.AIErrorAuth, http.StatusBadGateway},
		{ai.AIErrorRefusal, http.StatusBadGateway},
		{ai.AIErrorUpstream, http.StatusBadGateway},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/ai/test", nil)
		r = r.WithContext(i18n.WithLocale(r.Context(), i18n.En))
		h.fail(w, r, &svcai.Error{Kind: c.kind, Err: apperr.Fail(svcai.ErrorKind(c.kind), &llm.Error{Kind: c.kind, Err: svcai.ErrUnavailable})})
		var body ai.AIError
		if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if w.Code != c.status || body.Kind != c.kind || body.Error != "the AI integration is not available on this server" {
			t.Errorf("%s = %d %+v", c.kind, w.Code, body)
		}
		if got := w.Result().Header; got.Get("Content-Language") != "en" || got.Get("Vary") != "Accept-Language" {
			t.Errorf("%s: Content-Language = %q, Vary = %q", c.kind, got.Get("Content-Language"), got.Values("Vary"))
		}
	}
	w := httptest.NewRecorder()
	kind := llm.KindOf(svcai.ErrUnavailable)
	h.fail(w, httptest.NewRequest(http.MethodGet, "/", nil), &svcai.Error{Kind: kind, Err: apperr.Fail(svcai.ErrorKind(kind), svcai.ErrUnavailable)})
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), `"kind":"upstream"`) {
		t.Errorf("erro sem tipo = %d %s", w.Code, w.Body.String())
	}
}

func TestAIFailurePreservesExistingVary(t *testing.T) {
	h := NewHandler(nil, nil, nil, slog.New(slog.DiscardHandler), 0)
	w := httptest.NewRecorder()
	w.Header().Add("Vary", "Origin")
	h.fail(w, httptest.NewRequest(http.MethodPost, "/", nil), aiFailErr(ai.AIErrorBusy, apperr.TooManyRequests))
	if got := w.Result().Header.Values("Vary"); len(got) != 2 || got[0] != "Origin" || got[1] != "Accept-Language" {
		t.Errorf("Vary = %q, quer Origin e Accept-Language", got)
	}
}

func TestNewHandlerSetsDefaultTimeout(t *testing.T) {
	if defaultStreamWriteTimeout.Seconds() != 30 {
		t.Errorf("defaultStreamWriteTimeout = %v, quer 30s", defaultStreamWriteTimeout)
	}
	for given, want := range map[int]int{0: 30000, -1: 30000, 250: 250} {
		h := NewHandler(nil, nil, nil, nil, time.Duration(given)*time.Millisecond)
		if got := h.writeTimeout.Milliseconds(); got != int64(want) {
			t.Errorf("NewHandler com %d ms guardou %d ms, quer %d", given, got, want)
		}
	}
}
