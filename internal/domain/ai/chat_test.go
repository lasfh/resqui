package ai

import (
	"encoding/json"
	"fmt"
	"github.com/lasfh/resqui/internal/domain/shared"
	"strings"
	"testing"
	"time"
)

func validEntry(id string) AIChatEntry {
	return AIChatEntry{ID: id, At: shared.NewTimestamp(time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC)), Prompt: "crie um CRUD", Status: AIChatStatusOK}
}

func TestAIChatValidatesEveryLimit(t *testing.T) {
	many := func(n int) []AIChatEntry {
		out := make([]AIChatEntry, n)
		for i := range out {
			out[i] = validEntry(fmt.Sprintf("e%d", i))
		}
		return out
	}
	with := func(mutate func(*AIChatEntry)) []AIChatEntry {
		e := validEntry("e1")
		mutate(&e)
		return []AIChatEntry{e}
	}
	warnings := func(n, size int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = strings.Repeat("a", size)
		}
		return out
	}
	changes := func(n int, path, kind string) []AIChatChange {
		out := make([]AIChatChange, n)
		for i := range out {
			out[i] = AIChatChange{Path: path, Kind: kind}
		}
		return out
	}
	cases := []struct {
		name    string
		entries []AIChatEntry
		errText string // vazio: tem de passar
	}{
		{"vazia", nil, ""},
		{"200 entradas", many(200), ""},
		{"201 entradas", many(201), "a conversa pode ter até 200 entradas"},
		{"id vazio", with(func(e *AIChatEntry) { e.ID = "" }), "entrada 1: o id é obrigatório e tem até 64 bytes"},
		{"id de 64 bytes", with(func(e *AIChatEntry) { e.ID = strings.Repeat("x", 64) }), ""},
		{"id de 65 bytes", with(func(e *AIChatEntry) { e.ID = strings.Repeat("x", 65) }), "entrada 1: o id é obrigatório"},
		{"id repetido", []AIChatEntry{validEntry("a"), validEntry("b"), validEntry("a")}, `entrada 3: o id "a" se repete`},
		{"sem data", with(func(e *AIChatEntry) { e.At = shared.Timestamp{} }), "entrada 1: a data é obrigatória"},
		{"sem pedido", with(func(e *AIChatEntry) { e.Prompt = "" }), "entrada 1: o pedido é obrigatório"},
		{"pedido de 8 KiB", with(func(e *AIChatEntry) { e.Prompt = strings.Repeat("p", 8<<10) }), ""},
		{"pedido acima de 8 KiB", with(func(e *AIChatEntry) { e.Prompt = strings.Repeat("p", 8<<10+1) }), "entrada 1: o pedido passa do limite de 8 KiB"},
		{"estado vazio", with(func(e *AIChatEntry) { e.Status = "" }), "entrada 1: estado desconhecido"},
		{"estado desconhecido", with(func(e *AIChatEntry) { e.Status = "applied" }), `entrada 1: estado desconhecido: "applied"`},
		{"estado error", with(func(e *AIChatEntry) { e.Status = AIChatStatusError }), ""},
		{"estado cancelled", with(func(e *AIChatEntry) { e.Status = AIChatStatusCancelled }), ""},
		{"notas de 16 KiB", with(func(e *AIChatEntry) { e.Notes = strings.Repeat("n", 16<<10) }), ""},
		{"notas acima de 16 KiB", with(func(e *AIChatEntry) { e.Notes = strings.Repeat("n", 16<<10+1) }), "entrada 1: as notas passam do limite de 16 KiB"},
		{"erro de 16 KiB", with(func(e *AIChatEntry) { e.Error = strings.Repeat("e", 16<<10) }), ""},
		{"erro acima de 16 KiB", with(func(e *AIChatEntry) { e.Error = strings.Repeat("e", 16<<10+1) }), "entrada 1: o erro passa do limite de 16 KiB"},
		{"50 avisos de 1 KiB", with(func(e *AIChatEntry) { e.Warnings = warnings(50, 1<<10) }), ""},
		{"51 avisos", with(func(e *AIChatEntry) { e.Warnings = warnings(51, 1) }), "entrada 1: pode ter até 50 avisos"},
		{"aviso acima de 1 KiB", with(func(e *AIChatEntry) { e.Warnings = warnings(1, 1<<10+1) }), "entrada 1: um aviso passa do limite de 1 KiB"},
		{"500 mudanças", with(func(e *AIChatEntry) { e.Changes = changes(500, "server.js", AIChatChangeNew) }), ""},
		{"501 mudanças", with(func(e *AIChatEntry) { e.Changes = changes(501, "server.js", AIChatChangeNew) }), "entrada 1: pode ter até 500 mudanças"},
		{"caminho de 1 KiB", with(func(e *AIChatEntry) { e.Changes = changes(1, strings.Repeat("c", 1<<10), AIChatChangeRemoved) }), ""},
		{"caminho acima de 1 KiB", with(func(e *AIChatEntry) { e.Changes = changes(1, strings.Repeat("c", 1<<10+1), AIChatChangeNew) }), "entrada 1: o caminho de uma mudança é obrigatório"},
		{"caminho vazio", with(func(e *AIChatEntry) { e.Changes = changes(1, "", AIChatChangeNew) }), "entrada 1: o caminho de uma mudança é obrigatório"},
		{"tipo changed", with(func(e *AIChatEntry) { e.Changes = changes(1, "a.js", AIChatChangeChanged) }), ""},
		{"tipo desconhecido", with(func(e *AIChatEntry) { e.Changes = changes(1, "a.js", "modified") }), `entrada 1: tipo de mudança desconhecido: "modified"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := AIChat{Entries: c.entries}.Sanitized().Validate()
			switch {
			case c.errText == "" && err != nil:
				t.Fatalf("recusou o que vale: %v", err)
			case c.errText != "" && err == nil:
				t.Fatalf("aceitou; queria %q", c.errText)
			case c.errText != "" && !strings.Contains(err.Error(), c.errText):
				t.Fatalf("erro = %q; queria %q", err, c.errText)
			}
		})
	}
}

func TestAIChatSanitized(t *testing.T) {
	e := validEntry(" e1 ")
	e.Status = " ok "
	e.Prompt = "  pedido com espaço  "
	e.Provider, e.Model = " openai ", " gpt "
	e.DurationMS, e.Targets = -5, -1
	e.Changes = []AIChatChange{{Path: " a.js ", Kind: " new "}}
	original := AIChat{Entries: []AIChatEntry{e}}
	s := original.Sanitized()
	got := s.Entries[0]
	if got.ID != "e1" || got.Status != "ok" || got.Provider != "openai" || got.Model != "gpt" ||
		got.Prompt != "  pedido com espaço  " || got.DurationMS != 0 || got.Targets != 0 ||
		got.Changes[0] != (AIChatChange{Path: "a.js", Kind: "new"}) {
		t.Errorf("saneada = %+v", got)
	}
	if original.Entries[0].Changes[0].Path != " a.js " {
		t.Error("o saneamento mexeu na lista de mudanças original")
	}
	if v := (AIChat{}).Sanitized(); v.Entries == nil {
		t.Error("lista nil continuou nil")
	}
}

func TestAIChatContractJSON(t *testing.T) {
	const raw = `{"entries":[{"id":"e1","at":"2026-12-21T18:00:00Z","prompt":"p","status":"ok",
		"notes":"n","warnings":["w"],"error":"x","provider":"openai","model":"m","durationMs":1200,
		"changes":[{"path":"server.js","kind":"changed"}],
		"applied":true,"discarded":false,"targets":2,"console":true,"fresh":true}]}`
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	var c AIChat
	if err := dec.Decode(&c); err != nil {
		t.Fatal(err)
	}
	if err := c.Sanitized().Validate(); err != nil {
		t.Fatal(err)
	}
	e := c.Entries[0]
	if e.DurationMS != 1200 || e.Targets != 2 || !e.Applied || !e.Console || !e.Fresh || e.Changes[0].Kind != "changed" ||
		!e.At.Equal(time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC)) {
		t.Errorf("lido = %+v", e)
	}
	b, err := json.Marshal(AIChat{Entries: []AIChatEntry{validEntry("só")}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"entries":[{"id":"só","at":"2026-12-21T18:00:00Z","prompt":"crie um CRUD","status":"ok"}]}`; string(b) != want {
		t.Errorf("JSON = %s\nquer   %s", b, want)
	}
}
