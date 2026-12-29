package mcp

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/infrastructure/instances"
)

// InstanceInfo descreve uma instância viva do Resqui disponível para troca
// dinâmica dentro de uma sessão MCP.
type InstanceInfo struct {
	ID         string
	Kind       string
	Addr       string
	Token      string
	Workspaces []string
}

// InstanceSource fornece a lista atualizada de instâncias vivas do Resqui.
type InstanceSource interface {
	List() []InstanceInfo
}

type workspaceView struct {
	ID         string   `json:"id"`
	Type       string   `json:"type"`
	Workspaces []string `json:"workspaces,omitempty"`
	Active     bool     `json:"active"`
}

type selectWorkspaceArgs struct {
	ID        string `json:"id,omitempty"`
	Workspace string `json:"workspace,omitempty"`
}

// registerWorkspaces adiciona list_workspaces e select_workspace quando
// uma InstanceSource foi configurada. Ambas ficam disponíveis mesmo em
// -read-only, pois apenas listam metadados não sigilosos e trocam a
// instância alvo da própria sessão MCP.
func (t *tools) registerWorkspaces(s *mcp.Server) {
	if t.instances == nil {
		return
	}
	l := t.locale

	registerTool(s, l, &mcp.Tool{
		Name:        "list_workspaces",
		Title:       i18n.T(l, "Listar workspaces"),
		Description: i18n.T(l, "Lista as instâncias vivas do Resqui (janelas do VS Code e app desktop) com os caminhos de workspace de cada uma e qual está ativa nesta sessão."),
		Annotations: readOnlyAnnotations(),
	}, nil, func(_ context.Context, _ noArgs) (any, error) {
		current := t.cli.CurrentAddress()
		list := t.instances.List()
		out := make([]workspaceView, 0, len(list))
		for _, inst := range list {
			out = append(out, workspaceView{
				ID:         inst.ID,
				Type:       inst.Kind,
				Workspaces: inst.Workspaces,
				Active:     "http://"+reachableAddr(inst.Addr) == current,
			})
		}
		return out, nil
	})

	registerTool(s, l, &mcp.Tool{
		Name:        "select_workspace",
		Title:       i18n.T(l, "Selecionar workspace"),
		Description: i18n.T(l, "Troca a instância ativa desta sessão MCP para outra janela do VS Code ou para o app desktop, pelo id de list_workspaces ou pelo caminho da pasta de workspace."),
		Annotations: readOnlyAnnotations(),
	}, paramDescriptions{
		"id":        i18n.T(l, "id da instância, como vem de list_workspaces"),
		"workspace": i18n.T(l, "caminho da pasta do workspace aberto no VS Code"),
	}, func(ctx context.Context, a selectWorkspaceArgs) (any, error) {
		id := strings.TrimSpace(a.ID)
		ws := strings.TrimSpace(a.Workspace)
		if id == "" && ws == "" {
			return nil, i18n.New("informe id ou workspace")
		}
		list := t.instances.List()
		records := make([]instances.Record, 0, len(list))
		byID := make(map[string]InstanceInfo, len(list))
		for _, inst := range list {
			byID[inst.ID] = inst
			records = append(records, instances.Record{
				ID:         inst.ID,
				Kind:       inst.Kind,
				Addr:       inst.Addr,
				Token:      inst.Token,
				Workspaces: inst.Workspaces,
			})
		}
		var (
			rec instances.Record
			ok  bool
		)
		if id != "" {
			rec, ok = instances.FindByID(records, id)
		} else {
			rec, ok = instances.MatchWorkspace(records, ws)
		}
		if !ok {
			return nil, i18n.New("workspace não encontrado entre as instâncias ativas do Resqui")
		}
		target := byID[rec.ID]
		// Confere que a nova instância responde antes de trocar o alvo da sessão.
		probe := NewClient(target.Addr, target.Token)
		if l != "" {
			probe.SetLocale(l)
		}
		if err := probe.Ping(ctx); err != nil {
			return nil, err
		}
		t.cli.Redirect(target.Addr, target.Token)
		return workspaceView{
			ID:         target.ID,
			Type:       target.Kind,
			Workspaces: target.Workspaces,
			Active:     true,
		}, nil
	})
}
