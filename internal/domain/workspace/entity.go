// Package workspace define modelos de domínio para a bancada do usuário e abas abertas no editor.
package workspace

import (
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type OpenTab struct {
	// ID é o da requisição salva, "draft:<n>", "mock:<id>" ou "mock:novo:<n>".
	ID    string             `json:"id"`
	Draft collection.Request `json:"draft"`
	// Section guarda a seção aberta no editor por aba (params, headers, body, auth, options).
	Section string `json:"section,omitempty"`
	// Dirty indica rascunho diferente da versão salva (controla acompanhamento em coleções sincronizadas).
	Dirty bool `json:"dirty,omitempty"`
	// Changed lista os campos editados localmente (ausente e vazio são indistinguíveis por omitempty).
	Changed []string `json:"changed,omitempty"`
	// Kind vazio é aba de requisição; OpenTabKindMock e OpenTabKindService identificam as demais.
	Kind string `json:"kind,omitempty"`
	// Mock é o rascunho da aba de mock (sem Dirty, a UI omite corpo e código para não pesar no save).
	Mock      *mock.Mock `json:"mock,omitempty"`
	ServiceID string     `json:"serviceId,omitempty"`
	// Service é enviado apenas quando Dirty (evita gravar até 8 MiB de arquivos em cada save).
	Service *service.MockService `json:"service,omitempty"`
}

// OpenTabKindMock identifica abas de mock (abas de requisição usam Kind vazio).
const OpenTabKindMock = "mock"

// OpenTabKindService identifica abas de serviço em contêiner (MockService).
const OpenTabKindService = "service"

// Normalize normaliza a aba in-place e indica se ela pode ser reaberta
// (descarta tipos desconhecidos, abas de mock sem Mock e abas de serviço sem
// ServiceID nem Service). Em abas de mock e serviço, zera Draft para que
// CleanOrphanFiles não mantenha arquivos órfãos presos no disco.
func (t *OpenTab) Normalize() bool {
	switch t.Kind {
	case "":
		t.Mock = nil
		t.ServiceID, t.Service = "", nil
		t.Draft.Normalize()
		return true
	case OpenTabKindMock:
		if t.Mock == nil {
			return false
		}
		draft := *t.Mock
		draft.Headers = shared.NonNil(draft.Headers)
		t.Mock = &draft
		t.ServiceID, t.Service = "", nil
		t.Draft = collection.Request{}
		t.Draft.Normalize()
		return true
	case OpenTabKindService:
		if t.ServiceID == "" && t.Service == nil {
			return false
		}
		if t.Service != nil {
			draft := *t.Service
			t.Service = &draft
		}
		t.Mock = nil
		t.Draft = collection.Request{}
		t.Draft.Normalize()
		return true
	default:
		return false
	}
}

type Workspace struct {
	Tabs        []OpenTab `json:"tabs"`
	ActiveTabID string    `json:"activeTabId"`
}

// Normalize filtra apenas abas válidas (preservando a ordem e garantindo lista não nula).
func (w *Workspace) Normalize() {
	tabs := make([]OpenTab, 0, len(w.Tabs))
	for i := range w.Tabs {
		if w.Tabs[i].Normalize() {
			tabs = append(tabs, w.Tabs[i])
		}
	}
	w.Tabs = tabs
}
