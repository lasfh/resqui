package folder

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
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
		getColCall = "GetCollection c1"
		getCall    = "Get p1"
	)
	runCases(t, []testCase{
		{
			name: "criar", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"v1","parentId":"p0"}`,
			status: http.StatusCreated, wantBody: folderJSON,
			wantCalls: []string{getColCall, `Create (fetched) "v1" parent=p0`},
		},
		{
			name: "criar na raiz, com o corpo mínimo", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{}`,
			status: http.StatusCreated, wantBody: folderJSON,
			wantCalls: []string{getColCall, `Create (fetched) "" parent=<root>`},
		},
		{
			name: "buscar", handle: (*Handler).Get, method: http.MethodGet, id: "p1",
			status: http.StatusOK, wantBody: folderJSON, wantCalls: []string{getCall},
		},
		{
			name: "atualizar", handle: (*Handler).Update, method: http.MethodPut, id: "p1", body: `{"name":"outro","headers":null}`,
			status: http.StatusOK, wantBody: folderJSON,
			wantCalls: []string{getCall, `Update (fetched) "outro" [headers name]`},
		},
		{
			name: "atualizar com o corpo sem campo nenhum", handle: (*Handler).Update, method: http.MethodPut, id: "p1", body: `{}`,
			status: http.StatusOK, wantBody: folderJSON,
			wantCalls: []string{getCall, `Update (fetched) "" []`},
		},
		{
			name: "atualizar com a chave em outra caixa", handle: (*Handler).Update, method: http.MethodPut, id: "p1", body: `{"NAME":"caixa"}`,
			status: http.StatusOK, wantBody: folderJSON,
			wantCalls: []string{getCall, `Update (fetched) "caixa" [NAME]`},
		},
		{
			name: "remover", handle: (*Handler).Delete, method: http.MethodDelete, id: "p1",
			status: http.StatusNoContent, wantCalls: []string{"Delete p1"},
		},
		{
			name: "mover para dentro de outra pasta", handle: (*Handler).Move, method: http.MethodPost, id: "p1", body: `{"parentId":"p9","position":3}`,
			status: http.StatusOK, wantBody: folderJSON, wantCalls: []string{"Move p1 parent=p9 position=3"},
		},
		{
			name: "mover para a raiz", handle: (*Handler).Move, method: http.MethodPost, id: "p1", body: `{"parentId":null,"position":7}`,
			status: http.StatusOK, wantBody: folderJSON, wantCalls: []string{"Move p1 parent=<root> position=7"},
		},
		{
			name: "mover com o corpo sem campo nenhum", handle: (*Handler).Move, method: http.MethodPost, id: "p1", body: `{}`,
			status: http.StatusOK, wantBody: folderJSON, wantCalls: []string{"Move p1 parent=<root> position=0"},
		},

		{
			name: "buscar a pasta com tudo preenchido", handle: (*Handler).Get, method: http.MethodGet, id: "p2", returns: fullFolder(),
			status: http.StatusOK, wantBody: fullFolderJSON, wantCalls: []string{"Get p2"},
		},
		{
			name: "buscar a pasta com tudo vazio", handle: (*Handler).Get, method: http.MethodGet, id: "p1", returns: &collection.Folder{},
			status: http.StatusOK, wantBody: emptyFolderJSON, wantCalls: []string{getCall},
		},
		{
			name: "criar responde a pasta que o serviço devolveu", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"users"}`, returns: fullFolder(),
			status: http.StatusCreated, wantBody: fullFolderJSON,
			wantCalls: []string{getColCall, `Create (fetched) "users" parent=<root>`},
		},
		{
			name: "atualizar responde a pasta que o serviço devolveu", handle: (*Handler).Update, method: http.MethodPut, id: "p2", body: `{"name":"users"}`, returns: fullFolder(),
			status: http.StatusOK, wantBody: fullFolderJSON,
			wantCalls: []string{"Get p2", `Update (fetched) "users" [name]`},
		},
		{
			name: "atualizar responde o que o Update devolveu, e não o que o Get devolveu", handle: (*Handler).Update, method: http.MethodPut, id: "p1", body: `{"name":"outro"}`, readFolder: fullFolder(),
			status: http.StatusOK, wantBody: folderJSON,
			wantCalls: []string{getCall, `Update (fetched) "outro" [name]`},
		},
		{
			name: "mover responde a pasta que o serviço devolveu", handle: (*Handler).Move, method: http.MethodPost, id: "p2", body: `{"parentId":"p1","position":3}`, returns: fullFolder(),
			status: http.StatusOK, wantBody: fullFolderJSON, wantCalls: []string{"Move p2 parent=p1 position=3"},
		},

		{
			name: "criar na coleção que não existe, com corpo malformado", handle: (*Handler).Create, method: http.MethodPost, id: "nada", body: malformedJSON,
			errs:   map[string]error{"GetCollection": failErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`, wantCalls: []string{"GetCollection nada"},
		},
		{
			name: "criar com falha ao buscar a coleção", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"v1"}`,
			errs:   map[string]error{"GetCollection": failErr(apperr.Internal, "buscar coleção: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{getColCall},
		},
		{
			name: "criar sem nome", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":""}`,
			errs:      map[string]error{"Create": failErr(apperr.InvalidInput, "o nome da pasta é obrigatório")},
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"o nome da pasta é obrigatório"}`,
			wantCalls: []string{getColCall, `Create (fetched) "" parent=<root>`},
		},
		{
			name: "criar sob uma pasta que não existe", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"v1","parentId":"sumiu"}`,
			errs:      map[string]error{"Create": failErr(apperr.NotFound, "criar pasta: não encontrado")},
			status:    http.StatusNotFound,
			wantBody:  `{"error":"criar pasta: não encontrado"}`,
			wantCalls: []string{getColCall, `Create (fetched) "v1" parent=sumiu`},
		},
		{
			name: "criar sob uma pasta de outra coleção", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"v1","parentId":"alheia"}`,
			errs:      map[string]error{"Create": failErr(apperr.Internal, "criar pasta: pasta-pai pertence a outra coleção")},
			status:    http.StatusInternalServerError,
			wantBody:  `{"error":"erro interno do servidor"}`,
			wantCalls: []string{getColCall, `Create (fetched) "v1" parent=alheia`},
		},
		{
			name: "buscar o que não existe", handle: (*Handler).Get, method: http.MethodGet, id: "nada",
			errs:   map[string]error{"Get": failErr(apperr.NotFound, "buscar pasta: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar pasta: não encontrado"}`, wantCalls: []string{"Get nada"},
		},
		{
			name: "buscar com falha do banco", handle: (*Handler).Get, method: http.MethodGet, id: "p1",
			errs:   map[string]error{"Get": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{getCall},
		},
		{
			name: "atualizar o que não existe, com corpo malformado", handle: (*Handler).Update, method: http.MethodPut, id: "nada", body: malformedJSON,
			errs:   map[string]error{"Get": failErr(apperr.NotFound, "buscar pasta: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar pasta: não encontrado"}`, wantCalls: []string{"Get nada"},
		},
		{
			name: "atualizar a pasta que sumiu depois da busca", handle: (*Handler).Update, method: http.MethodPut, id: "p1", body: `{"name":"outro"}`,
			errs:      map[string]error{"Update": failErr(apperr.NotFound, "atualizar pasta: não encontrado")},
			status:    http.StatusNotFound,
			wantBody:  `{"error":"atualizar pasta: não encontrado"}`,
			wantCalls: []string{getCall, `Update (fetched) "outro" [name]`},
		},
		{
			name: "atualizar com falha na gravação", handle: (*Handler).Update, method: http.MethodPut, id: "p1", body: `{"name":"outro"}`,
			errs:      map[string]error{"Update": errors.New("erro que ninguém classificou")},
			status:    http.StatusInternalServerError,
			wantBody:  `{"error":"erro interno do servidor"}`,
			wantCalls: []string{getCall, `Update (fetched) "outro" [name]`},
		},
		{
			name: "remover o que não existe", handle: (*Handler).Delete, method: http.MethodDelete, id: "nada",
			errs:   map[string]error{"Delete": failErr(apperr.NotFound, "remover pasta: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"remover pasta: não encontrado"}`, wantCalls: []string{"Delete nada"},
		},
		{
			name: "remover com falha do banco", handle: (*Handler).Delete, method: http.MethodDelete, id: "p1",
			errs:   map[string]error{"Delete": failErr(apperr.Internal, "remover pasta: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Delete p1"},
		},
		{
			name: "mover para dentro de si mesma", handle: (*Handler).Move, method: http.MethodPost, id: "p1", body: `{"parentId":"p1"}`,
			errs:   map[string]error{"Move": failErr(apperr.InvalidInput, "movimento criaria um ciclo na árvore")},
			status: http.StatusBadRequest, wantBody: `{"error":"movimento criaria um ciclo na árvore"}`, wantCalls: []string{"Move p1 parent=p1 position=0"},
		},
		{
			name: "mover o que não existe", handle: (*Handler).Move, method: http.MethodPost, id: "nada", body: `{"position":1}`,
			errs:   map[string]error{"Move": failErr(apperr.NotFound, "mover pasta: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"mover pasta: não encontrado"}`, wantCalls: []string{"Move nada parent=<root> position=1"},
		},
		{
			name: "mover para uma pasta de outra coleção", handle: (*Handler).Move, method: http.MethodPost, id: "p1", body: `{"parentId":"alheia"}`,
			errs:      map[string]error{"Move": failErr(apperr.Internal, "mover pasta: pasta-pai pertence a outra coleção")},
			status:    http.StatusInternalServerError,
			wantBody:  `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"Move p1 parent=alheia position=0"},
		},

		{
			name: "criar com corpo malformado", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON, wantCalls: []string{getColCall},
		},
		{
			name: "criar com campo desconhecido", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON, wantCalls: []string{getColCall},
		},
		{
			name: "criar com corpo grande demais", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: oversizedBody,
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{getColCall},
		},
		{
			name: "criar sem corpo", handle: (*Handler).Create, method: http.MethodPost, id: "c1",
			status: http.StatusBadRequest, wantBody: emptyErrJSON, wantCalls: []string{getColCall},
		},
		{
			name: "criar com o nome de tipo errado", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":7}`,
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"corpo inválido: json: cannot unmarshal number into Go struct field Folder.name of type string"}`,
			wantCalls: []string{getColCall},
		},
		{
			name: "criar com corpo malformado, em inglês", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: malformedJSON, locale: i18n.En,
			status: http.StatusBadRequest, wantBody: `{"error":"invalid body: unexpected EOF"}`, wantCalls: []string{getColCall},
		},
		{
			name: "atualizar com corpo malformado", handle: (*Handler).Update, method: http.MethodPut, id: "p1", body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON, wantCalls: []string{getCall},
		},
		{
			name: "atualizar com campo desconhecido", handle: (*Handler).Update, method: http.MethodPut, id: "p1", body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON, wantCalls: []string{getCall},
		},
		{
			name: "atualizar com corpo grande demais", handle: (*Handler).Update, method: http.MethodPut, id: "p1", body: oversizedBody,
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{getCall},
		},
		{
			name: "atualizar sem corpo", handle: (*Handler).Update, method: http.MethodPut, id: "p1",
			status: http.StatusBadRequest, wantBody: emptyErrJSON, wantCalls: []string{getCall},
		},
		{
			name: "atualizar com um corpo que não é objeto", handle: (*Handler).Update, method: http.MethodPut, id: "p1", body: `[1]`,
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"corpo inválido: json: cannot unmarshal array into Go value of type dto.Folder"}`,
			wantCalls: []string{getCall},
		},
		{
			name: "atualizar com corpo grande demais, em espanhol", handle: (*Handler).Update, method: http.MethodPut, id: "p1", body: oversizedBody, locale: i18n.Es,
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"el cuerpo supera el límite de 5 MiB"}`, wantCalls: []string{getCall},
		},
		{
			name: "mover com corpo malformado", handle: (*Handler).Move, method: http.MethodPost, id: "p1", body: `{"parentId":`,
			status: http.StatusBadRequest, wantBody: eofErrJSON,
		},
		{
			name: "mover o que não existe, com corpo malformado", handle: (*Handler).Move, method: http.MethodPost, id: "nada", body: `{"parentId":`,
			errs:   map[string]error{"Move": failErr(apperr.NotFound, "mover pasta: não encontrado")},
			status: http.StatusBadRequest, wantBody: eofErrJSON,
		},
		{
			name: "mover com campo desconhecido", handle: (*Handler).Move, method: http.MethodPost, id: "p1", body: `{"folderId":"p9"}`,
			status: http.StatusBadRequest, wantBody: `{"error":"corpo inválido: json: unknown field \"folderId\""}`,
		},
		{
			name: "mover com corpo grande demais", handle: (*Handler).Move, method: http.MethodPost, id: "p1", body: `{"parentId":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}`,
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON,
		},
		{
			name: "mover sem corpo", handle: (*Handler).Move, method: http.MethodPost, id: "p1",
			status: http.StatusBadRequest, wantBody: emptyErrJSON,
		},
	})
}

func TestBodySizeLimitBoundaries(t *testing.T) {
	withName := func(n int) string { return `{"name":"` + strings.Repeat("a", n-len(`{"name":""}`)) + `"}` }
	withParent := func(n int) string { return `{"parentId":"` + strings.Repeat("a", n-len(`{"parentId":""}`)) + `"}` }
	const limit = handler.MaxRequestBody
	if got := len(withName(limit)); got != limit {
		t.Fatalf("o corpo do teste tem %d bytes, quer %d", got, limit)
	}
	if got := len(withParent(limit + 1)); got != limit+1 {
		t.Fatalf("o corpo do teste tem %d bytes, quer %d", got, limit+1)
	}
	name := fmt.Sprintf(`"aaa"…(%d bytes)`, limit-len(`{"name":""}`))
	parent := fmt.Sprintf(`"aaa"…(%d bytes)`, limit-len(`{"parentId":""}`))
	runCases(t, []testCase{
		{
			name: "criar com o corpo no teto", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: withName(limit),
			status: http.StatusCreated, wantBody: folderJSON,
			wantCalls: []string{"GetCollection c1", "Create (fetched) " + name + " parent=<root>"},
		},
		{
			name: "criar com um byte além do teto", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: withName(limit + 1),
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{"GetCollection c1"},
		},
		{
			name: "atualizar com o corpo no teto", handle: (*Handler).Update, method: http.MethodPut, id: "p1", body: withName(limit),
			status: http.StatusOK, wantBody: folderJSON,
			wantCalls: []string{"Get p1", "Update (fetched) " + name + " [name]"},
		},
		{
			name: "atualizar com um byte além do teto", handle: (*Handler).Update, method: http.MethodPut, id: "p1", body: withName(limit + 1),
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{"Get p1"},
		},
		{
			name: "mover com o corpo no teto", handle: (*Handler).Move, method: http.MethodPost, id: "p1", body: withParent(limit),
			status: http.StatusOK, wantBody: folderJSON, wantCalls: []string{"Move p1 parent=" + parent + " position=0"},
		},
		{
			name: "mover com um byte além do teto", handle: (*Handler).Move, method: http.MethodPost, id: "p1", body: withParent(limit + 1),
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON,
		},
	})
}

// Create/Move usam handler.Decode (stream); Update usa handler.DecodePUT (leitura integral).
func TestTrailingDataOnlyCountsOnPUT(t *testing.T) {
	padded := func(body string) string { return body + strings.Repeat(" ", handler.MaxRequestBody) }
	broken := `{"name":]` + strings.Repeat("a", handler.MaxRequestBody)
	const syntaxErr = `{"error":"corpo inválido: invalid character ']' looking for beginning of value"}`
	runCases(t, []testCase{
		{
			name: "criar com o corpo que vale e espaços além do teto", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: padded(`{"name":"v1"}`),
			status: http.StatusCreated, wantBody: folderJSON,
			wantCalls: []string{"GetCollection c1", `Create (fetched) "v1" parent=<root>`},
		},
		{
			name: "criar com erro de sintaxe no começo de um corpo além do teto", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: broken,
			status: http.StatusBadRequest, wantBody: syntaxErr, wantCalls: []string{"GetCollection c1"},
		},
		{
			name: "atualizar com o corpo que vale e espaços além do teto", handle: (*Handler).Update, method: http.MethodPut, id: "p1", body: padded(`{"name":"outro"}`),
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{"Get p1"},
		},
		{
			name: "atualizar com erro de sintaxe no começo de um corpo além do teto", handle: (*Handler).Update, method: http.MethodPut, id: "p1", body: broken,
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{"Get p1"},
		},
		{
			name: "mover com o corpo que vale e espaços além do teto", handle: (*Handler).Move, method: http.MethodPost, id: "p1", body: padded(`{"position":3}`),
			status: http.StatusOK, wantBody: folderJSON, wantCalls: []string{"Move p1 parent=<root> position=3"},
		},
		{
			name: "mover com erro de sintaxe no começo de um corpo além do teto", handle: (*Handler).Move, method: http.MethodPost, id: "p1", body: broken,
			status: http.StatusBadRequest, wantBody: syntaxErr,
		},
	})
}
