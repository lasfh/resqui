package mock

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestCollectionRoutes(t *testing.T) {
	f := newFixture()
	disabled := fixedMock("m3", "desligado")
	disabled.Enabled = false
	other := fixedMock("m4", "outro")
	other.Path = "/achado" // a mesma rota do primeiro: uma resposta alternativa
	fromOther := fixedMock("m5", "da-outra")
	fromOther.CollectionID = "c2"
	f.repo.mocks = []*dommock.Mock{fixedMock("m1", "achado"), codeMock("m2", "criar"), disabled, other, fromOther}
	loader := NewProgramLoader(f.repo)

	routes, err := loader.CollectionRoutes(t.Context(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range routes {
		names := make([]string, len(r.Mocks))
		for i, m := range r.Mocks {
			names[i] = m.Name
		}
		got = append(got, r.Method+" "+r.Path+" "+strings.Join(names, ","))
	}
	if want := []string{"GET /achado achado,outro", "GET /criar criar"}; !slices.Equal(got, want) {
		t.Errorf("rotas = %q, quer %q", got, want)
	}
	f.assertCalls(t, "repo.ListMocks c1")

	f.resetCalls()
	if routes, err := loader.CollectionRoutes(t.Context(), ""); routes != nil || err != nil {
		t.Errorf("sem coleção = %v, %v; quer nil, nil", routes, err)
	}
	f.assertCalls(t)

	f.failures["repo.ListMocks"] = errDisk
	if _, err := loader.CollectionRoutes(t.Context(), "c1"); err != errDisk {
		t.Errorf("falha do repositório = %v, quer a própria, sem contexto", err)
	}
}

func TestCollectionProgram(t *testing.T) {
	f := newFixture()
	disabled := codeMock("m3", "desligado")
	disabled.Enabled = false
	fromAgent := codeMock("m4", "do-agente")
	fromAgent.CollectionID = "c2"
	f.repo.mocks = []*dommock.Mock{fixedMock("m1", "fixo"), codeMock("m2", "criar"), disabled, fromAgent}
	f.repo.configs = map[string]dommock.MockConfig{"c1": {CollectionID: "c1", Port: 9000, Seed: `{"n":1}`}}
	loader := NewProgramLoader(f.repo)

	prog, err := loader.CollectionProgram(t.Context(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	want := mockserver.Program{CollectionID: "c1", Trusted: true, Seed: `{"n":1}`,
		Sources: []mockserver.Source{{MockID: "m2", Method: "GET", Path: "/criar", Code: sampleCode}}}
	if prog.CollectionID != want.CollectionID || prog.Trusted != want.Trusted || prog.Seed != want.Seed || !slices.Equal(prog.Sources, want.Sources) {
		t.Errorf("programa = %+v\nquer       %+v", prog, want)
	}
	// A ordem das leituras: a coleção (que dá o não encontrado), as fontes e
	// a configuração.
	f.assertCalls(t, "repo.GetCollection c1", "repo.ListMockSources c1", "repo.GetMockConfig c1")

	// A coleção de um agente: o programa existe, e diz que não é confiável.
	prog, err = loader.CollectionProgram(t.Context(), "c2")
	if err != nil || prog.Trusted || len(prog.Sources) != 1 || prog.Seed != "" {
		t.Errorf("programa da coleção do agente = %+v, %v", prog, err)
	}

	// Sem mock com código, as fontes são a lista vazia, e não nil.
	f.repo.mocks = nil
	if prog, err = loader.CollectionProgram(t.Context(), "c1"); err != nil || prog.Sources == nil || len(prog.Sources) != 0 {
		t.Errorf("programa sem fontes = %+v, %v", prog, err)
	}
}

func TestCollectionProgramReturnsRawError(t *testing.T) {
	cases := []struct {
		method string
		calls  []string
	}{
		{"repo.GetCollection", []string{"repo.GetCollection c1"}},
		{"repo.ListMockSources", []string{"repo.GetCollection c1", "repo.ListMockSources c1"}},
		{"repo.GetMockConfig", []string{"repo.GetCollection c1", "repo.ListMockSources c1", "repo.GetMockConfig c1"}},
	}
	for _, tc := range cases {
		t.Run(tc.method, func(t *testing.T) {
			f := newFixture()
			f.failures[tc.method] = errDisk
			prog, err := NewProgramLoader(f.repo).CollectionProgram(t.Context(), "c1")
			if err != errDisk || prog.CollectionID != "" || prog.Sources != nil {
				t.Errorf("programa = %+v, %v; quer o zero e o erro cru", prog, err)
			}
			f.assertCalls(t, tc.calls...)
		})
	}

	f := newFixture()
	if _, err := NewProgramLoader(f.repo).CollectionProgram(t.Context(), "nao-existe"); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("coleção que não existe = %v, quer shared.ErrNotFound", err)
	}
}
