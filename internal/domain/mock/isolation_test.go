package mock

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func TestMockTryStreamValidate(t *testing.T) {
	large := strings.Repeat("x", MaxMockStreamMessageBytes)
	binLarge := base64.StdEncoding.EncodeToString(make([]byte, MaxMockStreamMessageBytes))
	binTooBig := base64.StdEncoding.EncodeToString(make([]byte, MaxMockStreamMessageBytes+1))
	tooMany := make([]MockTryInput, MaxMockTryStreamInputs+1)
	for i := range tooMany {
		tooMany[i] = MockTryInput{Text: new("oi")}
	}

	cases := []struct {
		name   string
		stream MockTryStream
		ok     bool
	}{
		{"vazio", MockTryStream{}, true},
		{"texto, binário e fechamento", MockTryStream{Inputs: []MockTryInput{
			{AtMS: 500, Text: new("oi")},
			{AtMS: 1000, Base64: new("AAEC")},
			{AtMS: 1500, Close: new(1000)},
		}}, true},
		{"mensagem vazia é mensagem", MockTryStream{Inputs: []MockTryInput{{Text: new("")}}}, true},
		{"fora de ordem", MockTryStream{Inputs: []MockTryInput{{AtMS: 900, Text: new("b")}, {AtMS: 100, Text: new("a")}}}, true},
		{"nenhuma forma", MockTryStream{Inputs: []MockTryInput{{AtMS: 1}}}, false},
		{"duas formas", MockTryStream{Inputs: []MockTryInput{{Text: new("a"), Close: new(1000)}}}, false},
		{"instante negativo", MockTryStream{Inputs: []MockTryInput{{AtMS: -1, Text: new("a")}}}, false},
		{"no horizonte padrão", MockTryStream{Inputs: []MockTryInput{{AtMS: MockTryStreamDefaultHorizonMS, Text: new("a")}}}, true},
		{"depois do horizonte padrão", MockTryStream{Inputs: []MockTryInput{{AtMS: MockTryStreamDefaultHorizonMS + 1, Text: new("a")}}}, false},
		{"depois do horizonte dado", MockTryStream{HorizonMS: 5000, Inputs: []MockTryInput{{AtMS: 5001, Text: new("a")}}}, false},
		{"horizonte mínimo", MockTryStream{HorizonMS: MinMockTryStreamHorizonMS}, true},
		{"horizonte máximo", MockTryStream{HorizonMS: MaxMockTryStreamHorizonMS}, true},
		{"horizonte curto demais", MockTryStream{HorizonMS: MinMockTryStreamHorizonMS - 1}, false},
		{"horizonte longo demais", MockTryStream{HorizonMS: MaxMockTryStreamHorizonMS + 1}, false},
		{"horizonte negativo", MockTryStream{HorizonMS: -1}, false},
		{"entradas no teto", MockTryStream{Inputs: tooMany[:MaxMockTryStreamInputs]}, true},
		{"entradas demais", MockTryStream{Inputs: tooMany}, false},
		{"texto no teto", MockTryStream{Inputs: []MockTryInput{{Text: &large}}}, true},
		{"texto acima do teto", MockTryStream{Inputs: []MockTryInput{{Text: new(large + "x")}}}, false},
		{"binário no teto", MockTryStream{Inputs: []MockTryInput{{Base64: &binLarge}}}, true},
		{"binário acima do teto", MockTryStream{Inputs: []MockTryInput{{Base64: &binTooBig}}}, false},
		{"base64 inválido", MockTryStream{Inputs: []MockTryInput{{Base64: new("não é base64")}}}, false},
		{"fechamento 1001", MockTryStream{Inputs: []MockTryInput{{Close: new(1001)}}}, true},
		{"fechamento 4999", MockTryStream{Inputs: []MockTryInput{{Close: new(4999)}}}, true},
		{"fechamento 1005 é da pilha", MockTryStream{Inputs: []MockTryInput{{Close: new(1005)}}}, false},
		{"fechamento 0", MockTryStream{Inputs: []MockTryInput{{Close: new(0)}}}, false},
	}
	for _, c := range cases {
		if err := c.stream.Validate(); (err == nil) != c.ok {
			t.Errorf("%s: Validate = %v, quer ok=%v", c.name, err, c.ok)
		}
	}
}

func TestMockTryRequestValidatesStream(t *testing.T) {
	r := MockTryRequest{Code: "function handle(){}", Stream: &MockTryStream{HorizonMS: 1}}
	if r.Validate() == nil {
		t.Error("roteiro inválido passou pelo Validate do pedido")
	}
	r.Stream = &MockTryStream{}
	if err := r.Validate(); err != nil {
		t.Errorf("roteiro vazio recusado: %v", err)
	}
	// O corpo que chega à rota é lido com DisallowUnknownFields: o campo
	// stream tem de existir com este nome.
	var decoded MockTryRequest
	dec := json.NewDecoder(strings.NewReader(`{"code":"x","stream":{"inputs":[{"atMs":500,"text":"oi"},{"atMs":600,"close":1000}],"horizonMs":5000}}`))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&decoded); err != nil {
		t.Fatalf("decodificar: %v", err)
	}
	if decoded.Stream == nil || len(decoded.Stream.Inputs) != 2 || *decoded.Stream.Inputs[0].Text != "oi" || *decoded.Stream.Inputs[1].Close != 1000 || decoded.Stream.Horizon() != 5000 {
		t.Errorf("roteiro lido = %+v", decoded.Stream)
	}
}

func TestMockCloseCodeAllowed(t *testing.T) {
	for c := range 5100 {
		want := (c >= 1000 && c <= 1003) || (c >= 1007 && c <= 1014) || (c >= 3000 && c <= 4999)
		if MockCloseCodeAllowed(c) != want {
			t.Errorf("MockCloseCodeAllowed(%d) = %v", c, !want)
		}
	}
}

func TestMockIsolationDetailSanitizesInput(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"  10.1.2.3  ", "10.1.2.3"},
		{"No such image: x\nsegunda linha", "No such image: x"},
		{"\x1b[31mvermelho\x1b[0m", "[31mvermelho[0m"},
		{"a\tb\x00c", "abc"},
		{"inválido \xff aqui", "inválido  aqui"},
		{strings.Repeat("é", MaxMockIsolationDetailRunes+10), strings.Repeat("é", MaxMockIsolationDetailRunes)},
	}
	for _, c := range cases {
		if got := MockIsolationDetail(c.in); got != c.want {
			t.Errorf("MockIsolationDetail(%q) = %q, quer %q", c.in, got, c.want)
		}
	}
}

func TestStateAndTryJSONShapes(t *testing.T) {
	b, _ := json.Marshal(MockState{Running: true, State: "{}", Bytes: 2, Sandbox: MockSandboxSeatbelt})
	if string(b) != `{"running":true,"state":"{}","bytes":2,"sandbox":"seatbelt"}` {
		t.Errorf("MockState = %s", b)
	}
	// Um resultado de teste sem fluxo sai como antes (Type é de quem roda).
	b, _ = json.Marshal(MockTryResult{})
	if string(b) != `{"response":null,"error":null,"logs":null,"durationMs":0}` {
		t.Errorf("MockTryResult vazio = %s", b)
	}
}
