package script

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// Testes de mutação de pm.request em pré-requisição, modos de corpo e auth.

func TestRequestMutation(t *testing.T) {
	out := runPreScript(`
		pm.request.headers.upsert({key: 'Authorization', value: 'Bearer ' + pm.environment.get('token')});
		pm.request.headers.remove('X-Trace');
		pm.request.method = 'post';
		pm.request.url.query.add({key: 'assinatura', value: 'abc123'});
		pm.request.url.variables.one('id').set('99');
		pm.request.body = new (require('postman-collection').RequestBody)({mode: 'raw', raw: JSON.stringify({a: 1}), options: {raw: {language: 'json'}}});
		pm.request.body.raw = JSON.stringify({a: 2});
		pm.test('eventName', () => pm.expect(pm.info.eventName).to.equal('prerequest'));
	`)
	requireTests(t, out, "eventName=ok")
	if out.Request == nil || !out.RequestChanged {
		t.Fatalf("a requisição mutada não voltou: %+v (mudou=%v)", out.Request, out.RequestChanged)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(struct {
		M string
		U string
		H []Header
		B *Body
		V []Variable
	}{out.Request.Method, out.Request.URL.Raw, out.Request.Header, out.Request.Body, out.Request.URL.Variable})
	got := strings.TrimSpace(buf.String())
	want := `{"M":"post","U":"https://api.exemplo.com:8443/v1/users/99/posts?ativo=true&tag=a&tag=b&assinatura=abc123#topo","H":[{"key":"Accept","value":"application/json"},{"key":"X-Off","value":"x","disabled":true},{"key":"Authorization","value":"Bearer t-123"}],"B":{"mode":"raw","raw":"{\"a\":2}","options":{"raw":{"language":"json"}}},"V":[{"key":"id","value":"99"}]}`
	if got != want {
		t.Errorf("requisição mutada:\n got: %s\nwant: %s", got, want)
	}
}

// Ler pm.request (ou serializá-lo) sem alterar nada não conta como mudança:
// quem chama só converte a requisição de volta quando RequestChanged é
// verdadeiro. Alterar e desfazer também não conta — o que vale é o resultado.
func TestRequestChanged(t *testing.T) {
	cases := []struct {
		name, code string
		changed    bool
	}{
		{"só lê", `pm.request.url.toString(); pm.request.headers.get('Accept'); JSON.stringify(pm.request);`, false},
		{"altera e desfaz", `pm.request.headers.add({key: 'X', value: '1'}); pm.request.headers.remove('X');`, false},
		{"script vazio de efeito", `console.log('nada');`, false},
		{"muda método", `pm.request.method = 'PUT';`, true},
		{"muda header", `pm.request.headers.upsert({key: 'Accept', value: 'text/plain'});`, true},
		{"muda url inteira", `pm.request.url = 'https://outro.exemplo.com/x';`, true},
		{"desliga header", `pm.request.headers.one('X-Off').disabled = false;`, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out := runPreScript(c.code)
			if out.Err != nil {
				t.Fatal(out.Err)
			}
			if out.Request == nil {
				t.Fatal("em pré-requisição a requisição sempre volta")
			}
			if out.RequestChanged != c.changed {
				t.Errorf("RequestChanged = %v, esperava %v", out.RequestChanged, c.changed)
			}
		})
	}
	// Em teste a requisição não volta.
	if out := runScript(`pm.request.method = 'PUT';`); out.Request != nil || out.RequestChanged {
		t.Errorf("em teste a requisição não devia voltar: %+v", out.Request)
	}
}

// Cada modo de corpo vai ao script e volta igual, e o script consegue trocar
// um pelo outro.
func TestBodyRoundTrip(t *testing.T) {
	str := func(s string) *string { return &s }
	bodies := map[string]*Body{
		"raw":        {Mode: "raw", Raw: `{"a": 1}`, Options: json.RawMessage(`{"raw":{"language":"json"}}`)},
		"urlencoded": {Mode: "urlencoded", URLEncoded: []Param{{Key: str("a"), Value: str("1")}, {Key: str("b"), Value: str("x y"), Disabled: true}}},
		"formdata":   {Mode: "formdata", FormData: []Param{{Key: str("campo"), Value: str("v"), Type: "text"}, {Key: str("arq"), Type: "file", Src: "/tmp/a.png"}}},
		"graphql":    {Mode: "graphql", GraphQL: json.RawMessage(`{"query":"{ eu { id } }","variables":"{\"a\":1}"}`)},
		"file":       {Mode: "file", File: json.RawMessage(`{"src":"/tmp/a.bin"}`)},
	}
	for mode, body := range bodies {
		t.Run(mode, func(t *testing.T) {
			in := preInput(`
				pm.test('modo', () => pm.expect(pm.request.body.mode).to.equal('` + mode + `'));
				// Forçar a ida e volta sem mudança: reatribuir o mesmo corpo.
				pm.request.body = pm.request.body.toJSON();
			`)
			in.Request.Body = body
			out := testEngine.Run(context.Background(), in)
			requireTests(t, out, "modo=ok")
			if out.Request == nil || out.Request.Body == nil {
				t.Fatal("o corpo não voltou")
			}
			a, _ := json.Marshal(body)
			b, _ := json.Marshal(out.Request.Body)
			if string(a) != string(b) {
				t.Errorf("corpo mudou na ida e volta:\n foi: %s\nveio: %s", a, b)
			}
			if out.RequestChanged {
				t.Error("ida e volta sem mudança marcou RequestChanged")
			}
		})
	}

	out := runPreScript(`
		pm.request.body = new (require('postman-collection').RequestBody)({mode: 'raw', raw: 'x'});
		pm.request.body.update({mode: 'urlencoded', urlencoded: [{key: 'k', value: 'v'}]});
		pm.test('toString da urlencoded é a query', () => pm.expect(pm.request.body.toString()).to.equal('k=v'));
	`)
	requireTests(t, out, "toString da urlencoded é a query=ok")
	if b := out.Request.Body; b == nil || b.Mode != "urlencoded" || len(b.URLEncoded) != 1 || *b.URLEncoded[0].Key != "k" {
		t.Errorf("troca de modo: %+v", b)
	}
}

// A autenticação vai e volta crua, e o script pode trocá-la ou removê-la.
func TestAuthRoundTrip(t *testing.T) {
	in := preInput(`
		pm.test('tipo e parâmetros', () => {
			pm.expect(pm.request.auth.type).to.equal('bearer');
			pm.expect(pm.request.auth.parameters().get('token')).to.equal('{{token}}');
		});
		pm.request.authorizeUsing('basic', {username: 'ana', password: 'x'});
	`)
	in.Request.Auth = json.RawMessage(`{"type":"bearer","bearer":[{"key":"token","value":"{{token}}","type":"string"}]}`)
	out := testEngine.Run(context.Background(), in)
	requireTests(t, out, "tipo e parâmetros=ok")
	var auth struct {
		Type  string `json:"type"`
		Basic []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"basic"`
	}
	if err := json.Unmarshal(out.Request.Auth, &auth); err != nil || auth.Type != "basic" || len(auth.Basic) != 2 {
		t.Errorf("autenticação trocada: %s (%v)", out.Request.Auth, err)
	}

	in.Code = `pm.request.authorizeUsing(null);`
	out = testEngine.Run(context.Background(), in)
	if out.Err != nil || len(out.Request.Auth) != 0 || !out.RequestChanged {
		t.Errorf("autenticação removida: %s (mudou=%v, erro=%v)", out.Request.Auth, out.RequestChanged, out.Err)
	}
}
