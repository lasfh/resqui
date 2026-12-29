package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/domain/mock"
)

// Quando o estado atual não pode ser lido (409), o erro ainda inclui o
// isolamento dos trabalhadores para a aba Mock exibir a linha mesmo na falha.
func TestUnreadableStateStillReportsSandbox(t *testing.T) {
	e := &testMockExecutor{vivo: true, erro: errors.New("o estado atual não pôde ser escrito em JSON")}
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srv := New(Config{}, Deps{Repository: st, Executor: isolatedMockExecutor{e, mock.MockSandboxSeatbelt}}, slog.New(slog.DiscardHandler))
	h := harnessDe(t, srv)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})

	code, raw := h.rawSyncRequest(http.MethodGet, "/api/collections/"+col+"/mock/state", nil, nil)
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("%d %s", code, raw)
	}
	if code != http.StatusConflict || body["error"] == "" || body["sandbox"] != mock.MockSandboxSeatbelt {
		t.Errorf("estado ilegível = %d %s (quer 409 com error e sandbox)", code, raw)
	}

	// Sem executor que saiba o isolamento, o 409 continua só com o erro.
	h2 := harnessWithExecutor(t, &testMockExecutor{vivo: true, erro: errors.New("ocupado")})
	col2 := h2.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	code, raw = h2.rawSyncRequest(http.MethodGet, "/api/collections/"+col2+"/mock/state", nil, nil)
	body = nil
	if err := json.Unmarshal(raw, &body); err != nil || code != http.StatusConflict {
		t.Fatalf("%d %s", code, raw)
	}
	if _, ok := body["sandbox"]; ok {
		t.Errorf("sandbox sem executor que o saiba: %s", raw)
	}
}
