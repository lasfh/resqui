package request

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
)

func TestSingleWriterCountsStatusAndExposesUnwrap(t *testing.T) {
	rec := httptest.NewRecorder()
	w := &singleWriter{ResponseWriter: rec}
	if _, err := w.Write([]byte("{}")); err != nil {
		t.Fatal(err)
	}
	if w.writes != 1 || rec.Code != http.StatusOK {
		t.Errorf("só o corpo: status escrito %d vez(es), %d; quer 1 e 200", w.writes, rec.Code)
	}
	w.WriteHeader(http.StatusInternalServerError)
	if w.writes != 2 {
		t.Errorf("WriteHeader depois do corpo: %d, quer 2", w.writes)
	}
	if err := http.NewResponseController(w).Flush(); err != nil || !rec.Flushed {
		t.Errorf("o gravador por baixo do dublê não foi achado: %v", err)
	}
}

func TestMaxBodyBytesValue(t *testing.T) {
	if MaxBodyBytes != 64<<20 {
		t.Errorf("MaxCorpo = %d bytes, quer %d (64 MiB)", MaxBodyBytes, 64<<20)
	}
	if MaxBodyBytes != handler.MaxImportBody {
		t.Errorf("MaxCorpo = %d, e o teto da importação, %d: têm de ser o mesmo", MaxBodyBytes, handler.MaxImportBody)
	}
}

func TestRoutes(t *testing.T) {
	const (
		getCollection = "GetCollection c1"
		getReq        = "Get r1"
		createListar  = `Create (a que o GetCollection devolveu) "listar" pasta=<raiz> exemplos=0`
		updateName    = `Update (o que o Get devolveu) "outro" [name]`
	)
	overDefaultLimit := `{"name":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}`
	longName := fmt.Sprintf(`"aaa"…(%d bytes)`, handler.MaxRequestBody)

	runCases(t, []testCase{
		{
			name: "criar", serve: (*Handler).Create, method: http.MethodPost, id: "c1",
			body:   `{"name":"listar","method":"GET","url":"/users","folderId":"p1","examples":[{"name":"ok","status":200},{"name":"nada","status":404}]}`,
			status: http.StatusCreated, wantBody: requestJSON,
			wantCalls: []string{getCollection, `Create (a que o GetCollection devolveu) "listar" pasta=p1 exemplos=2`},
		},
		{
			name: "criar com o corpo mínimo", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{}`,
			status: http.StatusCreated, wantBody: requestJSON,
			wantCalls: []string{getCollection, `Create (a que o GetCollection devolveu) "" pasta=<raiz> exemplos=0`},
		},
		{
			name: "criar com exemplos cortados", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"listar"}`,
			warnings: twoWarnings,
			status:   http.StatusCreated, wantBody: requestJSON, wantHeader: twoWarningsHeader,
			wantCalls: []string{getCollection, createListar},
		},
		{
			name: "criar com a lista de avisos vazia", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"listar"}`,
			warnings: []portable.Warning{},
			status:   http.StatusCreated, wantBody: requestJSON,
			wantCalls: []string{getCollection, createListar},
		},
		{
			name: "criar com um corpo maior que o teto comum", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: overDefaultLimit,
			status: http.StatusCreated, wantBody: requestJSON,
			wantCalls: []string{getCollection, "Create (a que o GetCollection devolveu) " + longName + " pasta=<raiz> exemplos=0"},
		},
		{
			name: "buscar", serve: (*Handler).Get, method: http.MethodGet, id: "r1",
			status: http.StatusOK, wantBody: requestJSON, wantCalls: []string{getReq},
		},
		{
			name: "atualizar", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: `{"name":"outro","examples":null,"options":{}}`,
			status: http.StatusOK, wantBody: requestJSON,
			wantCalls: []string{getReq, `Update (o que o Get devolveu) "outro" [examples name options]`},
		},
		{
			name: "atualizar com o corpo sem campo nenhum", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: `{}`,
			status: http.StatusOK, wantBody: requestJSON,
			wantCalls: []string{getReq, `Update (o que o Get devolveu) "" []`},
		},
		{
			// As chaves seguem cruas ao serviço, que decide o que conta como presente.
			name: "atualizar com a chave em outra caixa", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: `{"NAME":"caixa","ſcripts":{}}`,
			status: http.StatusOK, wantBody: requestJSON,
			wantCalls: []string{getReq, `Update (o que o Get devolveu) "caixa" [NAME ſcripts]`},
		},
		{
			name: "atualizar com exemplos cortados", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: `{"name":"outro"}`,
			warnings: twoWarnings,
			status:   http.StatusOK, wantBody: requestJSON, wantHeader: twoWarningsHeader,
			wantCalls: []string{getReq, updateName},
		},
		{
			name: "atualizar com um corpo maior que o teto comum", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: overDefaultLimit,
			status: http.StatusOK, wantBody: requestJSON,
			wantCalls: []string{getReq, "Update (o que o Get devolveu) " + longName + " [name]"},
		},
		{
			name: "remover", serve: (*Handler).Delete, method: http.MethodDelete, id: "r1",
			status: http.StatusNoContent, wantCalls: []string{"Delete r1"},
		},
		{
			name: "mover para uma pasta", serve: (*Handler).Move, method: http.MethodPost, id: "r1", body: `{"parentId":"p9","position":3}`,
			status: http.StatusOK, wantBody: requestJSON, wantCalls: []string{"Move r1 pasta=p9 posição=3"},
		},
		{
			name: "mover para a raiz", serve: (*Handler).Move, method: http.MethodPost, id: "r1", body: `{"parentId":null,"position":7}`,
			status: http.StatusOK, wantBody: requestJSON, wantCalls: []string{"Move r1 pasta=<raiz> posição=7"},
		},
		{
			// O corpo sem campo nenhum é o mover para a raiz, na posição zero.
			name: "mover com o corpo sem campo nenhum", serve: (*Handler).Move, method: http.MethodPost, id: "r1", body: `{}`,
			status: http.StatusOK, wantBody: requestJSON, wantCalls: []string{"Move r1 pasta=<raiz> posição=0"},
		},
		{
			name: "duplicar", serve: (*Handler).Duplicate, method: http.MethodPost, id: "r1",
			status: http.StatusCreated, wantBody: requestJSON, wantCalls: []string{"Duplicate r1"},
		},
		{
			// A rota de duplicar não lê corpo: o que vier, malformado que seja,
			// não muda nada.
			name: "duplicar com um corpo que não se lê", serve: (*Handler).Duplicate, method: http.MethodPost, id: "r1", body: malformed,
			status: http.StatusCreated, wantBody: requestJSON, wantCalls: []string{"Duplicate r1"},
		},

		// O JSON da requisição, por extenso: com tudo preenchido e com tudo
		// vazio. A resposta de cada rota é a requisição que o serviço
		// devolveu, sem retoque.
		{
			name: "buscar a requisição com tudo preenchido", serve: (*Handler).Get, method: http.MethodGet, id: "r2", retReq: fullRequest(),
			status: http.StatusOK, wantBody: fullRequestJSON, wantCalls: []string{"Get r2"},
		},
		{
			name: "buscar a requisição com tudo vazio", serve: (*Handler).Get, method: http.MethodGet, id: "r1", retReq: &collection.Request{},
			status: http.StatusOK, wantBody: emptyRequestJSON, wantCalls: []string{getReq},
		},
		{
			name: "criar responde a requisição que o serviço devolveu", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"listar"}`, retReq: fullRequest(),
			status: http.StatusCreated, wantBody: fullRequestJSON, wantCalls: []string{getCollection, createListar},
		},
		{
			name: "atualizar responde a requisição que o serviço devolveu", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: `{"name":"outro"}`, retReq: fullRequest(),
			status: http.StatusOK, wantBody: fullRequestJSON, wantCalls: []string{getReq, updateName},
		},
		{
			// O PUT responde a requisição que o Update devolveu, e não a que o
			// Get tinha devolvido antes do corpo.
			name: "atualizar responde o que o Update devolveu, e não o que o Get devolveu", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: `{"name":"outro"}`, readReq: fullRequest(),
			status: http.StatusOK, wantBody: requestJSON, wantCalls: []string{getReq, updateName},
		},
		{
			name: "mover responde a requisição que o serviço devolveu", serve: (*Handler).Move, method: http.MethodPost, id: "r2", body: `{"parentId":"p1","position":3}`, retReq: fullRequest(),
			status: http.StatusOK, wantBody: fullRequestJSON, wantCalls: []string{"Move r2 pasta=p1 posição=3"},
		},
		{
			name: "duplicar responde a requisição que o serviço devolveu", serve: (*Handler).Duplicate, method: http.MethodPost, id: "r2", retReq: fullRequest(),
			status: http.StatusCreated, wantBody: fullRequestJSON, wantCalls: []string{"Duplicate r2"},
		},

		// As falhas do serviço: o status é o do tipo, a mensagem é a da causa.
		{
			// O 404 da criação vem antes do corpo: o que não se lê nem chega a
			// ser conferido, e o Create não é chamado.
			name: "criar na coleção que não existe, com corpo malformado", serve: (*Handler).Create, method: http.MethodPost, id: "nada", body: malformed,
			errs:   map[string]error{"GetCollection": appErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`, wantCalls: []string{"GetCollection nada"},
		},
		{
			name: "criar com falha ao buscar a coleção", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"listar"}`,
			errs:   map[string]error{"GetCollection": appErr(apperr.Internal, "buscar coleção: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{getCollection},
		},
		{
			name: "criar sem nome", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":""}`,
			errs:   map[string]error{"Create": appErr(apperr.InvalidInput, "o nome da requisição é obrigatório")},
			status: http.StatusBadRequest, wantBody: `{"error":"o nome da requisição é obrigatório"}`,
			wantCalls: []string{getCollection, `Create (a que o GetCollection devolveu) "" pasta=<raiz> exemplos=0`},
		},
		{
			name: "criar numa pasta que não existe", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"listar","folderId":"sumiu"}`,
			errs:   map[string]error{"Create": appErr(apperr.NotFound, "criar requisição: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"criar requisição: não encontrado"}`,
			wantCalls: []string{getCollection, `Create (a que o GetCollection devolveu) "listar" pasta=sumiu exemplos=0`},
		},
		{
			// A criação que falha não avisa nada, mesmo que o serviço tenha
			// contado o que ia cortar.
			name: "criar numa pasta de outra coleção, com exemplos a cortar", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"listar","folderId":"alheia"}`,
			warnings: twoWarnings,
			errs:     map[string]error{"Create": appErr(apperr.Internal, "criar requisição: pasta-pai pertence a outra coleção")},
			status:   http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{getCollection, `Create (a que o GetCollection devolveu) "listar" pasta=alheia exemplos=0`},
		},
		{
			name: "buscar o que não existe", serve: (*Handler).Get, method: http.MethodGet, id: "nada",
			errs:   map[string]error{"Get": appErr(apperr.NotFound, "buscar requisição: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar requisição: não encontrado"}`, wantCalls: []string{"Get nada"},
		},
		{
			name: "buscar com falha do banco", serve: (*Handler).Get, method: http.MethodGet, id: "r1",
			errs:   map[string]error{"Get": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{getReq},
		},
		{
			// O 404 do PUT vem antes do corpo: o que não se lê nem chega a ser
			// conferido, e o Update não é chamado.
			name: "atualizar o que não existe, com corpo malformado", serve: (*Handler).Update, method: http.MethodPut, id: "nada", body: malformed,
			errs:   map[string]error{"Get": appErr(apperr.NotFound, "buscar requisição: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar requisição: não encontrado"}`, wantCalls: []string{"Get nada"},
		},
		{
			// A requisição apagada entre a busca e a gravação é o não
			// encontrado da gravação, e não leva aviso.
			name: "atualizar a requisição que sumiu depois da busca", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: `{"name":"outro"}`,
			warnings: twoWarnings,
			errs:     map[string]error{"Update": appErr(apperr.NotFound, "atualizar requisição: não encontrado")},
			status:   http.StatusNotFound, wantBody: `{"error":"atualizar requisição: não encontrado"}`, wantCalls: []string{getReq, updateName},
		},
		{
			name: "atualizar com falha na gravação", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: `{"name":"outro"}`,
			errs:   map[string]error{"Update": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{getReq, updateName},
		},
		{
			name: "remover o que não existe", serve: (*Handler).Delete, method: http.MethodDelete, id: "nada",
			errs:   map[string]error{"Delete": appErr(apperr.NotFound, "remover requisição: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"remover requisição: não encontrado"}`, wantCalls: []string{"Delete nada"},
		},
		{
			name: "remover com falha do banco", serve: (*Handler).Delete, method: http.MethodDelete, id: "r1",
			errs:   map[string]error{"Delete": appErr(apperr.Internal, "remover requisição: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Delete r1"},
		},
		{
			name: "mover o que não existe", serve: (*Handler).Move, method: http.MethodPost, id: "nada", body: `{"position":1}`,
			errs:   map[string]error{"Move": appErr(apperr.NotFound, "mover requisição: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"mover requisição: não encontrado"}`, wantCalls: []string{"Move nada pasta=<raiz> posição=1"},
		},
		{
			name: "mover para uma pasta de outra coleção", serve: (*Handler).Move, method: http.MethodPost, id: "r1", body: `{"parentId":"alheia"}`,
			errs:   map[string]error{"Move": appErr(apperr.Internal, "mover requisição: pasta-pai pertence a outra coleção")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"Move r1 pasta=alheia posição=0"},
		},
		{
			name: "duplicar o que não existe", serve: (*Handler).Duplicate, method: http.MethodPost, id: "nada",
			errs:   map[string]error{"Duplicate": appErr(apperr.NotFound, "buscar requisição: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar requisição: não encontrado"}`, wantCalls: []string{"Duplicate nada"},
		},
		{
			name: "duplicar com falha na gravação", serve: (*Handler).Duplicate, method: http.MethodPost, id: "r1",
			errs:   map[string]error{"Duplicate": appErr(apperr.Internal, "duplicar requisição: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Duplicate r1"},
		},

		// O corpo que não se lê é recusado aqui, e a operação não é chamada —
		// só a busca que vem antes do corpo, na criação e no PUT.
		{
			name: "criar com corpo malformado", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: malformed,
			status: http.StatusBadRequest, wantBody: errEOF, wantCalls: []string{getCollection},
		},
		{
			name: "criar com campo desconhecido", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: unknownField,
			status: http.StatusBadRequest, wantBody: errUnknownField, wantCalls: []string{getCollection},
		},
		{
			name: "criar sem corpo", serve: (*Handler).Create, method: http.MethodPost, id: "c1",
			status: http.StatusBadRequest, wantBody: errEmptyBody, wantCalls: []string{getCollection},
		},
		{
			// O corpo é lido como requisição: o tipo errado de um campo é dito
			// com o nome dele.
			name: "criar com os exemplos de tipo errado", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"listar","examples":"x"}`,
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"corpo inválido: json: cannot unmarshal string into Go struct field Request.examples of type []dto.Example"}`,
			wantCalls: []string{getCollection},
		},
		{
			// A recusa do corpo sai no idioma do pedido.
			name: "criar com corpo malformado, em inglês", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: malformed, locale: i18n.En,
			status: http.StatusBadRequest, wantBody: `{"error":"invalid body: unexpected EOF"}`, wantCalls: []string{getCollection},
		},
		{
			name: "atualizar com corpo malformado", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: malformed,
			status: http.StatusBadRequest, wantBody: errEOF, wantCalls: []string{getReq},
		},
		{
			name: "atualizar com campo desconhecido", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: unknownField,
			status: http.StatusBadRequest, wantBody: errUnknownField, wantCalls: []string{getReq},
		},
		{
			name: "atualizar sem corpo", serve: (*Handler).Update, method: http.MethodPut, id: "r1",
			status: http.StatusBadRequest, wantBody: errEmptyBody, wantCalls: []string{getReq},
		},
		{
			name: "atualizar com um corpo que não é objeto", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: `"listar"`,
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"corpo inválido: json: cannot unmarshal string into Go value of type dto.Request"}`,
			wantCalls: []string{getReq},
		},
		{
			name: "mover com corpo malformado", serve: (*Handler).Move, method: http.MethodPost, id: "r1", body: `{"parentId":`,
			status: http.StatusBadRequest, wantBody: errEOF,
		},
		{
			// Nesta rota o corpo vem antes de a requisição ser procurada: a que
			// não existe recebe a recusa do corpo, e o serviço nem é chamado.
			name: "mover o que não existe, com corpo malformado", serve: (*Handler).Move, method: http.MethodPost, id: "nada", body: `{"parentId":`,
			errs:   map[string]error{"Move": appErr(apperr.NotFound, "mover requisição: não encontrado")},
			status: http.StatusBadRequest, wantBody: errEOF,
		},
		{
			// O corpo de mover uma requisição é o de mover uma pasta: o destino
			// vem em parentId, e folderId não é campo dele.
			name: "mover com campo desconhecido", serve: (*Handler).Move, method: http.MethodPost, id: "r1", body: `{"folderId":"p9"}`,
			status: http.StatusBadRequest, wantBody: `{"error":"corpo inválido: json: unknown field \"folderId\""}`,
		},
		{
			// Mover fica no teto do JSON comum: o maior é só de criar e do PUT.
			name: "mover com um corpo maior que o teto comum", serve: (*Handler).Move, method: http.MethodPost, id: "r1",
			body:   `{"parentId":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}`,
			status: http.StatusRequestEntityTooLarge, wantBody: errTooLarge,
		},
		{
			name: "mover com um corpo maior que o teto comum, em espanhol", serve: (*Handler).Move, method: http.MethodPost, id: "r1", locale: i18n.Es,
			body:   `{"parentId":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}`,
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"el cuerpo supera el límite de 5 MiB"}`,
		},
		{
			name: "mover sem corpo", serve: (*Handler).Move, method: http.MethodPost, id: "r1",
			status: http.StatusBadRequest, wantBody: errEmptyBody,
		},
	})
}

func TestBodyLimitBoundaries(t *testing.T) {
	withName := func(n int) string { return `{"name":"` + strings.Repeat("a", n-len(`{"name":""}`)) + `"}` }
	withFolder := func(n int) string { return `{"parentId":"` + strings.Repeat("a", n-len(`{"parentId":""}`)) + `"}` }
	const defaultLimit = handler.MaxRequestBody
	if got := len(withName(defaultLimit)); got != defaultLimit {
		t.Fatalf("o corpo do teste tem %d bytes, quer %d", got, defaultLimit)
	}
	if got := len(withFolder(defaultLimit + 1)); got != defaultLimit+1 {
		t.Fatalf("o corpo do teste tem %d bytes, quer %d", got, defaultLimit+1)
	}
	name := fmt.Sprintf(`"aaa"…(%d bytes)`, MaxBodyBytes-len(`{"name":""}`))
	target := fmt.Sprintf(`"aaa"…(%d bytes)`, defaultLimit-len(`{"parentId":""}`))
	atLimit, overLimit := withName(MaxBodyBytes), withName(MaxBodyBytes+1)
	runCases(t, []testCase{
		{
			name: "criar com o corpo no teto", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: atLimit,
			status: http.StatusCreated, wantBody: requestJSON,
			wantCalls: []string{"GetCollection c1", "Create (a que o GetCollection devolveu) " + name + " pasta=<raiz> exemplos=0"},
		},
		{
			name: "criar com um byte além do teto", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: overLimit,
			status: http.StatusRequestEntityTooLarge, wantBody: errReqTooLarge, wantCalls: []string{"GetCollection c1"},
		},
		{
			name: "atualizar com o corpo no teto", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: atLimit,
			status: http.StatusOK, wantBody: requestJSON,
			wantCalls: []string{"Get r1", "Update (o que o Get devolveu) " + name + " [name]"},
		},
		{
			name: "atualizar com um byte além do teto", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: overLimit,
			status: http.StatusRequestEntityTooLarge, wantBody: errReqTooLarge, wantCalls: []string{"Get r1"},
		},
		{
			name: "mover com o corpo no teto", serve: (*Handler).Move, method: http.MethodPost, id: "r1", body: withFolder(defaultLimit),
			status: http.StatusOK, wantBody: requestJSON, wantCalls: []string{"Move r1 pasta=" + target + " posição=0"},
		},
		{
			name: "mover com um byte além do teto", serve: (*Handler).Move, method: http.MethodPost, id: "r1", body: withFolder(defaultLimit + 1),
			status: http.StatusRequestEntityTooLarge, wantBody: errTooLarge,
		},
	})
}

// Create e Move decodificam em streaming (handler.DecodeLimit/handler.Decode)
// e ignoram sobras após o objeto; Update lê tudo antes (handler.DecodePUT).
func TestTrailingBytesOnlyCountOnPUT(t *testing.T) {
	padded := func(body string, limit int) string { return body + strings.Repeat(" ", limit) }
	broken := func(limit int) string { return `{"name":]` + strings.Repeat("a", limit) }
	const syntaxErr = `{"error":"corpo inválido: invalid character ']' looking for beginning of value"}`
	reqPadded, reqBroken := padded(`{"name":"listar"}`, MaxBodyBytes), broken(MaxBodyBytes)
	runCases(t, []testCase{
		{
			name: "criar com o corpo que vale e espaços além do teto", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: reqPadded,
			status: http.StatusCreated, wantBody: requestJSON,
			wantCalls: []string{"GetCollection c1", `Create (a que o GetCollection devolveu) "listar" pasta=<raiz> exemplos=0`},
		},
		{
			name: "criar com erro de sintaxe no começo de um corpo além do teto", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: reqBroken,
			status: http.StatusBadRequest, wantBody: syntaxErr, wantCalls: []string{"GetCollection c1"},
		},
		{
			name: "atualizar com o corpo que vale e espaços além do teto", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: reqPadded,
			status: http.StatusRequestEntityTooLarge, wantBody: errReqTooLarge, wantCalls: []string{"Get r1"},
		},
		{
			name: "atualizar com erro de sintaxe no começo de um corpo além do teto", serve: (*Handler).Update, method: http.MethodPut, id: "r1", body: reqBroken,
			status: http.StatusRequestEntityTooLarge, wantBody: errReqTooLarge, wantCalls: []string{"Get r1"},
		},
		{
			name: "mover com o corpo que vale e espaços além do teto", serve: (*Handler).Move, method: http.MethodPost, id: "r1", body: padded(`{"position":3}`, handler.MaxRequestBody),
			status: http.StatusOK, wantBody: requestJSON, wantCalls: []string{"Move r1 pasta=<raiz> posição=3"},
		},
		{
			name: "mover com erro de sintaxe no começo de um corpo além do teto", serve: (*Handler).Move, method: http.MethodPost, id: "r1", body: broken(handler.MaxRequestBody),
			status: http.StatusBadRequest, wantBody: syntaxErr,
		},
	})
}
