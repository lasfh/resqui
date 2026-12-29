package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	dombench "github.com/lasfh/resqui/internal/domain/benchmark"
	"github.com/lasfh/resqui/internal/domain/collection"
)

func parseBenchmarkSSE(t *testing.T, r io.Reader) []dombench.Event {
	t.Helper()
	var events []dombench.Event
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for scanner.Scan() {
		line := scanner.Text()
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		var ev dombench.Event
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			t.Fatalf("decodificar evento SSE %q: %v", data, err)
		}
		events = append(events, ev)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("ler fluxo SSE: %v", err)
	}
	return events
}

func TestBenchmarkEndToEndAndSSRFProtection(t *testing.T) {
	t.Parallel()

	st, err := sqlite.Open(filepath.Join(t.TempDir(), "bench.db"))
	if err != nil {
		t.Fatalf("abrir banco: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	srv := New(Config{}, Deps{Repository: st}, slog.New(slog.DiscardHandler))
	api := httptest.NewServer(srv.Handler())
	t.Cleanup(api.Close)

	if err := srv.ProtectListener(api.Listener.Addr()); err != nil {
		t.Fatalf("proteger escuta: %v", err)
	}

	var seq atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := seq.Add(1)
		if n%5 == 0 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"boom"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(target.Close)

	body, err := json.Marshal(map[string]any{
		"request": map[string]any{
			"name":   "ping",
			"method": http.MethodGet,
			"url":    target.URL,
		},
		"mode":        dombench.ModeRequests,
		"requests":    20,
		"concurrency": 4,
		"warmup":      2,
	})
	if err != nil {
		t.Fatalf("serializar pedido: %v", err)
	}

	res, err := api.Client().Post(api.URL+"/api/benchmark", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST /api/benchmark: %v", err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(res.Body)
		t.Fatalf("status = %d, quer 200; corpo = %s", res.StatusCode, raw)
	}
	if ct := res.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q, quer text/event-stream", ct)
	}

	events := parseBenchmarkSSE(t, res.Body)
	if len(events) < 2 {
		t.Fatalf("esperava ao menos start e done, obteve %d eventos", len(events))
	}
	if events[0].Type != dombench.EventStart {
		t.Fatalf("primeiro evento = %q, quer start", events[0].Type)
	}
	done := events[len(events)-1]
	if done.Type != dombench.EventDone || done.Aborted || done.Snapshot == nil {
		t.Fatalf("evento final inesperado: %+v", done)
	}
	if done.Snapshot.Completed != 20 || done.Snapshot.WarmupCompleted != 2 {
		t.Fatalf("contagem final inesperada: %+v", done.Snapshot)
	}
	if done.Snapshot.StatusCodes["200"] == 0 || done.Snapshot.StatusCodes["500"] == 0 {
		t.Fatalf("esperava códigos 200 e 500: %+v", done.Snapshot.StatusCodes)
	}
	if done.Snapshot.RPS <= 0 || done.Snapshot.Latency.MaxMS <= 0 {
		t.Fatalf("métricas zeradas: %+v", done.Snapshot)
	}
	if got := srv.ActiveRuns(); got != 22 {
		t.Fatalf("ActiveRuns() = %d, quer 22 (2 warmup + 20 medidas)", got)
	}

	// Benchmark não deve poluir o histórico do usuário.
	histRes, err := api.Client().Get(api.URL + "/api/history")
	if err != nil {
		t.Fatalf("GET /api/history: %v", err)
	}
	defer histRes.Body.Close()
	var hist []map[string]any
	if err := json.NewDecoder(histRes.Body).Decode(&hist); err != nil {
		t.Fatalf("decodificar histórico: %v", err)
	}
	if len(hist) != 0 {
		t.Fatalf("histórico deveria estar vazio após benchmark, obteve %d itens", len(hist))
	}

	// Garante que a trava anti-SSRF também vale dentro do benchmark.
	ssrfBody, _ := json.Marshal(map[string]any{
		"request": &collection.Request{
			Name:   "self",
			Method: http.MethodGet,
			URL:    api.URL + "/api/health",
		},
		"mode":        dombench.ModeRequests,
		"requests":    2,
		"concurrency": 1,
	})
	ssrfRes, err := api.Client().Post(api.URL+"/api/benchmark", "application/json", bytes.NewReader(ssrfBody))
	if err != nil {
		t.Fatalf("POST /api/benchmark anti-SSRF: %v", err)
	}
	defer ssrfRes.Body.Close()
	ssrfEvents := parseBenchmarkSSE(t, ssrfRes.Body)
	ssrfDone := ssrfEvents[len(ssrfEvents)-1]
	if ssrfDone.Snapshot == nil || ssrfDone.Snapshot.NetworkErrors != 2 || ssrfDone.Snapshot.Succeeded != 0 {
		t.Fatalf("trava anti-SSRF deveria bloquear todas as chamadas: %+v", ssrfDone.Snapshot)
	}
}
