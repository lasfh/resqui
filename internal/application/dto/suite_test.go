package dto

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
)

func TestSuiteRunPayloadJSON(t *testing.T) {
	const full = `{"folderId":"p1","requestIds":["r2","r1"],"environmentId":"e1","iterations":3,"delayMs":20,` +
		`"data":{"format":"csv","content":"id\n1\n"},"stopOnError":true,"stopOnFailure":true,` +
		`"persistVariables":true,"saveResponses":true,"skipScripts":true}`
	var payload SuiteRunPayload
	dec := json.NewDecoder(bytes.NewReader([]byte(full)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.FolderID != "p1" || !slices.Equal(payload.RequestIDs, []string{"r2", "r1"}) || payload.EnvironmentID != "e1" || payload.DelayMS != 20 {
		t.Errorf("corpo lido = %+v", payload)
	}
	if payload.Iterations == nil || *payload.Iterations != 3 {
		t.Errorf("iterations = %v, quer 3 e presente", payload.Iterations)
	}
	if payload.Data == nil || payload.Data.Format != "csv" || payload.Data.Content != "id\n1\n" {
		t.Errorf("data = %+v", payload.Data)
	}
	if !payload.StopOnError || !payload.StopOnFailure || !payload.PersistVariables || !payload.SaveResponses || !payload.SkipScripts {
		t.Errorf("as marcas não foram todas lidas: %+v", payload)
	}

	var empty SuiteRunPayload
	if err := json.Unmarshal([]byte(`{}`), &empty); err != nil {
		t.Fatal(err)
	}
	if empty.FolderID != "" || empty.RequestIDs != nil || empty.EnvironmentID != "" || empty.Iterations != nil || empty.DelayMS != 0 ||
		empty.Data != nil || empty.StopOnError || empty.StopOnFailure || empty.PersistVariables || empty.SaveResponses || empty.SkipScripts {
		t.Errorf("corpo vazio = %+v", empty)
	}

	b, err := json.Marshal(SuiteRunPayload{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"folderId":"","requestIds":null,"environmentId":"","iterations":null,"delayMs":0,"data":null,`+
		`"stopOnError":false,"stopOnFailure":false,"persistVariables":false,"saveResponses":false,"skipScripts":false}`; got != want {
		t.Errorf("vazio, escrito = %s\n          quer %s", got, want)
	}
	if b, err = json.Marshal(payload); err != nil {
		t.Fatal(err)
	}
	if got := string(b); got != full {
		t.Errorf("cheio, escrito = %s\n          quer %s", got, full)
	}
}

// Garante que a mensagem de tipo inválido exponha o caminho esperado (ex.: "data.format").
func TestSuiteRunPayloadWrongFieldType(t *testing.T) {
	cases := map[string]string{
		`{"data":{"format":1}}`: "json: cannot unmarshal number into Go struct field SuiteRunPayload.data.format of type string",
		`{"iterations":"3"}`:    "json: cannot unmarshal string into Go struct field SuiteRunPayload.iterations of type int",
		`{"requestIds":"r1"}`:   "json: cannot unmarshal string into Go struct field SuiteRunPayload.requestIds of type []string",
	}
	for raw, want := range cases {
		var decoded SuiteRunPayload
		if err := json.Unmarshal([]byte(raw), &decoded); err == nil || err.Error() != want {
			t.Errorf("%s: erro = %v\nquer   %s", raw, err, want)
		}
	}
}
