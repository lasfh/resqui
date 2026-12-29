package mockjs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// textShapes são textos de vários feitios, para ver que a linha do
// protocolo cabe e devolve o texto idêntico seja qual for o conteúdo: o que
// os escapes do JSON não mexem, o que eles dobram (aspas, barras), o que
// eles multiplicam por seis (controles, U+2028), o que o escape de HTML
// incharia (<, &, >), o que tem quatro bytes por caractere e uma mistura.
var textShapes = map[string]string{
	"ascii":     "abcdefgh",
	"aspas":     `"`,
	"barras":    `\`,
	"controles": "\x01\x02\x1f\x00",
	"u2028":     "\u2028\u2029",
	"html":      "<&>",
	"emoji":     "😀",
	"misto":     "a\"\\\x01\u2028<😀ção\n\t>&",
}

// encher repete o feitio até n bytes, sem partir um caractere.
func fillText(shape string, n int) string {
	s := strings.Repeat(shape, n/len(shape)+1)
	for len(s) > n {
		s = s[:len(s)-len(shape)]
	}
	return s
}

// Para todo feitio de texto, a maior resposta que um trabalhador honesto
// manda — o limiar do lote mais uma chamada cheia (maxParentBytes,
// maxParentActions), em bytes UTF-8 — cabe na linha que o pai lê; o lote de
// eventos no teto cabe na linha que o trabalhador lê; e a ida e volta devolve
// o texto idêntico. É a garantia que deixa o teto que o autor do mock vê
// contar só bytes, por chamada: quem cuida da linha é o protocolo (useBase64)
// e o corte do lote (batchBytesThreshold).
func TestLineFitsEveryTextShape(t *testing.T) {
	for name, shape := range textShapes {
		t.Run(name, func(t *testing.T) {
			without := strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(shape)
			if without == "" {
				without = "x"
			}
			mega := fillText(shape, maxStreamMessage)
			reason := fillText(shape, maxCloseReason)
			field := fillText(without, maxSSEField)
			errRes := fillText(shape, maxMessage)
			// mensagens gasta os bytes de uma resposta em mensagens de até
			// 1 MiB, cada uma para uma conexão.
			messages := func() []action {
				var out []action
				for remaining := maxParentBytes; remaining > 0; remaining -= maxStreamMessage {
					m := fillText(shape, min(remaining, maxStreamMessage))
					out = append(out, action{A: actionSend, Con: uint64(len(out) + 1), Message: &m})
				}
				return out
			}
			closes := func(actions []action) []action {
				for i := len(actions); i < maxParentActions; i++ {
					actions = append(actions, action{A: actionClose, Con: uint64(i%maxConnectionsPerCollection + 1), Code: 4000, Reason: reason})
				}
				return actions
			}
			// Três formas de gastar o teto: as mensagens e o resto das ações
			// em fechamentos com motivo; as ações todas em eventos SSE com
			// event e id no teto e o data dividindo os bytes; e o pior das
			// duas com as respostas de handles pendentes que falharam, cada
			// uma com a mensagem de erro no teto (o corpo, que sairia antes
			// das ações, não entra).
			sends := closes(messages())
			data := fillText(shape, (maxParentBytes-maxParentActions*2*len(field))/maxParentActions)
			var events []action
			for i := range maxParentActions {
				events = append(events, action{A: actionEvent, Con: uint64(i%maxConnectionsPerCollection + 1), Event: field, IDSSE: &field, Data: &data})
			}
			mixed := messages()
			for i := range 2 * maxPending {
				mixed = append(mixed, action{A: actionRespond, Con: uint64(100 + i), Error: &workerError{Kind: errKindJS, Mensagem: errRes}})
			}
			mixed = closes(mixed)
			for shapeName, actions := range map[string][]action{"envios": sends, "eventos": events, "misto": mixed} {
				if _, err := validateActions(actions, func(uint64) bool { return true }); err != nil {
					t.Fatalf("%s: o pai recusaria as ações: %v", shapeName, err)
				}
				line, err := responseLine(workerMessage{T: msgDone, ID: 1, Acoes: actions})
				if err != nil || len(line) > maxWorkerLine {
					t.Fatalf("%s: linha de %d bytes (o pai lê até %d), %v", shapeName, len(line), maxWorkerLine, err)
				}
				// A folga que limits.go promete: um quarto de MiB, pelo menos,
				// para o que ninguém mediu.
				if headroom := maxWorkerLine - len(line); headroom < 1<<18 {
					t.Errorf("%s: só %d bytes de folga na linha", shapeName, headroom)
				}
				t.Logf("%s: %.2f MiB na linha", shapeName, float64(len(line))/(1<<20))
				var round workerMessage
				if err := json.Unmarshal(line, &round); err != nil {
					t.Fatalf("%s: %v", shapeName, err)
				}
				if len(round.Acoes) != len(actions) {
					t.Fatalf("%s: %d ações na volta, de %d", shapeName, len(round.Acoes), len(actions))
				}
				for i, a := range actions {
					v := round.Acoes[i]
					if !strPtrEqual(a.Message, v.Message) || !strPtrEqual(a.Data, v.Data) || !strPtrEqual(a.IDSSE, v.IDSSE) || a.Event != v.Event || a.Reason != v.Reason {
						t.Fatalf("%s: a ação %d voltou diferente", shapeName, i)
					}
				}
			}

			// O lote: mensagens de 1 MiB intercaladas com fechamentos de
			// motivo no teto, cortado como o laço corta.
			var batch []parentEvent
			for i := range maxBatchEvents {
				if i%2 == 0 {
					batch = append(batch, parentEvent{E: eventMsg, Con: 1, Message: &mega})
				} else {
					batch = append(batch, parentEvent{E: eventClosed, Con: 2, Code: 4000, Reason: reason})
				}
			}
			send, _ := splitBatch(batch)
			line, err := jsonLine(parentMessage{T: msgEvents, ID: 2, Eventos: send})
			if err != nil || len(line) > maxParentLine {
				t.Fatalf("lote de %d eventos com %d bytes (o trabalhador lê até %d), %v", len(send), len(line), maxParentLine, err)
			}
			var round parentMessage
			if err := json.Unmarshal(line, &round); err != nil {
				t.Fatal(err)
			}
			for i, ev := range send {
				if v := round.Eventos[i]; !strPtrEqual(ev.Message, v.Message) || ev.Reason != v.Reason {
					t.Fatalf("o evento %d voltou diferente", i)
				}
			}
		})
	}
}

func strPtrEqual(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// A forma da linha: só vai em base64 o texto que os escapes incham; o texto
// vazio continua texto, distinto de nenhum texto; o escape de HTML não entra
// (um texto de <&> vai cru); e o corpo da resposta segue a mesma regra.
func TestWireTextEncoding(t *testing.T) {
	emptyStr, html, ctrl := "", strings.Repeat("<&>", 100), strings.Repeat("\x01", 99)
	cases := []struct {
		name    string
		v       any
		present []string
		absent  []string
	}{
		{"texto nil", action{A: actionSend, Con: 1, Bin: "AQ=="}, []string{`"bin":"AQ=="`}, []string{`"texto"`, `"texto64"`}},
		{"texto vazio", action{A: actionSend, Con: 1, Message: &emptyStr}, []string{`"texto":""`}, []string{`"texto64"`}},
		{"html cru", action{A: actionSend, Con: 1, Message: &html}, []string{`"texto":"` + html + `"`}, []string{`\u003c`, `"texto64"`}},
		{"controles em base64", action{A: actionEvent, Con: 1, Data: &ctrl, Event: ctrl, IDSSE: &ctrl},
			[]string{`"data64":"AQEB`, `"event64":"AQEB`, `"id64":"AQEB`}, []string{`"data"`, `"event"`, `"id"`}},
		{"motivo em base64", action{A: actionClose, Con: 1, Reason: ctrl}, []string{`"motivo64":"AQEB`}, []string{`"motivo"`}},
		{"evento", parentEvent{E: eventMsg, Con: 1, Message: &ctrl}, []string{`"texto64":"AQEB`}, []string{`"texto"`}},
		{"evento vazio", parentEvent{E: eventMsg, Con: 1, Message: &emptyStr}, []string{`"texto":""`}, []string{`"texto64"`}},
		{"corpo vazio", handlerOutput{Status: 204}, []string{`"body":""`}, []string{`"body64"`}},
		{"corpo de controles", handlerOutput{Status: 200, Body: ctrl, Corpo: true}, []string{`"body64":"AQEB`}, []string{`"body"`}},
		{"corpo html", handlerOutput{Status: 200, Body: html, Corpo: true}, []string{`"body":"` + html + `"`}, []string{`"body64"`}},
	}
	for _, c := range cases {
		line, err := jsonLine(c.v)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for _, s := range c.present {
			if !bytes.Contains(line, []byte(s)) {
				t.Errorf("%s: falta %s em %.200s", c.name, s, line)
			}
		}
		for _, s := range c.absent {
			if bytes.Contains(line, []byte(s)) {
				t.Errorf("%s: sobra %s em %.200s", c.name, s, line)
			}
		}
		// A ida e volta devolve o mesmo valor.
		switch v := c.v.(type) {
		case action:
			var round action
			if err := json.Unmarshal(line, &round); err != nil || !strPtrEqual(v.Message, round.Message) || !strPtrEqual(v.Data, round.Data) ||
				!strPtrEqual(v.IDSSE, round.IDSSE) || v.Event != round.Event || v.Reason != round.Reason || v.Bin != round.Bin {
				t.Errorf("%s: voltou %+v, %v", c.name, round, err)
			}
		case parentEvent:
			var round parentEvent
			if err := json.Unmarshal(line, &round); err != nil || !strPtrEqual(v.Message, round.Message) {
				t.Errorf("%s: voltou %+v, %v", c.name, round, err)
			}
		case handlerOutput:
			var round handlerOutput
			if err := json.Unmarshal(line, &round); err != nil || fmt.Sprint(round) != fmt.Sprint(v) {
				t.Errorf("%s: voltou %+v, %v", c.name, round, err)
			}
		}
	}
	// O envelope do prelúdio, sem "body", dá corpo vazio, como antes.
	var s handlerOutput
	if err := json.Unmarshal([]byte(`{"status":200,"headers":[],"corpo":false}`), &s); err != nil || s.Body != "" || s.Status != 200 {
		t.Errorf("sem body = %+v, %v", s, err)
	}
}

// Um campo em base64 fora da forma é de um processo adulterado: a linha
// inteira não decodifica (e o pai mata o trabalhador, em
// TestTamperedActionsKillWorker).
func TestMalformedBase64FieldFailsToDecode(t *testing.T) {
	for _, line := range []string{
		`{"a":"enviar","con":1,"texto64":"não é base64"}`,
		`{"a":"enviar","con":1,"texto":"x","texto64":"eA=="}`,
		`{"a":"enviar","con":1,"texto64":""}`,
		`{"a":"evento","con":1,"data64":"//4="}`,
		`{"a":"evento","con":1,"event":"x","event64":"eA=="}`,
		`{"a":"fechar","con":1,"motivo64":"*"}`,
	} {
		var a action
		if err := json.Unmarshal([]byte(line), &a); err == nil {
			t.Errorf("%s decodificou: %+v", line, a)
		}
	}
	for _, line := range []string{`{"e":"msg","con":1,"texto64":"//4="}`, `{"e":"msg","con":1,"texto":"","texto64":"eA=="}`} {
		var ev parentEvent
		if err := json.Unmarshal([]byte(line), &ev); err == nil {
			t.Errorf("%s decodificou: %+v", line, ev)
		}
	}
	for _, line := range []string{`{"status":200,"body":"x","body64":"eA=="}`, `{"status":200,"body64":"//4="}`} {
		var s handlerOutput
		if err := json.Unmarshal([]byte(line), &s); err == nil {
			t.Errorf("%s decodificou: %+v", line, s)
		}
	}
}

// simpleEcho devolve cada mensagem a quem a mandou.
const simpleEcho = `function handle(req, ctx) {
  return ctx.websocket((ws) => { ws.onMessage((m) => ws.send(m)); });
}`

// O eco de UMA mensagem de texto legal (até 1 MiB) cheia de caracteres de
// controle chega inteiro. Com o teto da conversa contado com os escapes do
// JSON, de 700 KiB para cima a conexão fechava com 1011 (RangeError: too
// much data...): o teto que o autor do mock vê é em bytes, e a linha é
// assunto do protocolo.
func TestEchoControlCharsAtLimit(t *testing.T) {
	for _, kib := range []int{100, 600, 700, 800, 1000, maxStreamMessage >> 10} {
		t.Run(fmt.Sprintf("%d KiB", kib), func(t *testing.T) {
			s := newSupervisor(t, Config{})
			sv := newStreamServer(t, s, sourceAt("e", "GET", "/e", simpleEcho))
			c := dialWS(t, sv.url("ws", "/e"))
			c.SetReadLimit(2 << 20)
			msg := bytes.Repeat([]byte{1}, kib<<10)
			if err := c.Write(context.Background(), websocket.MessageText, msg); err != nil {
				t.Fatal(err)
			}
			if kind, d := readWS(t, c); kind != websocket.MessageText || d != string(msg) {
				t.Fatalf("eco de %d bytes (%v), diferente dos %d mandados", len(d), kind, len(msg))
			}
			if n := s.deathsOf("c1"); n != 0 {
				t.Errorf("o trabalhador morreu %d vez(es)", n)
			}
		})
	}
}

// Uma rajada de mensagens de tamanhos e escapes misturados (aspas, controles,
// acentos com barras), ou só ASCII, ecoada por um mock simples: chega
// inteira e na ordem. Os lotes juntam até 16 mensagens da conexão (a fila de
// entrada dela), ~2 MiB em bytes, abaixo do teto da conversa; com o teto
// contado com os escapes, a de escapes passava dele.
func TestMixedBurstArrivesIntactAndOrdered(t *testing.T) {
	for _, escapes := range []bool{true, false} {
		t.Run(fmt.Sprint("escapes=", escapes), func(t *testing.T) {
			s := newSupervisor(t, Config{})
			sv := newStreamServer(t, s, sourceAt("e", "GET", "/e", simpleEcho))
			c := dialWS(t, sv.url("ws", "/e"))
			c.SetReadLimit(2 << 20)
			var sent [][]byte
			for i := range 40 {
				var body []byte
				switch k := i % 4; {
				case k == 0:
					body = []byte("x")
				case !escapes:
					body = bytes.Repeat([]byte{'y'}, []int{0, 200 << 10, 100 << 10, 150 << 10}[k])
				case k == 1:
					body = bytes.Repeat([]byte{'"'}, 200<<10)
				case k == 2:
					body = bytes.Repeat([]byte{2}, 100<<10)
				default:
					body = bytes.Repeat([]byte("ação\\"), 30<<10)
				}
				sent = append(sent, append([]byte(fmt.Sprintf("%03d:", i)), body...))
			}
			wrote := make(chan error, 1)
			go func() {
				for _, m := range sent {
					if err := c.Write(context.Background(), websocket.MessageText, m); err != nil {
						wrote <- err
						return
					}
				}
				wrote <- nil
			}()
			for i := range sent {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				_, d, err := c.Read(ctx)
				cancel()
				if err != nil {
					t.Fatalf("mensagem %d: %v", i, err)
				}
				if !bytes.Equal(d, sent[i]) {
					t.Fatalf("mensagem %d fora de ordem ou diferente: começa com %q", i, d[:min(8, len(d))])
				}
			}
			if err := <-wrote; err != nil {
				t.Fatal(err)
			}
			if n := s.deathsOf("c1"); n != 0 {
				t.Errorf("o trabalhador morreu %d vez(es)", n)
			}
		})
	}
}
