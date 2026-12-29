package mock

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
)

const (
	mockJSON    = `{"id":"m1","collectionId":"c1","name":"achado","method":"GET","path":"/achado","status":200,"headers":[],"enabled":true,"position":1,"createdAt":"","updatedAt":""}`
	payloadJSON = `{"enabled":true,"collectionId":"c1","port":9000,"seed":"{\"n\":1}","running":true,"url":"http://127.0.0.1:9000","routes":[{"method":"GET","path":"/achado","names":["achado"]}],"services":[]}`
	summaryJSON = `{"enabled":true,"collectionId":"c1","port":9000,"collectionName":"Loja","running":true,"url":"http://127.0.0.1:9000"}`
)

type fakeMockService struct {
	*recorder
	fetched *dommock.Mock
}

func sampleMock() *dommock.Mock {
	return &dommock.Mock{ID: "m1", CollectionID: "c1", Name: "achado", Method: "GET", Path: "/achado", Status: 200,
		Headers: []shared.KeyValue{}, Enabled: true, Position: 1}
}

func storedConfig(collectionID string) dommock.MockConfig {
	return dommock.MockConfig{CollectionID: collectionID, Port: 9000, Seed: `{"n":1}`}
}

func payload() dto.MockPayload {
	return dto.MockPayload{
		CollectionID: "c1", Enabled: true, Port: 9000, Seed: `{"n":1}`,
		Running: true, URL: "http://127.0.0.1:9000",
		Routes:   []dto.MockRoute{{Method: "GET", Path: "/achado", Names: []string{"achado"}}},
		Services: []dto.ServiceSummary{},
	}
}

func (s *fakeMockService) ListServers(context.Context) ([]dto.MockSummary, error) {
	if err := s.record("ListServers"); err != nil {
		return nil, err
	}
	return []dto.MockSummary{{CollectionID: "c1", Enabled: true, Port: 9000,
		CollectionName: "Loja", Running: true, URL: "http://127.0.0.1:9000"}}, nil
}

func (s *fakeMockService) GetCollection(_ context.Context, collectionID string) (dto.MockPayload, error) {
	if err := s.record("GetCollection %s", collectionID); err != nil {
		return dto.MockPayload{}, err
	}
	return payload(), nil
}

func (s *fakeMockService) GetConfig(_ context.Context, collectionID string) (dommock.MockConfig, error) {
	if err := s.record("GetConfig %s", collectionID); err != nil {
		return dommock.MockConfig{}, err
	}
	return storedConfig(collectionID), nil
}

func (s *fakeMockService) UpdateCollection(_ context.Context, collectionID string, current, cfg dommock.MockConfig, fromMCP bool) (dto.MockPayload, error) {
	recordDesc := "outra configuração"
	if current == storedConfig(collectionID) {
		recordDesc = "a que o GetConfig devolveu"
	}
	if err := s.record("UpdateCollection %s (%s) enabled=%t collectionId=%s port=%d seed=%s peloMCP=%t",
		collectionID, recordDesc, cfg.Enabled, cfg.CollectionID, cfg.Port, cfg.Seed, fromMCP); err != nil {
		return dto.MockPayload{}, err
	}
	return payload(), nil
}

func (s *fakeMockService) List(_ context.Context, collectionID string) ([]*dommock.Mock, error) {
	if err := s.record("List %s", collectionID); err != nil {
		return nil, err
	}
	return []*dommock.Mock{sampleMock()}, nil
}

func (s *fakeMockService) New() dommock.Mock {
	_ = s.record("Novo")
	return dommock.Mock{Status: 200, Enabled: true, Path: "/"}
}

func (s *fakeMockService) Create(_ context.Context, collectionID string, m dommock.Mock, fromMCP bool) (*dommock.Mock, error) {
	if err := s.record("Create %s %q status=%d enabled=%t path=%s peloMCP=%t", collectionID, m.Name, m.Status, m.Enabled, m.Path, fromMCP); err != nil {
		return nil, err
	}
	return sampleMock(), nil
}

func (s *fakeMockService) GetByID(_ context.Context, id string) (*dommock.Mock, error) {
	if err := s.record("GetByID %s", id); err != nil {
		return nil, err
	}
	s.fetched = sampleMock()
	return s.fetched, nil
}

func (s *fakeMockService) whichRecord(m *dommock.Mock) string {
	if m != nil && m == s.fetched {
		return "o que o GetByID devolveu"
	}
	return "outro registro"
}

func (s *fakeMockService) CheckEdit(_ context.Context, m *dommock.Mock, fromMCP bool) error {
	return s.record("ConferirEdicao (%s) peloMCP=%t", s.whichRecord(m), fromMCP)
}

func (s *fakeMockService) UpdateByID(_ context.Context, current *dommock.Mock, next dommock.Mock, present dto.PresentFields, fromMCP bool) (*dommock.Mock, error) {
	if err := s.record("UpdateByID (%s) %q %v peloMCP=%t", s.whichRecord(current), next.Name, slices.Sorted(maps.Keys(present)), fromMCP); err != nil {
		return nil, err
	}
	return sampleMock(), nil
}

func (s *fakeMockService) Delete(_ context.Context, id string) error {
	return s.record("Delete %s", id)
}

func TestRoutes(t *testing.T) {
	const (
		getConfig = "GetConfig c1"
		checkEdit = "ConferirEdicao (o que o GetByID devolveu) peloMCP=false"
	)
	runCases(t, []testCase{
		{
			name: "visão geral", serve: (*Handler).ListServers, method: http.MethodGet,
			status: http.StatusOK, wantBody: "[" + summaryJSON + "]", wantCalls: []string{"ListServers"},
		},
		{
			name: "servidor de mock da coleção", serve: (*Handler).GetCollection, method: http.MethodGet, id: "c1",
			status: http.StatusOK, wantBody: payloadJSON, wantCalls: []string{"GetCollection c1"},
		},
		{
			name: "configurar: só a porta", serve: (*Handler).UpdateCollection, method: http.MethodPut, id: "c1", body: `{"port":9100}`,
			status: http.StatusOK, wantBody: payloadJSON,
			wantCalls: []string{getConfig, `UpdateCollection c1 (a que o GetConfig devolveu) enabled=false collectionId=c1 port=9100 seed={"n":1} peloMCP=false`},
		},
		{
			name: "configurar: corpo vazio de campos", serve: (*Handler).UpdateCollection, method: http.MethodPut, id: "c1", body: `{}`,
			status: http.StatusOK, wantBody: payloadJSON,
			wantCalls: []string{getConfig, `UpdateCollection c1 (a que o GetConfig devolveu) enabled=false collectionId=c1 port=9000 seed={"n":1} peloMCP=false`},
		},
		{
			// null não altera o campo; collectionId do corpo chega bruto ao serviço.
			name: "configurar: tudo, pelo MCP", serve: (*Handler).UpdateCollection, method: http.MethodPut, id: "c1", fromMCP: true,
			body:   `{"enabled":true,"collectionId":"outra","port":null,"seed":"{}"}`,
			status: http.StatusOK, wantBody: payloadJSON,
			wantCalls: []string{getConfig, `UpdateCollection c1 (a que o GetConfig devolveu) enabled=true collectionId=outra port=9000 seed={} peloMCP=true`},
		},
		{
			name: "listar mocks", serve: (*Handler).List, method: http.MethodGet, id: "c1",
			status: http.StatusOK, wantBody: "[" + mockJSON + "]", wantCalls: []string{"List c1"},
		},
		{
			name: "criar: só o nome", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"achado"}`,
			status: http.StatusCreated, wantBody: mockJSON,
			wantCalls: []string{"Novo", `Create c1 "achado" status=200 enabled=true path=/ peloMCP=false`},
		},
		{
			name: "criar: por cima dos padrões, pelo MCP", serve: (*Handler).Create, method: http.MethodPost, id: "c1", fromMCP: true,
			body:   `{"name":"erro","status":503,"enabled":false,"path":"/falha"}`,
			status: http.StatusCreated, wantBody: mockJSON,
			wantCalls: []string{"Novo", `Create c1 "erro" status=503 enabled=false path=/falha peloMCP=true`},
		},
		{
			name: "buscar", serve: (*Handler).GetByID, method: http.MethodGet, id: "m1",
			status: http.StatusOK, wantBody: mockJSON, wantCalls: []string{"GetByID m1"},
		},
		{
			name: "atualizar", serve: (*Handler).UpdateByID, method: http.MethodPut, id: "m1", body: `{"name":"outro","headers":null}`,
			status: http.StatusOK, wantBody: mockJSON,
			wantCalls: []string{"GetByID m1", checkEdit, `UpdateByID (o que o GetByID devolveu) "outro" [headers name] peloMCP=false`},
		},
		{
			name: "atualizar pelo MCP", serve: (*Handler).UpdateByID, method: http.MethodPut, id: "m1", body: `{"status":404}`, fromMCP: true,
			status: http.StatusOK, wantBody: mockJSON,
			wantCalls: []string{"GetByID m1", "ConferirEdicao (o que o GetByID devolveu) peloMCP=true", `UpdateByID (o que o GetByID devolveu) "" [status] peloMCP=true`},
		},
		{
			name: "remover", serve: (*Handler).Delete, method: http.MethodDelete, id: "m1",
			status: http.StatusNoContent, wantCalls: []string{"Delete m1"},
		},

		{
			name: "visão geral com falha do banco", serve: (*Handler).ListServers, method: http.MethodGet,
			errs:   map[string]error{"ListServers": appErr(apperr.Internal, "listar servidores mock: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"ListServers"},
		},
		{
			name: "servidor de mock da coleção que não existe", serve: (*Handler).GetCollection, method: http.MethodGet, id: "nada",
			errs:   map[string]error{"GetCollection": appErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`, wantCalls: []string{"GetCollection nada"},
		},
		{
			name: "configurar a coleção que não existe, com corpo malformado", serve: (*Handler).UpdateCollection, method: http.MethodPut, id: "nada", body: malformed,
			errs:   map[string]error{"GetConfig": appErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`, wantCalls: []string{"GetConfig nada"},
		},
		{
			name: "configurar o estado inicial pelo MCP", serve: (*Handler).UpdateCollection, method: http.MethodPut, id: "c1", body: `{"seed":"{}"}`, fromMCP: true,
			errs:   map[string]error{"UpdateCollection": appErr(apperr.Forbidden, "o cliente MCP não pode alterar o estado inicial dos mocks")},
			status: http.StatusForbidden, wantBody: `{"error":"o cliente MCP não pode alterar o estado inicial dos mocks"}`,
			wantCalls: []string{getConfig, `UpdateCollection c1 (a que o GetConfig devolveu) enabled=false collectionId=c1 port=9000 seed={} peloMCP=true`},
		},
		{
			name: "configurar com a porta ocupada", serve: (*Handler).UpdateCollection, method: http.MethodPut, id: "c1", body: `{"enabled":true}`,
			errs:   map[string]error{"UpdateCollection": appErr(apperr.Conflict, "a porta 9000 já serve outra coleção")},
			status: http.StatusConflict, wantBody: `{"error":"a porta 9000 já serve outra coleção"}`,
			wantCalls: []string{getConfig, `UpdateCollection c1 (a que o GetConfig devolveu) enabled=true collectionId=c1 port=9000 seed={"n":1} peloMCP=false`},
		},
		{
			name: "configurar sem servidor de mock", serve: (*Handler).UpdateCollection, method: http.MethodPut, id: "c1", body: `{}`,
			errs:   map[string]error{"UpdateCollection": appErr(apperr.Unavailable, "este processo não tem servidor mock")},
			status: http.StatusServiceUnavailable, wantBody: `{"error":"este processo não tem servidor mock"}`,
			wantCalls: []string{getConfig, `UpdateCollection c1 (a que o GetConfig devolveu) enabled=false collectionId=c1 port=9000 seed={"n":1} peloMCP=false`},
		},
		{
			name: "listar mocks com falha do banco", serve: (*Handler).List, method: http.MethodGet, id: "c1",
			errs:   map[string]error{"List": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"List c1"},
		},
		{
			name: "criar com tipo desconhecido", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"kind":"lua"}`,
			errs:   map[string]error{"Create": appErr(apperr.InvalidInput, `tipo de mock desconhecido: "lua"`)},
			status: http.StatusBadRequest, wantBody: `{"error":"tipo de mock desconhecido: \"lua\""}`,
			wantCalls: []string{"Novo", `Create c1 "" status=200 enabled=true path=/ peloMCP=false`},
		},
		{
			name: "criar na coleção que não existe", serve: (*Handler).Create, method: http.MethodPost, id: "nada", body: `{}`,
			errs:   map[string]error{"Create": appErr(apperr.NotFound, "criar mock: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"criar mock: não encontrado"}`,
			wantCalls: []string{"Novo", `Create nada "" status=200 enabled=true path=/ peloMCP=false`},
		},
		{
			name: "buscar o que não existe", serve: (*Handler).GetByID, method: http.MethodGet, id: "nada",
			errs:   map[string]error{"GetByID": appErr(apperr.NotFound, "buscar mock: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar mock: não encontrado"}`, wantCalls: []string{"GetByID nada"},
		},
		{
			name: "atualizar o que não existe, com corpo malformado", serve: (*Handler).UpdateByID, method: http.MethodPut, id: "nada", body: malformed,
			errs:   map[string]error{"GetByID": appErr(apperr.NotFound, "buscar mock: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar mock: não encontrado"}`, wantCalls: []string{"GetByID nada"},
		},
		{
			name: "atualizar um mock com código pelo MCP, com corpo malformado", serve: (*Handler).UpdateByID, method: http.MethodPut, id: "m1", body: malformed, fromMCP: true,
			errs:   map[string]error{"ConferirEdicao": appErr(apperr.Forbidden, "o cliente MCP não pode criar nem alterar mock com código")},
			status: http.StatusForbidden, wantBody: `{"error":"o cliente MCP não pode criar nem alterar mock com código"}`,
			wantCalls: []string{"GetByID m1", "ConferirEdicao (o que o GetByID devolveu) peloMCP=true"},
		},
		{
			name: "atualizar com falha na gravação", serve: (*Handler).UpdateByID, method: http.MethodPut, id: "m1", body: `{"name":"outro"}`,
			errs:   map[string]error{"UpdateByID": appErr(apperr.Internal, "atualizar mock: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"GetByID m1", checkEdit, `UpdateByID (o que o GetByID devolveu) "outro" [name] peloMCP=false`},
		},
		{
			name: "remover o que não existe", serve: (*Handler).Delete, method: http.MethodDelete, id: "nada",
			errs:   map[string]error{"Delete": appErr(apperr.NotFound, "remover mock: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"remover mock: não encontrado"}`, wantCalls: []string{"Delete nada"},
		},

		{
			name: "configurar com corpo malformado", serve: (*Handler).UpdateCollection, method: http.MethodPut, id: "c1", body: malformed,
			status: http.StatusBadRequest, wantBody: errEOF, wantCalls: []string{getConfig},
		},
		{
			name: "configurar com campo desconhecido", serve: (*Handler).UpdateCollection, method: http.MethodPut, id: "c1", body: unknownField,
			status: http.StatusBadRequest, wantBody: errUnknownField, wantCalls: []string{getConfig},
		},
		{
			name: "configurar com corpo grande demais", serve: (*Handler).UpdateCollection, method: http.MethodPut, id: "c1", body: oversized,
			status: http.StatusRequestEntityTooLarge, wantBody: errTooLarge, wantCalls: []string{getConfig},
		},
		{
			name: "configurar sem corpo", serve: (*Handler).UpdateCollection, method: http.MethodPut, id: "c1",
			status: http.StatusBadRequest, wantBody: `{"error":"corpo inválido: EOF"}`, wantCalls: []string{getConfig},
		},
		{
			name: "criar com corpo malformado", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: malformed,
			status: http.StatusBadRequest, wantBody: errEOF, wantCalls: []string{"Novo"},
		},
		{
			name: "criar com campo desconhecido", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: unknownField,
			status: http.StatusBadRequest, wantBody: errUnknownField, wantCalls: []string{"Novo"},
		},
		{
			name: "criar com corpo grande demais", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: oversized,
			status: http.StatusRequestEntityTooLarge, wantBody: errTooLarge, wantCalls: []string{"Novo"},
		},
		{
			name: "atualizar com corpo malformado", serve: (*Handler).UpdateByID, method: http.MethodPut, id: "m1", body: malformed,
			status: http.StatusBadRequest, wantBody: errEOF, wantCalls: []string{"GetByID m1", checkEdit},
		},
		{
			name: "atualizar com campo desconhecido", serve: (*Handler).UpdateByID, method: http.MethodPut, id: "m1", body: unknownField,
			status: http.StatusBadRequest, wantBody: errUnknownField, wantCalls: []string{"GetByID m1", checkEdit},
		},
		{
			name: "atualizar com corpo grande demais", serve: (*Handler).UpdateByID, method: http.MethodPut, id: "m1", body: oversized,
			status: http.StatusRequestEntityTooLarge, wantBody: errTooLarge, wantCalls: []string{"GetByID m1", checkEdit},
		},
	})
}
