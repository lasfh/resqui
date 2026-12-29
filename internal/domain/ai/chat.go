package ai

import (
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Histórico do chat de IA por serviço ou mock: guarda os pedidos e o resumo de
// cada resposta (notas, avisos e arquivos alterados, nunca o conteúdo gerado).
// Não entra na exportação nem é enviado como contexto ao modelo.
const (
	MaxAIChatEntries      = 200
	MaxAIChatEntryIDBytes = 64
	MaxAIChatPromptBytes  = MaxMockGenerationPromptBytes
	MaxAIChatTextBytes    = 16 << 10
	MaxAIChatWarnings     = 50
	MaxAIChatWarningBytes = 1 << 10
	MaxAIChatChanges      = 500
	MaxAIChatPathBytes    = 1 << 10
	MaxAIChatBodyBytes    = 1 << 20
)

// Estados de uma entrada (AIChatEntry.Status).
const (
	AIChatStatusOK        = "ok"
	AIChatStatusError     = "error"
	AIChatStatusCancelled = "cancelled"
)

// Tipos de mudança de uma resposta (AIChatChange.Kind).
const (
	AIChatChangeNew     = "new"
	AIChatChangeChanged = "changed"
	AIChatChangeRemoved = "removed"
)

// AIChatChange é um arquivo que uma resposta mudou.
type AIChatChange struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

// AIChatEntry é um pedido e o resumo da resposta. Só ID, At, Prompt e Status
// são obrigatórios; o resto vem conforme o caso (um erro não tem mudanças, um
// cancelamento não tem nada além do pedido) e some do JSON quando vazio.
type AIChatEntry struct {
	ID         string           `json:"id"`
	At         shared.Timestamp `json:"at"`
	Prompt     string           `json:"prompt"`
	Status     string           `json:"status"`
	Notes      string           `json:"notes,omitempty"`
	Warnings   []string         `json:"warnings,omitempty"`
	Error      string           `json:"error,omitempty"`
	Provider   string           `json:"provider,omitempty"`
	Model      string           `json:"model,omitempty"`
	DurationMS int64            `json:"durationMs,omitempty"`
	Changes    []AIChatChange   `json:"changes,omitempty"`
	Applied    bool             `json:"applied,omitempty"`
	Discarded  bool             `json:"discarded,omitempty"`
	Targets    int              `json:"targets,omitempty"`
	Console    bool             `json:"console,omitempty"`
	// Fresh marca o primeiro pedido de uma conversa nova: a tela desenha o
	// separador antes dele.
	Fresh bool `json:"fresh,omitempty"`
}

// AIChat é o histórico de um dono (serviço ou mock), da entrada mais antiga
// para a mais nova. É também o corpo do PUT e a resposta das rotas.
type AIChat struct {
	Entries []AIChatEntry `json:"entries"`
}

// Sanitized corta os espaços das pontas do que é marca (id, estado, tipo,
// provedor, modelo) — não do texto da pessoa nem do da IA — e zera os
// números negativos, que não têm sentido e não merecem uma recusa. Entries
// nil vira a lista vazia, para o JSON sair sempre como lista.
func (c AIChat) Sanitized() AIChat {
	out := AIChat{Entries: make([]AIChatEntry, 0, len(c.Entries))}
	for _, e := range c.Entries {
		e.ID = strings.TrimSpace(e.ID)
		e.Status = strings.TrimSpace(e.Status)
		e.Provider = strings.TrimSpace(e.Provider)
		e.Model = strings.TrimSpace(e.Model)
		e.DurationMS = max(e.DurationMS, 0)
		e.Targets = max(e.Targets, 0)
		if e.Changes != nil {
			changes := make([]AIChatChange, len(e.Changes))
			for i, m := range e.Changes {
				changes[i] = AIChatChange{Path: strings.TrimSpace(m.Path), Kind: strings.TrimSpace(m.Kind)}
			}
			e.Changes = changes
		}
		out.Entries = append(out.Entries, e)
	}
	return out
}

// Validate confere os limites do histórico (espera-o já saneado), numerando
// as entradas a partir de 1 na mensagem de erro.
func (c AIChat) Validate() error {
	if len(c.Entries) > MaxAIChatEntries {
		return i18n.Errorf("a conversa pode ter até %d entradas", MaxAIChatEntries)
	}
	seen := make(map[string]bool, len(c.Entries))
	for i, e := range c.Entries {
		n := i + 1
		if e.ID == "" || len(e.ID) > MaxAIChatEntryIDBytes {
			return i18n.Errorf("entrada %d: o id é obrigatório e tem até %d bytes", n, MaxAIChatEntryIDBytes)
		}
		// O id é o que a tela usa para regravar o estado de uma entrada: dois
		// iguais marcariam a resposta errada como aplicada.
		if seen[e.ID] {
			return i18n.Errorf("entrada %d: o id %q se repete", n, shared.Shorten(e.ID))
		}
		seen[e.ID] = true
		if e.At.IsZero() {
			return i18n.Errorf("entrada %d: a data é obrigatória", n)
		}
		if e.Prompt == "" {
			return i18n.Errorf("entrada %d: o pedido é obrigatório", n)
		}
		if len(e.Prompt) > MaxAIChatPromptBytes {
			return i18n.Errorf("entrada %d: o pedido passa do limite de %d KiB", n, MaxAIChatPromptBytes>>10)
		}
		switch e.Status {
		case AIChatStatusOK, AIChatStatusError, AIChatStatusCancelled:
		default:
			return i18n.Errorf("entrada %d: estado desconhecido: %q (use ok, error ou cancelled)", n, shared.Shorten(e.Status))
		}
		if len(e.Notes) > MaxAIChatTextBytes {
			return i18n.Errorf("entrada %d: as notas passam do limite de %d KiB", n, MaxAIChatTextBytes>>10)
		}
		if len(e.Error) > MaxAIChatTextBytes {
			return i18n.Errorf("entrada %d: o erro passa do limite de %d KiB", n, MaxAIChatTextBytes>>10)
		}
		if len(e.Warnings) > MaxAIChatWarnings {
			return i18n.Errorf("entrada %d: pode ter até %d avisos", n, MaxAIChatWarnings)
		}
		for _, a := range e.Warnings {
			if len(a) > MaxAIChatWarningBytes {
				return i18n.Errorf("entrada %d: um aviso passa do limite de %d KiB", n, MaxAIChatWarningBytes>>10)
			}
		}
		if len(e.Changes) > MaxAIChatChanges {
			return i18n.Errorf("entrada %d: pode ter até %d mudanças", n, MaxAIChatChanges)
		}
		for _, m := range e.Changes {
			if m.Path == "" || len(m.Path) > MaxAIChatPathBytes {
				return i18n.Errorf("entrada %d: o caminho de uma mudança é obrigatório e tem até %d KiB", n, MaxAIChatPathBytes>>10)
			}
			switch m.Kind {
			case AIChatChangeNew, AIChatChangeChanged, AIChatChangeRemoved:
			default:
				return i18n.Errorf("entrada %d: tipo de mudança desconhecido: %q (use new, changed ou removed)", n, shared.Shorten(m.Kind))
			}
		}
	}
	return nil
}
