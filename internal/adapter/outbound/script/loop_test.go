package script

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Testes do laço de eventos e de pm.sendRequest contra servidor httptest.

// httpSender atende pm.sendRequest com o net/http, contra o servidor de
// teste. É o papel que o engine cumpre em produção com o cliente de verdade.
type httpSender struct {
	calls atomic.Int32
	// last guarda a última requisição recebida, para os testes conferirem a
	// forma em que o script a escreveu.
	last atomic.Pointer[Request]
}

func (s *httpSender) Send(ctx context.Context, req Request) (*Response, error) {
	s.calls.Add(1)
	s.last.Store(&req)
	var body io.Reader
	if req.Body != nil {
		switch req.Body.Mode {
		case "raw":
			body = strings.NewReader(req.Body.Raw)
		case "urlencoded":
			v := url.Values{}
			for _, p := range req.Body.URLEncoded {
				if !p.Disabled && p.Key != nil && p.Value != nil {
					v.Add(*p.Key, *p.Value)
				}
			}
			body = strings.NewReader(v.Encode())
		}
	}
	r, err := http.NewRequestWithContext(ctx, req.Method, req.URL.Raw, body)
	if err != nil {
		return nil, err
	}
	for _, kv := range req.Header {
		if !kv.Disabled {
			r.Header.Add(kv.Key, kv.Value)
		}
	}
	started := time.Now()
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	out := &Response{Code: resp.StatusCode, Status: strings.TrimSpace(resp.Status[3:]),
		Body: string(b), ResponseSize: int64(len(b)), ResponseTime: float64(time.Since(started).Milliseconds())}
	for k, vs := range resp.Header {
		for _, v := range vs {
			out.Header = append(out.Header, Header{Key: k, Value: v})
		}
	}
	return out, nil
}

// echoServer devolve, em JSON, o caminho e o corpo de cada requisição, e os
// headers que os testes conferem. /lento só responde depois de 5 s (ou quando
// o cliente desiste); /token devolve um token com o usuário da query.
func echoServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/lento" {
			select {
			case <-time.After(5 * time.Second):
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Eco-Metodo", r.Method)
		w.Header().Set("X-Eco-Auth", r.Header.Get("Authorization"))
		w.Header().Set("X-Eco-Tipo", r.Header.Get("Content-Type"))
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token": "tok-` + r.URL.Query().Get("u") + `"}`))
			return
		}
		text := "null"
		if len(body) > 0 {
			text = string(body)
			if r.Header.Get("Content-Type") != "application/json" {
				text = `"` + strings.ReplaceAll(text, `"`, `\"`) + `"`
			}
		}
		_, _ = w.Write([]byte(`{"caminho": "` + r.URL.Path + `", "corpo": ` + text + `}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A ordem clássica: síncrono, microtarefas, e só então macrotarefas — com as
// microtarefas de cada callback esvaziadas antes do callback seguinte.
func TestEventLoopOrder(t *testing.T) {
	out := runScript(`
		setTimeout(() => { console.log('t20'); }, 20);
		setTimeout(() => { console.log('t0-a'); Promise.resolve().then(() => console.log('micro-de-t0-a')); }, 0);
		setTimeout(() => console.log('t0-b'), 0);
		setImmediate(() => console.log('imediato'));
		Promise.resolve().then(() => console.log('micro-1')).then(() => console.log('micro-2'));
		queueMicrotask(() => console.log('fila'));
		(async () => { console.log('async-inicio'); await null; console.log('async-depois-do-await'); })();
		console.log('sync-fim');
	`)
	if out.Err != nil {
		t.Fatal(out.Err)
	}
	want := "async-inicio,sync-fim,micro-1,fila,async-depois-do-await,micro-2,t0-a,micro-de-t0-a,t0-b,imediato,t20"
	if got := consoleLines(out); got != want {
		t.Errorf("ordem:\n got: %s\nwant: %s", got, want)
	}
}

func TestTimers(t *testing.T) {
	started := time.Now()
	out := runScript(`
		let n = 0;
		const id = setInterval(() => { n++; console.log('tique ' + n); if (n === 3) clearInterval(id); }, 10);
		const cancelado = setTimeout(() => console.log('NÃO DEVE APARECER'), 5);
		clearTimeout(cancelado);
		clearImmediate(setImmediate(() => console.log('NEM ISTO')));
		setTimeout((a, b) => console.log('args ' + a + b), 1, 'x', 'y');
		console.log(typeof id, id > 0);
		// Texto como código nunca é executado.
		try { setTimeout('console.log(1)', 0); } catch (e) { console.log(e.name); }
		const v = await new Promise((resolver) => setTimeout(() => resolver('await no topo'), 80));
		console.log(v);
	`)
	if out.Err != nil {
		t.Fatal(out.Err)
	}
	want := "number true,TypeError,args xy,tique 1,tique 2,tique 3,await no topo"
	if got := consoleLines(out); got != want {
		t.Errorf("temporizadores:\n got: %s\nwant: %s", got, want)
	}
	if d := time.Since(started); d < 30*time.Millisecond || d > 5*time.Second {
		t.Errorf("a execução durou %s; devia esperar os temporizadores e só eles", d)
	}
}

// O coração do laço: o callback de pm.sendRequest roda DEPOIS de o corpo do
// script ter terminado, e a execução só acaba quando ele rodou.
func TestSendRequest(t *testing.T) {
	srv := echoServer(t)
	s := &httpSender{}
	engine := New(Options{Sender: s, Dynamic: &testGenerator{}})
	in := testInput(`
		const base = pm.variables.get('base');
		console.log('antes');
		pm.sendRequest(base + '/token?u=ana', (err, res) => {
			console.log('callback', err, res.code, res.status, res.json().access_token);
			pm.environment.set('token', res.json().access_token);
			pm.test('no callback: resposta é uma Response de verdade', () => {
				pm.expect(res).to.have.status(200);
				pm.expect(res).to.have.header('X-Eco-Metodo', 'GET');
				pm.expect(res).to.be.instanceOf(require('postman-collection').Response);
				// A resposta de pm.sendRequest não tem o atalho .to.
				pm.expect(res.to).to.equal(undefined);
			});
			// Encadeado: uma segunda requisição feita de dentro do callback.
			pm.sendRequest({url: base + '/dados', method: 'POST',
				header: {'Content-Type': 'application/json', Authorization: 'Bearer ' + res.json().access_token},
				body: {mode: 'raw', raw: JSON.stringify({n: 1})}}, function (err2, res2) {
				console.log('callback 2', res2.json().corpo.n, res2.headers.get('x-eco-auth'), this === pm);
			});
		});
		console.log('depois');
		// Forma com promise, que é a que a documentação atual mostra.
		const r3 = await pm.sendRequest(base + '/tres');
		console.log('await', r3.json().caminho);
		pm.test('promise: falha de rede rejeita', async () => {
			let erro = null;
			try { await pm.sendRequest('http://127.0.0.1:1/'); } catch (e) { erro = e; }
			pm.expect(erro).to.be.instanceOf(Error);
		});
		pm.sendRequest('http://127.0.0.1:1/', (err, res) => console.log('erro no callback', typeof err.message, res === undefined));
	`)
	in.Scopes.Local = []Variable{{Key: "base", Value: srv.URL}}
	out := engine.Run(context.Background(), in)
	// A ordem entre os dois testes depende de qual resposta chega antes.
	requireAllPassed(t, out, 2)

	got := consoleLines(out)
	// "antes" e "depois" são o corpo síncrono; os callbacks vêm depois. A ordem
	// entre requisições em paralelo depende da rede, então só o que é garantido
	// é conferido: quem vem antes de quem.
	if !strings.HasPrefix(got, "antes,depois,") {
		t.Errorf("o callback rodou antes do fim do corpo: %s", got)
	}
	for _, substr := range []string{"callback null 200 OK tok-ana", "callback 2 1 Bearer tok-ana true", "await /tres", "erro no callback string true"} {
		if !strings.Contains(got, substr) {
			t.Errorf("faltou %q em: %s", substr, got)
		}
	}
	if strings.Index(got, "callback null") > strings.Index(got, "callback 2") {
		t.Errorf("a requisição encadeada respondeu antes da primeira: %s", got)
	}
	if n := s.calls.Load(); n != 5 {
		t.Errorf("o Sender recebeu %d requisições, esperava 5", n)
	}
	if m := out.Mutations.Environment; len(m) != 1 || m[0].Key != "token" || m[0].Value != "tok-ana" {
		t.Errorf("a mutação feita dentro do callback não voltou: %+v", m)
	}
}

// As formas de argumento do Postman: texto, objeto de coleção (com header em
// mapa, lista ou texto, e cada modo de corpo) e instância da SDK. As
// variáveis NÃO são resolvidas — quem quer {{var}} usa replaceIn.
func TestSendRequestArgumentForms(t *testing.T) {
	srv := echoServer(t)
	s := &httpSender{}
	engine := New(Options{Sender: s, Dynamic: &testGenerator{}})
	in := testInput(`
		const base = pm.variables.get('base');
		pm.test('objeto com header em lista e corpo urlencoded', async () => {
			const r = await pm.sendRequest({url: base + '/form', method: 'POST', header: [{key: 'X-A', value: '1'}],
				body: {mode: 'urlencoded', urlencoded: [{key: 'a', value: '1'}, {key: 'b', value: 'dois'}]}});
			pm.expect(r.json().corpo).to.equal('a=1&b=dois');
		});
		pm.test('instância de Request da SDK', async () => {
			const sdk = require('postman-collection');
			const req = new sdk.Request({url: base + '/sdk', method: 'PUT', body: {mode: 'raw', raw: 'oi'}});
			const r = await pm.sendRequest(req);
			pm.expect(r.headers.get('X-Eco-Metodo')).to.equal('PUT');
			pm.expect(r.json()).to.eql({caminho: '/sdk', corpo: 'oi'});
		});
		pm.test('variáveis não são resolvidas', async () => {
			await pm.sendRequest(base + '/{{naoResolve}}').catch(() => {});
		});
		pm.test('argumento vazio rejeita com o texto do Postman', async () => {
			let m; try { await pm.sendRequest(); } catch (e) { m = e.message; }
			pm.expect(m).to.equal('sendrequest: nothing to request');
		});
		pm.test('com callback devolve pm', () => {
			pm.expect(pm.sendRequest(base + '/x', () => {})).to.equal(pm);
		});
	`)
	in.Scopes.Local = []Variable{{Key: "base", Value: srv.URL}}
	out := engine.Run(context.Background(), in)
	requireAllPassed(t, out, 5)
}

// Sem Sender, o script recebe um erro claro em vez de ficar esperando.
func TestSendRequestWithoutSender(t *testing.T) {
	out := runScript(`
		pm.test('rejeita com mensagem clara', async () => {
			let m; try { await pm.sendRequest('http://exemplo.invalid/'); } catch (e) { m = e.message; }
			pm.expect(m).to.include('não está disponível');
		});
	`)
	requireAllPassed(t, out, 1)
}

// O prazo corta uma requisição pendurada: o contexto cancela o HTTP e o
// script recebe erro de tempo, sem ficar esperando o servidor.
func TestSendRequestRespectsTimeout(t *testing.T) {
	srv := echoServer(t)
	engine := New(Options{Sender: &httpSender{}})
	in := testInput(`pm.test('antes do prazo', () => {}); await pm.sendRequest(pm.variables.get('base') + '/lento'); console.log('NÃO CHEGA AQUI');`)
	in.Scopes.Local = []Variable{{Key: "base", Value: srv.URL}}
	in.Timeout = 150 * time.Millisecond
	started := time.Now()
	out := engine.Run(context.Background(), in)
	if out.Err == nil || out.Err.Kind != ErrTimeout {
		t.Fatalf("esperava erro de prazo, veio %+v", out.Err)
	}
	if d := time.Since(started); d > 2*time.Second {
		t.Errorf("demorou %s para desistir", d)
	}
	// O que o script fez antes de estourar continua valendo.
	if len(out.Tests) != 1 || out.Tests[0].Name != "antes do prazo" || len(out.Console) != 0 {
		t.Errorf("resultado parcial perdido: %+v %+v", out.Tests, out.Console)
	}
}

// Cada pm.sendRequest é uma goroutine e uma conexão: há teto por script.
func TestSendRequestHasCap(t *testing.T) {
	s := &countingSender{}
	engine := New(Options{Sender: s})
	out := engine.Run(context.Background(), testInput(`
		let erro = null;
		for (let i = 0; i < 60; i++) {
			try { pm.sendRequest('http://exemplo.invalid/' + i, () => {}); } catch (e) { erro = e.message; break; }
		}
		console.log(erro);
	`))
	if out.Err != nil {
		t.Fatal(out.Err)
	}
	if got := consoleLines(out); !strings.Contains(got, "limite de 50 requisições") {
		t.Errorf("o teto não foi acusado: %q", got)
	}
	if n := s.n.Load(); n != maxSendRequests {
		t.Errorf("saíram %d requisições; o teto é %d", n, maxSendRequests)
	}
}

// countingSender responde na hora, sem rede.
type countingSender struct{ n atomic.Int32 }

func (s *countingSender) Send(context.Context, Request) (*Response, error) {
	s.n.Add(1)
	return &Response{Code: 204, Status: "No Content"}, nil
}

// panickingSender prova que um pânico de quem implementa Sender não
// derruba o processo: vira erro no callback do script.
type panickingSender struct{}

func (panickingSender) Send(context.Context, Request) (*Response, error) { panic("defeito") }

func TestSendRequestSenderPanic(t *testing.T) {
	engine := New(Options{Sender: panickingSender{}})
	out := engine.Run(context.Background(), testInput(`
		pm.test('o pânico vira erro', async () => {
			let m; try { await pm.sendRequest('http://exemplo.invalid/'); } catch (e) { m = e.message; }
			pm.expect(m).to.include('falha interna');
		});
	`))
	requireAllPassed(t, out, 1)
}

// Cancelar o contexto de quem chamou (o usuário fechou a aba) para o script.
func TestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	started := time.Now()
	out := testEngine.Run(ctx, testInput(`setInterval(() => {}, 5);`))
	if out.Err == nil || out.Err.Kind != ErrTimeout || out.Err.Message != "a execução foi cancelada" {
		t.Errorf("cancelamento: %+v", out.Err)
	}
	if d := time.Since(started); d > 2*time.Second {
		t.Errorf("demorou %s", d)
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Error("o contexto devia estar cancelado")
	}
}

// Um setInterval esquecido prende a execução até o prazo, e o prazo vira erro
// de tempo com o que o script já tinha feito preservado.
func TestTimeoutWithForgottenInterval(t *testing.T) {
	out, d := runScriptWith(100*time.Millisecond, `pm.test('feito', () => {}); setInterval(() => {}, 10);`)
	if out.Err == nil || out.Err.Kind != ErrTimeout {
		t.Fatalf("esperava erro de prazo: %+v", out.Err)
	}
	if d > 2*time.Second {
		t.Errorf("demorou %s", d)
	}
	if len(out.Tests) != 1 {
		t.Errorf("o teste feito antes do prazo se perdeu: %+v", out.Tests)
	}
}
