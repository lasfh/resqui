package codegen

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

func TestRoutes(t *testing.T) {
	const (
		fullBody     = `{"target":"python-requests","requestId":"r1","draft":{"name":"Rascunho"},"environmentId":"e1","options":{"shell":"powershell"}}`
		fullCall     = `Generate target="python-requests" request="r1" draft="Rascunho" env="e1" shell="powershell"`
		onlyTarget   = `{"target":"curl"}`
		targetCall   = `Generate target="curl" request="" draft=none env="" shell=""`
		emptyReqCall = `Generate target="" request="" draft=none env="" shell=""`
	)
	runCases(t, []testCase{
		{
			name: "listar os alvos", handle: (*Handler).Targets, method: http.MethodGet,
			status: http.StatusOK, wantBody: targetsJSON, wantCalls: []string{"Targets"},
		},
		{
			name: "gerar o código, com tudo", handle: (*Handler).Generate, method: http.MethodPost, body: fullBody,
			status: http.StatusOK, wantBody: codeJSON, wantCalls: []string{fullCall},
		},
		{
			name: "gerar o código, sem aviso", handle: (*Handler).Generate, method: http.MethodPost, body: fullBody, noWarnings: true,
			status: http.StatusOK, wantBody: codeNoWarningJSON, wantCalls: []string{fullCall},
		},
		{
			name: "gerar o código, só com o alvo", handle: (*Handler).Generate, method: http.MethodPost, body: onlyTarget,
			status: http.StatusOK, wantBody: codeJSON, wantCalls: []string{targetCall},
		},
		{
			name: "gerar o código, com o corpo vazio", handle: (*Handler).Generate, method: http.MethodPost, body: `{}`,
			status: http.StatusOK, wantBody: codeJSON, wantCalls: []string{emptyReqCall},
		},
		{
			name: "gerar o código, com lixo depois do JSON", handle: (*Handler).Generate, method: http.MethodPost, body: onlyTarget + ` lixo`,
			status: http.StatusOK, wantBody: codeJSON, wantCalls: []string{targetCall},
		},
		{
			name: "gerar o código, com o corpo em pedaços", handle: (*Handler).Generate, method: http.MethodPost, body: fullBody, noLength: true,
			status: http.StatusOK, wantBody: codeJSON, wantCalls: []string{fullCall},
		},
		{
			name: "gerar o código, com o corpo do tamanho do teto", handle: (*Handler).Generate, method: http.MethodPost, body: atLimitBody,
			status: http.StatusOK, wantBody: codeJSON,
			wantCalls: []string{fmt.Sprintf(`Generate target="" request="" draft=none env=(%d bytes) shell=""`, handler.MaxRequestBody-len(`{"environmentId":""}`))},
		},

		{
			name: "listar os alvos com um erro que ninguém classificou", handle: (*Handler).Targets, method: http.MethodGet,
			errs:   map[string]error{"Targets": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Targets"},
		},
		{
			name: "gerar o código para um alvo desconhecido", handle: (*Handler).Generate, method: http.MethodPost, body: `{"target":"cobol"}`,
			errs:   map[string]error{"Generate": failErr(apperr.InvalidInput, `alvo de geração de código desconhecido: "cobol"`)},
			status: http.StatusBadRequest, wantBody: `{"error":"alvo de geração de código desconhecido: \"cobol\""}`,
			wantCalls: []string{`Generate target="cobol" request="" draft=none env="" shell=""`},
		},
		{
			name: "gerar o código de uma requisição que não existe", handle: (*Handler).Generate, method: http.MethodPost, body: fullBody,
			errs:   map[string]error{"Generate": failErr(apperr.NotFound, "buscar requisição: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar requisição: não encontrado"}`, wantCalls: []string{fullCall},
		},
		{
			name: "gerar o código que o alvo não escreve", handle: (*Handler).Generate, method: http.MethodPost, body: fullBody,
			errs:      map[string]error{"Generate": failErr(apperr.Unprocessable, "gerar código: o alvo não consegue escrever esta requisição: o OkHttp não envia corpo em GET")},
			status:    http.StatusUnprocessableEntity,
			wantBody:  `{"error":"gerar código: o alvo não consegue escrever esta requisição: o OkHttp não envia corpo em GET"}`,
			wantCalls: []string{fullCall},
		},
		{
			name: "gerar o código com falha do banco", handle: (*Handler).Generate, method: http.MethodPost, body: fullBody,
			errs:   map[string]error{"Generate": failErr(apperr.Internal, "buscar requisição: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{fullCall},
		},
		{
			name: "gerar o código com um erro que ninguém classificou", handle: (*Handler).Generate, method: http.MethodPost, body: fullBody,
			errs:   map[string]error{"Generate": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{fullCall},
		},
		{
			name: "gerar o código sem requisição, em inglês", handle: (*Handler).Generate, method: http.MethodPost, body: onlyTarget, locale: i18n.En,
			errs:   map[string]error{"Generate": apperr.Fail(apperr.InvalidInput, i18n.New("informe a requisição: requestId ou draft"))},
			status: http.StatusBadRequest, wantBody: `{"error":"provide the request: requestId or draft"}`, wantCalls: []string{targetCall},
		},

		{
			name: "gerar o código sem corpo", handle: (*Handler).Generate, method: http.MethodPost,
			status: http.StatusBadRequest, wantBody: `{"error":"corpo inválido: EOF"}`,
		},
		{
			name: "gerar o código com corpo malformado", handle: (*Handler).Generate, method: http.MethodPost, body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON,
		},
		{
			name: "gerar o código com campo desconhecido", handle: (*Handler).Generate, method: http.MethodPost, body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON,
		},
		{
			name: "gerar o código com campo desconhecido no rascunho", handle: (*Handler).Generate, method: http.MethodPost, body: `{"target":"curl","draft":{"nome":"x"}}`,
			status: http.StatusBadRequest, wantBody: `{"error":"corpo inválido: json: unknown field \"nome\""}`,
		},
		{
			name: "gerar o código com campo desconhecido nas opções", handle: (*Handler).Generate, method: http.MethodPost, body: `{"target":"curl","options":{"concha":"bash"}}`,
			status: http.StatusBadRequest, wantBody: `{"error":"corpo inválido: json: unknown field \"concha\""}`,
		},
		{
			name: "gerar o código com um campo de tipo errado", handle: (*Handler).Generate, method: http.MethodPost, body: `{"target":7}`,
			status:   http.StatusBadRequest,
			wantBody: `{"error":"corpo inválido: json: cannot unmarshal number into Go struct field CodegenPayload.target of type string"}`,
		},
		{
			name: "gerar o código com as opções de tipo errado", handle: (*Handler).Generate, method: http.MethodPost, body: `{"target":"curl","options":7}`,
			status:   http.StatusBadRequest,
			wantBody: `{"error":"corpo inválido: json: cannot unmarshal number into Go struct field CodegenPayload.options of type struct { Shell string \"json:\\\"shell\\\"\" }"}`,
		},
		{
			name: "gerar o código com uma lista no lugar do corpo", handle: (*Handler).Generate, method: http.MethodPost, body: `[1]`,
			status:   http.StatusBadRequest,
			wantBody: `{"error":"corpo inválido: json: cannot unmarshal array into Go value of type dto.CodegenPayload"}`,
		},
		{
			name: "gerar o código com corpo grande demais", handle: (*Handler).Generate, method: http.MethodPost, body: oversizedBody,
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON,
		},
		{
			name: "gerar o código com corpo grande demais, em espanhol", handle: (*Handler).Generate, method: http.MethodPost, body: oversizedBody, locale: i18n.Es,
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"el cuerpo supera el límite de 5 MiB"}`,
		},
	})
}
