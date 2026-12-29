package ai

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestNewServiceHasNoSideEffects(t *testing.T) {
	c := newFixture()
	if s := c.service(); s == nil {
		t.Fatal("NewService devolveu nil")
	}
	c.assertCalls(t)
	c.assertLog(t, 0)
	if n := c.slots.InFlight(); n != 0 {
		t.Errorf("%d vaga(s) ocupada(s) depois de montar o serviço", n)
	}
}

func operations(ctx context.Context, fromMCP bool) map[string]func(*Service) error {
	model := "claude-sonnet-5-5"
	chat := ai.AIChat{Entries: []ai.AIChatEntry{chatEntry("e1")}}
	return map[string]func(*Service) error{
		"Get": func(s *Service) error { _, err := s.Get(ctx, fromMCP); return err },
		"Update": func(s *Service) error {
			_, err := s.Update(ctx, ai.AISettingsUpdate{Model: &model}, fromMCP)
			return err
		},
		"SaveKey": func(s *Service) error {
			_, err := s.SaveKey(ctx, ai.AIKeyUpdate{APIKey: testKey}, fromMCP)
			return err
		},
		"DeleteKey":  func(s *Service) error { _, err := s.DeleteKey(ctx, "", fromMCP); return err },
		"ListModels": func(s *Service) error { _, err := s.ListModels(ctx, "", true, fromMCP); return err },
		"Test":       func(s *Service) error { _, err := s.Test(ctx, "", fromMCP); return err },
		"PreviewMockGeneration": func(s *Service) error {
			_, err := s.PreviewMockGeneration(ctx, "c1", defaultRequest(), fromMCP)
			return err
		},
		"GenerateMocks": func(s *Service) error {
			_, err := s.GenerateMocks(ctx, "c1", defaultRequest(), fromMCP, func(llm.Progress) {})
			return err
		},
		"GetServiceChat": func(s *Service) error { _, err := s.GetServiceChat(ctx, "s1", fromMCP); return err },
		"SaveServiceChat": func(s *Service) error {
			_, err := s.SaveServiceChat(ctx, "s1", chat, fromMCP)
			return err
		},
		"DeleteServiceChat": func(s *Service) error { return s.DeleteServiceChat(ctx, "s1", fromMCP) },
		"GetMockChat":       func(s *Service) error { _, err := s.GetMockChat(ctx, "m1", fromMCP); return err },
		"SaveMockChat": func(s *Service) error {
			_, err := s.SaveMockChat(ctx, "m1", chat, fromMCP)
			return err
		},
		"DeleteMockChat": func(s *Service) error { return s.DeleteMockChat(ctx, "m1", fromMCP) },
	}
}

const testKey = "sk-inventada-para-o-teste-0001"

func TestCheckClient(t *testing.T) {
	c := newFixture()
	s := c.service()
	assertFailure(t, s.CheckClient(t.Context(), true), apperr.Forbidden, "o cliente MCP não pode usar a integração com a IA")
	if err := s.CheckClient(t.Context(), false); err != nil {
		t.Errorf("a tela foi recusada: %v", err)
	}
	c.assertCalls(t)
}

func TestAllOperationsRejectMCPClient(t *testing.T) {
	if n := len(operations(t.Context(), false)); n != 14 {
		t.Fatalf("a lista tem %d operações, quer as 14 do serviço", n)
	}
	for name, call := range operations(t.Context(), true) {
		t.Run(name+" pelo MCP", func(t *testing.T) {
			c := newFixture()
			assertFailure(t, call(c.service()), apperr.Forbidden, "o cliente MCP não pode usar a integração com a IA")
			c.assertCalls(t)
			c.assertLog(t, 0)
			if n := c.slots.InFlight(); n != 0 {
				t.Errorf("%d vaga(s) ocupada(s)", n)
			}
		})
	}
	for name, call := range operations(t.Context(), false) {
		t.Run(name+" pela tela", func(t *testing.T) {
			c := newFixture()
			if err := call(c.service()); err != nil {
				t.Fatalf("a operação não valeu: %v", err)
			}
			if len(c.calls) == 0 {
				t.Error("a operação não chegou a dublê nenhum")
			}
		})
	}
}

func statusCalls(withClient bool) []string {
	calls := []string{"repo.GetActiveAIProvider"}
	for _, p := range ai.AIProviders() {
		calls = append(calls, "repo.GetAIProviderSettings "+p)
		if withClient {
			calls = append(calls, "cliente.Credential "+p, "cliente.Endpoint "+p)
		}
	}
	return calls
}

func thenStatus(before ...string) []string {
	return append(before, statusCalls(true)...)
}

func TestGet(t *testing.T) {
	credential := func(p string) ai.AICredential {
		return ai.AICredential{Source: ai.AICredentialSaved, Hint: "…" + p}
	}
	providers := []ai.AIProviderStatus{
		{ID: "anthropic", Model: "claude-opus-5-5", Effort: "medium", Endpoint: "anthropic.example", Destination: "internet",
			EffortSupported: true, TestEndpoint: true, KeyAllowed: true, KeyRequired: true, Credential: credential("anthropic")},
		{ID: "openai", Model: "gpt-6.2-sol", Effort: "medium", Endpoint: "openai.example", Destination: "internet",
			EffortSupported: true, TestEndpoint: true, KeyAllowed: true, KeyRequired: true, Credential: credential("openai")},
		{ID: "gemini", Model: "gemini-4-neon", Effort: "medium", Endpoint: "gemini.example", Destination: "internet",
			EffortSupported: true, TestEndpoint: true, KeyAllowed: true, KeyRequired: true, Credential: credential("gemini")},
		{ID: "lmstudio", BaseURL: "http://127.0.0.1:1234", Endpoint: "http://127.0.0.1:1234", Destination: "this-machine",
			Local: true, KeyAllowed: true, Credential: credential("lmstudio")},
		{ID: "ollama", Model: "qwen3:0.6b", BaseURL: "http://localhost:11500", Endpoint: "http://localhost:11500", Destination: "this-machine",
			Local: true, Credential: credential("ollama")},
	}

	t.Run("o ativo é de nuvem", func(t *testing.T) {
		c := newFixture()
		c.repo.settings["ollama"] = ai.AIProviderSettings{Provider: "ollama", Model: "qwen3:0.6b", BaseURL: "http://localhost:11500"}
		st, err := c.service().Get(t.Context(), false)
		if err != nil {
			t.Fatal(err)
		}
		want := ai.AIStatus{
			Provider: "anthropic", Credential: credential("anthropic"), Model: "claude-opus-5-5", Effort: "medium",
			TestEndpoint: true, Endpoint: "anthropic.example", Destination: "internet", EffortSupported: true,
			Providers: providers,
		}
		if !reflect.DeepEqual(st, want) {
			t.Errorf("configuração =\n  %+v\nquer\n  %+v", st, want)
		}
		c.assertCalls(t, statusCalls(true)...)
	})

	t.Run("o ativo é local", func(t *testing.T) {
		c := newFixture()
		c.repo.active = "ollama"
		c.repo.settings["ollama"] = ai.AIProviderSettings{Provider: "ollama", Model: "qwen3:0.6b", BaseURL: "http://localhost:11500"}
		st, err := c.service().Get(t.Context(), false)
		if err != nil {
			t.Fatal(err)
		}
		want := ai.AIStatus{
			Provider: "ollama", Credential: credential("ollama"), Model: "qwen3:0.6b",
			BaseURL: "http://localhost:11500", Endpoint: "http://localhost:11500", Destination: "this-machine", Local: true,
			Providers: providers,
		}
		if !reflect.DeepEqual(st, want) {
			t.Errorf("configuração =\n  %+v\nquer\n  %+v", st, want)
		}
	})
}

func TestGetWithoutAIClient(t *testing.T) {
	for locale, reason := range map[i18n.Locale]string{
		i18n.PtBR: "a integração com a IA não está disponível neste servidor",
		i18n.En:   "the AI integration is not available on this server",
		i18n.Es:   "la integración con la IA no está disponible en este servidor",
	} {
		c := newFixture()
		c.client = nil
		st, err := c.service().Get(i18n.WithLocale(t.Context(), locale), false)
		if err != nil {
			t.Fatal(err)
		}
		noCred := ai.AICredential{Source: ai.AICredentialNone, Detail: reason}
		want := ai.AIStatus{
			Provider: "anthropic", Credential: noCred, Model: "claude-opus-5-5", Effort: "medium",
			Destination: "internet", EffortSupported: true,
			Providers: []ai.AIProviderStatus{
				{ID: "anthropic", Model: "claude-opus-5-5", Effort: "medium", Destination: "internet",
					EffortSupported: true, KeyAllowed: true, KeyRequired: true, Credential: noCred},
				{ID: "openai", Model: "gpt-6.2-sol", Effort: "medium", Destination: "internet",
					EffortSupported: true, KeyAllowed: true, KeyRequired: true, Credential: noCred},
				{ID: "gemini", Model: "gemini-4-neon", Effort: "medium", Destination: "internet",
					EffortSupported: true, KeyAllowed: true, KeyRequired: true, Credential: noCred},
				{ID: "lmstudio", BaseURL: "http://127.0.0.1:1234", Endpoint: "http://127.0.0.1:1234", Destination: "this-machine",
					Local: true, KeyAllowed: true, Credential: noCred},
				{ID: "ollama", BaseURL: "http://127.0.0.1:11434", Endpoint: "http://127.0.0.1:11434", Destination: "this-machine",
					Local: true, Credential: noCred},
			},
		}
		if !reflect.DeepEqual(st, want) {
			t.Errorf("%s: configuração =\n  %+v\nquer\n  %+v", locale, st, want)
		}
		c.assertCalls(t, statusCalls(false)...)
	}
}

func TestUpdate(t *testing.T) {
	cases := []struct {
		name       string
		body       ai.AISettingsUpdate
		active     string
		wantActive string
		calls      []string
		kind       apperr.Kind
		err        string
	}{
		{
			name: "nada no corpo", body: ai.AISettingsUpdate{}, wantActive: "anthropic",
			calls: thenStatus("repo.GetActiveAIProvider"),
		},
		{
			name: "só o modelo vale para o ativo", body: ai.AISettingsUpdate{Model: new("claude-sonnet-5-5")}, wantActive: "anthropic",
			calls: thenStatus("repo.GetActiveAIProvider", "repo.GetAIProviderSettings anthropic",
				`repo.SaveAIProviderSettings anthropic modelo="claude-sonnet-5-5" esforço="medium" base=""`),
		},
		{
			name: "só o esforço", body: ai.AISettingsUpdate{Effort: new("high")}, wantActive: "anthropic",
			calls: thenStatus("repo.GetActiveAIProvider", "repo.GetAIProviderSettings anthropic",
				`repo.SaveAIProviderSettings anthropic modelo="claude-opus-5-5" esforço="high" base=""`),
		},
		{
			name: "só o endereço, no ativo local", body: ai.AISettingsUpdate{BaseURL: new("http://localhost:11500/")}, active: "ollama", wantActive: "ollama",
			calls: thenStatus("repo.GetActiveAIProvider", "repo.GetAIProviderSettings ollama",
				`repo.SaveAIProviderSettings ollama modelo="" esforço="" base="http://localhost:11500"`),
		},
		{
			name: "só o provedor: troca o ativo e não grava configuração", body: ai.AISettingsUpdate{Provider: new("ollama")}, wantActive: "ollama",
			calls: thenStatus("repo.SetActiveAIProvider ollama"),
		},
		{
			name: "provedor e campos: grava e só depois troca o ativo", wantActive: "openai",
			body: ai.AISettingsUpdate{Provider: new("openai"), Model: new("gpt-6.3-astra"), Effort: new("low")},
			calls: thenStatus("repo.GetAIProviderSettings openai",
				`repo.SaveAIProviderSettings openai modelo="gpt-6.3-astra" esforço="low" base=""`, "repo.SetActiveAIProvider openai"),
		},
		{
			name: "provedor desconhecido", body: ai.AISettingsUpdate{Provider: new("mistral"), Model: new("x")}, wantActive: "anthropic",
			kind: apperr.InvalidInput, err: `provedor de IA desconhecido: "mistral" (use anthropic, openai, gemini, lmstudio ou ollama)`,
		},
		{
			name: "provedor vazio", body: ai.AISettingsUpdate{Provider: new("")}, wantActive: "anthropic",
			kind: apperr.InvalidInput, err: `provedor de IA desconhecido: "" (use anthropic, openai, gemini, lmstudio ou ollama)`,
		},
		{
			// A recusa do que veio não grava nem troca o ativo.
			name: "esforço num provedor local", body: ai.AISettingsUpdate{Provider: new("lmstudio"), Effort: new("high")}, wantActive: "anthropic",
			calls: []string{"repo.GetAIProviderSettings lmstudio"},
			kind:  apperr.InvalidInput, err: "o esforço não vale para os provedores locais: o modelo usa o padrão dele",
		},
		{
			name: "endereço num provedor de nuvem", body: ai.AISettingsUpdate{BaseURL: new("http://127.0.0.1:1234")}, wantActive: "anthropic",
			calls: []string{"repo.GetActiveAIProvider", "repo.GetAIProviderSettings anthropic"},
			kind:  apperr.InvalidInput, err: "o endereço do servidor só vale para o LM Studio e o Ollama",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newFixture()
			if tc.active != "" {
				c.repo.active = tc.active
			}
			st, err := c.service().Update(t.Context(), tc.body, false)
			if tc.err != "" {
				assertFailure(t, err, tc.kind, tc.err)
			} else if err != nil {
				t.Fatal(err)
			} else if st.Provider != tc.wantActive || len(st.Providers) != len(ai.AIProviders()) || st.TokenRemoved {
				t.Errorf("configuração devolvida = %+v", st)
			}
			if c.repo.active != tc.wantActive {
				t.Errorf("o provedor ativo ficou %q, quer %q", c.repo.active, tc.wantActive)
			}
			c.assertCalls(t, tc.calls...)
		})
	}
}

func TestUpdatePreservesOmittedFields(t *testing.T) {
	saved := map[string]ai.AIProviderSettings{
		"anthropic": {Provider: "anthropic", Model: "claude-haiku-5-5", Effort: "high"},
		"lmstudio":  {Provider: "lmstudio", Model: "google/gemma-4-e2b", BaseURL: "http://127.0.0.1:1299"},
		"ollama":    {Provider: "ollama", Model: "qwen3:0.6b", BaseURL: "http://127.0.0.1:11500"},
	}
	cases := []struct {
		name      string
		body      ai.AISettingsUpdate
		active    string
		saveEntry string
	}{
		{
			name: "só o modelo: o esforço gravado fica", body: ai.AISettingsUpdate{Model: new("claude-sonnet-5-5")},
			saveEntry: `repo.SaveAIProviderSettings anthropic modelo="claude-sonnet-5-5" esforço="high" base=""`,
		},
		{
			name: "só o esforço: o modelo gravado fica", body: ai.AISettingsUpdate{Effort: new("low")},
			saveEntry: `repo.SaveAIProviderSettings anthropic modelo="claude-haiku-5-5" esforço="low" base=""`,
		},
		{
			name: "só o modelo de um local que não é o ativo: o endereço gravado fica", body: ai.AISettingsUpdate{Provider: new("lmstudio"), Model: new("outro/modelo")},
			saveEntry: `repo.SaveAIProviderSettings lmstudio modelo="outro/modelo" esforço="" base="http://127.0.0.1:1299"`,
		},
		{
			name: "só o endereço do local ativo: o modelo gravado fica", body: ai.AISettingsUpdate{BaseURL: new("http://localhost:11600")}, active: "ollama",
			saveEntry: `repo.SaveAIProviderSettings ollama modelo="qwen3:0.6b" esforço="" base="http://localhost:11600"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newFixture()
			maps.Copy(c.repo.settings, saved)
			if tc.active != "" {
				c.repo.active = tc.active
			}
			if _, err := c.service().Update(t.Context(), tc.body, false); err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(c.calls, tc.saveEntry) {
				t.Errorf("os dublês receberam\n  %s\nquer, entre elas,\n  %s", strings.Join(c.calls, "\n  "), tc.saveEntry)
			}
		})
	}
}

func TestUpdateReportsTokenRemoved(t *testing.T) {
	c := newFixture()
	c.repo.active, c.repo.tokenRemoved = "lmstudio", true
	base := "http://127.0.0.1:1299"
	st, err := c.service().Update(t.Context(), ai.AISettingsUpdate{BaseURL: &base}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !st.TokenRemoved || st.BaseURL != base || st.Endpoint != base {
		t.Errorf("configuração devolvida = %+v", st)
	}
	if st, err := c.service().Get(t.Context(), false); err != nil || st.TokenRemoved {
		t.Errorf("o Get seguinte = %+v, %v; tokenRemoved só vai na resposta que apagou", st, err)
	}
}

func TestSaveKey(t *testing.T) {
	cases := []struct {
		name  string
		body  ai.AIKeyUpdate
		calls []string
		kind  apperr.Kind
		err   string
	}{
		{
			// O ativo desta cena é a OpenAI: a chave sem provedor vai para a
			// Anthropic assim mesmo.
			name: "sem provedor é a Anthropic", body: ai.AIKeyUpdate{APIKey: testKey},
			calls: thenStatus("repo.SaveAIProviderKey anthropic (30 bytes)"),
		},
		{
			name: "do provedor pedido", body: ai.AIKeyUpdate{APIKey: testKey, Provider: "lmstudio"},
			calls: thenStatus("repo.SaveAIProviderKey lmstudio (30 bytes)"),
		},
		{
			name: "o Ollama não tem chave", body: ai.AIKeyUpdate{APIKey: testKey, Provider: "ollama"},
			kind: apperr.InvalidInput, err: "o Ollama local não usa chave de API",
		},
		{
			name: "provedor desconhecido", body: ai.AIKeyUpdate{APIKey: testKey, Provider: "mistral"},
			kind: apperr.InvalidInput, err: `provedor de IA desconhecido: "mistral" (use anthropic, openai, gemini, lmstudio ou ollama)`,
		},
		{
			// O provedor é conferido antes da chave.
			name: "provedor sem chave e chave vazia", body: ai.AIKeyUpdate{Provider: "ollama"},
			kind: apperr.InvalidInput, err: "o Ollama local não usa chave de API",
		},
		{
			name: "chave vazia", body: ai.AIKeyUpdate{},
			kind: apperr.InvalidInput, err: "informe a chave de API",
		},
		{
			name: "chave com espaço", body: ai.AIKeyUpdate{APIKey: "sk com espaço SEGREDO"},
			kind: apperr.InvalidInput, err: "a chave de API não pode ter espaço nem caractere de controle",
		},
		{
			name: "chave grande demais", body: ai.AIKeyUpdate{APIKey: strings.Repeat("k", ai.MaxAIKeyBytes+1)},
			kind: apperr.InvalidInput, err: "a chave de API passa do limite de 512 bytes",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newFixture()
			c.repo.active = "openai"
			st, err := c.service().SaveKey(t.Context(), tc.body, false)
			if tc.err != "" {
				assertFailure(t, err, tc.kind, tc.err)
			} else if err != nil {
				t.Fatal(err)
			} else if st.Provider != "openai" || len(st.Providers) != len(ai.AIProviders()) {
				t.Errorf("configuração devolvida = %+v", st)
			}
			c.assertCalls(t, tc.calls...)
		})
	}
}

func TestDeleteKey(t *testing.T) {
	cases := []struct {
		name, provider string
		calls          []string
		err            string
	}{
		{name: "sem provedor é a Anthropic", calls: thenStatus("repo.DeleteAIProviderKey anthropic")},
		{name: "do provedor pedido", provider: "openai", calls: thenStatus("repo.DeleteAIProviderKey openai")},
		{name: "o Ollama não tem chave", provider: "ollama", err: "o Ollama local não usa chave de API"},
		{name: "provedor desconhecido", provider: "mistral", err: `provedor de IA desconhecido: "mistral" (use anthropic, openai, gemini, lmstudio ou ollama)`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newFixture()
			c.repo.active = "lmstudio"
			st, err := c.service().DeleteKey(t.Context(), tc.provider, false)
			if tc.err != "" {
				assertFailure(t, err, apperr.InvalidInput, tc.err)
			} else if err != nil {
				t.Fatal(err)
			} else if st.Provider != "lmstudio" || len(st.Providers) != len(ai.AIProviders()) {
				t.Errorf("configuração devolvida = %+v", st)
			}
			c.assertCalls(t, tc.calls...)
		})
	}
}

func TestListModels(t *testing.T) {
	c := newFixture()
	c.repo.settings["ollama"] = ai.AIProviderSettings{Provider: "ollama", Model: "qwen3:0.6b", BaseURL: "http://localhost:11500"}
	s := c.service()

	list, err := s.ListModels(t.Context(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := (ai.AIModelList{Provider: "anthropic", Models: []ai.AIModel{{ID: "guardado", Name: "Guardado"}}}); !reflect.DeepEqual(list, want) {
		t.Errorf("a guardada do ativo = %+v, quer %+v", list, want)
	}
	list, err = s.ListModels(t.Context(), "ollama", true, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := (ai.AIModelList{Provider: "ollama", Live: true, Models: []ai.AIModel{{ID: "vivo", Name: "Vivo"}}}); !reflect.DeepEqual(list, want) {
		t.Errorf("a viva do Ollama = %+v, quer %+v", list, want)
	}
	c.assertCalls(t,
		"repo.GetActiveAIProvider", "repo.GetAIProviderSettings anthropic", "cliente.KnownModels anthropic",
		"repo.GetAIProviderSettings ollama", "cliente.Models ollama")
	if want := []ai.AIProviderSettings{ai.DefaultAIProviderSettings("anthropic"), c.repo.settings["ollama"]}; !reflect.DeepEqual(c.client.settings, want) {
		t.Errorf("o cliente recebeu as configurações %+v, quer %+v", c.client.settings, want)
	}

	// Sem provedor na consulta é o ATIVO de agora, e não a Anthropic de um
	// banco novo.
	c = newFixture()
	c.repo.active = "openai"
	list, err = c.service().ListModels(t.Context(), "", false, false)
	if err != nil || list.Provider != "openai" {
		t.Errorf("com a OpenAI ativa, a lista sem provedor = %+v, %v", list, err)
	}
	c.assertCalls(t, "repo.GetActiveAIProvider", "repo.GetAIProviderSettings openai", "cliente.KnownModels openai")

	c = newFixture()
	_, err = c.service().ListModels(t.Context(), "mistral", true, false)
	assertFailure(t, err, apperr.InvalidInput, `provedor de IA desconhecido: "mistral" (use anthropic, openai, gemini, lmstudio ou ollama)`)
	c.assertCalls(t)
}

func TestListModelsWithoutAIClient(t *testing.T) {
	c := newFixture()
	c.client = nil
	for _, live := range []bool{false, true} {
		list, err := c.service().ListModels(i18n.WithLocale(t.Context(), i18n.En), "openai", live, false)
		if err != nil {
			t.Fatal(err)
		}
		want := ai.AIModelList{Provider: "openai", Models: ai.AIFallbackModelsFor("openai"), Detail: "the AI integration is not available on this server"}
		if !reflect.DeepEqual(list, want) {
			t.Errorf("ao vivo=%t: lista = %+v, quer %+v", live, list, want)
		}
	}
	c.assertCalls(t, "repo.GetAIProviderSettings openai", "repo.GetAIProviderSettings openai")
}

func TestTest(t *testing.T) {
	c := newFixture()
	c.repo.settings["lmstudio"] = ai.AIProviderSettings{Provider: "lmstudio", Model: "google/gemma-4-e2b", BaseURL: "http://127.0.0.1:1299"}
	result, err := c.service().Test(t.Context(), "lmstudio", false)
	if err != nil || result != (ai.AITestResult{OK: true}) {
		t.Fatalf("teste = %+v, %v", result, err)
	}
	c.assertCalls(t, "repo.GetAIProviderSettings lmstudio", "cliente.Test lmstudio")
	if want := []ai.AIProviderSettings{c.repo.settings["lmstudio"]}; !reflect.DeepEqual(c.client.settings, want) {
		t.Errorf("o cliente recebeu %+v, quer %+v", c.client.settings, want)
	}

	c = newFixture()
	c.errs["cliente.Test"] = &llm.Error{Kind: ai.AIErrorNoCredential, Err: errors.New("sem chave salva")}
	result, err = c.service().Test(t.Context(), "", false)
	assertAIError(t, err, ai.AIErrorNoCredential, apperr.Conflict, "sem chave salva")
	if result.OK {
		t.Error("o teste que falhou disse ok")
	}
	c.assertCalls(t, "repo.GetActiveAIProvider", "repo.GetAIProviderSettings anthropic", "cliente.Test anthropic")

	// Sem provedor na consulta é o ATIVO de agora, e não a Anthropic de um
	// banco novo.
	c = newFixture()
	c.repo.active = "ollama"
	if result, err = c.service().Test(t.Context(), "", false); err != nil || !result.OK {
		t.Errorf("com o Ollama ativo, o teste sem provedor = %+v, %v", result, err)
	}
	c.assertCalls(t, "repo.GetActiveAIProvider", "repo.GetAIProviderSettings ollama", "cliente.Test ollama")

	c = newFixture()
	c.errs["cliente.Test"] = errDisk
	_, err = c.service().Test(t.Context(), "", false)
	assertAIError(t, err, ai.AIErrorUpstream, apperr.ExternalFailure, "disco cheio")

	c = newFixture()
	_, err = c.service().Test(t.Context(), "mistral", false)
	assertFailure(t, err, apperr.InvalidInput, `provedor de IA desconhecido: "mistral" (use anthropic, openai, gemini, lmstudio ou ollama)`)
	c.assertCalls(t)

	c = newFixture()
	c.client = nil
	_, err = c.service().Test(t.Context(), "", false)
	assertAIError(t, err, ai.AIErrorUpstream, apperr.ExternalFailure, "a integração com a IA não está disponível neste servidor")
	if !errors.Is(err, ErrUnavailable) {
		t.Errorf("a falha não leva ErrUnavailable: %v", err)
	}
	c.assertCalls(t, "repo.GetActiveAIProvider", "repo.GetAIProviderSettings anthropic")
}

func TestRepositoryErrorsInSettings(t *testing.T) {
	model, provider, effort := "claude-sonnet-5-5", "openai", "low"
	cases := []struct {
		name   string
		call   func(s *Service) error
		fail   string
		at     int
		errCtx string
		calls  []string
	}{
		{
			name: "Get: o provedor ativo", fail: "repo.GetActiveAIProvider", at: 1, errCtx: "buscar configuração da IA",
			call:  func(s *Service) error { _, err := s.Get(t.Context(), false); return err },
			calls: []string{"repo.GetActiveAIProvider"},
		},
		{
			name: "Get: a configuração de um provedor", fail: "repo.GetAIProviderSettings", at: 2, errCtx: "buscar configuração da IA",
			call: func(s *Service) error { _, err := s.Get(t.Context(), false); return err },
			calls: []string{"repo.GetActiveAIProvider", "repo.GetAIProviderSettings anthropic", "cliente.Credential anthropic",
				"cliente.Endpoint anthropic", "repo.GetAIProviderSettings openai"},
		},
		{
			name: "Update: o provedor ativo", fail: "repo.GetActiveAIProvider", at: 1, errCtx: "buscar configuração da IA",
			call: func(s *Service) error {
				_, err := s.Update(t.Context(), ai.AISettingsUpdate{Model: &model}, false)
				return err
			},
			calls: []string{"repo.GetActiveAIProvider"},
		},
		{
			name: "Update: a configuração do alvo", fail: "repo.GetAIProviderSettings", at: 1, errCtx: "buscar configuração da IA",
			call: func(s *Service) error {
				_, err := s.Update(t.Context(), ai.AISettingsUpdate{Model: &model}, false)
				return err
			},
			calls: []string{"repo.GetActiveAIProvider", "repo.GetAIProviderSettings anthropic"},
		},
		{
			// A gravação que falha não troca o provedor ativo.
			name: "Update: a gravação", fail: "repo.SaveAIProviderSettings", at: 1, errCtx: "gravar configuração da IA",
			call: func(s *Service) error {
				_, err := s.Update(t.Context(), ai.AISettingsUpdate{Provider: &provider, Effort: &effort}, false)
				return err
			},
			calls: []string{"repo.GetAIProviderSettings openai", `repo.SaveAIProviderSettings openai modelo="gpt-6.2-sol" esforço="low" base=""`},
		},
		{
			name: "Update: a troca do ativo", fail: "repo.SetActiveAIProvider", at: 1, errCtx: "gravar configuração da IA",
			call: func(s *Service) error {
				_, err := s.Update(t.Context(), ai.AISettingsUpdate{Provider: &provider}, false)
				return err
			},
			calls: []string{"repo.SetActiveAIProvider openai"},
		},
		{
			name: "Update: a releitura", fail: "repo.GetAIProviderSettings", at: 1, errCtx: "buscar configuração da IA",
			call: func(s *Service) error {
				_, err := s.Update(t.Context(), ai.AISettingsUpdate{Provider: &provider}, false)
				return err
			},
			calls: []string{"repo.SetActiveAIProvider openai", "repo.GetActiveAIProvider", "repo.GetAIProviderSettings anthropic"},
		},
		{
			name: "SaveKey: a gravação", fail: "repo.SaveAIProviderKey", at: 1, errCtx: "gravar chave de API",
			call: func(s *Service) error {
				_, err := s.SaveKey(t.Context(), ai.AIKeyUpdate{APIKey: testKey}, false)
				return err
			},
			calls: []string{"repo.SaveAIProviderKey anthropic (30 bytes)"},
		},
		{
			name: "SaveKey: a releitura", fail: "repo.GetActiveAIProvider", at: 1, errCtx: "buscar configuração da IA",
			call: func(s *Service) error {
				_, err := s.SaveKey(t.Context(), ai.AIKeyUpdate{APIKey: testKey}, false)
				return err
			},
			calls: []string{"repo.SaveAIProviderKey anthropic (30 bytes)", "repo.GetActiveAIProvider"},
		},
		{
			name: "DeleteKey: a remoção", fail: "repo.DeleteAIProviderKey", at: 1, errCtx: "apagar chave de API",
			call:  func(s *Service) error { _, err := s.DeleteKey(t.Context(), "", false); return err },
			calls: []string{"repo.DeleteAIProviderKey anthropic"},
		},
		{
			name: "DeleteKey: a releitura", fail: "repo.GetActiveAIProvider", at: 1, errCtx: "buscar configuração da IA",
			call:  func(s *Service) error { _, err := s.DeleteKey(t.Context(), "", false); return err },
			calls: []string{"repo.DeleteAIProviderKey anthropic", "repo.GetActiveAIProvider"},
		},
		{
			name: "ListModels: o provedor ativo", fail: "repo.GetActiveAIProvider", at: 1, errCtx: "buscar configuração da IA",
			call:  func(s *Service) error { _, err := s.ListModels(t.Context(), "", true, false); return err },
			calls: []string{"repo.GetActiveAIProvider"},
		},
		{
			name: "ListModels: a configuração", fail: "repo.GetAIProviderSettings", at: 1, errCtx: "buscar configuração da IA",
			call:  func(s *Service) error { _, err := s.ListModels(t.Context(), "ollama", true, false); return err },
			calls: []string{"repo.GetAIProviderSettings ollama"},
		},
		{
			name: "Test: o provedor ativo", fail: "repo.GetActiveAIProvider", at: 1, errCtx: "buscar configuração da IA",
			call:  func(s *Service) error { _, err := s.Test(t.Context(), "", false); return err },
			calls: []string{"repo.GetActiveAIProvider"},
		},
		{
			name: "Test: a configuração", fail: "repo.GetAIProviderSettings", at: 1, errCtx: "buscar configuração da IA",
			call:  func(s *Service) error { _, err := s.Test(t.Context(), "", false); return err },
			calls: []string{"repo.GetActiveAIProvider", "repo.GetAIProviderSettings anthropic"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertRepoErrors(t, tc.call, tc.fail, tc.at, tc.errCtx, tc.calls)
		})
	}
}

func assertRepoErrors(t *testing.T, call func(s *Service) error, fail string, at int, errCtx string, calls []string) {
	t.Helper()
	for _, cause := range []error{shared.ErrNotFound, errDisk} {
		c := newFixture()
		c.errs[fail] = &onCall{at: at, err: cause}
		err := call(c.service())
		if errors.Is(cause, shared.ErrNotFound) {
			assertFailure(t, err, apperr.NotFound, errCtx+": não encontrado")
		} else {
			assertFailure(t, err, apperr.Internal, errCtx+": disco cheio")
			if !errors.Is(err, errDisk) {
				t.Errorf("a causa não é alcançável pelo erro: %v", err)
			}
		}
		c.assertCalls(t, calls...)
		if n := c.slots.InFlight(); n != 0 {
			t.Errorf("%d vaga(s) ocupada(s) depois da falha", n)
		}
	}
}

func TestErrorKind(t *testing.T) {
	cases := map[string]apperr.Kind{
		ai.AIErrorNoCredential: apperr.Conflict,
		ai.AIErrorChanged:      apperr.Conflict,
		ai.AIErrorContext:      apperr.Unprocessable,
		ai.AIErrorBusy:         apperr.TooManyRequests,
		ai.AIErrorAuth:         apperr.ExternalFailure,
		ai.AIErrorPermission:   apperr.ExternalFailure,
		ai.AIErrorBilling:      apperr.ExternalFailure,
		ai.AIErrorModel:        apperr.ExternalFailure,
		ai.AIErrorRate:         apperr.ExternalFailure,
		ai.AIErrorOverloaded:   apperr.ExternalFailure,
		ai.AIErrorNetwork:      apperr.ExternalFailure,
		ai.AIErrorRefusal:      apperr.ExternalFailure,
		ai.AIErrorTruncated:    apperr.ExternalFailure,
		ai.AIErrorUpstream:     apperr.ExternalFailure,
		"um-tipo-novo":         apperr.ExternalFailure,
		"":                     apperr.ExternalFailure,
	}
	for kind, want := range cases {
		if got := ErrorKind(kind); got != want {
			t.Errorf("ErrorKind(%q) = %d, quer %d", kind, got, want)
		}
	}
}

func TestAIFailure(t *testing.T) {
	failure := aiFailure(&llm.Error{Kind: ai.AIErrorBusy, Err: ErrUnavailable})
	assertAIError(t, failure, ai.AIErrorBusy, apperr.TooManyRequests, "a integração com a IA não está disponível neste servidor")
	if got := failure.Reason(i18n.En); got != "the AI integration is not available on this server" {
		t.Errorf("motivo em inglês = %q", got)
	}
	if got := failure.Reason(i18n.PtBR); got != "a integração com a IA não está disponível neste servidor" {
		t.Errorf("motivo em português = %q", got)
	}
	if !errors.Is(failure, ErrUnavailable) {
		t.Error("a causa não é alcançável pela falha")
	}

	untyped := aiFailure(ErrUnavailable)
	assertAIError(t, untyped, ai.AIErrorUpstream, apperr.ExternalFailure, "a integração com a IA não está disponível neste servidor")
	if got := untyped.Reason(i18n.Es); got != "la integración con la IA no está disponible en este servidor" {
		t.Errorf("motivo em espanhol = %q", got)
	}
}
