package script

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// Benchmarks de compilação e execução para detectar regressões ao atualizar
// o goja ou o bootstrap:
//
//	go test ./internal/adapter/outbound/script -run XXX -bench . -benchmem

// O custo que se paga UMA vez por processo.
func BenchmarkCompile(b *testing.B) {
	source, err := bootstrapSource()
	if err != nil {
		b.Fatal(err)
	}
	b.Run("bootstrap", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := compile(bootstrapName, source); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// O custo de uma execução inteira por Run, do jeito que a aplicação usa:
// runtime novo, bootstrap, script, laço, coleta.
func BenchmarkRun(b *testing.B) {
	cases := []struct{ name, code string }{
		{"só o bootstrap", `;`},
		{"variáveis e console", `pm.environment.set('a', pm.variables.get('host')); console.log(pm.response.code, pm.request.headers.get('accept'));`},
		{"legado tests[]", `tests['ok'] = responseCode.code === 200; tests['corpo'] = JSON.parse(responseBody).id === 7;`},
		{"típico: pm.test + pm.expect", `pm.test('status', () => pm.response.to.have.status(200)); pm.test('corpo', () => pm.expect(pm.response.json().id).to.eql(7));`},
	}
	for _, c := range cases {
		in := testInput(c.code)
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if out := testEngine.Run(context.Background(), in); out.Err != nil {
					b.Fatal(out.Err)
				}
			}
		})
	}
}

// Várias execuções ao mesmo tempo: os programas compilados são compartilhados
// sem trava, e cada goroutine tem o seu runtime.
func BenchmarkRunParallel(b *testing.B) {
	in := testInput(`pm.test('status', () => pm.response.to.have.status(200)); pm.test('corpo', () => pm.expect(pm.response.json().id).to.eql(7));`)
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if out := testEngine.Run(context.Background(), in); out.Err != nil {
				b.Fatal(out.Err)
			}
		}
	})
}

// Uma cadeia de três níveis, dois deles vazios: o caso comum de coleção.
func BenchmarkRunChain(b *testing.B) {
	c := makeChain(EventTest, "", "", `pm.test('status', () => pm.response.to.have.status(200));`)
	b.ReportAllocs()
	for b.Loop() {
		if out := testEngine.RunChain(context.Background(), c); out.Err() != nil {
			b.Fatal(out.Err())
		}
	}
}

// FuzzRun: qualquer texto como script nunca dá pânico e sempre termina — no
// prazo, ou no prazo mais a tolerância de abandono quando cai em código
// nativo demorado.
func FuzzRun(f *testing.F) {
	for _, s := range []string{
		``, `;`, `pm.test('a', () => pm.expect(1).to.equal(1));`, `throw 1`, `while(true){}`, `await null; return 5`,
		`setTimeout(() => { throw new Error('x') }, 1)`, `pm.request.url = '{{a}}'; pm.request.body = {mode: 'raw', raw: 1}`,
		`pm.environment.set('a', {b: [1, null]}); pm.variables.replaceIn('{{a}}{{$guid}}{{')`, `Promise.reject(undefined)`,
		`pm.execution.setNextRequest(Symbol())`, `tests[Symbol()] = 1`, `console.log(new Proxy({}, {get() { throw 1 }}))`,
		`require('xml2js').parseString('<a', () => {})`, "`${", `pm.visualizer.set('t', {a: 1n})`, `xml2Json('<a><b/></a>')`,
		`Object.prototype.toJSON = () => { throw 1 }`, `JSON.stringify = null; String = null`,
		// Antes da restauração dos embutidos na coleta, este virava falha interna.
		`Array.prototype.toJSON = () => 1; Object.freeze(Array.prototype)`, `new Uint8Array(1e10)`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, code string) {
		in := testInput(code)
		in.Timeout = 200 * time.Millisecond
		started := time.Now()
		out := testEngine.Run(context.Background(), in)
		if out == nil {
			t.Fatal("Run devolveu nil")
		}
		// A tolerância de abandono mais folga para máquina carregada.
		if d := time.Since(started); d > in.Timeout+abandonGrace+2*time.Second {
			t.Fatalf("Run levou %s", d)
		}
		if out.Err != nil && out.Err.Kind == ErrInternal {
			t.Errorf("falha interna do sandbox: %+v", out.Err)
		}
	})
}

// FuzzXMLToTree: o leitor de XML em Go (base de xml2Json e xml2js) nunca
// dá pânico e devolve JSON válido quando aceita a entrada.
func FuzzXMLToTree(f *testing.F) {
	for _, s := range []string{``, `<a/>`, `<a x="1">t<b>u</b></a>`, `<?xml version="1.0"?><s:E xmlns:s="u"><s:B/></s:E>`, `<a><![CDATA[x<y]]></a>`, `<a>&amp;&lt;</a>`, `<a><b></a>`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, xml string) {
		tree, err := xmlToTree(xml)
		if err != nil {
			return
		}
		if !json.Valid([]byte(tree)) {
			t.Errorf("JSON inválido para %q: %s", xml, tree)
		}
	})
}
