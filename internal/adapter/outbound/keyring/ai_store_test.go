package keyring

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/domain/ai"
)

type fakeKeyring struct {
	mu       sync.Mutex
	data     map[string]string
	errGet   error
	errSet   error
	errDel   error
	getCalls int
	setCalls int
	delCalls int
}

func newFakeKeyring() *fakeKeyring {
	return &fakeKeyring{data: map[string]string{}}
}

func (c *fakeKeyring) entryKey(service, account string) string {
	return service + "\x00" + account
}

func (c *fakeKeyring) Get(_ context.Context, service, account string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.getCalls++
	if c.errGet != nil {
		return "", c.errGet
	}
	v, ok := c.data[c.entryKey(service, account)]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (c *fakeKeyring) Set(_ context.Context, service, account, secret string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setCalls++
	if c.errSet != nil {
		return c.errSet
	}
	c.data[c.entryKey(service, account)] = secret
	return nil
}

func (c *fakeKeyring) Delete(_ context.Context, service, account string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.delCalls++
	if c.errDel != nil {
		return c.errDel
	}
	k := c.entryKey(service, account)
	if _, ok := c.data[k]; !ok {
		return ErrNotFound
	}
	delete(c.data, k)
	return nil
}

func openTestSQLite(t *testing.T) *sqlite.Repository {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "resqui.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestProviderKeyStoreSavesInKeyringAndCleansSQLite(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st := openTestSQLite(t)
	kr := newFakeKeyring()

	// Simula chave legada gravada em texto claro no SQLite.
	const legacyKey = "sk-ant-api03-LEGADA-no-sqlite-0001"
	const newKey = "sk-ant-api03-NOVA-no-chaveiro-0002"
	if err := st.SaveAIProviderKey(ctx, ai.AIProviderAnthropic, legacyKey); err != nil {
		t.Fatal(err)
	}

	store := NewProviderKeyStore(kr, st, "banco-a", nil)
	// Antes de regravar, a leitura cai no SQLite legado.
	if got, err := store.ReadAIKey(ctx); err != nil || got != legacyKey {
		t.Fatalf("leitura legada = %q, %v; quer %q", got, err, legacyKey)
	}

	if err := store.SaveAIProviderKey(ctx, ai.AIProviderAnthropic, newKey); err != nil {
		t.Fatal(err)
	}
	if got, err := store.ReadAIProviderKey(ctx, ai.AIProviderAnthropic); err != nil || got != newKey {
		t.Fatalf("leitura do chaveiro = %q, %v; quer %q", got, err, newKey)
	}
	if got, err := st.ReadAIProviderKey(ctx, ai.AIProviderAnthropic); err != nil || got != "" {
		t.Fatalf("SQLite deveria ter sido limpo, mas tem %q (%v)", got, err)
	}
	if got, err := kr.Get(ctx, ServiceName, "banco-a:anthropic"); err != nil || got != newKey {
		t.Fatalf("chaveiro = %q, %v; quer %q", got, err, newKey)
	}
}

func TestProviderKeyStoreFallsBackWhenKeyringUnavailable(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st := openTestSQLite(t)
	kr := newFakeKeyring()
	kr.errSet = ErrUnavailable
	kr.errGet = ErrUnavailable
	kr.errDel = ErrUnavailable

	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	store := NewProviderKeyStore(kr, st, "banco-a", log)

	const secret = "sk-proj-FALLBACK-SEGREDO-9999"
	if err := store.SaveAIProviderKey(ctx, ai.AIProviderOpenAI, secret); err != nil {
		t.Fatal(err)
	}
	if got, err := st.ReadAIProviderKey(ctx, ai.AIProviderOpenAI); err != nil || got != secret {
		t.Fatalf("SQLite fallback = %q, %v; quer %q", got, err, secret)
	}
	if got, err := store.ReadAIProviderKey(ctx, ai.AIProviderOpenAI); err != nil || got != secret {
		t.Fatalf("ReadAIProviderKey fallback = %q, %v; quer %q", got, err, secret)
	}
	if err := store.DeleteAIProviderKey(ctx, ai.AIProviderOpenAI); err != nil {
		t.Fatal(err)
	}
	if got, err := st.ReadAIProviderKey(ctx, ai.AIProviderOpenAI); err != nil || got != "" {
		t.Fatalf("após Delete, SQLite deveria estar vazio, mas tem %q (%v)", got, err)
	}
	if strings.Contains(logs.String(), secret) {
		t.Fatalf("o segredo vazou no log: %s", logs.String())
	}
}

func TestProviderKeyStoreScopesByDatabase(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	stA := openTestSQLite(t)
	stB := openTestSQLite(t)
	kr := newFakeKeyring()

	storeA := NewProviderKeyStore(kr, stA, "banco-a", nil)
	storeB := NewProviderKeyStore(kr, stB, "banco-b", nil)

	if err := storeA.SaveAIProviderKey(ctx, ai.AIProviderOpenAI, "sk-proj-BANCO-A-0001"); err != nil {
		t.Fatal(err)
	}
	if err := storeB.SaveAIProviderKey(ctx, ai.AIProviderOpenAI, "sk-proj-BANCO-B-0002"); err != nil {
		t.Fatal(err)
	}
	if err := storeA.DeleteAIProviderKey(ctx, ai.AIProviderOpenAI); err != nil {
		t.Fatal(err)
	}
	if got, err := storeA.ReadAIProviderKey(ctx, ai.AIProviderOpenAI); err != nil || got != "" {
		t.Fatalf("banco-a após delete = %q, %v", got, err)
	}
	if got, err := storeB.ReadAIProviderKey(ctx, ai.AIProviderOpenAI); err != nil || got != "sk-proj-BANCO-B-0002" {
		t.Fatalf("banco-b não deveria ser afetado = %q, %v", got, err)
	}
}

func TestProviderKeyStoreUsesSQLiteDirectlyWithoutScope(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st := openTestSQLite(t)
	kr := newFakeKeyring()
	store := NewProviderKeyStore(kr, st, "", nil)

	const key = "token-lmstudio-sem-escopo-1234"
	if err := store.SaveAIProviderKey(ctx, ai.AIProviderLMStudio, key); err != nil {
		t.Fatal(err)
	}
	if got, err := store.ReadAIProviderKey(ctx, ai.AIProviderLMStudio); err != nil || got != key {
		t.Fatalf("Read = %q, %v; quer %q", got, err, key)
	}
	if kr.getCalls != 0 || kr.setCalls != 0 || kr.delCalls != 0 {
		t.Fatalf("sem escopo não deve tocar no chaveiro: get=%d set=%d del=%d", kr.getCalls, kr.setCalls, kr.delCalls)
	}
}

func TestProviderKeyStoreValidatesProviderAndKey(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st := openTestSQLite(t)
	kr := newFakeKeyring()
	store := NewProviderKeyStore(kr, st, "banco-a", nil)

	if err := store.SaveAIProviderKey(ctx, ai.AIProviderOllama, "qualquer-coisa"); err == nil {
		t.Error("aceitou salvar chave para ollama")
	}
	if err := store.SaveAIProviderKey(ctx, "desconhecido", "sk-1234567890"); err == nil {
		t.Error("aceitou provedor desconhecido")
	}
	const invalidKey = "chave com espaço SECRETA"
	if err := store.SaveAIProviderKey(ctx, ai.AIProviderOpenAI, invalidKey); err == nil || strings.Contains(err.Error(), "SECRETA") {
		t.Errorf("erro inválido para chave com espaço: %v", err)
	}
	if err := store.DeleteAIProviderKey(ctx, ai.AIProviderOllama); err == nil {
		t.Error("aceitou apagar chave de ollama")
	}
	if got, err := store.ReadAIProviderKey(ctx, ai.AIProviderOllama); err != nil || got != "" {
		t.Errorf("ollama deveria retornar vazio: %q, %v", got, err)
	}
	if kr.setCalls != 0 || kr.delCalls != 0 {
		t.Errorf("validação inválida tocou no chaveiro: set=%d del=%d", kr.setCalls, kr.delCalls)
	}
}

func TestProviderKeyStoreDeleteRemovesFromBoth(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st := openTestSQLite(t)
	kr := newFakeKeyring()
	store := NewProviderKeyStore(kr, st, "banco-a", nil)

	if err := kr.Set(ctx, ServiceName, "banco-a:lmstudio", "tok-chaveiro-1"); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveAIProviderKey(ctx, ai.AIProviderLMStudio, "tok-sqlite-2"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteAIProviderKey(ctx, ai.AIProviderLMStudio); err != nil {
		t.Fatal(err)
	}
	if _, err := kr.Get(ctx, ServiceName, "banco-a:lmstudio"); !errors.Is(err, ErrNotFound) {
		t.Errorf("chaveiro deveria estar vazio: %v", err)
	}
	if got, err := st.ReadAIProviderKey(ctx, ai.AIProviderLMStudio); err != nil || got != "" {
		t.Errorf("SQLite deveria estar vazio: %q, %v", got, err)
	}
}

func TestProviderKeyStoreConcurrency(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st := openTestSQLite(t)
	kr := newFakeKeyring()
	store := NewProviderKeyStore(kr, st, "banco-race", nil)

	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			key := "sk-proj-CONCORRENTE-0000" + string(rune('a'+n))
			_ = store.SaveAIProviderKey(ctx, ai.AIProviderOpenAI, key)
			_, _ = store.ReadAIProviderKey(ctx, ai.AIProviderOpenAI)
			if n%2 == 0 {
				_ = store.DeleteAIProviderKey(ctx, ai.AIProviderOpenAI)
			}
		}(i)
	}
	wg.Wait()
}
