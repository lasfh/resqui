package dto

import (
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/script"
)

// Environment é a representação JSON HTTP de um ambiente de coleção.
type Environment struct {
	ID           string     `json:"id"`
	CollectionID string     `json:"collectionId"`
	Name         string     `json:"name"`
	Variables    []KeyValue `json:"variables"`
	CreatedAt    Timestamp  `json:"createdAt"`
	UpdatedAt    Timestamp  `json:"updatedAt"`
}

// Globals é a representação JSON HTTP das variáveis globais.
type Globals struct {
	Variables []KeyValue `json:"variables"`
	UpdatedAt Timestamp  `json:"updatedAt"`
}

// UploadedFile é a representação JSON HTTP dos metadados de um arquivo enviado.
type UploadedFile struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Size        int64     `json:"size"`
	ContentType string    `json:"contentType"`
	CreatedAt   Timestamp `json:"createdAt"`
}

func EnvironmentFromDomain(e *environment.Environment) *Environment {
	if e == nil {
		return nil
	}
	return &Environment{
		ID: e.ID, CollectionID: e.CollectionID, Name: e.Name,
		Variables: KeyValuesFromDomain(e.Variables),
		CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func EnvironmentsFromDomain(src []*environment.Environment) []*Environment {
	if src == nil {
		return nil
	}
	out := make([]*Environment, len(src))
	for i, e := range src {
		out[i] = EnvironmentFromDomain(e)
	}
	return out
}

func EnvironmentToDomain(e Environment) environment.Environment {
	return environment.Environment{
		ID: e.ID, CollectionID: e.CollectionID, Name: e.Name,
		Variables: KeyValuesToDomain(e.Variables),
		CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func GlobalsFromDomain(g environment.Globals) Globals {
	return Globals{Variables: KeyValuesFromDomain(g.Variables), UpdatedAt: g.UpdatedAt}
}

func UploadedFileFromDomain(f *environment.UploadedFile) *UploadedFile {
	if f == nil {
		return nil
	}
	return &UploadedFile{
		ID: f.ID, Name: f.Name, Size: f.Size, ContentType: f.ContentType, CreatedAt: f.CreatedAt,
	}
}

// ExecutedRequest é a representação JSON HTTP do instantâneo de uma requisição enviada.
type ExecutedRequest struct {
	Method  string              `json:"method"`
	URL     string              `json:"url"`
	Headers map[string][]string `json:"headers"`
	Body    string              `json:"body,omitempty"`
}

// ResponseCookie é a representação JSON HTTP de uma entrada de header Set-Cookie.
type ResponseCookie struct {
	Name     string    `json:"name"`
	Value    string    `json:"value"`
	Domain   string    `json:"domain,omitempty"`
	Path     string    `json:"path,omitempty"`
	Expires  Timestamp `json:"expires"`
	MaxAge   int       `json:"maxAge,omitempty"`
	Secure   bool      `json:"secure,omitempty"`
	HTTPOnly bool      `json:"httpOnly,omitempty"`
	SameSite string    `json:"sameSite,omitempty"`
	Raw      string    `json:"raw"`
}

// JarCookie é a representação JSON HTTP de um cookie armazenado no jar.
type JarCookie struct {
	Domain    string    `json:"domain"`
	Path      string    `json:"path"`
	Name      string    `json:"name"`
	Value     string    `json:"value"`
	HostOnly  bool      `json:"hostOnly"`
	Secure    bool      `json:"secure,omitempty"`
	HTTPOnly  bool      `json:"httpOnly,omitempty"`
	SameSite  string    `json:"sameSite,omitempty"`
	Expires   Timestamp `json:"expires"`
	UpdatedAt Timestamp `json:"updatedAt"`
}

// SSEEvent é a representação JSON HTTP de um evento Server-Sent Events.
type SSEEvent struct {
	Index     int     `json:"index"`
	Event     string  `json:"event,omitempty"`
	Data      string  `json:"data,omitempty"`
	ID        string  `json:"id,omitempty"`
	Retry     int     `json:"retry,omitempty"`
	Comment   *string `json:"comment,omitempty"`
	ElapsedMS float64 `json:"elapsedMs"`
}

// WSMessage é a representação JSON HTTP de um quadro WebSocket.
type WSMessage struct {
	Index     int     `json:"index"`
	Direction string  `json:"direction"`
	Data      string  `json:"data"`
	Binary    bool    `json:"binary,omitempty"`
	Size      int     `json:"size"`
	ElapsedMS float64 `json:"elapsedMs"`
}

// WSClose é a representação JSON HTTP de um evento de fechamento WebSocket.
type WSClose struct {
	Code   int    `json:"code"`
	Reason string `json:"reason,omitempty"`
}

// Network é a representação JSON HTTP do diagnóstico de conexão e TLS.
type Network struct {
	HTTPVersion   string    `json:"httpVersion,omitempty"`
	LocalAddress  string    `json:"localAddress,omitempty"`
	RemoteAddress string    `json:"remoteAddress,omitempty"`
	Reused        bool      `json:"reused,omitempty"`
	TLSVersion    string    `json:"tlsVersion,omitempty"`
	TLSCipher     string    `json:"tlsCipher,omitempty"`
	CertificateCN string    `json:"certificateCn,omitempty"`
	IssuerCN      string    `json:"issuerCn,omitempty"`
	CertExpiresAt Timestamp `json:"certExpiresAt"`
}

// Timings é a representação JSON HTTP dos tempos de ciclo de vida da requisição.
type Timings struct {
	DNS       float64 `json:"dns,omitempty"`
	Connect   float64 `json:"connect,omitempty"`
	TLS       float64 `json:"tls,omitempty"`
	FirstByte float64 `json:"firstByte,omitempty"`
	Download  float64 `json:"download,omitempty"`
}

// TestResult é a representação JSON HTTP de uma asserção de script de teste.
type TestResult struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Skipped bool   `json:"skipped,omitempty"`
	Error   string `json:"error,omitempty"`
	Phase   string `json:"phase,omitempty"`
}

// ConsoleEntry é a representação JSON HTTP de uma linha de console de script.
type ConsoleEntry struct {
	Level     string  `json:"level"`
	Message   string  `json:"message"`
	Phase     string  `json:"phase,omitempty"`
	ElapsedMS float64 `json:"elapsedMs"`
}

// VariableRef é a representação JSON HTTP de uma variável alterada por script.
type VariableRef struct {
	Scope string `json:"scope"`
	Key   string `json:"key"`
	Unset bool   `json:"unset,omitempty"`
}

// ScriptErrorAt localiza um erro de script por nível, nome, linha e coluna.
type ScriptErrorAt struct {
	Level  string `json:"level"`
	Name   string `json:"name"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

// ScriptReport é a representação JSON HTTP do relatório de execução de scripts.
type ScriptReport struct {
	PreRequestError   string         `json:"preRequestError,omitempty"`
	TestError         string         `json:"testError,omitempty"`
	PreRequestErrorAt *ScriptErrorAt `json:"preRequestErrorAt,omitempty"`
	TestErrorAt       *ScriptErrorAt `json:"testErrorAt,omitempty"`
	Skipped           bool           `json:"skipped,omitempty"`
	Changes           []VariableRef  `json:"changes,omitempty"`
	DurationMS        float64        `json:"durationMs,omitempty"`
	Warnings          []string       `json:"warnings,omitempty"`
}

// GRPCResponse é a representação JSON HTTP do resumo específico de chamadas gRPC.
type GRPCResponse struct {
	Code       int                 `json:"code"`
	CodeName   string              `json:"codeName"`
	Message    string              `json:"message,omitempty"`
	Service    string              `json:"service,omitempty"`
	Method     string              `json:"method,omitempty"`
	StreamType string              `json:"streamType,omitempty"`
	Trailers   map[string][]string `json:"trailers,omitempty"`
}

// Response é a representação JSON HTTP da resposta de uma requisição executada.
type Response struct {
	Status        int                 `json:"status"`
	StatusText    string              `json:"statusText"`
	Headers       map[string][]string `json:"headers"`
	Body          string              `json:"body"`
	BodyBase64    bool                `json:"bodyBase64"`
	BodyCharset   string              `json:"bodyCharset,omitempty"`
	BodyTruncated bool                `json:"bodyTruncated,omitempty"`
	Size          int64               `json:"size"`
	DurationMS    float64             `json:"durationMs"`
	ContentType   string              `json:"contentType"`
	Cookies       []ResponseCookie    `json:"cookies,omitempty"`
	Stream        bool                `json:"stream,omitempty"`
	Events        []SSEEvent          `json:"events,omitempty"`
	EventCount    int                 `json:"eventCount,omitempty"`
	WebSocket     bool                `json:"webSocket,omitempty"`
	Messages      []WSMessage         `json:"messages,omitempty"`
	MessageCount  int                 `json:"messageCount,omitempty"`
	Close         *WSClose            `json:"close,omitempty"`
	GRPC          *GRPCResponse       `json:"grpc,omitempty"`
	Network       *Network            `json:"network,omitempty"`
	Timings       *Timings            `json:"timings,omitempty"`
	Request       ExecutedRequest     `json:"request"`
	Error         string              `json:"error,omitempty"`
	Warnings      []string            `json:"warnings,omitempty"`
	Tests         []TestResult        `json:"tests,omitempty"`
	Console       []ConsoleEntry      `json:"console,omitempty"`
	Script        *ScriptReport       `json:"script,omitempty"`
}

// HistoryEntry é a representação JSON HTTP de um item do histórico de execuções.
type HistoryEntry struct {
	ID         string    `json:"id"`
	RequestID  *string   `json:"requestId"`
	Name       string    `json:"name"`
	Method     string    `json:"method"`
	URL        string    `json:"url"`
	Status     int       `json:"status"`
	DurationMS float64   `json:"durationMs"`
	Size       int64     `json:"size"`
	Response   *Response `json:"response,omitempty"`
	CreatedAt  Timestamp `json:"createdAt"`
}

func JarCookiesFromDomain(src []execution.JarCookie) []JarCookie {
	if src == nil {
		return nil
	}
	out := make([]JarCookie, len(src))
	for i, c := range src {
		out[i] = JarCookie{
			Domain: c.Domain, Path: c.Path, Name: c.Name,
			Value: c.Value, HostOnly: c.HostOnly, Secure: c.Secure, HTTPOnly: c.HTTPOnly,
			SameSite: c.SameSite, Expires: c.Expires, UpdatedAt: c.UpdatedAt,
		}
	}
	return out
}

func ResponseFromDomain(r *execution.Response) *Response {
	if r == nil {
		return nil
	}
	out := &Response{
		Status: r.Status, StatusText: r.StatusText, Headers: r.Headers,
		Body: r.Body, BodyBase64: r.BodyBase64, BodyCharset: r.BodyCharset,
		BodyTruncated: r.BodyTruncated, Size: r.Size, DurationMS: r.DurationMS,
		ContentType: r.ContentType, Stream: r.Stream, EventCount: r.EventCount,
		WebSocket: r.WebSocket, MessageCount: r.MessageCount,
		Request: ExecutedRequest{
			Method: r.Request.Method, URL: r.Request.URL, Headers: r.Request.Headers, Body: r.Request.Body,
		},
		Error: r.Error, Warnings: r.Warnings,
	}
	if r.Cookies != nil {
		out.Cookies = make([]ResponseCookie, len(r.Cookies))
		for i, c := range r.Cookies {
			out.Cookies[i] = ResponseCookie{
				Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path,
				Expires: c.Expires, MaxAge: c.MaxAge, Secure: c.Secure, HTTPOnly: c.HTTPOnly,
				SameSite: c.SameSite, Raw: c.Raw,
			}
		}
	}
	if r.Events != nil {
		out.Events = make([]SSEEvent, len(r.Events))
		for i, ev := range r.Events {
			out.Events[i] = SSEEvent{Index: ev.Index, Event: ev.Event, Data: ev.Data, ID: ev.ID, Retry: ev.Retry, Comment: ev.Comment, ElapsedMS: ev.ElapsedMS}
		}
	}
	if r.Messages != nil {
		out.Messages = make([]WSMessage, len(r.Messages))
		for i, m := range r.Messages {
			out.Messages[i] = WSMessage{Index: m.Index, Direction: m.Direction, Data: m.Data, Binary: m.Binary, Size: m.Size, ElapsedMS: m.ElapsedMS}
		}
	}
	if r.Close != nil {
		out.Close = &WSClose{Code: r.Close.Code, Reason: r.Close.Reason}
	}
	if r.GRPC != nil {
		out.GRPC = &GRPCResponse{
			Code: r.GRPC.Code, CodeName: r.GRPC.CodeName, Message: r.GRPC.Message,
			Service: r.GRPC.Service, Method: r.GRPC.Method,
			StreamType: r.GRPC.StreamType, Trailers: r.GRPC.Trailers,
		}
	}
	if r.Network != nil {
		out.Network = &Network{
			HTTPVersion: r.Network.HTTPVersion, LocalAddress: r.Network.LocalAddress,
			RemoteAddress: r.Network.RemoteAddress, Reused: r.Network.Reused,
			TLSVersion: r.Network.TLSVersion, TLSCipher: r.Network.TLSCipher,
			CertificateCN: r.Network.CertificateCN, IssuerCN: r.Network.IssuerCN,
			CertExpiresAt: r.Network.CertExpiresAt,
		}
	}
	if r.Timings != nil {
		out.Timings = &Timings{
			DNS: r.Timings.DNS, Connect: r.Timings.Connect, TLS: r.Timings.TLS,
			FirstByte: r.Timings.FirstByte, Download: r.Timings.Download,
		}
	}
	if r.Tests != nil {
		out.Tests = make([]TestResult, len(r.Tests))
		for i, tr := range r.Tests {
			out.Tests[i] = TestResult{Name: tr.Name, Passed: tr.Passed, Skipped: tr.Skipped, Error: tr.Error, Phase: tr.Phase}
		}
	}
	if r.Console != nil {
		out.Console = make([]ConsoleEntry, len(r.Console))
		for i, ce := range r.Console {
			out.Console[i] = ConsoleEntry{Level: ce.Level, Message: ce.Message, Phase: ce.Phase, ElapsedMS: ce.ElapsedMS}
		}
	}
	if r.Script != nil {
		out.Script = scriptReportFromDomain(r.Script)
	}
	return out
}

func scriptReportFromDomain(s *script.ScriptReport) *ScriptReport {
	out := &ScriptReport{
		PreRequestError: s.PreRequestError, TestError: s.TestError,
		Skipped: s.Skipped, DurationMS: s.DurationMS, Warnings: s.Warnings,
	}
	if s.PreRequestErrorAt != nil {
		out.PreRequestErrorAt = &ScriptErrorAt{
			Level: s.PreRequestErrorAt.Level, Name: s.PreRequestErrorAt.Name,
			Line: s.PreRequestErrorAt.Line, Column: s.PreRequestErrorAt.Column,
		}
	}
	if s.TestErrorAt != nil {
		out.TestErrorAt = &ScriptErrorAt{
			Level: s.TestErrorAt.Level, Name: s.TestErrorAt.Name,
			Line: s.TestErrorAt.Line, Column: s.TestErrorAt.Column,
		}
	}
	if s.Changes != nil {
		out.Changes = make([]VariableRef, len(s.Changes))
		for i, c := range s.Changes {
			out.Changes[i] = VariableRef{Scope: c.Scope, Key: c.Key, Unset: c.Unset}
		}
	}
	return out
}

func HistoryEntryFromDomain(h *execution.HistoryEntry) *HistoryEntry {
	if h == nil {
		return nil
	}
	return &HistoryEntry{
		ID: h.ID, RequestID: h.RequestID, Name: h.Name, Method: h.Method,
		URL: h.URL, Status: h.Status, DurationMS: h.DurationMS, Size: h.Size,
		Response: ResponseFromDomain(h.Response), CreatedAt: h.CreatedAt,
	}
}

func HistoryEntriesFromDomain(src []*execution.HistoryEntry) []*HistoryEntry {
	if src == nil {
		return nil
	}
	out := make([]*HistoryEntry, len(src))
	for i, h := range src {
		out[i] = HistoryEntryFromDomain(h)
	}
	return out
}
