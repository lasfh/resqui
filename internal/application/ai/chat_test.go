package ai

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func chatEntry(id string) ai.AIChatEntry {
	return ai.AIChatEntry{
		ID: id, At: shared.NewTimestamp(time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC)),
		Prompt: "crie o CRUD", Status: ai.AIChatStatusOK,
	}
}

type chatOwner struct {
	name             string
	id, repo, errCtx string
	get              func(s *Service, ctx context.Context, id string, fromMCP bool) (ai.AIChat, error)
	save             func(s *Service, ctx context.Context, id string, chat ai.AIChat, fromMCP bool) (ai.AIChat, error)
	delete           func(s *Service, ctx context.Context, id string, fromMCP bool) error
}

func chatOwners() []chatOwner {
	return []chatOwner{
		{name: "serviço", id: "s1", repo: "Service", errCtx: "buscar serviço",
			get: (*Service).GetServiceChat, save: (*Service).SaveServiceChat, delete: (*Service).DeleteServiceChat},
		{name: "mock", id: "m1", repo: "Mock", errCtx: "buscar mock",
			get: (*Service).GetMockChat, save: (*Service).SaveMockChat, delete: (*Service).DeleteMockChat},
	}
}

func TestChat(t *testing.T) {
	for _, owner := range chatOwners() {
		t.Run(owner.name, func(t *testing.T) {
			c := newFixture()
			s := c.service()

			empty, err := owner.get(s, t.Context(), owner.id, false)
			if err != nil || empty.Entries == nil || len(empty.Entries) != 0 {
				t.Fatalf("sem conversa = %+v, %v; quer a lista vazia", empty, err)
			}

			// O que é marca chega ao banco sem os espaços das pontas: o
			// saneamento vem antes da validação e da gravação.
			dirty := chatEntry(" e1 ")
			dirty.Status, dirty.Provider = " ok ", " openai "
			saved, err := owner.save(s, t.Context(), owner.id, ai.AIChat{Entries: []ai.AIChatEntry{dirty, chatEntry("e2")}}, false)
			if err != nil {
				t.Fatal(err)
			}
			clean := chatEntry("e1")
			clean.Provider = "openai"
			if want := (ai.AIChat{Entries: []ai.AIChatEntry{clean, chatEntry("e2")}}); !reflect.DeepEqual(saved, want) {
				t.Errorf("gravado = %+v, quer %+v", saved, want)
			}
			read, err := owner.get(s, t.Context(), owner.id, false)
			if err != nil || !reflect.DeepEqual(read, saved) {
				t.Errorf("lido = %+v, %v; quer o gravado", read, err)
			}

			if err := owner.delete(s, t.Context(), owner.id, false); err != nil {
				t.Fatal(err)
			}
			c.assertCalls(t,
				"repo.Get"+owner.repo+"AIChat "+owner.id,
				"repo.Save"+owner.repo+"AIChat "+owner.id+` ["e1" "e2"]`,
				"repo.Get"+owner.repo+"AIChat "+owner.id,
				"repo.Delete"+owner.repo+"AIChat "+owner.id)
		})
	}
}

func TestSaveChatReturnsWhatRepositorySaved(t *testing.T) {
	for _, owner := range chatOwners() {
		c := newFixture()
		c.repo.savedChat = &ai.AIChat{Entries: []ai.AIChatEntry{chatEntry("do-repositorio")}}
		saved, err := owner.save(c.service(), t.Context(), owner.id, ai.AIChat{Entries: []ai.AIChatEntry{chatEntry("e1")}}, false)
		if err != nil || !reflect.DeepEqual(saved, *c.repo.savedChat) {
			t.Errorf("%s: gravado = %+v, %v; quer o que o repositório devolveu: %+v", owner.name, saved, err, *c.repo.savedChat)
		}
		c.assertCalls(t, "repo.Save"+owner.repo+"AIChat "+owner.id+` ["e1"]`)
	}
}

func TestInvalidChatDoesNotReachDB(t *testing.T) {
	noPrompt := chatEntry("e1")
	noPrompt.Prompt = ""
	badStatus := chatEntry("e1")
	badStatus.Status = "aplicada"
	cases := []struct {
		name string
		chat ai.AIChat
		err  string
	}{
		{"sem pedido", ai.AIChat{Entries: []ai.AIChatEntry{noPrompt}}, "entrada 1: o pedido é obrigatório"},
		{"estado desconhecido", ai.AIChat{Entries: []ai.AIChatEntry{badStatus}}, `entrada 1: estado desconhecido: "aplicada" (use ok, error ou cancelled)`},
		{"id repetido", ai.AIChat{Entries: []ai.AIChatEntry{chatEntry("a"), chatEntry("a")}}, `entrada 2: o id "a" se repete`},
		// Os espaços saem antes da conferência: o id só de espaços é vazio.
		{"id só de espaços", ai.AIChat{Entries: []ai.AIChatEntry{chatEntry("  ")}}, "entrada 1: o id é obrigatório e tem até 64 bytes"},
	}
	for _, owner := range chatOwners() {
		for _, tc := range cases {
			for _, id := range []string{owner.id, "nao-existe"} {
				t.Run(owner.name+": "+tc.name+" em "+id, func(t *testing.T) {
					c := newFixture()
					_, err := owner.save(c.service(), t.Context(), id, tc.chat, false)
					assertFailure(t, err, apperr.InvalidInput, tc.err)
					c.assertCalls(t)
				})
			}
		}
	}
}

func TestEmptyChatIsEmptyList(t *testing.T) {
	for _, owner := range chatOwners() {
		c := newFixture()
		saved, err := owner.save(c.service(), t.Context(), owner.id, ai.AIChat{}, false)
		if err != nil || saved.Entries == nil || len(saved.Entries) != 0 {
			t.Errorf("%s: gravado = %+v, %v; quer a lista vazia, e não nula", owner.name, saved, err)
		}
		c.assertCalls(t, "repo.Save"+owner.repo+"AIChat "+owner.id+" []")
	}
}

func TestRepositoryErrorsInChat(t *testing.T) {
	for _, owner := range chatOwners() {
		chat := ai.AIChat{Entries: []ai.AIChatEntry{chatEntry("e1")}}
		cases := []struct {
			name, fail string
			call       func(s *Service) error
			callStr    string
		}{
			{"ler", "repo.Get" + owner.repo + "AIChat",
				func(s *Service) error { _, err := owner.get(s, t.Context(), owner.id, false); return err },
				"repo.Get" + owner.repo + "AIChat " + owner.id},
			{"gravar", "repo.Save" + owner.repo + "AIChat",
				func(s *Service) error { _, err := owner.save(s, t.Context(), owner.id, chat, false); return err },
				"repo.Save" + owner.repo + "AIChat " + owner.id + ` ["e1"]`},
			{"apagar", "repo.Delete" + owner.repo + "AIChat",
				func(s *Service) error { return owner.delete(s, t.Context(), owner.id, false) },
				"repo.Delete" + owner.repo + "AIChat " + owner.id},
		}
		for _, tc := range cases {
			t.Run(owner.name+": "+tc.name, func(t *testing.T) {
				assertRepoErrors(t, tc.call, tc.fail, 1, owner.errCtx, []string{tc.callStr})
			})
		}
	}
}

func TestChatForMissingOwner(t *testing.T) {
	for _, owner := range chatOwners() {
		c := newFixture()
		s := c.service()
		_, err := owner.get(s, t.Context(), "nao-existe", false)
		assertFailure(t, err, apperr.NotFound, owner.errCtx+": não encontrado")
		_, err = owner.save(s, t.Context(), "nao-existe", ai.AIChat{Entries: []ai.AIChatEntry{chatEntry("e1")}}, false)
		assertFailure(t, err, apperr.NotFound, owner.errCtx+": não encontrado")
		assertFailure(t, owner.delete(s, t.Context(), "nao-existe", false), apperr.NotFound, owner.errCtx+": não encontrado")
	}
}
