package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/application/mockgen"
	appsvc "github.com/lasfh/resqui/internal/application/service"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestSlots(t *testing.T) {
	if MaxConcurrentGenerations != 2 {
		t.Fatalf("MaxConcurrentGenerations = %d, quer 2: o número vai na mensagem do 429", MaxConcurrentGenerations)
	}
	v := NewSlots()
	if n := v.InFlight(); n != 0 {
		t.Fatalf("as vagas nascem com %d ocupada(s)", n)
	}
	for i := range MaxConcurrentGenerations {
		if !v.Acquire() {
			t.Fatalf("a vaga %d foi recusada", i+1)
		}
	}
	if v.Acquire() {
		t.Error("coube uma geração além do limite")
	}
	if n := v.InFlight(); n != MaxConcurrentGenerations {
		t.Errorf("em andamento = %d, quer %d: a recusa não pode contar", n, MaxConcurrentGenerations)
	}
	v.Release()
	if n := v.InFlight(); n != MaxConcurrentGenerations-1 {
		t.Errorf("depois de liberar uma, em andamento = %d", n)
	}
	if !v.Acquire() {
		t.Error("a vaga devolvida não serviu de novo")
	}
	var zero Slots
	if !zero.Acquire() || zero.InFlight() != 1 {
		t.Error("as vagas de valor zero não contam")
	}
}

func TestSlotsConcurrent(t *testing.T) {
	v := NewSlots()
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		held    int
		maxHeld int
	)
	for range 64 {
		wg.Go(func() {
			for range 50 {
				if !v.Acquire() {
					continue
				}
				mu.Lock()
				held++
				maxHeld = max(maxHeld, held)
				mu.Unlock()
				_ = v.InFlight()
				mu.Lock()
				held--
				mu.Unlock()
				v.Release()
			}
		})
	}
	wg.Wait()
	if maxHeld > MaxConcurrentGenerations {
		t.Errorf("chegaram a %d gerações com vaga ao mesmo tempo, quer no máximo %d", maxHeld, MaxConcurrentGenerations)
	}
	if n := v.InFlight(); n != 0 {
		t.Errorf("sobraram %d vaga(s) ocupada(s)", n)
	}
}

func prepCalls(after ...string) []string {
	return append([]string{
		"repo.GetCollection c1", "repo.ListFolders c1", "repo.ListRequests c1", "repo.ListMocks c1",
		"repo.GetMockConfig c1", "repo.ListEnvironments c1", "repo.GetGlobals", "cliente.CredentialSecrets",
	}, after...)
}

func defaultContext(t *testing.T, c *fixture, genReq ai.MockGenerationRequest) mockgen.Context {
	t.Helper()
	genCtx, err := mockgen.Build(t.Context(), mockgen.Input{
		Collection: c.repo.collection, Requests: c.repo.requests, Request: genReq, Secrets: []string{c.token},
	})
	if err != nil {
		t.Fatal(err)
	}
	return genCtx
}

func TestGenerationInput(t *testing.T) {
	c := newFixture()
	c.repo.folders = []*collection.Folder{{ID: "p1", CollectionID: "c1", Name: "Pasta"}}
	c.repo.mocks = []*mock.Mock{{ID: "m1", CollectionID: "c1", Name: "m"}}
	c.repo.environments = []*environment.Environment{{ID: "e1", CollectionID: "c1", Name: "dev"}}
	c.repo.globals = []shared.KeyValue{{Key: "g", Value: "1", Enabled: true}}
	c.repo.seed = `{"produtos":[]}`
	c.client.secrets = []string{"chave-da-anthropic", "chave-da-openai"}
	genReq := defaultRequest()

	in, err := c.service().generationInput(t.Context(), "c1", genReq)
	if err != nil {
		t.Fatal(err)
	}
	want := mockgen.Input{
		Collection: c.repo.collection, Folders: c.repo.folders, Requests: c.repo.requests, Mocks: c.repo.mocks,
		Seed: `{"produtos":[]}`, Request: genReq, Environments: c.repo.environments, Globals: c.repo.globals,
		Secrets: []string{"token-da-api", "chave-da-anthropic", "chave-da-openai"},
	}
	if !reflect.DeepEqual(in, want) {
		t.Errorf("entrada =\n  %+v\nquer\n  %+v", in, want)
	}
	c.assertCalls(t, prepCalls()...)
}

func TestGenerationSecrets(t *testing.T) {
	cases := []struct {
		name     string
		token    string
		noClient bool
		want     []string
	}{
		{"token e provedores", "token-da-api", false, []string{"token-da-api", "do-provedor"}},
		{"sem token", "", false, []string{"do-provedor"}},
		{"sem o cliente da IA", "token-da-api", true, []string{"token-da-api"}},
		{"sem os dois", "", true, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newFixture()
			c.token = tc.token
			c.client.secrets = []string{"do-provedor"}
			if tc.noClient {
				c.client = nil
			}
			in, err := c.service().generationInput(t.Context(), "c1", defaultRequest())
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(in.Secrets, tc.want) {
				t.Errorf("segredos = %q, quer %q", in.Secrets, tc.want)
			}
			if asked := slices.Contains(c.calls, "cliente.CredentialSecrets"); asked == tc.noClient {
				t.Errorf("os segredos dos provedores foram pedidos: %t", asked)
			}
		})
	}
}

func TestServiceInput(t *testing.T) {
	stopped := domsvc.ServiceStatus{ServiceID: "s1", State: domsvc.ServiceStateStopped}
	cases := []struct {
		name   string
		svc    *ai.ServiceGeneration
		calls  []string
		status *domsvc.ServiceStatus
	}{
		{name: "sem service"},
		{
			name: "serviço novo", svc: &ai.ServiceGeneration{},
			calls: []string{"repo.ListServices c1 conteúdo=false", "gerente.Presets"},
		},
		{
			name: "revisão", svc: &ai.ServiceGeneration{ServiceID: "s1"},
			calls: []string{"repo.ListServices c1 conteúdo=true", "gerente.Presets", "gerente.Status s1"}, status: &stopped,
		},
		{
			name: "revisão de um serviço que não é desta coleção", svc: &ai.ServiceGeneration{ServiceID: "de-outra"},
			calls: []string{"repo.ListServices c1 conteúdo=true", "gerente.Presets"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newFixture()
			genReq := defaultRequest()
			genReq.Service = tc.svc
			in, err := c.service().generationInput(t.Context(), "c1", genReq)
			if err != nil {
				t.Fatal(err)
			}
			c.assertCalls(t, prepCalls(tc.calls...)...)
			if !reflect.DeepEqual(in.ServiceStatus, tc.status) {
				t.Errorf("estado do serviço = %+v, quer %+v", in.ServiceStatus, tc.status)
			}
			if tc.svc == nil {
				if in.Services != nil || in.Presets != nil {
					t.Errorf("sem service, a entrada leva serviços ou predefinições: %+v, %+v", in.Services, in.Presets)
				}
				return
			}
			if !reflect.DeepEqual(in.Services, c.repo.services) || !reflect.DeepEqual(in.Presets, c.manager.presets) {
				t.Errorf("serviços = %+v, predefinições = %+v", in.Services, in.Presets)
			}
		})
	}
}

func TestServiceIsReadBeforeHistory(t *testing.T) {
	genReq := defaultRequest()
	genReq.Service, genReq.IncludeLastResponses = &ai.ServiceGeneration{ServiceID: "s1"}, true
	c := newFixture()
	if _, err := c.service().generationInput(t.Context(), "c1", genReq); err != nil {
		t.Fatal(err)
	}
	c.assertCalls(t, prepCalls("repo.ListServices c1 conteúdo=true", "gerente.Presets", "gerente.Status s1",
		"repo.LastResponses [r1=GET] limite=3", "repo.LastStreams [r1=GET]")...)

	c = newFixture()
	c.errs["repo.ListServices"] = errDisk
	_, err := c.service().PreviewMockGeneration(t.Context(), "c1", genReq, false)
	assertFailure(t, err, apperr.Internal, "listar serviços: disco cheio")
	c.assertCalls(t, prepCalls("repo.ListServices c1 conteúdo=true")...)
	c.assertLog(t, 0)
}

func TestGenerationHistory(t *testing.T) {
	c := newFixture()
	c.repo.responses = map[string][]execution.ReceivedResponse{"r1": {{Method: "GET", Status: 200, Body: `{"ok":true}`}}}
	c.repo.streams = map[string]execution.ReceivedStream{"r1": {
		Method: "GET", WebSocket: true,
		Events:   []execution.SSEEvent{{Event: "tick", Data: "1"}},
		Messages: []execution.WSMessage{{Direction: "received", Data: "oi"}},
		Secrets:  []string{"segredo-da-execução"},
	}}
	s := c.service()

	in, err := s.generationInput(t.Context(), "c1", defaultRequest())
	if err != nil {
		t.Fatal(err)
	}
	if in.LastResponses != nil || in.LastStreams != nil {
		t.Errorf("sem includeLastResponses, a entrada leva o histórico: %+v, %+v", in.LastResponses, in.LastStreams)
	}
	c.assertCalls(t, prepCalls()...)

	c.calls = nil
	genReq := defaultRequest()
	genReq.IncludeLastResponses = true
	in, err = s.generationInput(t.Context(), "c1", genReq)
	if err != nil {
		t.Fatal(err)
	}
	c.assertCalls(t, prepCalls("repo.LastResponses [r1=GET] limite=3", "repo.LastStreams [r1=GET]")...)
	if !reflect.DeepEqual(in.LastResponses, c.repo.responses) {
		t.Errorf("últimas respostas = %+v", in.LastResponses)
	}
	want := map[string]mockgen.ReceivedStream{"r1": {
		Method: "GET", WebSocket: true,
		Events:   []execution.SSEEvent{{Event: "tick", Data: "1"}},
		Messages: []execution.WSMessage{{Direction: "received", Data: "oi"}},
		Secrets:  []string{"segredo-da-execução"},
	}}
	if !reflect.DeepEqual(in.LastStreams, want) {
		t.Errorf("últimas sessões em fluxo = %+v, quer %+v", in.LastStreams, want)
	}

	// Com exemplo salvo, nada é lido do histórico.
	c.calls = nil
	c.repo.requests[0].Examples = []collection.Example{{Name: "ok", Status: 200}}
	if _, err := s.generationInput(t.Context(), "c1", genReq); err != nil {
		t.Fatal(err)
	}
	c.assertCalls(t, prepCalls()...)
}

// Complemento de ia_ultimas_respostas_test.go (adapter/inbound/http/server)
// usando dublê em vez de fechar o banco.
func TestHistoryFailureDoesNotFailGeneration(t *testing.T) {
	c := newFixture()
	c.repo.requests[0].Examples = []collection.Example{{Name: "achado", Status: 200, Body: `{"id":1}`}}
	s := c.service()
	in, err := s.generationInput(t.Context(), "c1", ai.MockGenerationRequest{Prompt: "x", RequestIDs: []string{"r1"}, IncludeLastResponses: true})
	if err != nil {
		t.Fatal(err)
	}
	// A requisição da cena tem exemplo: tirado, ela vira alvo da leitura do
	// histórico.
	in.Requests[0].Examples = nil
	if len(mockgen.LastResponseTargets(in)) != 1 {
		t.Fatalf("alvos da leitura = %v", mockgen.LastResponseTargets(in))
	}
	// Quem pediu desistiu (a tela cancela a prévia anterior a cada mudança):
	// a leitura para, sem respostas, e o log não acusa falha do histórico.
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	c.errs["repo.LastResponses"] = context.Canceled
	if got := s.lastResponses(canceled, "c1", in); got != nil {
		t.Errorf("com o pedido cancelado, vieram respostas: %v", got)
	}
	if strings.Contains(c.log.String(), "não foi possível ler as últimas respostas do histórico") {
		t.Errorf("um pedido cancelado foi ao log como falha do histórico:\n%s", c.log.String())
	}
	// O banco fechado é uma falha de verdade: sem respostas, e ela vai ao log.
	c.errs["repo.LastResponses"] = errors.New("sql: database is closed")
	if got := s.lastResponses(t.Context(), "c1", in); got != nil {
		t.Errorf("com a leitura falhando, vieram respostas: %v", got)
	}
	if !strings.Contains(c.log.String(), "não foi possível ler as últimas respostas do histórico") {
		t.Errorf("a falha não foi ao log:\n%s", c.log.String())
	}
	if _, err := mockgen.Build(t.Context(), in); err != nil {
		t.Errorf("sem o histórico, o contexto não montou: %v", err)
	}
}

func TestHistoryFailureDoesNotFailPreview(t *testing.T) {
	genReq := defaultRequest()
	genReq.IncludeLastResponses = true
	for _, read := range []struct{ fail, logMsg string }{
		{"repo.LastResponses", "não foi possível ler as últimas respostas do histórico para a geração de mocks"},
		{"repo.LastStreams", "não foi possível ler as últimas sessões em fluxo do histórico para a geração de mocks"},
	} {
		c := newFixture()
		c.errs[read.fail] = errDisk
		prev, err := c.service().PreviewMockGeneration(t.Context(), "c1", genReq, false)
		if err != nil || len(prev.Targets) != 1 {
			t.Fatalf("%s: prévia = %+v, %v", read.fail, prev.Targets, err)
		}
		c.assertLog(t, 1, "level=WARN", read.logMsg, "collection=c1", `error="disco cheio"`)

		// Com quem pediu já fora, a leitura falha por isso, e o log não diz
		// que o histórico falhou.
		c = newFixture()
		c.errs[read.fail] = context.Canceled
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := c.service().PreviewMockGeneration(canceled, "c1", genReq, false); err != nil {
			t.Fatalf("%s, cancelado: %v", read.fail, err)
		}
		c.assertLog(t, 0)
	}
}

func TestGenerationRequest(t *testing.T) {
	c := newFixture()
	genReq := defaultRequest()
	genReq.Language = "es"
	genReq.Turns = []ai.MockGenerationTurn{{Prompt: "primeiro", Output: `{"mocks":[]}`}, {Prompt: "segundo", Output: `{"notes":"x"}`}}
	genCtx := defaultContext(t, c, genReq)

	req := generationRequest(i18n.WithLocale(t.Context(), i18n.En), genReq, genCtx)
	want := llm.GenerateRequest{
		System: mockgen.SystemPrompt(), Context: genCtx.Text,
		Prompt: mockgen.UserPrompt("es", "CRUD de produtos"), Schema: genCtx.OutputSchema(),
		Turns: []llm.Turn{
			{Prompt: mockgen.UserPrompt("es", "primeiro"), Output: `{"mocks":[]}`},
			{Prompt: mockgen.UserPrompt("es", "segundo"), Output: `{"notes":"x"}`},
		},
	}
	if !reflect.DeepEqual(req, want) {
		t.Errorf("pedido =\n  %+v\nquer\n  %+v", req, want)
	}
	if !strings.Contains(req.Context, "collection_context") || !strings.Contains(string(req.Schema), `"enum":["T1"]`) {
		t.Errorf("o contexto ou o esquema não são os dos mocks: %.200s / %s", req.Context, req.Schema)
	}

	// Sem idioma no pedido (ou com um que não tem a forma de um), vale o da
	// interface; e sem conversa não há turno nenhum.
	genReq.Language, genReq.Turns = "isto não é um idioma", nil
	req = generationRequest(i18n.WithLocale(t.Context(), i18n.En), genReq, genCtx)
	if req.Prompt != mockgen.UserPrompt("en", "CRUD de produtos") || req.Turns != nil {
		t.Errorf("pedido sem idioma = %q, turnos %v", req.Prompt, req.Turns)
	}
}

func TestPreviewMockGeneration(t *testing.T) {
	c := newFixture()
	c.client.window = llm.Window{ContextTokens: 200000}
	genReq := defaultRequest()
	prev, err := c.service().PreviewMockGeneration(t.Context(), "c1", genReq, false)
	if err != nil {
		t.Fatal(err)
	}
	genCtx := defaultContext(t, c, genReq)
	conservative, optimistic := llm.EstimateTokens(llm.RequestBytes(generationRequest(t.Context(), genReq, genCtx)))
	want := ai.MockGenerationPreview{
		Context: genCtx.Text, Bytes: len(genCtx.Text),
		Targets:  []ai.MockGenerationTarget{{ID: "T1", Method: "GET", Path: "/produtos", RequestID: "r1"}},
		Warnings: genCtx.Warnings,
		Provider: "anthropic", Model: "claude-opus-5-5", Endpoint: "anthropic.example", Destination: "internet",
		EstimatedTokens: conservative, ContextWindow: 200000, Fit: llm.Fit(conservative, optimistic, c.client.window),
	}
	if !reflect.DeepEqual(prev, want) {
		t.Errorf("prévia =\n  %+v\nquer\n  %+v", prev, want)
	}
	if prev.Fit != ai.MockGenerationFitOK || prev.EstimatedTokens <= 0 || len(prev.Warnings) == 0 {
		t.Errorf("a prévia de sempre devia caber, com estimativa e com o aviso da requisição sem exemplo: %+v %d %q", prev.Fit, prev.EstimatedTokens, prev.Warnings)
	}
	c.assertCalls(t, prepCalls("repo.GetActiveAISettings", "cliente.Endpoint anthropic", "cliente.Window anthropic prazo=false")...)
	// A configuração que foi ao cliente é a que a operação leu.
	for _, cfg := range c.client.settings {
		if cfg != ai.DefaultAIProviderSettings("anthropic") {
			t.Errorf("o cliente recebeu a configuração %+v", cfg)
		}
	}
}

func TestPreviewWithoutWarningsReturnsEmptyList(t *testing.T) {
	c := newFixture()
	c.repo.requests[0].Examples = []collection.Example{{Name: "ok", Status: 200, Body: `{"id":1}`,
		Headers: []shared.KeyValue{{Key: "Content-Type", Value: "application/json"}}}}
	prev, err := c.service().PreviewMockGeneration(t.Context(), "c1", defaultRequest(), false)
	if err != nil {
		t.Fatal(err)
	}
	if prev.Warnings == nil || len(prev.Warnings) != 0 {
		t.Errorf("avisos = %#v, quer a lista vazia", prev.Warnings)
	}
}

func TestPreviewLocalProvider(t *testing.T) {
	cases := []struct {
		provider, model string
		window          llm.Window
		locale          i18n.Locale
		fit             string
		warning         string
	}{
		{"ollama", "qwen3:0.6b", llm.Window{ContextTokens: 262144}, i18n.PtBR, ai.MockGenerationFitOK, ""},
		{"ollama", "qwen3:0.6b", llm.Window{ContextTokens: 8192}, i18n.PtBR, ai.MockGenerationFitTight,
			"o pedido estimado (≈%d tokens) e a resposta podem passar da janela do modelo (%d tokens): se a resposta vier cortada, escolha menos alvos ou use um modelo com janela maior"},
		{"lmstudio", "google/gemma-4-e2b", llm.Window{ContextTokens: 8192}, i18n.PtBR, ai.MockGenerationFitTight,
			"o pedido estimado (≈%d tokens) e a resposta podem passar da janela do modelo (%d tokens): se a resposta vier cortada, escolha menos alvos ou carregue o modelo com uma janela maior"},
		{"ollama", "qwen3:0.6b", llm.Window{ContextTokens: 2000}, i18n.PtBR, ai.MockGenerationFitTooBig,
			"o pedido estimado (≈%d tokens) não cabe na janela do modelo (%d tokens): escolha menos alvos, desligue os corpos dos exemplos ou use um modelo com janela maior"},
		{"ollama", "qwen3:0.6b", llm.Window{}, i18n.PtBR, ai.MockGenerationFitUnknown,
			"não foi possível saber a janela de contexto do modelo: se a resposta vier cortada, escolha menos alvos"},
		{"lmstudio", "google/gemma-4-e2b", llm.Window{}, i18n.PtBR, ai.MockGenerationFitUnknown,
			"a janela de contexto do modelo não é conhecida (o modelo pode não estar carregado): se a resposta vier cortada, escolha menos alvos ou carregue o modelo com uma janela maior"},
		{"lmstudio", "google/gemma-4-e2b", llm.Window{}, i18n.En, ai.MockGenerationFitUnknown,
			"the model's context window is unknown (the model may not be loaded): if the response is cut off, choose fewer targets or load the model with a larger window"},
		{"ollama", "qwen3:0.6b", llm.Window{}, i18n.Es, ai.MockGenerationFitUnknown,
			"no se pudo saber la ventana de contexto del modelo: si la respuesta llega truncada, elige menos destinos"},
		// Sem modelo escolhido: a janela é desconhecida, e não há aviso.
		{"lmstudio", "", llm.Window{}, i18n.PtBR, ai.MockGenerationFitUnknown, ""},
		{"ollama", "", llm.Window{ContextTokens: 2000}, i18n.PtBR, ai.MockGenerationFitTooBig, ""},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%s %q %d %s", tc.provider, tc.model, tc.window.ContextTokens, tc.locale), func(t *testing.T) {
			c := newFixture()
			c.repo.active = tc.provider
			cfg := ai.DefaultAIProviderSettings(tc.provider)
			cfg.Model = tc.model
			c.repo.settings[tc.provider] = cfg
			c.client.window = tc.window
			ctx := i18n.WithLocale(t.Context(), tc.locale)
			genReq := defaultRequest()
			prev, err := c.service().PreviewMockGeneration(ctx, "c1", genReq, false)
			if err != nil {
				t.Fatal(err)
			}
			if prev.Provider != tc.provider || prev.Model != tc.model || prev.Endpoint != cfg.BaseURL || prev.Destination != ai.AIDestinationThisMachine ||
				prev.ContextWindow != tc.window.ContextTokens || prev.Fit != tc.fit {
				t.Errorf("prévia = %+v %+v %+v %+v janela %d fit %s", prev.Provider, prev.Model, prev.Endpoint, prev.Destination, prev.ContextWindow, prev.Fit)
			}
			genCtx, err := mockgen.Build(ctx, mockgen.Input{Collection: c.repo.collection, Requests: c.repo.requests, Request: genReq, Secrets: []string{c.token}})
			if err != nil {
				t.Fatal(err)
			}
			want := slices.Clone(genCtx.Warnings)
			if tc.warning != "" {
				w := tc.warning
				if strings.Contains(w, "%d") {
					w = fmt.Sprintf(w, prev.EstimatedTokens, tc.window.ContextTokens)
				}
				want = append(want, w)
			}
			if !slices.Equal(prev.Warnings, want) {
				t.Errorf("avisos =\n  %q\nquer\n  %q", prev.Warnings, want)
			}
			c.assertCalls(t, prepCalls("repo.GetActiveAISettings", "cliente.Endpoint "+tc.provider, "cliente.Window "+tc.provider+" prazo=true")...)
		})
	}
}

func TestLocalWindowTimeout(t *testing.T) {
	if localWindowTimeout.Seconds() != 3 {
		t.Errorf("localWindowTimeout = %v, quer 3s", localWindowTimeout)
	}
	c := newFixture()
	c.repo.active = "ollama"
	if _, err := c.service().PreviewMockGeneration(t.Context(), "c1", defaultRequest(), false); err != nil {
		t.Fatal(err)
	}
	for i, call := range c.calls {
		if !strings.HasPrefix(call, "cliente.Window") {
			continue
		}
		ctx := c.ctxs[i]
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Fatal("a janela foi pedida sem prazo")
		}
		// O prazo foi contado do começo da consulta; visto daqui, já passou
		// um pouco, e falta no máximo o prazo inteiro.
		if left := time.Until(deadline); left > localWindowTimeout || left < localWindowTimeout/2 {
			t.Errorf("faltam %v para o prazo da janela, quer perto de %v", left, localWindowTimeout)
		}
		if ctx.Err() == nil {
			t.Error("o contexto da consulta da janela continua de pé depois de a prévia voltar")
		}
	}
}

func TestPreviewWithoutAIClient(t *testing.T) {
	for provider, want := range map[string][2]string{
		"anthropic": {"", ai.AIDestinationInternet},
		"ollama":    {"http://127.0.0.1:11434", ai.AIDestinationThisMachine},
	} {
		c := newFixture()
		c.client = nil
		c.repo.active = provider
		prev, err := c.service().PreviewMockGeneration(t.Context(), "c1", defaultRequest(), false)
		if err != nil {
			t.Fatal(err)
		}
		if prev.Provider != provider || prev.Endpoint != want[0] || prev.Destination != want[1] || prev.ContextWindow != 0 ||
			prev.Fit != ai.MockGenerationFitUnknown || prev.EstimatedTokens <= 0 {
			t.Errorf("%s: prévia = %q %q janela %d fit %s tokens %d", provider, prev.Endpoint, prev.Destination, prev.ContextWindow, prev.Fit, prev.EstimatedTokens)
		}
		c.assertCalls(t, "repo.GetCollection c1", "repo.ListFolders c1", "repo.ListRequests c1", "repo.ListMocks c1",
			"repo.GetMockConfig c1", "repo.ListEnvironments c1", "repo.GetGlobals", "repo.GetActiveAISettings")
	}
}

type rejection struct {
	name       string
	setup      func(c *fixture, genReq *ai.MockGenerationRequest)
	collection string
	aiKind     string
	kind       apperr.Kind
	err        string
	calls      []string
}

func prepRejections() []rejection {
	return []rejection{
		{
			name: "o destino serviço sem o gerente, antes do banco",
			setup: func(c *fixture, p *ai.MockGenerationRequest) {
				c.manager, p.Service = nil, &ai.ServiceGeneration{}
			},
			collection: "nao-existe",
			kind:       apperr.Unavailable, err: "os serviços em contêiner não estão disponíveis nesta compilação",
		},
		{
			name: "a coleção que não existe", collection: "nao-existe",
			// O pedido ruim nem chega a ser conferido: o banco vem antes.
			setup: func(_ *fixture, p *ai.MockGenerationRequest) { p.Prompt = "" },
			kind:  apperr.NotFound, err: "buscar coleção: não encontrado",
			calls: []string{"repo.GetCollection nao-existe"},
		},
		{
			name:  "o pedido sem texto, depois do banco",
			setup: func(_ *fixture, p *ai.MockGenerationRequest) { p.Prompt = "" },
			kind:  apperr.InvalidInput, err: "escreva o pedido para a IA",
			calls: prepCalls(),
		},
		{
			name:  "o alvo que não é desta coleção",
			setup: func(_ *fixture, p *ai.MockGenerationRequest) { p.RequestIDs = []string{"de-outra"} },
			kind:  apperr.InvalidInput, err: `a requisição "de-outra" não é desta coleção`,
			calls: prepCalls(),
		},
	}
}

func assertRejection(t *testing.T, c *fixture, r rejection, err error, slotsBefore int) {
	t.Helper()
	if r.aiKind != "" {
		assertAIError(t, err, r.aiKind, r.kind, r.err)
	} else {
		assertFailure(t, err, r.kind, r.err)
		if _, isAI := errors.AsType[*Error](err); isAI {
			t.Errorf("a recusa comum saiu como falha da IA: %v", err)
		}
	}
	c.assertCalls(t, r.calls...)
	c.assertLog(t, 0)
	if n := c.slots.InFlight(); n != slotsBefore {
		t.Errorf("em andamento = %d, quer %d: a recusa não toma nem devolve vaga", n, slotsBefore)
	}
}

func TestPreviewRejectionOrder(t *testing.T) {
	rejections := append(prepRejections(),
		rejection{
			name:   "o provedor não é mais o que a tela mostrou",
			setup:  func(_ *fixture, p *ai.MockGenerationRequest) { p.Provider = "openai" },
			aiKind: ai.AIErrorChanged, kind: apperr.Conflict,
			err:   "a configuração da IA mudou desde que esta janela a leu: confira o destino e tente de novo",
			calls: prepCalls("repo.GetActiveAISettings"),
		},
		rejection{
			name:   "o modelo não é mais o que a tela mostrou",
			setup:  func(_ *fixture, p *ai.MockGenerationRequest) { p.Provider, p.Model = "anthropic", "claude-haiku-5-5" },
			aiKind: ai.AIErrorChanged, kind: apperr.Conflict,
			err:   "a configuração da IA mudou desde que esta janela a leu: confira o destino e tente de novo",
			calls: prepCalls("repo.GetActiveAISettings"),
		},
	)
	for _, r := range rejections {
		t.Run(r.name, func(t *testing.T) {
			c := newFixture()
			genReq := defaultRequest()
			r.setup(c, &genReq)
			colID := r.collection
			if colID == "" {
				colID = "c1"
			}
			_, err := c.service().PreviewMockGeneration(t.Context(), colID, genReq, false)
			assertRejection(t, c, r, err, 0)
		})
	}

	// A expectativa certa passa: o provedor e o modelo do pedido são os da
	// configuração.
	c := newFixture()
	genReq := defaultRequest()
	genReq.Provider, genReq.Model = "anthropic", "claude-opus-5-5"
	if _, err := c.service().PreviewMockGeneration(t.Context(), "c1", genReq, false); err != nil {
		t.Errorf("com a expectativa certa: %v", err)
	}
}

func TestGenerateMocksRejectionOrder(t *testing.T) {
	fill := func(c *fixture) {
		for range MaxConcurrentGenerations {
			c.slots.Acquire()
		}
	}
	noSecrets := prepCalls()
	noSecrets = noSecrets[:len(noSecrets)-1]
	rejections := append(prepRejections(),
		rejection{
			// Sem cliente e com o pedido ruim: o construtor do contexto
			// recusa antes.
			name: "o pedido sem texto, antes da falta do cliente da IA",
			setup: func(c *fixture, p *ai.MockGenerationRequest) {
				c.client, p.Prompt = nil, ""
			},
			kind: apperr.InvalidInput, err: "escreva o pedido para a IA", calls: noSecrets,
		},
		rejection{
			// Sem cliente, com a configuração trocada e sem vaga: o cliente
			// que falta vem antes de as duas serem conferidas.
			name: "o servidor sem o cliente da IA, antes da configuração",
			setup: func(c *fixture, p *ai.MockGenerationRequest) {
				c.client, p.Provider = nil, "openai"
				fill(c)
			},
			aiKind: ai.AIErrorUpstream, kind: apperr.ExternalFailure,
			err: "a integração com a IA não está disponível neste servidor", calls: noSecrets,
		},
		rejection{
			// A configuração trocada, sem vaga: a configuração vem antes.
			name: "a configuração que mudou, antes da vaga",
			setup: func(c *fixture, p *ai.MockGenerationRequest) {
				p.Model = "outro"
				fill(c)
			},
			aiKind: ai.AIErrorChanged, kind: apperr.Conflict,
			err:   "a configuração da IA mudou desde que esta janela a leu: confira o destino e tente de novo",
			calls: prepCalls("repo.GetActiveAISettings"),
		},
		rejection{
			name:   "gerações demais ao mesmo tempo",
			setup:  func(c *fixture, _ *ai.MockGenerationRequest) { fill(c) },
			aiKind: ai.AIErrorBusy, kind: apperr.TooManyRequests,
			err:   "já há 2 gerações de mocks em andamento; espere uma terminar",
			calls: prepCalls("repo.GetActiveAISettings"),
		},
	)
	for _, r := range rejections {
		t.Run(r.name, func(t *testing.T) {
			c := newFixture()
			genReq := defaultRequest()
			r.setup(c, &genReq)
			slotsBefore := c.slots.InFlight()
			colID := r.collection
			if colID == "" {
				colID = "c1"
			}
			progressCalls := 0
			_, err := c.service().GenerateMocks(t.Context(), colID, genReq, false, func(llm.Progress) { progressCalls++ })
			assertRejection(t, c, r, err, slotsBefore)
			if progressCalls != 0 {
				t.Errorf("a recusa veio depois de %d sinal(is) de progresso", progressCalls)
			}
		})
	}
}

func TestGenerateMocks(t *testing.T) {
	c := newFixture()
	c.repo.settings["anthropic"] = ai.AIProviderSettings{Provider: "anthropic", Model: "claude-sonnet-5-5", Effort: "high"}
	usage := ai.MockGenerationUsage{InputTokens: 100, OutputTokens: 200, CacheReadTokens: 50, CacheCreationTokens: 10}
	var slotsAtProvider int
	c.client.generate = func(_ context.Context, cfg ai.AIProviderSettings, _ llm.GenerateRequest, progress func(llm.Progress)) (llm.GenerateResult, error) {
		slotsAtProvider = c.slots.InFlight()
		progress(llm.Progress{Stage: ai.MockGenerationSending})
		progress(llm.Progress{Stage: ai.MockGenerationWriting, Chars: 42})
		return llm.GenerateResult{Text: defaultOutput, Model: "modelo-que-respondeu", Usage: usage}, nil
	}
	genReq := defaultRequest()
	genReq.Turns = []ai.MockGenerationTurn{{Prompt: "antes", Output: `{"mocks":[]}`}}
	var progress []llm.Progress
	result, err := c.service().GenerateMocks(t.Context(), "c1", genReq, false, func(p llm.Progress) { progress = append(progress, p) })
	if err != nil {
		t.Fatal(err)
	}

	genCtx := defaultContext(t, c, genReq)
	if want := []ai.GeneratedMock{{Target: "T1", Method: "GET", Path: "/produtos", Name: "Eco", Code: "function handle(req, ctx) { return {status: 200}; }"}}; !reflect.DeepEqual(result.Mocks, want) {
		t.Errorf("mocks = %+v, quer %+v", result.Mocks, want)
	}
	if result.Model != "modelo-que-respondeu" || result.Usage != usage || result.Output != defaultOutput || result.Notes != "ok" ||
		result.DurationMS < 0 || result.Service != nil {
		t.Errorf("resultado = %+v", result)
	}
	// Os avisos do contexto vêm primeiro, e na nuvem não há o do modelo
	// local.
	if len(genCtx.Warnings) == 0 || !slices.Equal(result.Warnings, genCtx.Warnings) {
		t.Errorf("avisos = %q, quer os do contexto: %q", result.Warnings, genCtx.Warnings)
	}
	if want := []llm.Progress{{Stage: ai.MockGenerationSending}, {Stage: ai.MockGenerationWriting, Chars: 42}}; !slices.Equal(progress, want) {
		t.Errorf("progresso = %+v, quer %+v", progress, want)
	}

	c.assertCalls(t, prepCalls("repo.GetActiveAISettings", `cliente.Generate anthropic modelo="claude-sonnet-5-5"`, "executor.CheckSyntax 1")...)
	if got := c.client.settings[len(c.client.settings)-1]; got != c.repo.settings["anthropic"] {
		t.Errorf("o provedor recebeu a configuração %+v, quer a lida: %+v", got, c.repo.settings["anthropic"])
	}
	if want := generationRequest(t.Context(), genReq, genCtx); len(c.client.requests) != 1 || !reflect.DeepEqual(c.client.requests[0], want) {
		t.Errorf("o pedido ao provedor não é o do contexto montado:\n  %+v", c.client.requests)
	}
	if slotsAtProvider != 1 {
		t.Errorf("com o provedor trabalhando, %d vaga(s) tomada(s), quer 1", slotsAtProvider)
	}
	if n := c.slots.InFlight(); n != 0 {
		t.Errorf("a geração voltou com %d vaga(s) tomada(s)", n)
	}
	c.assertLog(t, 1, "level=INFO", "mocks gerados", "collection=c1", "provider=anthropic", "model=modelo-que-respondeu", "mocks=1",
		"service_files=0", "input_tokens=100", "output_tokens=200", "duration=")
}

func TestGenerateMocksChecksSyntax(t *testing.T) {
	c := newFixture()
	c.executor.syntaxErr = &ai.MockSyntaxError{Message: "SyntaxError: Unexpected end of input", Line: 1, Column: 30}
	result, err := c.service().GenerateMocks(t.Context(), "c1", defaultRequest(), false, func(llm.Progress) {})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Mocks) != 1 || !reflect.DeepEqual(result.Mocks[0].Error, c.executor.syntaxErr) {
		t.Errorf("mocks = %+v, quer o erro de sintaxe no mock", result.Mocks)
	}

	c = newFixture()
	c.executor = nil
	result, err = c.service().GenerateMocks(t.Context(), "c1", defaultRequest(), false, func(llm.Progress) {})
	if err != nil {
		t.Fatal(err)
	}
	// Os avisos saem na ordem: os do contexto (a requisição sem exemplo) e,
	// depois deles, os da leitura da saída.
	warnings := append(slices.Clone(defaultContext(t, c, defaultRequest()).Warnings),
		"a sintaxe do código não foi conferida: o executor de mocks com código não está disponível")
	if len(result.Mocks) != 1 || result.Mocks[0].Error != nil || len(warnings) < 2 || !slices.Equal(result.Warnings, warnings) {
		t.Errorf("sem executor: mocks = %+v, avisos = %q, quer %q", result.Mocks, result.Warnings, warnings)
	}
	c.assertCalls(t, prepCalls("repo.GetActiveAISettings", `cliente.Generate anthropic modelo="claude-opus-5-5"`)...)
}

type slotsDuringCheck struct {
	*fakeExecutor
	slots *Slots
	held  int
}

func (v *slotsDuringCheck) CheckSyntax(ctx context.Context, codes []string) ([]*ai.MockSyntaxError, error) {
	v.held = v.slots.InFlight()
	return v.fakeExecutor.CheckSyntax(ctx, codes)
}

func TestSlotHeldUntilSyntaxCheck(t *testing.T) {
	c := newFixture()
	checker := &slotsDuringCheck{fakeExecutor: c.executor, slots: c.slots, held: -1}
	s := NewService(c.repo, c.client, checker, c.manager, c.slots, c.token, slog.New(slog.DiscardHandler))
	if _, err := s.GenerateMocks(t.Context(), "c1", defaultRequest(), false, func(llm.Progress) {}); err != nil {
		t.Fatal(err)
	}
	if checker.held != 1 {
		t.Errorf("na conferência da sintaxe havia %d vaga(s) tomada(s), quer 1", checker.held)
	}
	if n := c.slots.InFlight(); n != 0 {
		t.Errorf("a geração voltou com %d vaga(s) tomada(s)", n)
	}
}

func TestGenerateMocksWarnsOnLocalModel(t *testing.T) {
	const serviceOutput = `{"runtime":"node","name":"Loja","files":[{"path":"server.js","content":"const http = require('node:http');\n"}],"remove":[],"notes":"Feito."}`
	cases := []struct {
		name    string
		locale  i18n.Locale
		service bool
		warning string
		files   string
	}{
		{"mocks", i18n.PtBR, false, "modelo local: confira e teste cada mock", "service_files=0"},
		{"mocks, em inglês", i18n.En, false, "local model: check and test each mock", "service_files=0"},
		{"serviço", i18n.PtBR, true, "modelo local: confira os arquivos e o console do serviço", "service_files=1"},
		{"serviço, em espanhol", i18n.Es, true, "modelo local: revisa los archivos y la consola del servicio", "service_files=1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newFixture()
			c.repo.active = "lmstudio"
			c.repo.settings["lmstudio"] = ai.AIProviderSettings{Provider: "lmstudio", Model: "google/gemma-4-e2b", BaseURL: "http://127.0.0.1:1234"}
			genReq := defaultRequest()
			if tc.service {
				genReq.Service = &ai.ServiceGeneration{}
				c.client.generate = func(_ context.Context, cfg ai.AIProviderSettings, _ llm.GenerateRequest, _ func(llm.Progress)) (llm.GenerateResult, error) {
					return llm.GenerateResult{Text: serviceOutput, Model: cfg.Model}, nil
				}
			}
			result, err := c.service().GenerateMocks(i18n.WithLocale(t.Context(), tc.locale), "c1", genReq, false, func(llm.Progress) {})
			if err != nil {
				t.Fatal(err)
			}
			if n := len(result.Warnings); n == 0 || result.Warnings[n-1] != tc.warning {
				t.Errorf("avisos = %q, quer %q no fim", result.Warnings, tc.warning)
			}
			if (result.Service != nil) != tc.service {
				t.Errorf("serviço no resultado: %+v", result.Service)
			}
			c.assertLog(t, 1, "mocks gerados", "provider=lmstudio", tc.files)
		})
	}

	// Na nuvem o aviso não existe, também no destino serviço.
	c := newFixture()
	result, err := c.service().GenerateMocks(t.Context(), "c1", defaultRequest(), false, func(llm.Progress) {})
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(result.Warnings, func(a string) bool { return strings.Contains(a, "modelo local") }) {
		t.Errorf("aviso do modelo local na nuvem: %q", result.Warnings)
	}
}

func TestGenerateMocksWithoutWarningsReturnsEmptyList(t *testing.T) {
	c := newFixture()
	c.repo.requests[0].Examples = []collection.Example{{Name: "ok", Status: 200, Body: `{"id":1}`,
		Headers: []shared.KeyValue{{Key: "Content-Type", Value: "application/json"}}}}
	result, err := c.service().GenerateMocks(t.Context(), "c1", defaultRequest(), false, func(llm.Progress) {})
	if err != nil {
		t.Fatal(err)
	}
	if result.Warnings == nil || len(result.Warnings) != 0 {
		t.Errorf("avisos = %#v, quer a lista vazia", result.Warnings)
	}
}

func TestGenerateMocksProviderFailure(t *testing.T) {
	cases := []struct {
		name   string
		fail   error
		aiKind string
		kind   apperr.Kind
	}{
		{"sem credencial", &llm.Error{Kind: ai.AIErrorNoCredential, Err: errors.New("grave uma chave de API")}, ai.AIErrorNoCredential, apperr.Conflict},
		{"contexto que não cabe", &llm.Error{Kind: ai.AIErrorContext, Err: errors.New("grave uma chave de API")}, ai.AIErrorContext, apperr.Unprocessable},
		{"sobrecarregado", &llm.Error{Kind: ai.AIErrorOverloaded, Err: errors.New("grave uma chave de API")}, ai.AIErrorOverloaded, apperr.ExternalFailure},
		{"sem tipo", errors.New("grave uma chave de API"), ai.AIErrorUpstream, apperr.ExternalFailure},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newFixture()
			c.errs["cliente.Generate"] = tc.fail
			_, err := c.service().GenerateMocks(t.Context(), "c1", defaultRequest(), false, func(llm.Progress) {})
			assertAIError(t, err, tc.aiKind, tc.kind, "grave uma chave de API")
			if _, isInvalid := errors.AsType[*InvalidOutput](err); isInvalid {
				t.Error("a falha do provedor saiu como saída inválida")
			}
			c.assertCalls(t, prepCalls("repo.GetActiveAISettings", `cliente.Generate anthropic modelo="claude-opus-5-5"`)...)
			c.assertLog(t, 1, "level=WARN", "geração de mocks falhou", "collection=c1", "provider=anthropic", "type="+tc.aiKind)
			if strings.Contains(c.log.String(), "grave uma chave") {
				t.Errorf("a mensagem do provedor foi para o log:\n%s", c.log.String())
			}
			if n := c.slots.InFlight(); n != 0 {
				t.Errorf("a falha deixou %d vaga(s) tomada(s)", n)
			}
		})
	}
}

func TestGenerateMocksUnreadableOutput(t *testing.T) {
	c := newFixture()
	c.client.generate = func(context.Context, ai.AIProviderSettings, llm.GenerateRequest, func(llm.Progress)) (llm.GenerateResult, error) {
		return llm.GenerateResult{Text: "não é json", Model: "m"}, nil
	}
	result, err := c.service().GenerateMocks(t.Context(), "c1", defaultRequest(), false, func(llm.Progress) {})
	invalid, ok := errors.AsType[*InvalidOutput](err)
	if !ok {
		t.Fatalf("erro = %v (%T), quer um InvalidOutput", err, err)
	}
	failure := assertAIError(t, err, ai.AIErrorUpstream, apperr.ExternalFailure, "a resposta do modelo não é o JSON esperado")
	if invalid.Reason != failure {
		t.Error("a falha da IA alcançada pelo erro não é a do InvalidOutput")
	}
	if got := failure.Reason(i18n.En); got != "the model's response is not the expected JSON" {
		t.Errorf("motivo em inglês = %q", got)
	}
	if !reflect.DeepEqual(result, ai.MockGenerationResult{}) {
		t.Errorf("a saída inválida devolveu um rascunho: %+v", result)
	}
	c.assertLog(t, 0)
	if n := c.slots.InFlight(); n != 0 {
		t.Errorf("a saída inválida deixou %d vaga(s) tomada(s)", n)
	}
}

func TestGenerateMocksCanceledByCaller(t *testing.T) {
	for name, providerErr := range map[string]error{
		"o provedor ainda respondeu": nil,
		"o provedor falhou":          &llm.Error{Kind: ai.AIErrorNetwork, Err: errors.New("conexão cortada")},
	} {
		t.Run(name, func(t *testing.T) {
			c := newFixture()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			c.client.generate = func(context.Context, ai.AIProviderSettings, llm.GenerateRequest, func(llm.Progress)) (llm.GenerateResult, error) {
				cancel()
				return llm.GenerateResult{Text: defaultOutput, Model: "m"}, providerErr
			}
			result, err := c.service().GenerateMocks(ctx, "c1", defaultRequest(), false, func(llm.Progress) {})
			aborted, ok := errors.AsType[*AbortedError](err)
			if !ok {
				t.Fatalf("erro = %v (%T), quer um AbortedError", err, err)
			}
			if !errors.Is(aborted.Err, context.Canceled) || aborted.Error() != context.Canceled.Error() || !errors.Is(err, context.Canceled) {
				t.Errorf("a desistência leva %v, quer o motivo por que o contexto caiu", aborted.Err)
			}
			if _, isAI := errors.AsType[*Error](err); isAI {
				t.Error("a desistência saiu como falha da IA")
			}
			if !reflect.DeepEqual(result, ai.MockGenerationResult{}) {
				t.Errorf("a desistência devolveu um rascunho: %+v", result)
			}
			c.assertCalls(t, prepCalls("repo.GetActiveAISettings", `cliente.Generate anthropic modelo="claude-opus-5-5"`)...)
			c.assertLog(t, 0)
			if n := c.slots.InFlight(); n != 0 {
				t.Errorf("a desistência deixou %d vaga(s) tomada(s)", n)
			}
		})
	}
}

func TestGenerateMocksServiceTarget(t *testing.T) {
	c := newFixture()
	c.client.generate = func(_ context.Context, cfg ai.AIProviderSettings, _ llm.GenerateRequest, _ func(llm.Progress)) (llm.GenerateResult, error) {
		return llm.GenerateResult{Text: `{"runtime":"node","name":"Loja","files":[{"path":"server.js","content":"x\n"}],"remove":[],"notes":"Feito."}`, Model: cfg.Model}, nil
	}
	genReq := defaultRequest()
	genReq.Service = &ai.ServiceGeneration{}
	result, err := c.service().GenerateMocks(t.Context(), "c1", genReq, false, func(llm.Progress) {})
	if err != nil {
		t.Fatal(err)
	}
	if result.Service == nil || result.Service.Preset != "node" || len(result.Service.Files) != 1 || len(result.Mocks) != 0 {
		t.Errorf("resultado = %+v", result)
	}
	if req := c.client.requests[0]; req.System != mockgen.ServiceSystemPrompt() || !strings.Contains(req.Context, "# Service") {
		t.Errorf("o pedido ao provedor não é o do serviço: %.200s", req.System)
	}
	// No serviço não há conferência de sintaxe: o executor não é chamado.
	c.assertCalls(t, prepCalls("repo.ListServices c1 conteúdo=false", "gerente.Presets",
		"repo.GetActiveAISettings", `cliente.Generate anthropic modelo="claude-opus-5-5"`)...)
}

func TestRepositoryErrorsInGeneration(t *testing.T) {
	ops := map[string]func(s *Service, genReq ai.MockGenerationRequest) error{
		"prévia": func(s *Service, genReq ai.MockGenerationRequest) error {
			_, err := s.PreviewMockGeneration(t.Context(), "c1", genReq, false)
			return err
		},
		"geração": func(s *Service, genReq ai.MockGenerationRequest) error {
			_, err := s.GenerateMocks(t.Context(), "c1", genReq, false, func(llm.Progress) {})
			return err
		},
	}
	prep := prepCalls()
	cases := []struct {
		fail, errCtx string
		upTo         int
		extras       []string
		withService  bool
	}{
		{fail: "repo.GetCollection", errCtx: "buscar coleção", upTo: 1},
		{fail: "repo.ListFolders", errCtx: "listar pastas", upTo: 2},
		{fail: "repo.ListRequests", errCtx: "listar requisições", upTo: 3},
		{fail: "repo.ListMocks", errCtx: "listar mocks", upTo: 4},
		{fail: "repo.GetMockConfig", errCtx: "buscar configuração do mock", upTo: 5},
		{fail: "repo.ListEnvironments", errCtx: "listar ambientes", upTo: 6},
		{fail: "repo.GetGlobals", errCtx: "buscar globais", upTo: 7},
		{fail: "repo.ListServices", errCtx: "listar serviços", upTo: 8, extras: []string{"repo.ListServices c1 conteúdo=false"}, withService: true},
		{fail: "repo.GetActiveAISettings", errCtx: "buscar configuração da IA", upTo: 8, extras: []string{"repo.GetActiveAISettings"}},
	}
	for name, call := range ops {
		for _, tc := range cases {
			t.Run(name+": "+tc.fail, func(t *testing.T) {
				genReq := defaultRequest()
				if tc.withService {
					genReq.Service = &ai.ServiceGeneration{}
				}
				calls := append(slices.Clone(prep[:tc.upTo]), tc.extras...)
				assertRepoErrors(t, func(s *Service) error { return call(s, genReq) }, tc.fail, 1, tc.errCtx, calls)
			})
		}
	}
}

func TestServiceTargetWithoutManagerReturnsUnavailable(t *testing.T) {
	c := newFixture()
	c.manager = nil
	genReq := defaultRequest()
	genReq.Service = &ai.ServiceGeneration{}
	if _, err := c.service().PreviewMockGeneration(t.Context(), "c1", genReq, false); err != appsvc.ErrUnavailable {
		t.Errorf("prévia = %v, quer appsvc.ErrUnavailable", err)
	}
	if _, err := c.service().GenerateMocks(t.Context(), "c1", genReq, false, func(llm.Progress) {}); err != appsvc.ErrUnavailable {
		t.Errorf("geração = %v, quer appsvc.ErrUnavailable", err)
	}
	// Sem service no pedido, a falta do gerente não importa.
	if _, err := c.service().PreviewMockGeneration(t.Context(), "c1", defaultRequest(), false); err != nil {
		t.Errorf("prévia dos mocks sem gerente: %v", err)
	}
}
