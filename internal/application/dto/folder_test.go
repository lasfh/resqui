package dto

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestMoveRequestBodyJSON(t *testing.T) {
	decode := func(raw string) (MoveRequestBody, error) {
		var body MoveRequestBody
		dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
		dec.DisallowUnknownFields()
		err := dec.Decode(&body)
		return body, err
	}

	body, err := decode(`{"parentId":"p1","position":3}`)
	if err != nil || body.ParentID == nil || *body.ParentID != "p1" || body.Position != 3 {
		t.Errorf("corpo completo = %+v, %v", body, err)
	}
	for _, root := range []string{`{}`, `{"parentId":null}`, `{"position":0}`} {
		if body, err := decode(root); err != nil || body.ParentID != nil || body.Position != 0 {
			t.Errorf("%s = %+v, %v; quer a raiz, na posição zero", root, body, err)
		}
	}
	if body, err := decode(`{"parentId":"","position":-2}`); err != nil || body.ParentID == nil || *body.ParentID != "" || body.Position != -2 {
		t.Errorf("o id vazio e a posição negativa = %+v, %v; quer os dois como vieram", body, err)
	}
	if _, err := decode(`{"folderId":"p1"}`); err == nil {
		t.Error("folderId foi aceito no corpo de mover")
	}

	encoded := []struct {
		body MoveRequestBody
		want string
	}{
		{MoveRequestBody{}, `{"parentId":null,"position":0}`},
		{MoveRequestBody{ParentID: new("p1"), Position: 3}, `{"parentId":"p1","position":3}`},
		{MoveRequestBody{ParentID: new("")}, `{"parentId":"","position":0}`},
	}
	for _, c := range encoded {
		b, err := json.Marshal(c.body)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(b); got != c.want {
			t.Errorf("escrito = %s, quer %s", got, c.want)
		}
	}
}
