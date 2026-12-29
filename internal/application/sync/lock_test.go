package sync

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// lockRejection é a frase da trava para a coleção sincronizada dos testes.
const lockRejection = `a coleção "Pets" é sincronizada com api/pets.json e é somente leitura: altere o arquivo de origem ou desvincule a coleção`

// syncedCollection devolve uma coleção com o vínculo com o arquivo.
func syncedCollection() *collection.Collection {
	return &collection.Collection{ID: "sinc", Name: "Pets", Source: &collection.CollectionSource{Key: petsKey, Path: petsPath}}
}

// withTree devolve um repositório com duas coleções, a sincronizada e a
// comum, cada uma com uma pasta e uma requisição, e mais uma pasta e uma
// requisição cuja coleção não existe.
func withTree() *fakeRepo {
	return &fakeRepo{
		collections: map[string]*collection.Collection{
			"sinc":  syncedCollection(),
			"comum": {ID: "comum", Name: "Minha"},
		},
		folders: map[string]*collection.Folder{
			"p-sinc":  {ID: "p-sinc", CollectionID: "sinc"},
			"p-comum": {ID: "p-comum", CollectionID: "comum"},
			"p-orfa":  {ID: "p-orfa", CollectionID: "sumiu"},
		},
		requests: map[string]*collection.Request{
			"r-sinc":  {ID: "r-sinc", CollectionID: "sinc"},
			"r-comum": {ID: "r-comum", CollectionID: "comum"},
			"r-orfa":  {ID: "r-orfa", CollectionID: "sumiu"},
		},
	}
}

// A regra pura: só a coleção com vínculo é recusada, com a frase que cita o
// nome dela e o rótulo do arquivo como estão gravados.
func TestReadOnlyLock(t *testing.T) {
	if err := ReadOnlyLock(nil); err != nil {
		t.Errorf("sem coleção = %v, quer nil", err)
	}
	if err := ReadOnlyLock(&collection.Collection{ID: "comum", Name: "Minha"}); err != nil {
		t.Errorf("coleção comum = %v, quer nil", err)
	}
	assertFailure(t, ReadOnlyLock(syncedCollection()), apperr.Forbidden, lockRejection)

	// O nome vai entre aspas, com o que for preciso escapado; o rótulo, cru.
	special := &collection.Collection{Name: `Pets "v2"`, Source: &collection.CollectionSource{Path: `C:\api\pets v2.yaml`}}
	assertFailure(t, ReadOnlyLock(special), apperr.Forbidden,
		`a coleção "Pets \"v2\"" é sincronizada com C:\api\pets v2.yaml e é somente leitura: altere o arquivo de origem ou desvincule a coleção`)

	// E sai traduzida, com o nome e o rótulo no lugar.
	for l, want := range map[i18n.Locale]string{
		i18n.En: `the collection "Pets" is synced with api/pets.json and is read-only: edit the source file or unlink the collection`,
		i18n.Es: `la colección "Pets" está sincronizada con api/pets.json y es de solo lectura: modifica el archivo de origen o desvincula la colección`,
	} {
		if got := messageIn(t, ReadOnlyLock(syncedCollection()), l); got != want {
			t.Errorf("em %s = %q, quer %q", l, got, want)
		}
	}
}

// Cada conferência acha a coleção pela entidade dela — a própria coleção, a
// da pasta, a da requisição — e recusa só a sincronizada. O que não existe
// passa (nil): quem responde o 404 é o handler da rota. E a leitura para no
// que não achou.
func TestLockChecks(t *testing.T) {
	cases := []struct {
		name    string
		check   func(*Service, context.Context, string) error
		id      string
		rejects bool
		calls   []string // o que o repositório recebeu, na ordem
	}{
		{"a coleção sincronizada", (*Service).CheckCollection, "sinc", true, []string{"GetCollection sinc"}},
		{"a coleção comum", (*Service).CheckCollection, "comum", false, []string{"GetCollection comum"}},
		{"a coleção que não existe", (*Service).CheckCollection, "nada", false, []string{"GetCollection nada"}},
		// O id é sempre lido como o da entidade da conferência: o de uma pasta
		// não é o de uma coleção.
		{"o id de uma pasta, como coleção", (*Service).CheckCollection, "p-sinc", false, []string{"GetCollection p-sinc"}},

		{"a pasta da sincronizada", (*Service).CheckFolder, "p-sinc", true, []string{"GetFolder p-sinc", "GetCollection sinc"}},
		{"a pasta da comum", (*Service).CheckFolder, "p-comum", false, []string{"GetFolder p-comum", "GetCollection comum"}},
		{"a pasta que não existe", (*Service).CheckFolder, "nada", false, []string{"GetFolder nada"}},
		{"a pasta cuja coleção não existe", (*Service).CheckFolder, "p-orfa", false, []string{"GetFolder p-orfa", "GetCollection sumiu"}},
		{"o id da coleção, como pasta", (*Service).CheckFolder, "sinc", false, []string{"GetFolder sinc"}},
		{"o id de uma requisição, como pasta", (*Service).CheckFolder, "r-sinc", false, []string{"GetFolder r-sinc"}},

		{"a requisição da sincronizada", (*Service).CheckRequest, "r-sinc", true, []string{"GetRequest r-sinc", "GetCollection sinc"}},
		{"a requisição da comum", (*Service).CheckRequest, "r-comum", false, []string{"GetRequest r-comum", "GetCollection comum"}},
		{"a requisição que não existe", (*Service).CheckRequest, "nada", false, []string{"GetRequest nada"}},
		{"a requisição cuja coleção não existe", (*Service).CheckRequest, "r-orfa", false, []string{"GetRequest r-orfa", "GetCollection sumiu"}},
		{"o id de uma pasta, como requisição", (*Service).CheckRequest, "p-sinc", false, []string{"GetRequest p-sinc"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := withTree()
			err := c.check(NewService(repo), t.Context(), c.id)
			if c.rejects {
				assertFailure(t, err, apperr.Forbidden, lockRejection)
			} else if err != nil {
				t.Errorf("= %v, quer nil", err)
			}
			if !slices.Equal(repo.calls, c.calls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, c.calls)
			}
		})
	}
}

// O não encontrado que passa é o do repositório, venha ele embrulhado ou não;
// qualquer outra falha de leitura é do servidor, com o contexto da leitura
// que falhou e a causa.
func TestLockChecksRepositoryErrors(t *testing.T) {
	disk := errors.New("disco cheio")
	cases := []struct {
		name   string
		check  func(*Service, context.Context, string) error
		id     string
		method string // o método do repositório que falha
		ctxMsg string // o começo da mensagem
		calls  []string
	}{
		{"a coleção", (*Service).CheckCollection, "sinc", "GetCollection", "buscar coleção", []string{"GetCollection sinc"}},
		{"a pasta", (*Service).CheckFolder, "p-sinc", "GetFolder", "buscar pasta", []string{"GetFolder p-sinc"}},
		{"a coleção da pasta", (*Service).CheckFolder, "p-sinc", "GetCollection", "buscar coleção", []string{"GetFolder p-sinc", "GetCollection sinc"}},
		{"a requisição", (*Service).CheckRequest, "r-sinc", "GetRequest", "buscar requisição", []string{"GetRequest r-sinc"}},
		{"a coleção da requisição", (*Service).CheckRequest, "r-sinc", "GetCollection", "buscar coleção", []string{"GetRequest r-sinc", "GetCollection sinc"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := withTree()
			repo.failures = map[string]error{c.method: disk}
			err := c.check(NewService(repo), t.Context(), c.id)
			assertFailure(t, err, apperr.Internal, c.ctxMsg+": disco cheio")
			if !errors.Is(err, disk) {
				t.Errorf("a causa se perdeu: %v", err)
			}
			if !slices.Equal(repo.calls, c.calls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, c.calls)
			}

			// O não encontrado com contexto por cima continua sendo o não
			// encontrado: passa, e a leitura para ali.
			repo = withTree()
			repo.failures = map[string]error{c.method: fmt.Errorf("%s: %w", c.ctxMsg, shared.ErrNotFound)}
			if err := c.check(NewService(repo), t.Context(), c.id); err != nil {
				t.Errorf("com o não encontrado embrulhado = %v, quer nil", err)
			}
			if !slices.Equal(repo.calls, c.calls) {
				t.Errorf("com o não encontrado, o repositório recebeu %q, quer %q", repo.calls, c.calls)
			}
		})
	}
}

// O PUT da coleção só mexe no que é do arquivo quando muda o nome, a
// descrição ou a autenticação. Repetir os valores atuais não é mudar, e o
// resto — headers, variáveis, scripts, opções — é da pessoa.
func TestMutatesSyncedFields(t *testing.T) {
	// current devolve a coleção como está gravada, nova a cada chamada.
	current := func() *collection.Collection {
		return &collection.Collection{
			ID: "c1", Name: "Pets", Description: "API de pets",
			Auth: collection.Auth{Type: collection.AuthBearer, Token: "{{token}}", Params: map[string]string{"a": "1", "b": "2"}},
		}
	}
	cases := []struct {
		name   string
		mutate func(*collection.Collection)
		want   bool
	}{
		{"nada", func(*collection.Collection) {}, false},
		{"o nome", func(c *collection.Collection) { c.Name = "Outro" }, true},
		{"a descrição", func(c *collection.Collection) { c.Description = "outra" }, true},
		{"o tipo da autenticação", func(c *collection.Collection) { c.Auth.Type = collection.AuthBasic }, true},
		{"o token da autenticação", func(c *collection.Collection) { c.Auth.Token = "outro" }, true},
		{"um parâmetro da autenticação", func(c *collection.Collection) { c.Auth.Params = map[string]string{"a": "1", "b": "3"} }, true},
		{"um parâmetro a menos", func(c *collection.Collection) { c.Auth.Params = map[string]string{"a": "1"} }, true},
		{
			// O mapa é outro, com as mesmas chaves e valores, em outra ordem
			// de escrita: é a mesma autenticação.
			"os mesmos parâmetros, em outro mapa",
			func(c *collection.Collection) { c.Auth.Params = map[string]string{"b": "2", "a": "1"} }, false,
		},
		{"os headers", func(c *collection.Collection) { c.Headers = []shared.KeyValue{{Key: "X-Meu", Value: "1"}} }, false},
		{"as variáveis", func(c *collection.Collection) { c.Variables = []shared.KeyValue{{Key: "token", Value: "x"}} }, false},
		{"os scripts", func(c *collection.Collection) { c.Scripts.PreRequest = "// meu" }, false},
		{"as opções", func(c *collection.Collection) { c.Options.TimeoutSeconds = 7 }, false},
		{"a origem e o vínculo", func(c *collection.Collection) { c.Origin, c.Source = collection.OriginMCP, nil }, false},
	}
	for _, c := range cases {
		after := current()
		c.mutate(after)
		if got := MutatesSyncedFields(current(), after); got != c.want {
			t.Errorf("mudar %s: %v, quer %v", c.name, got, c.want)
		}
	}

	// Parâmetros vazios e ausentes são a mesma autenticação: é assim que ela
	// é gravada.
	withoutParams := &collection.Collection{Name: "Pets", Auth: collection.Auth{Type: collection.AuthBearer}}
	withEmptyMap := &collection.Collection{Name: "Pets", Auth: collection.Auth{Type: collection.AuthBearer, Params: map[string]string{}}}
	if MutatesSyncedFields(withoutParams, withEmptyMap) || MutatesSyncedFields(withEmptyMap, withoutParams) {
		t.Error("o mapa de parâmetros vazio contou como mudança")
	}
}
