package server

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
)

// Apoio para testes que precisam montar ou remontar um Server com
// colaboradores diferentes em Deps sobre o mesmo banco (em produção New é
// chamado uma única vez).

func serverWith(t *testing.T, wire func(st *sqlite.Repository, deps *Deps)) *Server {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	deps := Deps{Repository: st}
	wire(st, &deps)
	return New(Config{}, deps, slog.New(slog.DiscardHandler))
}

// apiRemontavel troca o Server atrás do mesmo httptest preservando apenas o banco.
type apiRemontavel struct {
	*harness
	st    *sqlite.Repository
	log   *slog.Logger
	deps  Deps
	atual atomic.Pointer[Server]
}

func newReassemblableAPI(t *testing.T) *apiRemontavel {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a := &apiRemontavel{st: st, log: slog.New(slog.DiscardHandler), deps: Deps{Repository: st}}
	a.atual.Store(New(Config{}, a.deps, a.log))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.atual.Load().Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	a.harness = &harness{t: t, srv: srv}
	return a
}

func (a *apiRemontavel) remontar(wire func(deps *Deps)) {
	wire(&a.deps)
	a.atual.Store(New(Config{}, a.deps, a.log))
}
