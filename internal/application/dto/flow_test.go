package dto

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestFlowRunPayloadJSON(t *testing.T) {
	const full = `{"environmentId":"e1","options":{"timeoutSeconds":5},"saveHistory":false,` +
		`"variables":[{"key":"pedidoId","value":"99","enabled":true}],"untilStepId":"p2",` +
		`"request":{"name":"r","method":"GET","url":"http://x"},"skipScripts":true}`
	var payload FlowRunPayload
	dec := json.NewDecoder(bytes.NewReader([]byte(full)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.EnvironmentID != "e1" || payload.UntilStepID != "p2" || !payload.SkipScripts {
		t.Errorf("corpo lido = %+v", payload)
	}
	if got, want := string(payload.Options), `{"timeoutSeconds":5}`; got != want {
		t.Errorf("options = %s, quer o texto cru %s", got, want)
	}
	if payload.SaveHistory == nil || *payload.SaveHistory {
		t.Errorf("saveHistory = %v, quer false e presente", payload.SaveHistory)
	}
	if len(payload.Variables) != 1 || payload.Variables[0] != (shared.KeyValue{Key: "pedidoId", Value: "99", Enabled: true}) {
		t.Errorf("variables = %+v", payload.Variables)
	}
	if payload.Request == nil || payload.Request.Name != "r" || payload.Request.URL != "http://x" {
		t.Errorf("request = %+v", payload.Request)
	}

	var empty FlowRunPayload
	if err := json.Unmarshal([]byte(`{}`), &empty); err != nil {
		t.Fatal(err)
	}
	if empty.EnvironmentID != "" || empty.Options != nil || empty.SaveHistory != nil || empty.Variables != nil ||
		empty.UntilStepID != "" || empty.Request != nil || empty.SkipScripts {
		t.Errorf("corpo vazio = %+v", empty)
	}

	b, err := json.Marshal(FlowRunPayload{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"environmentId":"","options":null,"saveHistory":null,"variables":null,"untilStepId":"","request":null,"skipScripts":false}`; got != want {
		t.Errorf("vazio, escrito = %s\n          quer %s", got, want)
	}
	if b, err = json.Marshal(payload); err != nil {
		t.Fatal(err)
	}
	const filled = `{"environmentId":"e1","options":{"timeoutSeconds":5},"saveHistory":false,"variables":[{"key":"pedidoId","value":"99","enabled":true}],"untilStepId":"p2",`
	if got := string(b); !strings.HasPrefix(got, filled+`"request":{`) || !strings.HasSuffix(got, `,"skipScripts":true}`) {
		t.Errorf("cheio, escrito = %s\n   quer começar por %s e acabar no skipScripts", got, filled)
	}
}
