package sqlite

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/ai"
)

// Testes dos provedores de IA no banco; todas as chaves são fictícias.

// Garante migração de schema anterior preservando modelo, esforço e chave da Anthropic.
func TestDatabaseWithAnthropicKeyMigratesWithoutLoss(t *testing.T) {
	ctx := t.Context()
	prevSchema, err := os.ReadFile(filepath.Join("testdata", "schema_antes_dos_provedores.sql"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "anterior.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(prevSchema)); err != nil {
		t.Fatalf("aplicar schema anterior: %v", err)
	}
	const (
		when = "2026-12-01T00:00:00Z"
		key  = "sk-ant-api03-INVENTADA-de-antes-dos-provedores-1a2b"
	)
	if _, err := db.Exec(`
		INSERT INTO ai_settings (id, model, effort, updated_at) VALUES (1, 'claude-sonnet-5-5', 'high', ?1);
		INSERT INTO ai_credentials (id, api_key, updated_at) VALUES (1, ?2, ?1);
		INSERT INTO collections (id, name, created_at, updated_at) VALUES ('c1', 'API', ?1, ?1);
	`, when, key); err != nil {
		t.Fatalf("semear banco anterior: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	expected := map[string][]string{
		"ai_settings":      {"id", "model", "effort", "updated_at", "provider"},
		"ai_credentials":   {"id", "api_key", "updated_at"},
		"ai_providers":     {"provider", "model", "effort", "base_url", "updated_at"},
		"ai_provider_keys": {"provider", "api_key", "updated_at"},
	}
	for i := range 2 {
		st, err := Open(path)
		if err != nil {
			t.Fatalf("abrir (vez %d): %v", i+1, err)
		}
		for table, cols := range expected {
			has, err := st.columnsOf(ctx, table)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range cols {
				if !slices.Contains(has, c) {
					t.Errorf("vez %d: %s sem a coluna %s (tem %v)", i+1, table, c, has)
				}
			}
		}
		if p, err := st.GetActiveAIProvider(ctx); err != nil || p != ai.AIProviderAnthropic {
			t.Errorf("vez %d: provedor ativo = %q, %v", i+1, p, err)
		}
		if cfg, err := st.GetActiveAISettings(ctx); err != nil ||
			cfg != (ai.AIProviderSettings{Provider: "anthropic", Model: "claude-sonnet-5-5", Effort: "high"}) {
			t.Errorf("vez %d: configuração ativa = %+v, %v", i+1, cfg, err)
		}
		if aiCfg, err := st.GetAISettings(ctx); err != nil || aiCfg != (ai.AISettings{Model: "claude-sonnet-5-5", Effort: "high"}) {
			t.Errorf("vez %d: configuração da Anthropic = %+v, %v", i+1, aiCfg, err)
		}
		for _, read := range []func(context.Context) (string, error){
			st.ReadAIKey,
			func(ctx context.Context) (string, error) {
				return st.ReadAIProviderKey(ctx, ai.AIProviderAnthropic)
			},
		} {
			if got, err := read(ctx); err != nil || got != key {
				t.Errorf("vez %d: chave da Anthropic = %q, %v", i+1, got, err)
			}
		}
		// Os outros provedores começam nos padrões, sem chave.
		for _, p := range []string{ai.AIProviderOpenAI, ai.AIProviderLMStudio, ai.AIProviderOllama} {
			if cfg, err := st.GetAIProviderSettings(ctx, p); err != nil || cfg != ai.DefaultAIProviderSettings(p) {
				t.Errorf("vez %d: %s = %+v, %v", i+1, p, cfg, err)
			}
			if got, err := st.ReadAIProviderKey(ctx, p); err != nil || got != "" {
				t.Errorf("vez %d: chave de %s = %q, %v", i+1, p, got, err)
			}
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSwitchingProviderDoesNotAffectAnthropic(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	// Sem linha nenhuma, trocar cria a linha com os padrões da Anthropic.
	if err := st.SetActiveAIProvider(ctx, ai.AIProviderOllama); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := st.GetAISettings(ctx); cfg != ai.DefaultAISettings() {
		t.Errorf("Anthropic depois de trocar = %+v", cfg)
	}
	if _, err := st.SaveAISettings(ctx, ai.AISettings{Model: "claude-haiku-5-5", Effort: "low"}); err != nil {
		t.Fatal(err)
	}
	if p, _ := st.GetActiveAIProvider(ctx); p != ai.AIProviderOllama {
		t.Errorf("SaveAISettings trocou o provedor ativo: %q", p)
	}
	if err := st.SetActiveAIProvider(ctx, ai.AIProviderOpenAI); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := st.GetAISettings(ctx); cfg != (ai.AISettings{Model: "claude-haiku-5-5", Effort: "low"}) {
		t.Errorf("trocar de provedor mexeu na Anthropic: %+v", cfg)
	}
	if cfg, err := st.GetActiveAISettings(ctx); err != nil || cfg != ai.DefaultAIProviderSettings(ai.AIProviderOpenAI) {
		t.Errorf("ativo = %+v, %v", cfg, err)
	}
	if err := st.SetActiveAIProvider(ctx, "mistral"); err == nil {
		t.Error("provedor desconhecido virou o ativo")
	}
	// Um valor que este binário não conhece (gravado por uma versão futura)
	// vale a Anthropic.
	if _, err := st.db.ExecContext(ctx, `UPDATE ai_settings SET provider = 'mistral'`); err != nil {
		t.Fatal(err)
	}
	if p, err := st.GetActiveAIProvider(ctx); err != nil || p != ai.AIProviderAnthropic {
		t.Errorf("provedor desconhecido no banco = %q, %v", p, err)
	}
}

func TestSettingsByProvider(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	want := map[string]ai.AIProviderSettings{
		"anthropic": {Provider: "anthropic", Model: "claude-sonnet-5-5", Effort: "high"},
		"openai":    {Provider: "openai", Model: "gpt-6.3-astra", Effort: "low"},
		"gemini":    {Provider: "gemini", Model: "gemini-3.8-flash", Effort: "high"},
		"lmstudio":  {Provider: "lmstudio", Model: "google/gemma-4-e2b@4bit", BaseURL: "http://localhost:1235"},
		"ollama":    {Provider: "ollama", Model: "qwen3:0.6b", BaseURL: "http://[::1]:11434"},
	}
	for _, p := range ai.AIProviders() {
		got, removed, err := st.SaveAIProviderSettings(ctx, want[p])
		if err != nil || got != want[p] || removed {
			t.Fatalf("%s: gravar = %+v, %v, %v", p, got, removed, err)
		}
	}
	for _, p := range ai.AIProviders() {
		if got, err := st.GetAIProviderSettings(ctx, p); err != nil || got != want[p] {
			t.Errorf("%s: lido = %+v, %v", p, got, err)
		}
	}
	if cfg, _ := st.GetAISettings(ctx); cfg != (ai.AISettings{Model: "claude-sonnet-5-5", Effort: "high"}) {
		t.Errorf("a Anthropic não foi para ai_settings: %+v", cfg)
	}
	// Endereço vazio num local é o padrão; fora da forma é recusado sem
	// mexer no que estava.
	if got, _, err := st.SaveAIProviderSettings(ctx, ai.AIProviderSettings{Provider: "ollama", Model: "qwen3:0.6b"}); err != nil || got.BaseURL != ai.DefaultOllamaBaseURL {
		t.Errorf("endereço vazio = %+v, %v", got, err)
	}
	for _, bad := range []ai.AIProviderSettings{
		{Provider: "ollama", Model: "qwen3:0.6b", BaseURL: "http://192.168.0.10:11434"},
		{Provider: "lmstudio", Model: "x", Effort: "high", BaseURL: "http://127.0.0.1:1234"},
		{Provider: "openai", Model: "gpt-6.2-sol", Effort: "medium", BaseURL: "http://127.0.0.1:1"},
		{Provider: "mistral", Model: "m"},
	} {
		if _, _, err := st.SaveAIProviderSettings(ctx, bad); err == nil {
			t.Errorf("%+v foi gravado", bad)
		}
	}
	if got, _ := st.GetAIProviderSettings(ctx, "lmstudio"); got != want["lmstudio"] {
		t.Errorf("a recusa mexeu no LM Studio: %+v", got)
	}
	if _, err := st.GetAIProviderSettings(ctx, "mistral"); err == nil {
		t.Error("configuração de provedor desconhecido")
	}
}

func TestKeysByProviderAreIndependent(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	keys := map[string]string{
		"anthropic": "sk-ant-api03-INVENTADA-anthropic-0001",
		"openai":    "sk-proj-INVENTADA-openai-0002",
		"gemini":    "AIzaSyINVENTADA-gemini-0004-abcdef",
		"lmstudio":  "token-INVENTADO-lmstudio-0003",
	}
	for p, k := range keys {
		if err := st.SaveAIProviderKey(ctx, p, k); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	if got, _ := st.ReadAIKey(ctx); got != keys["anthropic"] {
		t.Errorf("a da Anthropic não foi para ai_credentials: %q", got)
	}
	if err := st.SaveAIProviderKey(ctx, ai.AIProviderOllama, "qualquer-coisa-inventada"); err == nil {
		t.Error("chave do Ollama gravada")
	}
	if err := st.DeleteAIProviderKey(ctx, ai.AIProviderOllama); err == nil {
		t.Error("apagar a chave do Ollama não foi recusado")
	}
	if got, err := st.ReadAIProviderKey(ctx, ai.AIProviderOllama); err != nil || got != "" {
		t.Errorf("chave do Ollama = %q, %v", got, err)
	}
	if err := st.SaveAIProviderKey(ctx, "mistral", "x-inventada-0000"); err == nil {
		t.Error("chave de provedor desconhecido gravada")
	}
	// Chave fora da forma: recusada sem repetir o valor, e a anterior fica.
	if err := st.SaveAIProviderKey(ctx, "openai", "chave com espaço INVENTADA"); err == nil || strings.Contains(err.Error(), "INVENTADA") {
		t.Errorf("recusa = %v", err)
	}
	if err := st.DeleteAIProviderKey(ctx, "openai"); err != nil {
		t.Fatal(err)
	}
	for p, k := range keys {
		got, err := st.ReadAIProviderKey(ctx, p)
		want := k
		if p == "openai" {
			want = ""
		}
		if err != nil || got != want {
			t.Errorf("%s depois de apagar a da OpenAI = %q, %v", p, got, err)
		}
	}
	// Apagar de novo não é erro.
	if err := st.DeleteAIProviderKey(ctx, "openai"); err != nil {
		t.Errorf("apagar sem chave = %v", err)
	}
}

// Trocar o endereço do LM Studio apaga o token salvo para não enviá-lo a outro servidor.
func TestChangingLMStudioBaseURLDeletesToken(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	const token = "token-INVENTADO-do-lmstudio-para-o-endereco"
	if err := st.SaveAIProviderKey(ctx, "lmstudio", token); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveAIProviderKey(ctx, "openai", "sk-proj-INVENTADA-fica"); err != nil {
		t.Fatal(err)
	}
	// O endereço padrão gravado explicitamente não é troca.
	cfg := ai.AIProviderSettings{Provider: "lmstudio", Model: "google/gemma-4-e2b", BaseURL: ai.DefaultLMStudioBaseURL}
	if _, removed, err := st.SaveAIProviderSettings(ctx, cfg); err != nil || removed {
		t.Fatalf("mesmo endereço = %v, %v", removed, err)
	}
	if got, _ := st.ReadAIProviderKey(ctx, "lmstudio"); got != token {
		t.Fatalf("o token sumiu sem troca de endereço: %q", got)
	}
	cfg.BaseURL = "http://127.0.0.1:1235"
	if _, removed, err := st.SaveAIProviderSettings(ctx, cfg); err != nil || !removed {
		t.Fatalf("troca de endereço = %v, %v", removed, err)
	}
	if got, _ := st.ReadAIProviderKey(ctx, "lmstudio"); got != "" {
		t.Errorf("o token seguiu para o endereço novo: %q", got)
	}
	if got, _ := st.ReadAIProviderKey(ctx, "openai"); got != "sk-proj-INVENTADA-fica" {
		t.Errorf("a chave da OpenAI sumiu: %q", got)
	}
	// Trocar de novo, sem token, não diz que apagou.
	cfg.BaseURL = "http://localhost:1235"
	if _, removed, err := st.SaveAIProviderSettings(ctx, cfg); err != nil || removed {
		t.Errorf("troca sem token = %v, %v", removed, err)
	}
	if got, _ := st.GetAIProviderSettings(ctx, "lmstudio"); got != cfg {
		t.Errorf("configuração = %+v", got)
	}
}

// Apagar/trocar chave ou endereço do LM Studio zera bytes no banco e WAL,
// restaurando secure_delete ao valor anterior.
func TestDeletingProviderKeyScrubsFileBytes(t *testing.T) {
	cases := []struct {
		name, provider string
		mutate         func(context.Context, *Repository) error
	}{
		{"openai removida", "openai", func(ctx context.Context, s *Repository) error { return s.DeleteAIProviderKey(ctx, "openai") }},
		{"openai trocada", "openai", func(ctx context.Context, s *Repository) error {
			return s.SaveAIProviderKey(ctx, "openai", "sk-proj-OUTRA-inventada-de-tamanho-diferente-00000")
		}},
		{"lmstudio removido", "lmstudio", func(ctx context.Context, s *Repository) error { return s.DeleteAIProviderKey(ctx, "lmstudio") }},
		{"lmstudio com endereço trocado", "lmstudio", func(ctx context.Context, s *Repository) error {
			_, removed, err := s.SaveAIProviderSettings(ctx, ai.AIProviderSettings{Provider: "lmstudio", BaseURL: "http://127.0.0.1:1299"})
			if err == nil && !removed {
				t.Error("a troca de endereço não apagou o token")
			}
			return err
		}},
	}
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			dir := t.TempDir()
			s, err := Open(filepath.Join(dir, "resqui.db"))
			if err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			// Outras escritas antes e depois, para a chave não ficar sozinha
			// numa página que só ela usa.
			if _, _, err := s.SaveAIProviderSettings(ctx, ai.DefaultAIProviderSettings(ai.AIProviderOpenAI)); err != nil {
				t.Fatal(err)
			}
			key := "INVENTADA-PARA-O-TESTE-DO-ARQUIVO-" + strings.ReplaceAll(cs.name, " ", "-") + "-9z8y7x"
			if err := s.SaveAIProviderKey(ctx, cs.provider, key); err != nil {
				t.Fatal(err)
			}
			if err := cs.mutate(ctx, s); err != nil {
				t.Fatal(err)
			}
			if _, _, err := s.SaveAIProviderSettings(ctx, ai.DefaultAIProviderSettings(ai.AIProviderOllama)); err != nil {
				t.Fatal(err)
			}
			find := func() []string {
				var where []string
				for _, name := range []string{"resqui.db", "resqui.db-wal"} {
					b, err := os.ReadFile(filepath.Join(dir, name))
					if err == nil && strings.Contains(string(b), key[10:]) {
						where = append(where, name)
					}
				}
				return where
			}
			if where := find(); len(where) > 0 {
				t.Errorf("com o banco aberto, a chave antiga está em %v", where)
			}
			var secure int
			if err := s.db.QueryRowContext(ctx, `PRAGMA secure_delete`).Scan(&secure); err != nil || secure != 0 {
				t.Errorf("secure_delete depois = %d, %v", secure, err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if where := find(); len(where) > 0 {
				t.Errorf("com o banco fechado, a chave antiga está em %v", where)
			}
		})
	}
}
