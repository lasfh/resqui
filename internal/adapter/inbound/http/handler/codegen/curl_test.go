package codegen

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestCurlRoutes(t *testing.T) {
	const (
		fetched  = "ExportCurl (fetched) "
		noBody   = `draft=none collection="" env="" options= history=absent stream=false skipScripts=false`
		fullBody = `{"request":{"name":"Rascunho"},"collectionId":"c1","environmentId":"e1","options":{"timeoutSeconds":5},"saveHistory":false,"stream":true,"skipScripts":true}`
		fullCall = `draft="Rascunho" collection="c1" env="e1" options={"timeoutSeconds":5} history=false stream=true skipScripts=true`
	)
	runCases(t, []testCase{
		{
			name: "exportar a salva, sem corpo", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1",
			status: http.StatusOK, wantBody: curlJSON, wantCalls: []string{"GetRequest r1", fetched + noBody},
		},
		{
			name: "exportar a salva, sem nota", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1", noWarnings: true,
			status: http.StatusOK, wantBody: curlNoNoteJSON, wantCalls: []string{"GetRequest r1", fetched + noBody},
		},
		{
			name: "exportar a salva, com o corpo vazio", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1", body: `{}`,
			status: http.StatusOK, wantBody: curlJSON, wantCalls: []string{"GetRequest r1", fetched + noBody},
		},
		{
			name: "exportar com rascunho e opções", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1", body: fullBody,
			status: http.StatusOK, wantBody: curlJSON, wantCalls: []string{"GetRequest r1", fetched + fullCall},
		},
		{
			name: "exportar com lixo depois do JSON", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1", body: `{"environmentId":"e1"} lixo`,
			status:    http.StatusOK,
			wantBody:  curlJSON,
			wantCalls: []string{"GetRequest r1", fetched + `draft=none collection="" env="e1" options= history=absent stream=false skipScripts=false`},
		},
		// Corpo sem Content-Length é tratado como ausente.
		{
			name: "exportar com o corpo em pedaços", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1", body: fullBody, noLength: true,
			status: http.StatusOK, wantBody: curlJSON, wantCalls: []string{"GetRequest r1", fetched + noBody},
		},
		{
			name: "exportar com o corpo malformado em pedaços", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1", body: malformedJSON, noLength: true,
			status: http.StatusOK, wantBody: curlJSON, wantCalls: []string{"GetRequest r1", fetched + noBody},
		},
		{
			name: "exportar com o corpo do tamanho do teto", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1", body: atLimitBody,
			status:   http.StatusOK,
			wantBody: curlJSON,
			wantCalls: []string{"GetRequest r1", fetched + fmt.Sprintf(`draft=none collection="" env=(%d bytes) options= history=absent stream=false skipScripts=false`,
				handler.MaxRequestBody-len(`{"environmentId":""}`))},
		},

		// 404 da busca tem precedência sobre erro de leitura do corpo.
		{
			name: "exportar a que não existe, com corpo malformado", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "nada", body: malformedJSON,
			errs:   map[string]error{"GetRequest": failErr(apperr.NotFound, "buscar requisição: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar requisição: não encontrado"}`, wantCalls: []string{"GetRequest nada"},
		},
		{
			name: "exportar a que não existe, com corpo grande demais", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "nada", body: oversizedBody,
			errs:   map[string]error{"GetRequest": failErr(apperr.NotFound, "buscar requisição: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar requisição: não encontrado"}`, wantCalls: []string{"GetRequest nada"},
		},
		{
			name: "exportar a que não existe, em espanhol", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "nada", locale: i18n.Es,
			errs:   map[string]error{"GetRequest": apperr.FromRepository(shared.ErrNotFound, i18n.New("buscar requisição"))},
			status: http.StatusNotFound, wantBody: `{"error":"obtener la solicitud: no encontrado"}`, wantCalls: []string{"GetRequest nada"},
		},
		{
			name: "exportar com falha do banco na busca", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1",
			errs:   map[string]error{"GetRequest": failErr(apperr.Internal, "buscar requisição: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"GetRequest r1"},
		},
		{
			name: "exportar com um erro que ninguém classificou na busca", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1",
			errs:   map[string]error{"GetRequest": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"GetRequest r1"},
		},
		{
			name: "exportar com o ambiente de outra coleção", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1", body: fullBody,
			errs:      map[string]error{"ExportCurl": failErr(apperr.InvalidInput, "o ambiente informado é de outra coleção")},
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"o ambiente informado é de outra coleção"}`,
			wantCalls: []string{"GetRequest r1", fetched + fullCall},
		},
		{
			name: "exportar com um arquivo do corpo que sumiu", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1",
			errs:      map[string]error{"ExportCurl": failErr(apperr.NotFound, "carregar os arquivos do corpo: não encontrado")},
			status:    http.StatusNotFound,
			wantBody:  `{"error":"carregar os arquivos do corpo: não encontrado"}`,
			wantCalls: []string{"GetRequest r1", fetched + noBody},
		},
		{
			name: "exportar o que o cURL não escreve", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1",
			errs:      map[string]error{"ExportCurl": failErr(apperr.Unprocessable, "gerar código: o alvo não consegue escrever esta requisição")},
			status:    http.StatusUnprocessableEntity,
			wantBody:  `{"error":"gerar código: o alvo não consegue escrever esta requisição"}`,
			wantCalls: []string{"GetRequest r1", fetched + noBody},
		},
		{
			name: "exportar com um erro que ninguém classificou", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1",
			errs:      map[string]error{"ExportCurl": errors.New("erro que ninguém classificou")},
			status:    http.StatusInternalServerError,
			wantBody:  `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"GetRequest r1", fetched + noBody},
		},

		{
			name: "exportar com corpo malformado", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1", body: `{"request":`,
			status: http.StatusBadRequest, wantBody: eofErrJSON, wantCalls: []string{"GetRequest r1"},
		},
		{
			name: "exportar com campo desconhecido", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1", body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON, wantCalls: []string{"GetRequest r1"},
		},
		{
			name: "exportar com um campo de tipo errado", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1", body: `{"stream":"sim"}`,
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"corpo inválido: json: cannot unmarshal string into Go struct field RunPayload.stream of type bool"}`,
			wantCalls: []string{"GetRequest r1"},
		},
		{
			name: "exportar com uma lista no lugar do corpo", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1", body: `[1]`,
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"corpo inválido: json: cannot unmarshal array into Go value of type dto.RunPayload"}`,
			wantCalls: []string{"GetRequest r1"},
		},
		{
			name: "exportar com corpo grande demais", handle: (*Handler).ExportCurl, method: http.MethodPost, id: "r1", body: oversizedBody,
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{"GetRequest r1"},
		},
	})
}
