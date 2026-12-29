package aihttp

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
)

// MaxErrorBody é quanto do corpo de uma resposta de erro se lê. Os erros dos
// três servidores têm algumas centenas de bytes; o teto impede que um
// servidor hostil faça o Resqui ler um corpo sem fim para montar uma
// mensagem que, de todo jeito, sai cortada em MaxMessageRunes.
const MaxErrorBody = 64 << 10

// APIError é o que se aproveita do erro de um servidor de IA. Nunca leva o
// corpo cru: o corpo pode ecoar o pedido (o contexto da coleção) ou a
// credencial, e o que sai daqui vai para a tela e o log. Os clientes
// classificam pelo Status e depois pelo Code (o Type só ajuda: o 401 da
// OpenAI vem como invalid_request_error) e escrevem a mensagem deles, do
// catálogo; Message entra, quando entra, como detalhe.
type APIError struct {
	// Status é o status HTTP; zero no erro que chega no meio de um fluxo
	// (ParseError), cuja resposta já tinha saído com 200.
	Status int
	// Type, Code e Param são os campos do objeto de erro, limpos por CleanID
	// (só os caracteres de um identificador, até 100) e sem os segredos dados.
	// Code numérico vira texto.
	Type  string
	Code  string
	Param string
	// Message é a mensagem do servidor já passada por CleanMessage (sem os
	// segredos dados, sem trecho mascarado de chave, sem controle nem
	// direção, até 300 runas). Vazia quando não houve.
	Message string
	// RequestID é o x-request-id da resposta (a OpenAI manda em todo erro),
	// limpo por CleanID e sem os segredos dados.
	RequestID string
	// NotJSON marca o corpo que não tinha nenhuma das formas de erro (não era
	// JSON, ou era outro JSON): do corpo só se aproveita o status.
	NotJSON bool
}

// ReadError lê o erro de uma resposta HTTP (status fora de 2xx, ou o 200 do
// LM Studio com {"error": …} no lugar da lista): até MaxErrorBody bytes do
// corpo, nas formas de ParseError. secrets são os segredos que a mensagem não
// pode repetir (a chave em uso). Não fecha o corpo; quem abriu fecha.
func ReadError(resp *http.Response, secrets ...string) APIError {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, MaxErrorBody))
	e, ok := ParseError(body, secrets...)
	if !ok {
		e = APIError{NotJSON: true}
	}
	e.Status = resp.StatusCode
	e.RequestID = cleanSecretID(resp.Header.Get("X-Request-Id"), secrets)
	return e
}

// cleanSecretID é CleanID para um campo de identificação que veio de fora (o
// type, o code e o param de um erro, o x-request-id), sem os segredos: os
// clientes põem esses campos no log, e um servidor na porta local que ecoe o
// token num deles não pode levá-lo para lá. A procura vem antes da limpeza —
// CleanID tiraria a "/" ou o "+" de um token e o valor não seria mais
// achado — e depois dela, para o token entremeado de caracteres que ela
// apaga; a marca do segredo não é caractere de identificador e some na
// última passada.
func cleanSecretID(id string, secrets []string) string {
	return CleanID(stripSecrets(CleanID(stripSecrets(id, secrets)), secrets))
}

// ParseError lê um erro nas formas que os servidores de IA mandam, no corpo
// de uma resposta ou nos dados de um evento do fluxo:
//
//   - {"error": "texto"} — o Ollama, e o LM Studio na validação e no 200 de
//     rota desconhecida;
//   - {"error": {"message", "type", "param", "code"}} — a OpenAI, o /v1 dos
//     dois locais, e o "data:" do "event: error" do LM Studio (que repete a
//     mensagem num "message" de fora, usado quando a de dentro falta);
//   - {"type": "error", "message", "code", "param"} — o evento error do
//     Responses da OpenAI, com os campos no topo.
//
// ok é falso quando data não tem nenhuma delas (outro JSON, ou não JSON): é
// um pedaço normal do fluxo, ou um corpo que não se aproveita. secrets são os
// segredos que a mensagem não pode repetir.
func ParseError(data []byte, secrets ...string) (APIError, bool) {
	var env struct {
		Error   json.RawMessage `json:"error"`
		Type    json.RawMessage `json:"type"`
		Message json.RawMessage `json:"message"`
		Code    json.RawMessage `json:"code"`
		Param   json.RawMessage `json:"param"`
	}
	if json.Unmarshal(data, &env) != nil {
		return APIError{}, false
	}
	if raw := bytes.TrimSpace(env.Error); len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
		if text, ok := asString(raw); ok {
			return APIError{Message: CleanMessage(text, secrets...)}, true
		}
		e, ok := ParseErrorObject(raw, secrets...)
		if !ok {
			return APIError{}, false
		}
		if e.Message == "" {
			if text, ok := asString(env.Message); ok {
				e.Message = CleanMessage(text, secrets...)
			}
		}
		return e, true
	}
	if typ, _ := asString(env.Type); typ == "error" {
		msg, _ := asString(env.Message)
		return APIError{
			Code:    cleanSecretID(asID(env.Code), secrets),
			Param:   cleanSecretID(asID(env.Param), secrets),
			Message: CleanMessage(msg, secrets...),
		}, true
	}
	return APIError{}, false
}

// ParseErrorObject lê o objeto de erro em si, {"message", "type", "param",
// "code"}: o de dentro de "error", e também o response.error do evento
// response.failed da OpenAI, que o cliente dela tira do envelope. ok é falso
// quando data não é um objeto JSON.
func ParseErrorObject(data []byte, secrets ...string) (APIError, bool) {
	var obj struct {
		Message json.RawMessage `json:"message"`
		Type    json.RawMessage `json:"type"`
		Param   json.RawMessage `json:"param"`
		Code    json.RawMessage `json:"code"`
	}
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) || json.Unmarshal(data, &obj) != nil {
		return APIError{}, false
	}
	msg, _ := asString(obj.Message)
	return APIError{
		Type:    cleanSecretID(asID(obj.Type), secrets),
		Code:    cleanSecretID(asID(obj.Code), secrets),
		Param:   cleanSecretID(asID(obj.Param), secrets),
		Message: CleanMessage(msg, secrets...),
	}, true
}

// asString devolve o valor JSON quando ele é uma string.
func asString(raw json.RawMessage) (string, bool) {
	var s string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

// asID devolve o valor JSON de um campo de identificação: string como
// está, número como texto (há API que manda o code numérico), o resto vazio.
func asID(raw json.RawMessage) string {
	if s, ok := asString(raw); ok {
		return s
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		if _, err := strconv.ParseFloat(n.String(), 64); err == nil {
			return n.String()
		}
	}
	return ""
}
