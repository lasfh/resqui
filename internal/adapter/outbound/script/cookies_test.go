package script

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// Testes de pm.cookies e pm.cookies.jar() sobre CookieStore.

// testJar é um CookieStore em memória, por URL exata: o bastante para os
// testes conferirem o que o script pediu.
type testJar struct {
	mu    sync.Mutex
	byURL map[string][]Cookie
	fail  bool
	ops   []string
}

func (j *testJar) record(op string) {
	j.ops = append(j.ops, op)
}

func (j *testJar) Cookies(_ context.Context, url string) ([]Cookie, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.record("list " + url)
	if j.fail {
		return nil, errors.New("guarda-cookies indisponível")
	}
	return append([]Cookie(nil), j.byURL[url]...), nil
}

func (j *testJar) Set(_ context.Context, url string, c Cookie) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.record("set " + url + " " + c.Name)
	list := j.byURL[url][:0:0]
	for _, x := range j.byURL[url] {
		if x.Name != c.Name {
			list = append(list, x)
		}
	}
	j.byURL[url] = append(list, c)
	return nil
}

func (j *testJar) Remove(_ context.Context, url, name string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.record("remove " + url + " " + name)
	list := j.byURL[url][:0:0]
	for _, x := range j.byURL[url] {
		if x.Name != name {
			list = append(list, x)
		}
	}
	j.byURL[url] = list
	return nil
}

func (j *testJar) Clear(_ context.Context, url string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.record("clear " + url)
	delete(j.byURL, url)
	return nil
}

// pm.cookies é a lista dos cookies que valem para a URL da requisição.
func TestPmCookies(t *testing.T) {
	out := runScript(`
		pm.test('has e get sem diferenciar maiúsculas, valor decodificado', () => {
			pm.expect(pm.cookies.has('sessao')).to.be.true;
			pm.expect(pm.cookies.has('SESSAO')).to.be.true;
			pm.expect(pm.cookies.get('sessao')).to.equal('abc 123');
			pm.expect(pm.cookies.has('nada')).to.be.false;
		});
		pm.test('one devolve o Cookie', () => {
			const c = pm.cookies.one('sessao');
			pm.expect(c.name).to.equal('sessao'); pm.expect(c.domain).to.equal('api.exemplo.com'); pm.expect(c.path).to.equal('/');
		});
		pm.test('toObject e count', () => {
			pm.expect(pm.cookies.toObject()).to.eql({sessao: 'abc 123'});
			pm.expect(pm.cookies.count()).to.equal(1);
		});
	`)
	requireAllPassed(t, out, 3)
}

func TestCookieJar(t *testing.T) {
	jar := &testJar{byURL: map[string][]Cookie{"https://a.exemplo.com/": {{Name: "x", Value: "1"}}}}
	engine := New(Options{Cookies: jar})
	out := engine.Run(context.Background(), testInput(`
		const jar = pm.cookies.jar();
		const u = 'https://a.exemplo.com/';
		pm.test('get com promise', async () => pm.expect(await jar.get(u, 'x')).to.equal('1'));
		pm.test('get de cookie que não existe é null', async () => pm.expect(await jar.get(u, 'nada')).to.equal(null));
		pm.test('set, getAll, unset e clear', async () => {
			await jar.set(u, 'novo', 'v');
			await jar.set(u, {name: 'obj', value: 'o', httpOnly: true, maxAge: 60});
			const todos = await jar.getAll(u);
			pm.expect(todos.count()).to.equal(3);
			const semHttp = await jar.getAll(u, {http: false});
			pm.expect(semHttp.count()).to.equal(2);
			await jar.unset(u, 'novo');
			pm.expect(await jar.get(u, 'novo')).to.equal(null);
			await jar.clear(u);
			pm.expect((await jar.getAll(u)).count()).to.equal(0);
		});
		pm.test('callback no estilo do Postman', (done) => {
			jar.get(u, 'x', (err, v) => { try { pm.expect(err).to.equal(null); done(); } catch (e) { done(e); } });
		});
		pm.test('erros de argumento com o texto do Postman', () => {
			pm.expect(() => jar.get('', 'x')).to.throw('CookieJar.get() requires a valid url');
			pm.expect(() => jar.get(u, 1)).to.throw('CookieJar.get() requires cookie name to be a string');
			pm.expect(() => jar.get(u, 'x', 'não é função')).to.throw('callback needs to be a function');
		});
	`))
	requireAllPassed(t, out, 5)
	jar.mu.Lock()
	defer jar.mu.Unlock()
	// O clear apagou tudo; o que se confere é que cada operação chegou.
	seen := map[string]bool{}
	for _, op := range jar.ops {
		seen[strings.Fields(op)[0]] = true
	}
	for _, op := range []string{"list", "set", "remove", "clear"} {
		if !seen[op] {
			t.Errorf("a operação %s não chegou ao CookieStore: %v", op, jar.ops)
		}
	}
}

// Max-Age chega ao Go já convertido em data de expiração.
func TestCookieJarMaxAgeBecomesDate(t *testing.T) {
	jar := &testJar{byURL: map[string][]Cookie{}}
	engine := New(Options{Cookies: jar})
	out := engine.Run(context.Background(), testInput(`
		await pm.cookies.jar().set('https://a/', {name: 'c', value: 'v', maxAge: 3600, secure: true});
	`))
	if out.Err != nil {
		t.Fatal(out.Err)
	}
	c := jar.byURL["https://a/"]
	if len(c) != 1 || !c[0].Secure || c[0].Expires.IsZero() {
		t.Fatalf("cookie gravado: %+v", c)
	}
	if d := time.Until(c[0].Expires); d < 59*time.Minute || d > 61*time.Minute {
		t.Errorf("expiração a %s daqui", d)
	}
}

// Sem CookieStore, ou com um que falha, o script recebe erro claro.
func TestCookieJarUnavailable(t *testing.T) {
	out := runScript(`
		pm.test('sem jar', async () => {
			let m; try { await pm.cookies.jar().get('https://a/', 'x'); } catch (e) { m = e.message; }
			pm.expect(m).to.include('não está disponível');
		});
	`)
	requireAllPassed(t, out, 1)

	engine := New(Options{Cookies: &testJar{byURL: map[string][]Cookie{}, fail: true}})
	out = engine.Run(context.Background(), testInput(`
		pm.test('jar que falha', async () => {
			let m; try { await pm.cookies.jar().getAll('https://a/'); } catch (e) { m = e.message; }
			pm.expect(m).to.equal('guarda-cookies indisponível');
		});
	`))
	requireAllPassed(t, out, 1)
}
