package aihttp

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// errorResponse monta a resposta HTTP de um servidor falso com o corpo dado.
func errorResponse(t *testing.T, status int, body string, headers map[string]string) *http.Response {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	c := NewRemoteClient(Options{})
	t.Cleanup(c.CloseIdleConnections)
	resp, err := c.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestReadErrorServerFormats(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		headers map[string]string
		want    APIError
	}{
		{
			// Formato de erro em texto (Ollama).
			name: "texto", status: 404,
			body: `{"error":"model 'qwen9:1b' not found"}`,
			want: APIError{Status: 404, Message: "model 'qwen9:1b' not found"},
		},
		{
			// Formato 401 da OpenAI, que ecoa parte da chave mascarada.
			name: "objeto", status: 401,
			body:    `{"error":{"message":"Incorrect API key provided: sk-inval********este. You can find your API key at https://platform.openai.com/account/api-keys.","type":"invalid_request_error","param":null,"code":"invalid_api_key"}}`,
			headers: map[string]string{"X-Request-Id": "2a41f0c0-da43-4d75-8a74-0fb65db0b670 <b>x</b>"},
			want: APIError{Status: 401, Type: "invalid_request_error", Code: "invalid_api_key",
				Message:   "Incorrect API key provided: •••. You can find your API key at https://platform.openai.com/account/api-keys.",
				RequestID: "2a41f0c0-da43-4d75-8a74-0fb65db0b670bxb"},
		},
		{
			// Formato de erro em objeto com param (LM Studio).
			name: "objeto com param", status: 400,
			body: `{"error":{"message":"No models loaded. Please load a model in the developer page or use the 'lms load' command.","type":"invalid_request_error","param":"model","code":null}}`,
			want: APIError{Status: 400, Type: "invalid_request_error", Param: "model",
				Message: "No models loaded. Please load a model in the developer page or use the 'lms load' command."},
		},
		{
			name: "code numérico", status: 429,
			body: `{"error":{"message":"devagar","type":"rate_limit_error","code":1234}}`,
			want: APIError{Status: 429, Type: "rate_limit_error", Code: "1234", Message: "devagar"},
		},
		{
			// Um proxy no caminho, com página HTML que ecoa o pedido.
			name: "não JSON", status: 502,
			body: "<html><body>Bad gateway: collection_context com segredo inventado</body></html>",
			want: APIError{Status: 502, NotJSON: true},
		},
		{
			name: "outro JSON", status: 500,
			body: `{"detalhe":"collection_context inventado"}`,
			want: APIError{Status: 500, NotJSON: true},
		},
		{
			name: "error nulo", status: 500,
			body: `{"error":null}`,
			want: APIError{Status: 500, NotJSON: true},
		},
		{
			name: "vazio", status: 503,
			want: APIError{Status: 503, NotJSON: true},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ReadError(errorResponse(t, c.status, c.body, c.headers), "sk-invalida-de-teste")
			if got != c.want {
				t.Errorf("ReadError =\n %#v\nqueria\n %#v", got, c.want)
			}
		})
	}
}

// countingTestReader conta o que foi lido dele.
type countingTestReader struct {
	r io.Reader
	n int
}

func (l *countingTestReader) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	l.n += n
	return n, err
}

func TestReadErrorCappedAt64KiB(t *testing.T) {
	large := `{"error":"` + strings.Repeat("x", 1<<20) + `"}`
	body := &countingTestReader{r: strings.NewReader(large)}
	resp := &http.Response{StatusCode: 400, Body: io.NopCloser(body), Header: http.Header{}}
	got := ReadError(resp)
	if body.n > MaxErrorBody {
		t.Errorf("leu %d bytes do corpo de erro", body.n)
	}
	// Cortado no meio, o JSON não fecha: não se aproveita nada.
	if !got.NotJSON || got.Message != "" || got.Status != 400 {
		t.Errorf("ReadError = %+v", got)
	}
	// Uma mensagem grande que cabe nos 64 KiB sai cortada em 300 runas.
	medium := `{"error":{"message":"` + strings.Repeat("y", 10000) + `"}}`
	got = ReadError(&http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(medium)), Header: http.Header{}})
	if n := len([]rune(got.Message)); n != MaxMessageRunes+1 || !strings.HasSuffix(got.Message, "…") {
		t.Errorf("mensagem com %d runas", n)
	}
}

func TestParseErrorInStream(t *testing.T) {
	cases := []struct {
		name string
		data string
		want APIError
	}{
		{
			// O evento error do Responses da OpenAI, com os campos no topo.
			name: "evento error da OpenAI",
			data: `{"type":"error","code":"rate_limit_exceeded","message":"Rate limit reached","param":null,"sequence_number":3}`,
			want: APIError{Code: "rate_limit_exceeded", Message: "Rate limit reached"},
		},
		{
			// O /v1 do Ollama, com o llama-server morto no meio (medido).
			name: "data com error objeto",
			data: `{"error":{"message":"an error was encountered while running the model: unexpected EOF","type":"api_error","param":null,"code":null}}`,
			want: APIError{Type: "api_error", Message: "an error was encountered while running the model: unexpected EOF"},
		},
		{
			// O LM Studio repete a mensagem fora do objeto; vale quando a de
			// dentro falta.
			name: "mensagem de fora",
			data: `{"error":{"code":"x"},"message":"janela pequena"}`,
			want: APIError{Code: "x", Message: "janela pequena"},
		},
	}
	for _, c := range cases {
		got, ok := ParseError([]byte(c.data))
		if !ok || got != c.want {
			t.Errorf("%s: ParseError = %#v, %v; queria %#v", c.name, got, ok, c.want)
		}
	}
	normal := []string{
		`{"type":"response.output_text.delta","delta":"Hi","sequence_number":4}`,
		`{"model":"qwen3:0.6b","message":{"role":"assistant","content":"Hi"},"done":false}`,
		`{"id":"chatcmpl-1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"a"}}]}`,
		`{"choices":[],"usage":{"prompt_tokens":25}}`,
		`[DONE]`,
		`não é JSON`,
		`{"error":{}`,
		`{"error":42}`,
		`{"type":"error"`,
	}
	for _, d := range normal {
		if got, ok := ParseError([]byte(d)); ok {
			t.Errorf("ParseError(%q) = %#v: um pedaço normal foi lido como erro", d, got)
		}
	}
	// O response.error do response.failed, que o cliente tira do envelope.
	got, ok := ParseErrorObject([]byte(`{"code":"server_error","message":"falhou"}`))
	if !ok || got.Code != "server_error" || got.Message != "falhou" {
		t.Errorf("ParseErrorObject = %#v, %v", got, ok)
	}
	if _, ok := ParseErrorObject([]byte(`"texto"`)); ok {
		t.Error("ParseErrorObject aceitou uma string")
	}
}

// Os campos de identificação de um erro (type, code, param e o x-request-id)
// vão para o log dos clientes: um servidor na porta local que ecoe o token
// num deles — inteiro, com "/" (que CleanID tiraria) ou entremeado de
// caracteres invisíveis — não o leva para lá.
func TestSecretRedactedFromIDFields(t *testing.T) {
	const token = "lmtok-inventado-1234567890"
	const withSlash = "tok/inventado+com=sinais/123"
	for _, body := range []string{
		`{"error":{"message":"x","type":"` + token + `","code":"c","param":"p"}}`,
		`{"error":{"message":"x","type":"t","code":"` + token + `","param":"p"}}`,
		`{"error":{"message":"x","type":"t","code":"c","param":"prefixo_` + token + `"}}`,
		`{"error":{"message":"x","code":"` + withSlash + `"}}`,
		`{"error":{"message":"x","code":"lmtok-inven​tado-1234567890"}}`,
		`{"type":"error","message":"x","code":"` + token + `","param":"` + withSlash + `"}`,
	} {
		e, ok := ParseError([]byte(body), token, withSlash)
		if !ok {
			t.Fatalf("%s: não foi lido como erro", body)
		}
		all := e.Type + " " + e.Code + " " + e.Param
		if strings.Contains(all, "inventado") || strings.Contains(all, "1234567890") {
			t.Errorf("%s: o segredo passou num campo de identificação: %#v", body, e)
		}
	}
	e := ReadError(errorResponse(t, 401, `{"error":"x"}`, map[string]string{"X-Request-Id": "req_" + token}), token)
	if strings.Contains(e.RequestID, "inventado") || e.RequestID != "req_" {
		t.Errorf("o segredo passou no request id: %#v", e)
	}
	// Sem segredo nenhum no campo, nada muda.
	e, _ = ParseError([]byte(`{"error":{"message":"x","type":"invalid_request_error","code":"invalid_api_key","param":"model"}}`), token)
	if e.Type != "invalid_request_error" || e.Code != "invalid_api_key" || e.Param != "model" {
		t.Errorf("campos comuns mudaram: %#v", e)
	}
}
