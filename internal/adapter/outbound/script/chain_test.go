package script

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Testes de pm.execution, pm.visualizer e da cadeia de scripts.

// skipRequest para o script na hora — nem o `finally` do usuário roda — e não
// é erro. Só existe em pré-requisição.
func TestSkipRequest(t *testing.T) {
	out := runPreScript(`
		pm.test('antes de pular', () => {});
		try { pm.execution.skipRequest(); console.log('NÃO'); } catch (e) { console.log('NEM CAPTURA'); } finally { console.log('NEM FINALLY'); }
		pm.test('depois de pular', () => {});
	`)
	if out.Err != nil || !out.Skip || len(out.Tests) != 1 || len(out.Console) != 0 {
		t.Errorf("skip: err=%v skip=%v testes=%d console=%q", out.Err, out.Skip, len(out.Tests), consoleLines(out))
	}

	out = runScript(`pm.execution.skipRequest();`)
	if out.Err == nil || out.Err.Name != "TypeError" || out.Skip {
		t.Errorf("em pós-resposta skipRequest não existe: %+v skip=%v", out.Err, out.Skip)
	}
}

// setNextRequest nas três formas: não dito, um alvo e null.
func TestSetNextRequest(t *testing.T) {
	next := func(code string) NextRequest { return runScript(code).Next }
	if n := next(``); n.Defined {
		t.Errorf("sem chamada não devia estar definida: %+v", n)
	}
	if n := next(`pm.execution.setNextRequest('Login'); pm.execution.setNextRequest('Outra');`); !n.Defined || *n.Value != "Outra" {
		t.Errorf("vale a última chamada: %+v", n)
	}
	// null é "encerre a iteração aqui", e é diferente de não ter dito nada.
	if n := next(`pm.execution.setNextRequest(null);`); !n.Defined || n.Value != nil {
		t.Errorf("null: %+v", n)
	}
	if n := next(`postman.setNextRequest(42);`); !n.Defined || *n.Value != "42" {
		t.Errorf("alvo numérico vira texto: %+v", n)
	}
}

func TestExecutionAndLocation(t *testing.T) {
	out := runScript(`
		pm.test('location é o caminho, com current', () => {
			pm.expect(pm.execution.location).to.eql(['API', 'Usuários', 'Buscar usuário']);
			pm.expect(pm.execution.location.current).to.equal('Buscar usuário');
		});
		pm.test('pm.info', () => {
			pm.expect(pm.info).to.include({eventName: 'test', iteration: 0, iterationCount: 1, requestName: 'Buscar usuário', requestId: 'req-1'});
		});
		pm.test('propriedades de pm são somente leitura', () => {
			const antes = pm.environment; pm.environment = null;
			pm.expect(pm.environment).to.equal(antes);
		});
		pm.test('nomes do Postman que não são produto daqui são undefined', () => {
			pm.expect(pm.datasets).to.be.undefined; pm.expect(pm.mock).to.be.undefined;
		});
	`)
	requireAllPassed(t, out, 4)
}

func TestVisualizer(t *testing.T) {
	out := runScript(`
		pm.visualizer.set('<p>{{nome}}</p>', {nome: 'Ana'}, {x: 1});
		pm.test('validação do template', () => {
			pm.expect(() => pm.visualizer.set(1)).to.throw('Invalid template');
			pm.expect(() => pm.visualizer.set('t', 'texto')).to.throw('Invalid data');
		});
	`)
	requireAllPassed(t, out, 1)
	v := out.Visualizer
	if v == nil || v.Template != "<p>{{nome}}</p>" || string(v.Data) != `{"nome":"Ana"}` || string(v.Options) != `{"x":1}` {
		t.Errorf("visualizer: %+v", v)
	}
	if out := runScript(`pm.visualizer.set('t'); pm.visualizer.clear();`); out.Visualizer != nil {
		t.Errorf("clear: %+v", out.Visualizer)
	}
}

// makeChain monta uma cadeia de três níveis — coleção, pasta, requisição.
func makeChain(event string, codes ...string) Chain {
	in := testInput("")
	c := Chain{Event: event, Info: in.Info, Request: in.Request, Cookies: in.Cookies, Scopes: in.Scopes, Timeout: 10 * time.Second}
	if event == EventTest {
		c.Response = in.Response
	}
	owners := []struct{ owner, name string }{{OwnerCollection, "API"}, {OwnerFolder, "Usuários"}, {OwnerRequest, "Buscar usuário"}}
	for i, code := range codes {
		d := owners[min(i, len(owners)-1)]
		c.Scripts = append(c.Scripts, Script{Name: event + " · " + d.name, Owner: d.owner, OwnerName: d.name, Code: code})
	}
	return c
}

func TestChain(t *testing.T) {
	c := makeChain(EventPrerequest,
		`pm.collectionVariables.set('daColecao', 5); pm.variables.set('local', 'l'); var soAqui = 1;
		 pm.test('coleção vê o próprio dono', () => pm.expect(pm.execution.location.current).to.equal('API'));`,
		`pm.request.headers.add({key: 'X-Pasta', value: 'p'}); pm.environment.unset('token');`,
		`pm.test('variável da coleção, tipada', () => pm.expect(pm.collectionVariables.get('daColecao')).to.equal(5));
		 pm.test('local atravessa', () => pm.expect(pm.variables.get('local')).to.equal('l'));
		 pm.test('header da pasta visto', () => pm.expect(pm.request.headers.get('X-Pasta')).to.equal('p'));
		 pm.test('unset da pasta visto', () => pm.expect(pm.environment.has('token')).to.be.false);
		 pm.test('var do script anterior não existe', () => pm.expect(typeof soAqui).to.equal('undefined'));
		 pm.execution.setNextRequest('Depois');`,
	)
	scopesBefore := len(c.Scopes.Environment)
	out := testEngine.RunChain(context.Background(), c)
	if len(out.Results) != 3 {
		t.Fatalf("resultados: %d", len(out.Results))
	}
	for _, r := range out.Results {
		if r.Err != nil {
			t.Fatalf("%s: %v", r.Script.Name, r.Err)
		}
		if r.Script.Code != "" {
			t.Error("o código não deve ser repetido no resultado")
		}
		for _, tr := range r.Tests {
			if !tr.Passed {
				t.Errorf("%s / %s: %+v", r.Script.Name, tr.Name, tr.Error)
			}
		}
	}
	if len(out.Results[2].Tests) != 5 {
		t.Errorf("testes do script da requisição: %d", len(out.Results[2].Tests))
	}
	if !out.RequestChanged || out.Request == nil || len(out.Request.Header) == 0 {
		t.Errorf("a requisição mutada pela pasta não voltou: mudou=%v %+v", out.RequestChanged, out.Request)
	}
	if out.Next.Value == nil || *out.Next.Value != "Depois" {
		t.Errorf("setNextRequest: %+v", out.Next)
	}
	if len(out.Mutations.Collection) != 1 || len(out.Mutations.Environment) != 1 || len(out.Mutations.Local) != 1 {
		t.Errorf("mutações: %+v", out.Mutations)
	}
	// Os escopos devolvidos já têm as mutações, tipadas.
	found := false
	for _, v := range out.Scopes.Collection {
		if v.Key == "daColecao" && v.Value == float64(5) {
			found = true
		}
	}
	if !found {
		t.Errorf("escopo da coleção: %+v", out.Scopes.Collection)
	}
	for _, v := range out.Scopes.Environment {
		if v.Key == "token" {
			t.Error("o unset não foi aplicado ao escopo devolvido")
		}
	}
	// As fatias de quem chamou não foram alteradas.
	if len(c.Scopes.Environment) != scopesBefore {
		t.Error("RunChain alterou os escopos de quem chamou")
	}
	if out.Err() != nil {
		t.Errorf("Err: %v", out.Err())
	}
}

// Script vazio não roda nem aparece; requisição sem mutação não é marcada.
func TestChainSkipsEmptyAndDoesNotMarkChange(t *testing.T) {
	out := testEngine.RunChain(context.Background(), makeChain(EventPrerequest, "", "  \n", `pm.request.headers.get('Accept');`))
	if len(out.Results) != 1 || out.Results[0].Script.OwnerName != "Buscar usuário" {
		t.Fatalf("resultados: %+v", out.Results)
	}
	if out.RequestChanged || out.Request == nil {
		t.Errorf("mudou=%v request=%v", out.RequestChanged, out.Request)
	}
	// Cadeia sem script nenhum devolve a requisição como veio.
	out = testEngine.RunChain(context.Background(), makeChain(EventPrerequest))
	if len(out.Results) != 0 || out.Request == nil || out.Request.URL.Raw == "" || out.RequestChanged {
		t.Errorf("cadeia vazia: %+v", out)
	}
}

// Erro no meio: sem StopOnError os seguintes rodam (como no Postman); com
// ele a cadeia para ali. Err devolve o primeiro.
func TestChainWithError(t *testing.T) {
	c := makeChain(EventTest, `pm.environment.set('a', 1);`, `throw new Error('na pasta');`, `pm.test('rodou', () => {});`)
	out := testEngine.RunChain(context.Background(), c)
	if len(out.Results) != 3 || len(out.Results[2].Tests) != 1 {
		t.Errorf("sem StopOnError a cadeia devia seguir: %+v", out.Results)
	}
	if e := out.Err(); e == nil || e.Message != "na pasta" {
		t.Errorf("Err: %+v", e)
	}
	if out.Request != nil {
		t.Error("em teste a cadeia não devolve requisição")
	}

	c.StopOnError = true
	out = testEngine.RunChain(context.Background(), c)
	if len(out.Results) != 2 {
		t.Errorf("com StopOnError a cadeia devia parar: %d resultados", len(out.Results))
	}
	if len(out.Mutations.Environment) != 1 {
		t.Errorf("as mutações de antes do erro valem: %+v", out.Mutations)
	}
}

// StopOnFailure é o --bail do Newman: o script com a asserção reprovada roda
// até o fim (o console dele chega), e os seguintes da fase não rodam. Teste
// pulado não é falha, e erro de script sozinho não para — isso é StopOnError.
func TestChainStopsOnFailedAssertion(t *testing.T) {
	cases := []struct {
		name    string
		codes   []string
		results int
	}{
		{"para depois da reprovada",
			[]string{`pm.test('falha', () => { throw new Error('não') }); console.log('fim do script')`, `pm.test('não roda', () => {})`}, 1},
		{"pulado não para",
			[]string{`pm.test.skip('depois', () => {})`, `pm.test('roda', () => {})`}, 2},
		{"aprovado não para",
			[]string{`pm.test('ok', () => {})`, `pm.test('roda', () => {})`}, 2},
		{"erro de script não é asserção",
			[]string{`throw new Error('quebrou')`, `pm.test('roda', () => {})`}, 2},
		{"a reprovada no meio corta só o que vem depois",
			[]string{`pm.test('ok', () => {})`, `pm.test('falha', () => { pm.expect(1).to.equal(2) })`, `pm.test('não roda', () => {})`}, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ch := makeChain(EventTest, c.codes...)
			ch.StopOnFailure = true
			out := testEngine.RunChain(context.Background(), ch)
			if len(out.Results) != c.results {
				t.Fatalf("rodaram %d scripts, queria %d: %+v", len(out.Results), c.results, out.Results)
			}
		})
	}

	// O console do script que reprovou chega: ele terminou.
	ch := makeChain(EventPrerequest, cases[0].codes...)
	ch.StopOnFailure = true
	out := testEngine.RunChain(context.Background(), ch)
	if len(out.Results) != 1 || len(out.Results[0].Console) != 1 || out.Results[0].Console[0].Message != "fim do script" {
		t.Errorf("o script reprovado devia rodar até o fim: %+v", out.Results)
	}
	// Sem a opção, nada muda: a cadeia segue como no Postman.
	out = testEngine.RunChain(context.Background(), makeChain(EventTest, cases[0].codes...))
	if len(out.Results) != 2 {
		t.Errorf("sem StopOnFailure a cadeia devia seguir: %d resultados", len(out.Results))
	}
}

// Prazo negativo tira o limite (o --timeout-script 0 do Newman): um script que
// espera mais do que o prazo do Engine termina, e só o contexto o interrompe.
func TestNegativeTimeoutIsUnlimited(t *testing.T) {
	short := New(Options{Timeout: 50 * time.Millisecond, Dynamic: &testGenerator{}})
	wait := `setTimeout(() => pm.test('esperou', () => {}), 200)`

	in := testInput(wait)
	in.Timeout = 0
	if out := short.Run(context.Background(), in); out.Err == nil || out.Err.Kind != ErrTimeout {
		t.Fatalf("com o prazo do Engine (50 ms) o script devia estourar: %+v", out.Err)
	}

	in.Timeout = -1
	out := short.Run(context.Background(), in)
	if out.Err != nil || len(out.Tests) != 1 || !out.Tests[0].Passed {
		t.Fatalf("sem limite o script devia terminar: erro %v, testes %+v", out.Err, out.Tests)
	}

	// O Engine inteiro sem limite, e a cadeia herdando dele.
	unlimited := New(Options{Timeout: -1, Dynamic: &testGenerator{}})
	ch := makeChain(EventTest, wait)
	ch.Timeout = 0
	if out := unlimited.RunChain(context.Background(), ch); out.Err() != nil || len(out.Results[0].Tests) != 1 {
		t.Fatalf("Engine sem limite: %+v", out.Results)
	}

	// Sem limite, o cancelamento de quem chamou continua valendo, e a mensagem
	// não fala de um prazo que não existe.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	in.Code = `while (true) {}`
	out = unlimited.Run(ctx, in)
	if out.Err == nil || out.Err.Kind != ErrTimeout || strings.Contains(out.Err.Message, "-1") {
		t.Errorf("o prazo de quem chamou devia interromper: %+v", out.Err)
	}
	if timeoutText(-1) != "sem limite" || timeoutText(0) != "sem limite" || timeoutText(time.Second) != "1s" {
		t.Error("timeoutText")
	}
}

// skipRequest no primeiro script pula o resto da cadeia.
func TestChainWithSkip(t *testing.T) {
	out := testEngine.RunChain(context.Background(), makeChain(EventPrerequest,
		`pm.execution.skipRequest();`, `pm.test('não roda', () => {});`))
	if !out.Skip || len(out.Results) != 1 || out.Err() != nil {
		t.Errorf("skip: %+v", out)
	}
}

// O cancelamento de quem chamou para a cadeia.
func TestChainCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out := testEngine.RunChain(ctx, makeChain(EventTest, `pm.test('a', () => {});`, `pm.test('b', () => {});`))
	// Nada roda, mas a cadeia não pode parecer bem-sucedida: quem chama decide
	// por Err() se a requisição sai.
	if len(out.Results) != 1 || len(out.Results[0].Tests) != 0 || out.Err() == nil || out.Err().Kind != ErrTimeout {
		t.Errorf("com o contexto cancelado nada roda e o erro é acusado: %+v", out.Results)
	}
}

// replaceIn em cadeia enxerga o que o script anterior definiu, com as
// dinâmicas resolvidas pelo gerador do Engine.
func TestChainReplaceIn(t *testing.T) {
	out := testEngine.RunChain(context.Background(), makeChain(EventPrerequest,
		`pm.environment.set('base', 'https://{{host}}');`,
		`pm.test('replaceIn', () => {
			pm.expect(pm.variables.replaceIn('{{base}}/x')).to.equal('https://ambiente.exemplo.com/x');
			pm.expect(pm.variables.replaceIn('{{$guid}}')).to.match(/^00000000-0000-4000-8000-/);
		});`))
	for _, r := range out.Results {
		for _, tr := range r.Tests {
			if !tr.Passed {
				t.Errorf("%s: %+v", tr.Name, tr.Error)
			}
		}
	}
	if len(out.Results) != 2 || len(out.Results[1].Tests) != 1 {
		t.Errorf("resultados: %+v", out.Results)
	}
	if !strings.HasPrefix(out.Results[0].Script.Name, "prerequest") {
		t.Errorf("nome: %q", out.Results[0].Script.Name)
	}
}
