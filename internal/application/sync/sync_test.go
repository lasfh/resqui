package sync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/importer"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/openapi"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/transfer"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// fakeRepo é o syncRepo dos testes: devolve a falha combinada para cada método,
// anota cada chamada que recebe, com os argumentos, na ordem, e o contexto com
// que ela chegou, e guarda o que a sincronização mandou gravar.
type fakeRepo struct {
	// failures é o erro que cada método devolve, pelo nome do método.
	failures map[string]error
	// calls é o que o serviço pediu: "Método argumentos".
	calls []string
	// synced é o que SyncCollection recebeu.
	synced *transfer.SyncInput
	// result é o que SyncCollection devolve.
	result transfer.SyncResult
	// collections, folders e requests são o que as leituras da trava acham,
	// pelo id; o que não está nelas não existe.
	collections map[string]*collection.Collection
	folders     map[string]*collection.Folder
	requests    map[string]*collection.Request
	// contexts é o contexto com que cada chamada chegou, na ordem.
	contexts []context.Context
}

// record guarda a chamada e devolve a falha combinada para o método dela (a
// primeira palavra), se houver.
func (r *fakeRepo) record(format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	r.calls = append(r.calls, call)
	method, _, _ := strings.Cut(call, " ")
	return r.failures[method]
}

// SyncCollection guarda o que recebeu e devolve o resultado combinado.
func (r *fakeRepo) SyncCollection(ctx context.Context, in *transfer.SyncInput) (transfer.SyncResult, error) {
	r.contexts = append(r.contexts, ctx)
	if err := r.record("SyncCollection %s", in.Key); err != nil {
		return transfer.SyncResult{}, err
	}
	r.synced = in
	return r.result, nil
}

// unlinkedCol é a coleção que UnlinkCollection devolve.
var unlinkedCol = &collection.Collection{ID: "c1", Name: "Pets"}

// UnlinkCollection anota o id pedido e devolve a coleção de sempre.
func (r *fakeRepo) UnlinkCollection(ctx context.Context, id string) (*collection.Collection, error) {
	r.contexts = append(r.contexts, ctx)
	if err := r.record("UnlinkCollection %s", id); err != nil {
		return nil, err
	}
	return unlinkedCol, nil
}

// GetCollection devolve a coleção de id, ou o não encontrado do repositório.
func (r *fakeRepo) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	r.contexts = append(r.contexts, ctx)
	if err := r.record("GetCollection %s", id); err != nil {
		return nil, err
	}
	if c, ok := r.collections[id]; ok {
		return c, nil
	}
	return nil, shared.ErrNotFound
}

// GetFolder devolve a pasta de id, ou o não encontrado do repositório.
func (r *fakeRepo) GetFolder(ctx context.Context, id string) (*collection.Folder, error) {
	r.contexts = append(r.contexts, ctx)
	if err := r.record("GetFolder %s", id); err != nil {
		return nil, err
	}
	if f, ok := r.folders[id]; ok {
		return f, nil
	}
	return nil, shared.ErrNotFound
}

// GetRequest devolve a requisição de id, ou o não encontrado do repositório.
func (r *fakeRepo) GetRequest(ctx context.Context, id string) (*collection.Request, error) {
	r.contexts = append(r.contexts, ctx)
	if err := r.record("GetRequest %s", id); err != nil {
		return nil, err
	}
	if req, ok := r.requests[id]; ok {
		return req, nil
	}
	return nil, shared.ErrNotFound
}

// assertFailure confere que err é a falha do tipo e com a mensagem dados.
func assertFailure(t *testing.T, err error, kind apperr.Kind, msg string) {
	t.Helper()
	if err == nil {
		t.Fatalf("sem erro; queria %q", msg)
	}
	if err.Error() != msg {
		t.Errorf("mensagem = %q, quer %q", err.Error(), msg)
	}
	if got := apperr.KindOf(err); got != kind {
		t.Errorf("tipo = %d, quer %d", got, kind)
	}
}

// messageIn devolve a mensagem localizada do primeiro *apperr.Error da cadeia.
func messageIn(t *testing.T, err error, l i18n.Locale) string {
	t.Helper()
	var appErr *apperr.Error
	if !errors.As(err, &appErr) {
		t.Fatalf("o erro não tem tipo: %v", err)
	}
	return i18n.Localize(appErr.Err, l)
}

// Os documentos dos testes, como a extensão os mandaria.
const (
	// docPets tem uma pasta (a tag) com uma operação e uma operação solta.
	docPets = `{"openapi":"3.0.3","info":{"title":"Pets","version":"1"},"servers":[{"url":"https://api.exemplo.com"}],` +
		`"paths":{"/pets":{"get":{"tags":["pets"],"summary":"Listar","responses":{"200":{"description":"ok"}}}},` +
		`"/saude":{"get":{"summary":"Saúde","responses":{"200":{"description":"ok"}}}}}}`
	// docTwoServers vira dois ambientes e um aviso que diz isso.
	docTwoServers = `{"openapi":"3.0.3","info":{"title":"Pets","version":"1"},` +
		`"servers":[{"url":"https://a.exemplo.com","description":"Produção"},{"url":"https://b.exemplo.com","description":"Teste"}],` +
		`"paths":{"/pets":{"get":{"summary":"Listar","responses":{"200":{"description":"ok"}}}}}}`
	// docNoTitle ganha o nome do arquivo.
	docNoTitle = `{"openapi":"3.0.3","info":{"version":"1"},"servers":[{"url":"https://api.exemplo.com"}],` +
		`"paths":{"/pets":{"get":{"summary":"Listar","responses":{"200":{"description":"ok"}}}}}}`
	// docBroken é um JSON que acaba no meio: o importador o recusa.
	docBroken = `{"openapi": "3.0.0", "paths": {`
	// docPostman se lê, mas é uma coleção do Postman, e não o documento de
	// uma API.
	docPostman = `{"info": {"name": "P", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"}, "item": []}`
)

// Chave e rótulo do arquivo nos pedidos dos testes.
const (
	// petsKey é a chave do arquivo, como a extensão a manda: a URI dele.
	petsKey = "file:///projeto/api/pets.json"
	// petsPath é o rótulo do arquivo para a tela.
	petsPath = "api/pets.json"
)

// syncRequestOf devolve o pedido de sincronizar o documento dado, com a chave e
// o rótulo de sempre.
func syncRequestOf(content string) dto.SyncRequest {
	return dto.SyncRequest{Key: petsKey, Path: petsPath, Content: content}
}

// fakeImporter faz as vezes do importador (o campo load do serviço):
// devolve o resultado ou o erro combinado, e guarda o que recebeu.
type fakeImporter struct {
	// result é o que o importador devolve quando não há erro.
	result importer.Result
	// err é a falha do importador.
	err error
	// count conta as chamadas.
	count int
	// file e locale são os da última chamada.
	file   string
	locale i18n.Locale
}

// load guarda o nome do arquivo e o idioma, e devolve o combinado.
func (i *fakeImporter) load(_ []byte, fileName string, l i18n.Locale) (importer.Result, error) {
	i.count++
	i.file, i.locale = fileName, l
	return i.result, i.err
}

// sampleAPIResult é o que o importador devolve de um documento de API de uma
// operação só, com os avisos dados.
func sampleAPIResult(warnings ...portable.Warning) importer.Result {
	return importer.Result{
		Kind: portable.KindOpenAPI, Source: importer.SourceOpenAPI,
		Collection: portable.Collection{Name: "Pets", Items: []portable.Node{
			{Type: portable.TypeRequest, Name: "Listar", Method: "GET", URL: "{{baseUrl}}/pets", SourceKey: "GET /pets"},
		}},
		Warnings: warnings,
	}
}

// withImporter devolve o serviço sobre repo com o importador trocado.
func withImporter(repo syncRepo, imp *fakeImporter) *Service {
	s := NewService(repo)
	s.load = imp.load
	return s
}

// formatImportTree escreve a árvore que a sincronização mandou gravar numa
// linha por nó: a pasta, ou a requisição com a Ref e a chave da operação.
func formatImportTree(nodes []transfer.ImportNode, indent string) []string {
	var lines []string
	for _, node := range nodes {
		switch {
		case node.Folder != nil:
			lines = append(lines, indent+"pasta "+node.Folder.Name)
		case node.Request != nil:
			lines = append(lines, indent+"requisição "+node.Request.Name+" ref="+node.Ref+" chave="+node.Request.SourceKey)
		default:
			lines = append(lines, indent+"vazio")
		}
		lines = append(lines, formatImportTree(node.Children, indent+"  ")...)
	}
	return lines
}

// O serviço novo nasce com o importador de verdade: é o mesmo da importação
// comum, para a coleção sincronizada ser idêntica à importada.
func TestNewServiceUsesRealImporter(t *testing.T) {
	loaded, err := NewService(&fakeRepo{}).load([]byte(docPets), "pets.json", i18n.PtBR)
	if err != nil || loaded.Kind != portable.KindOpenAPI || loaded.Collection.Name != "Pets" {
		t.Errorf("load = %+v, %v; quer o documento lido como API", loaded.Kind, err)
	}
}

// A sincronização é da extensão do editor: o servidor MCP é recusado, e a
// recusa não depende de mais nada do pedido.
func TestCheckClient(t *testing.T) {
	s := NewService(&fakeRepo{})
	if err := s.CheckClient(t.Context(), false); err != nil {
		t.Errorf("pela interface = %v, quer nil", err)
	}
	assertFailure(t, s.CheckClient(t.Context(), true), apperr.Forbidden,
		"sincronizar uma coleção com um arquivo é da extensão do editor, não de um agente")
}

// Sync converte o documento com o importador da importação comum e manda
// gravar a coleção, a árvore com a chave de cada operação, o hash do conteúdo
// e o vínculo; e conta na resposta o que o repositório fez, campo a campo.
func TestSync(t *testing.T) {
	col := &collection.Collection{ID: "c1", Name: "Pets"}
	repo := &fakeRepo{result: transfer.SyncResult{
		Collection: col, Created: true,
		RequestsAdded: 1, RequestsUpdated: 2, RequestsRemoved: 3, RequestsTotal: 4,
		FoldersAdded: 5, FoldersRemoved: 6, FoldersTotal: 7,
		VariablesAdded:  []string{"baseUrl"},
		OrphanFlowSteps: []transfer.OrphanFlowSteps{{FlowID: "f1", FlowName: "caminho", Steps: 2}},
	}}
	req := syncRequestOf(docPets)
	req.PreviousKey = "file:///projeto/api/antiga.json"
	out, err := NewService(repo).Sync(t.Context(), req, false)
	if err != nil {
		t.Fatal(err)
	}

	want := dto.SyncResponse{
		Collection: col, Created: true,
		Requests:        dto.RequestCounts{Added: 1, Updated: 2, Removed: 3, Total: 4},
		Folders:         dto.FolderCounts{Added: 5, Removed: 6, Total: 7},
		VariablesAdded:  []string{"baseUrl"},
		OrphanFlowSteps: []dto.OrphanFlowSteps{{FlowID: "f1", FlowName: "caminho", Steps: 2}},
		Warnings:        []string{},
	}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("resposta = %+v\nquer       %+v", out, want)
	}
	if out.Collection != col {
		t.Error("a coleção da resposta não é a que o repositório devolveu")
	}

	if wantCalls := []string{"SyncCollection " + petsKey}; !slices.Equal(repo.calls, wantCalls) {
		t.Fatalf("o repositório recebeu %q, quer %q", repo.calls, wantCalls)
	}
	in := repo.synced
	if in.Key != petsKey || in.PreviousKey != "file:///projeto/api/antiga.json" || in.Path != petsPath {
		t.Errorf("vínculo gravado = %q, %q, %q", in.Key, in.PreviousKey, in.Path)
	}
	// O hash é o do conteúdo como veio, com a versão da conversão na frente.
	sum := sha256.Sum256([]byte(syncVersion + "\x00" + docPets))
	if in.Hash != hex.EncodeToString(sum[:]) {
		t.Errorf("hash = %s, quer o sha256 da versão, um byte zero e o conteúdo", in.Hash)
	}
	if in.Collection.Name != "Pets" || len(in.Collection.Variables) != 1 || in.Collection.Variables[0].Key != "baseUrl" {
		t.Errorf("coleção gravada = %q com as variáveis %+v", in.Collection.Name, in.Collection.Variables)
	}
	// A chave da operação fica em cada requisição: é o que casa as operações
	// de uma versão do documento com a outra.
	tree := []string{
		"pasta pets",
		"  requisição Listar ref=pets/Listar chave=GET /pets",
		"requisição Saúde ref=Saúde chave=GET /saude",
	}
	if got := formatImportTree(in.Items, ""); !slices.Equal(got, tree) {
		t.Errorf("árvore gravada =\n  %s\nquer\n  %s", strings.Join(got, "\n  "), strings.Join(tree, "\n  "))
	}
	if in.Unreadable != nil {
		t.Error("o documento que se lê inteiro não tem operação ilegível")
	}
	if in.OnlyExisting || len(in.Environments) != 0 {
		t.Errorf("OnlyExisting = %v, ambientes = %d; quer criar, e nenhum ambiente", in.OnlyExisting, len(in.Environments))
	}
}

// A operação que o documento traz mas não se lê não está na árvore: o
// repositório recebe como reconhecê-la pela chave, para recusar a
// sincronização que apagaria a requisição gravada dela.
func TestSyncReportsUnreadableOperations(t *testing.T) {
	repo := &fakeRepo{}
	imp := &fakeImporter{result: sampleAPIResult(
		portable.Warning{Code: openapi.CodeServerMissing},
		portable.Warning{Code: openapi.CodeOperationInvalid, Path: "GET /pets/{id}"},
	)}
	if _, err := withImporter(repo, imp).Sync(t.Context(), syncRequestOf("x"), false); err != nil {
		t.Fatal(err)
	}
	unreadable := repo.synced.Unreadable
	if unreadable == nil {
		t.Fatal("o repositório não recebeu as operações ilegíveis")
	}
	if !unreadable("GET /pets/{}") || unreadable("GET /pets") {
		t.Errorf("ilegível: GET /pets/{} = %v (quer true), GET /pets = %v (quer false)", unreadable("GET /pets/{}"), unreadable("GET /pets"))
	}
}

// Só um "create": false explícito proíbe criar: ausente ou true, a coleção
// que não existe nasce.
func TestSyncForbidsCreateOnlyWhenExplicitlyFalse(t *testing.T) {
	cases := []struct {
		name   string
		create *bool
		want   bool // OnlyExisting
	}{
		{"ausente", nil, false},
		{"true", new(true), false},
		{"false", new(false), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			req := syncRequestOf(docPets)
			req.Create = c.create
			if _, err := NewService(repo).Sync(t.Context(), req, false); err != nil {
				t.Fatal(err)
			}
			if got := repo.synced.OnlyExisting; got != c.want {
				t.Errorf("OnlyExisting = %v, quer %v", got, c.want)
			}
		})
	}
}

// As listas da resposta nunca saem nulas: [] no JSON, e não null, mesmo
// quando a sincronização não acrescentou variável, não deixou passo órfão e
// a conversão não avisou nada.
func TestSyncNeverReturnsNilSlices(t *testing.T) {
	out, err := NewService(&fakeRepo{}).Sync(t.Context(), syncRequestOf(docPets), false)
	if err != nil {
		t.Fatal(err)
	}
	if out.VariablesAdded == nil || out.OrphanFlowSteps == nil || out.Warnings == nil {
		t.Errorf("lista nula na resposta: %#v", out)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"collection":null,"created":false,"unchanged":false,"requests":{"added":0,"updated":0,"removed":0,"total":0},` +
		`"folders":{"added":0,"removed":0,"total":0},"variablesAdded":[],"orphanFlowSteps":[],"warnings":[]}`
	if string(raw) != want {
		t.Errorf("JSON = %s\nquer   %s", raw, want)
	}

	// E o importador que não devolve avisos (nil) também não tira a lista.
	imp := &fakeImporter{result: sampleAPIResult()}
	out, err = withImporter(&fakeRepo{result: transfer.SyncResult{Unchanged: true}}, imp).Sync(t.Context(), syncRequestOf("x"), false)
	if err != nil || out.Warnings == nil || !out.Unchanged || out.Created {
		t.Errorf("sem avisos = %#v, %v", out, err)
	}
}

// Os ambientes do documento seguem para o repositório, e os avisos da
// conversão saem na resposta no idioma de quem pediu.
func TestSyncInRequestLocale(t *testing.T) {
	warnings := map[i18n.Locale]string{
		i18n.PtBR: "O documento traz 2 servidores: cada um virou um ambiente, com o seu {{baseUrl}}.",
		i18n.En:   "The document has 2 servers: each one became an environment, with its own {{baseUrl}}.",
		i18n.Es:   "El documento trae 2 servidores: cada uno se convirtió en un entorno, con su propio {{baseUrl}}.",
	}
	for l, want := range warnings {
		t.Run(string(l), func(t *testing.T) {
			repo := &fakeRepo{}
			out, err := NewService(repo).Sync(i18n.WithLocale(t.Context(), l), syncRequestOf(docTwoServers), false)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(out.Warnings, []string{want}) {
				t.Errorf("avisos = %q, quer %q", out.Warnings, want)
			}
			var names []string
			for _, e := range repo.synced.Environments {
				names = append(names, e.Name)
			}
			if !slices.Equal(names, []string{"Produção", "Teste"}) {
				t.Errorf("ambientes gravados = %q, quer os dois servidores", names)
			}
		})
	}
}

// O que a conversão inventa para o que veio sem nome fica gravado no idioma
// de quem pediu: é o nome que ele vê na árvore.
func TestSyncGeneratesDefaultNamesInRequestLocale(t *testing.T) {
	for l, want := range map[i18n.Locale]string{i18n.PtBR: "API sem nome", i18n.En: "Unnamed API", i18n.Es: "API sin nombre"} {
		repo := &fakeRepo{}
		req := syncRequestOf(docNoTitle)
		req.Path = ""
		if _, err := NewService(repo).Sync(i18n.WithLocale(t.Context(), l), req, false); err != nil {
			t.Fatal(err)
		}
		if got := repo.synced.Collection.Name; got != want {
			t.Errorf("em %s a API sem título e sem arquivo se chama %q, quer %q", l, got, want)
		}
	}
}

// Do rótulo do arquivo, o importador recebe só o nome base — é ele que dá
// nome à API sem título —, e recebe o idioma do pedido, que é o dos nomes que
// a conversão inventa.
func TestSyncPassesBaseNameAndLocaleToImporter(t *testing.T) {
	cases := map[string]string{
		petsPath:                       "pets.json",
		`C:\projetos\loja\pedidos.yml`: "pedidos.yml",
		"":                             "",
		"..":                           "",
	}
	for path, want := range cases {
		imp := &fakeImporter{result: sampleAPIResult()}
		req := syncRequestOf("x")
		req.Path = path
		if _, err := withImporter(&fakeRepo{}, imp).Sync(i18n.WithLocale(t.Context(), i18n.Es), req, false); err != nil {
			t.Fatal(err)
		}
		if imp.count != 1 || imp.file != want || imp.locale != i18n.Es {
			t.Errorf("caminho %q: o importador recebeu %q em %s, %d vez(es); quer %q em es, uma vez", path, imp.file, imp.locale, imp.count, want)
		}
	}

	// Com o importador de verdade: a API sem título leva o nome do arquivo,
	// sem o caminho da máquina de quem sincronizou.
	repo := &fakeRepo{}
	req := syncRequestOf(docNoTitle)
	req.Path = `C:\projetos\loja\minha-api.json`
	if _, err := NewService(repo).Sync(t.Context(), req, false); err != nil {
		t.Fatal(err)
	}
	if got := repo.synced.Collection.Name; got != "minha-api" {
		t.Errorf("nome da coleção = %q, quer minha-api", got)
	}
	// O rótulo gravado é o que veio, inteiro: é o que a tela mostra.
	if got := repo.synced.Path; got != req.Path {
		t.Errorf("rótulo gravado = %q, quer %q", got, req.Path)
	}
}

// O envelope ruim é recusado antes do passo caro: nem o importador nem o
// repositório são chamados. Quando o pedido tem mais de um defeito, vale o
// primeiro, nesta ordem: a chave, o conteúdo, o tamanho das chaves, o do
// rótulo, os caracteres de controle e, por último, o tamanho do documento.
func TestSyncRejectsBadEnvelope(t *testing.T) {
	const (
		missingKey     = "informe a chave do arquivo em key"
		missingContent = "informe o conteúdo do documento em content"
		keyTooLong     = "a chave do arquivo passa de 2048 bytes"
		pathTooLong    = "o caminho do arquivo passa de 1024 bytes"
		controlChars   = "a chave e o caminho do arquivo precisam ser texto sem caracteres de controle"
		tooLarge       = "o documento passa do limite de 32 MiB"
		newline        = "a\nb"
	)
	longKey := strings.Repeat("k", collection.MaxSourceKeyBytes+1)
	longPath := strings.Repeat("p", collection.MaxSourcePathBytes+1)
	hugeDoc := strings.Repeat("x", MaxDocumentBytes+1)
	// O mesmo documento em letras de dois bytes: metade do teto em letras, e
	// dois bytes além dele.
	hugeUTF8Doc := strings.Repeat("é", MaxDocumentBytes/2+1)

	cases := []struct {
		name   string
		mutate func(*dto.SyncRequest)
		kind   apperr.Kind
		msg    string
	}{
		{"sem chave", func(p *dto.SyncRequest) { p.Key = "" }, apperr.InvalidInput, missingKey},
		{"chave só de espaços", func(p *dto.SyncRequest) { p.Key = " \t\n" }, apperr.InvalidInput, missingKey},
		{"sem conteúdo", func(p *dto.SyncRequest) { p.Content = "" }, apperr.InvalidInput, missingContent},
		{"conteúdo só de espaços", func(p *dto.SyncRequest) { p.Content = "  \n " }, apperr.InvalidInput, missingContent},
		{"chave longa", func(p *dto.SyncRequest) { p.Key = longKey }, apperr.InvalidInput, keyTooLong},
		{"chave anterior longa", func(p *dto.SyncRequest) { p.PreviousKey = longKey }, apperr.InvalidInput, keyTooLong},
		{
			// O teto é em bytes: 1025 letras acentuadas passam dele.
			"chave longa em bytes, e não em letras",
			func(p *dto.SyncRequest) { p.Key = strings.Repeat("é", collection.MaxSourceKeyBytes/2+1) },
			apperr.InvalidInput, keyTooLong,
		},
		{
			// O da chave anterior também: é o mesmo teto.
			"chave anterior longa em bytes, e não em letras",
			func(p *dto.SyncRequest) {
				p.PreviousKey = strings.Repeat("é", collection.MaxSourceKeyBytes/2+1)
			},
			apperr.InvalidInput, keyTooLong,
		},
		{"caminho longo", func(p *dto.SyncRequest) { p.Path = longPath }, apperr.InvalidInput, pathTooLong},
		{
			// E o do rótulo: 513 letras acentuadas passam dos 1024 bytes.
			"caminho longo em bytes, e não em letras",
			func(p *dto.SyncRequest) { p.Path = strings.Repeat("é", collection.MaxSourcePathBytes/2+1) },
			apperr.InvalidInput, pathTooLong,
		},
		{"quebra de linha na chave", func(p *dto.SyncRequest) { p.Key = newline }, apperr.InvalidInput, controlChars},
		{"byte nulo na chave anterior", func(p *dto.SyncRequest) { p.PreviousKey = "a\x00b" }, apperr.InvalidInput, controlChars},
		{"quebra de linha no caminho", func(p *dto.SyncRequest) { p.Path = newline }, apperr.InvalidInput, controlChars},
		{"tabulação no caminho", func(p *dto.SyncRequest) { p.Path = "a\tb" }, apperr.InvalidInput, controlChars},
		{"byte que não é UTF-8 no caminho", func(p *dto.SyncRequest) { p.Path = "a\xffb" }, apperr.InvalidInput, controlChars},
		{"documento grande demais", func(p *dto.SyncRequest) { p.Content = hugeDoc }, apperr.TooLarge, tooLarge},
		{
			// O teto do documento é o do que ele ocupa, e não o de quantas
			// letras tem: um texto acentuado chega a ele com metade delas.
			"documento grande demais em bytes, e não em letras",
			func(p *dto.SyncRequest) { p.Content = hugeUTF8Doc },
			apperr.TooLarge, tooLarge,
		},

		// Dois defeitos de uma vez: vale o primeiro da ordem.
		{"sem chave e sem conteúdo", func(p *dto.SyncRequest) { p.Key, p.Content = "", "" }, apperr.InvalidInput, missingKey},
		{"sem conteúdo e chave anterior longa", func(p *dto.SyncRequest) { p.Content, p.PreviousKey = "", longKey }, apperr.InvalidInput, missingContent},
		{"chave longa e caminho longo", func(p *dto.SyncRequest) { p.Key, p.Path = longKey, longPath }, apperr.InvalidInput, keyTooLong},
		{"chave longa com quebra de linha", func(p *dto.SyncRequest) { p.Key = longKey + "\n" }, apperr.InvalidInput, keyTooLong},
		{"caminho longo e quebra de linha na chave", func(p *dto.SyncRequest) { p.Path, p.Key = longPath, newline }, apperr.InvalidInput, pathTooLong},
		{"quebra de linha e documento grande demais", func(p *dto.SyncRequest) { p.Path, p.Content = newline, hugeDoc }, apperr.InvalidInput, controlChars},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			imp := &fakeImporter{result: sampleAPIResult()}
			req := syncRequestOf(docPets)
			c.mutate(&req)
			_, err := withImporter(repo, imp).Sync(t.Context(), req, false)
			assertFailure(t, err, c.kind, c.msg)
			if imp.count != 0 || len(repo.calls) != 0 {
				t.Errorf("recusado, e o importador rodou %d vez(es) e o repositório recebeu %q", imp.count, repo.calls)
			}
		})
	}
}

// No teto exato nada é recusado: a chave e a anterior com 2048 bytes, o
// rótulo com 1024 e o documento com 32 MiB passam e chegam ao repositório.
func TestSyncAcceptsExactLimits(t *testing.T) {
	repo := &fakeRepo{}
	imp := &fakeImporter{result: sampleAPIResult()}
	req := dto.SyncRequest{
		Key:         strings.Repeat("k", collection.MaxSourceKeyBytes),
		PreviousKey: strings.Repeat("a", collection.MaxSourceKeyBytes),
		Path:        strings.Repeat("p", collection.MaxSourcePathBytes),
		Content:     strings.Repeat("x", MaxDocumentBytes),
	}
	if _, err := withImporter(repo, imp).Sync(t.Context(), req, false); err != nil {
		t.Fatalf("no teto = %v, quer passar", err)
	}
	if imp.count != 1 || len(repo.calls) != 1 {
		t.Errorf("o importador rodou %d vez(es) e o repositório recebeu %q", imp.count, repo.calls)
	}
}

// A chave e o rótulo são nomes de arquivo, e nome de arquivo tem espaço,
// acento, emoji e até os espaços que não quebram (U+00A0, U+202F): nada
// disso é caractere de controle, tudo passa e segue para o repositório como
// veio. A recusa é só da classe dos caracteres de controle e do que não é
// UTF-8.
func TestSyncAcceptsNonASCIIFilenames(t *testing.T) {
	repo := &fakeRepo{}
	imp := &fakeImporter{result: sampleAPIResult()}
	req := dto.SyncRequest{
		Key:         "file:///projeto/api/coleção de pets 🐶.json",
		PreviousKey: "file:///projeto/api/pets às 10.00\u202fAM.json",
		Path:        "api/coleção\u00a0de pets 🐶.json",
		Content:     "x",
	}
	if _, err := withImporter(repo, imp).Sync(t.Context(), req, false); err != nil {
		t.Fatalf("= %v, quer passar", err)
	}
	if in := repo.synced; in.Key != req.Key || in.PreviousKey != req.PreviousKey || in.Path != req.Path {
		t.Errorf("vínculo gravado = %q, %q, %q; quer o que veio", in.Key, in.PreviousKey, in.Path)
	}
}

// O teto do documento é o de sempre, por extenso: 32 MiB, o mesmo da página
// de documentação. O teste de cima acompanharia a constante que mudasse.
func TestMaxDocumentBytesValue(t *testing.T) {
	if MaxDocumentBytes != 32*1024*1024 {
		t.Errorf("MaxDocumentBytes = %d bytes, quer 32 MiB", MaxDocumentBytes)
	}
}

// O servidor MCP é recusado também aqui, antes de qualquer conferência: a
// recusa não depende de o handler ter perguntado antes.
func TestSyncRejectsMCPClient(t *testing.T) {
	repo := &fakeRepo{}
	imp := &fakeImporter{result: sampleAPIResult()}
	// O pedido sem chave: a recusa ao MCP vem antes da do envelope.
	_, err := withImporter(repo, imp).Sync(t.Context(), dto.SyncRequest{}, true)
	assertFailure(t, err, apperr.Forbidden, "sincronizar uma coleção com um arquivo é da extensão do editor, não de um agente")
	if imp.count != 0 || len(repo.calls) != 0 {
		t.Errorf("recusado, e o importador rodou %d vez(es) e o repositório recebeu %q", imp.count, repo.calls)
	}
}

// Erros de conteúdo e documentos não-OpenAPI retornam apperr.Unprocessable;
// defeitos do conversor retornam apperr.Internal com causa preservada.
func TestSyncRejectsInvalidDocument(t *testing.T) {
	t.Run("JSON quebrado", func(t *testing.T) {
		repo := &fakeRepo{}
		_, err := NewService(repo).Sync(t.Context(), syncRequestOf(docBroken), false)
		assertFailure(t, err, apperr.Unprocessable, "o arquivo não é um JSON válido (linha 1, coluna 31): unexpected end of JSON input")
		if len(repo.calls) != 0 {
			t.Errorf("o repositório recebeu %q", repo.calls)
		}
	})
	t.Run("coleção do Postman", func(t *testing.T) {
		repo := &fakeRepo{}
		_, err := NewService(repo).Sync(t.Context(), syncRequestOf(docPostman), false)
		assertFailure(t, err, apperr.Unprocessable, "a sincronização aceita só documentos OpenAPI 3.x ou Swagger 2.0")
		if len(repo.calls) != 0 {
			t.Errorf("o repositório recebeu %q", repo.calls)
		}
	})
	t.Run("erro de conteúdo do importador", func(t *testing.T) {
		repo := &fakeRepo{}
		imp := &fakeImporter{err: &importer.ContentError{Err: errors.New("o arquivo não se lê")}}
		_, err := withImporter(repo, imp).Sync(t.Context(), syncRequestOf("x"), false)
		assertFailure(t, err, apperr.Unprocessable, "o arquivo não se lê")
		if len(repo.calls) != 0 {
			t.Errorf("o repositório recebeu %q", repo.calls)
		}
	})
	t.Run("defeito do conversor", func(t *testing.T) {
		repo := &fakeRepo{}
		bug := errors.New("índice fora da lista")
		_, err := withImporter(repo, &fakeImporter{err: bug}).Sync(t.Context(), syncRequestOf("x"), false)
		if apperr.KindOf(err) != apperr.Internal {
			t.Errorf("tipo = %d, quer Internal", apperr.KindOf(err))
		}
		// A resposta leva só a frase; a causa fica no erro inteiro, que é o
		// que o handler manda para o log.
		for l, want := range map[i18n.Locale]string{
			i18n.PtBR: "falha interna ao importar o arquivo",
			i18n.En:   "internal error importing the file",
			i18n.Es:   "error interno al importar el archivo",
		} {
			if got := messageIn(t, err, l); got != want {
				t.Errorf("mensagem em %s = %q, quer %q", l, got, want)
			}
		}
		if !errors.Is(err, bug) || err.Error() != "falha interna ao importar o arquivo: índice fora da lista" {
			t.Errorf("o erro inteiro = %q, quer a frase e a causa", err)
		}
		if len(repo.calls) != 0 {
			t.Errorf("o repositório recebeu %q", repo.calls)
		}
	})
}

func TestSyncRepositoryRejection(t *testing.T) {
	unreadable := []portable.Warning{
		{Code: openapi.CodeOperationInvalid, Path: "GET /pets/{id}"},
		{Code: openapi.CodeServerMissing},
		{Code: openapi.CodeOperationInvalid, Path: "/lojas"},
	}
	cases := []struct {
		name    string
		failure error
		kind    apperr.Kind
		msg     string
	}{
		{
			"duas coleções nas duas chaves", shared.ErrSourceConflict, apperr.Conflict,
			"o arquivo e o nome anterior dele estão sincronizados com duas coleções diferentes",
		},
		{
			// A frase é a do erro como o repositório o devolveu, inteiro.
			"o conflito com contexto", fmt.Errorf("sincronizar coleção: %w", shared.ErrSourceConflict), apperr.Conflict,
			"sincronizar coleção: o arquivo e o nome anterior dele estão sincronizados com duas coleções diferentes",
		},
		{
			"sem coleção e sem poder criar", shared.ErrSourceNotLinked, apperr.NotFound,
			"nenhuma coleção está sincronizada com este arquivo",
		},
		{
			"operação gravada que não se lê", shared.ErrSourceOperationUnreadable, apperr.Unprocessable,
			"a sincronização não lê GET /pets/{id}, /lojas no documento (não é um objeto, ou aponta para outro arquivo): corrija o arquivo; a coleção continua na última versão válida",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{failures: map[string]error{"SyncCollection": c.failure}}
			imp := &fakeImporter{result: sampleAPIResult(unreadable...)}
			out, err := withImporter(repo, imp).Sync(t.Context(), syncRequestOf("x"), false)
			assertFailure(t, err, c.kind, c.msg)
			if !reflect.DeepEqual(out, dto.SyncResponse{}) {
				t.Errorf("com erro, a resposta veio preenchida: %+v", out)
			}
		})
	}
}

// As operações ilegíveis entram na frase da recusa como o documento as
// escreve: só as do código certo, cada uma uma vez, e as cinco primeiras —
// havendo mais, a frase diz que há.
func TestUnreadableOperations(t *testing.T) {
	// makeWarnings monta um aviso de operação ilegível por caminho; o que começa
	// por "!" é de outro código.
	makeWarnings := func(paths ...string) []portable.Warning {
		var out []portable.Warning
		for _, p := range paths {
			if other, ok := strings.CutPrefix(p, "!"); ok {
				out = append(out, portable.Warning{Code: openapi.CodeOperationFieldInvalid, Path: other})
				continue
			}
			out = append(out, portable.Warning{Code: openapi.CodeOperationInvalid, Path: p})
		}
		return out
	}
	cases := []struct {
		name     string
		warnings []portable.Warning
		want     string
	}{
		{"nenhum aviso", nil, ""},
		{"só avisos de outro código", makeWarnings("!GET /a", "!/b"), ""},
		{"uma operação", makeWarnings("GET /pets/{id}"), "GET /pets/{id}"},
		{"as de outro código ficam de fora", makeWarnings("!GET /x", "GET /a", "!/y", "/b"), "GET /a, /b"},
		{"a repetida entra uma vez", makeWarnings("/a", "/b", "/a", "/a"), "/a, /b"},
		{"cinco cabem", makeWarnings("/1", "/2", "/3", "/4", "/5"), "/1, /2, /3, /4, /5"},
		{"a sexta vira reticências", makeWarnings("/1", "/2", "/3", "/4", "/5", "/6", "/7"), "/1, /2, /3, /4, /5, …"},
		{"cinco, e depois só repetidas e de outro código", makeWarnings("/1", "/2", "/3", "/4", "/5", "/3", "!/6", "/1"), "/1, /2, /3, /4, /5"},
	}
	for _, c := range cases {
		if got := unreadableOperations(c.warnings); got != c.want {
			t.Errorf("%s: %q, quer %q", c.name, got, c.want)
		}
	}
}

// O hash do documento é o de sempre: quem já sincronizou um arquivo tem o
// hash gravado no banco, e é com ele que a próxima sincronização do mesmo
// conteúdo responde que nada mudou, em vez de regravar a coleção inteira.
func TestHashDocument(t *testing.T) {
	cases := map[string]string{
		"":                    "ac11339ffa8f270c4f781e0a3922bb1c80d9dee6e4b6911ca34538ed9ae03caa",
		"x":                   "3180440c19f0c45bc83cee809a3ca13430c33d974bc62d1dae0d8b95520f44b0",
		`{"openapi":"3.0.3"}`: "ea08e6eda12ea37c0c93a51638dedd2d8d4fb7609962c01b72b515115f29578b",
	}
	for content, want := range cases {
		if got := hashDocument(content); got != want {
			t.Errorf("hashDocument(%q) = %s, quer %s", content, got, want)
		}
	}
}

// Desvincular só repassa: o serviço pede ao repositório o id que recebeu e
// devolve a coleção que veio.
func TestUnlink(t *testing.T) {
	repo := &fakeRepo{}
	c, err := NewService(repo).Unlink(t.Context(), "c1")
	if err != nil || c != unlinkedCol {
		t.Errorf("Unlink = %+v, %v", c, err)
	}
	if want := []string{"UnlinkCollection c1"}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
}

func TestRepositoryErrors(t *testing.T) {
	ctx := t.Context()
	disk := errors.New("disco cheio")
	cases := []struct {
		name   string // o método do serviço
		method string // o método do repositório que falha
		ctxMsg string // o começo da mensagem
		call   func(*Service) error
		calls  []string // o que o repositório recebeu até a falha
	}{
		{
			"Sync", "SyncCollection", "sincronizar coleção",
			func(s *Service) error { _, err := s.Sync(ctx, syncRequestOf(docPets), false); return err },
			[]string{"SyncCollection " + petsKey},
		},
		{
			"Unlink", "UnlinkCollection", "desvincular coleção",
			func(s *Service) error { _, err := s.Unlink(ctx, "c1"); return err },
			[]string{"UnlinkCollection c1"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{failures: map[string]error{c.method: shared.ErrNotFound}}
			assertFailure(t, c.call(NewService(repo)), apperr.NotFound, c.ctxMsg+": não encontrado")
			if !slices.Equal(repo.calls, c.calls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, c.calls)
			}

			repo = &fakeRepo{failures: map[string]error{c.method: disk}}
			err := c.call(NewService(repo))
			assertFailure(t, err, apperr.Internal, c.ctxMsg+": disco cheio")
			if !errors.Is(err, disk) {
				t.Errorf("a causa se perdeu: %v", err)
			}
		})
	}
}

// As recusas saem traduzidas: cada texto tem a entrada dele no catálogo, com
// as traduções de sempre.
func TestRejectionsAllLocales(t *testing.T) {
	ctx := t.Context()
	// reject devolve o erro de sincronizar o pedido de sempre com a mudança
	// dada, sobre um repositório e um importador que não falham.
	reject := func(mutate func(*dto.SyncRequest)) error {
		req := syncRequestOf(docPets)
		mutate(&req)
		_, err := NewService(&fakeRepo{}).Sync(ctx, req, false)
		return err
	}
	// fromRepo devolve o erro de chamar o serviço com o repositório falhando
	// no método dado.
	fromRepo := func(method string, failure error, call func(*Service) error) error {
		imp := &fakeImporter{result: sampleAPIResult(portable.Warning{Code: openapi.CodeOperationInvalid, Path: "GET /pets/{id}"})}
		return call(withImporter(&fakeRepo{failures: map[string]error{method: failure}}, imp))
	}
	doSync := func(s *Service) error { _, err := s.Sync(ctx, syncRequestOf("x"), false); return err }
	doUnlink := func(s *Service) error { _, err := s.Unlink(ctx, "c1"); return err }

	cases := []struct {
		name       string
		err        error
		pt, en, es string
	}{
		{
			"pelo MCP", NewService(&fakeRepo{}).CheckClient(ctx, true),
			"sincronizar uma coleção com um arquivo é da extensão do editor, não de um agente",
			"syncing a collection with a file is for the editor extension, not for an agent",
			"sincronizar una colección con un archivo es cosa de la extensión del editor, no de un agente",
		},
		{
			"sem chave", reject(func(p *dto.SyncRequest) { p.Key = "" }),
			"informe a chave do arquivo em key", "provide the file key in key", "indica la clave del archivo en key",
		},
		{
			"sem conteúdo", reject(func(p *dto.SyncRequest) { p.Content = "" }),
			"informe o conteúdo do documento em content", "provide the document content in content", "indica el contenido del documento en content",
		},
		{
			"chave longa", reject(func(p *dto.SyncRequest) { p.Key = strings.Repeat("k", collection.MaxSourceKeyBytes+1) }),
			"a chave do arquivo passa de 2048 bytes", "the file key exceeds 2048 bytes", "la clave del archivo supera los 2048 bytes",
		},
		{
			"caminho longo", reject(func(p *dto.SyncRequest) { p.Path = strings.Repeat("p", collection.MaxSourcePathBytes+1) }),
			"o caminho do arquivo passa de 1024 bytes", "the file path exceeds 1024 bytes", "la ruta del archivo supera los 1024 bytes",
		},
		{
			"caractere de controle", reject(func(p *dto.SyncRequest) { p.Path = "a\nb" }),
			"a chave e o caminho do arquivo precisam ser texto sem caracteres de controle",
			"the file key and path must be text without control characters",
			"la clave y la ruta del archivo deben ser texto sin caracteres de control",
		},
		{
			"documento grande demais", reject(func(p *dto.SyncRequest) { p.Content = strings.Repeat("x", MaxDocumentBytes+1) }),
			"o documento passa do limite de 32 MiB", "the document exceeds the 32 MiB limit", "el documento supera el límite de 32 MiB",
		},
		{
			"não é de uma API", reject(func(p *dto.SyncRequest) { p.Content = docPostman }),
			"a sincronização aceita só documentos OpenAPI 3.x ou Swagger 2.0",
			"sync accepts only OpenAPI 3.x or Swagger 2.0 documents",
			"la sincronización solo acepta documentos OpenAPI 3.x o Swagger 2.0",
		},
		{
			"operação que não se lê", fromRepo("SyncCollection", shared.ErrSourceOperationUnreadable, doSync),
			"a sincronização não lê GET /pets/{id} no documento (não é um objeto, ou aponta para outro arquivo): corrija o arquivo; a coleção continua na última versão válida",
			"sync cannot read GET /pets/{id} in the document (it is not an object, or it points to another file): fix the file; the collection stays at the last valid version",
			"la sincronización no puede leer GET /pets/{id} en el documento (no es un objeto o apunta a otro archivo): corrige el archivo; la colección sigue en la última versión válida",
		},
		{
			"sem coleção e sem poder criar", fromRepo("SyncCollection", shared.ErrSourceNotLinked, doSync),
			"nenhuma coleção está sincronizada com este arquivo", "no collection is synced with this file", "ninguna colección está sincronizada con este archivo",
		},
		{
			"falha ao sincronizar", fromRepo("SyncCollection", errors.New("disco cheio"), doSync),
			"sincronizar coleção: disco cheio", "sync collection: disco cheio", "sincronizar la colección: disco cheio",
		},
		{
			"desvincular o que não existe", fromRepo("UnlinkCollection", shared.ErrNotFound, doUnlink),
			"desvincular coleção: não encontrado", "unlink collection: not found", "desvincular la colección: no encontrado",
		},
	}
	for _, c := range cases {
		for l, want := range map[i18n.Locale]string{i18n.PtBR: c.pt, i18n.En: c.en, i18n.Es: c.es} {
			if got := messageIn(t, c.err, l); got != want {
				t.Errorf("%s em %s = %q, quer %q", c.name, l, got, want)
			}
		}
	}
}
