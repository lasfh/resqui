package sqlite

import (
	"fmt"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/transfer"
)

// Testes da operação que sai do documento e volta: ela retoma o id que tinha
// (source_removed_requests), e com ele o passo de fluxo volta a valer.

// countRemoved remembers conta as linhas de source_removed_requests da coleção.
func countRemoved(t *testing.T, s *Repository, collectionID string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRowContext(t.Context(),
		`SELECT COUNT(*) FROM source_removed_requests WHERE collection_id = ?`, collectionID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// idsByKey lê as requisições da coleção indexadas pela chave da operação.
func idsByKey(t *testing.T, s *Repository, collectionID string) map[string]string {
	t.Helper()
	rs, err := s.ListRequests(t.Context(), collectionID)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range rs {
		if _, duplicate := out[r.SourceKey]; duplicate {
			t.Errorf("chave repetida: %s", r.SourceKey)
		}
		out[r.SourceKey] = r.ID
	}
	return out
}

func TestSyncCollectionReturningOperationRestoresID(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	res, err := s.SyncCollection(ctx, syncInput("h1", folderNode("p", req("GET /x", "x"), req("GET /y", "y"))))
	if err != nil {
		t.Fatal(err)
	}
	col := res.Collection.ID
	before := idsByKey(t, s, col)
	y := before["GET /y"]
	fl := &flow.Flow{CollectionID: col, Name: "f", Steps: []flow.FlowStep{{RequestID: y}, {RequestID: before["GET /x"]}}}
	if err := s.CreateFlow(ctx, fl); err != nil {
		t.Fatal(err)
	}

	// Sai, volta, sai de novo e volta de novo: sempre o mesmo id.
	for round := range 2 {
		removeHash, restoreHash := []string{"h2", "h4"}[round], []string{"h3", "h5"}[round]
		res, err = s.SyncCollection(ctx, syncInput(removeHash, folderNode("p", req("GET /x", "x"))))
		if err != nil {
			t.Fatal(err)
		}
		if res.RequestsRemoved != 1 || len(res.OrphanFlowSteps) != 1 || res.OrphanFlowSteps[0].Steps != 1 {
			t.Fatalf("volta %d, saída = %+v", round, res)
		}
		if _, err := s.GetRequest(ctx, y); err == nil {
			t.Fatalf("volta %d: a requisição que saiu continua lá", round)
		}
		if n := countRemoved(t, s, col); n != 1 {
			t.Errorf("volta %d: %d lembranças depois da saída, quer 1", round, n)
		}

		res, err = s.SyncCollection(ctx, syncInput(restoreHash, folderNode("p", req("GET /x", "x"), req("GET /y", "y de volta"))))
		if err != nil {
			t.Fatal(err)
		}
		// Para o documento ela entrou: conta como nova.
		if res.RequestsAdded != 1 || res.RequestsRemoved != 0 {
			t.Errorf("volta %d, relato = %+v", round, res)
		}
		if after := idsByKey(t, s, col); after["GET /y"] != y || after["GET /x"] != before["GET /x"] {
			t.Errorf("volta %d: ids = %v, quer %v", round, after, before)
		}
		if r, err := s.GetRequest(ctx, y); err != nil || r.Name != "y de volta" || r.SourceKey != "GET /y" || r.CollectionID != col {
			t.Errorf("volta %d: requisição de volta = %+v, %v", round, r, err)
		}
		if n := countRemoved(t, s, col); n != 0 {
			t.Errorf("volta %d: %d lembranças depois da volta, quer 0 (a lembrança é gasta)", round, n)
		}
	}

	// O passo do fluxo volta a apontar para uma requisição que existe.
	f, err := s.GetFlow(ctx, fl.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range f.Steps {
		if _, err := s.GetRequest(ctx, p.RequestID); err != nil {
			t.Errorf("passo aponta para %s: %v", p.RequestID, err)
		}
	}
}

func TestSyncCollectionReturningTwinsRestoreIDs(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	const k1, k2 = "GET /p/{}", "GET /p/{} #2"
	res, err := s.SyncCollection(ctx, syncInput("h1", req(k1, "a"), req(k2, "b"), req("GET /x", "x")))
	if err != nil {
		t.Fatal(err)
	}
	col := res.Collection.ID
	before := idsByKey(t, s, col)

	if _, err := s.SyncCollection(ctx, syncInput("h2", req("GET /x", "x"))); err != nil {
		t.Fatal(err)
	}
	if n := countRemoved(t, s, col); n != 2 {
		t.Fatalf("%d lembranças, quer 2", n)
	}
	if _, err := s.SyncCollection(ctx, syncInput("h3", req("GET /x", "x"), req(k2, "b"), req(k1, "a"))); err != nil {
		t.Fatal(err)
	}
	if after := idsByKey(t, s, col); after[k1] != before[k1] || after[k2] != before[k2] || len(after) != 3 {
		t.Errorf("ids = %v, quer %v", after, before)
	}

	// Só a segunda sai; depois a primeira; depois as duas voltam.
	if _, err := s.SyncCollection(ctx, syncInput("h4", req(k1, "a"), req("GET /x", "x"))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncCollection(ctx, syncInput("h5", req("GET /x", "x"))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncCollection(ctx, syncInput("h6", req(k2, "b"), req(k1, "a"), req("GET /x", "x"))); err != nil {
		t.Fatal(err)
	}
	if after := idsByKey(t, s, col); after[k1] != before[k1] || after[k2] != before[k2] {
		t.Errorf("ids depois de saírem uma de cada vez = %v, quer %v", after, before)
	}
	if n := countRemoved(t, s, col); n != 0 {
		t.Errorf("%d lembranças, quer 0", n)
	}
}

func TestSyncCollectionMidFailureKeepsRemovedRecord(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	res, err := s.SyncCollection(ctx, syncInput("h1", req("GET /x", "x"), req("GET /y", "y")))
	if err != nil {
		t.Fatal(err)
	}
	col := res.Collection.ID
	y := idsByKey(t, s, col)["GET /y"]
	if _, err := s.SyncCollection(ctx, syncInput("h2", req("GET /x", "x"))); err != nil {
		t.Fatal(err)
	}
	// O nó vazio no fim só é recusado depois de "y" ter voltado.
	if _, err := s.SyncCollection(ctx, syncInput("h3", req("GET /x", "x"), req("GET /y", "y"), transfer.ImportNode{})); err == nil {
		t.Fatal("o nó vazio passou")
	}
	if n := countRemoved(t, s, col); n != 1 {
		t.Fatalf("%d lembranças depois da falha, quer 1", n)
	}
	if _, err := s.SyncCollection(ctx, syncInput("h4", req("GET /x", "x"), req("GET /y", "y"))); err != nil {
		t.Fatal(err)
	}
	if got := idsByKey(t, s, col)["GET /y"]; got != y {
		t.Errorf("id de y = %s, quer %s", got, y)
	}
}

func TestSyncCollectionRemovedIDInUseAssignsNewID(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	res, err := s.SyncCollection(ctx, syncInput("h1", req("GET /x", "x")))
	if err != nil {
		t.Fatal(err)
	}
	col := res.Collection.ID
	x := idsByKey(t, s, col)["GET /x"]
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO source_removed_requests (collection_id, source_key, request_id, removed_at) VALUES (?, 'GET /y', ?, '')`, col, x); err != nil {
		t.Fatal(err)
	}
	res, err = s.SyncCollection(ctx, syncInput("h2", req("GET /x", "x"), req("GET /y", "y")))
	if err != nil || res.RequestsAdded != 1 {
		t.Fatalf("sincronizar = %+v, %v", res, err)
	}
	ids := idsByKey(t, s, col)
	if ids["GET /x"] != x || ids["GET /y"] == "" || ids["GET /y"] == x {
		t.Errorf("ids = %v", ids)
	}
	if n := countRemoved(t, s, col); n != 0 {
		t.Errorf("%d lembranças, quer 0", n)
	}
}

func TestUnlinkAndDeleteForgetRemovedRequests(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	res, err := s.SyncCollection(ctx, syncInput("h1", req("GET /x", "x"), req("GET /y", "y")))
	if err != nil {
		t.Fatal(err)
	}
	oldCol := res.Collection.ID
	y := idsByKey(t, s, oldCol)["GET /y"]
	if _, err := s.SyncCollection(ctx, syncInput("h2", req("GET /x", "x"))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UnlinkCollection(ctx, oldCol); err != nil {
		t.Fatal(err)
	}
	if n := countRemoved(t, s, oldCol); n != 0 {
		t.Errorf("%d lembranças depois de desvincular, quer 0", n)
	}

	res, err = s.SyncCollection(ctx, syncInput("h1", req("GET /x", "x")))
	if err != nil || !res.Created || res.Collection.ID == oldCol {
		t.Fatalf("sincronizar depois de desvincular = %+v, %v", res, err)
	}
	newCol := res.Collection.ID
	if _, err := s.SyncCollection(ctx, syncInput("h2", req("GET /x", "x"), req("GET /y", "y"))); err != nil {
		t.Fatal(err)
	}
	if got := idsByKey(t, s, newCol)["GET /y"]; got == y {
		t.Errorf("a coleção nova herdou o id %s da desvinculada", y)
	}

	if _, err := s.SyncCollection(ctx, syncInput("h3", req("GET /x", "x"))); err != nil {
		t.Fatal(err)
	}
	if n := countRemoved(t, s, newCol); n != 1 {
		t.Fatalf("%d lembranças antes de apagar, quer 1", n)
	}
	if err := s.DeleteCollection(ctx, newCol); err != nil {
		t.Fatal(err)
	}
	if n := countRemoved(t, s, newCol); n != 0 {
		t.Errorf("%d lembranças depois de apagar a coleção, quer 0", n)
	}
}

func TestSyncCollectionAllRemovedExceptOneAndRestored(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	withExamples := func(node transfer.ImportNode, names ...string) transfer.ImportNode {
		for _, n := range names {
			node.Request.Examples = append(node.Request.Examples, collection.Example{Name: n, Status: 200})
		}
		return node
	}
	full := func(hash, version string) *transfer.SyncInput {
		return syncInput(hash,
			folderNode("a", withExamples(req("GET /a1", "a1"+version), "ok"), req("GET /a2", "a2"+version)),
			folderNode("b", folderNode("c", withExamples(req("GET /c1", "c1"+version), "ok", "erro"))),
			req("GET /raiz", "raiz"+version))
	}
	res, err := s.SyncCollection(ctx, full("h1", ""))
	if err != nil {
		t.Fatal(err)
	}
	col := res.Collection.ID
	before := idsByKey(t, s, col)

	res, err = s.SyncCollection(ctx, syncInput("h2", req("GET /raiz", "raiz")))
	if err != nil || res.RequestsRemoved != 3 || res.FoldersRemoved != 3 {
		t.Fatalf("ficar só com a raiz = %+v, %v", res, err)
	}
	res, err = s.SyncCollection(ctx, full("h3", " v2"))
	if err != nil {
		t.Fatal(err)
	}
	if res.RequestsAdded != 3 || res.RequestsUpdated != 1 || res.RequestsRemoved != 0 || res.FoldersAdded != 3 {
		t.Errorf("volta = %+v", res)
	}
	after := idsByKey(t, s, col)
	for k, id := range before {
		if after[k] != id {
			t.Errorf("%s voltou com %s, quer %s", k, after[k], id)
		}
	}
	folders, err := s.ListFolders(ctx, col)
	if err != nil {
		t.Fatal(err)
	}
	folderName := map[string]string{}
	for _, f := range folders {
		folderName[f.ID] = f.Name
	}
	want := map[string]struct {
		name, folder string
		position     int
		examples     int
	}{
		"GET /a1":   {"a1 v2", "a", 1, 1},
		"GET /a2":   {"a2 v2", "a", 2, 0},
		"GET /c1":   {"c1 v2", "c", 1, 2},
		"GET /raiz": {"raiz v2", "", 3, 0},
	}
	for k, q := range want {
		r, err := s.GetRequest(ctx, after[k])
		if err != nil {
			t.Fatal(err)
		}
		p := ""
		if r.FolderID != nil {
			p = folderName[*r.FolderID]
		}
		if r.Name != q.name || p != q.folder || r.Position != q.position || len(r.Examples) != q.examples {
			t.Errorf("%s: nome %q, pasta %q, posição %d, %d exemplos; quer %+v", k, r.Name, p, r.Position, len(r.Examples), q)
		}
	}
	// Os exemplos da que voltou ganharam id na volta e o mantêm: o mesmo
	// documento de novo não muda nada.
	if res, err := s.SyncCollection(ctx, full("h4", " v2")); err != nil || res.RequestsUpdated != 0 || res.RequestsAdded != 0 {
		t.Errorf("repetir o documento = %+v, %v", res, err)
	}
}

func TestSyncCollectionDuplicateReturningKeysDoNotReuseID(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	res, err := s.SyncCollection(ctx, syncInput("h1", req("GET /x", "x"), req("GET /y", "y")))
	if err != nil {
		t.Fatal(err)
	}
	col := res.Collection.ID
	y := idsByKey(t, s, col)["GET /y"]
	if _, err := s.SyncCollection(ctx, syncInput("h2", req("GET /x", "x"))); err != nil {
		t.Fatal(err)
	}
	res, err = s.SyncCollection(ctx, syncInput("h3", req("GET /x", "x"), req("GET /y", "y1"), req("GET /y", "y2")))
	if err != nil || res.RequestsAdded != 2 {
		t.Fatalf("sincronizar = %+v, %v", res, err)
	}
	rs, err := s.ListRequests(ctx, col)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, r := range rs {
		if other, dup := seen[r.ID]; dup {
			t.Errorf("%s e %s com o mesmo id %s", other, r.Name, r.ID)
		}
		seen[r.ID] = r.Name
	}
	if len(rs) != 3 || seen[y] != "y1" {
		t.Errorf("%d requisições; o id de antes ficou com %q, quer y1", len(rs), seen[y])
	}
}

// Sincronizações concorrentes devem preservar IDs e não deixar lembranças; rodar com -race.
func TestSyncCollectionConcurrentRemoveAndRestore(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	full := func(hash string) *transfer.SyncInput {
		return syncInput(hash, req("GET /x", "x"), folderNode("p", req("GET /y", "y"), req("GET /z", "z")))
	}
	res, err := s.SyncCollection(ctx, full("inteiro"))
	if err != nil {
		t.Fatal(err)
	}
	col := res.Collection.ID
	before := idsByKey(t, s, col)
	var wg sync.WaitGroup
	for g := range 6 {
		wg.Go(func() {
			for i := range 20 {
				hash := fmt.Sprintf("%d-%d", g, i)
				in := full(hash)
				switch (g + i) % 3 {
				case 0:
					in = syncInput(hash, req("GET /x", "x"))
				case 1:
					in = syncInput(hash, folderNode("q", req("GET /z", "z")))
				}
				if _, err := s.SyncCollection(ctx, in); err != nil {
					t.Errorf("sincronizar %s: %v", hash, err)
					return
				}
			}
		})
	}
	wg.Wait()
	if _, err := s.SyncCollection(ctx, full("fim")); err != nil {
		t.Fatal(err)
	}
	if after := idsByKey(t, s, col); len(after) != len(before) {
		t.Errorf("ids = %v, quer %v", after, before)
	} else {
		for k, id := range before {
			if after[k] != id {
				t.Errorf("%s ficou com %s, quer %s", k, after[k], id)
			}
		}
	}
	if n := countRemoved(t, s, col); n != 0 {
		t.Errorf("%d lembranças no fim, quer 0", n)
	}
}
