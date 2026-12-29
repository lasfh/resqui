package llm

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type fakeProvider struct {
	name    string
	secrets []string

	mu   sync.Mutex
	cfgs []ai.AIProviderSettings
	req  GenerateRequest
}

func (f *fakeProvider) record(cfg ai.AIProviderSettings) {
	f.mu.Lock()
	f.cfgs = append(f.cfgs, cfg)
	f.mu.Unlock()
}

func (f *fakeProvider) Credential(_ context.Context, cfg ai.AIProviderSettings) ai.AICredential {
	f.record(cfg)
	return ai.AICredential{Source: ai.AICredentialSaved, Hint: f.name}
}

func (f *fakeProvider) Endpoint(cfg ai.AIProviderSettings) Endpoint {
	f.record(cfg)
	return Endpoint{URL: f.name, Destination: ai.AIDestinationInternet}
}

func (f *fakeProvider) Models(_ context.Context, cfg ai.AIProviderSettings) ai.AIModelList {
	f.record(cfg)
	return ai.AIModelList{Live: true, Models: []ai.AIModel{{ID: f.name}}}
}

func (f *fakeProvider) KnownModels(_ context.Context, cfg ai.AIProviderSettings) ai.AIModelList {
	f.record(cfg)
	return ai.AIModelList{}
}

func (f *fakeProvider) Test(_ context.Context, cfg ai.AIProviderSettings) error {
	f.record(cfg)
	return nil
}

func (f *fakeProvider) Window(_ context.Context, cfg ai.AIProviderSettings) Window {
	f.record(cfg)
	return Window{ContextTokens: 1000}
}

func (f *fakeProvider) Generate(_ context.Context, cfg ai.AIProviderSettings, req GenerateRequest, progress func(Progress)) (GenerateResult, error) {
	f.record(cfg)
	f.mu.Lock()
	f.req = req
	f.mu.Unlock()
	if progress != nil {
		progress(Progress{Stage: ai.MockGenerationWriting, Chars: 1})
	}
	return GenerateResult{Text: "{}", Model: req.Model}, nil
}

func (f *fakeProvider) Secrets(context.Context) []string { return f.secrets }

func (f *fakeProvider) seen() []ai.AIProviderSettings {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.cfgs)
}

func fourFakes() (map[string]Provider, map[string]*fakeProvider) {
	fakes := map[string]*fakeProvider{}
	providers := map[string]Provider{}
	for _, id := range ai.AIProviders() {
		f := &fakeProvider{name: id}
		fakes[id], providers[id] = f, f
	}
	return providers, fakes
}

func TestRouterDispatchesByConfiguredProvider(t *testing.T) {
	providers, fakes := fourFakes()
	r := NewRouter(providers)
	ctx := context.Background()
	for _, id := range ai.AIProviders() {
		cfg := ai.DefaultAIProviderSettings(id)
		if c := r.Credential(ctx, cfg); c.Hint != id {
			t.Errorf("%s: credencial de %q", id, c.Hint)
		}
		if e := r.Endpoint(cfg); e.URL != id {
			t.Errorf("%s: destino de %q", id, e.URL)
		}
		if l := r.Models(ctx, cfg); l.Provider != id || len(l.Models) != 1 || l.Models[0].ID != id {
			t.Errorf("%s: lista = %+v", id, l)
		}
		// A lista nula do provedor sai como lista vazia, com o provedor.
		if l := r.KnownModels(ctx, cfg); l.Provider != id || l.Models == nil {
			t.Errorf("%s: lista guardada = %#v", id, l)
		}
		if err := r.Test(ctx, cfg); err != nil {
			t.Errorf("%s: teste = %v", id, err)
		}
		if w := r.Window(ctx, cfg); w.ContextTokens != 1000 {
			t.Errorf("%s: janela = %+v", id, w)
		}
		// Cada chamada chegou só ao provedor de cfg, com a cfg intacta.
		for other, f := range fakes {
			seen := f.seen()
			if other == id && (len(seen) != 6 || seen[0] != cfg) {
				t.Errorf("%s: viu %+v", id, seen)
			}
			if other != id && slices.Contains(seen, cfg) {
				t.Errorf("%s recebeu a chamada de %s", other, id)
			}
		}
		fakes[id].mu.Lock()
		fakes[id].cfgs = nil
		fakes[id].mu.Unlock()
	}
}

func TestRouterGeneratesWithConfiguredModel(t *testing.T) {
	providers, fakes := fourFakes()
	r := NewRouter(providers)
	cfg := ai.AIProviderSettings{Provider: ai.AIProviderOpenAI, Model: "gpt-6.3-astra", Effort: "high"}
	var stages []string
	res, err := r.Generate(context.Background(), cfg, GenerateRequest{Model: "outro", Effort: "low", Prompt: "p"},
		func(p Progress) { stages = append(stages, p.Stage) })
	if err != nil || res.Model != "gpt-6.3-astra" || len(stages) != 1 {
		t.Fatalf("Generate = %+v, %v, %v", res, err, stages)
	}
	f := fakes[ai.AIProviderOpenAI]
	if f.req.Model != "gpt-6.3-astra" || f.req.Effort != "high" || f.req.Prompt != "p" {
		t.Errorf("pedido = %+v", f.req)
	}
	if len(fakes[ai.AIProviderAnthropic].seen()) != 0 {
		t.Error("a geração da OpenAI chegou à Anthropic")
	}
}

func TestRouterRejectsGenerationWithoutModel(t *testing.T) {
	providers, fakes := fourFakes()
	r := NewRouter(providers)
	ctx := i18n.WithLocale(context.Background(), i18n.PtBR)
	for _, cfg := range []ai.AIProviderSettings{
		ai.DefaultAIProviderSettings(ai.AIProviderOllama),
		{Provider: ai.AIProviderLMStudio, Model: "../fora", BaseURL: ai.DefaultLMStudioBaseURL},
		{Provider: ai.AIProviderAnthropic, Model: "Claude Opus", Effort: "medium"},
	} {
		_, err := r.Generate(ctx, cfg, GenerateRequest{}, nil)
		if KindOf(err) != ai.AIErrorModel {
			t.Errorf("%+v: erro = %v (%s)", cfg, err, KindOf(err))
		}
		if err != nil && strings.Contains(err.Error(), "fora") {
			t.Errorf("a mensagem repete o id: %v", err)
		}
		if n := len(fakes[cfg.Provider].seen()); n != 0 {
			t.Errorf("%s foi chamado %d vezes", cfg.Provider, n)
		}
	}
}

func TestRouterDoesNotFallbackToAnotherProvider(t *testing.T) {
	providers, fakes := fourFakes()
	delete(providers, ai.AIProviderOllama)
	providers["mistral"] = &fakeProvider{name: "mistral"}
	r := NewRouter(providers)
	ctx := context.Background()
	for _, cfg := range []ai.AIProviderSettings{
		{Provider: ""},
		{Provider: "mistral", Model: "m"},
		ai.DefaultAIProviderSettings(ai.AIProviderOllama),
	} {
		if c := r.Credential(ctx, cfg); c.Source != ai.AICredentialNone || !strings.Contains(c.Detail, "não está disponível") {
			t.Errorf("%q: credencial = %+v", cfg.Provider, c)
		}
		if e := r.Endpoint(cfg); e != (Endpoint{}) {
			t.Errorf("%q: destino = %+v", cfg.Provider, e)
		}
		if l := r.Models(ctx, cfg); l.Live || l.Models == nil || len(l.Models) != 0 || l.Detail == "" || l.Provider != cfg.Provider {
			t.Errorf("%q: lista = %#v", cfg.Provider, l)
		}
		if err := r.Test(ctx, cfg); KindOf(err) != ai.AIErrorUpstream || err == nil {
			t.Errorf("%q: teste = %v", cfg.Provider, err)
		}
		if w := r.Window(ctx, cfg); w != (Window{}) {
			t.Errorf("%q: janela = %+v", cfg.Provider, w)
		}
		cfg.Model = "qwen3:0.6b"
		if _, err := r.Generate(ctx, cfg, GenerateRequest{}, nil); KindOf(err) != ai.AIErrorUpstream || err == nil {
			t.Errorf("%q: geração = %v", cfg.Provider, err)
		}
	}
	for id, f := range fakes {
		if n := len(f.seen()); n != 0 {
			t.Errorf("%s recebeu %d chamadas de um provedor que não é ele", id, n)
		}
	}
}

func TestRouterAggregatesAllProviderSecrets(t *testing.T) {
	providers, fakes := fourFakes()
	fakes[ai.AIProviderAnthropic].secrets = []string{"chave-da-anthropic", "ambiente-anthropic"}
	fakes[ai.AIProviderOpenAI].secrets = []string{"chave-da-openai", "", "chave-da-anthropic"}
	fakes[ai.AIProviderLMStudio].secrets = []string{"token-do-lmstudio"}
	r := NewRouter(providers)
	want := []string{"chave-da-anthropic", "ambiente-anthropic", "chave-da-openai", "token-do-lmstudio"}
	if got := r.CredentialSecrets(context.Background()); !slices.Equal(got, want) {
		t.Errorf("CredentialSecrets = %q", got)
	}
	if got := r.Secrets(context.Background()); !slices.Equal(got, want) {
		t.Errorf("Secrets = %q", got)
	}
	var _ Provider = r
}

func TestRouterCopiesProviderMap(t *testing.T) {
	providers, _ := fourFakes()
	r := NewRouter(providers)
	delete(providers, ai.AIProviderAnthropic)
	if c := r.Credential(context.Background(), ai.DefaultAIProviderSettings(ai.AIProviderAnthropic)); c.Source != ai.AICredentialSaved {
		t.Errorf("credencial = %+v", c)
	}
}

func TestKindOfReturnsErrorKind(t *testing.T) {
	err := &Error{Kind: ai.AIErrorRate, Err: errors.New("x")}
	if KindOf(err) != ai.AIErrorRate || KindOf(errors.Join(errors.New("y"), err)) != ai.AIErrorRate {
		t.Error("KindOf não achou o tipo")
	}
	if KindOf(errors.New("z")) != ai.AIErrorUpstream || KindOf(&Error{Err: errors.New("w")}) != ai.AIErrorUpstream {
		t.Error("sem tipo não é upstream")
	}
	cause := errors.New("causa")
	if !errors.Is(&Error{Kind: ai.AIErrorNetwork, Err: cause}, cause) {
		t.Error("Unwrap não alcança a causa")
	}
}

func TestLocalEndpoint(t *testing.T) {
	cases := []struct {
		cfg  ai.AIProviderSettings
		want string
	}{
		{ai.AIProviderSettings{Provider: ai.AIProviderOllama}, ai.DefaultOllamaBaseURL},
		{ai.AIProviderSettings{Provider: ai.AIProviderLMStudio}, ai.DefaultLMStudioBaseURL},
		{ai.AIProviderSettings{Provider: ai.AIProviderLMStudio, BaseURL: "http://[::1]:1235"}, "http://[::1]:1235"},
		{ai.AIProviderSettings{Provider: ai.AIProviderOllama, BaseURL: "http://192.168.0.10:11434"}, ""},
		{ai.AIProviderSettings{Provider: ai.AIProviderOllama, BaseURL: "http://u:s@127.0.0.1:11434"}, ""},
	}
	for _, c := range cases {
		e := LocalEndpoint(c.cfg)
		if e.URL != c.want || e.Destination != ai.AIDestinationThisMachine || e.Test {
			t.Errorf("%+v = %+v", c.cfg, e)
		}
	}
}
