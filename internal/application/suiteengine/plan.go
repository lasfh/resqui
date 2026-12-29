package suiteengine

import (
	"fmt"
	"slices"
	"strings"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Node representa uma pasta (com Children) ou requisição na ordem da árvore.
type Node struct {
	Folder   *collection.Folder
	Request  *collection.Request
	Children []Node
}

// Item é uma posição do plano junto com sua cadeia de pastas (raiz → folha).
type Item struct {
	Request *collection.Request
	Folders []*collection.Folder
}

// Path são os nomes das pastas da raiz até a requisição, sem a coleção e sem a
// própria requisição: é o "Pasta / Subpasta" que os relatórios escrevem.
func (it Item) Path() []string {
	out := make([]string, len(it.Folders))
	for i, f := range it.Folders {
		out[i] = f.Name
	}
	return out
}

// SelectionError indica itens ausentes na seleção da rodada.
type SelectionError struct {
	Missing  []string
	Requests bool
}

func (e *SelectionError) Error() string { return e.message().Error() }

// Unwrap permite traduzir SelectionError via i18n.Localize mantendo errors.As.
func (e *SelectionError) Unwrap() error { return e.message() }

// message monta a frase inteira, com a lista citada como parâmetro: a ordem
// das palavras muda entre línguas, e a lista não.
func (e *SelectionError) message() error {
	quoted := make([]string, len(e.Missing))
	for i, m := range e.Missing {
		quoted[i] = fmt.Sprintf("%q", m)
	}
	list := strings.Join(quoted, ", ")
	if e.Requests {
		return i18n.Errorf("requisição fora da rodada: %s", list)
	}
	return i18n.Errorf("nenhuma pasta ou requisição encontrada com o nome ou id %s", list)
}

// BuildPlan achata a árvore em profundidade. folders filtra por nome ou ID
// (um alvo busca nível a nível; vários fazem DFS consumindo cada pedido).
// requestIDs, quando presente, restringe e reordena exatamente na ordem dada.
func BuildPlan(tree []Node, folders []string, requestIDs []string) ([]Item, error) {
	plan := []Item{}
	switch len(folders) {
	case 0:
		flatten(tree, nil, &plan)
	case 1:
		node, chain, ok := findBreadthFirst(tree, nil, folders[0])
		if !ok {
			return nil, &SelectionError{Missing: folders}
		}
		flatten([]Node{node}, chain, &plan)
	default:
		pending := slices.Clone(folders)
		selectNodes(tree, nil, false, &pending, &plan)
		if len(pending) > 0 {
			return nil, &SelectionError{Missing: pending}
		}
	}
	if len(requestIDs) == 0 {
		return plan, nil
	}
	byID := make(map[string]Item, len(plan))
	for _, it := range plan {
		byID[it.Request.ID] = it
	}
	chosen := make([]Item, 0, len(requestIDs))
	var missing []string
	for _, id := range requestIDs {
		it, ok := byID[id]
		if !ok {
			missing = append(missing, id)
			continue
		}
		chosen = append(chosen, it)
	}
	if len(missing) > 0 {
		return nil, &SelectionError{Missing: missing, Requests: true}
	}
	return chosen, nil
}

// flatten acrescenta ao plano as requisições de nodes, em profundidade.
func flatten(nodes []Node, chain []*collection.Folder, plan *[]Item) {
	for _, n := range nodes {
		switch {
		case n.Request != nil:
			*plan = append(*plan, Item{Request: n.Request, Folders: slices.Clone(chain)})
		case n.Folder != nil:
			flatten(n.Children, append(slices.Clone(chain), n.Folder), plan)
		}
	}
}

// nodeIDAndName devolve o id e o nome de um nó, seja pasta ou requisição.
func nodeIDAndName(n Node) (id, name string) {
	switch {
	case n.Request != nil:
		return n.Request.ID, n.Request.Name
	case n.Folder != nil:
		return n.Folder.ID, n.Folder.Name
	}
	return "", ""
}

// findBreadthFirst é a busca do --folder com um nome só: primeiro os nós deste
// nível, na ordem; depois, a mesma busca dentro de cada pasta deste nível.
// Devolve o nó e a cadeia de pastas ACIMA dele.
func findBreadthFirst(nodes []Node, chain []*collection.Folder, target string) (Node, []*collection.Folder, bool) {
	for _, n := range nodes {
		if id, name := nodeIDAndName(n); (id != "" && id == target) || name == target {
			return n, chain, true
		}
	}
	for _, n := range nodes {
		if n.Folder == nil {
			continue
		}
		if found, c, ok := findBreadthFirst(n.Children, append(slices.Clone(chain), n.Folder), target); ok {
			return found, c, true
		}
	}
	return Node{}, nil, false
}

// selectNodes é a travessia do --folder com vários nomes. inside diz que um
// ancestral já foi selecionado: a requisição entra, e a busca continua só
// para consumir os pedidos que casarem mais abaixo.
func selectNodes(nodes []Node, chain []*collection.Folder, inside bool, pending *[]string, plan *[]Item) {
	for _, n := range nodes {
		matched := consumeTarget(n, pending) // consome mesmo dentro de uma seleção
		selected := inside || matched
		switch {
		case n.Request != nil:
			if selected {
				*plan = append(*plan, Item{Request: n.Request, Folders: slices.Clone(chain)})
			}
		case n.Folder != nil:
			selectNodes(n.Children, append(slices.Clone(chain), n.Folder), selected, pending, plan)
		}
	}
}

// consumeTarget tira dos pendentes o primeiro pedido que casa com o nó — por id
// antes de por nome — e diz se algum casou.
func consumeTarget(n Node, pending *[]string) bool {
	id, name := nodeIDAndName(n)
	if id != "" {
		if i := slices.Index(*pending, id); i >= 0 {
			*pending = slices.Delete(*pending, i, i+1)
			return true
		}
	}
	if i := slices.Index(*pending, name); i >= 0 {
		*pending = slices.Delete(*pending, i, i+1)
		return true
	}
	return false
}

// TreeFrom converte a árvore ordenada de exibição (collection.TreeNode) em []Node.
func TreeFrom(tree []*collection.TreeNode, folders []*collection.Folder, requests []*collection.Request) []Node {
	byFolderID := make(map[string]*collection.Folder, len(folders))
	for _, f := range folders {
		byFolderID[f.ID] = f
	}
	byReqID := make(map[string]*collection.Request, len(requests))
	for _, r := range requests {
		byReqID[r.ID] = r
	}
	var build func([]*collection.TreeNode) []Node
	build = func(nodes []*collection.TreeNode) []Node {
		out := make([]Node, 0, len(nodes))
		for _, n := range nodes {
			switch n.Type {
			case "folder":
				if f, ok := byFolderID[n.ID]; ok {
					out = append(out, Node{Folder: f, Children: build(n.Children)})
				}
			case "request":
				if r, ok := byReqID[n.ID]; ok {
					out = append(out, Node{Request: r})
				}
			}
		}
		return out
	}
	return build(tree)
}
