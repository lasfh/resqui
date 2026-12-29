package openai

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	sdk "github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/option"
	"github.com/openai/openai-go/v4/responses"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
)

// Os serviços do SDK são montados diretamente (sem openai.NewClient) porque
// DefaultClientOptions lê OPENAI_BASE_URL, OPENAI_API_KEY, OPENAI_ORG_ID,
// OPENAI_PROJECT_ID e OPENAI_CUSTOM_HEADERS do ambiente do processo.

// sdkCall é o que vale para uma chamada ao SDK, dentro do middleware: a vigia
// de silêncio, o teto do corpo e a chave que nenhuma mensagem pode repetir.
type sdkCall struct {
	// watchdog é a da chamada (aihttp.Watch); nil é sem vigia.
	watchdog *aihttp.Watchdog
	// limit é quanto o corpo de uma resposta de sucesso pode ter no fio.
	limit int64
	// key é a credencial em uso.
	key string
}

// clientOptions são as opções de toda chamada: o cliente HTTP travado do
// aihttp, a base fixa (ou a de teste), a chave e o middleware da chamada. Nada
// de organização, projeto ou cabeçalho extra: só a chave sai, no
// Authorization, e só para esta base.
func (c *Client) clientOptions(call *sdkCall) []option.RequestOption {
	opts := []option.RequestOption{
		option.WithHTTPClient(c.http),
		option.WithBaseURL(c.base()),
		option.WithAPIKey(call.key),
		option.WithMiddleware(call.middleware),
	}
	if strings.HasPrefix(c.base(), "http://") {
		// O SDK recusa mandar a chave por HTTP sem TLS, salvo para loopback
		// com esta opção. Só a base de teste, já conferida em loopback duas
		// vezes (cmd/resqui e New), chega aqui com http. Nesse caso o SDK usa
		// um transporte próprio de loopback, e do nosso valem o
		// CheckRedirect e a vigia.
		opts = append(opts, option.WithUnsafeAllowHTTP())
	}
	return opts
}

// responseService é o serviço da Responses para uma chamada.
func (c *Client) responseService(call *sdkCall) responses.ResponseService {
	return responses.NewResponseService(c.clientOptions(call)...)
}

// modelService é o serviço de /v1/models para uma chamada.
func (c *Client) modelService(call *sdkCall) sdk.ModelService {
	return sdk.NewModelService(c.clientOptions(call)...)
}

// middleware passa por cada tentativa do SDK (ele repete em falha de rede,
// 408, 409, 429 e 5xx). Ele embrulha o corpo da resposta:
//
//   - na de erro, lê até aihttp.MaxErrorBody e troca o corpo por um objeto
//     de erro montado só com o que se aproveita (status, type, code, param e
//     a mensagem já limpa). O SDK lê o corpo de erro inteiro, sem teto, e o
//     guarda no erro junto com a requisição; assim ele guarda só isto;
//   - na de sucesso, põe a vigia de silêncio e o teto do corpo: o leitor de
//     SSE do SDK aceita linhas de até 32 MiB e junta as linhas "data:" de um
//     evento sem limite, e a lista de modelos é lida inteira.
func (call *sdkCall) middleware(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
	res, err := next(req)
	if err != nil || res == nil || res.Body == nil {
		return res, err
	}
	body := res.Body
	if call.watchdog != nil {
		body = call.watchdog.Body(body)
	}
	if res.StatusCode >= 400 {
		res.Body = body
		e := aihttp.ReadError(res, call.key)
		body.Close()
		clean := errorBody(e)
		res.Body = io.NopCloser(bytes.NewReader(clean))
		res.ContentLength = int64(len(clean))
		if billingCodes[e.Code] || e.Type == "insufficient_quota" || refusalCodes[e.Code] {
			// O SDK repete todo 429, e o de cobrança também é 429: "retrying
			// billing, spend, or quota errors won't restore API access"
			// (guia de limites de taxa). A política de uso pede "do not
			// automatically retry". A resposta diz ao SDK para não repetir.
			res.Header.Set("X-Should-Retry", "false")
		}
		return res, nil
	}
	// Uma resposta de sucesso nunca é repetida. O SDK obedece a
	// x-should-retry: true em QUALQUER status, inclusive num 200 cujo corpo
	// ele fecha sem ler: num fluxo, repetir seria mandar de novo um pedido
	// que a OpenAI já está gerando — e cobrando (TestStartedStreamNeverRetries).
	res.Header.Del("X-Should-Retry")
	res.Body = &limitedBody{rc: body, remaining: call.limit, limit: call.limit}
	return res, nil
}

// errorBody é o corpo de erro que o SDK passa a ver: a forma da OpenAI,
// {"error": {message, type, param, code}}, só com campos já limpos.
func errorBody(e aihttp.APIError) []byte {
	obj := map[string]map[string]string{"error": {
		"message": e.Message, "type": e.Type, "param": e.Param, "code": e.Code,
	}}
	b, err := json.Marshal(obj)
	if err != nil {
		return []byte(`{"error":{}}`)
	}
	return b
}

// limitedBody é um corpo que falha com *aihttp.TooLargeError (escopo stream)
// quando passa de limit bytes.
type limitedBody struct {
	rc        io.ReadCloser
	remaining int64
	limit     int64
}

func (c *limitedBody) Read(p []byte) (int, error) {
	if c.remaining <= 0 {
		// Um corpo de exatamente limit bytes ainda é válido: só passa do
		// teto quem tem mais um byte.
		var one [1]byte
		if n, err := c.rc.Read(one[:]); n == 0 {
			return 0, err
		}
		return 0, &aihttp.TooLargeError{Scope: aihttp.ScopeStream, Limit: c.limit}
	}
	if int64(len(p)) > c.remaining {
		p = p[:c.remaining]
	}
	n, err := c.rc.Read(p)
	c.remaining -= int64(n)
	return n, err
}

func (c *limitedBody) Close() error { return c.rc.Close() }
