package dto

import (
	"encoding/json"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
)

func TestSyncJSON(t *testing.T) {
	cases := []struct {
		name string
		v    any
		want string
	}{
		{
			"o resultado cheio",
			SyncResponse{
				Collection: &collection.Collection{ID: "c1", Name: "Pets"},
				Created:    true, Unchanged: true,
				Requests:        RequestCounts{Added: 1, Updated: 2, Removed: 3, Total: 4},
				Folders:         FolderCounts{Added: 5, Removed: 6, Total: 7},
				VariablesAdded:  []string{"baseUrl"},
				OrphanFlowSteps: []OrphanFlowSteps{{FlowID: "f1", FlowName: "caminho", Steps: 2}},
				Warnings:        []string{"um aviso"},
			},
			`{"collection":{"id":"c1","name":"Pets","auth":{"type":""},"headers":null,"variables":null,` +
				`"options":{"timeoutSeconds":0,"followRedirects":false,"skipTlsVerify":false,"httpVersion":"","cookieJar":false},` +
				`"scripts":{},"createdAt":"","updatedAt":""},"created":true,"unchanged":true,` +
				`"requests":{"added":1,"updated":2,"removed":3,"total":4},"folders":{"added":5,"removed":6,"total":7},` +
				`"variablesAdded":["baseUrl"],"orphanFlowSteps":[{"flowId":"f1","flowName":"caminho","steps":2}],"warnings":["um aviso"]}`,
		},
		{
			"o resultado vazio",
			SyncResponse{},
			`{"collection":null,"created":false,"unchanged":false,"requests":{"added":0,"updated":0,"removed":0,"total":0},` +
				`"folders":{"added":0,"removed":0,"total":0},"variablesAdded":null,"orphanFlowSteps":null,"warnings":null}`,
		},
		{
			"as listas vazias, como o serviço as devolve",
			SyncResponse{VariablesAdded: []string{}, OrphanFlowSteps: []OrphanFlowSteps{}, Warnings: []string{}},
			`{"collection":null,"created":false,"unchanged":false,"requests":{"added":0,"updated":0,"removed":0,"total":0},` +
				`"folders":{"added":0,"removed":0,"total":0},"variablesAdded":[],"orphanFlowSteps":[],"warnings":[]}`,
		},
		{"as requisições sem nada", RequestCounts{}, `{"added":0,"updated":0,"removed":0,"total":0}`},
		{"as pastas sem nada", FolderCounts{}, `{"added":0,"removed":0,"total":0}`},
		{
			"os passos órfãos vazios", OrphanFlowSteps{}, `{"flowId":"","flowName":"","steps":0}`,
		},
	}
	for _, c := range cases {
		if got := toJSON(t, c.v); got != c.want {
			t.Errorf("%s:\n     %s\nquer %s", c.name, got, c.want)
		}
	}
}

func TestSyncRequestDecode(t *testing.T) {
	var req SyncRequest
	raw := `{"key":"k","previousKey":"antes","path":"api/pets.json","content":"doc","create":false}`
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		t.Fatal(err)
	}
	if req.Key != "k" || req.PreviousKey != "antes" || req.Path != "api/pets.json" || req.Content != "doc" ||
		req.Create == nil || *req.Create {
		t.Errorf("pedido = %+v", req)
	}
	var withoutCreate SyncRequest
	if err := json.Unmarshal([]byte(`{"key":"k"}`), &withoutCreate); err != nil || withoutCreate.Create != nil {
		t.Errorf("sem create: %+v, %v", withoutCreate, err)
	}
}
