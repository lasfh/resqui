package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	svcmock "github.com/lasfh/resqui/internal/application/mock"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// localeReportingExecutor é o executor de teste que diz, em tudo o que
// devolve, o idioma do contexto que recebeu. O de verdade (mockjs.Supervisor)
// escreve nesse idioma o que conta a quem pediu: o erro de um teste, o porquê
// de o estado não sair, a recarga que falha.
type localeReportingExecutor struct {
	*testMockExecutor
	mu sync.Mutex
	// reloads é o idioma do contexto de cada Reset, na ordem.
	reloads []i18n.Locale
	// refuse faz o Reset falhar, dizendo o idioma.
	refuse bool
}

// Try devolve o resultado do dublê com o idioma do contexto no registro.
func (e *localeReportingExecutor) Try(ctx context.Context, req dommock.MockTryRequest) dommock.MockTryResult {
	res := e.testMockExecutor.Try(ctx, req)
	res.Logs = []string{"idioma do contexto: " + string(i18n.FromContext(ctx))}
	return res
}

// State falha dizendo o idioma do contexto.
func (e *localeReportingExecutor) State(ctx context.Context, _ string) (string, bool, error) {
	return "", true, errors.New("o estado não sai; idioma do contexto: " + string(i18n.FromContext(ctx)))
}

// Reset guarda o idioma do contexto e, se for para recusar, falha dizendo-o.
func (e *localeReportingExecutor) Reset(ctx context.Context, prog mockserver.Program) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reloads = append(e.reloads, i18n.FromContext(ctx))
	if e.refuse {
		return errors.New("a recarga falhou; idioma do contexto: " + string(i18n.FromContext(ctx)))
	}
	return e.testMockExecutor.Reset(ctx, prog)
}

// O idioma do pedido chega ao executor dos mocks com código pelo contexto, em
// toda chamada que a API lhe faz: o teste de um manipulador, a leitura do
// estado, a recarga de quem zera o estado e a recarga que uma escrita dispara
// — esta com um contexto que não cai com o pedido, e que mesmo assim leva o
// idioma dele. Vale para o idioma do header e para o da consulta.
func TestRequestLocaleReachesMockExecutor(t *testing.T) {
	e := &localeReportingExecutor{testMockExecutor: &testMockExecutor{}}
	srv := serverWith(t, func(st *sqlite.Repository, deps *Deps) {
		mocks := mockserver.NewManager("127.0.0.1", svcmock.NewProgramLoader(st).CollectionRoutes, slog.New(slog.DiscardHandler))
		t.Cleanup(mocks.Close)
		deps.Mocks = mocks
		deps.Executor = e
	})
	h := harnessDe(t, srv)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	base := "/api/collections/" + col

	requests := []struct {
		name    string
		query   string
		headers map[string]string
		want    i18n.Locale
	}{
		{"sem idioma", "", nil, i18n.PtBR},
		{"inglês no header", "", map[string]string{"Accept-Language": "en"}, i18n.En},
		{"espanhol no header", "", map[string]string{"Accept-Language": "es"}, i18n.Es},
		{"espanhol na consulta, inglês no header", "?lang=es", map[string]string{"Accept-Language": "en"}, i18n.Es},
	}
	for _, p := range requests {
		t.Run(p.name, func(t *testing.T) {
			fromContext := "idioma do contexto: " + string(p.want)

			code, raw := h.rawSyncRequest(http.MethodPost, base+"/mocks/try"+p.query, map[string]any{"code": codigoDeTeste}, p.headers)
			if code != http.StatusOK || !strings.Contains(string(raw), fromContext) {
				t.Errorf("teste = %d %s; quer 200 com %q", code, raw, fromContext)
			}

			code, raw = h.rawSyncRequest(http.MethodGet, base+"/mock/state"+p.query, nil, p.headers)
			if code != http.StatusConflict || !strings.Contains(string(raw), "o estado não sai; "+fromContext) {
				t.Errorf("estado = %d %s; quer 409 com %q", code, raw, fromContext)
			}

			// A recarga de quem zera o estado falha, e o porquê vai na resposta.
			e.mu.Lock()
			e.refuse, e.reloads = true, nil
			e.mu.Unlock()
			code, raw = h.rawSyncRequest(http.MethodPost, base+"/mock/state/reset"+p.query, nil, p.headers)
			if code != http.StatusServiceUnavailable || !strings.Contains(string(raw), "a recarga falhou; "+fromContext) {
				t.Errorf("reset = %d %s; quer 503 com %q", code, raw, fromContext)
			}

			// A recarga que uma escrita dispara: o mock com código criado e o
			// estado inicial trocado.
			e.mu.Lock()
			e.refuse, e.reloads = false, nil
			e.mu.Unlock()
			if code, raw := h.rawSyncRequest(http.MethodPost, base+"/mocks"+p.query, map[string]any{"name": "c - " + p.name, "kind": "code", "code": codigoDeTeste}, p.headers); code != http.StatusCreated {
				t.Fatalf("criar mock com código = %d %s", code, raw)
			}
			if code, raw := h.rawSyncRequest(http.MethodPut, base+"/mock"+p.query, map[string]any{"seed": `{"de":"` + p.name + `"}`}, p.headers); code != http.StatusOK {
				t.Fatalf("trocar o estado inicial = %d %s", code, raw)
			}
			e.mu.Lock()
			reloads := slices.Clone(e.reloads)
			e.mu.Unlock()
			if !slices.Equal(reloads, []i18n.Locale{p.want, p.want}) {
				t.Errorf("as duas recargas depois das escritas receberam os idiomas %q, quer %q nas duas", reloads, p.want)
			}
		})
	}
}
