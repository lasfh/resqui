package suite

import (
	"errors"
	"net/http"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
)

func TestOnlyServerErrorIsLogged(t *testing.T) {
	untypedErr := errors.New("erro que ninguém classificou")
	runCases(t, []testCase{
		{
			name: "erro sem tipo", id: "c1", err: untypedErr,
			status: http.StatusInternalServerError, contentType: jsonType, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"Run c1 " + emptyBodySummary}, wantLogs: 1,
		},
		{
			name: "falha interna com tipo", id: "c1", err: appErr(apperr.Internal, "buscar coleção: disco cheio"),
			status: http.StatusInternalServerError, contentType: jsonType, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"Run c1 " + emptyBodySummary}, wantLogs: 1,
		},
		{
			name: "entrada inválida", id: "c1", err: appErr(apperr.InvalidInput, "delayMs vai de 0 a 600000"),
			status: http.StatusBadRequest, contentType: jsonType, wantBody: `{"error":"delayMs vai de 0 a 600000"}`,
			wantCalls: []string{"Run c1 " + emptyBodySummary},
		},
		{
			name: "erro sem tipo com o fluxo já aberto", id: "c1", err: untypedErr, events: runEvents()[:1],
			status: http.StatusOK, contentType: sseType, wantBody: startSSE,
			wantCalls: []string{"Run c1 " + emptyBodySummary},
		},
	})
}
