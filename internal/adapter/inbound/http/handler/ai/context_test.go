package ai

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type requestMarker struct{}

// aiRoutes lista todas as rotas de IA com os métodos de serviço esperados em ordem.
func aiRoutes() []struct {
	name   string
	handle func(*Handler, http.ResponseWriter, *http.Request)
	method string
	body   string
	want   []string
} {
	return []struct {
		name   string
		handle func(*Handler, http.ResponseWriter, *http.Request)
		method string
		body   string
		want   []string
	}{
		{"ler a configuração", (*Handler).Get, http.MethodGet, "", []string{"Get"}},
		{"mudar a configuração", (*Handler).Update, http.MethodPut, `{}`, []string{"CheckClient", "Update"}},
		{"gravar a chave", (*Handler).SaveKey, http.MethodPut, `{"apiKey":"k"}`, []string{"CheckClient", "SaveKey"}},
		{"apagar a chave", (*Handler).DeleteKey, http.MethodDelete, "", []string{"DeleteKey"}},
		{"listar os modelos", (*Handler).ListModels, http.MethodGet, "", []string{"ListModels"}},
		{"testar", (*Handler).Test, http.MethodPost, "", []string{"Test"}},
		{"a prévia", (*Handler).PreviewMockGeneration, http.MethodPost, genRequestJSON, []string{"CheckClient", "PreviewMockGeneration"}},
		{"a geração", (*Handler).GenerateMocks, http.MethodPost, genRequestJSON, []string{"CheckClient", "GenerateMocks"}},
		{"gerar corpo", (*Handler).GenerateBody, http.MethodPost, `{}`, []string{"CheckClient", "GenerateBody"}},
		{"ler a conversa de um serviço", (*Handler).GetServiceChat, http.MethodGet, "", []string{"GetServiceChat"}},
		{"gravar a conversa de um serviço", (*Handler).SaveServiceChat, http.MethodPut, chatBodyJSON, []string{"CheckClient", "SaveServiceChat"}},
		{"apagar a conversa de um serviço", (*Handler).DeleteServiceChat, http.MethodDelete, "", []string{"DeleteServiceChat"}},
		{"ler a conversa de um mock", (*Handler).GetMockChat, http.MethodGet, "", []string{"GetMockChat"}},
		{"gravar a conversa de um mock", (*Handler).SaveMockChat, http.MethodPut, chatBodyJSON, []string{"CheckClient", "SaveMockChat"}},
		{"apagar a conversa de um mock", (*Handler).DeleteMockChat, http.MethodDelete, "", []string{"DeleteMockChat"}},
	}
}

func TestEveryServiceCallCarriesRequestContext(t *testing.T) {
	routes := aiRoutes()
	if len(routes) != 15 {
		t.Fatalf("a lista tem %d rotas, quer as 15 da IA", len(routes))
	}
	for _, c := range routes {
		t.Run(c.name, func(t *testing.T) {
			rec := &recorder{}
			var log bytes.Buffer
			h := buildHandler(rec, false, &log)

			reqCtx, cancel := context.WithCancel(context.WithValue(i18n.WithLocale(t.Context(), i18n.Es), requestMarker{}, c.name))
			defer cancel()
			r := httptest.NewRequest(c.method, "/", strings.NewReader(c.body)).WithContext(reqCtx)
			r.SetPathValue("id", "c1")
			rr := httptest.NewRecorder()
			c.handle(h, rr, r)

			if rr.Code >= 400 {
				t.Fatalf("a rota respondeu %d %s", rr.Code, rr.Body.String())
			}
			var methods []string
			for _, call := range rec.calls {
				method, _, _ := strings.Cut(call, " ")
				methods = append(methods, method)
			}
			if !slices.Equal(methods, c.want) {
				t.Fatalf("o serviço foi chamado em %q, quer %q", methods, c.want)
			}
			for i, ctx := range rec.contexts {
				if ctx.Value(requestMarker{}) != c.name || i18n.FromContext(ctx) != i18n.Es {
					t.Errorf("%s recebeu um contexto que não é o do pedido: sem a marca dele, ou com o idioma %s", methods[i], i18n.FromContext(ctx))
				}
				if rec.canceled[i] {
					t.Errorf("%s recebeu um contexto que já tinha caído", methods[i])
				}
			}
			cancel()
			for i, ctx := range rec.contexts {
				if ctx.Err() == nil {
					t.Errorf("%s recebeu um contexto que não cai com o pedido", methods[i])
				}
			}
		})
	}
}

func TestCanceledRequestCancelsGeneration(t *testing.T) {
	for _, shouldCancel := range []bool{true, false} {
		reqCtx, cancel := context.WithCancel(t.Context())
		g := &fakeGeneration{recorder: &recorder{}, progress: []llm.Progress{{Stage: ai.MockGenerationSending}}}
		g.before = func(int) {
			if shouldCancel {
				cancel()
			}
		}
		var log bytes.Buffer
		h := buildHandler(g.recorder, false, &log)
		h.gen = g
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(genRequestJSON)).WithContext(reqCtx)
		r.SetPathValue("id", "c1")
		h.GenerateMocks(httptest.NewRecorder(), r)
		cancel()
		if g.canceled != shouldCancel {
			t.Errorf("com o pedido caindo=%t, o contexto da geração caiu=%t", shouldCancel, g.canceled)
		}
	}
}

type contextLogHandler struct {
	seen []string
}

func (l *contextLogHandler) Enabled(context.Context, slog.Level) bool { return true }

func (l *contextLogHandler) Handle(ctx context.Context, r slog.Record) error {
	origin := "de fundo"
	if ctx.Value(requestMarker{}) != nil {
		origin = "do pedido"
	}
	l.seen = append(l.seen, r.Message+": "+origin)
	return nil
}

func (l *contextLogHandler) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *contextLogHandler) WithGroup(string) slog.Handler      { return l }

// Garante que logs de depuração e de handler.Fail propaguem o contexto da requisição.
func TestLogRecordCarriesRequestContext(t *testing.T) {
	newReq := func(method, body string) *http.Request {
		r := httptest.NewRequest(method, "/", strings.NewReader(body))
		r.SetPathValue("id", "c1")
		return r.WithContext(context.WithValue(r.Context(), requestMarker{}, "o pedido"))
	}

	records := &contextLogHandler{}
	h := NewHandler(nil, &fakeGeneration{recorder: &recorder{}}, nil, slog.New(records), time.Second)
	w := &streamWriter{header: http.Header{}, failFn: func(p []byte) error {
		if bytes.Contains(p, []byte("event: result")) {
			return os.ErrDeadlineExceeded
		}
		return nil
	}}
	h.GenerateMocks(w, newReq(http.MethodPost, genRequestJSON))
	if want := []string{"não foi possível entregar o resultado da geração: do pedido"}; !slices.Equal(records.seen, want) {
		t.Errorf("os registros do log foram %q, quer %q", records.seen, want)
	}

	untyped := map[string]error{"Get": errors.New("x"), "GenerateMocks": errors.New("x"), "GetMockChat": errors.New("x")}
	for name, handle := range map[string]func(*Handler, http.ResponseWriter, *http.Request){
		"a configuração": (*Handler).Get, "a geração": (*Handler).GenerateMocks, "o chat": (*Handler).GetMockChat,
	} {
		records := &contextLogHandler{}
		rec := &recorder{errs: untyped}
		h := NewHandler(&fakeService{recorder: rec}, &fakeGeneration{recorder: rec}, &fakeChat{recorder: rec}, slog.New(records), time.Second)
		rr := httptest.NewRecorder()
		handle(h, rr, newReq(http.MethodPost, genRequestJSON))
		if want := []string{"falha ao atender o pedido: do pedido"}; rr.Code != http.StatusInternalServerError || !slices.Equal(records.seen, want) {
			t.Errorf("%s: %d, e os registros do log foram %q, quer 500 e %q", name, rr.Code, records.seen, want)
		}
	}
}
