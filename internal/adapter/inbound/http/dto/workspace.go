package dto

import (
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/workspace"
)

// OpenTab é a representação JSON HTTP de uma aba aberta na bancada.
type OpenTab struct {
	ID        string       `json:"id"`
	Draft     Request      `json:"draft"`
	Section   string       `json:"section,omitempty"`
	Dirty     bool         `json:"dirty,omitempty"`
	Changed   []string     `json:"changed,omitempty"`
	Kind      string       `json:"kind,omitempty"`
	Mock      *Mock        `json:"mock,omitempty"`
	ServiceID string       `json:"serviceId,omitempty"`
	Service   *MockService `json:"service,omitempty"`
}

// Workspace é a representação JSON HTTP do estado da bancada do usuário.
type Workspace struct {
	Tabs        []OpenTab `json:"tabs"`
	ActiveTabID string    `json:"activeTabId"`
}

func WorkspaceFromDomain(w workspace.Workspace) Workspace {
	var tabs []OpenTab
	if w.Tabs != nil {
		tabs = make([]OpenTab, len(w.Tabs))
		for i, t := range w.Tabs {
			tabs[i] = OpenTab{
				ID:        t.ID,
				Draft:     *RequestFromDomain(&t.Draft),
				Section:   t.Section,
				Dirty:     t.Dirty,
				Changed:   t.Changed,
				Kind:      t.Kind,
				Mock:      MockFromDomain(t.Mock),
				ServiceID: t.ServiceID,
				Service:   MockServiceFromDomain(t.Service),
			}
		}
	}
	return Workspace{Tabs: tabs, ActiveTabID: w.ActiveTabID}
}

func WorkspaceToDomain(w Workspace) workspace.Workspace {
	var tabs []workspace.OpenTab
	if w.Tabs != nil {
		tabs = make([]workspace.OpenTab, len(w.Tabs))
		for i, t := range w.Tabs {
			var m *dommock.Mock
			if t.Mock != nil {
				mv := MockToDomain(*t.Mock)
				m = &mv
			}
			var s *service.MockService
			if t.Service != nil {
				sv := MockServiceToDomain(*t.Service)
				s = &sv
			}
			tabs[i] = workspace.OpenTab{
				ID:        t.ID,
				Draft:     RequestToDomain(t.Draft),
				Section:   t.Section,
				Dirty:     t.Dirty,
				Changed:   t.Changed,
				Kind:      t.Kind,
				Mock:      m,
				ServiceID: t.ServiceID,
				Service:   s,
			}
		}
	}
	return workspace.Workspace{Tabs: tabs, ActiveTabID: w.ActiveTabID}
}
