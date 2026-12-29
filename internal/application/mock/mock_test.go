package mock

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestNewServiceHasNoSideEffects(t *testing.T) {
	f := newFixture()
	if s := f.service(); s == nil {
		t.Fatal("NewService devolveu nil")
	}
	f.assertCalls(t)
	f.assertLog(t, 0)
}

func TestListServers(t *testing.T) {
	f := newFixture()
	f.repo.configs = map[string]dommock.MockConfig{
		"c1":    {CollectionID: "c1", Enabled: true, Port: 9000, Seed: `{"n":1}`},
		"sumiu": {CollectionID: "sumiu", Port: 9001},
	}
	f.manager.running = map[string]string{"c1": "http://127.0.0.1:9000"}

	rows, err := f.service().ListServers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []dto.MockSummary{
		{CollectionID: "c1", Enabled: true, Port: 9000, CollectionName: "Loja", Running: true, URL: "http://127.0.0.1:9000"},
		// A configuração de uma coleção que a lista não trouxe sai sem nome.
		{CollectionID: "sumiu", Port: 9001},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("visão geral = %+v\nquer          %+v", rows, want)
	}
	f.assertCalls(t, "repo.ListMockConfigs", "repo.ListCollections", "manager.Status c1", "manager.Status sumiu")

	// Sem gerente de mocks: as mesmas linhas, nenhuma no ar.
	f.manager = nil
	f.resetCalls()
	rows, err = f.service().ListServers(t.Context())
	if err != nil || len(rows) != 2 || rows[0].Running || rows[0].URL != "" {
		t.Errorf("sem gerente = %+v, %v", rows, err)
	}
	f.assertCalls(t, "repo.ListMockConfigs", "repo.ListCollections")

	// Nenhuma coleção com mock: a lista vazia, e não nil.
	f.repo.configs = nil
	if rows, err = f.service().ListServers(t.Context()); err != nil || rows == nil || len(rows) != 0 {
		t.Errorf("sem mock nenhum = %#v, %v; quer a lista vazia", rows, err)
	}
}

func TestGetCollection(t *testing.T) {
	f := newFixture()
	f.repo.configs = map[string]dommock.MockConfig{"c1": {CollectionID: "c1", Enabled: true, Port: 9000, Seed: `{"n":1}`}}
	f.repo.mocks = []*dommock.Mock{fixedMock("m1", "achado"), codeMock("m2", "criar")}
	f.repo.services = []domsvc.MockService{{ID: "s1", CollectionID: "c1", Name: "auth", PathPrefix: "/auth"}}
	f.manager.running = map[string]string{"c1": "http://127.0.0.1:9000"}
	f.services.statuses = map[string]string{"s1": domsvc.ServiceStateSleeping}

	payload, err := f.service().GetCollection(t.Context(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	want := dto.MockPayload{
		CollectionID: "c1", Enabled: true, Port: 9000, Seed: `{"n":1}`,
		Running: true, URL: "http://127.0.0.1:9000",
		Routes: []dto.MockRoute{
			{Method: "GET", Path: "/achado", Names: []string{"achado"}},
			{Method: "GET", Path: "/criar", Names: []string{"criar"}},
		},
		Services: []dto.ServiceSummary{{ID: "s1", Name: "auth", PathPrefix: "/auth",
			Status: domsvc.ServiceStatus{ServiceID: "s1", State: domsvc.ServiceStateSleeping}}},
	}
	if !reflect.DeepEqual(payload, want) {
		t.Errorf("payload = %+v\nquer      %+v", payload, want)
	}
	// A coleção primeiro (é ela que dá o não encontrado), depois a
	// configuração; o resto é o que a resposta mostra a mais.
	f.assertCalls(t, "repo.GetCollection c1", "repo.GetMockConfig c1", "manager.Status c1",
		"repo.ListServices c1 content=false", "services.Status s1", "repo.ListMocks c1")

	// A coleção que nunca ligou o mock: a configuração de quem nunca ligou,
	// e as duas listas vazias — [], e não null.
	payload, err = f.service().GetCollection(t.Context(), "c2")
	if err != nil {
		t.Fatal(err)
	}
	if payload.Running || payload.URL != "" || payload.Port != 8081 || payload.Routes == nil || len(payload.Routes) != 0 ||
		payload.Services == nil || len(payload.Services) != 0 {
		t.Errorf("coleção sem mock = %#v", payload)
	}
}

func TestGetCollectionWithoutManagers(t *testing.T) {
	f := newFixture()
	f.repo.services = []domsvc.MockService{{ID: "s1", CollectionID: "c1", Name: "auth", PathPrefix: "/auth"}}
	f.manager, f.services = nil, nil

	payload, err := f.service().GetCollection(t.Context(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	if payload.Running || payload.URL != "" || len(payload.Services) != 1 {
		t.Fatalf("payload = %+v", payload)
	}
	st := payload.Services[0].Status
	if st.ServiceID != "s1" || st.State != domsvc.ServiceStateNoEngine || st.Reason != dommock.MockIsolationReasonNoEngine || !isRecent(st.Since) {
		t.Errorf("estado sem gerente de serviços = %+v", st)
	}
	f.assertCalls(t, "repo.GetCollection c1", "repo.GetMockConfig c1", "repo.ListServices c1 content=false", "repo.ListMocks c1")
}

func TestGetCollectionWithFailingLists(t *testing.T) {
	f := newFixture()
	f.repo.mocks = []*dommock.Mock{fixedMock("m1", "achado")}
	f.repo.services = []domsvc.MockService{{ID: "s1", CollectionID: "c1"}}
	f.failures["repo.ListServices"] = errDisk
	f.failures["repo.ListMocks"] = errDisk

	payload, err := f.service().GetCollection(t.Context(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	if payload.CollectionID != "c1" || payload.Routes == nil || len(payload.Routes) != 0 || payload.Services == nil || len(payload.Services) != 0 {
		t.Errorf("payload = %#v, quer a configuração com as duas listas vazias", payload)
	}
	f.assertLog(t, 2, "level=WARN", "não foi possível listar os serviços do mock", "não foi possível listar as rotas do mock", "disco cheio")
}

func TestUpdateCollectionRejections(t *testing.T) {
	savedCfg := dommock.MockConfig{CollectionID: "c1", Port: 9000, Seed: `{"n":1}`}
	cases := []struct {
		name   string
		cfg    dommock.MockConfig
		viaMCP bool
		setup  func(*testFixture)
		kind   apperr.Kind
		msg    string
		calls  []string
	}{
		{
			name: "o MCP não muda o estado inicial", cfg: dommock.MockConfig{CollectionID: "c1", Port: 9000, Seed: `{"n":2}`}, viaMCP: true,
			kind: apperr.Forbidden, msg: "o cliente MCP não pode alterar o estado inicial dos mocks",
		},
		{
			// O estado inicial que não serve nem chega ao gerente; e a recusa
			// ao MCP vem antes dela.
			name: "o MCP com um estado inicial que não serve", cfg: dommock.MockConfig{CollectionID: "c1", Port: 9000, Seed: `[]`}, viaMCP: true,
			kind: apperr.Forbidden, msg: "o cliente MCP não pode alterar o estado inicial dos mocks",
		},
		{
			name: "o estado inicial que não é objeto", cfg: dommock.MockConfig{CollectionID: "c1", Port: 9000, Seed: `[]`},
			kind: apperr.InvalidInput, msg: "o estado inicial tem de ser o JSON de um objeto",
		},
		{
			name: "sem gerente de mocks", cfg: dommock.MockConfig{CollectionID: "c1", Enabled: true, Port: 9000, Seed: `{"n":1}`},
			setup: func(f *testFixture) { f.manager = nil },
			kind:  apperr.Unavailable, msg: "este processo não tem servidor mock",
		},
		{
			// O estado inicial que não serve é recusado antes de se olhar o
			// gerente.
			name: "sem gerente de mocks e com estado inicial que não serve", cfg: dommock.MockConfig{CollectionID: "c1", Port: 9000, Seed: `{`},
			setup: func(f *testFixture) { f.manager = nil },
			kind:  apperr.InvalidInput, msg: "o estado inicial tem de ser o JSON de um objeto",
		},
		{
			name: "a porta que não abre", cfg: dommock.MockConfig{CollectionID: "c1", Enabled: true, Port: 9000, Seed: `{"n":1}`},
			setup: func(f *testFixture) {
				f.failures["manager.Apply"] = errors.New("a porta 9000 já serve outra coleção")
			},
			kind: apperr.Conflict, msg: "a porta 9000 já serve outra coleção",
			calls: []string{"manager.Status c1", "manager.Apply c1 enabled=true port=9000"},
		},
		{
			// A gravação que falha vem depois de aplicar, e os serviços não são
			// avisados.
			name: "o banco que falha ao gravar", cfg: dommock.MockConfig{CollectionID: "c1", Enabled: true, Port: 9000, Seed: `{"n":1}`},
			setup: func(f *testFixture) { f.failures["repo.SaveMockConfig"] = errDisk },
			kind:  apperr.Internal, msg: "salvar configuração do mock: disco cheio",
			calls: []string{"manager.Status c1", "manager.Apply c1 enabled=true port=9000", `repo.SaveMockConfig c1 enabled=true port=9000 seed={"n":1}`},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			if tc.setup != nil {
				tc.setup(f)
			}
			payload, err := f.service().UpdateCollection(t.Context(), "c1", savedCfg, tc.cfg, tc.viaMCP)
			assertFailure(t, err, tc.kind, tc.msg)
			if !reflect.DeepEqual(payload, dto.MockPayload{}) {
				t.Errorf("recusado, e devolveu %+v", payload)
			}
			f.assertCalls(t, tc.calls...)
			if f.repo.savedCfg != nil && tc.kind != apperr.Internal {
				t.Errorf("recusado, e gravou %+v", f.repo.savedCfg)
			}
		})
	}
}

func TestUpdateCollection(t *testing.T) {
	savedCfg := dommock.MockConfig{CollectionID: "c1", Port: 9000, Seed: `{"n":1}`}
	responseCalls := []string{"manager.Status c1", "repo.ListServices c1 content=false", "repo.ListMocks c1"}
	cases := []struct {
		name    string
		cfg     dommock.MockConfig
		viaMCP  bool
		running bool
		calls   []string
	}{
		{
			name: "ligar pela tela", cfg: dommock.MockConfig{CollectionID: "c1", Enabled: true, Port: 9000, Seed: `{"n":1}`},
			calls: []string{"manager.Status c1", "manager.Apply c1 enabled=true port=9000",
				`repo.SaveMockConfig c1 enabled=true port=9000 seed={"n":1}`, "services.OnPortStarted c1 viaUI=true"},
		},
		{
			// O MCP liga a porta, e os serviços ficam sabendo que foi ele.
			name: "ligar pelo MCP", cfg: dommock.MockConfig{CollectionID: "c1", Enabled: true, Port: 9000, Seed: `{"n":1}`}, viaMCP: true,
			calls: []string{"manager.Status c1", "manager.Apply c1 enabled=true port=9000",
				`repo.SaveMockConfig c1 enabled=true port=9000 seed={"n":1}`, "services.OnPortStarted c1 viaUI=false"},
		},
		{
			// Com a porta já no ar e sem mudar de porta, os serviços não são
			// acordados de novo.
			name: "gravar de novo com o mock no ar", cfg: dommock.MockConfig{CollectionID: "c1", Enabled: true, Port: 9000, Seed: `{"n":1}`}, running: true,
			calls: []string{"manager.Status c1", "manager.Apply c1 enabled=true port=9000",
				`repo.SaveMockConfig c1 enabled=true port=9000 seed={"n":1}`},
		},
		{
			name: "trocar a porta com o mock no ar", cfg: dommock.MockConfig{CollectionID: "c1", Enabled: true, Port: 9100, Seed: `{"n":1}`}, running: true,
			calls: []string{"manager.Status c1", "manager.Apply c1 enabled=true port=9100",
				`repo.SaveMockConfig c1 enabled=true port=9100 seed={"n":1}`, "services.OnPortStarted c1 viaUI=true"},
		},
		{
			name: "desligar", cfg: dommock.MockConfig{CollectionID: "c1", Port: 9000, Seed: `{"n":1}`}, running: true,
			calls: []string{"manager.Status c1", "manager.Apply c1 enabled=false port=9000",
				`repo.SaveMockConfig c1 enabled=false port=9000 seed={"n":1}`, "services.OnPortStopped c1"},
		},
		{
			// Desligar só avisa que a porta desligou — também quando ela não
			// estava no ar, e quando o corpo troca a porta junto.
			name: "desligar o que não estava no ar", cfg: dommock.MockConfig{CollectionID: "c1", Port: 9000, Seed: `{"n":1}`},
			calls: []string{"manager.Status c1", "manager.Apply c1 enabled=false port=9000",
				`repo.SaveMockConfig c1 enabled=false port=9000 seed={"n":1}`, "services.OnPortStopped c1"},
		},
		{
			name: "desligar trocando a porta", cfg: dommock.MockConfig{CollectionID: "c1", Port: 9100, Seed: `{"n":1}`}, running: true,
			calls: []string{"manager.Status c1", "manager.Apply c1 enabled=false port=9100",
				`repo.SaveMockConfig c1 enabled=false port=9100 seed={"n":1}`, "services.OnPortStopped c1"},
		},
		{
			// O estado inicial que muda recarrega o programa no trabalhador,
			// depois de gravado: a recarga lê a coleção, as fontes e a
			// configuração nova.
			name: "mudar o estado inicial", cfg: dommock.MockConfig{CollectionID: "c1", Enabled: true, Port: 9000, Seed: `{"n":2}`}, running: true,
			calls: []string{"manager.Status c1", "manager.Apply c1 enabled=true port=9000",
				`repo.SaveMockConfig c1 enabled=true port=9000 seed={"n":2}`,
				"repo.GetCollection c1", "repo.ListMockSources c1", "repo.GetMockConfig c1",
				`executor.Reset c1 seed={"n":2} sources=0 ctxValid=true`},
		},
		{
			// A coleção vem sempre da rota, e a porta fora de faixa vira a
			// padrão.
			name: "a coleção do corpo e a porta fora de faixa", cfg: dommock.MockConfig{CollectionID: "outra", Enabled: true, Port: 70000, Seed: `{"n":1}`},
			calls: []string{"manager.Status c1", "manager.Apply c1 enabled=true port=8081",
				`repo.SaveMockConfig c1 enabled=true port=8081 seed={"n":1}`, "services.OnPortStarted c1 viaUI=true"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			if tc.running {
				f.manager.running = map[string]string{"c1": "http://127.0.0.1:9000"}
			}
			payload, err := f.service().UpdateCollection(t.Context(), "c1", savedCfg, tc.cfg, tc.viaMCP)
			if err != nil {
				t.Fatal(err)
			}
			f.assertCalls(t, append(tc.calls, responseCalls...)...)
			// A resposta é a configuração como foi gravada, com o estado do
			// servidor depois de aplicada.
			if payload.MockConfig != *f.repo.savedCfg || payload.CollectionID != "c1" || payload.Running != tc.cfg.Enabled {
				t.Errorf("payload = %+v, gravado = %+v", payload, *f.repo.savedCfg)
			}
		})
	}
}

func TestUpdateCollectionWithoutServicesOrExecutor(t *testing.T) {
	f := newFixture()
	f.services, f.executor = nil, nil
	savedCfg := dommock.MockConfig{CollectionID: "c1", Port: 9000}
	payload, err := f.service().UpdateCollection(t.Context(), "c1", savedCfg, dommock.MockConfig{CollectionID: "c1", Enabled: true, Port: 9000, Seed: `{"n":2}`}, false)
	if err != nil || !payload.Running {
		t.Fatalf("payload = %+v, %v", payload, err)
	}
	f.assertCalls(t, "manager.Status c1", "manager.Apply c1 enabled=true port=9000",
		`repo.SaveMockConfig c1 enabled=true port=9000 seed={"n":2}`,
		"manager.Status c1", "repo.ListServices c1 content=false", "repo.ListMocks c1")
}

func TestProgramReloadOnlyWarns(t *testing.T) {
	savedCfg := dommock.MockConfig{CollectionID: "c1", Port: 9000}
	nextCfg := dommock.MockConfig{CollectionID: "c1", Port: 9000, Seed: `{"n":2}`}

	for _, tc := range []struct {
		method, warning string
		reloaded        bool // o executor chegou a ser chamado
	}{
		// Sem conseguir ler o programa não há o que recarregar: o executor
		// não recebe um programa vazio no lugar.
		{"repo.ListMockSources", "não foi possível ler o programa dos mocks para recarregar", false},
		{"executor.Reset", "não foi possível recarregar os mocks com código", true},
	} {
		t.Run(tc.method, func(t *testing.T) {
			f := newFixture()
			f.failures[tc.method] = errDisk
			if _, err := f.service().UpdateCollection(t.Context(), "c1", savedCfg, nextCfg, false); err != nil {
				t.Fatalf("a recarga que falhou derrubou o PUT: %v", err)
			}
			f.assertLog(t, 1, "level=WARN", tc.warning, "collection=c1", "disco cheio")
			if got := strings.Contains(strings.Join(f.calls, "\n"), "executor.Reset"); got != tc.reloaded {
				t.Errorf("o executor foi chamado = %t, quer %t: %q", got, tc.reloaded, f.calls)
			}
		})
	}

	t.Run("quem pediu desistiu", func(t *testing.T) {
		f := newFixture()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := f.service().UpdateCollection(ctx, "c1", savedCfg, nextCfg, false); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.Join(f.calls, "\n"), `executor.Reset c1 seed={"n":2} sources=0 ctxValid=true`) {
			t.Errorf("a recarga recebeu um contexto cancelado, ou não rodou: %q", f.calls)
		}
	})
}

func TestList(t *testing.T) {
	f := newFixture()
	f.repo.mocks = []*dommock.Mock{fixedMock("m1", "achado")}
	list, err := f.service().List(t.Context(), "c1")
	if err != nil || len(list) != 1 || list[0] != f.repo.mocks[0] {
		t.Errorf("List = %+v, %v", list, err)
	}
	if list, err = f.service().List(t.Context(), "nao-existe"); err != nil || list == nil || len(list) != 0 {
		t.Errorf("List da coleção que não existe = %#v, %v; quer a lista vazia", list, err)
	}
	f.assertCalls(t, "repo.ListMocks c1", "repo.ListMocks nao-existe")
}

func TestNew(t *testing.T) {
	f := newFixture()
	if got, want := f.service().New(), (dommock.Mock{Status: 200, Enabled: true, Path: "/"}); !reflect.DeepEqual(got, want) {
		t.Errorf("New = %+v, quer %+v", got, want)
	}
	f.assertCalls(t)
}

func TestCreate(t *testing.T) {
	reloadCalls := []string{"repo.GetCollection c1", "repo.ListMockSources c1", "repo.GetMockConfig c1", "executor.Reset c1 seed= sources=1 ctxValid=true"}

	t.Run("mock fixo", func(t *testing.T) {
		f := newFixture()
		m, err := f.service().Create(t.Context(), "c1", dommock.Mock{CollectionID: "outra", Name: "achado", Status: 200, Enabled: true, Path: "/"}, false)
		if err != nil {
			t.Fatal(err)
		}
		if m.ID != "novo" || m.CollectionID != "c1" || m != f.repo.saved {
			t.Errorf("criado = %+v, gravado = %+v", m, f.repo.saved)
		}
		// Sem código não se leem os outros mocks nem se recarrega nada.
		f.assertCalls(t, `repo.CreateMock c1 "achado"`)
	})

	t.Run("mock fixo pelo MCP", func(t *testing.T) {
		f := newFixture()
		if _, err := f.service().Create(t.Context(), "c1", dommock.Mock{Name: "do-agente"}, true); err != nil {
			t.Errorf("o MCP não criou um mock de resposta fixa: %v", err)
		}
	})

	t.Run("mock com código", func(t *testing.T) {
		f := newFixture()
		m, err := f.service().Create(t.Context(), "c1", dommock.Mock{Name: "criar", Kind: dommock.MockKindCode, Code: sampleCode, Enabled: true}, false)
		if err != nil || !m.IsCode() {
			t.Fatalf("criado = %+v, %v", m, err)
		}
		// O teto somado é conferido antes de gravar, e a recarga vem depois.
		f.assertCalls(t, append([]string{"repo.ListMocks c1", `repo.CreateMock c1 "criar"`}, reloadCalls...)...)
	})

	rejections := []struct {
		name   string
		m      dommock.Mock
		viaMCP bool
		setup  func(*testFixture)
		kind   apperr.Kind
		msg    string
		calls  []string
	}{
		{
			name: "código pelo MCP", m: dommock.Mock{Kind: dommock.MockKindCode, Code: sampleCode}, viaMCP: true,
			kind: apperr.Forbidden, msg: "o cliente MCP não pode criar nem alterar mock com código",
		},
		{
			// O código sem o tipo também: gravado, bastaria um PUT do tipo
			// para ele rodar.
			name: "código sem tipo pelo MCP", m: dommock.Mock{Code: sampleCode}, viaMCP: true,
			kind: apperr.Forbidden, msg: "o cliente MCP não pode criar nem alterar mock com código",
		},
		{
			// E o tipo sem o código: é ao MCP que se recusa, antes de a
			// validação reclamar do código que falta.
			name: "tipo de código sem código pelo MCP", m: dommock.Mock{Kind: dommock.MockKindCode}, viaMCP: true,
			kind: apperr.Forbidden, msg: "o cliente MCP não pode criar nem alterar mock com código",
		},
		{
			// A recusa ao MCP vem antes da conferência do tipo.
			name: "tipo desconhecido com código pelo MCP", m: dommock.Mock{Kind: "lua", Code: sampleCode}, viaMCP: true,
			kind: apperr.Forbidden, msg: "o cliente MCP não pode criar nem alterar mock com código",
		},
		{
			name: "tipo desconhecido", m: dommock.Mock{Kind: "lua"},
			kind: apperr.InvalidInput, msg: `tipo de mock desconhecido: "lua"`,
		},
		{
			name: "código acima do teto do mock", m: dommock.Mock{Kind: dommock.MockKindCode, Code: strings.Repeat("a", dommock.MaxMockCodeBytes+1)},
			kind: apperr.InvalidInput, msg: "o código do mock passa do limite de 64 KiB",
		},
		{
			name: "código acima do teto da coleção", m: dommock.Mock{Name: "extra", Kind: dommock.MockKindCode, Code: "x"},
			setup: func(f *testFixture) {
				for i := range dommock.MaxMockCodeTotalBytes / dommock.MaxMockCodeBytes {
					m := codeMock("cheio"+string(rune('a'+i)), "cheio-"+string(rune('a'+i)))
					m.Code = strings.Repeat("a", dommock.MaxMockCodeBytes)
					f.repo.mocks = append(f.repo.mocks, m)
				}
			},
			kind: apperr.InvalidInput, msg: "o código dos mocks da coleção passa do limite de 512 KiB",
			calls: []string{"repo.ListMocks c1"},
		},
		{
			name: "nome vazio", m: dommock.Mock{Name: "   "},
			kind: apperr.InvalidInput, msg: "informe o nome do mock",
		},
		{
			name: "nome repetido na coleção", m: dommock.Mock{Name: "duplicado"},
			setup: func(f *testFixture) { f.failures["repo.CreateMock"] = dommock.ErrMockConflict },
			kind:  apperr.Conflict, msg: dommock.ErrMockConflict.Error(),
			calls: []string{`repo.CreateMock c1 "duplicado"`},
		},
		{
			// A coleção que não existe é o repositório que diz, depois das
			// conferências do mock.
			name: "coleção que não existe", m: dommock.Mock{Name: "x"},
			setup: func(f *testFixture) { f.repo.collections = nil },
			kind:  apperr.NotFound, msg: "criar mock: não encontrado",
			calls: []string{`repo.CreateMock c1 "x"`},
		},
	}
	for _, tc := range rejections {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			if tc.setup != nil {
				tc.setup(f)
			}
			m, err := f.service().Create(t.Context(), "c1", tc.m, tc.viaMCP)
			assertFailure(t, err, tc.kind, tc.msg)
			if m != nil || f.repo.saved != nil {
				t.Errorf("recusado, e devolveu %+v ou gravou %+v", m, f.repo.saved)
			}
			f.assertCalls(t, tc.calls...)
		})
	}
}

func TestGetByID(t *testing.T) {
	f := newFixture()
	f.repo.mocks = []*dommock.Mock{fixedMock("m1", "achado"), codeMock("m2", "criar")}
	m, err := f.service().GetByID(t.Context(), "m2")
	if err != nil || !reflect.DeepEqual(m, codeMock("m2", "criar")) {
		t.Errorf("GetByID = %+v, %v", m, err)
	}
	f.assertCalls(t, "repo.GetMock m2")
}

func TestCheckEdit(t *testing.T) {
	f := newFixture()
	s := f.service()
	assertFailure(t, s.CheckEdit(t.Context(), codeMock("m1", "criar"), true),
		apperr.Forbidden, "o cliente MCP não pode criar nem alterar mock com código")
	for name, err := range map[string]error{
		"mock com código pela tela": s.CheckEdit(t.Context(), codeMock("m1", "criar"), false),
		"mock fixo pelo MCP":        s.CheckEdit(t.Context(), fixedMock("m2", "achado"), true),
		"mock fixo pela tela":       s.CheckEdit(t.Context(), fixedMock("m2", "achado"), false),
	} {
		if err != nil {
			t.Errorf("%s: recusado: %v", name, err)
		}
	}
	f.assertCalls(t)
}

func TestUpdateByID(t *testing.T) {
	createdAt := shared.NewTimestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	otherTime := shared.NewTimestamp(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	existing := func() *dommock.Mock {
		m := fixedMock("m1", "achado")
		m.Headers = []shared.KeyValue{{Key: "X-A", Value: "1", Enabled: true}}
		m.CreatedAt, m.UpdatedAt = createdAt, createdAt
		return m
	}
	nextHeaders := []shared.KeyValue{{Key: "X-B", Value: "2", Enabled: true}}
	cases := []struct {
		name    string
		next    dommock.Mock
		present dto.PresentFields
		mutate  func(*dommock.Mock)
	}{
		{"só o status: o resto fica", dommock.Mock{Status: 404}, dto.PresentFields{"status": true}, func(m *dommock.Mock) { m.Status = 404 }},
		{
			"a lista de headers que vem substitui a gravada por inteiro",
			dommock.Mock{Headers: nextHeaders}, dto.PresentFields{"headers": true}, func(m *dommock.Mock) { m.Headers = nextHeaders },
		},
		{
			"identidade, coleção e datas são aceitas no corpo e ignoradas",
			dommock.Mock{ID: "outro", CollectionID: "c2", Name: "renomeado", CreatedAt: otherTime, UpdatedAt: otherTime},
			dto.PresentFields{"id": true, "collectionId": true, "name": true, "createdAt": true, "updatedAt": true},
			func(m *dommock.Mock) { m.Name = "renomeado" },
		},
		{"o que não veio não muda, tenha o valor que tiver", dommock.Mock{Name: "ignorado", Status: 500}, dto.PresentFields{}, func(*dommock.Mock) {}},
		{"desligar", dommock.Mock{}, dto.PresentFields{"enabled": true}, func(m *dommock.Mock) { m.Enabled = false }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			current := existing()
			m, err := f.service().UpdateByID(t.Context(), current, tc.next, tc.present, false)
			if err != nil {
				t.Fatal(err)
			}
			want := existing()
			tc.mutate(want)
			if !reflect.DeepEqual(m, want) {
				t.Errorf("devolveu %+v\nquer     %+v", m, want)
			}
			if m != current || m != f.repo.saved {
				t.Errorf("o que foi devolvido não é o registro recebido, ou não é o que foi gravado: %+v", f.repo.saved)
			}
			f.assertCalls(t, "repo.UpdateMock m1")
		})
	}
}

func TestUpdateByIDWithCode(t *testing.T) {
	reloadCalls := []string{"repo.GetCollection c1", "repo.ListMockSources c1", "repo.GetMockConfig c1"}
	fromMCP := "o cliente MCP não pode criar nem alterar mock com código"

	rejections := []struct {
		name    string
		current *dommock.Mock
		next    dommock.Mock
		present dto.PresentFields
		viaMCP  bool
		setup   func(*testFixture)
		kind    apperr.Kind
		msg     string
		calls   []string
	}{
		{
			// A conferência de antes do corpo vale de novo aqui: quem chamar
			// sem tê-la feito não passa.
			name: "o MCP renomeia um mock com código", current: codeMock("m1", "criar"),
			next: dommock.Mock{Name: "outro"}, present: dto.PresentFields{"name": true}, viaMCP: true,
			kind: apperr.Forbidden, msg: fromMCP,
		},
		{
			name: "o MCP transforma um fixo em código pelo tipo", current: fixedMock("m1", "achado"),
			next: dommock.Mock{Kind: dommock.MockKindCode}, present: dto.PresentFields{"kind": true}, viaMCP: true,
			kind: apperr.Forbidden, msg: fromMCP,
		},
		{
			name: "o MCP põe código num fixo", current: fixedMock("m1", "achado"),
			next: dommock.Mock{Code: sampleCode}, present: dto.PresentFields{"code": true}, viaMCP: true,
			kind: apperr.Forbidden, msg: fromMCP,
		},
		{
			name: "tipo desconhecido", current: fixedMock("m1", "achado"),
			next: dommock.Mock{Kind: "lua"}, present: dto.PresentFields{"kind": true},
			kind: apperr.InvalidInput, msg: `tipo de mock desconhecido: "lua"`,
		},
		{
			name: "código acima do teto do mock", current: codeMock("m1", "criar"),
			next: dommock.Mock{Code: strings.Repeat("a", dommock.MaxMockCodeBytes+1)}, present: dto.PresentFields{"code": true},
			kind: apperr.InvalidInput, msg: "o código do mock passa do limite de 64 KiB",
		},
		{
			// A coleção está no teto: um mock de resposta fixa que vira
			// código, por menor que seja, passa dele.
			name: "código acima do teto da coleção", current: fixedMock("m1", "achado"),
			next: dommock.Mock{Kind: dommock.MockKindCode, Code: "x"}, present: dto.PresentFields{"kind": true, "code": true},
			setup: fillWithCode,
			kind:  apperr.InvalidInput, msg: "o código dos mocks da coleção passa do limite de 512 KiB",
			calls: []string{"repo.ListMocks c1"},
		},
		{
			name: "nome vazio no PUT", current: fixedMock("m1", "achado"),
			next: dommock.Mock{Name: "   "}, present: dto.PresentFields{"name": true},
			kind: apperr.InvalidInput, msg: "informe o nome do mock",
		},
		{
			name: "nome repetido no PUT", current: fixedMock("m1", "achado"),
			next: dommock.Mock{Name: "outro"}, present: dto.PresentFields{"name": true},
			setup: func(f *testFixture) { f.failures["repo.UpdateMock"] = dommock.ErrMockConflict },
			kind:  apperr.Conflict, msg: dommock.ErrMockConflict.Error(),
			calls: []string{"repo.UpdateMock m1"},
		},
		{
			name: "o mock apagado enquanto o corpo chegava", current: fixedMock("m1", "achado"),
			next: dommock.Mock{Status: 404}, present: dto.PresentFields{"status": true},
			setup: func(f *testFixture) { f.failures["repo.UpdateMock"] = shared.ErrNotFound },
			kind:  apperr.NotFound, msg: "atualizar mock: não encontrado",
			calls: []string{"repo.UpdateMock m1"},
		},
	}
	for _, tc := range rejections {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			if tc.setup != nil {
				tc.setup(f)
			}
			m, err := f.service().UpdateByID(t.Context(), tc.current, tc.next, tc.present, tc.viaMCP)
			assertFailure(t, err, tc.kind, tc.msg)
			if m != nil || f.repo.saved != nil {
				t.Errorf("recusado, e devolveu %+v ou gravou %+v", m, f.repo.saved)
			}
			f.assertCalls(t, tc.calls...)
		})
	}

	t.Run("o MCP muda um mock fixo", func(t *testing.T) {
		f := newFixture()
		m, err := f.service().UpdateByID(t.Context(), fixedMock("m1", "achado"), dommock.Mock{Status: 404}, dto.PresentFields{"status": true}, true)
		if err != nil || m.Status != 404 {
			t.Errorf("mudar o status pelo MCP = %+v, %v", m, err)
		}
		f.assertCalls(t, "repo.UpdateMock m1")
	})

	t.Run("no teto da coleção, o mesmo tamanho passa", func(t *testing.T) {
		f := newFixture()
		fillWithCode(f)
		// O mock é contado no lugar da versão gravada dele: trocar o código
		// por outro do mesmo tamanho não passa do teto.
		current := codeMock("cheioa", "cheio")
		m, err := f.service().UpdateByID(t.Context(), current, dommock.Mock{Code: strings.Repeat("b", dommock.MaxMockCodeBytes)}, dto.PresentFields{"code": true}, false)
		if err != nil || m.Code[0] != 'b' {
			t.Fatalf("trocar pelo mesmo tamanho = %v", err)
		}
		// E um mock a mais com um byte passaria: a soma dos outros já é o teto.
		_, err = f.service().Create(t.Context(), "c1", dommock.Mock{Name: "extra", Kind: dommock.MockKindCode, Code: "x"}, false)
		assertFailure(t, err, apperr.InvalidInput, "o código dos mocks da coleção passa do limite de 512 KiB")
	})

	reloads := []struct {
		name    string
		current *dommock.Mock
		next    dommock.Mock
		present dto.PresentFields
		reload  bool
	}{
		{"mudar o código", codeMock("m1", "criar"), dommock.Mock{Code: "function handle(){}"}, dto.PresentFields{"code": true}, true},
		{"desligar o mock com código", codeMock("m1", "criar"), dommock.Mock{}, dto.PresentFields{"enabled": true}, true},
		{"voltar a resposta fixa", codeMock("m1", "criar"), dommock.Mock{}, dto.PresentFields{"kind": true}, true},
		{"transformar em código", fixedMock("m1", "achado"), dommock.Mock{Kind: dommock.MockKindCode, Code: sampleCode}, dto.PresentFields{"kind": true, "code": true}, true},
		{"mudar um fixo", fixedMock("m1", "achado"), dommock.Mock{Status: 404}, dto.PresentFields{"status": true}, false},
	}
	for _, tc := range reloads {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			m, err := f.service().UpdateByID(t.Context(), tc.current, tc.next, tc.present, false)
			if err != nil {
				t.Fatal(err)
			}
			var want []string
			if m.IsCode() {
				want = append(want, "repo.ListMocks c1") // o teto somado da coleção
			}
			want = append(want, "repo.UpdateMock m1")
			if tc.reload {
				want = append(append(want, reloadCalls...), "executor.Reset c1 seed= sources=0 ctxValid=true")
			}
			f.assertCalls(t, want...)
		})
	}
}

func fillWithCode(f *testFixture) {
	for i := range dommock.MaxMockCodeTotalBytes / dommock.MaxMockCodeBytes {
		m := codeMock("cheio"+string(rune('a'+i)), "cheio-"+string(rune('a'+i)))
		m.Code = strings.Repeat("a", dommock.MaxMockCodeBytes)
		f.repo.mocks = append(f.repo.mocks, m)
	}
}

func TestDelete(t *testing.T) {
	t.Run("mock fixo", func(t *testing.T) {
		f := newFixture()
		f.repo.mocks = []*dommock.Mock{fixedMock("m1", "achado")}
		if err := f.service().Delete(t.Context(), "m1"); err != nil {
			t.Fatal(err)
		}
		f.assertCalls(t, "repo.GetMock m1", "repo.DeleteMock m1")
	})

	t.Run("mock com código", func(t *testing.T) {
		f := newFixture()
		f.repo.mocks = []*dommock.Mock{codeMock("m1", "criar")}
		if err := f.service().Delete(t.Context(), "m1"); err != nil {
			t.Fatal(err)
		}
		// O programa recarregado já não tem o mock apagado.
		f.assertCalls(t, "repo.GetMock m1", "repo.DeleteMock m1",
			"repo.GetCollection c1", "repo.ListMockSources c1", "repo.GetMockConfig c1", "executor.Reset c1 seed= sources=0 ctxValid=true")
	})

	t.Run("o que não existe", func(t *testing.T) {
		f := newFixture()
		assertFailure(t, f.service().Delete(t.Context(), "nada"), apperr.NotFound, "remover mock: não encontrado")
		f.assertCalls(t, "repo.GetMock nada", "repo.DeleteMock nada")
	})

	t.Run("a leitura de antes que falha não impede a remoção", func(t *testing.T) {
		f := newFixture()
		f.repo.mocks = []*dommock.Mock{codeMock("m1", "criar")}
		f.failures["repo.GetMock"] = errDisk
		if err := f.service().Delete(t.Context(), "m1"); err != nil {
			t.Fatal(err)
		}
		// Sem saber o que era o mock, nada é recarregado.
		f.assertCalls(t, "repo.GetMock m1", "repo.DeleteMock m1")
	})

	t.Run("a remoção que falha não recarrega", func(t *testing.T) {
		f := newFixture()
		f.repo.mocks = []*dommock.Mock{codeMock("m1", "criar")}
		f.failures["repo.DeleteMock"] = errDisk
		assertFailure(t, f.service().Delete(t.Context(), "m1"), apperr.Internal, "remover mock: disco cheio")
		f.assertCalls(t, "repo.GetMock m1", "repo.DeleteMock m1")
	})
}

func TestRepositoryErrors(t *testing.T) {
	ctx := t.Context()
	cfg := dommock.MockConfig{CollectionID: "c1", Enabled: true, Port: 9000}
	cases := []struct {
		name   string
		method string
		label  string
		call   func(*Service) error
	}{
		{"ListServers, nas configurações", "repo.ListMockConfigs", "listar servidores mock",
			func(s *Service) error { _, err := s.ListServers(ctx); return err }},
		{"ListServers, nas coleções", "repo.ListCollections", "listar coleções",
			func(s *Service) error { _, err := s.ListServers(ctx); return err }},
		{"GetConfig, na coleção", "repo.GetCollection", "buscar coleção",
			func(s *Service) error { _, err := s.GetConfig(ctx, "c1"); return err }},
		{"GetConfig, na configuração", "repo.GetMockConfig", "buscar configuração do mock",
			func(s *Service) error { _, err := s.GetConfig(ctx, "c1"); return err }},
		{"GetCollection, na coleção", "repo.GetCollection", "buscar coleção",
			func(s *Service) error { _, err := s.GetCollection(ctx, "c1"); return err }},
		{"GetCollection, na configuração", "repo.GetMockConfig", "buscar configuração do mock",
			func(s *Service) error { _, err := s.GetCollection(ctx, "c1"); return err }},
		{"UpdateCollection", "repo.SaveMockConfig", "salvar configuração do mock",
			func(s *Service) error { _, err := s.UpdateCollection(ctx, "c1", cfg, cfg, false); return err }},
		{"List", "repo.ListMocks", "listar mocks",
			func(s *Service) error { _, err := s.List(ctx, "c1"); return err }},
		{"Create, no teto somado", "repo.ListMocks", "listar mocks",
			func(s *Service) error {
				_, err := s.Create(ctx, "c1", dommock.Mock{Name: "x", Kind: dommock.MockKindCode, Code: sampleCode}, false)
				return err
			}},
		{"Create", "repo.CreateMock", "criar mock",
			func(s *Service) error { _, err := s.Create(ctx, "c1", dommock.Mock{Name: "x"}, false); return err }},
		{"GetByID", "repo.GetMock", "buscar mock",
			func(s *Service) error { _, err := s.GetByID(ctx, "m1"); return err }},
		{"UpdateByID, no teto somado", "repo.ListMocks", "listar mocks",
			func(s *Service) error {
				_, err := s.UpdateByID(ctx, codeMock("m1", "criar"), dommock.Mock{}, nil, false)
				return err
			}},
		{"UpdateByID", "repo.UpdateMock", "atualizar mock",
			func(s *Service) error {
				_, err := s.UpdateByID(ctx, fixedMock("m1", "achado"), dommock.Mock{}, nil, false)
				return err
			}},
		{"Delete", "repo.DeleteMock", "remover mock",
			func(s *Service) error { return s.Delete(ctx, "m1") }},
		{"TryCode", "repo.GetCollection", "buscar coleção",
			func(s *Service) error {
				_, err := s.TryCode(ctx, "c1", dommock.MockTryRequest{Code: sampleCode}, false)
				return err
			}},
		{"GetState, na coleção", "repo.GetCollection", "buscar coleção",
			func(s *Service) error { _, err := s.GetState(ctx, "c1"); return err }},
		{"GetState, na configuração", "repo.GetMockConfig", "buscar configuração do mock",
			func(s *Service) error { _, err := s.GetState(ctx, "c1"); return err }},
		{"ResetState, na coleção", "repo.GetCollection", "buscar coleção",
			func(s *Service) error { _, err := s.ResetState(ctx, "c1", false); return err }},
		{"ResetState, no programa", "repo.ListMockSources", "ler o programa dos mocks",
			func(s *Service) error { _, err := s.ResetState(ctx, "c1", false); return err }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			f.repo.mocks = []*dommock.Mock{fixedMock("m1", "achado")}
			f.failures[tc.method] = shared.ErrNotFound
			assertFailure(t, tc.call(f.service()), apperr.NotFound, tc.label+": não encontrado")
			if last := f.calls[len(f.calls)-1]; !strings.HasPrefix(last, tc.method) {
				t.Errorf("depois da falha em %s o serviço ainda chamou %q", tc.method, last)
			}

			f = newFixture()
			f.repo.mocks = []*dommock.Mock{fixedMock("m1", "achado")}
			f.failures[tc.method] = errDisk
			err := tc.call(f.service())
			assertFailure(t, err, apperr.Internal, tc.label+": disco cheio")
			if !errors.Is(err, errDisk) {
				t.Errorf("a causa se perdeu: %v", err)
			}
		})
	}
}
