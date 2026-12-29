package mcpsetup

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	dommcp "github.com/lasfh/resqui/internal/domain/mcpsetup"
)

func newTestStore(t *testing.T, managed bool) (*Store, string, string) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	cfg := filepath.Join(t.TempDir(), "config")
	s := New(Options{
		Executable:    "/opt/resqui/resqui",
		Addr:          "127.0.0.1:7378",
		DBPath:        "/dados/resqui.db",
		DefaultAddr:   "127.0.0.1:7378",
		DefaultDBPath: "/dados/resqui.db",
		Managed:       managed,
		HomeDir:       home,
		ConfigDir:     cfg,
		GOOS:          "darwin",
	})
	return s, home, cfg
}

func findClient(t *testing.T, st dommcp.Status, id string) dommcp.ClientStatus {
	t.Helper()
	for _, c := range st.Clients {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("cliente %q não encontrado em %+v", id, st.Clients)
	return dommcp.ClientStatus{}
}

func TestStoreInspectInstallUninstall(t *testing.T) {
	t.Parallel()

	t.Run("diretorio vazio lista clientes sem deteccao", func(t *testing.T) {
		t.Parallel()
		s, _, _ := newTestStore(t, false)
		st, err := s.Inspect(t.Context())
		if err != nil {
			t.Fatalf("Inspect: %v", err)
		}
		if !st.Available || st.Command != "/opt/resqui/resqui" || !slices.Equal(st.Args, []string{"mcp"}) || !slices.Equal(st.ReadOnlyArgs, []string{"mcp", "-read-only"}) {
			t.Fatalf("status inesperado: %+v", st)
		}
		if len(st.Clients) != 7 {
			t.Fatalf("esperados 7 clientes, obteve %d", len(st.Clients))
		}
		for _, c := range st.Clients {
			if c.Detected || c.Configured {
				t.Errorf("cliente %q deveria estar limpo: %+v", c.ID, c)
			}
		}
	})

	t.Run("instala preservando outros servidores e chaves, atualiza e remove", func(t *testing.T) {
		t.Parallel()
		s, home, _ := newTestStore(t, false)
		cursorPath := filepath.Join(home, ".cursor", "mcp.json")
		if err := os.MkdirAll(filepath.Dir(cursorPath), 0o755); err != nil {
			t.Fatal(err)
		}
		initial := `{
  "outraChave": true,
  "mcpServers": {
    "github": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-github"]
    }
  }
}`
		if err := os.WriteFile(cursorPath, []byte(initial), 0o600); err != nil {
			t.Fatal(err)
		}

		st, err := s.Install(t.Context(), dommcp.ClientCursor, false)
		if err != nil {
			t.Fatalf("Install: %v", err)
		}
		cur := findClient(t, st, dommcp.ClientCursor)
		if !cur.Detected || !cur.Configured || cur.ReadOnly || cur.Outdated {
			t.Fatalf("estado inesperado após Install: %+v", cur)
		}

		// Atualiza para somente leitura.
		st, err = s.Install(t.Context(), dommcp.ClientCursor, true)
		if err != nil {
			t.Fatalf("Install readOnly: %v", err)
		}
		cur = findClient(t, st, dommcp.ClientCursor)
		if !cur.Configured || !cur.ReadOnly || cur.Outdated {
			t.Fatalf("estado inesperado após Install readOnly: %+v", cur)
		}

		// Confere preservação de outraChave e github.
		var doc map[string]any
		raw, err := os.ReadFile(cursorPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		if doc["outraChave"] != true {
			t.Errorf("outraChave perdida: %+v", doc)
		}
		servers := doc["mcpServers"].(map[string]any)
		if _, ok := servers["github"]; !ok {
			t.Errorf("servidor github perdido: %+v", servers)
		}
		resqui := servers["resqui"].(map[string]any)
		if resqui["command"] != "/opt/resqui/resqui" {
			t.Errorf("command inesperado: %+v", resqui)
		}

		// Remove apenas resqui.
		st, err = s.Uninstall(t.Context(), dommcp.ClientCursor)
		if err != nil {
			t.Fatalf("Uninstall: %v", err)
		}
		cur = findClient(t, st, dommcp.ClientCursor)
		if cur.Configured {
			t.Errorf("resqui ainda consta configurado: %+v", cur)
		}
		raw, _ = os.ReadFile(cursorPath)
		doc = nil
		_ = json.Unmarshal(raw, &doc)
		servers = doc["mcpServers"].(map[string]any)
		if _, ok := servers["resqui"]; ok {
			t.Errorf("resqui não foi removido")
		}
		if _, ok := servers["github"]; !ok {
			t.Errorf("github não deveria ter sido removido")
		}
	})

	t.Run("vscode usa chave servers e type stdio", func(t *testing.T) {
		t.Parallel()
		s, _, cfg := newTestStore(t, false)
		st, err := s.Install(t.Context(), dommcp.ClientVSCode, false)
		if err != nil {
			t.Fatalf("Install vscode: %v", err)
		}
		vs := findClient(t, st, dommcp.ClientVSCode)
		if !vs.Configured || vs.Outdated {
			t.Fatalf("estado inesperado vscode: %+v", vs)
		}
		raw, err := os.ReadFile(filepath.Join(cfg, "Code", "User", "mcp.json"))
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		servers := doc["servers"].(map[string]any)
		entry := servers["resqui"].(map[string]any)
		if entry["type"] != "stdio" {
			t.Errorf("type = %v, quer stdio", entry["type"])
		}
	})

	t.Run("detecta entrada desatualizada e preserva JSON malformado", func(t *testing.T) {
		t.Parallel()
		s, home, _ := newTestStore(t, false)
		geminiPath := filepath.Join(home, ".gemini", "settings.json")
		if err := os.MkdirAll(filepath.Dir(geminiPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(geminiPath, []byte(`{"mcpServers":{"resqui":{"command":"/antigo/resqui","args":["mcp"]}}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		st, _ := s.Inspect(t.Context())
		gc := findClient(t, st, dommcp.ClientGeminiCLI)
		if !gc.Configured || !gc.Outdated {
			t.Fatalf("esperava desatualizado, obteve %+v", gc)
		}

		// JSON inválido nunca é sobrescrito.
		corrupted := `{ "mcpServers": { /* comentario */ }`
		if err := os.WriteFile(geminiPath, []byte(corrupted), 0o600); err != nil {
			t.Fatal(err)
		}
		st, _ = s.Inspect(t.Context())
		gc = findClient(t, st, dommcp.ClientGeminiCLI)
		if gc.ParseError == "" {
			t.Fatalf("esperava ParseError preenchido: %+v", gc)
		}
		if _, err := s.Install(t.Context(), dommcp.ClientGeminiCLI, false); !errors.Is(err, dommcp.ErrMalformedConfig) {
			t.Fatalf("Install em JSON inválido = %v, quer ErrMalformedConfig", err)
		}
		after, _ := os.ReadFile(geminiPath)
		if string(after) != corrupted {
			t.Fatalf("arquivo inválido foi modificado: %q", after)
		}
	})

	t.Run("modo gerenciado nao inclui addr nem db nos argumentos e uninstall sem arquivo e idempotente", func(t *testing.T) {
		t.Parallel()
		s := New(Options{
			Executable:    "/opt/resqui/resqui",
			Addr:          "127.0.0.1:54321",
			DBPath:        "/tmp/workspace.db",
			DefaultAddr:   "127.0.0.1:7378",
			DefaultDBPath: "/dados/resqui.db",
			Managed:       true,
			HomeDir:       filepath.Join(t.TempDir(), "home"),
			ConfigDir:     filepath.Join(t.TempDir(), "cfg"),
		})
		st, err := s.Uninstall(t.Context(), dommcp.ClientAntigravity)
		if err != nil {
			t.Fatalf("Uninstall sem arquivo: %v", err)
		}
		if !slices.Equal(st.Args, []string{"mcp"}) || !slices.Equal(st.ReadOnlyArgs, []string{"mcp", "-read-only"}) {
			t.Errorf("modo gerenciado não deveria gravar addr/db: args=%v ro=%v", st.Args, st.ReadOnlyArgs)
		}
	})
}
