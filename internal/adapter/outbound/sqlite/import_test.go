package sqlite

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/transfer"
	"github.com/lasfh/resqui/internal/domain/workspace"
)

// sampleImport monta uma importação com tudo o que o arquivo pode
// trazer: pastas aninhadas intercaladas com requisições, gêmeas de mesmo
// caminho, ambiente, mocks e um fluxo com um passo que aponta para o nada.
func sampleImport() *transfer.Import {
	return &transfer.Import{
		Collection: &collection.Collection{Name: "Loja", Scripts: script.Scripts{PreRequest: "antes()"}},
		Environments: []environment.Environment{
			{Name: "prod", Variables: []shared.KeyValue{{Key: "host", Value: "h", Enabled: true}}},
			{Name: "vazio"},
		},
		Mocks: []mock.Mock{
			{Name: "um", Method: "GET", Path: "/a", Status: 200, Enabled: true},
			{Name: "dois", Method: "GET", Path: "/b", Status: 404, Enabled: true},
		},
		// O primeiro vem ligado e aprovado, como um arquivo forjado traria: a
		// importação tem de zerar os dois.
		Services: []service.MockService{
			{Name: "api", Enabled: true, Approved: true, Mode: service.MockServiceModeImage, Image: "redis:7", Port: 6379,
				Env:   []service.ServiceEnv{{Name: "SENHA", Secret: true}},
				Files: []service.ServiceFile{{Path: "b.txt", Content: "bê"}, {Path: "a/run.sh", Content: "#!/bin/sh\n", Executable: true}}},
			{Name: "auth", Mode: service.MockServiceModePreset, Preset: service.ServicePresetPython, Image: "python:3-alpine",
				Port: 8000, PathPrefix: "/auth"},
		},
		Items: []transfer.ImportNode{
			{Request: &collection.Request{Name: "raiz", URL: "/raiz"}, Ref: "raiz"},
			{Folder: &collection.Folder{Name: "pedidos", Auth: collection.Auth{Type: collection.AuthBearer, Token: "{{t}}"}}, Children: []transfer.ImportNode{
				{Request: &collection.Request{Name: "buscar", Method: "GET", URL: "/pedidos/:id",
					PathVariables: []shared.KeyValue{{Key: "id", Value: "1", Enabled: true}},
					Examples:      []collection.Example{{Name: "achado", Status: 200}, {Name: "sumiu", Status: 404}},
				}, Ref: "pedidos/buscar"},
				{Folder: &collection.Folder{Name: "itens"}, Children: []transfer.ImportNode{
					{Request: &collection.Request{Name: "listar", URL: "/itens"}, Ref: "pedidos/itens/listar"},
				}},
				// Gêmea de "pedidos/buscar": o passo tem de cair na primeira.
				{Request: &collection.Request{Name: "buscar", URL: "/gemea"}, Ref: "pedidos/buscar"},
			}},
		},
		Flows: []transfer.ImportFlow{{
			Flow: &flow.Flow{Name: "caminho"},
			Steps: []transfer.ImportFlowStep{
				{Name: "primeiro", DelayMS: 5, RequestRef: "pedidos/buscar"},
				{RequestRef: "nao/existe"},
				{ContinueOnError: true, RequestRef: "pedidos/itens/listar"},
				{RequestRef: ""},
			},
		}},
	}
}

func TestImportCollectionSavesAll(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	imp := sampleImport()

	res, err := st.ImportCollection(ctx, imp)
	if err != nil {
		t.Fatalf("importar: %v", err)
	}
	col := imp.Collection
	if col.ID == "" || col.Auth.Type != collection.AuthNone || col.Headers == nil || col.Variables == nil {
		t.Fatalf("coleção sem o saneamento de CreateCollection: %+v", col)
	}
	saved, err := st.GetCollection(ctx, col.ID)
	if err != nil || saved.Scripts.PreRequest != "antes()" || !saved.Trusted() {
		t.Fatalf("coleção gravada = %+v, %v", saved, err)
	}

	envs, _ := st.ListEnvironments(ctx, col.ID)
	if len(envs) != 2 || envs[1].Variables == nil {
		t.Errorf("ambientes = %+v", envs)
	}
	mocks, _ := st.ListMocks(ctx, col.ID)
	if len(mocks) != 2 || mocks[0].Name != "um" || mocks[0].Position != 1 || mocks[1].Position != 2 {
		t.Errorf("mocks fora de ordem: %+v", mocks)
	}

	folders, _ := st.ListFolders(ctx, col.ID)
	reqs, _ := st.ListRequests(ctx, col.ID)
	if len(folders) != 2 || len(reqs) != 4 {
		t.Fatalf("árvore com %d pastas e %d requisições", len(folders), len(reqs))
	}
	orders := imp.Items[1].Folder
	items := imp.Items[1].Children[1].Folder
	find := imp.Items[1].Children[0].Request
	listReq := imp.Items[1].Children[1].Children[0].Request
	twin := imp.Items[1].Children[2].Request
	if orders.ParentID != nil || orders.Position != 2 || orders.CollectionID != col.ID {
		t.Errorf("pasta da raiz = %+v", orders)
	}
	if items.ParentID == nil || *items.ParentID != orders.ID || items.Position != 2 {
		t.Errorf("subpasta = %+v", items)
	}
	if imp.Items[0].Request.FolderID != nil || imp.Items[0].Request.Position != 1 {
		t.Errorf("requisição da raiz = %+v", imp.Items[0].Request)
	}
	if listReq.FolderID == nil || *listReq.FolderID != items.ID || twin.Position != 3 {
		t.Errorf("requisições dentro das pastas: listar=%+v gemea=%+v", listReq, twin)
	}
	if p, err := st.GetFolder(ctx, orders.ID); err != nil || p.Auth.Token != "{{t}}" {
		t.Errorf("pasta gravada = %+v, %v", p, err)
	}
	b, err := st.GetRequest(ctx, find.ID)
	if err != nil || b.Method != "GET" || len(b.PathVariables) != 1 || len(b.Examples) != 2 ||
		b.Examples[0].ID == "" || b.Examples[0].ID == b.Examples[1].ID {
		t.Errorf("requisição gravada = %+v, %v", b, err)
	}
	if l, _ := st.GetRequest(ctx, listReq.ID); l.Method != "GET" {
		t.Errorf("método vazio deveria virar GET, veio %q", l.Method)
	}

	flows, _ := st.ListFlows(ctx, col.ID)
	if len(flows) != 1 {
		t.Fatalf("fluxos = %+v", flows)
	}
	steps := flows[0].Steps
	if len(steps) != 2 || steps[0].RequestID != find.ID || steps[0].Name != "primeiro" ||
		steps[0].DelayMS != 5 || steps[1].RequestID != listReq.ID || !steps[1].ContinueOnError ||
		steps[0].ID == "" {
		t.Errorf("passos gravados = %+v (gêmea vence a primeira: %s)", steps, find.ID)
	}
	want := []transfer.MissingFlowStep{{Flow: "caminho", RequestRef: "nao/existe"}, {Flow: "caminho", RequestRef: ""}}
	if len(res.MissingSteps) != 2 || res.MissingSteps[0] != want[0] || res.MissingSteps[1] != want[1] {
		t.Errorf("passos descartados = %+v, quer %+v", res.MissingSteps, want)
	}
}

func TestImportCollectionRollsBackOnFailure(t *testing.T) {
	failures := map[string]func(*transfer.Import){
		"nó sem tipo no meio da árvore": func(imp *transfer.Import) {
			imp.Items[1].Children = append(imp.Items[1].Children, transfer.ImportNode{})
		},
		"nó com os dois tipos": func(imp *transfer.Import) {
			imp.Items = append(imp.Items, transfer.ImportNode{Folder: &collection.Folder{}, Request: &collection.Request{}})
		},
		"fluxo nulo no fim": func(imp *transfer.Import) {
			imp.Flows = append(imp.Flows, transfer.ImportFlow{})
		},
		"quinto serviço": func(imp *transfer.Import) {
			for _, n := range []string{"c", "d", "e"} {
				imp.Services = append(imp.Services, service.MockService{
					Name: n, Mode: service.MockServiceModeImage, Image: "redis:7", Port: 1, PathPrefix: "/" + n})
			}
		},
		"prefixo de serviço repetido": func(imp *transfer.Import) {
			imp.Services[1].PathPrefix = "/"
		},
		"serviço inválido": func(imp *transfer.Import) {
			imp.Services[1].Files = []service.ServiceFile{{Path: "../fora", Content: "x"}}
		},
		"pastas fundas demais": func(imp *transfer.Import) {
			deep := transfer.ImportNode{Request: &collection.Request{Name: "folha"}}
			for range maxImportDepth {
				deep = transfer.ImportNode{Folder: &collection.Folder{Name: "p"}, Children: []transfer.ImportNode{deep}}
			}
			imp.Items = append(imp.Items, deep)
		},
	}
	for name, corrupt := range failures {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			st := newStore(t)
			imp := sampleImport()
			corrupt(imp)
			if _, err := st.ImportCollection(ctx, imp); err == nil {
				t.Fatal("a importação estragada deveria falhar")
			}
			cols, err := st.ListCollections(ctx)
			if err != nil || len(cols) != 0 {
				t.Fatalf("sobrou coleção: %+v, %v", cols, err)
			}
			for _, table := range []string{"folders", "requests", "environments", "mocks", "mock_services", "mock_service_files", "flows"} {
				var n int
				if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil || n != 0 {
					t.Errorf("sobrou %d linhas em %s (%v)", n, table, err)
				}
			}
			// O banco continua usável depois do rollback.
			if _, err := st.ImportCollection(ctx, sampleImport()); err != nil {
				t.Errorf("importar de novo depois da falha: %v", err)
			}
		})
	}
}

func TestImportCollectionAcceptsMaxDepth(t *testing.T) {
	deep := transfer.ImportNode{Request: &collection.Request{Name: "folha"}}
	for range maxImportDepth - 1 {
		deep = transfer.ImportNode{Folder: &collection.Folder{Name: "p"}, Children: []transfer.ImportNode{deep}}
	}
	st := newStore(t)
	if _, err := st.ImportCollection(t.Context(), &transfer.Import{
		Collection: &collection.Collection{Name: "funda"}, Items: []transfer.ImportNode{deep},
	}); err != nil {
		t.Fatalf("%d níveis deveriam passar: %v", maxImportDepth, err)
	}
}

func TestImportCollectionWithoutCollection(t *testing.T) {
	st := newStore(t)
	for _, imp := range []*transfer.Import{nil, {}} {
		if _, err := st.ImportCollection(t.Context(), imp); err == nil {
			t.Errorf("importação sem coleção deveria falhar: %+v", imp)
		}
	}
}

func TestCollectionOrigin(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	c := &collection.Collection{Name: "do agente", Origin: collection.OriginMCP}
	if err := st.CreateCollection(ctx, c); err != nil {
		t.Fatal(err)
	}
	read, err := st.GetCollection(ctx, c.ID)
	if err != nil || read.Origin != collection.OriginMCP || read.Trusted() {
		t.Fatalf("coleção do MCP = %+v, %v", read, err)
	}
	read.Origin = ""
	if err := st.UpdateCollection(ctx, read); err != nil {
		t.Fatal(err)
	}
	if read, _ = st.GetCollection(ctx, c.ID); !read.Trusted() {
		t.Errorf("a pessoa confiou, mas a coleção continua marcada: %q", read.Origin)
	}

	imp := &transfer.Import{Collection: &collection.Collection{Name: "importada pelo agente", Origin: collection.OriginMCP}}
	if _, err := st.ImportCollection(ctx, imp); err != nil {
		t.Fatal(err)
	}
	if read, _ = st.GetCollection(ctx, imp.Collection.ID); read.Trusted() {
		t.Error("a importação perdeu a origem")
	}
	all, _ := st.ListCollections(ctx)
	untrusted := 0
	for _, c := range all {
		if !c.Trusted() {
			untrusted++
		}
	}
	if untrusted != 1 {
		t.Errorf("ListCollections deveria trazer a origem: %d marcadas", untrusted)
	}
}

func TestSaveWorkspaceNormalizesDraft(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	ws := workspace.Workspace{Tabs: []workspace.OpenTab{{
		ID: "draft:1", Draft: collection.Request{Name: "nova", Body: collection.Body{Mode: collection.BodyGraphQL}},
	}}}
	if err := st.SaveWorkspace(ctx, ws); err != nil {
		t.Fatal(err)
	}
	put, _ := json.Marshal(ws)
	read, err := st.GetWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	get, _ := json.Marshal(read)
	if string(put) != string(get) {
		t.Errorf("PUT e GET contam coisas diferentes:\nPUT %s\nGET %s", put, get)
	}
	for _, want := range []string{`"pathVariables":[]`, `"examples":[]`, `"graphql":{"query":""}`, `"auth":{"type":"inherit"}`} {
		if !strings.Contains(string(put), want) {
			t.Errorf("rascunho gravado sem %s: %s", want, put)
		}
	}
	var raw string
	if err := st.db.QueryRowContext(ctx, `SELECT value FROM ui_state WHERE key = 'workspace'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	// folderId nulo é a raiz, e não lista; as listas não podem chegar nulas.
	for _, list := range []string{"headers", "query", "pathVariables", "cookies", "examples"} {
		if strings.Contains(raw, `"`+list+`":null`) {
			t.Errorf("o banco recebeu %s nulo: %s", list, raw)
		}
	}

	if err := st.SaveWorkspace(ctx, workspace.Workspace{}); err != nil {
		t.Fatal(err)
	}
	if err := st.db.QueryRowContext(ctx, `SELECT value FROM ui_state WHERE key = 'workspace'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"tabs":[]`) {
		t.Errorf("bancada sem abas gravada como %s", raw)
	}
}

// '%' e '_' devem ser tratados literalmente (sem curinga LIKE).
func TestDeleteOAuthTokensByPrefix(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	keys := []string{"c1:a", "c1:b", "c10:a", "c%:x", "c_:y", "ç1:z"}
	for _, k := range keys {
		if err := st.PutOAuthToken(ctx, k, []byte("t")); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		prefix  string
		want    int64
		removed []string
	}{
		{"c1:", 2, []string{"c1:a", "c1:b"}},
		{"c%", 1, []string{"c%:x"}},
		{"c_", 1, []string{"c_:y"}},
		{"ç1:", 1, []string{"ç1:z"}},
		{"nada", 0, nil},
	}
	for _, c := range cases {
		n, err := st.DeleteOAuthTokensByPrefix(ctx, c.prefix)
		if err != nil || n != c.want {
			t.Errorf("prefixo %q apagou %d (%v), quer %d", c.prefix, n, err, c.want)
		}
		for _, k := range c.removed {
			if _, ok, _ := st.GetOAuthToken(ctx, k); ok {
				t.Errorf("prefixo %q deixou %q", c.prefix, k)
			}
		}
	}
	if _, ok, _ := st.GetOAuthToken(ctx, "c10:a"); !ok {
		t.Error("o prefixo de c1 apagou o token de c10")
	}
	if _, err := st.DeleteOAuthTokensByPrefix(ctx, ""); err == nil {
		t.Error("prefixo vazio deveria ser recusado")
	}
	if _, ok, _ := st.GetOAuthToken(ctx, "c10:a"); !ok {
		t.Error("o prefixo vazio apagou tokens")
	}
}

// Serviços importados devem nascer sempre desligados e não aprovados.
func TestImportCollectionSavesServicesDisabled(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	imp := sampleImport()
	if _, err := st.ImportCollection(ctx, imp); err != nil {
		t.Fatalf("importar: %v", err)
	}
	if imp.Services[0].ID == "" || imp.Services[0].CollectionID != imp.Collection.ID {
		t.Errorf("o Import deveria voltar com id e coleção: %+v", imp.Services[0])
	}
	services, err := st.ListServices(ctx, imp.Collection.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(services) != 2 || services[0].Name != "api" || services[1].Name != "auth" ||
		services[0].Position != 1 || services[1].Position != 2 {
		t.Fatalf("serviços = %+v", services)
	}
	for _, svc := range services {
		if svc.Enabled || svc.Approved {
			t.Errorf("%s nasceu ligado=%v aprovado=%v, quer os dois falsos", svc.Name, svc.Enabled, svc.Approved)
		}
	}
	api := services[0]
	if len(api.Files) != 2 || api.Files[0].Path != "a/run.sh" || !api.Files[0].Executable || api.Files[1].Content != "bê" {
		t.Errorf("arquivos = %+v", api.Files)
	}
	// O saneamento do repositório vale também aqui: o prefixo vazio virou "/".
	if api.PathPrefix != "/" || api.Workdir != service.DefaultServiceWorkdir || len(api.Env) != 1 || !api.Env[0].Secret {
		t.Errorf("serviço = %+v", api)
	}
}
