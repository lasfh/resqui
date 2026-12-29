package dto

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestRunPayloadJSON(t *testing.T) {
	const full = `{"request":{"name":"r","method":"GET","url":"http://x"},"collectionId":"c1","environmentId":"e1",` +
		`"options":{"timeoutSeconds":5},"saveHistory":false,"stream":true,"skipScripts":true}`
	var payload RunPayload
	dec := json.NewDecoder(bytes.NewReader([]byte(full)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Request == nil || payload.Request.Name != "r" || payload.Request.URL != "http://x" {
		t.Errorf("request = %+v", payload.Request)
	}
	if payload.CollectionID != "c1" || payload.EnvironmentID != "e1" || !payload.Stream || !payload.SkipScripts {
		t.Errorf("corpo lido = %+v", payload)
	}
	if payload.SaveHistory == nil || *payload.SaveHistory {
		t.Errorf("saveHistory = %v, quer false e presente", payload.SaveHistory)
	}
	if got, want := string(payload.Options), `{"timeoutSeconds":5}`; got != want {
		t.Errorf("options = %s, quer o texto cru %s", got, want)
	}

	var empty RunPayload
	if err := json.Unmarshal([]byte(`{}`), &empty); err != nil {
		t.Fatal(err)
	}
	if empty.Request != nil || empty.Options != nil || empty.SaveHistory != nil || empty.Stream || empty.SkipScripts {
		t.Errorf("corpo vazio = %+v", empty)
	}

	b, err := json.Marshal(RunPayload{CollectionID: "c1", Stream: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"request":null,"collectionId":"c1","environmentId":"","options":null,"saveHistory":null,"stream":true,"skipScripts":false}`; got != want {
		t.Errorf("escrito = %s\n   quer %s", got, want)
	}
}
