package workspace

import (
	"encoding/json"
	"github.com/lasfh/resqui/internal/domain/collection"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
	"reflect"
	"strings"
	"testing"
)

func TestMockTabJSON(t *testing.T) {
	if OpenTabKindMock != "mock" {
		t.Errorf("OpenTabKindMock = %q, queria mock", OpenTabKindMock)
	}
	roundTrip(t,
		OpenTab{
			ID:    "mock:m1",
			Kind:  OpenTabKindMock,
			Mock:  &dommock.Mock{ID: "m1", CollectionID: "c1", Name: "achado", Method: "GET", Path: "/pedidos/{{id}}", Status: 200, Headers: []shared.KeyValue{}, Enabled: true},
			Dirty: true,
		},
		`{"id":"mock:m1","draft":{"id":"","collectionId":"","folderId":null,"name":"","method":"","url":"","headers":null,"query":null,"pathVariables":null,"cookies":null,"body":{"mode":""},"auth":{"type":""},"options":{},"scripts":{},"examples":null,"position":0,"createdAt":"","updatedAt":""},"dirty":true,"kind":"mock","mock":{"id":"m1","collectionId":"c1","name":"achado","method":"GET","path":"/pedidos/{{id}}","status":200,"headers":[],"enabled":true,"position":0,"createdAt":"","updatedAt":""}}`)

	b, err := json.Marshal(OpenTab{ID: "r1", Draft: collection.Request{Name: "listar"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"kind"`, `"mock"`} {
		if strings.Contains(string(b), key) {
			t.Errorf("a aba de requisição saiu com %s: %s", key, b)
		}
	}
}

func TestNormalizeMockTab(t *testing.T) {
	saved := &dommock.Mock{ID: "m1", Name: "achado", Method: "post", Status: 0, ContentType: "", Code: "function handle(){}", Headers: nil}
	tab := OpenTab{
		ID:    "mock:m1",
		Kind:  OpenTabKindMock,
		Mock:  saved,
		Draft: collection.Request{Name: "lixo", Body: collection.Body{Mode: collection.BodyBinary, FileID: "arq1"}},
	}
	if !tab.Normalize() {
		t.Fatal("a aba de mock deveria valer")
	}
	if tab.Mock.Headers == nil {
		t.Error("headers do mock voltaram nulos")
	}
	// É rascunho: o que a pessoa escreveu fica como está, mesmo o que o
	// servidor sanearia ao salvar (método em minúsculas, status zero, o
	// código de um mock de resposta fixa — trocar de tipo não o apaga).
	if tab.Mock.Method != "post" || tab.Mock.Status != 0 || tab.Mock.ContentType != "" || tab.Mock.Code != "function handle(){}" {
		t.Errorf("o rascunho do mock foi saneado como mock salvo: %+v", tab.Mock)
	}
	if tab.Draft.Name != "" || len(tab.Draft.Body.FileIDs()) != 0 {
		t.Errorf("o rascunho de requisição de uma aba de mock deveria sair vazio: %+v", tab.Draft)
	}
	if tab.Draft.Headers == nil || tab.Draft.Body.Mode != collection.BodyNone {
		t.Errorf("o rascunho vazio deveria sair normalizado: %+v", tab.Draft)
	}
	// O mock de quem chamou não é mexido por baixo: a aba aponta para uma cópia.
	if saved.Headers != nil {
		t.Error("a normalização mexeu no mock de quem chamou")
	}
}

func TestNormalizeMalformedTab(t *testing.T) {
	cases := []struct {
		name  string
		tab   OpenTab
		valid bool
		mock  bool
		draft string
	}{
		{"requisição de sempre", OpenTab{ID: "r1", Draft: collection.Request{Name: "a"}}, true, false, "a"},
		{"requisição com mock de sobra", OpenTab{ID: "r1", Draft: collection.Request{Name: "a"}, Mock: &dommock.Mock{Name: "x"}}, true, false, "a"},
		{"mock sem o mock", OpenTab{ID: "mock:m1", Kind: OpenTabKindMock}, false, false, ""},
		{"tipo desconhecido", OpenTab{ID: "fluxo:1", Kind: "fluxo", Draft: collection.Request{Name: "a"}}, false, false, ""},
		{"tipo com outra grafia", OpenTab{ID: "mock:m1", Kind: "Mock", Mock: &dommock.Mock{}}, false, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tab := c.tab
			if got := tab.Normalize(); got != c.valid {
				t.Fatalf("Normalize() = %v, queria %v", got, c.valid)
			}
			if !c.valid {
				return
			}
			if (tab.Mock != nil) != c.mock {
				t.Errorf("mock = %+v", tab.Mock)
			}
			if tab.Draft.Name != c.draft || tab.Draft.Headers == nil {
				t.Errorf("rascunho = %+v", tab.Draft)
			}
		})
	}
}

func TestNormalizeWorkspacePreservesOrder(t *testing.T) {
	w := Workspace{
		Tabs: []OpenTab{
			{ID: "r1", Draft: collection.Request{Name: "a"}},
			{ID: "mock:m1", Kind: OpenTabKindMock, Mock: &dommock.Mock{Name: "m"}},
			{ID: "x", Kind: "desconhecido"},
			{ID: "draft:2", Draft: collection.Request{Name: "b"}},
			{ID: "mock:novo:1", Kind: OpenTabKindMock, Mock: &dommock.Mock{Name: "novo"}},
		},
		ActiveTabID: "mock:m1",
	}
	w.Normalize()
	var ids []string
	for _, a := range w.Tabs {
		ids = append(ids, a.ID)
	}
	if strings.Join(ids, ",") != "r1,mock:m1,draft:2,mock:novo:1" {
		t.Errorf("abas = %v", ids)
	}
	if w.ActiveTabID != "mock:m1" {
		t.Errorf("aba ativa = %q", w.ActiveTabID)
	}

	empty := Workspace{}
	empty.Normalize()
	if empty.Tabs == nil {
		t.Error("bancada sem abas saiu com a lista nula")
	}
}

func encode(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("codificar: %v", err)
	}
	return string(b)
}

func decodeStrict(t *testing.T, raw string, dst any) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		t.Fatalf("decodificar %s: %v", raw, err)
	}
}

func roundTrip[T any](t *testing.T, val T, want string) {
	t.Helper()
	if got := encode(t, val); got != want {
		t.Errorf("JSON = %s\nqueria %s", got, want)
	}
	var got T
	decodeStrict(t, want, &got)
	if !reflect.DeepEqual(got, val) {
		t.Errorf("voltou %+v\nqueria %+v", got, val)
	}
}

func TestServiceTabJSON(t *testing.T) {
	if OpenTabKindService != "service" {
		t.Errorf("OpenTabKindService = %q", OpenTabKindService)
	}
	b, err := json.Marshal(OpenTab{ID: "service:s1", Kind: OpenTabKindService, ServiceID: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"kind":"service","serviceId":"s1"`) || strings.Contains(string(b), `"service":`) {
		t.Errorf("aba de serviço = %s", b)
	}
	b, err = json.Marshal(OpenTab{ID: "r1", Draft: collection.Request{Name: "listar"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"serviceId"`, `"service"`} {
		if strings.Contains(string(b), key) {
			t.Errorf("a aba de requisição saiu com %s: %s", key, b)
		}
	}
}

func TestNormalizeServiceTab(t *testing.T) {
	saved := &service.MockService{Name: "Nome Inválido", Port: 0}
	tab := OpenTab{ID: "service:novo:1", Kind: OpenTabKindService, Service: saved, Mock: &dommock.Mock{Name: "x"},
		Draft: collection.Request{Name: "lixo", Body: collection.Body{Mode: collection.BodyBinary, FileID: "arq1"}}}
	if !tab.Normalize() {
		t.Fatal("a aba de serviço com rascunho deveria valer")
	}
	if tab.Service == saved || tab.Service.Name != "Nome Inválido" {
		t.Errorf("rascunho = %+v (mesmo ponteiro: %v)", tab.Service, tab.Service == saved)
	}
	if tab.Mock != nil || tab.Draft.Name != "" || len(tab.Draft.Body.FileIDs()) != 0 || tab.Draft.Headers == nil {
		t.Errorf("sobras na aba de serviço: mock %+v, draft %+v", tab.Mock, tab.Draft)
	}

	cases := []struct {
		name  string
		tab   OpenTab
		valid bool
	}{
		{"serviço salvo sem edição", OpenTab{ID: "service:s1", Kind: OpenTabKindService, ServiceID: "s1"}, true},
		{"serviço sem id nem rascunho", OpenTab{ID: "service:s1", Kind: OpenTabKindService}, false},
		{"requisição com serviço de sobra", OpenTab{ID: "r1", Draft: collection.Request{Name: "a"}, ServiceID: "s1", Service: &service.MockService{}}, true},
		{"mock com serviço de sobra", OpenTab{ID: "mock:m1", Kind: OpenTabKindMock, Mock: &dommock.Mock{}, ServiceID: "s1", Service: &service.MockService{}}, true},
		{"serviço com outra grafia", OpenTab{ID: "service:s1", Kind: "Service", ServiceID: "s1"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := c.tab
			if got := a.Normalize(); got != c.valid {
				t.Fatalf("Normalize() = %v, queria %v", got, c.valid)
			}
			if c.valid && a.Kind != OpenTabKindService && (a.ServiceID != "" || a.Service != nil) {
				t.Errorf("serviço de sobra ficou: %q %+v", a.ServiceID, a.Service)
			}
		})
	}
}
