package run

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/domain/collection"
)

type callerKey struct{}

func contextState(ctx context.Context) string {
	state := "vale"
	if ctx.Err() != nil {
		state = "caiu"
	}
	if ctx.Value(callerKey{}) == nil {
		state += ", e não saiu do contexto de quem pediu"
	}
	return state
}

func fullWriteFixture(failures map[string]error) *fixture {
	f := newFixture(failures)
	f.repo.collection.Options.CookieJar = true
	f.repo.request.Body = collection.Body{Mode: collection.BodyBinary, FileID: "a1"}
	f.engine.result.Mutations = []engine.Mutation{
		{Scope: engine.ScopeCollection, Key: "a", Value: "1"},
		{Scope: engine.ScopeEnvironment, Key: "b", Value: "2"},
		{Scope: engine.ScopeGlobals, Key: "c", Value: "3"},
	}
	return f
}

// Leituras e engine recebem o contexto do chamador ("caiu"); gravações
// secundárias usam context.WithoutCancel ("vale", preservando valores).
func TestContextPerCall(t *testing.T) {
	reads := []string{"GetCollection: caiu", "ListJarCookies: caiu", "FolderChain: caiu", "GetEnvironment: caiu", "GetGlobals: caiu"}
	execution := slices.Concat(reads, []string{"Resolve: caiu", "Execute: caiu",
		"SaveJarCookies: vale", "MesclarVariaveisColecao: vale", "MesclarVariaveisAmbiente: vale", "MesclarVariaveisGlobais: vale", "AddHistory: vale"})
	cases := []struct {
		name string
		call func(ctx context.Context, f *fixture) error
		want []string
	}{
		{
			name: "buscar a requisição salva",
			call: func(ctx context.Context, f *fixture) error {
				_, err := f.svc.GetRequest(ctx, "r1")
				return err
			},
			want: []string{"GetRequest: caiu"},
		},
		{
			name: "executar a salva",
			call: func(ctx context.Context, f *fixture) error {
				_, err := f.svc.Saved(ctx, f.repo.request, dto.RunPayload{EnvironmentID: "e1"}, nil)
				return err
			},
			want: execution,
		},
		{
			name: "executar a avulsa",
			call: func(ctx context.Context, f *fixture) error {
				_, err := f.svc.AdHoc(ctx, dto.RunPayload{Request: f.repo.request, EnvironmentID: "e1"}, nil)
				return err
			},
			want: execution,
		},
		{
			// Montar não executa nem grava: são só as leituras e o engine.
			name: "preparar",
			call: func(ctx context.Context, f *fixture) error {
				_, err := f.svc.Prepare(ctx, f.repo.request, dto.RunPayload{EnvironmentID: "e1"})
				return err
			},
			want: slices.Concat(reads, []string{"Prepare: caiu"}),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := fullWriteFixture(nil)
			ctx, cancel := context.WithCancel(context.WithValue(t.Context(), callerKey{}, tc.name))
			cancel()
			if err := tc.call(ctx, f); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(f.seen, tc.want) {
				t.Errorf("os contextos recebidos foram\n  %s\nquer\n  %s", strings.Join(f.seen, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}

type contextCaptureHandler struct {
	seen []string
}

func (l *contextCaptureHandler) Enabled(context.Context, slog.Level) bool { return true }

func (l *contextCaptureHandler) Handle(ctx context.Context, r slog.Record) error {
	l.seen = append(l.seen, r.Message+": "+contextState(ctx))
	return nil
}

func (l *contextCaptureHandler) WithAttrs([]slog.Attr) slog.Handler { return l }

func (l *contextCaptureHandler) WithGroup(string) slog.Handler { return l }

// Avisos de gravações secundárias devem levar o contexto desacoplado (WithoutCancel).
func TestWriteWarningsUseDetachedContext(t *testing.T) {
	disk := errors.New("disco cheio")
	f := fullWriteFixture(map[string]error{
		"SaveJarCookies": disk, "MesclarVariaveisColecao": disk, "MesclarVariaveisAmbiente": disk,
		"MesclarVariaveisGlobais": disk, "AddHistory": disk,
	})
	log := &contextCaptureHandler{}
	svc := NewService(f.repo, f.engine, fakeFiles{f.logBook}, f.counter, slog.New(log))

	ctx, cancel := context.WithCancel(context.WithValue(t.Context(), callerKey{}, "os avisos"))
	cancel()
	if _, err := svc.Saved(ctx, f.repo.request, dto.RunPayload{EnvironmentID: "e1"}, nil); err != nil {
		t.Fatal(err)
	}
	const variables = "não foi possível gravar as variáveis alteradas pelos scripts: vale"
	want := []string{"não foi possível guardar os cookies: vale", variables, variables, variables, "não foi possível gravar o histórico: vale"}
	if !slices.Equal(log.seen, want) {
		t.Errorf("os registros do log foram\n  %s\nquer\n  %s", strings.Join(log.seen, "\n  "), strings.Join(want, "\n  "))
	}
}
