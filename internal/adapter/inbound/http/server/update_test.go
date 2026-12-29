package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	svcupdate "github.com/lasfh/resqui/internal/application/update"
	domupdate "github.com/lasfh/resqui/internal/domain/update"
)

type fakeUpdatePref struct {
	enabled bool
}

func (f *fakeUpdatePref) UpdateCheckEnabled() bool { return f.enabled }
func (f *fakeUpdatePref) SetUpdateCheckEnabled(enabled bool) error {
	f.enabled = enabled
	return nil
}

type fakeUpdateFetcher struct {
	release domupdate.Release
}

func (f *fakeUpdateFetcher) FetchLatest(context.Context) (domupdate.Release, error) {
	return f.release, nil
}

func TestUpdateRoutes(t *testing.T) {
	t.Parallel()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	pref := &fakeUpdatePref{enabled: true}
	fetcher := &fakeUpdateFetcher{
		release: domupdate.Release{
			Version: "0.2.0",
			URL:     "https://github.com/lasfh/resqui/releases/tag/v0.2.0",
		},
	}
	updateSvc := svcupdate.NewService("0.1.0", false, pref, fetcher, slog.New(slog.DiscardHandler))
	srv := New(Config{}, Deps{Repository: st, Update: updateSvc}, slog.New(slog.DiscardHandler))

	send := func(method, path, body, client string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if client != "" {
			req.Header.Set("X-Resqui-Client", client)
		}
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, req)
		return w
	}

	w := send(http.MethodGet, "/api/update", "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/update = %d: %s", w.Code, w.Body.String())
	}
	var got domupdate.Status
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Available || !got.Enabled || got.UpdateAvailable {
		t.Fatalf("status inicial inesperado: %+v", got)
	}

	if w := send(http.MethodPost, "/api/update/check", "", "mcp"); w.Code != http.StatusForbidden {
		t.Fatalf("MCP em POST /api/update/check = %d, quer 403", w.Code)
	}
	if w := send(http.MethodPut, "/api/update", `{"enabled":false}`, "mcp"); w.Code != http.StatusForbidden {
		t.Fatalf("MCP em PUT /api/update = %d, quer 403", w.Code)
	}

	w = send(http.MethodPost, "/api/update/check", "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/update/check = %d: %s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.UpdateAvailable || got.LatestVersion != "0.2.0" {
		t.Fatalf("status após check inesperado: %+v", got)
	}

	w = send(http.MethodPut, "/api/update", `{"enabled":false}`, "")
	if w.Code != http.StatusOK {
		t.Fatalf("PUT /api/update = %d: %s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Enabled || got.UpdateAvailable || pref.enabled {
		t.Fatalf("status após desligar inesperado: %+v (pref=%v)", got, pref.enabled)
	}

	managedSrv := New(Config{Managed: true}, Deps{Repository: st}, slog.New(slog.DiscardHandler))
	req := httptest.NewRequest(http.MethodPut, "http://127.0.0.1/api/update", strings.NewReader(`{"enabled":true}`))
	req.Header.Set("Content-Type", "application/json")
	mw := httptest.NewRecorder()
	managedSrv.Handler().ServeHTTP(mw, req)
	if mw.Code != http.StatusForbidden {
		t.Fatalf("modo gerenciado em PUT /api/update = %d, quer 403", mw.Code)
	}
}
