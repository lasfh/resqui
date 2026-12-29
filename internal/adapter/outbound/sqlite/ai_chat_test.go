package sqlite

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// chatEntry é uma entrada válida do histórico.
func chatEntry(id, prompt string) ai.AIChatEntry {
	return ai.AIChatEntry{ID: id, At: shared.NewTimestamp(time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC)),
		Prompt: prompt, Status: ai.AIChatStatusOK}
}

// chatOwners cria, numa coleção nova, um serviço e um mock.
func chatOwners(t *testing.T) (*Repository, *collection.Collection, string, string) {
	t.Helper()
	st, col := openWithCollection(t)
	ctx := t.Context()
	svc := testService(col.ID, "api", "/")
	if err := st.CreateService(ctx, &svc); err != nil {
		t.Fatal(err)
	}
	m := &mock.Mock{CollectionID: col.ID, Name: "m", Method: "GET", Path: "/x", Status: 200}
	if err := st.CreateMock(ctx, m); err != nil {
		t.Fatal(err)
	}
	return st, col, svc.ID, m.ID
}

// countChats conta as linhas de ai_chats: a cascata é provada no banco,
// e não só pela leitura (que daria ErrNotFound de qualquer jeito).
func countChats(t *testing.T, st *Repository) int {
	t.Helper()
	var n int
	if err := st.db.QueryRow(`SELECT count(*) FROM ai_chats`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAIChatLifecycle(t *testing.T) {
	st, _, svcID, mockID := chatOwners(t)
	ctx := t.Context()
	type ops struct {
		name   string
		id     string
		read   func(context.Context, string) (ai.AIChat, error)
		save   func(context.Context, string, ai.AIChat) (ai.AIChat, error)
		delete func(context.Context, string) error
	}
	for _, o := range []ops{
		{"serviço", svcID, st.GetServiceAIChat, st.SaveServiceAIChat, st.DeleteServiceAIChat},
		{"mock", mockID, st.GetMockAIChat, st.SaveMockAIChat, st.DeleteMockAIChat},
	} {
		t.Run(o.name, func(t *testing.T) {
			empty, err := o.read(ctx, o.id)
			if err != nil || empty.Entries == nil || len(empty.Entries) != 0 {
				t.Fatalf("ler sem conversa = %+v, %v; queria a lista vazia", empty, err)
			}

			first := chatEntry(" e1 ", "crie o CRUD de "+o.name)
			first.Changes = []ai.AIChatChange{{Path: "server.js", Kind: ai.AIChatChangeNew}}
			first.Warnings = []string{"sem banco"}
			saved, err := o.save(ctx, o.id, ai.AIChat{Entries: []ai.AIChatEntry{first}})
			if err != nil {
				t.Fatal(err)
			}
			if saved.Entries[0].ID != "e1" {
				t.Errorf("a resposta não veio saneada: %+v", saved.Entries[0])
			}
			read, err := o.read(ctx, o.id)
			if err != nil || len(read.Entries) != 1 || read.Entries[0].Prompt != first.Prompt ||
				read.Entries[0].Changes[0].Path != "server.js" || read.Entries[0].Warnings[0] != "sem banco" ||
				!read.Entries[0].At.Equal(first.At.Time) {
				t.Fatalf("lido = %+v, %v", read, err)
			}

			// Regravar troca a lista inteira (a entrada marcada aplicada e uma
			// nova), na mesma linha.
			applied := read.Entries[0]
			applied.Applied = true
			second := chatEntry("e2", "agora com paginação")
			second.Fresh = true
			if _, err := o.save(ctx, o.id, ai.AIChat{Entries: []ai.AIChatEntry{applied, second}}); err != nil {
				t.Fatal(err)
			}
			read, _ = o.read(ctx, o.id)
			if len(read.Entries) != 2 || !read.Entries[0].Applied || !read.Entries[1].Fresh || read.Entries[1].ID != "e2" {
				t.Fatalf("regravado = %+v", read)
			}

			// Uma lista inválida não grava nada.
			if _, err := o.save(ctx, o.id, ai.AIChat{Entries: []ai.AIChatEntry{chatEntry("x", "")}}); err == nil ||
				!strings.Contains(err.Error(), "o pedido é obrigatório") {
				t.Fatalf("gravar inválido = %v", err)
			}
			if read, _ = o.read(ctx, o.id); len(read.Entries) != 2 {
				t.Fatalf("o inválido mexeu no gravado: %+v", read)
			}

			if err := o.delete(ctx, o.id); err != nil {
				t.Fatal(err)
			}
			if read, err = o.read(ctx, o.id); err != nil || len(read.Entries) != 0 {
				t.Fatalf("depois de apagar = %+v, %v", read, err)
			}
			// Apagar de novo, sem conversa, não é erro.
			if err := o.delete(ctx, o.id); err != nil {
				t.Fatalf("apagar sem conversa = %v", err)
			}

			// Dono que não existe: ErrNotFound nas três.
			if _, err := o.read(ctx, "nao-existe"); !errors.Is(err, shared.ErrNotFound) {
				t.Errorf("ler dono inexistente = %v", err)
			}
			if _, err := o.save(ctx, "nao-existe", ai.AIChat{}); !errors.Is(err, shared.ErrNotFound) {
				t.Errorf("gravar dono inexistente = %v", err)
			}
			if err := o.delete(ctx, "nao-existe"); !errors.Is(err, shared.ErrNotFound) {
				t.Errorf("apagar dono inexistente = %v", err)
			}
		})
	}
	if n := countChats(t, st); n != 0 {
		t.Errorf("sobraram %d conversas", n)
	}
}

func TestAIChatSeparateOwners(t *testing.T) {
	st, _, svcID, mockID := chatOwners(t)
	ctx := t.Context()
	if _, err := st.SaveServiceAIChat(ctx, svcID, ai.AIChat{Entries: []ai.AIChatEntry{chatEntry("s", "do serviço")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveMockAIChat(ctx, mockID, ai.AIChat{Entries: []ai.AIChatEntry{chatEntry("m", "do mock")}}); err != nil {
		t.Fatal(err)
	}
	s, _ := st.GetServiceAIChat(ctx, svcID)
	m, _ := st.GetMockAIChat(ctx, mockID)
	if len(s.Entries) != 1 || s.Entries[0].ID != "s" || len(m.Entries) != 1 || m.Entries[0].ID != "m" {
		t.Errorf("serviço = %+v, mock = %+v", s, m)
	}
	if err := st.DeleteMockAIChat(ctx, mockID); err != nil {
		t.Fatal(err)
	}
	if s, _ = st.GetServiceAIChat(ctx, svcID); len(s.Entries) != 1 {
		t.Errorf("apagar a do mock levou a do serviço: %+v", s)
	}
}

func TestAIChatCascadesWithOwner(t *testing.T) {
	ctx := t.Context()
	saveBoth := func(t *testing.T, st *Repository, svcID, mockID string) {
		t.Helper()
		if _, err := st.SaveServiceAIChat(ctx, svcID, ai.AIChat{Entries: []ai.AIChatEntry{chatEntry("s", "p")}}); err != nil {
			t.Fatal(err)
		}
		if _, err := st.SaveMockAIChat(ctx, mockID, ai.AIChat{Entries: []ai.AIChatEntry{chatEntry("m", "p")}}); err != nil {
			t.Fatal(err)
		}
		if n := countChats(t, st); n != 2 {
			t.Fatalf("%d conversas gravadas, queria 2", n)
		}
	}

	t.Run("serviço", func(t *testing.T) {
		st, _, svcID, mockID := chatOwners(t)
		saveBoth(t, st, svcID, mockID)
		if err := st.DeleteService(ctx, svcID); err != nil {
			t.Fatal(err)
		}
		if n := countChats(t, st); n != 1 {
			t.Errorf("%d conversas depois de apagar o serviço, queria 1 (a do mock)", n)
		}
		if _, err := st.GetServiceAIChat(ctx, svcID); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("ler a do serviço apagado = %v", err)
		}
	})
	t.Run("mock", func(t *testing.T) {
		st, _, svcID, mockID := chatOwners(t)
		saveBoth(t, st, svcID, mockID)
		if err := st.DeleteMock(ctx, mockID); err != nil {
			t.Fatal(err)
		}
		if n := countChats(t, st); n != 1 {
			t.Errorf("%d conversas depois de apagar o mock, queria 1 (a do serviço)", n)
		}
	})
	t.Run("coleção", func(t *testing.T) {
		st, col, svcID, mockID := chatOwners(t)
		saveBoth(t, st, svcID, mockID)
		if err := st.DeleteCollection(ctx, col.ID); err != nil {
			t.Fatal(err)
		}
		if n := countChats(t, st); n != 0 {
			t.Errorf("%d conversas depois de apagar a coleção, queria 0", n)
		}
	})
}

func TestAIChatSingleOwnerConstraint(t *testing.T) {
	st, _, svcID, mockID := chatOwners(t)
	now := time.Now().UTC().Format(ts)
	if _, err := st.db.Exec(`INSERT INTO ai_chats (entries, updated_at) VALUES ('[]', ?)`, now); err == nil {
		t.Error("aceitou conversa sem dono")
	}
	if _, err := st.db.Exec(`INSERT INTO ai_chats (service_id, mock_id, entries, updated_at) VALUES (?, ?, '[]', ?)`,
		svcID, mockID, now); err == nil {
		t.Error("aceitou conversa com dois donos")
	}
}
