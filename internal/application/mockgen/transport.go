package mockgen

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Alvos de fluxo (SSE e WebSocket): adicionam a linha transport: e amostras do
// histórico apenas no contexto (nunca no prompt de sistema, preservando o cache).

// Os transportes, como a linha transport: os escreve. Em inglês, como todo
// rótulo do contexto; o alvo HTTP não tem linha (o contexto dele é o de
// sempre, byte a byte).
const (
	transportWebSocket = "websocket"
	transportSSE       = "server-sent events"
)

const (
	// maxSamples é quantos eventos ou mensagens do histórico vão ao
	// contexto: os primeiros ensinam o nome, a forma e o ritmo; os outros
	// repetem o mesmo documento, pago em tokens.
	maxSamples = 5
	// maxSample é o teto do dado de cada um, depois da limpeza.
	maxSample = 512
)

// callsWebSocket e callsSSE acham, no código de um mock, a chamada que abre o
// fluxo, com espaço em volta do ponto e antes do parêntese. É leitura de
// texto, não de programa: serve à linha do contexto e a um aviso, nunca a
// uma recusa.
var (
	callsWebSocket = regexp.MustCompile(`\bctx\s*\.\s*websocket\s*\(`)
	callsSSE       = regexp.MustCompile(`\bctx\s*\.\s*sse\s*\(`)
)

// codeTransport é o transporte de um mock com código pelo texto dele. O
// WebSocket vence: um mock que abre os dois atende o aperto de mão, e é ele
// que o cliente de WebSocket vai chamar.
func codeTransport(code string) string {
	switch {
	case callsWebSocket.MatchString(code):
		return transportWebSocket
	case callsSSE.MatchString(code):
		return transportSSE
	}
	return ""
}

// transport decide o transporte do alvo: pelo código em revisões, ou por
// URL WebSocket (httpclient.EhWebSocket), Accept, exemplos e histórico.
func (m *builder) transport(a target) string {
	if a.mock != nil {
		return codeTransport(a.mock.Code)
	}
	r := a.req
	if m.isWebSocketURL(r.URL) {
		return transportWebSocket
	}
	if acceptsEvents(r.Headers) {
		return transportSSE
	}
	for _, ex := range r.Examples {
		for _, h := range ex.Headers {
			if strings.EqualFold(strings.TrimSpace(h.Key), "content-type") && isEventStream(h.Value) {
				return transportSSE
			}
		}
	}
	if len(r.Examples) > 0 || !m.in.Request.IncludeLastResponses {
		return ""
	}
	if rr, ok := m.latestReceived(r); ok && (rr.Stream || isEventStream(rr.ContentType)) {
		return transportSSE
	}
	if s, ok := m.in.LastStreams[r.ID]; ok && !s.WebSocket && cleanMethod(s.Method) == cleanMethod(r.Method) && hasEvent(s.Events) {
		return transportSSE
	}
	return ""
}

// isWebSocketURL diz se a URL da requisição abre uma sessão de WebSocket:
// como está escrita ou, com {{variáveis}}, resolvida com as globais, as da
// coleção e cada ambiente — `{{wsBase}}/chat` é WebSocket se a base for
// ws://. Só o esquema é lido; nenhum valor sai daqui.
func (m *builder) isWebSocketURL(url string) bool {
	if httpclient.EhWebSocket(url) {
		return true
	}
	if !strings.Contains(url, "{{") {
		return false
	}
	scopes := [][]shared.KeyValue{nil}
	for i, e := range m.in.Environments {
		if e != nil && i < maxEnvironments {
			scopes = append(scopes, e.Variables)
		}
	}
	for _, env := range scopes {
		if httpclient.EhWebSocket(expander(m.in.Globals, m.in.Collection.Variables, env)(url)) {
			return true
		}
	}
	return false
}

// acceptsEvents diz se a requisição pede text/event-stream no Accept.
func acceptsEvents(kvs []shared.KeyValue) bool {
	for _, kv := range kvs {
		if kv.Enabled && strings.EqualFold(strings.TrimSpace(kv.Key), "accept") &&
			strings.Contains(strings.ToLower(kv.Value), "text/event-stream") {
			return true
		}
	}
	return false
}

// latestReceived é a resposta mais recente do histórico que vale para a
// requisição, pela regra de receivedResponses (o método de hoje, com status,
// sem sessão de WebSocket).
func (m *builder) latestReceived(r *collection.Request) (execution.ReceivedResponse, bool) {
	for _, rr := range m.in.LastResponses[r.ID] {
		if rr.Status > 0 && !rr.WebSocket && cleanMethod(rr.Method) == cleanMethod(r.Method) {
			return rr, true
		}
	}
	return execution.ReceivedResponse{}, false
}

// hasEvent diz se a lista tem um evento de verdade, e não só batimentos.
func hasEvent(evs []execution.SSEEvent) bool {
	for _, ev := range evs {
		if ev.Comment == nil {
			return true
		}
	}
	return false
}

// writeTransportLine escreve a linha transport: do alvo de fluxo; no alvo HTTP,
// nada.
func (m *builder) writeTransportLine(b *strings.Builder, a target) {
	if t := m.transports[a.ID]; t != "" {
		fmt.Fprintf(b, "transport: %s\n", t)
	}
}

// streamSample é a sessão em fluxo do histórico que vale para a requisição
// alvo: conferida de novo aqui, como as respostas recebidas — a sessão de
// WebSocket só no alvo que é WebSocket (a requisição editada de ws:// para
// http:// é outra rota), a de eventos só no alvo de SSE e com o método que a
// requisição tem hoje.
func (m *builder) streamSample(r *collection.Request) (ReceivedStream, bool) {
	s, ok := m.in.LastStreams[r.ID]
	if !ok {
		return ReceivedStream{}, false
	}
	switch m.requestTransport(r) {
	case transportWebSocket:
		return s, s.WebSocket && len(s.Messages) > 0
	case transportSSE:
		return s, !s.WebSocket && cleanMethod(s.Method) == cleanMethod(r.Method) && hasEvent(s.Events)
	}
	return ReceivedStream{}, false
}

// requestTransport é o transporte já decidido para o alvo da requisição.
func (m *builder) requestTransport(r *collection.Request) string {
	for _, a := range m.targets {
		if a.req == r {
			return m.transports[a.ID]
		}
	}
	return ""
}

// writeSamples escreve os primeiros eventos ou mensagens da sessão: uma linha por
// item (nome, id, lado, instante) e o dado limpo num bloco de código. Os
// dados seguem a chave dos corpos (m.bodies): sem os corpos, ou no teto do
// contexto, ficam só as linhas.
func (m *builder) writeSamples(b *strings.Builder, s ReceivedStream) {
	if s.WebSocket {
		m.writeMessages(b, s.Messages)
		return
	}
	m.writeEvents(b, s.Events)
}

func (m *builder) writeEvents(b *strings.Builder, evs []execution.SSEEvent) {
	b.WriteString("first server-sent events received (from history):\n")
	n := 0
	for _, ev := range evs {
		if ev.Comment != nil {
			// O batimento não ensina nada: o servidor de mock já o manda.
			continue
		}
		if n == maxSamples {
			break
		}
		n++
		name := m.line(ev.Event)
		if name == "" {
			name = "message"
		}
		line := "- event: " + name
		if id := m.line(ev.ID); id != "" {
			line += ", id: " + id
		}
		if ev.Retry > 0 {
			line += fmt.Sprintf(", retry: %d", ev.Retry)
		}
		b.WriteString(line + timestampLabel(ev.ElapsedMS) + "\n")
		m.writeSampleData(b, ev.Data)
	}
}

func (m *builder) writeMessages(b *strings.Builder, msgs []execution.WSMessage) {
	b.WriteString("first WebSocket messages (from history):\n")
	for i, msg := range msgs {
		if i == maxSamples {
			break
		}
		side := "from the server"
		if msg.Direction == execution.WSSent {
			side = "from the client"
		}
		if msg.Binary {
			// Base64 de bytes não é documento que o modelo leia, e pode ser
			// qualquer coisa: vai o tamanho, como no corpo binário.
			fmt.Fprintf(b, "- %s, binary, %d bytes%s (not included)\n", side, msg.Size, timestampLabel(msg.ElapsedMS))
			continue
		}
		fmt.Fprintf(b, "- %s%s\n", side, timestampLabel(msg.ElapsedMS))
		m.writeSampleData(b, msg.Data)
	}
}

// writeSampleData escreve o dado de um evento ou de uma mensagem pela limpeza
// dos corpos (cleanBodyUpTo), cortado em maxSample.
func (m *builder) writeSampleData(b *strings.Builder, data string) {
	if !m.bodies || data == "" {
		return
	}
	m.received = true
	b.WriteString(fence(m.cleanBodyUpTo(data, false, maxSample), sampleLanguage(data)))
}

// sampleLanguage é a língua da cerca: JSON quando o dado é um objeto ou uma
// lista JSON, texto no resto.
func sampleLanguage(data string) string {
	d := strings.TrimSpace(data)
	if (strings.HasPrefix(d, "{") || strings.HasPrefix(d, "[")) && json.Valid([]byte(d)) {
		return "json"
	}
	return "text"
}

// timestampLabel é o momento do item desde o começo da execução, em milissegundos
// inteiros: o ritmo dos eventos é parte do que o mock imita.
func timestampLabel(ms float64) string {
	if ms < 0 || math.IsNaN(ms) || math.IsInf(ms, 0) {
		return ""
	}
	return fmt.Sprintf(", at %d ms", int64(math.Round(ms)))
}
