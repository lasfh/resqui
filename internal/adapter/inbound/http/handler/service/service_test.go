package service

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	svcservice "github.com/lasfh/resqui/internal/application/service"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
)

const (
	serviceJSON = `{"service":{"id":"s1","collectionId":"c1","name":"api","enabled":false,"approved":true,"position":0,"mode":"image","image":"x:1","port":8080,"pathPrefix":"/","cors":"","workdir":"","buildNetwork":"","memoryMiB":0,"cpus":0,"readyTimeoutSec":0,"createdAt":"","updatedAt":""},"status":{"serviceId":"s1","state":"stopped","since":"0001-01-01T00:00:00Z"}}`
	stateJSON   = `{"status":{"serviceId":"s1","state":"stopped","since":"0001-01-01T00:00:00Z"}}`
	presetJSON  = `{"id":"node","name":"Node","image":"node:lts-alpine","imageSizeMB":0,"port":8080,"memoryMiB":512,"readyTimeoutSec":30}`
	imageJSON   = `{"present":true,"id":"sha256:abc","arch":"arm64"}`
	noEngine    = `{"engine":{"sandbox":"","engine":"docker","reason":"engine-down","decided":false}}`
)

type fakeContainerService struct {
	*recorder
}

func withStatus() dto.ServiceWithStatus {
	return dto.ServiceWithStatus{
		Service: domsvc.MockService{ID: "s1", CollectionID: "c1", Name: "api", Approved: true, Mode: "image", Image: "x:1", Port: 8080, PathPrefix: "/"},
		Status:  domsvc.ServiceStatus{ServiceID: "s1", State: domsvc.ServiceStateStopped},
	}
}

func stateResp() dto.ServiceStateResponse {
	return dto.ServiceStateResponse{Status: domsvc.ServiceStatus{ServiceID: "s1", State: domsvc.ServiceStateStopped}}
}

func (s *fakeContainerService) CheckClient(_ context.Context, fromMCP bool) error {
	return s.record("ConferirCliente peloMCP=%t", fromMCP)
}

func (s *fakeContainerService) ListPresets(_ context.Context, fromMCP bool) ([]domsvc.ServicePreset, error) {
	if err := s.record("ListPresets peloMCP=%t", fromMCP); err != nil {
		return nil, err
	}
	return []domsvc.ServicePreset{{ID: "node", Name: "Node", Image: "node:lts-alpine", Port: 8080, MemoryMiB: 512, ReadyTimeoutSec: 30}}, nil
}

func (s *fakeContainerService) InspectImage(_ context.Context, ref string, fromMCP bool) (domsvc.ServiceImageInfo, error) {
	if err := s.record("InspectImage %q peloMCP=%t", ref, fromMCP); err != nil {
		return domsvc.ServiceImageInfo{}, err
	}
	return domsvc.ServiceImageInfo{Present: true, ID: "sha256:abc", Arch: "arm64"}, nil
}

func (s *fakeContainerService) ListImages(_ context.Context, fromMCP bool) ([]string, error) {
	if err := s.record("ListImages peloMCP=%t", fromMCP); err != nil {
		return nil, err
	}
	return []string{"python:3-alpine", "node:lts-alpine"}, nil
}

func (s *fakeContainerService) List(_ context.Context, collectionID string, fromMCP bool) ([]dto.ServiceWithStatus, error) {
	if err := s.record("List %s peloMCP=%t", collectionID, fromMCP); err != nil {
		return nil, err
	}
	return []dto.ServiceWithStatus{withStatus()}, nil
}

func (s *fakeContainerService) Create(_ context.Context, collectionID string, svc domsvc.MockService, fromMCP bool) (dto.ServiceWithStatus, error) {
	if err := s.record("Create %s %q arquivo=%d peloMCP=%t", collectionID, svc.Name, fileLen(svc), fromMCP); err != nil {
		return dto.ServiceWithStatus{}, err
	}
	return withStatus(), nil
}

func fileLen(svc domsvc.MockService) int {
	if len(svc.Files) == 0 {
		return 0
	}
	return len(svc.Files[0].Content)
}

func (s *fakeContainerService) Get(_ context.Context, id string, fromMCP bool) (dto.ServiceWithStatus, error) {
	if err := s.record("Get %s peloMCP=%t", id, fromMCP); err != nil {
		return dto.ServiceWithStatus{}, err
	}
	return withStatus(), nil
}

func (s *fakeContainerService) Update(_ context.Context, id string, svc domsvc.MockService, fromMCP bool) (dto.ServiceWithStatus, error) {
	if err := s.record("Update %s %q arquivo=%d peloMCP=%t", id, svc.Name, fileLen(svc), fromMCP); err != nil {
		return dto.ServiceWithStatus{}, err
	}
	return withStatus(), nil
}

func (s *fakeContainerService) Delete(_ context.Context, id string, fromMCP bool) error {
	return s.record("Delete %s peloMCP=%t", id, fromMCP)
}

func (s *fakeContainerService) action(name, id string, fromMCP bool) (dto.ServiceStateResponse, error) {
	if err := s.record("%s %s peloMCP=%t", name, id, fromMCP); err != nil {
		return dto.ServiceStateResponse{}, err
	}
	return stateResp(), nil
}

func (s *fakeContainerService) Approve(_ context.Context, id string, fromMCP bool) (dto.ServiceStateResponse, error) {
	return s.action("Approve", id, fromMCP)
}

func (s *fakeContainerService) Start(_ context.Context, id string, fromMCP bool) (dto.ServiceStateResponse, error) {
	return s.action("Start", id, fromMCP)
}

func (s *fakeContainerService) Stop(_ context.Context, id string, fromMCP bool) (dto.ServiceStateResponse, error) {
	return s.action("Stop", id, fromMCP)
}

func (s *fakeContainerService) Restart(_ context.Context, id string, fromMCP bool) (dto.ServiceStateResponse, error) {
	return s.action("Restart", id, fromMCP)
}

func (s *fakeContainerService) PullImage(_ context.Context, id string, req dto.PullRequest, fromMCP bool) (dto.ServiceStateResponse, error) {
	if err := s.record("PullImage %s %q peloMCP=%t", id, req.Image, fromMCP); err != nil {
		return dto.ServiceStateResponse{}, err
	}
	return stateResp(), nil
}

func (s *fakeContainerService) CancelPull(_ context.Context, id string, fromMCP bool) (dto.ServiceStateResponse, error) {
	return s.action("CancelPull", id, fromMCP)
}

func actionRefusal(reason error, state string, msgFn func(i18n.Locale) string) error {
	return &svcservice.ActionError{Err: apperr.Fail(apperr.Conflict, reason), State: state, Message: msgFn}
}

func TestRoutes(t *testing.T) {
	const (
		malformed       = `{"name":`
		unknownField    = `{"nome":"x"}`
		errEOF          = `{"error":"corpo inválido: unexpected EOF"}`
		errUnknownField = `{"error":"corpo inválido: json: unknown field \"nome\""}`
		fromUI          = "ConferirCliente peloMCP=false"
		mcpErr          = "o cliente MCP não pode ver nem mexer nos serviços em contêiner"
		noManager       = "os serviços em contêiner não estão disponíveis nesta compilação"
		notApproved     = "aprove o serviço antes de ligá-lo: ele veio de um arquivo importado"
	)
	// Um corpo que passa do teto do JSON comum e cabe no do serviço: 6 MiB
	// num arquivo. E um que passa do teto do serviço.
	withFile := func(size int) string {
		return `{"name":"api","files":[{"path":"a.js","content":"` + strings.Repeat("x", size) + `"}]}`
	}
	sixMiB, overLimit := withFile(6<<20), withFile(MaxBodyBytes)
	overDefault := `{"image":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}`
	managerMsg := func(l i18n.Locale) string {
		if l == i18n.En {
			return "agent collection"
		}
		return "coleção de agente"
	}

	cases := []struct {
		name    string
		serve   func(*Handler, http.ResponseWriter, *http.Request)
		method  string
		id      string // o {id} do caminho
		query   string // a consulta da URL
		body    string
		fromMCP bool             // o pedido leva o header do servidor MCP
		locale  i18n.Locale      // o idioma do pedido; vazio é o pt-BR
		errs    map[string]error // a falha de cada método do serviço

		status    int
		wantBody  string   // o corpo, sem a quebra de linha do fim
		wantCalls []string // o que o serviço recebeu, na ordem
	}{
		// O caminho feliz de cada rota.
		{
			name: "predefinições", serve: (*Handler).ListPresets, method: http.MethodGet,
			status: http.StatusOK, wantBody: "[" + presetJSON + "]", wantCalls: []string{"ListPresets peloMCP=false"},
		},
		{
			name: "inspecionar imagem", serve: (*Handler).InspectImage, method: http.MethodGet, query: "?ref=python:3-alpine&outro=1",
			status: http.StatusOK, wantBody: imageJSON, wantCalls: []string{`InspectImage "python:3-alpine" peloMCP=false`},
		},
		{
			// Sem ?ref= a referência chega vazia ao serviço, que é quem a
			// recusa.
			name: "inspecionar imagem sem a referência", serve: (*Handler).InspectImage, method: http.MethodGet,
			status: http.StatusOK, wantBody: imageJSON, wantCalls: []string{`InspectImage "" peloMCP=false`},
		},
		{
			name: "imagens locais", serve: (*Handler).ListImages, method: http.MethodGet,
			status: http.StatusOK, wantBody: `["python:3-alpine","node:lts-alpine"]`, wantCalls: []string{"ListImages peloMCP=false"},
		},
		{
			name: "listar", serve: (*Handler).List, method: http.MethodGet, id: "c1",
			status: http.StatusOK, wantBody: "[" + serviceJSON + "]", wantCalls: []string{"List c1 peloMCP=false"},
		},
		{
			// A conferência do MCP vem antes do corpo, e a operação recebe o
			// corpo e a coleção da rota.
			name: "criar", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"api"}`,
			status: http.StatusCreated, wantBody: serviceJSON, wantCalls: []string{fromUI, `Create c1 "api" arquivo=0 peloMCP=false`},
		},
		{
			// O corpo de um serviço inteiro passa do teto do JSON comum.
			name: "criar com 6 MiB de arquivo", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: sixMiB,
			status: http.StatusCreated, wantBody: serviceJSON, wantCalls: []string{fromUI, `Create c1 "api" arquivo=6291456 peloMCP=false`},
		},
		{
			name: "buscar", serve: (*Handler).Get, method: http.MethodGet, id: "s1",
			status: http.StatusOK, wantBody: serviceJSON, wantCalls: []string{"Get s1 peloMCP=false"},
		},
		{
			name: "gravar", serve: (*Handler).Update, method: http.MethodPut, id: "s1", body: `{"name":"outro"}`,
			status: http.StatusOK, wantBody: serviceJSON, wantCalls: []string{fromUI, `Update s1 "outro" arquivo=0 peloMCP=false`},
		},
		{
			name: "gravar com 6 MiB de arquivo", serve: (*Handler).Update, method: http.MethodPut, id: "s1", body: sixMiB,
			status: http.StatusOK, wantBody: serviceJSON, wantCalls: []string{fromUI, `Update s1 "api" arquivo=6291456 peloMCP=false`},
		},
		{
			name: "apagar", serve: (*Handler).Delete, method: http.MethodDelete, id: "s1",
			status: http.StatusNoContent, wantCalls: []string{"Delete s1 peloMCP=false"},
		},
		{
			name: "aprovar", serve: (*Handler).Approve, method: http.MethodPost, id: "s1",
			status: http.StatusOK, wantBody: stateJSON, wantCalls: []string{"Approve s1 peloMCP=false"},
		},
		{
			// As ações não leem corpo: o que vier é ignorado.
			name: "iniciar, com corpo malformado", serve: (*Handler).Start, method: http.MethodPost, id: "s1", body: malformed,
			status: http.StatusOK, wantBody: stateJSON, wantCalls: []string{"Start s1 peloMCP=false"},
		},
		{
			name: "parar", serve: (*Handler).Stop, method: http.MethodPost, id: "s1",
			status: http.StatusOK, wantBody: stateJSON, wantCalls: []string{"Stop s1 peloMCP=false"},
		},
		{
			name: "reiniciar", serve: (*Handler).Restart, method: http.MethodPost, id: "s1",
			status: http.StatusOK, wantBody: stateJSON, wantCalls: []string{"Restart s1 peloMCP=false"},
		},
		{
			// O download é aceito (202) e segue depois da resposta.
			name: "baixar a imagem do corpo", serve: (*Handler).PullImage, method: http.MethodPost, id: "s1", body: `{"image":"python:3-alpine"}`,
			status: http.StatusAccepted, wantBody: stateJSON, wantCalls: []string{fromUI, `PullImage s1 "python:3-alpine" peloMCP=false`},
		},
		{
			// O corpo do pull é opcional: vazio é o pedido sem imagem.
			name: "baixar sem corpo", serve: (*Handler).PullImage, method: http.MethodPost, id: "s1",
			status: http.StatusAccepted, wantBody: stateJSON, wantCalls: []string{fromUI, `PullImage s1 "" peloMCP=false`},
		},
		{
			name: "baixar com o corpo vazio de campos", serve: (*Handler).PullImage, method: http.MethodPost, id: "s1", body: `{}`,
			status: http.StatusAccepted, wantBody: stateJSON, wantCalls: []string{fromUI, `PullImage s1 "" peloMCP=false`},
		},
		{
			name: "cancelar o download", serve: (*Handler).CancelPull, method: http.MethodPost, id: "s1",
			status: http.StatusOK, wantBody: stateJSON, wantCalls: []string{"CancelPull s1 peloMCP=false"},
		},

		// O cliente MCP: quem o recusa é o serviço, e o handler lhe diz quem
		// chama em toda rota — nas três que leem corpo, antes de lê-lo.
		{
			name: "predefinições pelo MCP", serve: (*Handler).ListPresets, method: http.MethodGet, fromMCP: true,
			errs:   map[string]error{"ListPresets": appErr(apperr.Forbidden, mcpErr)},
			status: http.StatusForbidden, wantBody: `{"error":"` + mcpErr + `"}`, wantCalls: []string{"ListPresets peloMCP=true"},
		},
		{
			name: "criar pelo MCP, com corpo malformado", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: malformed, fromMCP: true,
			errs:   map[string]error{"ConferirCliente": appErr(apperr.Forbidden, mcpErr)},
			status: http.StatusForbidden, wantBody: `{"error":"` + mcpErr + `"}`, wantCalls: []string{"ConferirCliente peloMCP=true"},
		},
		{
			name: "gravar pelo MCP, com corpo grande demais", serve: (*Handler).Update, method: http.MethodPut, id: "s1", body: overLimit, fromMCP: true,
			errs:   map[string]error{"ConferirCliente": appErr(apperr.Forbidden, mcpErr)},
			status: http.StatusForbidden, wantBody: `{"error":"` + mcpErr + `"}`, wantCalls: []string{"ConferirCliente peloMCP=true"},
		},
		{
			name: "baixar pelo MCP, em inglês", serve: (*Handler).PullImage, method: http.MethodPost, id: "s1", body: malformed, fromMCP: true, locale: i18n.En,
			errs:   map[string]error{"ConferirCliente": apperr.Fail(apperr.Forbidden, i18n.New(mcpErr))},
			status: http.StatusForbidden, wantBody: `{"error":"the MCP client cannot see or change container services"}`, wantCalls: []string{"ConferirCliente peloMCP=true"},
		},
		{
			name: "apagar pelo MCP", serve: (*Handler).Delete, method: http.MethodDelete, id: "s1", fromMCP: true,
			errs:   map[string]error{"Delete": appErr(apperr.Forbidden, mcpErr)},
			status: http.StatusForbidden, wantBody: `{"error":"` + mcpErr + `"}`, wantCalls: []string{"Delete s1 peloMCP=true"},
		},
		{
			name: "inspecionar imagem pelo MCP", serve: (*Handler).InspectImage, method: http.MethodGet, query: "?ref=x:1", fromMCP: true,
			errs:   map[string]error{"InspectImage": appErr(apperr.Forbidden, mcpErr)},
			status: http.StatusForbidden, wantBody: `{"error":"` + mcpErr + `"}`, wantCalls: []string{`InspectImage "x:1" peloMCP=true`},
		},
		{
			name: "imagens locais pelo MCP", serve: (*Handler).ListImages, method: http.MethodGet, fromMCP: true,
			errs:   map[string]error{"ListImages": appErr(apperr.Forbidden, mcpErr)},
			status: http.StatusForbidden, wantBody: `{"error":"` + mcpErr + `"}`, wantCalls: []string{"ListImages peloMCP=true"},
		},
		{
			name: "listar pelo MCP", serve: (*Handler).List, method: http.MethodGet, id: "c1", fromMCP: true,
			errs:   map[string]error{"List": appErr(apperr.Forbidden, mcpErr)},
			status: http.StatusForbidden, wantBody: `{"error":"` + mcpErr + `"}`, wantCalls: []string{"List c1 peloMCP=true"},
		},
		{
			name: "buscar pelo MCP", serve: (*Handler).Get, method: http.MethodGet, id: "s1", fromMCP: true,
			errs:   map[string]error{"Get": appErr(apperr.Forbidden, mcpErr)},
			status: http.StatusForbidden, wantBody: `{"error":"` + mcpErr + `"}`, wantCalls: []string{"Get s1 peloMCP=true"},
		},
		{
			name: "aprovar pelo MCP", serve: (*Handler).Approve, method: http.MethodPost, id: "s1", fromMCP: true,
			errs:   map[string]error{"Approve": appErr(apperr.Forbidden, mcpErr)},
			status: http.StatusForbidden, wantBody: `{"error":"` + mcpErr + `"}`, wantCalls: []string{"Approve s1 peloMCP=true"},
		},
		{
			name: "iniciar pelo MCP", serve: (*Handler).Start, method: http.MethodPost, id: "s1", fromMCP: true,
			errs:   map[string]error{"Start": appErr(apperr.Forbidden, mcpErr)},
			status: http.StatusForbidden, wantBody: `{"error":"` + mcpErr + `"}`, wantCalls: []string{"Start s1 peloMCP=true"},
		},
		{
			name: "parar pelo MCP", serve: (*Handler).Stop, method: http.MethodPost, id: "s1", fromMCP: true,
			errs:   map[string]error{"Stop": appErr(apperr.Forbidden, mcpErr)},
			status: http.StatusForbidden, wantBody: `{"error":"` + mcpErr + `"}`, wantCalls: []string{"Stop s1 peloMCP=true"},
		},
		{
			name: "reiniciar pelo MCP", serve: (*Handler).Restart, method: http.MethodPost, id: "s1", fromMCP: true,
			errs:   map[string]error{"Restart": appErr(apperr.Forbidden, mcpErr)},
			status: http.StatusForbidden, wantBody: `{"error":"` + mcpErr + `"}`, wantCalls: []string{"Restart s1 peloMCP=true"},
		},
		{
			name: "cancelar o download pelo MCP", serve: (*Handler).CancelPull, method: http.MethodPost, id: "s1", fromMCP: true,
			errs:   map[string]error{"CancelPull": appErr(apperr.Forbidden, mcpErr)},
			status: http.StatusForbidden, wantBody: `{"error":"` + mcpErr + `"}`, wantCalls: []string{"CancelPull s1 peloMCP=true"},
		},

		// As outras falhas do serviço: o status é o do tipo, a mensagem é a da
		// causa.
		{
			// A falta do gerente vem depois do corpo: o corpo foi lido, e a
			// operação é que a diz.
			name: "criar sem gerente", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"api"}`,
			errs:   map[string]error{"Create": appErr(apperr.Unavailable, noManager)},
			status: http.StatusServiceUnavailable, wantBody: `{"error":"` + noManager + `"}`, wantCalls: []string{fromUI, `Create c1 "api" arquivo=0 peloMCP=false`},
		},
		{
			name: "listar sem gerente", serve: (*Handler).List, method: http.MethodGet, id: "c1",
			errs:   map[string]error{"List": appErr(apperr.Unavailable, noManager)},
			status: http.StatusServiceUnavailable, wantBody: `{"error":"` + noManager + `"}`, wantCalls: []string{"List c1 peloMCP=false"},
		},
		{
			name: "inspecionar uma referência que não serve", serve: (*Handler).InspectImage, method: http.MethodGet, query: "?ref=--privileged",
			errs:   map[string]error{"InspectImage": appErr(apperr.InvalidInput, "imagem inválida")},
			status: http.StatusBadRequest, wantBody: `{"error":"imagem inválida"}`, wantCalls: []string{`InspectImage "--privileged" peloMCP=false`},
		},
		{
			// Sem motor de contêiner a resposta é 200 com o estado do motor,
			// e não um erro: nem o idioma vai nos cabeçalhos.
			name: "inspecionar sem motor", serve: (*Handler).InspectImage, method: http.MethodGet, query: "?ref=x:1",
			errs: map[string]error{"InspectImage": &svcservice.NoEngineError{Err: errors.New("sem motor"),
				Engine: mock.MockIsolationStatus{Engine: mock.MockEngineDocker, Reason: mock.MockIsolationReasonEngineDown}}},
			status: http.StatusOK, wantBody: noEngine, wantCalls: []string{`InspectImage "x:1" peloMCP=false`},
		},
		{
			name: "imagens locais sem motor", serve: (*Handler).ListImages, method: http.MethodGet,
			errs: map[string]error{"ListImages": &svcservice.NoEngineError{Err: errors.New("sem motor"),
				Engine: mock.MockIsolationStatus{Engine: mock.MockEngineDocker, Reason: mock.MockIsolationReasonEngineDown}}},
			status: http.StatusOK, wantBody: noEngine, wantCalls: []string{"ListImages peloMCP=false"},
		},
		{
			name: "imagens locais com falha do motor", serve: (*Handler).ListImages, method: http.MethodGet,
			errs:   map[string]error{"ListImages": appErr(apperr.Internal, "consultar o motor de contêiner: falha qualquer")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"ListImages peloMCP=false"},
		},
		{
			name: "listar a coleção que não existe", serve: (*Handler).List, method: http.MethodGet, id: "nada",
			errs:   map[string]error{"List": appErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`, wantCalls: []string{"List nada peloMCP=false"},
		},
		{
			name: "criar um serviço inválido", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"Nome Com Espaço"}`,
			errs:   map[string]error{"Create": appErr(apperr.InvalidInput, "o nome do serviço não serve")},
			status: http.StatusBadRequest, wantBody: `{"error":"o nome do serviço não serve"}`, wantCalls: []string{fromUI, `Create c1 "Nome Com Espaço" arquivo=0 peloMCP=false`},
		},
		{
			name: "criar o quinto serviço da coleção", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":"s9"}`,
			errs:   map[string]error{"Create": appErr(apperr.Conflict, "a coleção já tem o máximo de 4 serviços")},
			status: http.StatusConflict, wantBody: `{"error":"a coleção já tem o máximo de 4 serviços"}`, wantCalls: []string{fromUI, `Create c1 "s9" arquivo=0 peloMCP=false`},
		},
		{
			name: "buscar o que não existe", serve: (*Handler).Get, method: http.MethodGet, id: "nada",
			errs:   map[string]error{"Get": appErr(apperr.NotFound, "buscar serviço: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar serviço: não encontrado"}`, wantCalls: []string{"Get nada peloMCP=false"},
		},
		{
			name: "gravar o que não existe", serve: (*Handler).Update, method: http.MethodPut, id: "nada", body: `{"name":"api"}`,
			errs:   map[string]error{"Update": appErr(apperr.NotFound, "atualizar serviço: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"atualizar serviço: não encontrado"}`, wantCalls: []string{fromUI, `Update nada "api" arquivo=0 peloMCP=false`},
		},
		{
			name: "apagar com falha do banco", serve: (*Handler).Delete, method: http.MethodDelete, id: "s1",
			errs:   map[string]error{"Delete": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Delete s1 peloMCP=false"},
		},
		{
			name: "aprovar o que não existe", serve: (*Handler).Approve, method: http.MethodPost, id: "nada",
			errs:   map[string]error{"Approve": appErr(apperr.NotFound, "buscar serviço: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar serviço: não encontrado"}`, wantCalls: []string{"Approve nada peloMCP=false"},
		},
		{
			// A ação recusada pelo estado do serviço tem corpo próprio: o
			// motivo e o estado que impediu. O status é o do tipo que o
			// serviço deu (conflito).
			name: "iniciar o não aprovado", serve: (*Handler).Start, method: http.MethodPost, id: "s2",
			errs:   map[string]error{"Start": actionRefusal(i18n.New(notApproved), domsvc.ServiceStateNeedsApproval, nil)},
			status: http.StatusConflict, wantBody: `{"error":"` + notApproved + `","state":"needs-approval"}`, wantCalls: []string{"Start s2 peloMCP=false"},
		},
		{
			// O motivo sai no idioma do pedido, que vai também no cabeçalho.
			name: "reiniciar o não aprovado, em espanhol", serve: (*Handler).Restart, method: http.MethodPost, id: "s2", locale: i18n.Es,
			errs:   map[string]error{"Restart": actionRefusal(i18n.New(notApproved), domsvc.ServiceStateNeedsApproval, nil)},
			status: http.StatusConflict, wantCalls: []string{"Restart s2 peloMCP=false"},
			wantBody: `{"error":"aprueba el servicio antes de encenderlo: vino de un archivo importado","state":"needs-approval"}`,
		},
		{
			// Quando o gerente traz o texto dele, é ele que vale, no idioma do
			// pedido.
			name: "parar com a recusa do gerente, em inglês", serve: (*Handler).Stop, method: http.MethodPost, id: "s1", locale: i18n.En,
			errs:   map[string]error{"Stop": actionRefusal(errors.New("coleção de agente"), domsvc.ServiceStateUntrusted, managerMsg)},
			status: http.StatusConflict, wantBody: `{"error":"agent collection","state":"untrusted"}`, wantCalls: []string{"Stop s1 peloMCP=false"},
		},
		{
			name: "baixar com a recusa do gerente", serve: (*Handler).PullImage, method: http.MethodPost, id: "s1",
			errs:   map[string]error{"PullImage": actionRefusal(errors.New("coleção de agente"), domsvc.ServiceStatePulling, managerMsg)},
			status: http.StatusConflict, wantBody: `{"error":"coleção de agente","state":"pulling"}`, wantCalls: []string{fromUI, `PullImage s1 "" peloMCP=false`},
		},
		{
			name: "baixar uma imagem que não serve", serve: (*Handler).PullImage, method: http.MethodPost, id: "s1", body: `{"image":"-x"}`,
			errs:   map[string]error{"PullImage": appErr(apperr.InvalidInput, "imagem inválida")},
			status: http.StatusBadRequest, wantBody: `{"error":"imagem inválida"}`, wantCalls: []string{fromUI, `PullImage s1 "-x" peloMCP=false`},
		},
		{
			name: "cancelar o download do que não existe", serve: (*Handler).CancelPull, method: http.MethodPost, id: "nada",
			errs:   map[string]error{"CancelPull": appErr(apperr.NotFound, "buscar serviço: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar serviço: não encontrado"}`, wantCalls: []string{"CancelPull nada peloMCP=false"},
		},

		// O corpo que não se lê é recusado aqui, depois da conferência do
		// MCP, e a operação não é chamada. O teto do serviço inteiro é o
		// dele (32 MiB); o do pull, o do JSON comum.
		{
			name: "criar com corpo malformado", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: malformed,
			status: http.StatusBadRequest, wantBody: errEOF, wantCalls: []string{fromUI},
		},
		{
			name: "criar com campo desconhecido", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: unknownField,
			status: http.StatusBadRequest, wantBody: errUnknownField, wantCalls: []string{fromUI},
		},
		{
			name: "criar com corpo grande demais", serve: (*Handler).Create, method: http.MethodPost, id: "c1", body: overLimit,
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"o corpo passa do limite de 32 MiB"}`, wantCalls: []string{fromUI},
		},
		{
			name: "criar sem corpo", serve: (*Handler).Create, method: http.MethodPost, id: "c1",
			status: http.StatusBadRequest, wantBody: `{"error":"corpo inválido: EOF"}`, wantCalls: []string{fromUI},
		},
		{
			name: "gravar com corpo malformado", serve: (*Handler).Update, method: http.MethodPut, id: "s1", body: malformed,
			status: http.StatusBadRequest, wantBody: errEOF, wantCalls: []string{fromUI},
		},
		{
			name: "gravar com campo desconhecido", serve: (*Handler).Update, method: http.MethodPut, id: "s1", body: unknownField,
			status: http.StatusBadRequest, wantBody: errUnknownField, wantCalls: []string{fromUI},
		},
		{
			name: "gravar com corpo grande demais", serve: (*Handler).Update, method: http.MethodPut, id: "s1", body: overLimit,
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"o corpo passa do limite de 32 MiB"}`, wantCalls: []string{fromUI},
		},
		{
			name: "baixar com corpo malformado", serve: (*Handler).PullImage, method: http.MethodPost, id: "s1", body: malformed,
			status: http.StatusBadRequest, wantBody: errEOF, wantCalls: []string{fromUI},
		},
		{
			name: "baixar com campo desconhecido", serve: (*Handler).PullImage, method: http.MethodPost, id: "s1", body: unknownField,
			status: http.StatusBadRequest, wantBody: errUnknownField, wantCalls: []string{fromUI},
		},
		{
			name: "baixar com a imagem de tipo errado", serve: (*Handler).PullImage, method: http.MethodPost, id: "s1", body: `{"image":1}`,
			status: http.StatusBadRequest, wantCalls: []string{fromUI},
			wantBody: `{"error":"corpo inválido: json: cannot unmarshal number into Go struct field PullRequest.image of type string"}`,
		},
		{
			name: "baixar com corpo grande demais", serve: (*Handler).PullImage, method: http.MethodPost, id: "s1", body: overDefault,
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"o corpo passa do limite de 5 MiB"}`, wantCalls: []string{fromUI},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := &recorder{errs: c.errs}
			var log bytes.Buffer
			h := newTestHandler(a, nil, &log)

			r := httptest.NewRequest(c.method, "/"+c.query, strings.NewReader(c.body))
			r.SetPathValue("id", c.id)
			if c.fromMCP {
				r.Header.Set(handler.ClientHeader, handler.ClientMCP)
			}
			if c.locale != "" {
				r = r.WithContext(i18n.WithLocale(r.Context(), c.locale))
			}
			rec := httptest.NewRecorder()
			w := &singleWriter{ResponseWriter: rec}
			c.serve(h, w, r)

			if rec.Code != c.status {
				t.Errorf("status = %d, quer %d", rec.Code, c.status)
			}
			if w.writes != 1 {
				t.Errorf("o status foi escrito %d vezes, quer 1", w.writes)
			}
			if got := strings.TrimSuffix(rec.Body.String(), "\n"); got != c.wantBody {
				t.Errorf("corpo = %.300s\nquer   %s", got, c.wantBody)
			}
			// A resposta com corpo é JSON; a sem corpo não diz tipo nenhum.
			contentType := ""
			if c.wantBody != "" {
				contentType = "application/json; charset=utf-8"
			}
			if got := rec.Header().Get("Content-Type"); got != contentType {
				t.Errorf("Content-Type = %q, quer %q", got, contentType)
			}
			// Só a resposta de erro leva o idioma, e leva o do pedido.
			lang := ""
			if c.status >= 400 {
				lang = string(cmp.Or(c.locale, i18n.PtBR))
			}
			if got := rec.Header().Get("Content-Language"); got != lang {
				t.Errorf("Content-Language = %q, quer %q", got, lang)
			}
			if got, want := rec.Header().Values("Vary"), lang != ""; (len(got) == 1 && got[0] == "Accept-Language") != want || (!want && len(got) != 0) {
				t.Errorf("Vary = %q; quer Accept-Language só na resposta de erro", got)
			}
			if !slices.Equal(a.calls, c.wantCalls) {
				t.Errorf("o serviço recebeu\n  %s\nquer\n  %s", strings.Join(a.calls, "\n  "), strings.Join(c.wantCalls, "\n  "))
			}
			// Só a falha do servidor vai para o log, e uma vez.
			want := 0
			if c.status == http.StatusInternalServerError {
				want = 1
			}
			if got := strings.Count(log.String(), "\n"); got != want {
				t.Errorf("%d registros no log, quer %d:\n%s", got, want, log.String())
			}
		})
	}
}

func TestMaxBodyBytes(t *testing.T) {
	const want = 32 << 20
	if MaxBodyBytes != want {
		t.Errorf("MaxCorpo = %d, quer %d (32 MiB)", MaxBodyBytes, want)
	}
	if domsvc.MaxServiceBytes*4 != want || handler.MaxRequestBody >= want {
		t.Errorf("o teto dos arquivos (%d) ou o do JSON comum (%d) mudou: o do serviço tem de ser revisto", domsvc.MaxServiceBytes, handler.MaxRequestBody)
	}
}
