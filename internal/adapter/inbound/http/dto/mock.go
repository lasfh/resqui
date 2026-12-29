package dto

import (
	"github.com/lasfh/resqui/internal/domain/execution"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// Mock é a representação JSON HTTP de uma rota de mock.
type Mock struct {
	ID           string     `json:"id"`
	CollectionID string     `json:"collectionId"`
	Name         string     `json:"name"`
	Method       string     `json:"method"`
	Path         string     `json:"path"`
	Status       int        `json:"status"`
	Headers      []KeyValue `json:"headers"`
	Body         string     `json:"body,omitempty"`
	ContentType  string     `json:"contentType,omitempty"`
	DelayMS      int        `json:"delayMs,omitempty"`
	Kind         string     `json:"kind,omitempty"`
	Code         string     `json:"code,omitempty"`
	Enabled      bool       `json:"enabled"`
	Position     int        `json:"position"`
	CreatedAt    Timestamp  `json:"createdAt"`
	UpdatedAt    Timestamp  `json:"updatedAt"`
}

func MockFromDomain(m *dommock.Mock) *Mock {
	if m == nil {
		return nil
	}
	return &Mock{
		ID: m.ID, CollectionID: m.CollectionID, Name: m.Name, Method: m.Method, Path: m.Path,
		Status: m.Status, Headers: KeyValuesFromDomain(m.Headers), Body: m.Body,
		ContentType: m.ContentType, DelayMS: m.DelayMS, Kind: m.Kind, Code: m.Code,
		Enabled: m.Enabled, Position: m.Position, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func MocksFromDomain(src []*dommock.Mock) []*Mock {
	if src == nil {
		return nil
	}
	out := make([]*Mock, len(src))
	for i, m := range src {
		out[i] = MockFromDomain(m)
	}
	return out
}

func MockToDomain(m Mock) dommock.Mock {
	return dommock.Mock{
		ID: m.ID, CollectionID: m.CollectionID, Name: m.Name, Method: m.Method, Path: m.Path,
		Status: m.Status, Headers: KeyValuesToDomain(m.Headers), Body: m.Body,
		ContentType: m.ContentType, DelayMS: m.DelayMS, Kind: m.Kind, Code: m.Code,
		Enabled: m.Enabled, Position: m.Position, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// MockConfig é a representação JSON HTTP da configuração do servidor mock de uma coleção.
type MockConfig struct {
	Enabled      bool   `json:"enabled"`
	CollectionID string `json:"collectionId"`
	Port         int    `json:"port"`
	Seed         string `json:"seed,omitempty"`
	ProxyEnabled bool   `json:"proxyEnabled,omitempty"`
	ProxyURL     string `json:"proxyUrl,omitempty"`
}

func MockConfigFromDomain(c dommock.MockConfig) MockConfig {
	return MockConfig{
		Enabled: c.Enabled, CollectionID: c.CollectionID, Port: c.Port,
		Seed: c.Seed, ProxyEnabled: c.ProxyEnabled, ProxyURL: c.ProxyURL,
	}
}

func MockConfigToDomain(c MockConfig) dommock.MockConfig {
	return dommock.MockConfig{
		Enabled: c.Enabled, CollectionID: c.CollectionID, Port: c.Port,
		Seed: c.Seed, ProxyEnabled: c.ProxyEnabled, ProxyURL: c.ProxyURL,
	}
}

// MockTrafficEntry é a representação JSON HTTP de uma chamada registrada pelo
// inspetor ao vivo do servidor mock.
type MockTrafficEntry struct {
	Seq             uint64              `json:"seq"`
	Timestamp       Timestamp           `json:"timestamp"`
	Method          string              `json:"method"`
	Path            string              `json:"path"`
	Query           string              `json:"query,omitempty"`
	Status          int                 `json:"status"`
	DurationMS      float64             `json:"durationMs"`
	Outcome         string              `json:"outcome"`
	MatchedName     string              `json:"matchedName,omitempty"`
	RequestHeaders  map[string][]string `json:"requestHeaders,omitempty"`
	RequestBody     string              `json:"requestBody,omitempty"`
	ResponseHeaders map[string][]string `json:"responseHeaders,omitempty"`
	ResponseBody    string              `json:"responseBody,omitempty"`
	BodyTruncated   bool                `json:"bodyTruncated,omitempty"`
}

func MockTrafficEntryFromDomain(e dommock.MockTrafficEntry) MockTrafficEntry {
	return MockTrafficEntry{
		Seq: e.Seq, Timestamp: e.Timestamp, Method: e.Method, Path: e.Path,
		Query: e.Query, Status: e.Status, DurationMS: e.DurationMS,
		Outcome: e.Outcome, MatchedName: e.MatchedName,
		RequestHeaders: e.RequestHeaders, RequestBody: e.RequestBody,
		ResponseHeaders: e.ResponseHeaders, ResponseBody: e.ResponseBody,
		BodyTruncated: e.BodyTruncated,
	}
}

// MockHTTPRequest é a representação JSON HTTP do pedido enviado ao testar um mock com código.
type MockHTTPRequest struct {
	Method  string      `json:"method"`
	Path    string      `json:"path"`
	Query   string      `json:"query"`
	Headers [][2]string `json:"headers"`
	Body    string      `json:"body"`
}

// MockHTTPResponse é a representação JSON HTTP da resposta devolvida ao testar um mock com código.
type MockHTTPResponse struct {
	Status        int         `json:"status"`
	Headers       [][2]string `json:"headers"`
	Body          string      `json:"body"`
	BodyTruncated bool        `json:"bodyTruncated"`
	DelayMS       int         `json:"delayMs"`
}

// MockCodeError é a representação JSON HTTP do erro produzido ao executar um mock com código.
type MockCodeError struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
}

// MockTryInput representa uma entrada simulada do cliente em testes de mock em fluxo.
type MockTryInput struct {
	AtMS   int     `json:"atMs"`
	Text   *string `json:"text,omitempty"`
	Base64 *string `json:"base64,omitempty"`
	Close  *int    `json:"close,omitempty"`
}

// MockTryStream é o roteiro simulado do cliente para testes de mock SSE/WebSocket.
type MockTryStream struct {
	Inputs    []MockTryInput `json:"inputs"`
	HorizonMS int            `json:"horizonMs"`
}

// MockTryRequest é o corpo JSON HTTP de POST /api/collections/{id}/mocks/try.
type MockTryRequest struct {
	Code    string          `json:"code"`
	Path    string          `json:"path"`
	Seed    string          `json:"seed,omitempty"`
	Request MockHTTPRequest `json:"request"`
	Stream  *MockTryStream  `json:"stream,omitempty"`
}

func MockTryRequestToDomain(r MockTryRequest) dommock.MockTryRequest {
	var stream *dommock.MockTryStream
	if r.Stream != nil {
		var inputs []dommock.MockTryInput
		if r.Stream.Inputs != nil {
			inputs = make([]dommock.MockTryInput, len(r.Stream.Inputs))
			for i, in := range r.Stream.Inputs {
				inputs[i] = dommock.MockTryInput{AtMS: in.AtMS, Text: in.Text, Base64: in.Base64, Close: in.Close}
			}
		}
		stream = &dommock.MockTryStream{Inputs: inputs, HorizonMS: r.Stream.HorizonMS}
	}
	return dommock.MockTryRequest{
		Code: r.Code, Path: r.Path, Seed: r.Seed,
		Request: dommock.MockHTTPRequest{
			Method: r.Request.Method, Path: r.Request.Path, Query: r.Request.Query,
			Headers: r.Request.Headers, Body: r.Request.Body,
		},
		Stream: stream,
	}
}

// MockTryResult é a resposta JSON HTTP de POST /api/collections/{id}/mocks/try.
type MockTryResult struct {
	Response   *MockHTTPResponse `json:"response"`
	Error      *MockCodeError    `json:"error"`
	Logs       []string          `json:"logs"`
	State      string            `json:"state,omitempty"`
	StateError *MockCodeError    `json:"stateError,omitempty"`
	DurationMS int64             `json:"durationMs"`
	Type       string            `json:"type,omitempty"`
	Events     []SSEEvent        `json:"events,omitempty"`
	Messages   []WSMessage       `json:"messages,omitempty"`
	Close      *WSClose          `json:"close,omitempty"`
	End        string            `json:"end,omitempty"`
	Simulated  bool              `json:"simulated,omitempty"`
	Sandbox    string            `json:"sandbox,omitempty"`
	ClosedBy   string            `json:"closedBy,omitempty"`
}

func mockCodeErrorFromDomain(e *dommock.MockCodeError) *MockCodeError {
	if e == nil {
		return nil
	}
	return &MockCodeError{Kind: e.Kind, Message: e.Message, Line: e.Line, Column: e.Column}
}

func MockTryResultFromDomain(r dommock.MockTryResult) MockTryResult {
	var resp *MockHTTPResponse
	if r.Response != nil {
		resp = &MockHTTPResponse{
			Status: r.Response.Status, Headers: r.Response.Headers,
			Body: r.Response.Body, BodyTruncated: r.Response.BodyTruncated, DelayMS: r.Response.DelayMS,
		}
	}
	var events []SSEEvent
	if r.Events != nil {
		events = make([]SSEEvent, len(r.Events))
		for i, ev := range r.Events {
			events[i] = SSEEvent{Index: ev.Index, Event: ev.Event, Data: ev.Data, ID: ev.ID, Retry: ev.Retry, Comment: ev.Comment, ElapsedMS: ev.ElapsedMS}
		}
	}
	var msgs []WSMessage
	if r.Messages != nil {
		msgs = make([]WSMessage, len(r.Messages))
		for i, m := range r.Messages {
			msgs[i] = wsMessageFromDomain(m)
		}
	}
	var cl *WSClose
	if r.Close != nil {
		cl = &WSClose{Code: r.Close.Code, Reason: r.Close.Reason}
	}
	return MockTryResult{
		Response: resp, Error: mockCodeErrorFromDomain(r.Error), Logs: r.Logs,
		State: r.State, StateError: mockCodeErrorFromDomain(r.StateError),
		DurationMS: r.DurationMS, Type: r.Type, Events: events, Messages: msgs,
		Close: cl, End: r.End, Simulated: r.Simulated, Sandbox: r.Sandbox,
		ClosedBy: r.ClosedBy,
	}
}

func wsMessageFromDomain(m execution.WSMessage) WSMessage {
	return WSMessage{
		Index: m.Index, Direction: m.Direction, Data: m.Data,
		Binary: m.Binary, Size: m.Size, ElapsedMS: m.ElapsedMS,
	}
}

// MockState é a representação JSON HTTP do estado ativo ou inicial dos mocks.
type MockState struct {
	Running bool   `json:"running"`
	State   string `json:"state"`
	Bytes   int    `json:"bytes"`
	Sandbox string `json:"sandbox,omitempty"`
}

func MockStateFromDomain(s dommock.MockState) MockState {
	return MockState{
		Running: s.Running, State: s.State, Bytes: s.Bytes, Sandbox: s.Sandbox,
	}
}
