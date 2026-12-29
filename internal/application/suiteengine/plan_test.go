package suiteengine

import (
	"errors"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/script"
)

func planNames(p []Item) string {
	var out []string
	for _, it := range p {
		out = append(out, strings.Join(append(it.Path(), it.Request.Name), "/"))
	}
	return strings.Join(out, ",")
}

// A vem antes da pasta F1, e D depois de F1a: pastas não têm prioridade.
func treeCN02() []Node {
	r := func(n string) Node { return reqNode(newReq(n, "GET", "/")) }
	return []Node{
		r("A"),
		folderNode("F1", script.Scripts{}, r("B"), folderNode("F1a", script.Scripts{}, r("C")), r("D")),
		r("E"),
		folderNode("F2", script.Scripts{}, r("F")),
	}
}

func TestBuildPlanDepthFirstByPosition(t *testing.T) {
	p, err := BuildPlan(treeCN02(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := planNames(p); got != "A,F1/B,F1/F1a/C,F1/D,E,F2/F" {
		t.Errorf("plano = %s", got)
	}
}

func TestBuildPlanSelection(t *testing.T) {
	r := func(n string) Node { return reqNode(newReq(n, "GET", "/")) }
	// Duas pastas chamadas "Dup": a de primeiro nível vence a aninhada na
	// busca de um nome só, mesmo vindo depois na travessia em profundidade.
	tree := []Node{
		folderNode("F1", script.Scripts{}, r("A"), r("B"), folderNode("Dup", script.Scripts{}, r("dentro"))),
		folderNode("F2", script.Scripts{}, r("C")),
		folderNode("Dup", script.Scripts{}, r("fora")),
		folderNode("Vazia", script.Scripts{}),
		r("R"),
	}
	cases := []struct {
		name    string
		folders []string
		ids     []string
		want    string
		missing string
	}{
		{"pasta", []string{"F1"}, nil, "F1/A,F1/B,F1/Dup/dentro", ""},
		{"requisição", []string{"R"}, nil, "R", ""},
		{"nível antes de profundidade", []string{"Dup"}, nil, "Dup/fora", ""},
		{"pasta vazia existe e não roda nada", []string{"Vazia"}, nil, "", ""},
		{"vários na ordem da coleção", []string{"R", "F1"}, nil, "F1/A,F1/B,F1/Dup/dentro,R", ""},
		{"descendente não entra duas vezes", []string{"F1", "A"}, nil, "F1/A,F1/B,F1/Dup/dentro", ""},
		{"inexistente", []string{"Nope"}, nil, "", `"Nope"`},
		{"um dos vários inexistente", []string{"F1", "Nope"}, nil, "", `"Nope"`},
		{"lista da tela na ordem dada", nil, []string{"R", "C", "A"}, "R,F2/C,F1/A", ""},
		{"lista fora da pasta", []string{"F2"}, []string{"A"}, "", `"A"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := BuildPlan(tree, tc.folders, tc.ids)
			if tc.missing != "" {
				var sel *SelectionError
				if !errors.As(err, &sel) || !strings.Contains(err.Error(), tc.missing) {
					t.Fatalf("erro = %v, quer SelectionError com %s", err, tc.missing)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := planNames(p); got != tc.want {
				t.Errorf("plano = %q, quer %q", got, tc.want)
			}
		})
	}
}

func TestTreeFromFollowsDisplayTree(t *testing.T) {
	parent := "p"
	folders := []*collection.Folder{{ID: "p", Name: "Pasta"}}
	reqs := []*collection.Request{{ID: "r1", Name: "um", FolderID: &parent}, {ID: "r2", Name: "dois"}}
	tree := []*collection.TreeNode{
		{ID: "r2", Type: "request"},
		{ID: "p", Type: "folder", Children: []*collection.TreeNode{{ID: "r1", Type: "request"}, {ID: "sumiu", Type: "request"}}},
	}
	p, err := BuildPlan(TreeFrom(tree, folders, reqs), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := planNames(p); got != "dois,Pasta/um" {
		t.Errorf("plano = %s", got)
	}
}
