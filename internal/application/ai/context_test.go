package ai

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
)

type callerKey struct{}

// Garante que todas as chamadas a repositório, cliente IA e executor propaguem
// o contexto recebido (para cancelamento e idioma).
func TestAllCallsPropagateCallerContext(t *testing.T) {
	type scenario struct {
		name  string
		setup func(c *fixture)
		call  func(ctx context.Context, s *Service) error
		want  []string
	}
	var scenarios []scenario
	for _, name := range slices.Sorted(maps.Keys(operations(t.Context(), false))) {
		scenarios = append(scenarios, scenario{
			name: name,
			call: func(ctx context.Context, s *Service) error { return operations(ctx, false)[name](s) },
		})
	}
	withHistory := defaultRequest()
	withHistory.IncludeLastResponses = true
	revision := defaultRequest()
	revision.Service = &ai.ServiceGeneration{ServiceID: "s1"}
	scenarios = append(scenarios,
		scenario{
			name: "a prévia com as últimas respostas do histórico",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.PreviewMockGeneration(ctx, "c1", withHistory, false)
				return err
			},
			want: []string{"repo.LastResponses", "repo.LastStreams"},
		},
		scenario{
			name: "a prévia da revisão de um serviço",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.PreviewMockGeneration(ctx, "c1", revision, false)
				return err
			},
			want: []string{"repo.ListServices"},
		},
		scenario{
			name:  "a prévia num provedor local, com a janela pedida com prazo",
			setup: func(c *fixture) { c.repo.active = "ollama" },
			call: func(ctx context.Context, s *Service) error {
				_, err := s.PreviewMockGeneration(ctx, "c1", defaultRequest(), false)
				return err
			},
			want: []string{"cliente.Window"},
		},
		scenario{
			name: "a troca de provedor",
			call: func(ctx context.Context, s *Service) error {
				provider, model := "openai", "gpt-6.3-astra"
				_, err := s.Update(ctx, ai.AISettingsUpdate{Provider: &provider, Model: &model}, false)
				return err
			},
			want: []string{"repo.SaveAIProviderSettings", "repo.SetActiveAIProvider"},
		},
		scenario{
			name: "a lista guardada de modelos",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.ListModels(ctx, "", false, false)
				return err
			},
			want: []string{"cliente.KnownModels"},
		},
	)
	seen := map[string]bool{}
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			c := newFixture()
			if sc.setup != nil {
				sc.setup(c)
			}
			ctx, cancel := context.WithCancel(context.WithValue(t.Context(), callerKey{}, sc.name))
			defer cancel()
			if err := sc.call(ctx, c.service()); err != nil {
				t.Fatal(err)
			}
			here := map[string]bool{}
			for i, gotCtx := range c.ctxs {
				if gotCtx == nil {
					continue
				}
				method, _, _ := strings.Cut(c.calls[i], " ")
				here[method], seen[method] = true, true
				if gotCtx.Value(callerKey{}) != sc.name {
					t.Errorf("%s recebeu um contexto que não saiu do de quem pediu", c.calls[i])
				}
				// A janela local usa um subcontexto cancelado ao retornar.
				if err := gotCtx.Err(); err != nil && !strings.HasPrefix(c.calls[i], "cliente.Window ollama") {
					t.Errorf("%s recebeu um contexto que já caiu (%v)", c.calls[i], err)
				}
			}
			if len(here) == 0 {
				t.Fatal("o cenário não fez chamada nenhuma com contexto")
			}
			for _, method := range sc.want {
				if !here[method] {
					t.Errorf("o cenário não chegou a %s", method)
				}
			}
			cancel()
			for i, gotCtx := range c.ctxs {
				if gotCtx != nil && gotCtx.Err() == nil {
					t.Errorf("%s recebeu um contexto que não cai com o de quem pediu", c.calls[i])
				}
			}
		})
	}
	// 23 métodos do repositório + 7 do cliente IA com contexto + 1 do executor.
	if len(seen) != 31 {
		t.Errorf("%d métodos conferidos, quer 31: %v", len(seen), slices.Sorted(maps.Keys(seen)))
	}
}

type seenLogs struct {
	entries []string
}

type contextCheckingHandler struct{ l *seenLogs }

func (h contextCheckingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h contextCheckingHandler) Handle(ctx context.Context, r slog.Record) error {
	origin := "de fundo"
	if ctx.Value(callerKey{}) != nil {
		origin = "de quem pediu"
	}
	h.l.entries = append(h.l.entries, r.Message+": "+origin)
	return nil
}

func (h contextCheckingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

func (h contextCheckingHandler) WithGroup(string) slog.Handler { return h }

func TestLogRecordPropagatesCallerContext(t *testing.T) {
	withHistory := defaultRequest()
	withHistory.IncludeLastResponses = true
	cases := []struct {
		name   string
		fail   string
		genReq ai.MockGenerationRequest
		want   []string
	}{
		{name: "a geração que deu certo", genReq: defaultRequest(), want: []string{"mocks gerados: de quem pediu"}},
		{name: "a geração que o provedor recusou", fail: "cliente.Generate", genReq: defaultRequest(),
			want: []string{"geração de mocks falhou: de quem pediu"}},
		{name: "as respostas do histórico que não se leem", fail: "repo.LastResponses", genReq: withHistory,
			want: []string{"não foi possível ler as últimas respostas do histórico para a geração de mocks: de quem pediu", "mocks gerados: de quem pediu"}},
		{name: "as sessões em fluxo do histórico que não se leem", fail: "repo.LastStreams", genReq: withHistory,
			want: []string{"não foi possível ler as últimas sessões em fluxo do histórico para a geração de mocks: de quem pediu", "mocks gerados: de quem pediu"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newFixture()
			if tc.fail != "" {
				c.errs[tc.fail] = errDisk
			}
			logs := &seenLogs{}
			s := NewService(c.repo, c.client, c.executor, c.manager, c.slots, c.token, slog.New(contextCheckingHandler{logs}))
			ctx := context.WithValue(t.Context(), callerKey{}, tc.name)
			_, err := s.GenerateMocks(ctx, "c1", tc.genReq, false, func(llm.Progress) {})
			if _, isAI := errors.AsType[*Error](err); err != nil && !isAI {
				t.Fatal(err)
			}
			if !slices.Equal(logs.entries, tc.want) {
				t.Errorf("os registros do log foram\n  %s\nquer\n  %s", strings.Join(logs.entries, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}
