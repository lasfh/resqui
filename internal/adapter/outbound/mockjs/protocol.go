package mockjs

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"
)

// O protocolo entre o supervisor (o pai, no processo do Resqui) e o
// trabalhador: uma linha JSON por mensagem, nos dois sentidos, sempre um
// pedido e a resposta dele por vez. Os nomes dos campos são o contrato entre
// duas versões do mesmo binário — e o aperto de mão com ProtocolVersion e a
// versão do binário, junto da identidade do executável conferida antes de
// cada subida (executable.go), é o que impede um binário trocado no meio de
// uma atualização de falar com o pai errado.
//
//	trabalhador → {"t":"ola","proto":2,"versao":"1.2","isolamento":{…}}
//	pai → {"t":"carregar","id":1,"fontes":[{"id","codigo"}],"estado":"<json>"}
//	      ← {"t":"carregado","id":1,"erros":[{"id","tipo","mensagem","linha","coluna"}]}
//	pai → {"t":"chamar","id":2,"mock":"<id>","req":"<texto JSON>","con":7}
//	      ← {"t":"resposta","id":2,"res":{…},"acoes":[…],"logs":[…]}
//	        ou {…,"fluxo":{"tipo","headers","protocolo"},…}
//	        ou {…,"pendente":true,…} ou {…,"erro":{…}}
//	pai → {"t":"eventos","id":3,"eventos":[{"e":"tempo","tid":1},…]}
//	      ← {"t":"feito","id":3,"acoes":[…],"logs":[…],"adiados":0}
//	pai → {"t":"estado","id":4}   ← {"t":"estado","id":4,"json":"…"}
//	pai → {"t":"conferir","id":5,"codigos":["…"]}
//	      ← {"t":"conferido","id":5,"erros":[{"indice","mensagem","linha","coluna"}]}
//
// O protocolo 2 trouxe SSE e WebSocket mantendo a regra de ouro: só o pai
// inicia conversas, e o trabalhador devolve ações enquanto recebe eventos em
// lotes por stdin/stdout. Textos que os escapes JSON inchariam vão em base64
// num campo irmão com sufixo 64 (useBase64), garantindo que a linha respeite
// os tetos em bytes UTF-8.
//
// Tudo o que vem do trabalhador é entrada não confiável e revalidado no pai.

// ProtocolVersion é conferida no aperto de mão junto da versão do binário:
// o protocolo 2 inclui fluxos (eventos, ações e con).
const ProtocolVersion = 2

// Tipos de mensagem.
const (
	msgHello    = "ola"
	msgLoad     = "carregar"
	msgLoaded   = "carregado"
	msgCall     = "chamar"
	msgResponse = "resposta"
	msgState    = "estado"
	msgCheck    = "conferir"
	msgChecked  = "conferido"
	// Protocol 2: um lote de eventos das conexões longas e dos
	// temporizadores, e a resposta a ele, com as ações.
	msgEvents = "eventos"
	msgDone   = "feito"
)

// Ações que o trabalhador devolve (acao.A), e eventos que o pai entrega
// (parentEvent.E). A lista é fechada: uma ação de outro tipo é de um
// trabalhador adulterado, que o pai mata.
const (
	actionSend    = "enviar"     // WebSocket: texto ou binário
	actionEvent   = "evento"     // SSE: event, data, id, retry
	actionComment = "comentario" // SSE: linha ": texto"
	actionClose   = "fechar"     // fecha a conexão (código e motivo no WebSocket)
	actionArm     = "armar"      // arma o temporizador tid em ms (rep: setInterval) para o dono
	actionDisarm  = "desarmar"   // desarma o temporizador tid
	actionRespond = "responder"  // a resposta de um handle async que estava pendente

	eventTimer  = "tempo"  // o temporizador tid venceu
	eventMsg    = "msg"    // mensagem do cliente WebSocket (texto ou bin)
	eventClosed = "fechou" // o cliente saiu, o pai fechou a conexão ou o pedido pendente desistiu
)

// Tipos de erro que o trabalhador devolve. O pai os traduz para
// mock.MockCodeError, com a mensagem no idioma do pedido.
const (
	// errKindJS é uma exceção do código (a mensagem é a do JavaScript, em
	// inglês, como a do V8).
	errKindJS = "js"
	// errKindSyntax é o código que não compila.
	errKindSyntax = "sintaxe"
	// errKindTimeout é o Interrupt do prazo.
	errKindTimeout = "prazo"
	// errKindResponse é uma resposta que o prelúdio recusou; Code diz o
	// motivo (ver motivoDeResposta).
	errKindResponse = "resposta"
	// errKindPending é a promessa de um handle async que não se resolveu
	// sem que o handle tenha armado um temporizador: nada mais vai
	// resolvê-la.
	errKindPending = "pendente"
	// errKindNoHandle é o código que não define a função handle.
	errKindNoHandle = "sem-handle"
	// errKindNoMock é o pedido de um mock que não está no programa carregado.
	errKindNoMock = "sem-mock"
	// errKindState é o estado que não carrega (o inicial, sem Code) ou que
	// não cabe no instantâneo (o atual: grande demais ou não serializável,
	// com o Code que diz qual).
	errKindState = "estado"
	// errKindInternal é um pânico do interpretador; o trabalhador responde e
	// sai, porque o runtime pode ter ficado inconsistente.
	errKindInternal = "interno"
)

// syntaxCodeEOF é o Code de um erro de sintaxe (errKindSyntax) que só
// apareceu no embrulho: o código terminou antes de fechar uma construção. A
// posição já é a do fim do código; a mensagem é do pai, no idioma do pedido.
const syntaxCodeEOF = "fim"

// Codigos de um erro do estado (errKindState). Sem Code, é o estado inicial
// que não carregou; com um destes, é o instantâneo do estado atual.
const (
	// stateCodeUnserializable: o JSON.stringify do estado atual lançou (um
	// BigInt, um toJSON que lança).
	stateCodeUnserializable = "nao-serializa"
	// stateCodeTooLarge: o estado atual passa do teto de maxStateBytes ou de
	// maxDepth.
	stateCodeTooLarge = "grande"
)

// Motivos de uma resposta recusada (errKindResponse), escritos pelo prelúdio.
const (
	rejectObject = "objeto"
	rejectStatus = "status"
	rejectHeader = "cabecalho"
	rejectBody   = "corpo"
	rejectDelay  = "atraso"
	// rejectLateStream: o handle async devolveu ctx.sse ou ctx.websocket
	// depois de um await, quando o pai já tratava o pedido como uma
	// resposta comum que espera.
	rejectLateStream = "fluxo-tardio"
)

// acao é o que o trabalhador pede ao pai numa resposta a chamar ou eventos.
// O pai revalida existência/posse da conexão, tamanhos e códigos.
type action struct {
	A   string `json:"a"`
	Con uint64 `json:"con,omitempty"`
	// enviar (texto, ou bin em base64), comentario (texto)
	Message *string `json:"texto,omitempty"`
	Bin     string  `json:"bin,omitempty"`
	// evento (SSE)
	Event string  `json:"event,omitempty"`
	Data  *string `json:"data,omitempty"`
	IDSSE *string `json:"id,omitempty"`
	Retry *int    `json:"retry,omitempty"`
	// fechar. Interrompido marca callback que passou do prazo para que o pai
	// escreva o motivo no idioma da conexão.
	Code         int    `json:"codigo,omitempty"`
	Reason       string `json:"motivo,omitempty"`
	Interrompido bool   `json:"interrompido,omitempty"`
	// armar, desarmar
	Tid  uint64 `json:"tid,omitempty"`
	Ms   int    `json:"ms,omitempty"`
	Rep  bool   `json:"rep,omitempty"`
	Dono uint64 `json:"dono,omitempty"`
	// responder
	Res   *handlerOutput `json:"res,omitempty"`
	Error *workerError   `json:"erro,omitempty"`
}

// parentEvent é um evento de conexão ou de temporizador, entregue em lote.
type parentEvent struct {
	E       string  `json:"e"`
	Con     uint64  `json:"con,omitempty"`
	Tid     uint64  `json:"tid,omitempty"`
	Message *string `json:"texto,omitempty"`
	Bin     string  `json:"bin,omitempty"`
	Code    int     `json:"codigo,omitempty"`
	Reason  string  `json:"motivo,omitempty"`
}

// streamOutput é a abertura de um fluxo: o handle devolveu ctx.sse ou
// ctx.websocket.
type streamOutput struct {
	Kind     string      `json:"tipo"`
	Headers  [][2]string `json:"headers"`
	Protocol string      `json:"protocolo"`
}

// parentMessage é tudo o que o pai manda. Cada tipo usa uma parte.
type parentMessage struct {
	T  string `json:"t"`
	ID uint64 `json:"id"`
	// carregar
	Sources []programSource `json:"fontes,omitempty"`
	Estado  string          `json:"estado,omitempty"`
	// chamar; Con é a identidade que o pai deu ao pedido — e à conexão, se
	// o handle abrir um fluxo. Alocada pelo pai, por coleção, crescente e
	// nunca reaproveitada: o trabalhador não escolhe identidades.
	Mock string `json:"mock,omitempty"`
	Req  string `json:"req,omitempty"`
	Con  uint64 `json:"con,omitempty"`
	// eventos
	Eventos []parentEvent `json:"eventos,omitempty"`
	// conferir
	Codigos []string `json:"codigos,omitempty"`
}

// programSource é o código de um mock, como o trabalhador o carrega.
type programSource struct {
	ID   string `json:"id"`
	Code string `json:"codigo"`
}

// workerMessage é tudo o que o trabalhador manda.
type workerMessage struct {
	T  string `json:"t"`
	ID uint64 `json:"id"`
	// ola: versão do protocolo e do binário.
	Proto  int    `json:"proto,omitempty"`
	Versao string `json:"versao,omitempty"`
	// carregado, conferido
	Erros []workerError `json:"erros,omitempty"`
	// resposta
	Res   *handlerOutput `json:"res,omitempty"`
	Error *workerError   `json:"erro,omitempty"`
	Logs  []string       `json:"logs,omitempty"`
	// estado
	JSON string `json:"json,omitempty"`
	// resposta (fluxo ou pendente) e feito
	Stream   *streamOutput `json:"fluxo,omitempty"`
	Pendente bool          `json:"pendente,omitempty"`
	Acoes    []action      `json:"acoes,omitempty"`
	// feito: quantos eventos do fim do lote não rodaram (o prazo do lote
	// acabou, ou o que a conversa juntou chegou ao limiar); o pai os devolve
	// à frente da fila. Podem ser todos: os onClose que esperavam rodam antes
	// dos eventos, e podem encher a conversa.
	Adiados int `json:"adiados,omitempty"`
	// Descartados conta temporizadores descartados porque o handle já
	// respondeu. Mais sinaliza trabalho pendente (respostas ou onClose) para o
	// próximo lote.
	Descartados int  `json:"descartados,omitempty"`
	Mais        bool `json:"mais,omitempty"`
	// SemCabecalhos conta headers de fluxo omitidos por falta de espaço na
	// linha (responseLine), para o pai registrar no log.
	SemCabecalhos int `json:"semCabecalhos,omitempty"`
}

// workerError é um erro de carga, de conferência ou de chamada. ID é o
// do mock (carregado), Indice o do código (conferido). Linha e Coluna são as
// do editor da tela, no código como a pessoa o escreveu (editorPosition):
// linhas por "\r\n", "\r" ou "\n" e coluna em unidades UTF-16, a partir
// de 1; 0 é posição desconhecida.
type workerError struct {
	ID       string `json:"id,omitempty"`
	Indice   int    `json:"indice,omitempty"`
	Kind     string `json:"tipo"`
	Code     string `json:"codigo,omitempty"`
	Valor    string `json:"valor,omitempty"`
	Mensagem string `json:"mensagem,omitempty"`
	Linha    int    `json:"linha,omitempty"`
	Coluna   int    `json:"coluna,omitempty"`
}

// handlerOutput é a resposta normalizada pelo prelúdio. Corpo diz se
// há corpo (body undefined é sem corpo); JSON, se ele saiu de JSON.stringify
// (e então o Content-Type padrão é application/json).
type handlerOutput struct {
	Status  int         `json:"status"`
	Headers [][2]string `json:"headers"`
	Body    string      `json:"body"`
	Corpo   bool        `json:"corpo"`
	JSON    bool        `json:"json"`
	DelayMs int         `json:"delayMs"`
}

// jsonLine escreve v como uma linha do protocolo, com a quebra de linha no
// fim e sem o escape de HTML do encoding/json. O texto só é lido por quem
// decodifica JSON (o pai, o trabalhador, o prelúdio), e o escape de <, > e &
// em seis bytes cada fazia um corpo de HTML dentro do teto de 4 MiB passar
// da linha de 8 MiB — e virar "resposta inválida".
func jsonLine(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// jsonStringSize é quanto o texto s ocupa numa linha do protocolo, dentro das
// aspas, se for como texto JSON: o que jsonLine escreve, e não o que s tem
// em bytes. 1 MiB de \x01, UTF-8 válido, vira 6 MiB assim (\u0001). É por
// ele que se decide se um texto viaja como texto ou em base64 (useBase64).
//
// As regras são as do encoding/json com SetEscapeHTML(false): \b, \f, \n,
// \r, \t, aspas e barra invertida viram dois bytes; os outros controles,
// \u00XX (seis); U+2028 e U+2029, \u2028 e \u2029 (seis, contra três
// crus); o resto vai como está. Um byte que não é UTF-8 válido conta seis,
// o \ufffd das versões do encoding/json que o escapam (a desta escreve o
// U+FFFD cru, três): a conta é um teto, nunca menos do que vai na linha. No
// protocolo, um texto que não é UTF-8 válido nem chega a ir como texto (vai
// em base64).
func jsonStringSize(s string) int {
	n := 0
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			switch {
			case b == '"' || b == '\\' || b == '\b' || b == '\f' || b == '\n' || b == '\r' || b == '\t':
				n += 2
			case b < 0x20:
				n += 6
			default:
				n++
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			n += 6
		case r == '\u2028' || r == '\u2029':
			n += 6
		default:
			n += size
		}
		i += size
	}
	return n
}

// Textos grandes vão como string JSON ou em base64 (campo com sufixo 64),
// o que for menor na linha, garantindo limite de ~4/3 do tamanho UTF-8.
//
// Pior caso:
//   - trabalhador → pai (maxWorkerLine, 8 MiB): limiar + uma chamada
//     cheia (4,5 MiB em base64 ≈ 6 MiB), mais envelopes e erros ≈ 7 MiB
//     (corpo, logs e headers de fluxo cedem antes das ações em responseLine);
//   - pai → trabalhador (maxParentLine, 16 MiB): lote limitado por
//     maxBatchBytes (1 MiB, até ~1,4 MiB no fio).
//
// Um campo *64 inválido, vazio, não-UTF-8 ou acompanhado do campo de texto
// invalida a linha inteira e faz o pai matar o trabalhador.

// useBase64 diz se o texto s vai em base64: quando os escapes do JSON o
// deixariam maior na linha.
func useBase64(s string) bool {
	return jsonStringSize(s) > base64.StdEncoding.EncodedLen(len(s))
}

// wireSize é quanto o texto s ocupa de fato na linha: o menor entre o
// texto com os escapes e o base64. É o que o teto do lote soma.
func wireSize(s string) int {
	return min(jsonStringSize(s), base64.StdEncoding.EncodedLen(len(s)))
}

// textToWire separa um texto opcional no campo de texto e no campo em
// base64: só um dos dois vai. Message vazio continua texto ("" é uma mensagem
// legítima, diferente de nil).
func textToWire(s *string) (text, b64 *string) {
	if s == nil || !useBase64(*s) {
		return s, nil
	}
	b := base64.StdEncoding.EncodeToString([]byte(*s))
	return nil, &b
}

// fieldToWire é textToWire para um campo que é texto sempre (vazio é
// omitido na linha).
func fieldToWire(s string) (text string, b64 *string) {
	if !useBase64(s) {
		return s, nil
	}
	b := base64.StdEncoding.EncodeToString([]byte(s))
	return "", &b
}

// errField64 é o campo em base64 fora do protocolo.
var errField64 = errors.New("campo em base64 fora do protocolo") //i18n:keep vai só para o log, em português como os outros

// textFromWire junta de volta o campo de texto e o campo em base64.
func textFromWire(name string, text, b64 *string) (*string, error) {
	if b64 == nil {
		return text, nil
	}
	if text != nil {
		return nil, fmt.Errorf("%w: %s e %s64 juntos", errField64, name, name) //i18n:keep vai só para o log
	}
	b, err := base64.StdEncoding.DecodeString(*b64)
	if err != nil || len(b) == 0 || !utf8.Valid(b) {
		return nil, fmt.Errorf("%w: %s64 não é base64 de UTF-8", errField64, name) //i18n:keep vai só para o log
	}
	s := string(b)
	return &s, nil
}

// fieldFromWire é textFromWire para um campo que é texto sempre.
func fieldFromWire(name string, text string, b64 *string) (string, error) {
	if b64 == nil {
		return text, nil
	}
	var t *string
	if text != "" {
		t = &text
	}
	s, err := textFromWire(name, t, b64)
	if err != nil {
		return "", err
	}
	return *s, nil
}

// wireObject escreve v como o jsonLine, sem a quebra de linha: é o que um
// MarshalJSON devolve. Com o json.Marshal, o escape de HTML transformaria
// cada <, > e & em seis bytes sem a conta de useBase64 ver.
func wireObject(v any) ([]byte, error) {
	b, err := jsonLine(v)
	if err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b, []byte("\n")), nil
}

// rawAction é acao sem os métodos de JSON, para eles não recursarem.
type rawAction action

// wireAction é acao como ela vai na linha: os textos que ficam menores em
// base64 vão nos campos com o sufixo 64.
type wireAction struct {
	rawAction
	Texto64  *string `json:"texto64,omitempty"`
	Data64   *string `json:"data64,omitempty"`
	Event64  *string `json:"event64,omitempty"`
	ID64     *string `json:"id64,omitempty"`
	Motivo64 *string `json:"motivo64,omitempty"`
}

// MarshalJSON escreve a ação como ela vai na linha.
func (a action) MarshalJSON() ([]byte, error) {
	x := wireAction{rawAction: rawAction(a)}
	x.Message, x.Texto64 = textToWire(a.Message)
	x.Data, x.Data64 = textToWire(a.Data)
	x.IDSSE, x.ID64 = textToWire(a.IDSSE)
	x.Event, x.Event64 = fieldToWire(a.Event)
	x.Reason, x.Motivo64 = fieldToWire(a.Reason)
	return wireObject(x)
}

// UnmarshalJSON lê a ação da linha, ou da lista que o prelúdio escreve (que
// só tem os campos de texto).
func (a *action) UnmarshalJSON(b []byte) error {
	var x wireAction
	if err := json.Unmarshal(b, &x); err != nil {
		return err
	}
	var err error
	if x.Message, err = textFromWire("texto", x.Message, x.Texto64); err != nil {
		return err
	}
	if x.Data, err = textFromWire("data", x.Data, x.Data64); err != nil {
		return err
	}
	if x.IDSSE, err = textFromWire("id", x.IDSSE, x.ID64); err != nil {
		return err
	}
	if x.Event, err = fieldFromWire("event", x.Event, x.Event64); err != nil {
		return err
	}
	if x.Reason, err = fieldFromWire("motivo", x.Reason, x.Motivo64); err != nil {
		return err
	}
	*a = action(x.rawAction)
	return nil
}

// rawEvent é parentEvent sem os métodos de JSON.
type rawEvent parentEvent

// wireEvent é parentEvent como ele vai na linha.
type wireEvent struct {
	rawEvent
	Texto64  *string `json:"texto64,omitempty"`
	Motivo64 *string `json:"motivo64,omitempty"`
}

// MarshalJSON escreve o evento como ele vai na linha.
func (ev parentEvent) MarshalJSON() ([]byte, error) {
	x := wireEvent{rawEvent: rawEvent(ev)}
	x.Message, x.Texto64 = textToWire(ev.Message)
	x.Reason, x.Motivo64 = fieldToWire(ev.Reason)
	return wireObject(x)
}

// UnmarshalJSON lê o evento da linha.
func (ev *parentEvent) UnmarshalJSON(b []byte) error {
	var x wireEvent
	if err := json.Unmarshal(b, &x); err != nil {
		return err
	}
	var err error
	if x.Message, err = textFromWire("texto", x.Message, x.Texto64); err != nil {
		return err
	}
	if x.Reason, err = fieldFromWire("motivo", x.Reason, x.Motivo64); err != nil {
		return err
	}
	*ev = parentEvent(x.rawEvent)
	return nil
}

// rawOutput é handlerOutput sem os métodos de JSON.
type rawOutput handlerOutput

// wireOutput é handlerOutput como ela vai na linha. O Body daqui, mais
// raso, esconde o de rawOutput no JSON: o corpo vai em "body" ou em
// "body64", nunca nos dois.
type wireOutput struct {
	rawOutput
	Body   *string `json:"body,omitempty"`
	Body64 *string `json:"body64,omitempty"`
}

// MarshalJSON escreve a resposta como ela vai na linha: 4 MiB de corpo
// cheio de caracteres de controle são ~5,34 MiB em base64, e não 24 MiB.
func (s handlerOutput) MarshalJSON() ([]byte, error) {
	x := wireOutput{rawOutput: rawOutput(s)}
	x.Body, x.Body64 = textToWire(&s.Body)
	return wireObject(x)
}

// UnmarshalJSON lê a resposta da linha, ou do envelope que o prelúdio
// escreve (que só tem o "body"). Sem nenhum dos dois, o corpo é "".
func (s *handlerOutput) UnmarshalJSON(b []byte) error {
	var x wireOutput
	if err := json.Unmarshal(b, &x); err != nil {
		return err
	}
	body, err := textFromWire("body", x.Body, x.Body64)
	if err != nil {
		return err
	}
	*s = handlerOutput(x.rawOutput)
	if body != nil {
		s.Body = *body
	}
	return nil
}

// handlerRequest é o req que o manipulador recebe, montado pelo pai e
// passado como texto: o prelúdio o lê com o JSON.parse original. BodyKind
// diz ao prelúdio se o corpo cru é JSON a analisar; o campo some antes de o
// manipulador ver o objeto.
type handlerRequest struct {
	Method   string            `json:"method"`
	Path     string            `json:"path"`
	Params   map[string]string `json:"params"`
	Query    map[string]any    `json:"query"`
	Headers  map[string]string `json:"headers"`
	Body     any               `json:"body"`
	RawBody  string            `json:"rawBody"`
	BodyKind string            `json:"bodyKind,omitempty"`
}
