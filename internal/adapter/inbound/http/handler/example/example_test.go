package example

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
)

func TestSingleResponseCountsStatusAndUnwraps(t *testing.T) {
	rr := httptest.NewRecorder()
	w := &singleResponse{ResponseWriter: rr}
	if _, err := w.Write([]byte("{}")); err != nil {
		t.Fatal(err)
	}
	if w.count != 1 || rr.Code != http.StatusOK {
		t.Errorf("só o corpo: status escrito %d vez(es), %d; quer 1 e 200", w.count, rr.Code)
	}
	w.WriteHeader(http.StatusInternalServerError)
	if w.count != 2 {
		t.Errorf("WriteHeader depois do corpo: %d, quer 2", w.count)
	}
	if err := http.NewResponseController(w).Flush(); err != nil || !rr.Flushed {
		t.Errorf("o gravador por baixo do dublê não foi achado: %v", err)
	}
}

func TestRoutes(t *testing.T) {
	const (
		getReqCall   = "GetRequest r1"
		checkExCall  = "CheckExample (fetched) e1"
		createOkCall = `Create (fetched) "ok" status=200`
		updateOkCall = `Update (fetched) e1 "ok" status=200`
		oneExample   = `{"name":"ok","status":200}`
	)
	runCases(t, []testCase{
		{
			name: "guardar", handle: (*Handler).Create, method: http.MethodPost, id: "r1",
			body:   `{"id":"do-cliente","name":"ok","status":200,"statusText":"200 OK","headers":[{"key":"A","value":"1","enabled":true}],"body":"{}","language":"json","method":"GET","url":"http://x"}`,
			status: http.StatusCreated, wantBody: requestJSON, wantHeader: noWarningsHeader,
			wantCalls: []string{getReqCall, createOkCall},
		},
		{
			name: "guardar com o corpo mínimo", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: `{}`,
			status: http.StatusCreated, wantBody: requestJSON, wantHeader: noWarningsHeader,
			wantCalls: []string{getReqCall, `Create (fetched) "" status=0`},
		},
		{
			name: "guardar um exemplo que foi cortado", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: oneExample,
			warnings: oneWarning,
			status:   http.StatusCreated, wantBody: requestJSON, wantHeader: oneWarningHeader,
			wantCalls: []string{getReqCall, createOkCall},
		},
		{
			name: "guardar com a lista de avisos vazia", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: oneExample,
			warnings: []portable.Warning{},
			status:   http.StatusCreated, wantBody: requestJSON, wantHeader: noWarningsHeader,
			wantCalls: []string{getReqCall, createOkCall},
		},
		{
			name: "trocar", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1", body: `{"id":"outro","name":"renomeado","status":202}`,
			status: http.StatusOK, wantBody: requestJSON, wantHeader: noWarningsHeader,
			wantCalls: []string{getReqCall, checkExCall, `Update (fetched) e1 "renomeado" status=202`},
		},
		{
			name: "trocar por um exemplo que foi cortado", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1", body: oneExample,
			warnings: oneWarning,
			status:   http.StatusOK, wantBody: requestJSON, wantHeader: oneWarningHeader,
			wantCalls: []string{getReqCall, checkExCall, updateOkCall},
		},
		{
			name: "apagar", handle: (*Handler).Delete, method: http.MethodDelete, id: "r1", eid: "e1",
			status: http.StatusOK, wantBody: requestJSON, wantCalls: []string{"Delete r1 e1"},
		},
		{
			name: "criar o mock do exemplo", handle: (*Handler).CreateMock, method: http.MethodPost, id: "r1", eid: "e1",
			status: http.StatusCreated, wantBody: mockJSON, wantCalls: []string{"CreateMock r1 e1"},
		},
		{
			name: "criar o mock com um corpo que não se lê", handle: (*Handler).CreateMock, method: http.MethodPost, id: "r1", eid: "e1", body: malformedJSON,
			status: http.StatusCreated, wantBody: mockJSON, wantCalls: []string{"CreateMock r1 e1"},
		},
		{
			name: "apagar com um corpo que não se lê", handle: (*Handler).Delete, method: http.MethodDelete, id: "r1", eid: "e1", body: malformedJSON,
			status: http.StatusOK, wantBody: requestJSON, wantCalls: []string{"Delete r1 e1"},
		},

		{
			name: "guardar responde a requisição que o serviço devolveu", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: oneExample, returns: fullRequest(),
			status: http.StatusCreated, wantBody: fullRequestJSON, wantHeader: noWarningsHeader, wantCalls: []string{getReqCall, createOkCall},
		},
		{
			name: "trocar responde a requisição que o serviço devolveu", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1", body: oneExample, returns: fullRequest(),
			status: http.StatusOK, wantBody: fullRequestJSON, wantHeader: noWarningsHeader, wantCalls: []string{getReqCall, checkExCall, updateOkCall},
		},
		{
			name: "guardar responde o que o Create devolveu, e não o que o GetRequest devolveu", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: oneExample, readReq: fullRequest(),
			status: http.StatusCreated, wantBody: requestJSON, wantHeader: noWarningsHeader, wantCalls: []string{getReqCall, createOkCall},
		},
		{
			name: "trocar responde o que o Update devolveu, e não o que o GetRequest devolveu", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1", body: oneExample, readReq: fullRequest(),
			status: http.StatusOK, wantBody: requestJSON, wantHeader: noWarningsHeader, wantCalls: []string{getReqCall, checkExCall, updateOkCall},
		},
		{
			name: "apagar responde a requisição que o serviço devolveu", handle: (*Handler).Delete, method: http.MethodDelete, id: "r2", eid: "e1", returns: fullRequest(),
			status: http.StatusOK, wantBody: fullRequestJSON, wantCalls: []string{"Delete r2 e1"},
		},
		{
			name: "apagar o último exemplo de uma requisição vazia", handle: (*Handler).Delete, method: http.MethodDelete, id: "r1", eid: "e1", returns: &collection.Request{},
			status: http.StatusOK, wantBody: emptyRequestJSON, wantCalls: []string{"Delete r1 e1"},
		},
		{
			name: "o mock com tudo preenchido", handle: (*Handler).CreateMock, method: http.MethodPost, id: "r2", eid: "e1", mock: fullMock(),
			status: http.StatusCreated, wantBody: fullMockJSON, wantCalls: []string{"CreateMock r2 e1"},
		},
		{
			name: "o mock com tudo vazio", handle: (*Handler).CreateMock, method: http.MethodPost, id: "r1", eid: "e1", mock: &mock.Mock{},
			status: http.StatusCreated, wantBody: emptyMockJSON, wantCalls: []string{"CreateMock r1 e1"},
		},

		{
			name: "guardar na requisição que não existe, com corpo malformado", handle: (*Handler).Create, method: http.MethodPost, id: "nada", body: malformedJSON,
			errs:   map[string]error{"GetRequest": failErr(apperr.NotFound, "buscar requisição: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar requisição: não encontrado"}`, wantCalls: []string{"GetRequest nada"},
		},
		{
			name: "guardar com falha ao buscar a requisição", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: oneExample,
			errs:   map[string]error{"GetRequest": failErr(apperr.Internal, "buscar requisição: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{getReqCall},
		},
		{
			name: "guardar além do teto de exemplos", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: oneExample,
			warnings:  oneWarning,
			errs:      map[string]error{"Create": failErr(apperr.Unprocessable, "a requisição já tem 50 exemplos, o máximo: apague um antes de guardar outro")},
			status:    http.StatusUnprocessableEntity,
			wantBody:  `{"error":"a requisição já tem 50 exemplos, o máximo: apague um antes de guardar outro"}`,
			wantCalls: []string{getReqCall, createOkCall},
		},
		{
			name: "guardar com o status fora da faixa", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: `{"name":"x","status":42}`,
			errs:      map[string]error{"Create": failErr(apperr.InvalidInput, "o status do exemplo precisa estar entre 100 e 599")},
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"o status do exemplo precisa estar entre 100 e 599"}`,
			wantCalls: []string{getReqCall, `Create (fetched) "x" status=42`},
		},
		{
			name: "guardar na requisição que sumiu depois da busca", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: oneExample,
			errs:   map[string]error{"Create": failErr(apperr.NotFound, "guardar exemplo: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"guardar exemplo: não encontrado"}`, wantCalls: []string{getReqCall, createOkCall},
		},
		{
			name: "guardar com falha na gravação", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: oneExample,
			warnings: oneWarning,
			errs:     map[string]error{"Create": errors.New("erro que ninguém classificou")},
			status:   http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{getReqCall, createOkCall},
		},
		{
			name: "trocar na requisição que não existe, com corpo malformado", handle: (*Handler).Update, method: http.MethodPut, id: "nada", eid: "e1", body: malformedJSON,
			errs:   map[string]error{"GetRequest": failErr(apperr.NotFound, "buscar requisição: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar requisição: não encontrado"}`, wantCalls: []string{"GetRequest nada"},
		},
		{
			name: "trocar o exemplo que não existe, com corpo malformado", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "nada", body: malformedJSON,
			errs:      map[string]error{"CheckExample": failErr(apperr.NotFound, "buscar exemplo: não encontrado")},
			status:    http.StatusNotFound,
			wantBody:  `{"error":"buscar exemplo: não encontrado"}`,
			wantCalls: []string{getReqCall, "CheckExample (fetched) nada"},
		},
		{
			name: "trocar com o status fora da faixa", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1", body: `{"name":"x","status":600}`,
			errs:      map[string]error{"Update": failErr(apperr.InvalidInput, "o status do exemplo precisa estar entre 100 e 599")},
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"o status do exemplo precisa estar entre 100 e 599"}`,
			wantCalls: []string{getReqCall, checkExCall, `Update (fetched) e1 "x" status=600`},
		},
		{
			name: "trocar na requisição que sumiu depois da busca", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1", body: oneExample,
			warnings: oneWarning,
			errs:     map[string]error{"Update": failErr(apperr.NotFound, "atualizar exemplo: não encontrado")},
			status:   http.StatusNotFound, wantBody: `{"error":"atualizar exemplo: não encontrado"}`, wantCalls: []string{getReqCall, checkExCall, updateOkCall},
		},
		{
			name: "trocar com falha na gravação", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1", body: oneExample,
			errs:   map[string]error{"Update": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{getReqCall, checkExCall, updateOkCall},
		},
		{
			name: "apagar da requisição que não existe", handle: (*Handler).Delete, method: http.MethodDelete, id: "nada", eid: "e1",
			errs:   map[string]error{"Delete": failErr(apperr.NotFound, "buscar requisição: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar requisição: não encontrado"}`, wantCalls: []string{"Delete nada e1"},
		},
		{
			name: "apagar o exemplo que não existe", handle: (*Handler).Delete, method: http.MethodDelete, id: "r1", eid: "nada",
			errs:   map[string]error{"Delete": failErr(apperr.NotFound, "buscar exemplo: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar exemplo: não encontrado"}`, wantCalls: []string{"Delete r1 nada"},
		},
		{
			name: "apagar com falha na gravação", handle: (*Handler).Delete, method: http.MethodDelete, id: "r1", eid: "e1",
			errs:   map[string]error{"Delete": failErr(apperr.Internal, "apagar exemplo: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Delete r1 e1"},
		},
		{
			name: "criar o mock de um exemplo que não existe", handle: (*Handler).CreateMock, method: http.MethodPost, id: "r1", eid: "nada",
			errs:   map[string]error{"CreateMock": failErr(apperr.NotFound, "buscar exemplo: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar exemplo: não encontrado"}`, wantCalls: []string{"CreateMock r1 nada"},
		},
		{
			name: "criar o mock com falha na gravação", handle: (*Handler).CreateMock, method: http.MethodPost, id: "r1", eid: "e1",
			errs:   map[string]error{"CreateMock": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"CreateMock r1 e1"},
		},

		{
			name: "guardar com corpo malformado", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON, wantCalls: []string{getReqCall},
		},
		{
			name: "guardar com campo desconhecido", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON, wantCalls: []string{getReqCall},
		},
		{
			name: "guardar sem corpo", handle: (*Handler).Create, method: http.MethodPost, id: "r1",
			status: http.StatusBadRequest, wantBody: emptyErrJSON, wantCalls: []string{getReqCall},
		},
		{
			name: "guardar com o status de tipo errado", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: `{"name":"ok","status":"200"}`,
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"corpo inválido: json: cannot unmarshal string into Go struct field Example.status of type int"}`,
			wantCalls: []string{getReqCall},
		},
		{
			name: "guardar com corpo malformado, em inglês", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: malformedJSON, locale: i18n.En,
			status: http.StatusBadRequest, wantBody: `{"error":"invalid body: unexpected EOF"}`, wantCalls: []string{getReqCall},
		},
		{
			name: "trocar com corpo malformado", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1", body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON, wantCalls: []string{getReqCall, checkExCall},
		},
		{
			name: "trocar com campo desconhecido", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1", body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON, wantCalls: []string{getReqCall, checkExCall},
		},
		{
			name: "trocar sem corpo", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1",
			status: http.StatusBadRequest, wantBody: emptyErrJSON, wantCalls: []string{getReqCall, checkExCall},
		},
		{
			name: "trocar com um corpo que não é objeto", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1", body: `[1]`,
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"corpo inválido: json: cannot unmarshal array into Go value of type dto.Example"}`,
			wantCalls: []string{getReqCall, checkExCall},
		},
	})
}

func TestBodySizeLimitBoundaries(t *testing.T) {
	withName := func(n int) string { return `{"name":"` + strings.Repeat("a", n-len(`{"name":""}`)) + `"}` }
	const limit = handler.MaxRequestBody
	if got := len(withName(limit + 1)); got != limit+1 {
		t.Fatalf("o corpo do teste tem %d bytes, quer %d", got, limit+1)
	}
	name := fmt.Sprintf(`"aaa"…(%d bytes)`, limit-len(`{"name":""}`))
	const (
		getReqCall  = "GetRequest r1"
		checkExCall = "CheckExample (fetched) e1"
	)
	runCases(t, []testCase{
		{
			name: "guardar com o corpo no teto", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: withName(limit),
			status: http.StatusCreated, wantBody: requestJSON, wantHeader: noWarningsHeader,
			wantCalls: []string{getReqCall, "Create (fetched) " + name + " status=0"},
		},
		{
			name: "guardar com um byte além do teto", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: withName(limit + 1),
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{getReqCall},
		},
		{
			name: "trocar com o corpo no teto", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1", body: withName(limit),
			status: http.StatusOK, wantBody: requestJSON, wantHeader: noWarningsHeader,
			wantCalls: []string{getReqCall, checkExCall, "Update (fetched) e1 " + name + " status=0"},
		},
		{
			name: "trocar com um byte além do teto", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1", body: withName(limit + 1),
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{getReqCall, checkExCall},
		},
		{
			name: "trocar com um byte além do teto, em espanhol", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1", body: withName(limit + 1), locale: i18n.Es,
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"el cuerpo supera el límite de 5 MiB"}`, wantCalls: []string{getReqCall, checkExCall},
		},
	})
}

// Garante que Create e Update usam decodificação em stream (handler.Decode),
// e não leitura completa (handler.DecodePUT): conteúdo após o objeto não conta no teto.
func TestTrailingDataAfterObjectIsNotRead(t *testing.T) {
	const (
		getReqCall  = "GetRequest r1"
		checkExCall = "CheckExample (fetched) e1"
		oneExample  = `{"name":"ok","status":200}`
		syntaxErr   = `{"error":"corpo inválido: invalid character ']' looking for beginning of value"}`
	)
	padded := oneExample + strings.Repeat(" ", handler.MaxRequestBody)
	broken := `{"name":]` + strings.Repeat("a", handler.MaxRequestBody)
	runCases(t, []testCase{
		{
			name: "guardar com o corpo que vale e espaços além do teto", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: padded,
			status: http.StatusCreated, wantBody: requestJSON, wantHeader: noWarningsHeader,
			wantCalls: []string{getReqCall, `Create (fetched) "ok" status=200`},
		},
		{
			name: "guardar com erro de sintaxe no começo de um corpo além do teto", handle: (*Handler).Create, method: http.MethodPost, id: "r1", body: broken,
			status: http.StatusBadRequest, wantBody: syntaxErr, wantCalls: []string{getReqCall},
		},
		{
			name: "trocar com o corpo que vale e espaços além do teto", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1", body: padded,
			status: http.StatusOK, wantBody: requestJSON, wantHeader: noWarningsHeader,
			wantCalls: []string{getReqCall, checkExCall, `Update (fetched) e1 "ok" status=200`},
		},
		{
			name: "trocar com erro de sintaxe no começo de um corpo além do teto", handle: (*Handler).Update, method: http.MethodPut, id: "r1", eid: "e1", body: broken,
			status: http.StatusBadRequest, wantBody: syntaxErr, wantCalls: []string{getReqCall, checkExCall},
		},
	})
}
