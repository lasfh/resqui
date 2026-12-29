package ai

import (
	"encoding/json"
	"github.com/lasfh/resqui/internal/domain/service"
	"strings"
	"testing"
)

func TestServiceRequestWithoutTargets(t *testing.T) {
	cases := []struct {
		name     string
		req      MockGenerationRequest
		accepted bool
	}{
		{"mocks sem alvos", MockGenerationRequest{Prompt: "x"}, false},
		{"serviço novo sem alvos", MockGenerationRequest{Prompt: "x", Service: &ServiceGeneration{Preset: "node"}}, false},
		{"revisão sem alvos", MockGenerationRequest{Prompt: "x", Service: &ServiceGeneration{ServiceID: "s1"}}, true},
		{"revisão sem pedido", MockGenerationRequest{Service: &ServiceGeneration{ServiceID: "s1"}}, false},
		{"revisão com alvos demais", MockGenerationRequest{Prompt: "x", RequestIDs: make([]string, MaxMockGenerationTargets+1), Service: &ServiceGeneration{ServiceID: "s1"}}, false},
	}
	for _, c := range cases {
		if err := c.req.Validate(); (err == nil) != c.accepted {
			t.Errorf("%s: erro = %v", c.name, err)
		}
	}
}

func TestServiceGenerationJSON(t *testing.T) {
	var p MockGenerationRequest
	if err := json.Unmarshal([]byte(`{"prompt":"x","service":{"serviceId":"s1","preset":"","console":"[stderr] erro"}}`), &p); err != nil ||
		p.Service == nil || p.Service.ServiceID != "s1" || p.Service.Console != "[stderr] erro" {
		t.Fatalf("pedido = %+v (%v)", p.Service, err)
	}
	withoutService, _ := json.Marshal(MockGenerationResult{})
	if strings.Contains(string(withoutService), "service") {
		t.Errorf("o resultado dos mocks ganhou service: %s", withoutService)
	}
	b, _ := json.Marshal(MockGenerationResult{Service: &GeneratedService{Preset: "node", Name: "loja",
		Files: []GeneratedServiceFile{{Path: "server.js", Content: "x"}}, Remove: []string{}}})
	if !strings.Contains(string(b), `"service":{"serviceId":"","preset":"node","name":"loja","files":[{"path":"server.js","content":"x"}],"remove":[]}`) {
		t.Errorf("resultado = %s", b)
	}
	if !service.ValidServiceFilePath("lib/a.js") || service.ValidServiceFilePath("../a.js") || service.ValidServiceFilePath("/a.js") || service.ValidServiceFilePath(`a\b.js`) {
		t.Error("ValidServiceFilePath não segue a regra do serviço")
	}
}
