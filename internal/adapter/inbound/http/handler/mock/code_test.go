package mock

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	svcmock "github.com/lasfh/resqui/internal/application/mock"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

const (
	resultJSON = `{"response":{"status":201,"headers":[],"body":"ok","bodyTruncated":false,"delayMs":0},"error":null,"logs":["oi"],"durationMs":1}`
	stateJSON  = `{"running":true,"state":"{\"n\":3}","bytes":7,"sandbox":"seatbelt"}`
)

type fakeCodeService struct {
	*recorder
}

func (s *fakeCodeService) CheckTryClient(_ context.Context, fromMCP bool) error {
	return s.record("ConferirClienteDoTeste peloMCP=%t", fromMCP)
}

func (s *fakeCodeService) TryCode(_ context.Context, collectionID string, body dommock.MockTryRequest, fromMCP bool) (dommock.MockTryResult, error) {
	if err := s.record("TryCode %s %s peloMCP=%t", collectionID, body.Path, fromMCP); err != nil {
		return dommock.MockTryResult{}, err
	}
	return dommock.MockTryResult{Response: &dommock.MockHTTPResponse{Status: 201, Headers: [][2]string{}, Body: "ok"}, Logs: []string{"oi"}, DurationMS: 1}, nil
}

func sampleState() dommock.MockState {
	return dommock.MockState{Running: true, State: `{"n":3}`, Bytes: 7, Sandbox: dommock.MockSandboxSeatbelt}
}

func (s *fakeCodeService) GetState(_ context.Context, collectionID string) (dommock.MockState, error) {
	if err := s.record("GetState %s", collectionID); err != nil {
		return dommock.MockState{}, err
	}
	return sampleState(), nil
}

func (s *fakeCodeService) ResetState(_ context.Context, collectionID string, fromMCP bool) (dommock.MockState, error) {
	if err := s.record("ResetState %s peloMCP=%t", collectionID, fromMCP); err != nil {
		return dommock.MockState{}, err
	}
	return sampleState(), nil
}

func unreadableErr(cause error, withSandbox bool) error {
	e := &svcmock.UnreadableStateError{Err: apperr.Fail(apperr.Conflict, cause)}
	if withSandbox {
		e.Sandbox = dommock.MockSandboxSeatbelt
	}
	return e
}

func TestCodeRoutes(t *testing.T) {
	const (
		reqBody  = `{"code":"function handle(){}","path":"/p/{{id}}","request":{"method":"GET","path":"/p/1"}}`
		fromUI   = "ConferirClienteDoTeste peloMCP=false"
		busy     = "o trabalhador está ocupado"
		noServer = "este processo não tem servidor mock"
	)
	runCases(t, []testCase{
		{
			name: "testar", serve: (*Handler).TryCode, method: http.MethodPost, id: "c1", body: reqBody,
			status: http.StatusOK, wantBody: resultJSON, wantCalls: []string{fromUI, "TryCode c1 /p/{{id}} peloMCP=false"},
		},
		{
			name: "estado", serve: (*Handler).GetState, method: http.MethodGet, id: "c1",
			status: http.StatusOK, wantBody: stateJSON, wantCalls: []string{"GetState c1"},
		},
		{
			name: "estado pelo MCP", serve: (*Handler).GetState, method: http.MethodGet, id: "c1", fromMCP: true,
			status: http.StatusOK, wantBody: stateJSON, wantCalls: []string{"GetState c1"},
		},
		{
			name: "zerar o estado", serve: (*Handler).ResetState, method: http.MethodPost, id: "c1",
			status: http.StatusOK, wantBody: stateJSON, wantCalls: []string{"ResetState c1 peloMCP=false"},
		},
		{
			name: "zerar o estado com corpo malformado", serve: (*Handler).ResetState, method: http.MethodPost, id: "c1", body: malformed,
			status: http.StatusOK, wantBody: stateJSON, wantCalls: []string{"ResetState c1 peloMCP=false"},
		},

		{
			// Recusa ao MCP ocorre antes da leitura do corpo.
			name: "testar pelo MCP, com corpo malformado", serve: (*Handler).TryCode, method: http.MethodPost, id: "c1", body: malformed, fromMCP: true,
			errs:   map[string]error{"ConferirClienteDoTeste": appErr(apperr.Forbidden, "o cliente MCP não pode testar mock com código")},
			status: http.StatusForbidden, wantBody: `{"error":"o cliente MCP não pode testar mock com código"}`,
			wantCalls: []string{"ConferirClienteDoTeste peloMCP=true"},
		},
		{
			name: "testar com o código fora do teto", serve: (*Handler).TryCode, method: http.MethodPost, id: "c1", body: reqBody,
			errs:   map[string]error{"TryCode": appErr(apperr.InvalidInput, "o código do mock passa do limite de 64 KiB")},
			status: http.StatusBadRequest, wantBody: `{"error":"o código do mock passa do limite de 64 KiB"}`,
			wantCalls: []string{fromUI, "TryCode c1 /p/{{id}} peloMCP=false"},
		},
		{
			name: "testar na coleção que não existe", serve: (*Handler).TryCode, method: http.MethodPost, id: "nada", body: reqBody,
			errs:   map[string]error{"TryCode": appErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`,
			wantCalls: []string{fromUI, "TryCode nada /p/{{id}} peloMCP=false"},
		},
		{
			name: "testar sem executor", serve: (*Handler).TryCode, method: http.MethodPost, id: "c1", body: reqBody,
			errs:   map[string]error{"TryCode": appErr(apperr.Unavailable, "o executor de mocks com código não está disponível neste processo")},
			status: http.StatusServiceUnavailable, wantBody: `{"error":"o executor de mocks com código não está disponível neste processo"}`,
			wantCalls: []string{fromUI, "TryCode c1 /p/{{id}} peloMCP=false"},
		},
		{
			name: "estado da coleção que não existe", serve: (*Handler).GetState, method: http.MethodGet, id: "nada",
			errs:   map[string]error{"GetState": appErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`, wantCalls: []string{"GetState nada"},
		},
		{
			name: "estado com falha do banco", serve: (*Handler).GetState, method: http.MethodGet, id: "c1",
			errs:   map[string]error{"GetState": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"GetState c1"},
		},
		{
			name: "estado ilegível, com o sandbox", serve: (*Handler).GetState, method: http.MethodGet, id: "c1",
			errs:   map[string]error{"GetState": unreadableErr(errors.New(busy), true)},
			status: http.StatusConflict, wantCalls: []string{"GetState c1"},
			wantBody: `{"error":"o trabalhador está ocupado","sandbox":"seatbelt"}`,
		},
		{
			name: "estado ilegível, sem o isolamento", serve: (*Handler).GetState, method: http.MethodGet, id: "c1",
			errs:   map[string]error{"GetState": unreadableErr(errors.New(busy), false)},
			status: http.StatusConflict, wantBody: `{"error":"o trabalhador está ocupado"}`, wantCalls: []string{"GetState c1"},
		},
		{
			name: "estado ilegível, em inglês", serve: (*Handler).GetState, method: http.MethodGet, id: "c1", locale: i18n.En,
			errs:   map[string]error{"GetState": unreadableErr(i18n.New(noServer), false)},
			status: http.StatusConflict, wantBody: `{"error":"this process has no mock server"}`, wantCalls: []string{"GetState c1"},
		},
		{
			name: "estado ilegível depois do reset, em espanhol", serve: (*Handler).ResetState, method: http.MethodPost, id: "c1", locale: i18n.Es,
			errs:   map[string]error{"ResetState": unreadableErr(i18n.New(noServer), true)},
			status: http.StatusConflict, wantCalls: []string{"ResetState c1 peloMCP=false"},
			wantBody: `{"error":"este proceso no tiene servidor de mocks","sandbox":"seatbelt"}`,
		},
		{
			name: "zerar o estado pelo MCP", serve: (*Handler).ResetState, method: http.MethodPost, id: "c1", fromMCP: true,
			errs:   map[string]error{"ResetState": appErr(apperr.Forbidden, "o cliente MCP não pode zerar o estado do mock")},
			status: http.StatusForbidden, wantBody: `{"error":"o cliente MCP não pode zerar o estado do mock"}`, wantCalls: []string{"ResetState c1 peloMCP=true"},
		},
		{
			name: "zerar o estado com a recarga que falha", serve: (*Handler).ResetState, method: http.MethodPost, id: "c1",
			errs:   map[string]error{"ResetState": appErr(apperr.Unavailable, "o trabalhador não respondeu")},
			status: http.StatusServiceUnavailable, wantBody: `{"error":"o trabalhador não respondeu"}`, wantCalls: []string{"ResetState c1 peloMCP=false"},
		},

		{
			name: "testar com corpo malformado", serve: (*Handler).TryCode, method: http.MethodPost, id: "c1", body: malformed,
			status: http.StatusBadRequest, wantBody: errEOF, wantCalls: []string{fromUI},
		},
		{
			name: "testar com campo desconhecido", serve: (*Handler).TryCode, method: http.MethodPost, id: "c1", body: unknownField,
			status: http.StatusBadRequest, wantBody: errUnknownField, wantCalls: []string{fromUI},
		},
		{
			name: "testar com corpo grande demais", serve: (*Handler).TryCode, method: http.MethodPost, id: "c1", body: oversized,
			status: http.StatusRequestEntityTooLarge, wantBody: errTooLarge, wantCalls: []string{fromUI},
		},
	})
}
