package instances

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRegisterListAndCleanup(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "instancias")
	ws := filepath.Join(t.TempDir(), "proj-a")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}

	cleanup, err := Register(dir, Record{
		PID:        os.Getpid(),
		Addr:       "127.0.0.1:50001",
		Token:      "segredo-abc",
		Kind:       KindVSCode,
		Workspaces: []string{ws, ws},
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	// Grava um registro com PID inexistente para validar a limpeza automática.
	dead := Record{ID: "pid-999999", PID: 999999, Addr: "127.0.0.1:50002", Kind: KindVSCode}
	rawDead, _ := json.Marshal(dead)
	deadPath := filepath.Join(dir, "pid-999999.json")
	if err := os.WriteFile(deadPath, rawDead, 0o600); err != nil {
		t.Fatal(err)
	}

	alive := List(dir)
	if len(alive) != 1 {
		t.Fatalf("esperava 1 instância viva, obteve %d: %+v", len(alive), alive)
	}
	if alive[0].Token != "segredo-abc" || len(alive[0].Workspaces) != 1 {
		t.Errorf("registro inesperado: %+v", alive[0])
	}
	if _, err := os.Stat(deadPath); !os.IsNotExist(err) {
		t.Errorf("registro de PID morto deveria ter sido removido")
	}

	cleanup()
	cleanup() // idempotente
	if got := List(dir); len(got) != 0 {
		t.Errorf("esperava 0 instâncias após remover, obteve %+v", got)
	}
}

func TestMatchWorkspaceAndOrder(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	app := filepath.Join(base, "app")
	appSub := filepath.Join(app, "services", "api")
	app2 := filepath.Join(base, "app2")
	for _, d := range []string{appSub, app2} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	records := []Record{
		{ID: "pid-1", PID: 1, Kind: KindVSCode, Addr: "127.0.0.1:1001", Workspaces: []string{app}},
		{ID: "pid-2", PID: 2, Kind: KindVSCode, Addr: "127.0.0.1:1002", Workspaces: []string{appSub}},
		{ID: "pid-3", PID: 3, Kind: KindDesktop, Addr: "127.0.0.1:7378"},
	}

	// Subpasta mais específica vence.
	rec, ok := MatchWorkspace(records, filepath.Join(appSub, "cmd"))
	if !ok || rec.ID != "pid-2" {
		t.Fatalf("subpasta = (%v, %q), quer pid-2", ok, rec.ID)
	}
	rec, ok = MatchWorkspace(records, app)
	if !ok || rec.ID != "pid-1" {
		t.Fatalf("raiz = (%v, %q), quer pid-1", ok, rec.ID)
	}
	// Prefixo parcial (/app vs /app2) não deve casar.
	if _, ok := MatchWorkspace(records, app2); ok {
		t.Fatalf("app2 não deveria casar com app")
	}
	if d, ok := DefaultDesktop(records); !ok || d.ID != "pid-3" {
		t.Fatalf("DefaultDesktop = (%v, %q), quer pid-3", ok, d.ID)
	}
	if f, ok := FindByID(records, "pid-1"); !ok || f.Addr != "127.0.0.1:1001" {
		t.Fatalf("FindByID = (%v, %+v)", ok, f)
	}
}
