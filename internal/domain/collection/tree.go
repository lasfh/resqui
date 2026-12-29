package collection

import (
	"cmp"
	"slices"
)

type TreeNode struct {
	ID     string `json:"id"`
	Type   string `json:"type"` // folder | request
	Name   string `json:"name"`
	Method string `json:"method,omitempty"`
	// Description acompanha a pasta na árvore para que a barra lateral possa
	// mostrar o que ela documenta sem ir buscar cada pasta uma a uma.
	Description string `json:"description,omitempty"`
	// AuthType é o tipo da autenticação de uma pasta (vazio nas requisições).
	// Vem na árvore porque a interface precisa dele em toda pasta da cadeia
	// para mostrar de onde uma requisição herda a auth; sem ele, era um GET
	// por pasta a cada versão da árvore. Só o tipo, nunca os parâmetros: a
	// árvore é lida o tempo todo e não deve carregar credencial.
	AuthType  string      `json:"authType,omitempty"`
	SourceKey string      `json:"sourceKey,omitempty"`
	ParentID  *string     `json:"parentId"`
	Position  int         `json:"position"`
	Children  []*TreeNode `json:"children,omitempty"`
}

// BuildTree monta a árvore a partir das listas planas de pastas e requisições.
// É a ordenação da tela, e por isso também a da exportação e a da rodada de
// coleção: as três partem daqui.
func BuildTree(folders []*Folder, requests []*Request) []*TreeNode {
	nodes := make(map[string]*TreeNode, len(folders))
	for _, f := range folders {
		nodes[f.ID] = &TreeNode{
			ID: f.ID, Type: "folder", Name: f.Name, Description: f.Description,
			AuthType: f.Auth.Type, ParentID: f.ParentID, Position: f.Position,
			Children: []*TreeNode{},
		}
		// Pasta gravada antes de poder ter auth própria vem sem tipo; ela
		// herda (ver Folder.Normalize), e é isso que a interface deve ver.
		if nodes[f.ID].AuthType == "" {
			nodes[f.ID].AuthType = AuthInherit
		}
	}

	roots := []*TreeNode{}
	// Uma pasta cujo pai não foi encontrado é tratada como raiz, para que
	// dados inconsistentes não sumam da interface.
	for _, f := range folders {
		n := nodes[f.ID]
		if f.ParentID != nil {
			if parent, ok := nodes[*f.ParentID]; ok {
				parent.Children = append(parent.Children, n)
				continue
			}
		}
		roots = append(roots, n)
	}

	for _, req := range requests {
		n := &TreeNode{
			ID: req.ID, Type: "request", Name: req.Name, Method: req.Method,
			SourceKey: req.SourceKey, ParentID: req.FolderID, Position: req.Position,
		}
		if req.FolderID != nil {
			if parent, ok := nodes[*req.FolderID]; ok {
				parent.Children = append(parent.Children, n)
				continue
			}
		}
		roots = append(roots, n)
	}

	sortNodes(roots)
	for _, n := range nodes {
		sortNodes(n.Children)
	}
	return roots
}

// sortNodes ordena por posição, com pastas antes de requisições no empate.
func sortNodes(nodes []*TreeNode) {
	slices.SortStableFunc(nodes, func(a, b *TreeNode) int {
		if a.Position != b.Position {
			return cmp.Compare(a.Position, b.Position)
		}
		if a.Type != b.Type {
			switch {
			case a.Type == "folder":
				return -1
			case b.Type == "folder":
				return 1
			}
			return 0
		}
		return cmp.Compare(a.Name, b.Name)
	})
}
