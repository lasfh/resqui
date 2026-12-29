package apperr

import (
	"reflect"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
)

type testRecord struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Lista      []string          `json:"lista"`
	Params     map[string]string `json:"params"`
	Sub        testSub           `json:"sub"`
	Opcional   string            `json:"opcional,omitempty"`
	SemTag     string
	SoOpcao    string `json:",omitempty"`
	ForaDoJSON string `json:"-"`
	CreatedAt  string `json:"createdAt"`
	internal   string
}

type testSub struct {
	A string `json:"a"`
	B string `json:"b"`
}

func savedRecord() testRecord {
	return testRecord{
		ID: "id-1", Name: "antigo", Lista: []string{"a", "b", "c"},
		Params: map[string]string{"user": "ana", "senha": "segredo"},
		Sub:    testSub{A: "a", B: "b"}, Opcional: "opcional", SemTag: "sem tag", SoOpcao: "só opção",
		ForaDoJSON: "fora", CreatedAt: "ontem", internal: "interno",
	}
}

func TestApplyPresentFieldsReplacesWholeAndKeepsAbsent(t *testing.T) {
	current := savedRecord()
	incoming := testRecord{
		Name: "novo", Lista: []string{"x"}, Params: map[string]string{"user": "bia"},
		Sub:      testSub{A: "outro"},
		Opcional: "não devia entrar", SemTag: "não devia entrar", CreatedAt: "não devia entrar",
	}
	ApplyPresentFields(&current, incoming, PresentFields{"name": true, "lista": true, "params": true, "sub": true}, nil)

	want := savedRecord()
	want.Name, want.Lista, want.Params, want.Sub = "novo", []string{"x"}, map[string]string{"user": "bia"}, testSub{A: "outro"}
	if !reflect.DeepEqual(current, want) {
		t.Errorf("depois do PUT:\n   %+v\nquer %+v", current, want)
	}
}

func TestApplyPresentFieldsZeroValueClears(t *testing.T) {
	current := savedRecord()
	ApplyPresentFields(&current, testRecord{}, PresentFields{"lista": true, "params": true, "opcional": true}, nil)
	if current.Lista != nil || current.Params != nil || current.Opcional != "" {
		t.Errorf("presentes zerados não esvaziaram: %+v", current)
	}
	if current.Name != "antigo" || current.Sub != (testSub{A: "a", B: "b"}) {
		t.Errorf("o ausente mudou: %+v", current)
	}
}

func TestApplyPresentFieldsIgnoresImmutable(t *testing.T) {
	current := savedRecord()
	incoming := testRecord{ID: "forjado", Name: "novo", CreatedAt: "amanhã"}
	ApplyPresentFields(&current, incoming, PresentFields{"id": true, "name": true, "CREATEDAT": true}, []string{"ID", "createdAt"})
	if current.ID != "id-1" || current.CreatedAt != "ontem" {
		t.Errorf("campo fixo mudou: id %q, createdAt %q", current.ID, current.CreatedAt)
	}
	if current.Name != "novo" {
		t.Errorf("o campo que não é fixo ficou de fora: %q", current.Name)
	}
}

func TestApplyPresentFieldsMatchesByEqualFold(t *testing.T) {
	current := savedRecord()
	incoming := testRecord{Name: "novo", Sub: testSub{A: "outro"}}
	ApplyPresentFields(&current, incoming, PresentFields{"NAME": true, "ſub": true}, nil)
	if current.Name != "novo" || current.Sub != (testSub{A: "outro"}) {
		t.Errorf("chave em outra grafia não foi aplicada: %+v", current)
	}
}

func TestApplyPresentFieldsFollowsJSONTagName(t *testing.T) {
	current := savedRecord()
	incoming := testRecord{SemTag: "novo", SoOpcao: "novo", ForaDoJSON: "novo", internal: "novo"}
	ApplyPresentFields(&current, incoming, PresentFields{
		"SemTag": true, "SoOpcao": true, "ForaDoJSON": true, "-": true, "internal": true,
	}, nil)
	if current.SemTag != "novo" || current.SoOpcao != "novo" {
		t.Errorf("campo sem nome na tag ficou de fora: %+v", current)
	}
	if current.ForaDoJSON != "fora" || current.internal != "interno" {
		t.Errorf("campo que não é do JSON foi copiado: %+v", current)
	}
}

func TestApplyPresentFieldsWithoutPresenceChangesNothing(t *testing.T) {
	for _, present := range []PresentFields{nil, {}} {
		current := savedRecord()
		ApplyPresentFields(&current, testRecord{Name: "novo", Lista: []string{"x"}}, present, nil)
		if !reflect.DeepEqual(current, savedRecord()) {
			t.Errorf("com presentes %v o registro mudou: %+v", present, current)
		}
	}
}

func TestApplyPresentFieldsOnEntity(t *testing.T) {
	parent, otherParent := "pai-1", "pai-2"
	current := collection.Folder{
		ID: "f1", CollectionID: "c1", ParentID: &parent, Name: "Pedidos", Description: "antiga",
		Auth:     collection.Auth{Type: collection.AuthBasic, Username: "ana", Params: map[string]string{"realm": "api"}},
		Position: 3,
	}
	incoming := collection.Folder{
		ID: "outro", CollectionID: "c9", ParentID: &otherParent, Name: "Clientes",
		Auth: collection.Auth{Type: collection.AuthBearer}, Position: 99,
	}
	immutable := []string{"id", "collectionId", "parentId", "position", "createdAt", "updatedAt"}
	present := PresentFields{"id": true, "collectionId": true, "parentId": true, "name": true, "auth": true, "position": true}
	ApplyPresentFields(&current, incoming, present, immutable)

	if current.ID != "f1" || current.CollectionID != "c1" || current.ParentID != &parent || current.Position != 3 {
		t.Errorf("identidade ou lugar na árvore mudaram: %+v", current)
	}
	if current.Name != "Clientes" {
		t.Errorf("nome = %q, quer Clientes", current.Name)
	}
	if current.Auth.Type != collection.AuthBearer || current.Auth.Username != "" || current.Auth.Params != nil {
		t.Errorf("a auth antiga sobrou: %+v", current.Auth)
	}
	if current.Description != "antiga" {
		t.Errorf("description = %q, quer a antiga", current.Description)
	}
}
