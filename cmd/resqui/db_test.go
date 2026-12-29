package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
)

func TestPathDatabaseID(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dir, "resqui.db")

	before, err := pathDatabaseID(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(before) {
		t.Fatalf("id = %q, queria 16 hex", before)
	}
	sum := sha256.Sum256([]byte(dbPath))
	if before != hex.EncodeToString(sum[:8]) {
		t.Errorf("id = %q, não é o começo do sha256 do caminho", before)
	}

	if err := os.WriteFile(dbPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	after, _ := pathDatabaseID(dbPath)
	if after != before {
		t.Errorf("o id mudou ao criar o arquivo: %q → %q", before, after)
	}

	link := filepath.Join(t.TempDir(), "atalho.db")
	if err := os.Symlink(dbPath, link); err != nil {
		t.Skipf("sem link simbólico aqui: %v", err)
	}
	if viaLink, _ := pathDatabaseID(link); viaLink != before {
		t.Errorf("pelo link = %q, pelo arquivo = %q", viaLink, before)
	}
	linkDir := filepath.Join(t.TempDir(), "pasta")
	if err := os.Symlink(dir, linkDir); err != nil {
		t.Fatal(err)
	}
	if viaDir, _ := pathDatabaseID(filepath.Join(linkDir, "resqui.db")); viaDir != before {
		t.Errorf("pela pasta com link = %q, pelo arquivo = %q", viaDir, before)
	}

	t.Chdir(dir)
	if rel, _ := pathDatabaseID("resqui.db"); rel != before {
		t.Errorf("pelo caminho relativo = %q, pelo absoluto = %q", rel, before)
	}
	if other, _ := pathDatabaseID(filepath.Join(dir, "outro.db")); other == before {
		t.Error("outro banco deu o mesmo id")
	}
}

// Garante que o id vem do próprio banco, mantendo-se igual em caminhos com caixa
// diferente no mesmo arquivo (ex.: APFS no macOS).
func TestDatabaseIDComesFromFile(t *testing.T) {
	ctx := t.Context()
	log := slog.New(slog.DiscardHandler)
	dir := t.TempDir()
	upper := filepath.Join(dir, "Banco.db")
	st, err := sqlite.Open(upper)
	if err != nil {
		t.Fatal(err)
	}
	id := databaseID(ctx, st, upper, log)
	st.Close()
	if !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(id) {
		t.Fatalf("id = %q; queria 16 hex", id)
	}
	viaPath, _ := pathDatabaseID(upper)
	if id == viaPath {
		t.Fatalf("o id %q ainda é o hash do caminho", id)
	}

	lower := filepath.Join(dir, "banco.db")
	if a, errA := os.Stat(upper); errA == nil {
		if b, errB := os.Stat(lower); errB == nil && os.SameFile(a, b) {
			st, err := sqlite.Open(lower)
			if err != nil {
				t.Fatal(err)
			}
			if otherCase := databaseID(ctx, st, lower, log); otherCase != id {
				t.Errorf("o mesmo arquivo com outra caixa deu %q; com a primeira, %q", otherCase, id)
			}
			st.Close()
			if a, b := mustID(t, upper), mustID(t, lower); a == b {
				t.Logf("(o hash do caminho também coincidiu aqui: %q)", a)
			}
		} else {
			t.Logf("sistema de arquivos com distinção de caixa: %s é outro arquivo, sem o caso da caixa", lower)
		}
	}

	other := filepath.Join(t.TempDir(), "outro.db")
	st, err = sqlite.Open(other)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if otherID := databaseID(ctx, st, other, log); otherID == id {
		t.Fatalf("outro banco deu o mesmo id %q", id)
	}
}

func TestDatabaseIDFallsBackToPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "resqui.db")
	want, _ := pathDatabaseID(path)
	if got := databaseID(t.Context(), failingDatabaseIDReader{}, path, slog.New(slog.DiscardHandler)); got != want {
		t.Fatalf("reserva = %q, queria o do caminho %q", got, want)
	}
}

// Garante que o aviso de reserva propaga o contexto recebido para o handler de log.
func TestDatabaseIDWarnsWithContext(t *testing.T) {
	ctx := context.WithValue(t.Context(), contextKey{}, "o da subida")
	var h contextRecordingHandler
	databaseID(ctx, failingDatabaseIDReader{}, filepath.Join(t.TempDir(), "resqui.db"), slog.New(&h))
	if len(h.records) != 1 {
		t.Fatalf("%d registros no log, quer 1", len(h.records))
	}
	if r := h.records[0]; r.Level != slog.LevelWarn || r.Message != "não foi possível ler o id do banco; vale o do caminho do arquivo" {
		t.Errorf("registro = %s %q", r.Level, r.Message)
	}
	if got := h.contexts[0].Value(contextKey{}); got != "o da subida" {
		t.Errorf("o registro chegou com %v no contexto, quer o valor posto no de databaseID: não é o contexto recebido", got)
	}
}

type contextKey struct{}

// contextRecordingHandler captura registros e seus contextos para validar uso de *Context nos logs.
type contextRecordingHandler struct {
	records  []slog.Record
	contexts []context.Context
}

func (h *contextRecordingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *contextRecordingHandler) Handle(ctx context.Context, r slog.Record) error {
	h.records = append(h.records, r.Clone())
	h.contexts = append(h.contexts, ctx)
	return nil
}

func (h *contextRecordingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

func (h *contextRecordingHandler) WithGroup(string) slog.Handler { return h }

type failingDatabaseIDReader struct{}

func (failingDatabaseIDReader) DatabaseID(context.Context) (string, error) {
	return "", errors.New("banco fechado")
}

func mustID(t *testing.T, path string) string {
	t.Helper()
	id, err := pathDatabaseID(path)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
