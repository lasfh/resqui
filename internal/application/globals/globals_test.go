package globals

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type callerMarker struct{}

type fakeRepo struct {
	failures map[string]error
	calls    []string
	contexts []string
	saved    []shared.KeyValue
}

func (r *fakeRepo) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	r.calls = append(r.calls, call)
	method, _, _ := strings.Cut(call, " ")
	state := "vale"
	if ctx.Err() != nil {
		state = "caiu"
	}
	if ctx.Value(callerMarker{}) == nil {
		state += ", e não saiu do contexto de quem pediu"
	}
	r.contexts = append(r.contexts, method+": "+state)
	return r.failures[method]
}

var savedAt = shared.NewTimestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))

var resavedAt = shared.NewTimestamp(time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC))

func storedGlobals() environment.Globals {
	return environment.Globals{
		Variables: []shared.KeyValue{{Key: "a", Value: "1", Enabled: true}, {Key: "s", Value: "x", Enabled: true, Secret: true}},
		UpdatedAt: savedAt,
	}
}

func keysOf[T any](list []T, keyFn func(T) string) []string {
	keys := make([]string, len(list))
	for i, v := range list {
		keys[i] = keyFn(v)
	}
	return keys
}

func (r *fakeRepo) GetGlobals(ctx context.Context) (environment.Globals, error) {
	if err := r.record(ctx, "GetGlobals"); err != nil {
		return environment.Globals{}, err
	}
	return storedGlobals(), nil
}

func (r *fakeRepo) SaveGlobals(ctx context.Context, vars []shared.KeyValue) (environment.Globals, error) {
	if err := r.record(ctx, "SaveGlobals %q nula=%t", keysOf(vars, func(v shared.KeyValue) string { return v.Key }), vars == nil); err != nil {
		return environment.Globals{}, err
	}
	r.saved = vars
	return environment.Globals{Variables: vars, UpdatedAt: resavedAt}, nil
}

func (r *fakeRepo) MergeGlobalVariables(ctx context.Context, patches []shared.VariablePatch) (*shared.MergeResult, error) {
	keys := keysOf(patches, func(v shared.VariablePatch) string { return v.Key })
	if err := r.record(ctx, "MesclarVariaveisGlobais %q", keys); err != nil {
		return nil, err
	}
	return &shared.MergeResult{
		Name:      "Globais",
		Variables: []shared.KeyValue{{Key: "token", Value: "abc", Enabled: true}},
		Report:    shared.MergeReport{Created: keys},
	}, nil
}

func callerCtx(t *testing.T) context.Context {
	t.Helper()
	return context.WithValue(t.Context(), callerMarker{}, t.Name())
}

func assertFailure(t *testing.T, err error, kind apperr.Kind, msg string) {
	t.Helper()
	if err == nil {
		t.Fatalf("sem erro; queria %q", msg)
	}
	if err.Error() != msg {
		t.Errorf("mensagem = %q, quer %q", err.Error(), msg)
	}
	if got := apperr.KindOf(err); got != kind {
		t.Errorf("tipo = %d, quer %d", got, kind)
	}
}

func TestGet(t *testing.T) {
	repo := &fakeRepo{}
	g, err := NewService(repo).Get(callerCtx(t))
	if err != nil || !reflect.DeepEqual(g, storedGlobals()) {
		t.Errorf("Get = %+v, %v", g, err)
	}
	if want := []string{"GetGlobals"}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
}

func TestUpdate(t *testing.T) {
	newVars := []shared.KeyValue{{Key: "b", Value: "2", Enabled: true}}
	clientDate := shared.NewTimestamp(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
	cases := []struct {
		name    string
		payload dto.GlobalsPayload
		present dto.PresentFields
		want    environment.Globals
		calls   []string
	}{
		{
			"a lista que vem substitui a gravada por inteiro",
			dto.GlobalsPayload{Variables: newVars}, dto.PresentFields{"variables": true},
			environment.Globals{Variables: newVars, UpdatedAt: resavedAt}, []string{`SaveGlobals ["b"] nula=false`},
		},
		{
			"a lista vazia esvazia",
			dto.GlobalsPayload{Variables: []shared.KeyValue{}}, dto.PresentFields{"variables": true},
			environment.Globals{Variables: []shared.KeyValue{}, UpdatedAt: resavedAt}, []string{"SaveGlobals [] nula=false"},
		},
		{
			`"variables": null é a lista vazia`,
			dto.GlobalsPayload{}, dto.PresentFields{"variables": true},
			environment.Globals{Variables: []shared.KeyValue{}, UpdatedAt: resavedAt}, []string{"SaveGlobals [] nula=false"},
		},
		{
			"a data de quem leu é aceita e ignorada",
			dto.GlobalsPayload{Variables: newVars, UpdatedAt: clientDate}, dto.PresentFields{"variables": true, "updatedAt": true},
			environment.Globals{Variables: newVars, UpdatedAt: resavedAt}, []string{`SaveGlobals ["b"] nula=false`},
		},
		{
			"a presença casa sem distinguir a caixa, como o decodificador",
			dto.GlobalsPayload{Variables: newVars}, dto.PresentFields{"VARIABLES": true},
			environment.Globals{Variables: newVars, UpdatedAt: resavedAt}, []string{`SaveGlobals ["b"] nula=false`},
		},
		{
			"sem variables no corpo nada muda: volta o que está gravado",
			dto.GlobalsPayload{}, dto.PresentFields{}, storedGlobals(), []string{"GetGlobals"},
		},
		{
			"só a data no corpo: nada muda",
			dto.GlobalsPayload{UpdatedAt: clientDate}, dto.PresentFields{"updatedAt": true}, storedGlobals(), []string{"GetGlobals"},
		},
		{
			// O que decide é a presença, e não o que a lista traz: sem a chave,
			// a lista que estiver no corpo não é gravada.
			"o que não veio não é gravado, tenha o valor que tiver",
			dto.GlobalsPayload{Variables: newVars}, nil, storedGlobals(), []string{"GetGlobals"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			g, err := NewService(repo).Update(callerCtx(t), c.payload, c.present)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(g, c.want) {
				t.Errorf("devolveu %+v\nquer     %+v", g, c.want)
			}
			if !slices.Equal(repo.calls, c.calls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, c.calls)
			}
		})
	}
}

func TestPatchVariables(t *testing.T) {
	unmarkSecret := []shared.VariablePatch{{Key: "token", Value: "abc", Secret: new(false)}}

	for locale, name := range map[i18n.Locale]string{"": "Globais", i18n.PtBR: "Globais", i18n.En: "Globals", i18n.Es: "Globales"} {
		t.Run("no idioma "+string(locale), func(t *testing.T) {
			repo := &fakeRepo{}
			ctx := callerCtx(t)
			if locale != "" {
				ctx = i18n.WithLocale(ctx, locale)
			}
			resp, err := NewService(repo).PatchVariables(ctx, unmarkSecret, false)
			if err != nil {
				t.Fatal(err)
			}
			want := dto.VariablesMergeResponse{
				Name:      name,
				Variables: []shared.KeyValue{{Key: "token", Value: "abc", Enabled: true}},
				Created:   []string{"token"},
			}
			if !reflect.DeepEqual(resp, want) {
				t.Errorf("resposta = %+v\nquer       %+v", resp, want)
			}
			if wantCalls := []string{`MesclarVariaveisGlobais ["token"]`}; !slices.Equal(repo.calls, wantCalls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, wantCalls)
			}
		})
	}

	rejections := []struct {
		name    string
		patches []shared.VariablePatch
		fromMCP bool
		kind    apperr.Kind
		msg     string
	}{
		{"nenhuma variável", nil, false, apperr.InvalidInput, "informe ao menos uma variável"},
		{"variável sem nome", []shared.VariablePatch{{Value: "x"}}, false, apperr.InvalidInput, "toda variável precisa de um nome"},
		{"tirar a marca de segredo pelo MCP", unmarkSecret, true, apperr.Forbidden, "a marca de segredo só pode ser retirada pela interface"},
	}
	for _, c := range rejections {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			resp, err := NewService(repo).PatchVariables(callerCtx(t), c.patches, c.fromMCP)
			assertFailure(t, err, c.kind, c.msg)
			if !reflect.DeepEqual(resp, dto.VariablesMergeResponse{}) || len(repo.calls) != 0 {
				t.Errorf("recusado, e devolveu %+v ou foi ao repositório: %q", resp, repo.calls)
			}
		})
	}
}

func TestRepositoryErrors(t *testing.T) {
	disk := errors.New("disco cheio")
	cases := []struct {
		name   string
		method string
		ctxMsg string
		call   func(context.Context, *Service) error
		calls  []string
	}{
		{
			"Get", "GetGlobals", "buscar variáveis globais",
			func(ctx context.Context, s *Service) error { _, err := s.Get(ctx); return err },
			[]string{"GetGlobals"},
		},
		{
			// Sem variables no corpo o PUT só lê, e a falha é a da leitura.
			"Update, sem variables no corpo", "GetGlobals", "buscar variáveis globais",
			func(ctx context.Context, s *Service) error {
				_, err := s.Update(ctx, dto.GlobalsPayload{}, dto.PresentFields{})
				return err
			},
			[]string{"GetGlobals"},
		},
		{
			"Update", "SaveGlobals", "salvar variáveis globais",
			func(ctx context.Context, s *Service) error {
				_, err := s.Update(ctx, dto.GlobalsPayload{}, dto.PresentFields{"variables": true})
				return err
			},
			[]string{"SaveGlobals [] nula=false"},
		},
		{
			"PatchVariables", "MesclarVariaveisGlobais", "definir variáveis",
			func(ctx context.Context, s *Service) error {
				_, err := s.PatchVariables(ctx, []shared.VariablePatch{{Key: "a"}}, false)
				return err
			},
			[]string{`MesclarVariaveisGlobais ["a"]`},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{failures: map[string]error{c.method: disk}}
			err := c.call(callerCtx(t), NewService(repo))
			assertFailure(t, err, apperr.Internal, c.ctxMsg+": disco cheio")
			if !errors.Is(err, disk) {
				t.Errorf("a causa se perdeu: %v", err)
			}
			if !slices.Equal(repo.calls, c.calls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, c.calls)
			}

			repo = &fakeRepo{failures: map[string]error{c.method: shared.ErrNotFound}}
			assertFailure(t, c.call(callerCtx(t), NewService(repo)), apperr.NotFound, c.ctxMsg+": não encontrado")
		})
	}
}
