package sqlite

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// openWithCollection abre um banco novo com uma coleção, para os testes de
// serviço.
func openWithCollection(t *testing.T) (*Repository, *collection.Collection) {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "resqui.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	col := &collection.Collection{Name: "Loja"}
	if err := st.CreateCollection(t.Context(), col); err != nil {
		t.Fatal(err)
	}
	return st, col
}

// testService é um serviço válido da coleção, com dois arquivos.
func testService(collectionID, name, prefix string) service.MockService {
	return service.MockService{
		CollectionID: collectionID, Name: name, PathPrefix: prefix, Enabled: true, Approved: true,
		Mode: service.MockServiceModePreset, Preset: service.ServicePresetNode, Image: "node:lts-alpine", Port: 8080,
		Command: []string{"node", "server.js"}, Env: []service.ServiceEnv{{Name: "TOKEN", Value: "segredo", Secret: true}},
		Files: []service.ServiceFile{
			{Path: "server.js", Content: "console.log('oi')"},
			{Path: "bin/run.sh", Content: "#!/bin/sh\nexec node server.js\n", Executable: true},
		},
	}
}

func TestServicesCRUD(t *testing.T) {
	st, col := openWithCollection(t)
	ctx := t.Context()

	svc := testService(col.ID, "api", "/")
	if err := st.CreateService(ctx, &svc); err != nil {
		t.Fatal(err)
	}
	if svc.ID == "" || svc.Position != 1 || svc.CreatedAt.IsZero() || svc.Workdir != "/app" || svc.BuildNetwork != "auto" {
		t.Fatalf("criado sem os padrões: %+v", svc)
	}

	read, err := st.GetService(ctx, svc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if read.Name != "api" || !read.Enabled || !read.Approved || read.Image != "node:lts-alpine" || read.Port != 8080 ||
		strings.Join(read.Command, " ") != "node server.js" || read.Env[0].Value != "segredo" || !read.Env[0].Secret ||
		read.MemoryMiB != 512 || read.CPUs != 1 || read.ReadyTimeoutSec != 30 || read.CORS != "resqui" {
		t.Errorf("lido = %+v", read)
	}
	// Os arquivos voltam inteiros, em ordem de caminho.
	if len(read.Files) != 2 || read.Files[0].Path != "bin/run.sh" || !read.Files[0].Executable ||
		read.Files[1].Content != "console.log('oi')" || read.Files[1].Executable {
		t.Errorf("arquivos = %+v", read.Files)
	}

	second := testService(col.ID, "auth", "/auth")
	second.Files = nil
	if err := st.CreateService(ctx, &second); err != nil {
		t.Fatal(err)
	}
	if second.Position != 2 {
		t.Errorf("posição do segundo = %d", second.Position)
	}

	list, err := st.ListServices(ctx, col.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != svc.ID || list[1].ID != second.ID {
		t.Fatalf("lista = %+v", list)
	}
	// Sem conteúdo: o tamanho no lugar.
	if f := list[0].Files; len(f) != 2 || f[1].Content != "" || f[1].Size != len("console.log('oi')") || f[0].Size == 0 {
		t.Errorf("arquivos sem conteúdo = %+v", f)
	}
	if list[1].Files != nil {
		t.Errorf("serviço sem arquivo listou %+v", list[1].Files)
	}
	full, err := st.ListServices(ctx, col.ID, true)
	if err != nil || full[0].Files[1].Content != "console.log('oi')" || full[0].Files[1].Size != 0 {
		t.Errorf("lista com conteúdo = %+v, %v", full, err)
	}

	// Atualizar troca tudo, arquivos inclusive; a aprovação, o ligado, a
	// coleção e a criação ficam como estão no banco, mesmo que o corpo diga
	// outra coisa.
	read.Name, read.PathPrefix, read.Approved, read.Enabled, read.CollectionID = "api2", "/v2", false, false, "outra"
	read.Files = []service.ServiceFile{{Path: "main.py", Content: "print(1)"}}
	read.Command = nil
	created := read.CreatedAt
	if err := st.UpdateService(ctx, &read); err != nil {
		t.Fatal(err)
	}
	if !read.Approved || !read.Enabled || read.CollectionID != col.ID || !read.CreatedAt.Equal(created.Time) {
		t.Errorf("a atualização mexeu no que não é dela: %+v", read)
	}
	reread, err := st.GetService(ctx, read.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reread.Name != "api2" || reread.PathPrefix != "/v2" || !reread.Approved || !reread.Enabled || reread.Command != nil ||
		len(reread.Files) != 1 || reread.Files[0].Path != "main.py" || !reread.UpdatedAt.After(created.Time) {
		t.Errorf("relido = %+v", reread)
	}

	if err := st.SetServiceEnabled(ctx, svc.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := st.SetServiceApproved(ctx, svc.ID, false); err != nil {
		t.Fatal(err)
	}
	if reread, _ = st.GetService(ctx, svc.ID); reread.Enabled || reread.Approved || len(reread.Files) != 1 {
		t.Errorf("ligar e aprovar mexeram no resto: %+v", reread)
	}

	if err := st.DeleteService(ctx, svc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetService(ctx, svc.ID); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("depois de apagar: %v", err)
	}
	var files int
	if err := st.db.QueryRowContext(ctx, `SELECT count(*) FROM mock_service_files WHERE service_id = ?`, svc.ID).Scan(&files); err != nil || files != 0 {
		t.Errorf("sobraram %d arquivos (%v)", files, err)
	}
}

func TestServicesErrors(t *testing.T) {
	st, col := openWithCollection(t)
	ctx := t.Context()

	for name, err := range map[string]error{
		"GetService":         func() error { _, err := st.GetService(ctx, "nada"); return err }(),
		"SetServiceApproved": st.SetServiceApproved(ctx, "nada", true),
		"SetServiceEnabled":  st.SetServiceEnabled(ctx, "nada", true),
		"DeleteService":      st.DeleteService(ctx, "nada"),
		"UpdateService": func() error {
			s := testService(col.ID, "x", "/")
			s.ID = "nada"
			return st.UpdateService(ctx, &s)
		}(),
		"CreateService sem coleção": func() error { s := testService("nada", "x", "/"); return st.CreateService(ctx, &s) }(),
	} {
		if !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("%s = %v, queria ErrNotFound", name, err)
		}
	}

	invalid := testService(col.ID, "Nome Ruim", "/")
	if err := st.CreateService(ctx, &invalid); err == nil || !strings.Contains(err.Error(), "o nome do serviço") {
		t.Errorf("serviço inválido = %v", err)
	}

	created := map[string]string{}
	for i, prefix := range []string{"/", "/a", "/b", "/c"} {
		s := testService(col.ID, "s"+string(rune('0'+i)), prefix)
		if err := st.CreateService(ctx, &s); err != nil {
			t.Fatalf("serviço %d: %v", i, err)
		}
		created[s.Name] = s.ID
	}
	fifth := testService(col.ID, "s9", "/z")
	if err := st.CreateService(ctx, &fifth); !errors.Is(err, service.ErrServiceLimit) {
		t.Errorf("quinto serviço = %v", err)
	}

	// O teto é da coleção: outra coleção tem os seus quatro.
	other := &collection.Collection{Name: "Outra"}
	if err := st.CreateCollection(ctx, other); err != nil {
		t.Fatal(err)
	}
	sameName := testService(other.ID, "s0", "/")
	if err := st.CreateService(ctx, &sameName); err != nil {
		t.Errorf("nome e prefixo de outra coleção: %v", err)
	}

	// Liberar uma vaga e tentar nome e prefixo repetidos.
	if err := st.DeleteService(ctx, created["s3"]); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, prefix string }{{"s0", "/novo"}, {"novo", "/a"}} {
		s := testService(col.ID, c.name, c.prefix)
		if err := st.CreateService(ctx, &s); !errors.Is(err, service.ErrServiceConflict) {
			t.Errorf("criar %s em %s = %v, queria ErrServiceConflict", c.name, c.prefix, err)
		}
	}
	// Na atualização, o próprio nome e o próprio prefixo não contam; os de
	// outro serviço, sim.
	s1, err := st.GetService(ctx, created["s1"])
	if err != nil {
		t.Fatal(err)
	}
	s1.Port = 9090
	if err := st.UpdateService(ctx, &s1); err != nil {
		t.Errorf("atualizar mantendo nome e prefixo: %v", err)
	}
	s1.PathPrefix = "/b"
	if err := st.UpdateService(ctx, &s1); !errors.Is(err, service.ErrServiceConflict) {
		t.Errorf("atualizar para o prefixo de outro = %v", err)
	}
	s1.PathPrefix, s1.Name = "/a", "s2"
	if err := st.UpdateService(ctx, &s1); !errors.Is(err, service.ErrServiceConflict) {
		t.Errorf("atualizar para o nome de outro = %v", err)
	}
	// A falha não gravou pela metade: os arquivos continuam.
	if reread, _ := st.GetService(ctx, s1.ID); reread.Name != "s1" || len(reread.Files) != 2 {
		t.Errorf("a atualização recusada gravou: %+v", reread)
	}
}

// UpdateService preserva enabled do banco; só SetServiceEnabled o altera.
func TestUpdateServicePreservesEnabled(t *testing.T) {
	st, col := openWithCollection(t)
	ctx := t.Context()
	svc := testService(col.ID, "api", "/")
	if err := st.CreateService(ctx, &svc); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{false, true} {
		if err := st.SetServiceEnabled(ctx, svc.ID, enabled); err != nil {
			t.Fatal(err)
		}
		body, err := st.GetService(ctx, svc.ID)
		if err != nil {
			t.Fatal(err)
		}
		body.Enabled = !enabled
		files := len(body.Files) + 1
		body.Files = append(body.Files, service.ServiceFile{Path: fmt.Sprintf("novo%v.js", enabled), Content: "1"})
		if err := st.UpdateService(ctx, &body); err != nil {
			t.Fatal(err)
		}
		if body.Enabled != enabled {
			t.Errorf("ligado=%v: a atualização devolveu enabled=%v", enabled, body.Enabled)
		}
		reread, err := st.GetService(ctx, svc.ID)
		if err != nil {
			t.Fatal(err)
		}
		if reread.Enabled != enabled || len(reread.Files) != files {
			t.Errorf("ligado=%v: no banco enabled=%v, %d arquivos (queria %d)", enabled, reread.Enabled, len(reread.Files), files)
		}
	}
}

// AITargets nil preserva os alvos do banco; lista não nula (mesmo vazia) substitui.
func TestServiceAITargets(t *testing.T) {
	st, col := openWithCollection(t)
	ctx := t.Context()
	targets := func(s service.MockService) string { return strings.Join(s.AITargets, ",") }

	svc := testService(col.ID, "api", "/")
	svc.AITargets = []string{" r1 ", "r2", "r1"}
	if err := st.CreateService(ctx, &svc); err != nil {
		t.Fatal(err)
	}
	if targets(svc) != "r1,r2" {
		t.Errorf("criado com AITargets = %q, queria r1,r2 (saneado)", targets(svc))
	}
	read, err := st.GetService(ctx, svc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if targets(read) != "r1,r2" {
		t.Fatalf("relido com AITargets = %q", targets(read))
	}

	// Sem o campo: fica o que está no banco, e volta em svc.
	body := read
	body.AITargets = nil
	body.Files = append(body.Files, service.ServiceFile{Path: "novo.js", Content: "1"})
	if err := st.UpdateService(ctx, &body); err != nil {
		t.Fatal(err)
	}
	if targets(body) != "r1,r2" {
		t.Errorf("a atualização sem o campo devolveu AITargets = %q", targets(body))
	}
	if reread, _ := st.GetService(ctx, svc.ID); targets(reread) != "r1,r2" || len(reread.Files) != 3 {
		t.Errorf("sem o campo: no banco AITargets = %q, %d arquivos", targets(reread), len(reread.Files))
	}

	// Com lista: substitui.
	body.AITargets = []string{"r3"}
	if err := st.UpdateService(ctx, &body); err != nil {
		t.Fatal(err)
	}
	if reread, _ := st.GetService(ctx, svc.ID); targets(body) != "r3" || targets(reread) != "r3" {
		t.Errorf("com lista: devolveu %q, no banco %q", targets(body), targets(reread))
	}

	// A listagem da coleção traz o campo, com e sem o conteúdo dos arquivos.
	for _, withContent := range []bool{false, true} {
		list, err := st.ListServices(ctx, col.ID, withContent)
		if err != nil || len(list) != 1 || targets(list[0]) != "r3" {
			t.Errorf("listagem (conteúdo=%v) = %+v, %v", withContent, list, err)
		}
	}

	// Com a lista vazia: limpa.
	body.AITargets = []string{}
	if err := st.UpdateService(ctx, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.AITargets) != 0 {
		t.Errorf("com a lista vazia devolveu %q", targets(body))
	}
	if reread, _ := st.GetService(ctx, svc.ID); len(reread.AITargets) != 0 {
		t.Errorf("com a lista vazia: no banco ficou %q", targets(reread))
	}

	// Criar sem o campo lê sem alvo nenhum (como a spec gravada antes dele).
	second := testService(col.ID, "auth", "/auth")
	if err := st.CreateService(ctx, &second); err != nil {
		t.Fatal(err)
	}
	if reread, _ := st.GetService(ctx, second.ID); reread.AITargets != nil {
		t.Errorf("serviço criado sem alvos leu %q", reread.AITargets)
	}
}

func TestServicesDeletedWithCollection(t *testing.T) {
	st, col := openWithCollection(t)
	ctx := t.Context()
	s := testService(col.ID, "api", "/")
	if err := st.CreateService(ctx, &s); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteCollection(ctx, col.ID); err != nil {
		t.Fatal(err)
	}
	var services, files int
	_ = st.db.QueryRowContext(ctx, `SELECT count(*) FROM mock_services`).Scan(&services)
	_ = st.db.QueryRowContext(ctx, `SELECT count(*) FROM mock_service_files`).Scan(&files)
	if services != 0 || files != 0 {
		t.Errorf("sobraram %d serviços e %d arquivos", services, files)
	}
	if list, err := st.ListServices(ctx, col.ID, false); err != nil || list == nil || len(list) != 0 {
		t.Errorf("lista da coleção apagada = %v, %v", list, err)
	}
}

func TestServicesSurviveReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "resqui.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	col := &collection.Collection{Name: "Loja"}
	if err := st.CreateCollection(ctx, col); err != nil {
		t.Fatal(err)
	}
	s := testService(col.ID, "api", "/")
	if err := st.CreateService(ctx, &s); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if read, err := st.GetService(ctx, s.ID); err != nil || len(read.Files) != 2 {
		t.Errorf("depois de reabrir: %+v, %v", read, err)
	}
}

func TestServiceIDs(t *testing.T) {
	st, col := openWithCollection(t)
	ctx := t.Context()

	if ids, err := st.ServiceIDs(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("sem serviço nenhum: %q, %v; quer a lista vazia", ids, err)
	}

	other := &collection.Collection{Name: "Estoque"}
	if err := st.CreateCollection(ctx, other); err != nil {
		t.Fatal(err)
	}
	api, auth, stock := testService(col.ID, "api", "/"), testService(col.ID, "auth", "/auth"), testService(other.ID, "api", "/")
	for _, svc := range []*service.MockService{&api, &auth, &stock} {
		if err := st.CreateService(ctx, svc); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, want ...string) {
		t.Helper()
		slices.Sort(want)
		if ids, err := st.ServiceIDs(ctx); err != nil || !slices.Equal(ids, want) {
			t.Errorf("%s: ServiceIDs = %q, %v; quer %q", when, ids, err, want)
		}
	}
	check("três serviços em duas coleções", api.ID, auth.ID, stock.ID)

	if err := st.DeleteService(ctx, auth.ID); err != nil {
		t.Fatal(err)
	}
	check("depois de apagar um serviço", api.ID, stock.ID)
	if err := st.DeleteCollection(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	check("depois de apagar a coleção do outro", api.ID)

	// A falha do banco volta com o contexto de sempre.
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if ids, err := st.ServiceIDs(ctx); err == nil || !strings.HasPrefix(err.Error(), "listar serviços: ") || ids != nil {
		t.Errorf("com o banco fechado: %q, %v; quer o erro de listar serviços", ids, err)
	}
}

func TestDatabaseIDPersistsInDB(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "resqui.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.DatabaseID(ctx)
	if err != nil || !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(id) {
		t.Fatalf("id = %q %v; queria 16 hex", id, err)
	}
	if again, _ := st.DatabaseID(ctx); again != id {
		t.Fatalf("a segunda leitura deu %q, a primeira %q", again, id)
	}
	st.Close()

	// A pasta mudou de lugar: o id vai junto com o arquivo.
	movedDir := filepath.Join(t.TempDir(), "movida")
	if err := os.Rename(dir, movedDir); err != nil {
		t.Fatal(err)
	}
	st, err = Open(filepath.Join(movedDir, "resqui.db"))
	if err != nil {
		t.Fatal(err)
	}
	if reopened, _ := st.DatabaseID(ctx); reopened != id {
		t.Fatalf("depois de mover a pasta, %q; antes, %q", reopened, id)
	}
	st.Close()

	other, err := Open(filepath.Join(t.TempDir(), "resqui.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if otherID, _ := other.DatabaseID(ctx); otherID == id || otherID == "" {
		t.Fatalf("outro banco deu %q; o primeiro, %q", otherID, id)
	}
}
