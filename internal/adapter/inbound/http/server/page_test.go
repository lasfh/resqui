package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

// Testes de log da página servida (CSP, ausência de token e molduras estão em
// security_test.go).

type pageLogRecord struct {
	ctx context.Context
	r   slog.Record
}

// recordingLogHandler captura registros em todos os níveis junto ao contexto original.
type recordingLogHandler struct {
	mu      sync.Mutex
	records []pageLogRecord
}

func (g *recordingLogHandler) Enabled(context.Context, slog.Level) bool { return true }

func (g *recordingLogHandler) Handle(ctx context.Context, r slog.Record) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.records = append(g.records, pageLogRecord{ctx, r})
	return nil
}

func (g *recordingLogHandler) WithAttrs([]slog.Attr) slog.Handler { return g }

func (g *recordingLogHandler) WithGroup(string) slog.Handler { return g }

func (g *recordingLogHandler) withMessage(msg string) []pageLogRecord {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []pageLogRecord
	for _, v := range g.records {
		if v.r.Message == msg {
			out = append(out, v)
		}
	}
	return out
}

func recordError(r slog.Record) string {
	cause := ""
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "error" {
			cause = a.Value.String()
		}
		return true
	})
	return cause
}

// pageRequestMarker verifica se o log recebeu o contexto do pedido (e não
// context.Background).
type pageRequestMarker struct{}

func requestPage(s *Server, w http.ResponseWriter, path, lang, marker string) {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Host = "127.0.0.1"
	if lang != "" {
		r.Header.Set("Accept-Language", lang)
	}
	s.Handler().ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), pageRequestMarker{}, marker)))
}

// Sem index.html, responde 500 genérico no idioma do pedido e registra a causa
// como erro com o contexto da requisição.
func TestUnreadablePageReturns500AndLogsError(t *testing.T) {
	noIndex := fstest.MapFS{"assets/app.js": &fstest.MapFile{Data: []byte("console.log(1)")}}
	responses := []struct{ lang, contentLang, phrase string }{
		{"", "pt-BR", "interface indisponível"},
		{"en", "en", "interface unavailable"},
		{"es", "es", "interfaz no disponible"},
	}
	for _, want := range responses {
		t.Run("idioma="+want.lang, func(t *testing.T) {
			var log recordingLogHandler
			s := New(Config{}, Deps{Repository: assemblyDB(t), Assets: noIndex}, slog.New(&log))
			// A rota do lado do cliente cai na página, como a raiz.
			for _, path := range []string{"/", "/colecoes/abc"} {
				w := httptest.NewRecorder()
				requestPage(s, w, path, want.lang, "da página "+path)
				if w.Code != http.StatusInternalServerError || strings.TrimSpace(w.Body.String()) != want.phrase {
					t.Errorf("GET %s = %d %q; quer 500 %q", path, w.Code, w.Body.String(), want.phrase)
				}
				// O Vary é uma lista: o do idioma entra ao lado do que as
				// outras camadas já puseram.
				if got, vary := w.Header().Get("Content-Language"), w.Header().Values("Vary"); got != want.contentLang || !slices.Contains(vary, "Accept-Language") {
					t.Errorf("GET %s: Content-Language = %q e Vary = %q; quer %q e Accept-Language", path, got, vary, want.contentLang)
				}
			}

			seen := log.withMessage("não foi possível ler o index.html embutido")
			if len(seen) != 2 {
				t.Fatalf("%d registro(s) da página que não se lê no log do servidor, quer 1 por pedido (2)", len(seen))
			}
			for i, path := range []string{"/", "/colecoes/abc"} {
				v := seen[i]
				if v.r.Level != slog.LevelError || recordError(v.r) == "" || v.r.NumAttrs() != 1 {
					t.Errorf("registro de %s = %s com %d campo(s) e a causa %q; quer o de erro, só com a causa", path, v.r.Level, v.r.NumAttrs(), recordError(v.r))
				}
				if v.ctx.Value(pageRequestMarker{}) != "da página "+path {
					t.Errorf("o registro de %s não foi feito com o contexto do pedido", path)
				}
			}
		})
	}
}

type failingWriter struct{ *httptest.ResponseRecorder }

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("conexão fechada por quem pediu")
}

// Falha ao escrever o corpo (ex.: cliente desconectou) gera apenas log de depuração.
func TestUnwritablePageOnlyLogsDebug(t *testing.T) {
	var log recordingLogHandler
	s := New(Config{Token: "tok-abc"}, Deps{Repository: assemblyDB(t), Assets: paginaFalsa()}, slog.New(&log))
	w := failingWriter{httptest.NewRecorder()}
	requestPage(s, w, "/", "", "da página que não chega")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("a página = %d com Cache-Control %q; quer 200 e no-store, como a que chega", w.Code, w.Header().Get("Cache-Control"))
	}

	seen := log.withMessage("falha ao escrever a página")
	if len(seen) != 1 {
		t.Fatalf("%d registro(s) da página que não se escreve, quer 1", len(seen))
	}
	v := seen[0]
	if v.r.Level != slog.LevelDebug || recordError(v.r) != "conexão fechada por quem pediu" || v.r.NumAttrs() != 1 {
		t.Errorf("registro = %s com %d campo(s) e a causa %q; quer o de depuração, só com a causa da escrita", v.r.Level, v.r.NumAttrs(), recordError(v.r))
	}
	if v.ctx.Value(pageRequestMarker{}) != "da página que não chega" {
		t.Error("o registro não foi feito com o contexto do pedido")
	}
	log.mu.Lock()
	defer log.mu.Unlock()
	for _, other := range log.records {
		if other.r.Level >= slog.LevelWarn {
			t.Errorf("registro de %s no log do servidor (%q): a página que não chega não é aviso nem erro", other.r.Level, other.r.Message)
		}
	}
}
