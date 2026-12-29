package script

import (
	"context"
	"strings"
	"testing"
)

// Testes de pm.response e das asserções de resposta/requisição.

func TestResponseAndAssertions(t *testing.T) {
	out := runScript(`
		const r = pm.response;
		pm.test('propriedades', () => {
			pm.expect(r.code).to.equal(200); pm.expect(r.status).to.equal('OK'); pm.expect(r.reason()).to.equal('OK');
			pm.expect(r.responseTime).to.equal(42); pm.expect(r.responseSize).to.equal(61);
			pm.expect(r.headers.get('content-type')).to.include('application/json');
		});
		pm.test('text() e json()', () => {
			pm.expect(r.text()).to.be.a('string').and.include('"nome"');
			pm.expect(r.json()).to.deep.include({id: 7, nome: 'Ana'});
			pm.expect(r.json()).to.not.equal(r.json()); // cada chamada interpreta de novo
		});
		pm.test('details() e size()', () => {
			pm.expect(r.details()).to.include({code: 200, name: 'OK'});
			pm.expect(r.size().body).to.be.a('number');
		});
		pm.test('to.have.status com número e com texto', () => { r.to.have.status(200); r.to.have.status('OK'); r.to.not.have.status(404); });
		pm.test('to.be.ok / success / não erro', () => { r.to.be.ok; r.to.be.success; r.to.not.be.error; r.to.not.be.clientError; r.to.have.statusCodeClass(2); });
		pm.test('statusCode e statusReason explícitos', () => { r.to.have.statusCode(200); r.to.have.statusReason('OK'); });
		pm.test('to.have.header', () => { r.to.have.header('Content-Type'); r.to.have.header('x-rate-limit', '100'); r.to.not.have.header('X-Nope'); });
		pm.test('to.have.jsonBody', () => {
			r.to.have.jsonBody(); r.to.have.jsonBody('perfil.ativo'); r.to.have.jsonBody('tags[1]', 'b');
			r.to.have.jsonBody('perfil', {ativo: true}); r.to.not.have.jsonBody('perfil.inexistente');
		});
		pm.test('to.have.body / withBody / json', () => { r.to.have.body(); r.to.be.withBody; r.to.be.json; r.to.have.body(/"id":\s*7/); r.to.have.body({id: 7, nome: 'Ana', tags: ['a', 'b'], perfil: {ativo: true}}); });
		pm.test('responseTime e responseSize encadeáveis', () => { pm.expect(r).to.have.responseTime.below(100); r.to.have.responseTime.above(1); r.to.have.responseSize.above(0); });
		pm.test('pm.expect comum continua funcionando', () => { pm.expect(1).to.be.ok; pm.expect(0).to.not.be.ok; });
		pm.test('tipos postman', () => { pm.expect(r).to.be.a.postmanResponse; pm.expect(r).to.be.a.postmanRequestOrResponse; });
		pm.test('pm.request também tem to', () => { pm.request.to.have.header('Accept'); pm.expect(pm.request).to.be.a.postmanRequest; });
		pm.test('cookies da resposta', () => pm.expect(r.cookies.count()).to.equal(0));
	`)
	requireAllPassed(t, out, 14)
}

// Mensagens de falha das asserções de resposta/requisição conferidas uma a uma.
func TestAssertionMessages(t *testing.T) {
	cases := []struct {
		name, code, message string
		statusCode          int
		statusText, body    string
	}{
		{"status por número", `r.to.have.status(404)`, "expected response to have status code 404 but got 200", 200, "OK", `{}`},
		{"status por texto numérico (pegadinha do Postman)", `r.to.have.status('200')`, "expected response to have status reason '200' but got 'OK'", 200, "OK", `{}`},
		{"success", `r.to.be.success`, "expected response code to be 2XX but found 500", 500, "Internal Server Error", `{}`},
		{"clientError", `r.to.be.clientError`, "expected response code to be 4XX but found 200", 200, "OK", `{}`},
		{"serverError", `r.to.be.serverError`, "expected response code to be 5XX but found 200", 200, "OK", `{}`},
		{"redirection", `r.to.be.redirection`, "expected response code to be 3XX but found 200", 200, "OK", `{}`},
		{"info", `r.to.be.info`, "expected response code to be 1XX but found 200", 200, "OK", `{}`},
		{"error", `r.to.be.error`, "expected response code to be 4XX or 5XX but found 200", 200, "OK", `{}`},
		{"header com valor", `r.to.have.header('X-Rate-Limit', '5')`, "expected 'X-Rate-Limit' response header to be '5' but got '100'", 200, "OK", `{}`},
		{"withBody", `r.to.be.withBody`, "expected response to have content in body", 204, "No Content", ``},
		{"jsonBody com caminho", `r.to.have.jsonBody('a.b[0]')`, "in response to contain property 'a.b[0]'", 200, "OK", `{"a": {}}`},
		{"jsonBody com valor", `r.to.have.jsonBody('a', 2)`, `expected response body json at "a" to contain`, 200, "OK", `{"a": 1}`},
		{"json inválido", `r.to.be.json`, "expected response body to be a valid json but got error", 200, "OK", `<html>`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := testInput(`const r = pm.response; pm.test('falha', () => ` + c.code + `);`)
			in.Response.Code, in.Response.Status, in.Response.Body = c.statusCode, c.statusText, c.body
			out := testEngine.Run(context.Background(), in)
			requireTests(t, out, "falha=FALHA")
			if len(out.Tests) != 1 || out.Tests[0].Error == nil {
				return
			}
			e := out.Tests[0].Error
			if e.Name != "AssertionError" || !strings.Contains(e.Message, c.message) {
				t.Errorf("mensagem:\n got: %s: %q\nwant: AssertionError contendo %q", e.Name, e.Message, c.message)
			}
		})
	}
}

// Os atalhos de status por nome conferem a razão (sem diferenciar
// maiúsculas) e o código.
func TestStatusShortcuts(t *testing.T) {
	cases := []struct {
		shortcut string
		code     int
		status   string
	}{
		{"ok", 200, "OK"}, {"accepted", 202, "Accepted"}, {"withoutContent", 204, "No Content"},
		{"badRequest", 400, "Bad Request"}, {"unauthorized", 401, "Unauthorized"}, {"unauthorised", 401, "unauthorized"},
		{"forbidden", 403, "Forbidden"}, {"notFound", 404, "Not Found"}, {"notAcceptable", 406, "Not Acceptable"},
		{"rateLimited", 429, "Too Many Requests"},
	}
	for _, c := range cases {
		t.Run(c.shortcut, func(t *testing.T) {
			in := testInput(`pm.test('sim', () => pm.response.to.be.` + c.shortcut + `); pm.test('não', () => pm.response.to.not.be.` + c.shortcut + `);`)
			in.Response.Code, in.Response.Status = c.code, c.status
			requireTests(t, testEngine.Run(context.Background(), in), "sim=ok", "não=FALHA")
		})
	}
	// Sem status do servidor, a razão é o nome padrão do código.
	in := testInput(`pm.test('padrão', () => { pm.expect(pm.response.status).to.equal('Not Found'); pm.response.to.be.notFound; });`)
	in.Response.Code, in.Response.Status = 404, ""
	requireTests(t, testEngine.Run(context.Background(), in), "padrão=ok")
}

// Em pré-requisição não existe resposta: pm.response é undefined, como no
// Postman, e os legados de resposta não existem.
func TestNoResponseInPre(t *testing.T) {
	out := runPreScript(`
		pm.test('pm.response indefinido', () => pm.expect(pm.response).to.be.undefined);
		pm.test('legados de resposta ausentes', () => {
			pm.expect(typeof responseBody).to.equal('undefined');
			pm.expect(typeof postman.getResponseHeader).to.equal('undefined');
		});
	`)
	requireAllPassed(t, out, 2)
}

// O corpo é decodificado pelo host e entregue como texto; responseBody legado
// e text() são o mesmo texto, mesmo com caracteres fora do ASCII.
func TestBodyWithUnicode(t *testing.T) {
	in := testInput(`
		pm.test('texto com acentos', () => {
			pm.expect(pm.response.json().nome).to.equal('Ação ☃');
			pm.expect(responseBody).to.equal(pm.response.text());
		});
		pm.test('stream entrega os bytes em UTF-8', () => {
			pm.expect(Buffer.isBuffer(pm.response.stream)).to.be.true;
			pm.expect(pm.response.stream.toString('utf8')).to.equal(pm.response.text());
		});
	`)
	in.Response.Body = `{"nome": "Ação ☃"}`
	requireAllPassed(t, testEngine.Run(context.Background(), in), 2)
}

// Membros extras de Request/Response e métodos descontinuados que lançam erro.
func TestP2AndP3Members(t *testing.T) {
	out := runScript(`
		const r = pm.response;
		pm.test('contentInfo, encoding e dataURI', () => {
			pm.expect(r.contentInfo()).to.include({mimeType: 'application/json', mimeFormat: 'json', charset: 'utf8'});
			pm.expect(r.dataURI().indexOf('data:application/json;base64,')).to.equal(0);
			pm.expect(r.encoding()).to.be.an('object');
		});
		pm.test('size da requisição e da resposta', () => {
			pm.expect(pm.request.size()).to.include.keys('body', 'header', 'total');
			pm.expect(r.size().total).to.equal(r.size().body + r.size().header);
		});
		pm.test('toLocaleString aceita locale sem Intl', () => pm.expect((1234.5).toLocaleString('pt-BR')).to.equal('1,234.5'));
		pm.test('getRaw e mime lançam como no Postman', () => {
			pm.expect(() => pm.request.url.getRaw()).to.throw();
			pm.expect(() => r.mime()).to.throw();
		});
	`)
	requireAllPassed(t, out, 4)
}
