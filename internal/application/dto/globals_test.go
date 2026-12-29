package dto

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestGlobalsPayloadDecode(t *testing.T) {
	var payload GlobalsPayload
	if err := json.Unmarshal([]byte(`{"variables":[{"key":"a","value":"1","enabled":true,"secret":true},{"key":"b"}],"updatedAt":"2020-01-02T03:04:05Z"}`), &payload); err != nil {
		t.Fatal(err)
	}
	want := []shared.KeyValue{{Key: "a", Value: "1", Enabled: true, Secret: true}, {Key: "b"}}
	if len(payload.Variables) != 2 || payload.Variables[0] != want[0] || payload.Variables[1] != want[1] {
		t.Errorf("variáveis lidas = %+v, quer %+v", payload.Variables, want)
	}
	if !payload.UpdatedAt.Equal(time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Errorf("data lida = %v", payload.UpdatedAt)
	}

	payload = GlobalsPayload{}
	if err := json.Unmarshal([]byte(`{"variables":null,"updatedAt":""}`), &payload); err != nil || payload.Variables != nil || !payload.UpdatedAt.IsZero() {
		t.Errorf("corpo em branco = %+v, %v", payload, err)
	}

	for _, unknown := range []string{`{"name":"x"}`, `{"variables":[],"id":1}`, `{"variables":[{"key":"a","valor":"1"}]}`} {
		dec := json.NewDecoder(bytes.NewReader([]byte(unknown)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&GlobalsPayload{}); err == nil {
			t.Errorf("%s foi aceito: o corpo só tem variables e updatedAt", unknown)
		}
	}
}

func TestGlobalsPayloadJSON(t *testing.T) {
	cases := []struct {
		name string
		v    GlobalsPayload
		want string
	}{
		{"sem nada", GlobalsPayload{}, `{"variables":null,"updatedAt":""}`},
		{
			"com a lista e a data",
			GlobalsPayload{
				Variables: []shared.KeyValue{{Key: "a", Value: "1", Enabled: true}},
				UpdatedAt: shared.NewTimestamp(time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)),
			},
			`{"variables":[{"key":"a","value":"1","enabled":true}],"updatedAt":"2020-01-02T03:04:05Z"}`,
		},
	}
	for _, c := range cases {
		if got := toJSON(t, c.v); got != c.want {
			t.Errorf("%s:\n     %s\nquer %s", c.name, got, c.want)
		}
	}
}
