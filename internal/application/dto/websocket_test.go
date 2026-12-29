package dto

import (
	"encoding/json"
	"testing"

	"github.com/lasfh/resqui/internal/domain/execution"
)

func TestWSServerFrameJSON(t *testing.T) {
	handshake := execution.Response{WebSocket: true, Status: 101, StatusText: "Switching Protocols",
		Request: execution.ExecutedRequest{Method: "GET", URL: "ws://destino.test/sala"}}
	summary := handshake
	summary.Messages = []execution.WSMessage{
		{Index: 1, Direction: execution.WSSent, Data: "oi", Size: 2, ElapsedMS: 1.5},
		{Index: 2, Direction: execution.WSReceived, Data: "AAEC", Binary: true, Size: 3, ElapsedMS: 2},
	}
	summary.MessageCount, summary.Size, summary.DurationMS = 2, 5, 30
	summary.Close = &execution.WSClose{Code: 1000, Reason: "tchau"}
	rejected := execution.Response{WebSocket: true, Error: "o servidor não aceitou o upgrade",
		Request: execution.ExecutedRequest{Method: "GET", URL: "ws://destino.test/"}}

	const handshakeJSON = `{"status":101,"statusText":"Switching Protocols","headers":null,"body":"","bodyBase64":false,"size":0,"durationMs":0,"contentType":"",` +
		`"webSocket":true,"request":{"method":"GET","url":"ws://destino.test/sala","headers":null}}`
	cases := []struct {
		name string
		v    WSServerFrame
		want string
	}{
		{"a abertura, com a resposta do aperto de mão", WSServerFrame{Type: "open", Response: &handshake}, `{"type":"open","response":` + handshakeJSON + `}`},
		{
			"uma mensagem que foi",
			WSServerFrame{Type: "message", Message: &summary.Messages[0]},
			`{"type":"message","message":{"index":1,"direction":"out","data":"oi","size":2,"elapsedMs":1.5}}`,
		},
		{
			"uma mensagem binária que veio",
			WSServerFrame{Type: "message", Message: &summary.Messages[1]},
			`{"type":"message","message":{"index":2,"direction":"in","data":"AAEC","binary":true,"size":3,"elapsedMs":2}}`,
		},
		{
			"uma mensagem com tudo vazio",
			WSServerFrame{Type: "message", Message: &execution.WSMessage{}},
			`{"type":"message","message":{"index":0,"direction":"","data":"","size":0,"elapsedMs":0}}`,
		},
		{
			"o fim, com o resumo da conversa",
			WSServerFrame{Type: "closed", Response: &summary},
			`{"type":"closed","response":{"status":101,"statusText":"Switching Protocols","headers":null,"body":"","bodyBase64":false,"size":5,"durationMs":30,"contentType":"",` +
				`"webSocket":true,"messages":[{"index":1,"direction":"out","data":"oi","size":2,"elapsedMs":1.5},{"index":2,"direction":"in","data":"AAEC","binary":true,"size":3,"elapsedMs":2}],` +
				`"messageCount":2,"close":{"code":1000,"reason":"tchau"},"request":{"method":"GET","url":"ws://destino.test/sala","headers":null}}}`,
		},
		{
			"o fim de uma sessão sem mensagens",
			WSServerFrame{Type: "closed", Response: &execution.Response{WebSocket: true, Status: 101, Close: &execution.WSClose{Code: 1006}}},
			`{"type":"closed","response":{"status":101,"statusText":"","headers":null,"body":"","bodyBase64":false,"size":0,"durationMs":0,"contentType":"",` +
				`"webSocket":true,"close":{"code":1006},"request":{"method":"","url":"","headers":null}}}`,
		},
		{"um erro, só com o texto", WSServerFrame{Type: "error", Error: "informe a requisição a conectar"}, `{"type":"error","error":"informe a requisição a conectar"}`},
		{
			"o erro de abertura, com a resposta que o destino deu",
			WSServerFrame{Type: "error", Error: rejected.Error, Response: &rejected},
			`{"type":"error","response":{"status":0,"statusText":"","headers":null,"body":"","bodyBase64":false,"size":0,"durationMs":0,"contentType":"",` +
				`"webSocket":true,"request":{"method":"GET","url":"ws://destino.test/","headers":null},"error":"o servidor não aceitou o upgrade"},"error":"o servidor não aceitou o upgrade"}`,
		},
		{
			"a mensagem sem nada",
			WSServerFrame{},
			`{"type":""}`,
		},
		{"o erro sem texto some", WSServerFrame{Type: "error"}, `{"type":"error"}`},
	}
	for _, c := range cases {
		if got := toJSON(t, c.v); got != c.want {
			t.Errorf("%s:\n     %s\nquer %s", c.name, got, c.want)
		}
	}
}

func TestWSClientFrameJSON(t *testing.T) {
	const full = `{"type":"start","request":{"name":"sala","method":"GET","url":"ws://destino.test"},"collectionId":"c1","environmentId":"e1",` +
		`"saveHistory":false,"data":"AAEC","binary":true,"code":4000,"reason":"tchau"}`
	var frame WSClientFrame
	if err := json.Unmarshal([]byte(full), &frame); err != nil {
		t.Fatal(err)
	}
	if frame.Type != "start" || frame.Request == nil || frame.Request.Name != "sala" || frame.Request.URL != "ws://destino.test" {
		t.Errorf("start lido = %+v (requisição %+v)", frame, frame.Request)
	}
	if frame.CollectionID != "c1" || frame.EnvironmentID != "e1" {
		t.Errorf("coleção e ambiente = %q e %q", frame.CollectionID, frame.EnvironmentID)
	}
	if frame.SaveHistory == nil || *frame.SaveHistory {
		t.Errorf("saveHistory = %v, quer false e presente", frame.SaveHistory)
	}
	if frame.Data != "AAEC" || !frame.Binary || frame.Code != 4000 || frame.Reason != "tchau" {
		t.Errorf("send e close lidos = %+v", frame)
	}

	var empty WSClientFrame
	if err := json.Unmarshal([]byte(`{"type":"send"}`), &empty); err != nil {
		t.Fatal(err)
	}
	if empty.Type != "send" || empty.Request != nil || empty.SaveHistory != nil || empty.Data != "" || empty.Binary || empty.Code != 0 {
		t.Errorf("mensagem só com o tipo = %+v", empty)
	}

	b, err := json.Marshal(WSClientFrame{Type: "close", Code: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"type":"close","request":null,"collectionId":"","environmentId":"","saveHistory":null,"data":"","binary":false,"code":1000,"reason":""}`; got != want {
		t.Errorf("escrito = %s\n   quer %s", got, want)
	}
}
