package dto

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

func TestServicesJSON(t *testing.T) {
	cases := []struct {
		name string
		v    any
		want string
	}{
		{
			"o serviço com o estado",
			ServiceWithStatus{
				Service: service.MockService{ID: "s1", CollectionID: "c1", Name: "api", Approved: true, Mode: "image", Image: "x:1", Port: 8080, PathPrefix: "/"},
				Status:  service.ServiceStatus{ServiceID: "s1", State: service.ServiceStateStopped},
			},
			`{"service":{"id":"s1","collectionId":"c1","name":"api","enabled":false,"approved":true,"position":0,"mode":"image","image":"x:1","port":8080,"pathPrefix":"/","cors":"","workdir":"","buildNetwork":"","memoryMiB":0,"cpus":0,"readyTimeoutSec":0,"createdAt":"","updatedAt":""},"status":{"serviceId":"s1","state":"stopped","since":"0001-01-01T00:00:00Z"}}`,
		},
		{
			"o estado",
			ServiceStateResponse{Status: service.ServiceStatus{ServiceID: "s1", State: service.ServiceStateReady, ReadyMs: 140, Since: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)}},
			`{"status":{"serviceId":"s1","state":"ready","readyMs":140,"since":"2026-12-21T00:00:00Z"}}`,
		},
		{"o conflito", ServiceConflict{Error: "aprove o serviço", State: service.ServiceStateNeedsApproval}, `{"error":"aprove o serviço","state":"needs-approval"}`},
		{
			"o conflito sem estado", ServiceConflict{Error: "x"}, `{"error":"x","state":""}`,
		},
		{
			"o conflito sem motivo", ServiceConflict{State: service.ServiceStateFailed}, `{"error":"","state":"failed"}`,
		},
		{
			"sem motor",
			NoEngineResponse{Engine: mock.MockIsolationStatus{Engine: mock.MockEngineDocker, Reason: mock.MockIsolationReasonEngineDown}},
			`{"engine":{"sandbox":"","engine":"docker","reason":"engine-down","decided":false}}`,
		},
		{"o pedido de pull sem imagem", PullRequest{}, `{}`},
		{"o pedido de pull com imagem", PullRequest{Image: "x:1"}, `{"image":"x:1"}`},
		{"as linhas descartadas", DroppedLines{N: 7}, `{"n":7}`},
		{"nenhuma linha descartada", DroppedLines{}, `{"n":0}`},
	}
	for _, c := range cases {
		if got := toJSON(t, c.v); got != c.want {
			t.Errorf("%s:\n     %s\nquer %s", c.name, got, c.want)
		}
	}
}

func TestPullRequestDecode(t *testing.T) {
	var req PullRequest
	if err := json.Unmarshal([]byte(`{"image":"python:3-alpine"}`), &req); err != nil || req.Image != "python:3-alpine" {
		t.Errorf("pedido = %+v, %v", req, err)
	}
}
