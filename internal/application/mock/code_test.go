package mock

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

func TestTryCode(t *testing.T) {
	req := dommock.MockTryRequest{Code: sampleCode, Path: "/p/{{id}}", Request: dommock.MockHTTPRequest{Method: "GET", Path: "/p/1"}}
	tooLarge := dommock.MockTryRequest{Code: strings.Repeat("a", dommock.MaxMockCodeBytes+1)}

	t.Run("vale", func(t *testing.T) {
		f := newFixture()
		res, err := f.service().TryCode(t.Context(), "c1", req, false)
		if err != nil || res.Response == nil || res.Response.Body != "do executor" {
			t.Fatalf("resultado = %+v, %v", res, err)
		}
		if e := f.executor.(*fakeExecutor); e.tried == nil || !reflect.DeepEqual(*e.tried, req) {
			t.Errorf("o executor recebeu %+v", e.tried)
		}
		f.assertCalls(t, "repo.GetCollection c1", "executor.Try /p/{{id}} ctxValid=true")
	})

	t.Run("roda mesmo na coleção de um agente", func(t *testing.T) {
		f := newFixture()
		if _, err := f.service().TryCode(t.Context(), "c2", req, false); err != nil {
			t.Errorf("o teste na coleção não confiável foi recusado: %v", err)
		}
	})

	t.Run("quem desiste interrompe o teste", func(t *testing.T) {
		f := newFixture()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := f.service().TryCode(ctx, "c1", req, false); err != nil {
			t.Fatal(err)
		}
		// O contexto que o executor recebe é o de quem chamou.
		f.assertCalls(t, "repo.GetCollection c1", "executor.Try /p/{{id}} ctxValid=false")
	})

	rejections := []struct {
		name       string
		collection string
		req        dommock.MockTryRequest
		viaMCP     bool
		noExecutor bool
		kind       apperr.Kind
		msg        string
		calls      []string
	}{
		{
			name: "pelo MCP", collection: "c1", req: req, viaMCP: true,
			kind: apperr.Forbidden, msg: "o cliente MCP não pode testar mock com código",
		},
		{
			// A recusa ao MCP vem antes de tudo: nem o pedido fora dos tetos,
			// nem a coleção que não existe, nem a falta do executor mudam a
			// resposta.
			name: "pelo MCP, com tudo errado", collection: "nao-existe", req: tooLarge, viaMCP: true, noExecutor: true,
			kind: apperr.Forbidden, msg: "o cliente MCP não pode testar mock com código",
		},
		{
			name: "código acima do teto", collection: "c1", req: tooLarge,
			kind: apperr.InvalidInput, msg: "o código do mock passa do limite de 64 KiB",
		},
		{
			// O pedido que não serve é recusado antes de se olhar a coleção e
			// o executor.
			name: "código acima do teto, sem coleção e sem executor", collection: "nao-existe", req: tooLarge, noExecutor: true,
			kind: apperr.InvalidInput, msg: "o código do mock passa do limite de 64 KiB",
		},
		{
			name: "estado inicial que não é objeto", collection: "c1", req: dommock.MockTryRequest{Code: sampleCode, Seed: "[]"},
			kind: apperr.InvalidInput, msg: "o estado inicial tem de ser o JSON de um objeto",
		},
		{
			// A coleção que não existe vem antes da falta do executor.
			name: "coleção que não existe, sem executor", collection: "nao-existe", req: req, noExecutor: true,
			kind: apperr.NotFound, msg: "buscar coleção: não encontrado",
			calls: []string{"repo.GetCollection nao-existe"},
		},
		{
			name: "sem executor", collection: "c1", req: req, noExecutor: true,
			kind: apperr.Unavailable, msg: "o executor de mocks com código não está disponível neste processo",
			calls: []string{"repo.GetCollection c1"},
		},
	}
	for _, tc := range rejections {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			if tc.noExecutor {
				f.executor = nil
			}
			res, err := f.service().TryCode(t.Context(), tc.collection, tc.req, tc.viaMCP)
			assertFailure(t, err, tc.kind, tc.msg)
			if !reflect.DeepEqual(res, dommock.MockTryResult{}) {
				t.Errorf("recusado, e devolveu %+v", res)
			}
			f.assertCalls(t, tc.calls...)
		})
	}
}

func TestCheckTryClient(t *testing.T) {
	f := newFixture()
	s := f.service()
	assertFailure(t, s.CheckTryClient(t.Context(), true), apperr.Forbidden, "o cliente MCP não pode testar mock com código")
	if err := s.CheckTryClient(t.Context(), false); err != nil {
		t.Errorf("a tela foi recusada: %v", err)
	}
	f.assertCalls(t)
}

func TestGetState(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*testFixture)
		want  dommock.MockState
		calls []string
	}{
		{
			name:  "sem estado inicial e sem trabalhador",
			want:  dommock.MockState{State: "{}", Bytes: 2},
			calls: []string{"repo.GetCollection c1", "repo.GetMockConfig c1", "manager.Status c1", "executor.State c1"},
		},
		{
			name: "o estado inicial, com o mock no ar e sem trabalhador",
			setup: func(f *testFixture) {
				f.repo.configs = map[string]dommock.MockConfig{"c1": {CollectionID: "c1", Seed: `{"a":1}`}}
				f.manager.running = map[string]string{"c1": "http://127.0.0.1:9000"}
				// O estado de um trabalhador que não está no ar não vale.
				f.executor.(*fakeExecutor).state = `{"velho":true}`
			},
			want:  dommock.MockState{Running: true, State: `{"a":1}`, Bytes: 7},
			calls: []string{"repo.GetCollection c1", "repo.GetMockConfig c1", "manager.Status c1", "executor.State c1"},
		},
		{
			name: "o estado do trabalhador no ar vale mais que o inicial",
			setup: func(f *testFixture) {
				f.repo.configs = map[string]dommock.MockConfig{"c1": {CollectionID: "c1", Seed: `{"a":1}`}}
				e := f.executor.(*fakeExecutor)
				e.state, e.live = `{"n":30}`, true
			},
			want:  dommock.MockState{State: `{"n":30}`, Bytes: 8},
			calls: []string{"repo.GetCollection c1", "repo.GetMockConfig c1", "manager.Status c1", "executor.State c1"},
		},
		{
			name: "sem executor e sem gerente de mocks",
			setup: func(f *testFixture) {
				f.repo.configs = map[string]dommock.MockConfig{"c1": {CollectionID: "c1", Seed: `{"a":1}`}}
				f.executor, f.manager = nil, nil
			},
			want:  dommock.MockState{State: `{"a":1}`, Bytes: 7},
			calls: []string{"repo.GetCollection c1", "repo.GetMockConfig c1"},
		},
		{
			name: "com o isolamento do processo",
			setup: func(f *testFixture) {
				f.executor = isolatedExecutor{f.executor.(*fakeExecutor), dommock.MockSandboxSeatbelt}
			},
			want:  dommock.MockState{State: "{}", Bytes: 2, Sandbox: dommock.MockSandboxSeatbelt},
			calls: []string{"repo.GetCollection c1", "repo.GetMockConfig c1", "manager.Status c1", "executor.State c1"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			if tc.setup != nil {
				tc.setup(f)
			}
			state, err := f.service().GetState(t.Context(), "c1")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(state, tc.want) {
				t.Errorf("estado = %+v\nquer     %+v", state, tc.want)
			}
			f.assertCalls(t, tc.calls...)
		})
	}

	t.Run("coleção que não existe", func(t *testing.T) {
		f := newFixture()
		_, err := f.service().GetState(t.Context(), "nao-existe")
		assertFailure(t, err, apperr.NotFound, "buscar coleção: não encontrado")
		f.assertCalls(t, "repo.GetCollection nao-existe")
	})
}

func TestGetStateWithUnreadableState(t *testing.T) {
	tooBig := errors.New("o estado passa do limite")
	cases := []struct {
		name     string
		executor func(*fakeExecutor) executor
		want     UnreadableStateError
	}{
		{"sem executor que saiba o isolamento", func(e *fakeExecutor) executor { return e }, UnreadableStateError{}},
		{
			"com o isolamento do processo",
			func(e *fakeExecutor) executor { return isolatedExecutor{e, dommock.MockSandboxSeatbelt} },
			UnreadableStateError{Sandbox: dommock.MockSandboxSeatbelt},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			e := f.executor.(*fakeExecutor)
			e.live = true
			f.executor = tc.executor(e)
			f.failures["executor.State"] = tooBig

			state, err := f.service().GetState(t.Context(), "c1")
			assertFailure(t, err, apperr.Conflict, "o estado passa do limite")
			if !reflect.DeepEqual(state, dommock.MockState{}) {
				t.Errorf("ilegível, e devolveu %+v", state)
			}
			var unreadable *UnreadableStateError
			if !errors.As(err, &unreadable) {
				t.Fatalf("o erro não é um UnreadableStateError: %T", err)
			}
			if !errors.Is(err, tooBig) || apperr.UnwrapMessage(err) != tooBig {
				t.Errorf("o motivo do executor se perdeu: %v", err)
			}
			got := *unreadable
			got.Err = nil
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("isolamento no erro = %+v\nquer                %+v", got, tc.want)
			}
		})
	}
}

func TestResetState(t *testing.T) {
	stateCalls := []string{"repo.GetCollection c1", "repo.GetMockConfig c1", "manager.Status c1", "executor.State c1"}

	t.Run("recarrega e responde o estado", func(t *testing.T) {
		f := newFixture()
		f.repo.configs = map[string]dommock.MockConfig{"c1": {CollectionID: "c1", Seed: `{"n":0}`}}
		f.repo.mocks = []*dommock.Mock{codeMock("m1", "criar")}
		got, err := f.service().ResetState(t.Context(), "c1", false)
		if err != nil || got.State != `{"n":0}` || got.Bytes != 7 {
			t.Fatalf("estado = %+v, %v", got, err)
		}
		// A coleção (o não encontrado), o programa — que a lê de novo —, a
		// recarga e então o estado, que a lê outra vez.
		f.assertCalls(t, append([]string{"repo.GetCollection c1",
			"repo.GetCollection c1", "repo.ListMockSources c1", "repo.GetMockConfig c1",
			`executor.Reset c1 seed={"n":0} sources=1 ctxValid=true`}, stateCalls...)...)
	})

	t.Run("quem desiste interrompe a recarga", func(t *testing.T) {
		f := newFixture()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := f.service().ResetState(ctx, "c1", false); err != nil {
			t.Fatal(err)
		}
		// Ao contrário da recarga de quem grava um mock, esta roda com o
		// contexto do pedido.
		if !slices.Contains(f.calls, "executor.Reset c1 seed= sources=0 ctxValid=false") {
			t.Errorf("a recarga do reset não recebeu o contexto de quem pediu: %q", f.calls)
		}
	})

	t.Run("sem executor só responde o estado", func(t *testing.T) {
		f := newFixture()
		f.executor = nil
		if got, err := f.service().ResetState(t.Context(), "c1", false); err != nil || got.State != "{}" {
			t.Fatalf("estado = %+v, %v", got, err)
		}
		f.assertCalls(t, "repo.GetCollection c1", "repo.GetCollection c1", "repo.GetMockConfig c1", "manager.Status c1")
	})

	t.Run("pelo MCP", func(t *testing.T) {
		f := newFixture()
		_, err := f.service().ResetState(t.Context(), "nao-existe", true)
		assertFailure(t, err, apperr.Forbidden, "o cliente MCP não pode zerar o estado do mock")
		f.assertCalls(t)
	})

	t.Run("coleção que não existe", func(t *testing.T) {
		f := newFixture()
		_, err := f.service().ResetState(t.Context(), "nao-existe", false)
		assertFailure(t, err, apperr.NotFound, "buscar coleção: não encontrado")
		f.assertCalls(t, "repo.GetCollection nao-existe")
	})

	t.Run("a recarga que falha", func(t *testing.T) {
		f := newFixture()
		f.failures["executor.Reset"] = errors.New("o trabalhador não respondeu")
		got, err := f.service().ResetState(t.Context(), "c1", false)
		// A falha do executor é do processo, e não do pedido: indisponível,
		// com o motivo que ele deu.
		assertFailure(t, err, apperr.Unavailable, "o trabalhador não respondeu")
		if !reflect.DeepEqual(got, dommock.MockState{}) {
			t.Errorf("falhou, e devolveu %+v", got)
		}
		// E o estado nem chega a ser lido.
		f.assertCalls(t, "repo.GetCollection c1", "repo.GetCollection c1", "repo.ListMockSources c1", "repo.GetMockConfig c1",
			"executor.Reset c1 seed= sources=0 ctxValid=true")
	})

	t.Run("o estado ilegível depois da recarga", func(t *testing.T) {
		f := newFixture()
		f.failures["executor.State"] = errors.New("ocupado")
		_, err := f.service().ResetState(t.Context(), "c1", false)
		if _, ok := errors.AsType[*UnreadableStateError](err); !ok {
			t.Errorf("erro = %v (%T), quer um UnreadableStateError", err, err)
		}
	})
}

func TestStopForCollection(t *testing.T) {
	t.Run("com tudo", func(t *testing.T) {
		f := newFixture()
		f.service().StopForCollection(t.Context(), "c1")
		f.assertCalls(t, "manager.Apply c1 enabled=false port=0", "executor.Stop c1", "services.RemoveCollection c1")
		f.assertLog(t, 0)
	})

	t.Run("sem nenhum colaborador", func(t *testing.T) {
		f := newFixture()
		f.manager, f.executor, f.services = nil, nil, nil
		f.service().StopForCollection(t.Context(), "c1")
		f.assertCalls(t)
	})

	t.Run("o mock que não desliga só deixa um aviso", func(t *testing.T) {
		f := newFixture()
		f.failures["manager.Apply"] = errDisk
		f.service().StopForCollection(t.Context(), "c1")
		// O resto segue: o trabalhador e os serviços são encerrados.
		f.assertCalls(t, "manager.Apply c1 enabled=false port=0", "executor.Stop c1", "services.RemoveCollection c1")
		f.assertLog(t, 1, "level=WARN", "não foi possível desligar o mock da coleção removida", "collection=c1", "disco cheio")
	})
}
