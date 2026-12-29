//go:build darwin || linux

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/ai"
)

// Garante que run() conecta a trava de autoconexão no endereço real da escuta e
// injeta o roteador de AI no servidor.
func TestRunWiresSelfConnectGuardAndAI(t *testing.T) {
	runIfChildProcess()
	env, _ := isolatedConfig(t)
	s := startTestServer(t, "TestRunWiresSelfConnectGuardAndAI", env)

	status, raw := s.call(t, http.MethodPost, "/api/run", map[string]any{
		"request":     map[string]any{"name": "A própria API", "method": "GET", "url": s.url + "/api/health"},
		"saveHistory": false,
	}, nil)
	var response struct {
		Status int    `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(raw, &response); err != nil || status != http.StatusOK || response.Status != 0 ||
		!strings.Contains(response.Error, "o Resqui não envia requisições para a própria API") {
		t.Errorf("requisição para a própria API = %d %s; quer 200 com a recusa da trava de autoconexão, sem resposta do destino", status, raw)
	}

	status, raw = s.call(t, http.MethodGet, "/api/ai", nil, nil)
	var aiStatus ai.AIStatus
	if err := json.Unmarshal(raw, &aiStatus); err != nil || status != http.StatusOK || len(aiStatus.Providers) != len(ai.AIProviders()) {
		t.Fatalf("GET /api/ai = %d %s", status, raw)
	}
	if strings.Contains(string(raw), "a integração com a IA não está disponível neste servidor") {
		t.Errorf("a configuração da IA diz que a integração está indisponível: o despachante não chegou ao servidor\n%s", raw)
	}
}
