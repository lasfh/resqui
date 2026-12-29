package suite

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/suiteengine"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

func TestObserverOpensStreamOnFirstEvent(t *testing.T) {
	rec := httptest.NewRecorder()
	obs := &sseObserver{stream: handler.NewSSEStream(rec)}
	if obs.started() || rec.Body.Len() != 0 || len(rec.Header()) != 0 {
		t.Fatalf("antes do primeiro evento: começou %v, corpo %q, headers %v; quer nada escrito", obs.started(), rec.Body, rec.Header())
	}

	obs.Observe(suiteengine.Event{Type: suiteengine.EventIteration, Iteration: 2, Iterations: 5})
	if !obs.started() {
		t.Error("depois do primeiro evento o fluxo não consta como aberto")
	}
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/event-stream" || !rec.Flushed {
		t.Errorf("fluxo = %d %q, entregue: %v; quer 200 text/event-stream entregue na hora", rec.Code, rec.Header().Get("Content-Type"), rec.Flushed)
	}
	// O nome do evento é o tipo dele, e o dado, o JSON dele.
	const want = "event: iteration\ndata: {\"type\":\"iteration\",\"iteration\":2,\"iterations\":5}\n\n"
	if got := rec.Body.String(); got != want {
		t.Errorf("fluxo = %q\nquer    %q", got, want)
	}
}

func TestDoneTextOnlyForStopOnFailure(t *testing.T) {
	const bailText = "a rodada parou na primeira falha, como pedido (stopOnFailure)"
	cases := []struct {
		name          string
		stopOnFailure bool
		event         suiteengine.Event
		want          string // o erro do done; vazio é o done sem erro
	}{
		{"abortada sem erro, com stopOnFailure", true, suiteengine.Event{Type: suiteengine.EventDone, Aborted: true}, bailText},
		{"abortada sem erro, sem stopOnFailure", false, suiteengine.Event{Type: suiteengine.EventDone, Aborted: true}, ""},
		{"abortada com o erro da suite", true, suiteengine.Event{Type: suiteengine.EventDone, Aborted: true, Error: "rodada interrompida"}, "rodada interrompida"},
		{"terminada, com stopOnFailure", true, suiteengine.Event{Type: suiteengine.EventDone}, ""},
		{"terminada com erro, com stopOnFailure", true, suiteengine.Event{Type: suiteengine.EventDone, Error: "aviso"}, "aviso"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			obs := &sseObserver{stream: handler.NewSSEStream(rec), stopOnFailure: c.stopOnFailure, locale: i18n.PtBR}
			obs.Observe(c.event)

			want := "event: done\ndata: {\"type\":\"done\",\"summary\":" + summaryJSON
			if c.event.Aborted {
				want += `,"aborted":true`
			}
			if c.want != "" {
				want += `,"error":"` + c.want + `"`
			}
			want += "}\n\n"
			if got := rec.Body.String(); got != want {
				t.Errorf("fluxo = %q\nquer    %q", got, want)
			}
		})
	}
}

type failingWriter struct {
	header http.Header
	body   strings.Builder
	ok     int
	writes int
}

func (e *failingWriter) Header() http.Header { return e.header }

func (e *failingWriter) WriteHeader(int) {}

func (e *failingWriter) Flush() {}

func (e *failingWriter) Write(p []byte) (int, error) {
	e.writes++
	if e.writes > e.ok {
		return 0, errors.New("conexão fechada")
	}
	return e.body.Write(p)
}

func TestObserverStopsWritingOnFailure(t *testing.T) {
	e := &failingWriter{header: http.Header{}, ok: 2}
	obs := &sseObserver{stream: handler.NewSSEStream(e)}
	for i := range 10 {
		obs.Observe(suiteengine.Event{Type: suiteengine.EventIteration, Iteration: i, Iterations: 10})
	}
	if e.writes != 3 {
		t.Errorf("%d escritas tentadas, quer 3: as duas que passaram e a que falhou", e.writes)
	}
	if n := strings.Count(e.body.String(), "event: iteration"); n != 2 {
		t.Errorf("%d eventos escritos, quer 2", n)
	}
	if !obs.started() {
		t.Error("o fluxo que quebrou deixou de constar como aberto")
	}
}

func TestObserverConcurrentEvents(t *testing.T) {
	rec := httptest.NewRecorder()
	obs := &sseObserver{stream: handler.NewSSEStream(rec)}
	const events = 64
	var wg sync.WaitGroup
	for i := range events {
		wg.Go(func() {
			obs.Observe(suiteengine.Event{Type: suiteengine.EventIteration, Iteration: i, Iterations: events})
			_ = obs.started()
		})
	}
	wg.Wait()

	blocks := strings.Split(strings.TrimSuffix(rec.Body.String(), "\n\n"), "\n\n")
	if len(blocks) != events {
		t.Fatalf("%d eventos no fluxo, quer %d", len(blocks), events)
	}
	for _, block := range blocks {
		if !strings.HasPrefix(block, "event: iteration\ndata: {\"type\":\"iteration\",\"iteration\":") || !strings.HasSuffix(block, ",\"iterations\":64}") {
			t.Errorf("evento misturado com outro: %q", block)
		}
	}
}

func TestTruncateFullBody(t *testing.T) {
	if got := truncateFullBody(nil); got != nil {
		t.Errorf("sem resposta = %+v, quer nil", got)
	}

	// twoByteText é um texto de caracteres de dois bytes que passa do teto; como
	// o teto é par, o corte cai entre dois caracteres. Com um byte na frente
	// ele cai no meio de um, e recua.
	twoByteText := strings.Repeat("é", MaxFullBodyBytes/2+8)
	cases := []struct {
		name   string
		body   string
		base64 bool
		// cut é o tamanho com que o corpo sai; -1 é o corpo inteiro, na
		// mesma resposta.
		cut int
	}{
		{"corpo vazio", "", false, -1},
		{"corpo pequeno", "pequeno", false, -1},
		{"corpo exatamente no teto", strings.Repeat("a", MaxFullBodyBytes), false, -1},
		{"um byte acima do teto", strings.Repeat("a", MaxFullBodyBytes+1), false, MaxFullBodyBytes},
		{"muito acima do teto", strings.Repeat("a", 3*MaxFullBodyBytes), false, MaxFullBodyBytes},
		{"o corte cai entre dois caracteres", twoByteText, false, MaxFullBodyBytes},
		{"o corte cai no meio de um caractere de dois bytes", "a" + twoByteText, false, MaxFullBodyBytes - 1},
		{"o corte cai no último byte de um caractere de três", "aa" + strings.Repeat("€", MaxFullBodyBytes/3+8), false, MaxFullBodyBytes - 1},
		{"o corte cai no segundo byte de um caractere de três", "a" + strings.Repeat("€", MaxFullBodyBytes/3+8), false, MaxFullBodyBytes - 2},
		{"o corte cai no último byte de um caractere de quatro", "a" + strings.Repeat("𝄞", MaxFullBodyBytes/4+8), false, MaxFullBodyBytes - 3},
		// O recuo é de no máximo três bytes: o que não é texto de verdade (só
		// bytes de continuação) não faz o corte andar até o começo.
		{"só bytes de continuação", strings.Repeat("\x80", MaxFullBodyBytes+8), false, MaxFullBodyBytes - 3},
		// Em base64 não se procura começo de caractere: corta-se num múltiplo
		// de quatro.
		{"base64 acima do teto", strings.Repeat("QUJD", MaxFullBodyBytes/4+2), true, MaxFullBodyBytes},
		{"base64 com bytes que parecem continuação", strings.Repeat("\x80", MaxFullBodyBytes+8), true, MaxFullBodyBytes},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			original := &execution.Response{Status: 200, Body: c.body, BodyBase64: c.base64, Size: int64(len(c.body))}
			got := truncateFullBody(original)
			if c.cut < 0 {
				if got != original || got.BodyTruncated || got.Body != c.body {
					t.Errorf("o corpo que cabe saiu mexido: mesma resposta %v, cortado %v, %d bytes", got == original, got.BodyTruncated, len(got.Body))
				}
				return
			}
			if got == original {
				t.Fatal("o corpo acima do teto saiu na mesma resposta: os outros observadores a veriam cortada")
			}
			if len(got.Body) != c.cut || !got.BodyTruncated || got.Body != c.body[:c.cut] {
				t.Errorf("corpo cortado com %d bytes (marcado: %v), quer os primeiros %d", len(got.Body), got.BodyTruncated, c.cut)
			}
			if !c.base64 && strings.HasPrefix(c.name, "o corte cai") && !utf8.ValidString(got.Body) {
				t.Error("o corte partiu um caractere")
			}
			if c.base64 && len(got.Body)%4 != 0 {
				t.Errorf("o corte de base64 parou em %d, fora de um bloco de quatro", len(got.Body))
			}
			// O resto da resposta vai junto, e a original fica como estava.
			if got.Status != 200 || got.Size != int64(len(c.body)) || got.BodyBase64 != c.base64 {
				t.Errorf("a cópia perdeu o resto da resposta: %d, %d bytes, base64 %v", got.Status, got.Size, got.BodyBase64)
			}
			if original.BodyTruncated || len(original.Body) != len(c.body) {
				t.Errorf("a resposta original foi mexida: cortada %v, %d bytes", original.BodyTruncated, len(original.Body))
			}
		})
	}
}

func TestMaxFullBodyBytesValue(t *testing.T) {
	if MaxFullBodyBytes != 307200 {
		t.Errorf("MaxCorpoCompleto = %d, quer 307200 (300 KB)", MaxFullBodyBytes)
	}
}

func TestObserverTruncatesSavedResponse(t *testing.T) {
	oversized := &execution.Response{Status: 200, Body: strings.Repeat("a", MaxFullBodyBytes+100)}
	rec := httptest.NewRecorder()
	obs := &sseObserver{stream: handler.NewSSEStream(rec)}
	obs.Observe(suiteengine.Event{Type: suiteengine.EventRequest, Item: item, Full: oversized})
	obs.Observe(suiteengine.Event{Type: suiteengine.EventRequest, Item: item, Full: &execution.Response{Status: 204, Body: "pequeno"}})
	obs.Observe(suiteengine.Event{Type: suiteengine.EventRequest, Item: item})

	blocks := strings.Split(strings.TrimSuffix(rec.Body.String(), "\n\n"), "\n\n")
	if len(blocks) != 3 {
		t.Fatalf("%d eventos no fluxo, quer 3", len(blocks))
	}
	truncated := `"full":{"status":200,"statusText":"","headers":null,"body":"` + strings.Repeat("a", MaxFullBodyBytes) + `","bodyBase64":false,"bodyTruncated":true,`
	if !strings.Contains(blocks[0], truncated) {
		t.Errorf("a resposta grande não saiu cortada no teto e marcada: %.200s…", blocks[0])
	}
	if !strings.Contains(blocks[1], `"full":{"status":204,"statusText":"","headers":null,"body":"pequeno","bodyBase64":false,"size":0,`) {
		t.Errorf("a resposta pequena saiu mexida: %s", blocks[1])
	}
	if strings.Contains(blocks[2], `"full"`) {
		t.Errorf("o evento sem resposta guardada saiu com full: %s", blocks[2])
	}
	// A resposta que a suite entregou continua inteira.
	if oversized.BodyTruncated || len(oversized.Body) != MaxFullBodyBytes+100 {
		t.Error("o observador cortou a resposta da suite, e não uma cópia")
	}
}
