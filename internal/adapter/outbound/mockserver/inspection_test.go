package mockserver

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

func TestInspectionRecordsAndClearsTraffic(t *testing.T) {
	t.Parallel()

	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) {
		return []Route{
			{
				Method: http.MethodPost,
				Path:   "/itens",
				Mocks: []dommock.Mock{
					{Name: "Criar item", Method: http.MethodPost, Path: "/itens", Status: http.StatusCreated, ContentType: "application/json", Body: `{"id":1}`, Enabled: true},
				},
			},
		}, nil
	}, slog.New(slog.DiscardHandler))

	backlog, dropped, reset, ch, cancel := m.SubscribeTraffic("col-1", 0)
	defer cancel()
	if len(backlog) != 0 || dropped != 0 || reset {
		t.Fatalf("estado inicial inesperado: backlog=%d dropped=%d reset=%v", len(backlog), dropped, reset)
	}

	// Preflight CORS puro não deve poluir o inspetor.
	preReq := httptest.NewRequest(http.MethodOptions, "/itens", nil)
	preReq.Header.Set("Access-Control-Request-Method", http.MethodPost)
	preRec := httptest.NewRecorder()
	m.serve(preRec, preReq, "col-1")
	if preRec.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, queria 204", preRec.Code)
	}

	req := httptest.NewRequest(http.MethodPost, "/itens?debug=1", bytes.NewBufferString(`{"nome":"cafe"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	m.serve(rec, req, "col-1")
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, queria 201", rec.Code)
	}

	select {
	case ev := <-ch:
		if ev.Entry == nil {
			t.Fatal("esperava Entry no evento")
		}
		if ev.Entry.Method != http.MethodPost || ev.Entry.Path != "/itens" || ev.Entry.Query != "debug=1" {
			t.Fatalf("rota inesperada: %+v", ev.Entry)
		}
		if ev.Entry.Status != http.StatusCreated || ev.Entry.Outcome != dommock.MockOutcomeMock || ev.Entry.MatchedName != "Criar item" {
			t.Fatalf("resultado inesperado: %+v", ev.Entry)
		}
		if ev.Entry.RequestBody != `{"nome":"cafe"}` || ev.Entry.ResponseBody != `{"id":1}` {
			t.Fatalf("corpos inesperados: req=%q resp=%q", ev.Entry.RequestBody, ev.Entry.ResponseBody)
		}
	case <-time.After(time.Second):
		t.Fatal("não recebeu evento no inspetor")
	}

	// Requisição sem rota casa como not_found.
	missReq := httptest.NewRequest(http.MethodGet, "/nao-existe", nil)
	missRec := httptest.NewRecorder()
	m.serve(missRec, missReq, "col-1")
	if missRec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, queria 404", missRec.Code)
	}
	select {
	case ev := <-ch:
		if ev.Entry == nil || ev.Entry.Outcome != dommock.MockOutcomeNotFound || ev.Entry.Status != http.StatusNotFound {
			t.Fatalf("evento 404 inesperado: %+v", ev.Entry)
		}
	case <-time.After(time.Second):
		t.Fatal("não recebeu evento 404 no inspetor")
	}

	// Limpar emite Cleared e esvazia o backlog.
	m.ClearTraffic("col-1")
	select {
	case ev := <-ch:
		if !ev.Cleared {
			t.Fatalf("esperava evento Cleared, veio %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("não recebeu evento Cleared")
	}
	backlog, _, _, _, cancel2 := m.SubscribeTraffic("col-1", 0)
	defer cancel2()
	if len(backlog) != 0 {
		t.Fatalf("backlog após limpar = %d, queria 0", len(backlog))
	}
}

func TestInspectionResetsWhenAfterExceedsLastSeq(t *testing.T) {
	t.Parallel()
	r := newInspectionRegistry()
	r.record("c1", dommock.MockTrafficEntry{Method: http.MethodGet, Path: "/a", Status: 200, Outcome: dommock.MockOutcomeMock})
	backlog, _, reset, _, cancel := r.subscribe("c1", 999)
	defer cancel()
	if !reset {
		t.Fatal("esperava reset=true quando after > ultimo seq")
	}
	if len(backlog) != 1 {
		t.Fatalf("backlog = %d, queria 1", len(backlog))
	}
}

func TestReadBodyPrefixPreservesFullContent(t *testing.T) {
	t.Parallel()
	large := strings.Repeat("a", 200)
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(large))
	prefix, truncated := readBodyPrefix(req, 50)
	if !truncated || len(prefix) != 50 {
		t.Fatalf("prefixo=%d truncado=%v, queria 50/true", len(prefix), truncated)
	}
	remaining, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(remaining) != large {
		t.Fatalf("corpo restaurado com %d bytes, queria %d", len(remaining), len(large))
	}
}

func compressGzip(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func compressZlib(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func compressFlate(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw, err := flate.NewWriter(&buf, flate.DefaultCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDecompressInspectionBody(t *testing.T) {
	t.Parallel()

	defaultJSON := []byte(`{"ok":true,"mensagem":"olá"}`)
	cases := []struct {
		name           string
		raw            []byte
		encoding       string
		limit          int
		inputTruncated bool
		wantText       string
		wantTruncated  bool
		wantPrefix     bool
	}{
		{
			name:     "gzip",
			raw:      compressGzip(t, defaultJSON),
			encoding: "gzip",
			limit:    1024,
			wantText: string(defaultJSON),
		},
		{
			name:     "x-gzip",
			raw:      compressGzip(t, defaultJSON),
			encoding: "x-gzip",
			limit:    1024,
			wantText: string(defaultJSON),
		},
		{
			name:     "deflate zlib",
			raw:      compressZlib(t, defaultJSON),
			encoding: "deflate",
			limit:    1024,
			wantText: string(defaultJSON),
		},
		{
			name:     "deflate cru",
			raw:      compressFlate(t, defaultJSON),
			encoding: "deflate",
			limit:    1024,
			wantText: string(defaultJSON),
		},
		{
			name:     "codificacoes empilhadas deflate depois gzip",
			raw:      compressGzip(t, compressZlib(t, defaultJSON)),
			encoding: "deflate, gzip",
			limit:    1024,
			wantText: string(defaultJSON),
		},
		{
			name:          "expansao acima do limite",
			raw:           compressGzip(t, bytes.Repeat([]byte("a"), 200)),
			encoding:      "gzip",
			limit:         50,
			wantText:      strings.Repeat("a", 50),
			wantTruncated: true,
		},
		{
			name:           "stream gzip cortado na entrada",
			raw:            compressGzip(t, bytes.Repeat([]byte("b"), 4096))[:40],
			encoding:       "gzip",
			limit:          4096,
			inputTruncated: true,
			wantTruncated:  true,
			wantPrefix:     true,
		},
		{
			name:     "corpo vazio com Content-Encoding gzip",
			raw:      nil,
			encoding: "gzip",
			limit:    1024,
			wantText: "",
		},
		{
			name:     "gzip corrompido volta como chegou",
			raw:      []byte("isto-nao-e-gzip"),
			encoding: "gzip",
			limit:    1024,
			wantText: "isto-nao-e-gzip",
		},
		{
			name:     "codificacao br nao suportada volta como chegou",
			raw:      []byte("bytes-br"),
			encoding: "br",
			limit:    1024,
			wantText: "bytes-br",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := http.Header{}
			if tc.encoding != "" {
				h.Set("Content-Encoding", tc.encoding)
			}
			got, trunc := decompressInspectionBody(tc.raw, h, tc.limit, tc.inputTruncated)
			if trunc != tc.wantTruncated {
				t.Fatalf("truncado = %v, queria %v", trunc, tc.wantTruncated)
			}
			if tc.wantPrefix {
				if len(got) == 0 || !strings.HasPrefix(strings.Repeat("b", len(got)), got) {
					t.Fatalf("prefixo descomprimido inesperado: %q", got)
				}
				return
			}
			if got != tc.wantText {
				t.Fatalf("texto = %q, queria %q", got, tc.wantText)
			}
		})
	}
}

func TestReadBodyPrefixDecompressesWithoutAlteringOriginalStream(t *testing.T) {
	t.Parallel()

	original := []byte(`{"evento":"teste","ok":true}`)
	compressed := compressGzip(t, original)
	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(compressed))
	req.Header.Set("Content-Encoding", "gzip")

	preview, trunc := readBodyPrefix(req, maxInspectionBodyBytes)
	if trunc {
		t.Fatalf("não esperava truncamento")
	}
	if preview != string(original) {
		t.Fatalf("preview = %q, queria %q", preview, string(original))
	}

	remaining, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(remaining, compressed) {
		t.Fatalf("r.Body foi alterado: recebeu %d bytes, queria %d", len(remaining), len(compressed))
	}
}
