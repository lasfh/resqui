package ai

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/shared"
)

const (
	chatJSON = `{"entries":[{"id":"e1","at":"2026-12-21T18:00:00Z","prompt":"crie o CRUD","status":"ok","notes":"usei express",` +
		`"warnings":["sem banco"],"error":"falhou","provider":"openai","model":"gpt","durationMs":1200,"changes":[{"path":"server.js","kind":"new"}],` +
		`"applied":true,"discarded":true,"targets":2,"console":true,"fresh":true},` +
		`{"id":"e2","at":"2026-12-21T18:00:00Z","prompt":"p","status":"error"},{"id":"","at":"","prompt":"","status":""}]}`
	emptyChatJSON = `{"entries":[]}`
	chatBodyJSON  = `{"entries":[{"id":"e1","at":"2026-12-21T18:00:00Z","prompt":"p","status":"ok"},{"id":"e2","at":"2026-12-21T18:00:00Z","prompt":"q","status":"ok"}]}`
)

func sampleChat() ai.AIChat {
	at := shared.NewTimestamp(time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC))
	return ai.AIChat{Entries: []ai.AIChatEntry{
		{ID: "e1", At: at, Prompt: "crie o CRUD", Status: "ok", Notes: "usei express", Warnings: []string{"sem banco"}, Error: "falhou",
			Provider: "openai", Model: "gpt", DurationMS: 1200, Changes: []ai.AIChatChange{{Path: "server.js", Kind: "new"}},
			Applied: true, Discarded: true, Targets: 2, Console: true, Fresh: true},
		{ID: "e2", At: at, Prompt: "p", Status: "error"},
		{},
	}}
}

type fakeChat struct {
	*recorder
	empty bool
}

func (c *fakeChat) reply() ai.AIChat {
	if c.empty {
		return ai.AIChat{Entries: []ai.AIChatEntry{}}
	}
	return sampleChat()
}

func chatIDs(chat ai.AIChat) []string {
	out := make([]string, len(chat.Entries))
	for i, e := range chat.Entries {
		out[i] = e.ID
	}
	return out
}

func (c *fakeChat) CheckClient(ctx context.Context, fromMCP bool) error {
	return c.record(ctx, "CheckClient fromMCP=%t", fromMCP)
}

func (c *fakeChat) GetServiceChat(ctx context.Context, id string, fromMCP bool) (ai.AIChat, error) {
	if err := c.record(ctx, "GetServiceChat %s fromMCP=%t", id, fromMCP); err != nil {
		return ai.AIChat{}, err
	}
	return c.reply(), nil
}

func (c *fakeChat) SaveServiceChat(ctx context.Context, id string, chat ai.AIChat, fromMCP bool) (ai.AIChat, error) {
	if err := c.record(ctx, "SaveServiceChat %s %q fromMCP=%t", id, chatIDs(chat), fromMCP); err != nil {
		return ai.AIChat{}, err
	}
	return c.reply(), nil
}

func (c *fakeChat) DeleteServiceChat(ctx context.Context, id string, fromMCP bool) error {
	return c.record(ctx, "DeleteServiceChat %s fromMCP=%t", id, fromMCP)
}

func (c *fakeChat) GetMockChat(ctx context.Context, id string, fromMCP bool) (ai.AIChat, error) {
	if err := c.record(ctx, "GetMockChat %s fromMCP=%t", id, fromMCP); err != nil {
		return ai.AIChat{}, err
	}
	return c.reply(), nil
}

func (c *fakeChat) SaveMockChat(ctx context.Context, id string, chat ai.AIChat, fromMCP bool) (ai.AIChat, error) {
	if err := c.record(ctx, "SaveMockChat %s %q fromMCP=%t", id, chatIDs(chat), fromMCP); err != nil {
		return ai.AIChat{}, err
	}
	return c.reply(), nil
}

func (c *fakeChat) DeleteMockChat(ctx context.Context, id string, fromMCP bool) error {
	return c.record(ctx, "DeleteMockChat %s fromMCP=%t", id, fromMCP)
}

func TestChatRoutes(t *testing.T) {
	const checked = "CheckClient fromMCP=false"
	owners := []struct {
		name, id        string
		get, save, del  func(*Handler, http.ResponseWriter, *http.Request)
		svc, errContext string
	}{
		{"serviço", "s1", (*Handler).GetServiceChat, (*Handler).SaveServiceChat, (*Handler).DeleteServiceChat, "Service", "buscar serviço"},
		{"mock", "m1", (*Handler).GetMockChat, (*Handler).SaveMockChat, (*Handler).DeleteMockChat, "Mock", "buscar mock"},
	}
	var cases []testCase
	for _, o := range owners {
		gotCall := "Get" + o.svc + "Chat " + o.id + " fromMCP=false"
		saveCall := "Save" + o.svc + "Chat " + o.id + ` ["e1" "e2"] fromMCP=false`
		delCall := "Delete" + o.svc + "Chat " + o.id + " fromMCP=false"
		notFound := o.errContext + ": não encontrado"
		cases = append(cases,
			testCase{
				name: o.name + ": ler a conversa", handle: o.get, method: http.MethodGet, id: o.id,
				status: http.StatusOK, wantBody: chatJSON, wantCalls: []string{gotCall},
			},
			testCase{
				name: o.name + ": ler sem conversa", handle: o.get, method: http.MethodGet, id: o.id, empty: true,
				status: http.StatusOK, wantBody: emptyChatJSON, wantCalls: []string{gotCall},
			},
			testCase{
				name: o.name + ": gravar a conversa", handle: o.save, method: http.MethodPut, id: o.id, body: chatBodyJSON,
				status: http.StatusOK, wantBody: chatJSON, wantCalls: []string{checked, saveCall},
			},
			testCase{
				name: o.name + ": gravar a conversa vazia", handle: o.save, method: http.MethodPut, id: o.id, body: `{"entries":[]}`, empty: true,
				status: http.StatusOK, wantBody: emptyChatJSON, wantCalls: []string{checked, "Save" + o.svc + "Chat " + o.id + " [] fromMCP=false"},
			},
			testCase{
				name: o.name + ": apagar a conversa", handle: o.del, method: http.MethodDelete, id: o.id,
				status: http.StatusNoContent, wantCalls: []string{delCall},
			},
			testCase{
				name: o.name + ": apagar a conversa, com corpo", handle: o.del, method: http.MethodDelete, id: o.id, body: malformedJSON,
				status: http.StatusNoContent, wantCalls: []string{delCall},
			},

			testCase{
				name: o.name + ": ler pelo MCP", handle: o.get, method: http.MethodGet, id: o.id, fromMCP: true,
				errs:   map[string]error{"Get" + o.svc + "Chat": mcpForbidden()},
				status: http.StatusForbidden, wantBody: mcpErrJSON, wantCalls: []string{"Get" + o.svc + "Chat " + o.id + " fromMCP=true"},
			},
			testCase{
				name: o.name + ": gravar pelo MCP, com corpo malformado", handle: o.save, method: http.MethodPut, id: o.id, body: `{"entries":`, fromMCP: true,
				errs:   map[string]error{"CheckClient": mcpForbidden()},
				status: http.StatusForbidden, wantBody: mcpErrJSON, wantCalls: []string{"CheckClient fromMCP=true"},
			},
			testCase{
				name: o.name + ": gravar, e o header do MCP chega à operação", handle: o.save, method: http.MethodPut, id: o.id, body: chatBodyJSON, fromMCP: true,
				status: http.StatusOK, wantBody: chatJSON,
				wantCalls: []string{"CheckClient fromMCP=true", "Save" + o.svc + "Chat " + o.id + ` ["e1" "e2"] fromMCP=true`},
			},
			testCase{
				name: o.name + ": apagar pelo MCP", handle: o.del, method: http.MethodDelete, id: o.id, fromMCP: true,
				errs:   map[string]error{"Delete" + o.svc + "Chat": mcpForbidden()},
				status: http.StatusForbidden, wantBody: mcpErrJSON, wantCalls: []string{"Delete" + o.svc + "Chat " + o.id + " fromMCP=true"},
			},

			testCase{
				name: o.name + ": ler de um dono que não existe", handle: o.get, method: http.MethodGet, id: o.id,
				errs:   map[string]error{"Get" + o.svc + "Chat": failErr(apperr.NotFound, notFound)},
				status: http.StatusNotFound, wantBody: `{"error":"` + notFound + `"}`, wantCalls: []string{gotCall},
			},
			testCase{
				name: o.name + ": ler com falha do servidor", handle: o.get, method: http.MethodGet, id: o.id,
				errs:   map[string]error{"Get" + o.svc + "Chat": errors.New("erro que ninguém classificou")},
				status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{gotCall},
			},
			testCase{
				name: o.name + ": gravar para um dono que não existe", handle: o.save, method: http.MethodPut, id: o.id, body: chatBodyJSON,
				errs:   map[string]error{"Save" + o.svc + "Chat": failErr(apperr.NotFound, notFound)},
				status: http.StatusNotFound, wantBody: `{"error":"` + notFound + `"}`, wantCalls: []string{checked, saveCall},
			},
			testCase{
				name: o.name + ": gravar uma conversa que a regra recusa", handle: o.save, method: http.MethodPut, id: o.id, body: chatBodyJSON,
				errs:   map[string]error{"Save" + o.svc + "Chat": failErr(apperr.InvalidInput, "entrada 1: o pedido é obrigatório")},
				status: http.StatusBadRequest, wantBody: `{"error":"entrada 1: o pedido é obrigatório"}`, wantCalls: []string{checked, saveCall},
			},
			testCase{
				name: o.name + ": gravar com falha do servidor", handle: o.save, method: http.MethodPut, id: o.id, body: chatBodyJSON,
				errs:   map[string]error{"Save" + o.svc + "Chat": errors.New("erro que ninguém classificou")},
				status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{checked, saveCall},
			},
			testCase{
				name: o.name + ": a conferência de antes do corpo com falha do servidor", handle: o.save, method: http.MethodPut, id: o.id, body: chatBodyJSON,
				errs:   map[string]error{"CheckClient": errors.New("erro que ninguém classificou")},
				status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{checked},
			},
			testCase{
				name: o.name + ": apagar de um dono que não existe", handle: o.del, method: http.MethodDelete, id: o.id,
				errs:   map[string]error{"Delete" + o.svc + "Chat": failErr(apperr.NotFound, notFound)},
				status: http.StatusNotFound, wantBody: `{"error":"` + notFound + `"}`, wantCalls: []string{delCall},
			},
			testCase{
				name: o.name + ": apagar com falha do servidor", handle: o.del, method: http.MethodDelete, id: o.id,
				errs:   map[string]error{"Delete" + o.svc + "Chat": errors.New("erro que ninguém classificou")},
				status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{delCall},
			},

			testCase{
				name: o.name + ": gravar com corpo malformado", handle: o.save, method: http.MethodPut, id: o.id, body: `{"entries":`,
				status: http.StatusBadRequest, wantBody: eofErrJSON, wantCalls: []string{checked},
			},
			testCase{
				name: o.name + ": gravar com corpo vazio", handle: o.save, method: http.MethodPut, id: o.id,
				status: http.StatusBadRequest, wantBody: emptyErrJSON, wantCalls: []string{checked},
			},
			testCase{
				name: o.name + ": gravar com campo desconhecido", handle: o.save, method: http.MethodPut, id: o.id, body: unknownFieldJSON,
				status: http.StatusBadRequest, wantBody: unknownFieldErrJSON, wantCalls: []string{checked},
			},
			testCase{
				name: o.name + ": gravar com campo desconhecido na entrada", handle: o.save, method: http.MethodPut, id: o.id,
				body:   `{"entries":[{"id":"e1","nome":"x"}]}`,
				status: http.StatusBadRequest, wantBody: unknownFieldErrJSON, wantCalls: []string{checked},
			},
			testCase{
				name: o.name + ": gravar com campo de tipo errado", handle: o.save, method: http.MethodPut, id: o.id, body: `{"entries":"x"}`,
				status:    http.StatusBadRequest,
				wantBody:  `{"error":"corpo inválido: json: cannot unmarshal string into Go struct field AIChat.entries of type []dto.AIChatEntry"}`,
				wantCalls: []string{checked},
			},
			testCase{
				name: o.name + ": gravar com uma data que não é data", handle: o.save, method: http.MethodPut, id: o.id,
				body:      `{"entries":[{"id":"e1","at":"ontem","prompt":"p","status":"ok"}]}`,
				status:    http.StatusBadRequest,
				wantBody:  `{"error":"corpo inválido: parsing time \"ontem\" as \"2006-01-02T15:04:05Z07:00\": cannot parse \"ontem\" as \"2006\""}`,
				wantCalls: []string{checked},
			},
			testCase{
				name: o.name + ": gravar com corpo grande demais", handle: o.save, method: http.MethodPut, id: o.id,
				body:   `{"entries":[{"id":"` + strings.Repeat("a", ai.MaxAIChatBodyBytes) + `"}]}`,
				status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"o corpo passa do limite de 1 MiB"}`, wantCalls: []string{checked},
			},
			testCase{
				name: o.name + ": gravar com o corpo no teto", handle: o.save, method: http.MethodPut, id: o.id,
				body:   atLimit(ai.MaxAIChatBodyBytes),
				status: http.StatusOK, wantBody: chatJSON, wantCalls: []string{checked, "Save" + o.svc + "Chat " + o.id + ` ["e1"] fromMCP=false`},
			},

			// Decodifica apenas o primeiro valor JSON; o restante não é lido.
			testCase{
				name: o.name + ": gravar com lixo depois do corpo", handle: o.save, method: http.MethodPut, id: o.id, body: chatBodyJSON + " lixo",
				status: http.StatusOK, wantBody: chatJSON, wantCalls: []string{checked, saveCall},
			},
			testCase{
				name: o.name + ": gravar com enchimento além do teto", handle: o.save, method: http.MethodPut, id: o.id,
				body:   withPadding(chatBodyJSON, ai.MaxAIChatBodyBytes),
				status: http.StatusOK, wantBody: chatJSON, wantCalls: []string{checked, saveCall},
			},
		)
	}
	runCases(t, cases)
}

func atLimit(limit int) string {
	const prefix, suffix = `{"entries":[{"id":"e1","at":"2026-12-21T18:00:00Z","prompt":"p","status":"ok","notes":"`, `"}]}`
	return prefix + strings.Repeat("n", limit-len(prefix)-len(suffix)) + suffix
}
