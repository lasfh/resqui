package collection

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func TestBuildTree(t *testing.T) {
	root, sub, missing := "f-raiz", "f-sub", "f-sumida"
	folders := []*Folder{
		{ID: sub, ParentID: &root, Name: "Sub", Auth: Auth{Type: AuthBearer}},
		{ID: root, Name: "Raiz", Description: "pasta de cima", Position: 1},
		{ID: "f-orfa", ParentID: &missing, Name: "Órfã"},
	}
	requests := []*Request{
		{ID: "r-b", Name: "b", Method: "POST", FolderID: &root},
		{ID: "r-a", Name: "a", Method: "GET", FolderID: &root},
		{ID: "r-solta", Name: "solta", Method: "GET"},
		{ID: "r-orfa", Name: "órfã", Method: "DELETE", FolderID: &missing, Position: 2},
		{ID: "r-sub", Name: "na sub", Method: "PUT", FolderID: &sub, Position: 5},
	}

	got, err := json.Marshal(BuildTree(folders, requests))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		`[{"id":"f-orfa","type":"folder","name":"Órfã","authType":"inherit","parentId":"f-sumida","position":0},`,
		`{"id":"r-solta","type":"request","name":"solta","method":"GET","parentId":null,"position":0},`,
		`{"id":"f-raiz","type":"folder","name":"Raiz","description":"pasta de cima","authType":"inherit","parentId":null,"position":1,"children":[`,
		`{"id":"f-sub","type":"folder","name":"Sub","authType":"bearer","parentId":"f-raiz","position":0,"children":[`,
		`{"id":"r-sub","type":"request","name":"na sub","method":"PUT","parentId":"f-sub","position":5}]},`,
		`{"id":"r-a","type":"request","name":"a","method":"GET","parentId":"f-raiz","position":0},`,
		`{"id":"r-b","type":"request","name":"b","method":"POST","parentId":"f-raiz","position":0}]},`,
		`{"id":"r-orfa","type":"request","name":"órfã","method":"DELETE","parentId":"f-sumida","position":2}]`,
	}, "")
	if string(got) != want {
		t.Errorf("árvore:\n   %s\nquer %s", got, want)
	}

	// Coleção vazia é lista vazia, e não null.
	if empty, _ := json.Marshal(BuildTree(nil, nil)); string(empty) != "[]" {
		t.Errorf("árvore vazia = %s, quer []", empty)
	}
}

func sortNodesLegacy(nodes []*TreeNode) {
	sort.SliceStable(nodes, func(i, j int) bool {
		a, b := nodes[i], nodes[j]
		if a.Position != b.Position {
			return a.Position < b.Position
		}
		if a.Type != b.Type {
			return a.Type == "folder"
		}
		return a.Name < b.Name
	})
}

func TestSortNodesMatchesLegacyOrder(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	for round := range 300 {
		nodes := make([]*TreeNode, rng.IntN(14))
		for i := range nodes {
			nodeType := "folder"
			if rng.IntN(2) == 0 {
				nodeType = "request"
			}
			// Poucas posições e poucos nomes, para haver empate de sobra.
			nodes[i] = &TreeNode{
				ID: strconv.Itoa(i), Type: nodeType, Position: rng.IntN(3),
				Name: string(rune('a' + rng.IntN(3))),
			}
		}
		before, after := slices.Clone(nodes), slices.Clone(nodes)
		sortNodesLegacy(before)
		sortNodes(after)
		if !slices.Equal(before, after) {
			t.Fatalf("rodada %d: a ordem mudou\n antes %s\n agora %s", round, nodeIDs(before), nodeIDs(after))
		}
	}
}

func nodeIDs(nodes []*TreeNode) string {
	var b strings.Builder
	for _, n := range nodes {
		b.WriteString(n.ID + ":" + strconv.Itoa(n.Position) + n.Type[:1] + n.Name + " ")
	}
	return b.String()
}
