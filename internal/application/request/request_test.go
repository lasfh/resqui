package request

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type fakeRepo struct {
	failures   map[string]error
	calls      []string
	contexts   []context.Context
	written    collection.Request
	writtenPtr *collection.Request
}

func (r *fakeRepo) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	r.calls = append(r.calls, call)
	r.contexts = append(r.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return r.failures[method]
}

var createdAt = shared.NewTimestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))

func savedReq() *collection.Request {
	return &collection.Request{
		ID: "r1", CollectionID: "c1", FolderID: new("p1"), Name: "listar", Description: "a de sempre",
		Method: "GET", URL: "{{base}}/users",
		Headers:       []shared.KeyValue{{Key: "X-A", Value: "1", Enabled: true}, {Key: "X-B", Value: "2", Enabled: true}},
		Query:         []shared.KeyValue{{Key: "q", Value: "1", Enabled: true}},
		PathVariables: []shared.KeyValue{{Key: "id", Value: "7", Enabled: true}},
		Cookies:       []shared.KeyValue{{Key: "sessao", Value: "abc", Enabled: true}},
		Body:          collection.Body{Mode: collection.BodyRaw, Raw: "{}", RawType: "json"},
		Auth:          collection.Auth{Type: collection.AuthBasic, Username: "ana", Password: "segredo"},
		Options:       collection.RequestOptions{TimeoutSeconds: new(5), CookieJar: new(true)},
		Scripts:       script.Scripts{PreRequest: "antes()", Test: "depois()"},
		Examples: []collection.Example{
			{ID: "e1", Name: "ok", Status: 200, Headers: []shared.KeyValue{}, Body: "{}"},
			{ID: "e2", Name: "nada", Status: 404, Headers: []shared.KeyValue{}},
		},
		SourceKey: "GET /users", Position: 4, CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

func folderLabel(id *string) string {
	if id == nil {
		return "<raiz>"
	}
	return *id
}

func (r *fakeRepo) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	if err := r.record(ctx, "GetCollection %s", id); err != nil {
		return nil, err
	}
	return &collection.Collection{ID: id, Name: "Demo"}, nil
}

// Corta exemplos como o banco real para validar que o aviso é contado antes.
func (r *fakeRepo) CreateRequest(ctx context.Context, req *collection.Request) error {
	if err := r.record(ctx, "CreateRequest %s %q pasta=%s chave=%q exemplos=%d", req.CollectionID, req.Name, folderLabel(req.FolderID), req.SourceKey, len(req.Examples)); err != nil {
		return err
	}
	r.written, r.writtenPtr = *req, req
	req.ID = "nova"
	req.Normalize()
	return nil
}

func (r *fakeRepo) GetRequest(ctx context.Context, id string) (*collection.Request, error) {
	if err := r.record(ctx, "GetRequest %s", id); err != nil {
		return nil, err
	}
	return savedReq(), nil
}

func (r *fakeRepo) UpdateRequest(ctx context.Context, req *collection.Request) error {
	if err := r.record(ctx, "UpdateRequest %s exemplos=%d", req.ID, len(req.Examples)); err != nil {
		return err
	}
	r.written, r.writtenPtr = *req, req
	req.Normalize()
	return nil
}

func (r *fakeRepo) DeleteRequest(ctx context.Context, id string) error {
	return r.record(ctx, "DeleteRequest %s", id)
}

func (r *fakeRepo) MoveRequest(ctx context.Context, id string, folderID *string, position int) error {
	return r.record(ctx, "MoveRequest %s pasta=%s posição=%d", id, folderLabel(folderID), position)
}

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

func makeExamples(n int) []collection.Example {
	list := make([]collection.Example, n)
	for i := range list {
		list[i] = collection.Example{Name: fmt.Sprintf("e%d", i+1), Status: 200}
	}
	return list
}

var largeBody = strings.Repeat("a", collection.MaxExampleBodyBytes+1)

func TestGetCollectionGetDelete(t *testing.T) {
	repo := &fakeRepo{}
	s := NewService(repo)

	c, err := s.GetCollection(t.Context(), "c1")
	if err != nil || !reflect.DeepEqual(c, &collection.Collection{ID: "c1", Name: "Demo"}) {
		t.Errorf("GetCollection = %+v, %v", c, err)
	}
	req, err := s.Get(t.Context(), "r1")
	if err != nil || !reflect.DeepEqual(req, savedReq()) {
		t.Errorf("Get = %+v, %v", req, err)
	}
	if err := s.Delete(t.Context(), "r1"); err != nil {
		t.Errorf("Delete = %v", err)
	}
	if want := []string{"GetCollection c1", "GetRequest r1", "DeleteRequest r1"}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
}

func TestCreate(t *testing.T) {
	col := &collection.Collection{ID: "c1", Name: "Demo"}

	repo := &fakeRepo{}
	req, warnings, err := NewService(repo).Create(t.Context(), col, collection.Request{
		Name: "listar", CollectionID: "outra", FolderID: new("p1"), SourceKey: "GET /users", Method: "POST", URL: "/users", Position: 9,
		Examples: makeExamples(2),
	})
	if err != nil {
		t.Fatal(err)
	}
	if req.ID != "nova" || req.CollectionID != "c1" || req.SourceKey != "" || req.Name != "listar" || req.Method != "POST" ||
		req.URL != "/users" || req.FolderID == nil || *req.FolderID != "p1" || req.Position != 9 || len(req.Examples) != 2 || req != repo.writtenPtr {
		t.Errorf("criada = %+v", req)
	}
	// Dentro dos tetos não há o que avisar: nem lista vazia.
	if warnings != nil {
		t.Errorf("avisos = %+v, quer nenhum", warnings)
	}
	// Uma gravação, e nenhuma leitura.
	if want := []string{`CreateRequest c1 "listar" pasta=p1 chave="" exemplos=2`}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}

	for _, unnamed := range []collection.Request{{}, {URL: "/users", Examples: makeExamples(collection.MaxExamples + 1)}} {
		repo = &fakeRepo{}
		_, warnings, err = NewService(repo).Create(t.Context(), col, unnamed)
		assertFailure(t, err, apperr.InvalidInput, "o nome da requisição é obrigatório")
		if len(repo.calls) != 0 || warnings != nil {
			t.Errorf("sem nome, o repositório foi chamado (%q) ou houve aviso (%+v)", repo.calls, warnings)
		}
	}

	// O nome só de espaços é um nome: a regra é o campo vazio, e não o texto
	// aparado. E basta uma letra, ou um espaço: não há tamanho mínimo.
	for _, name := range []string{"  ", " ", "x"} {
		repo = &fakeRepo{}
		if req, _, err := NewService(repo).Create(t.Context(), col, collection.Request{Name: name}); err != nil || req.Name != name {
			t.Errorf("o nome %q = %+v, %v; quer a requisição criada", name, req, err)
		}
	}
}

// Avisos de exemplos além de collection.MaxExamples / MaxExampleBodyBytes são
// contados antes da gravação (pois o repositório corta a lista).
func TestCreateWarnsOnTruncation(t *testing.T) {
	extra := makeExamples(collection.MaxExamples + 2)
	extra[0].Body = largeBody
	// Depois do teto de quantidade o corpo grande não conta: o exemplo nem é
	// guardado.
	extra[collection.MaxExamples].Body = largeBody

	repo := &fakeRepo{}
	req, warnings, err := NewService(repo).Create(t.Context(), &collection.Collection{ID: "c1"}, collection.Request{Name: "listar", Examples: extra})
	if err != nil {
		t.Fatal(err)
	}
	want := []portable.Warning{
		{Code: portable.CodeExamplesTruncated, Path: "listar", Message: "só os primeiros 50 exemplos foram guardados; vieram 52"},
		{Code: portable.CodeExamplesTruncated, Path: "listar", Message: `o corpo do exemplo "e1" passou de 1 MiB e foi cortado`},
	}
	if !reflect.DeepEqual(warnings, want) {
		t.Errorf("avisos = %+v\nquer     %+v", warnings, want)
	}
	// O repositório recebeu a lista inteira, e a requisição que volta é a que
	// ele cortou.
	if len(repo.written.Examples) != collection.MaxExamples+2 || len(req.Examples) != collection.MaxExamples || len(req.Examples[0].Body) != collection.MaxExampleBodyBytes {
		t.Errorf("o repositório recebeu %d exemplos e devolveu %d, o primeiro com %d bytes", len(repo.written.Examples), len(req.Examples), len(req.Examples[0].Body))
	}
	// A lista de quem chamou não foi cortada nem trocada.
	if len(extra) != collection.MaxExamples+2 || len(extra[0].Body) != collection.MaxExampleBodyBytes+1 {
		t.Errorf("a lista recebida foi mexida: %d exemplos, o primeiro com %d bytes", len(extra), len(extra[0].Body))
	}
}

func TestExamplesWarnings(t *testing.T) {
	withBody := func(n int, bigIdx ...int) []collection.Example {
		list := makeExamples(n)
		for _, i := range bigIdx {
			list[i].Body = largeBody
		}
		return list
	}
	atLimit := makeExamples(1)
	atLimit[0].Body = largeBody[:collection.MaxExampleBodyBytes]

	cases := []struct {
		name     string
		examples []collection.Example
		want     []string
	}{
		{"nenhum exemplo", nil, nil},
		{"dentro dos tetos", makeExamples(collection.MaxExamples), nil},
		{"o corpo do tamanho exato do teto", atLimit, nil},
		{"um exemplo a mais", makeExamples(collection.MaxExamples + 1), []string{"só os primeiros 50 exemplos foram guardados; vieram 51"}},
		{"um corpo grande", withBody(3, 1), []string{`o corpo do exemplo "e2" passou de 1 MiB e foi cortado`}},
		{
			"dois corpos grandes, na ordem da lista", withBody(3, 2, 0),
			[]string{`o corpo do exemplo "e1" passou de 1 MiB e foi cortado`, `o corpo do exemplo "e3" passou de 1 MiB e foi cortado`},
		},
		{
			"a quantidade e o corpo do último que fica", withBody(collection.MaxExamples+1, collection.MaxExamples-1),
			[]string{"só os primeiros 50 exemplos foram guardados; vieram 51", `o corpo do exemplo "e50" passou de 1 MiB e foi cortado`},
		},
		{
			"o corpo grande do que não fica não é avisado", withBody(collection.MaxExamples+1, collection.MaxExamples),
			[]string{"só os primeiros 50 exemplos foram guardados; vieram 51"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			warnings := examplesWarnings(i18n.PtBR, "R", c.examples)
			var msgs []string
			for _, w := range warnings {
				if w.Code != portable.CodeExamplesTruncated || w.Path != "R" {
					t.Errorf("aviso = %+v, quer o código %q e o caminho R", w, portable.CodeExamplesTruncated)
				}
				msgs = append(msgs, w.Message)
			}
			if !slices.Equal(msgs, c.want) {
				t.Errorf("avisos = %q\nquer     %q", msgs, c.want)
			}
		})
	}
}

func TestWarningsInContextLocale(t *testing.T) {
	extra := makeExamples(collection.MaxExamples + 1)
	extra[0].Body = largeBody
	texts := map[i18n.Locale][]string{
		i18n.PtBR: {"só os primeiros 50 exemplos foram guardados; vieram 51", `o corpo do exemplo "e1" passou de 1 MiB e foi cortado`},
		i18n.En:   {"only the first 50 examples were saved; 51 were sent", `the body of example "e1" exceeded 1 MiB and was truncated`},
		i18n.Es:   {"solo se guardaron los primeros 50 ejemplos; llegaron 51", `el cuerpo del ejemplo "e1" superó los 1 MiB y se truncó`},
	}
	msgs := func(warnings []portable.Warning) []string {
		out := make([]string, len(warnings))
		for i, w := range warnings {
			out[i] = w.Message
		}
		return out
	}
	for locale, want := range texts {
		ctx := i18n.WithLocale(t.Context(), locale)
		s := NewService(&fakeRepo{})
		_, warnings, err := s.Create(ctx, &collection.Collection{ID: "c1"}, collection.Request{Name: "listar", Examples: extra})
		if err != nil || !slices.Equal(msgs(warnings), want) {
			t.Errorf("%s, ao criar: %q (%v)\nquer %q", locale, msgs(warnings), err, want)
		}
		_, warnings, err = s.Update(ctx, savedReq(), collection.Request{Examples: extra}, dto.PresentFields{"examples": true})
		if err != nil || !slices.Equal(msgs(warnings), want) {
			t.Errorf("%s, ao atualizar: %q (%v)\nquer %q", locale, msgs(warnings), err, want)
		}
	}
}

func TestUpdate(t *testing.T) {
	otherDate := shared.NewTimestamp(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	newKVs := []shared.KeyValue{{Key: "X-C", Value: "3", Enabled: true}}
	cases := []struct {
		name     string
		incoming collection.Request        // o corpo decodificado
		present  dto.PresentFields         // as chaves que vieram nele
		want     func(*collection.Request) // o que muda na requisição salva
	}{
		{
			"só o nome: o resto fica", collection.Request{Name: "outro"}, dto.PresentFields{"name": true},
			func(r *collection.Request) { r.Name = "outro" },
		},
		{
			"método, URL e descrição", collection.Request{Method: "POST", URL: "/novo"}, dto.PresentFields{"method": true, "url": true, "description": true},
			func(r *collection.Request) { r.Method, r.URL, r.Description = "POST", "/novo", "" },
		},
		{
			"cada lista que vem substitui a gravada por inteiro",
			collection.Request{Headers: newKVs, Query: newKVs, PathVariables: newKVs, Cookies: newKVs},
			dto.PresentFields{"headers": true, "query": true, "pathVariables": true, "cookies": true},
			func(r *collection.Request) {
				r.Headers, r.Query, r.PathVariables, r.Cookies = newKVs, newKVs, newKVs, newKVs
			},
		},
		{
			"o corpo que vem substitui o gravado por inteiro",
			collection.Request{Body: collection.Body{Mode: collection.BodyForm, Fields: []collection.BodyField{{Key: "a", Value: "1"}}}}, dto.PresentFields{"body": true},
			func(r *collection.Request) {
				r.Body = collection.Body{Mode: collection.BodyForm, Fields: []collection.BodyField{{Key: "a", Value: "1"}}}
			},
		},
		{
			// O segredo do tipo de autenticação anterior não sobrevive à troca.
			"a autenticação que vem substitui a gravada por inteiro",
			collection.Request{Auth: collection.Auth{Type: collection.AuthBearer, Token: "t"}}, dto.PresentFields{"auth": true},
			func(r *collection.Request) { r.Auth = collection.Auth{Type: collection.AuthBearer, Token: "t"} },
		},
		{
			// A chave ausente dentro das opções é o "herdar da coleção".
			"as opções que vêm substituem as gravadas por inteiro",
			collection.Request{Options: collection.RequestOptions{FollowRedirects: new(false)}}, dto.PresentFields{"options": true},
			func(r *collection.Request) { r.Options = collection.RequestOptions{FollowRedirects: new(false)} },
		},
		{
			"as opções vazias que vêm devolvem a requisição às da coleção",
			collection.Request{}, dto.PresentFields{"options": true},
			func(r *collection.Request) { r.Options = collection.RequestOptions{} },
		},
		{
			// A fase de script que não vier fica vazia.
			"os scripts que vêm substituem os gravados por inteiro",
			collection.Request{Scripts: script.Scripts{Test: "só o teste()"}}, dto.PresentFields{"scripts": true},
			func(r *collection.Request) { r.Scripts = script.Scripts{Test: "só o teste()"} },
		},
		{
			"os exemplos que vêm substituem os gravados por inteiro",
			collection.Request{Examples: []collection.Example{{Name: "novo", Status: 201}}}, dto.PresentFields{"examples": true},
			func(r *collection.Request) { r.Examples = []collection.Example{{Name: "novo", Status: 201}} },
		},
		{
			// O repositório normaliza ao gravar; o serviço entrega o que veio.
			`"examples": null chega ao repositório como veio`, collection.Request{}, dto.PresentFields{"examples": true},
			func(r *collection.Request) { r.Examples = nil },
		},
		{
			"identidade, coleção, pasta, posição, chave da operação e datas são aceitas no corpo e ignoradas",
			collection.Request{ID: "outro", CollectionID: "outra", FolderID: new("p9"), Position: 99, SourceKey: "POST /x", Name: "outro", CreatedAt: otherDate, UpdatedAt: otherDate},
			dto.PresentFields{"id": true, "collectionId": true, "folderId": true, "position": true, "sourceKey": true, "name": true, "createdAt": true, "updatedAt": true},
			func(r *collection.Request) { r.Name = "outro" },
		},
		{
			// A pasta nula que vem no corpo não leva a requisição para a raiz:
			// mover é de outra rota.
			`"folderId": null não move a requisição`, collection.Request{}, dto.PresentFields{"folderId": true},
			func(*collection.Request) {},
		},
		{
			// Um PUT que só renomeia não devolve a requisição às opções da
			// coleção.
			"o que não veio não muda, tenha o valor que tiver",
			collection.Request{Name: "ignorado", Method: "DELETE", Headers: newKVs, Options: collection.RequestOptions{}, Examples: []collection.Example{{Name: "x"}}},
			dto.PresentFields{}, func(*collection.Request) {},
		},
		{
			// A presença casa como o decodificador casa as chaves.
			"a chave em outra caixa conta como presente", collection.Request{Name: "caixa"}, dto.PresentFields{"NAME": true},
			func(r *collection.Request) { r.Name = "caixa" },
		},
		{
			// O PUT não exige nome: só a criação.
			"o nome vazio que veio é gravado", collection.Request{}, dto.PresentFields{"name": true},
			func(r *collection.Request) { r.Name = "" },
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			current := savedReq()
			req, warnings, err := NewService(repo).Update(t.Context(), current, c.incoming, c.present)
			if err != nil {
				t.Fatal(err)
			}
			want := savedReq()
			c.want(want)
			// O que o repositório recebeu é a requisição salva com o que veio
			// por cima.
			if !reflect.DeepEqual(&repo.written, want) {
				t.Errorf("gravou  %+v\nquer    %+v", repo.written, want)
			}
			// O registro recebido é o que é gravado e devolvido.
			if req != current || req != repo.writtenPtr {
				t.Errorf("o que foi devolvido não é o registro recebido, ou não é o que foi gravado")
			}
			if warnings != nil {
				t.Errorf("avisos = %+v, quer nenhum", warnings)
			}
			// Uma gravação, e nenhuma leitura: reler aqui mudaria o que fica
			// quando outra escrita entra enquanto o corpo do PUT ainda chega.
			if wantCalls := []string{fmt.Sprintf("UpdateRequest r1 exemplos=%d", len(want.Examples))}; !slices.Equal(repo.calls, wantCalls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, wantCalls)
			}
		})
	}
}

func TestUpdateWarnsOnTruncation(t *testing.T) {
	extra := makeExamples(collection.MaxExamples + 1)
	cases := []struct {
		name     string
		incoming collection.Request
		present  dto.PresentFields
		want     []portable.Warning
	}{
		{
			"exemplos a mais, e o nome novo no caminho",
			collection.Request{Name: "outro", Examples: extra}, dto.PresentFields{"name": true, "examples": true},
			[]portable.Warning{{Code: portable.CodeExamplesTruncated, Path: "outro", Message: "só os primeiros 50 exemplos foram guardados; vieram 51"}},
		},
		{
			"a chave em outra caixa conta como presente",
			collection.Request{Examples: extra}, dto.PresentFields{"EXAMPLES": true},
			[]portable.Warning{{Code: portable.CodeExamplesTruncated, Path: "listar", Message: "só os primeiros 50 exemplos foram guardados; vieram 51"}},
		},
		{
			// A lista não veio: nada é contado, e a gravada fica.
			"sem a chave dos exemplos não há aviso", collection.Request{Name: "outro", Examples: extra}, dto.PresentFields{"name": true}, nil,
		},
		{
			"os exemplos dentro dos tetos não avisam", collection.Request{Examples: makeExamples(3)}, dto.PresentFields{"examples": true}, nil,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			_, warnings, err := NewService(repo).Update(t.Context(), savedReq(), c.incoming, c.present)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(warnings, c.want) {
				t.Errorf("avisos = %+v\nquer     %+v", warnings, c.want)
			}
		})
	}

	// O que conta é o que VEIO: a requisição que já tivesse exemplos além dos
	// tetos — o repositório não a devolve assim, mas a regra não depende
	// disso — não é avisada por um PUT que não trouxe a lista.
	savedWithExtra := savedReq()
	savedWithExtra.Examples = extra
	_, warnings, err := NewService(&fakeRepo{}).Update(t.Context(), savedWithExtra, collection.Request{Name: "outro"}, dto.PresentFields{"name": true})
	if err != nil || warnings != nil {
		t.Errorf("PUT sem a lista, sobre exemplos além do teto: avisos = %+v (%v), quer nenhum", warnings, err)
	}
}

func TestMove(t *testing.T) {
	cases := []struct {
		name     string
		folderID *string
		position int
		calls    []string
	}{
		{"para uma pasta", new("p9"), 3, []string{"MoveRequest r1 pasta=p9 posição=3", "GetRequest r1"}},
		{"para a raiz", nil, 7, []string{"MoveRequest r1 pasta=<raiz> posição=7", "GetRequest r1"}},
		{"para a posição zero", new("p9"), 0, []string{"MoveRequest r1 pasta=p9 posição=0", "GetRequest r1"}},
		{"para uma posição negativa", nil, -2, []string{"MoveRequest r1 pasta=<raiz> posição=-2", "GetRequest r1"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			req, err := NewService(repo).Move(t.Context(), "r1", c.folderID, c.position)
			if err != nil {
				t.Fatal(err)
			}
			// A resposta é a requisição como a busca a devolveu.
			if !reflect.DeepEqual(req, savedReq()) {
				t.Errorf("devolveu %+v, quer a requisição relida", req)
			}
			if !slices.Equal(repo.calls, c.calls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, c.calls)
			}
		})
	}

	// A pasta de outra coleção chega do repositório como um erro comum, e é
	// falha do servidor, com o contexto do mover.
	repo := &fakeRepo{failures: map[string]error{"MoveRequest": i18n.Errorf("pasta-pai pertence a outra coleção")}}
	_, err := NewService(repo).Move(t.Context(), "r1", new("alheia"), 0)
	assertFailure(t, err, apperr.Internal, "mover requisição: pasta-pai pertence a outra coleção")
	if want := []string{"MoveRequest r1 pasta=alheia posição=0"}; !slices.Equal(repo.calls, want) {
		t.Errorf("depois da recusa o repositório recebeu %q, quer %q", repo.calls, want)
	}
}

func TestDuplicate(t *testing.T) {
	suffixes := map[i18n.Locale]string{i18n.PtBR: "listar (cópia)", i18n.En: "listar (copy)", i18n.Es: "listar (copia)"}
	for locale, name := range suffixes {
		t.Run(string(locale), func(t *testing.T) {
			repo := &fakeRepo{}
			copied, err := NewService(repo).Duplicate(i18n.WithLocale(t.Context(), locale), "r1")
			if err != nil {
				t.Fatal(err)
			}
			// O que o repositório recebeu: a original, sem identidade.
			want := savedReq()
			want.ID, want.SourceKey, want.Name = "", "", name
			want.Examples[0].ID, want.Examples[1].ID = "", ""
			if !reflect.DeepEqual(&repo.written, want) {
				t.Errorf("gravou  %+v\nquer    %+v", repo.written, want)
			}
			// E a resposta é a cópia como ele a gravou.
			if copied != repo.writtenPtr || copied.ID != "nova" {
				t.Errorf("a cópia devolvida não é a que o repositório gravou: %+v", copied)
			}
			if wantCalls := []string{"GetRequest r1", fmt.Sprintf(`CreateRequest c1 %q pasta=p1 chave="" exemplos=2`, name)}; !slices.Equal(repo.calls, wantCalls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, wantCalls)
			}
		})
	}

	// A lista de exemplos da cópia é outra: tirar o id dos exemplos dela não
	// mexe nos da original.
	original := savedReq()
	sameRef := &sameInstanceRepo{fakeRepo: &fakeRepo{}, original: original}
	if _, err := NewService(sameRef).Duplicate(t.Context(), "r1"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(original, savedReq()) {
		t.Errorf("a original foi mexida pela cópia: %+v", original)
	}

	// A requisição sem exemplos é copiada com a lista vazia, e não nula.
	withoutExamples := savedReq()
	withoutExamples.Examples = nil
	sameRef = &sameInstanceRepo{fakeRepo: &fakeRepo{}, original: withoutExamples}
	if _, err := NewService(sameRef).Duplicate(t.Context(), "r1"); err != nil {
		t.Fatal(err)
	}
	if got := sameRef.written.Examples; got == nil || len(got) != 0 {
		t.Errorf("exemplos da cópia = %#v, quer a lista vazia", got)
	}
}

type sameInstanceRepo struct {
	*fakeRepo
	original *collection.Request
}

func (r *sameInstanceRepo) GetRequest(ctx context.Context, id string) (*collection.Request, error) {
	if err := r.record(ctx, "GetRequest %s", id); err != nil {
		return nil, err
	}
	return r.original, nil
}

func TestRepositoryErrors(t *testing.T) {
	ctx := t.Context()
	disk := errors.New("disco cheio")
	cases := []struct {
		name   string // o método do serviço, e onde ele falha
		method string // o método do repositório que falha
		ctxMsg string // o começo da mensagem
		call   func(*Service) error
		calls  []string // o que o repositório recebeu até a falha
	}{
		{
			"GetCollection", "GetCollection", "buscar coleção",
			func(s *Service) error { _, err := s.GetCollection(ctx, "c1"); return err },
			[]string{"GetCollection c1"},
		},
		{
			// A pasta que não existe é o não encontrado da criação.
			"Create", "CreateRequest", "criar requisição",
			func(s *Service) error {
				_, _, err := s.Create(ctx, &collection.Collection{ID: "c1"}, collection.Request{Name: "listar", Examples: makeExamples(collection.MaxExamples + 1)})
				return err
			},
			[]string{`CreateRequest c1 "listar" pasta=<raiz> chave="" exemplos=51`},
		},
		{
			"Get", "GetRequest", "buscar requisição",
			func(s *Service) error { _, err := s.Get(ctx, "r1"); return err },
			[]string{"GetRequest r1"},
		},
		{
			// A requisição apagada entre a busca do handler e a gravação é o
			// não encontrado da gravação, com o contexto dela.
			"Update", "UpdateRequest", "atualizar requisição",
			func(s *Service) error {
				_, _, err := s.Update(ctx, savedReq(), collection.Request{Examples: makeExamples(collection.MaxExamples + 1)}, dto.PresentFields{"examples": true})
				return err
			},
			[]string{"UpdateRequest r1 exemplos=51"},
		},
		{
			"Delete", "DeleteRequest", "remover requisição",
			func(s *Service) error { return s.Delete(ctx, "r1") },
			[]string{"DeleteRequest r1"},
		},
		{
			// A requisição e a pasta que não existem dão o mesmo não encontrado.
			"Move, ao mover", "MoveRequest", "mover requisição",
			func(s *Service) error { _, err := s.Move(ctx, "r1", nil, 1); return err },
			[]string{"MoveRequest r1 pasta=<raiz> posição=1"},
		},
		{
			// A requisição apagada entre o mover e a busca que responde.
			"Move, ao reler", "GetRequest", "buscar requisição",
			func(s *Service) error { _, err := s.Move(ctx, "r1", nil, 1); return err },
			[]string{"MoveRequest r1 pasta=<raiz> posição=1", "GetRequest r1"},
		},
		{
			"Duplicate, ao buscar", "GetRequest", "buscar requisição",
			func(s *Service) error { _, err := s.Duplicate(ctx, "r1"); return err },
			[]string{"GetRequest r1"},
		},
		{
			// A pasta da original que sumiu entre a busca e a gravação da cópia.
			"Duplicate, ao gravar", "CreateRequest", "duplicar requisição",
			func(s *Service) error { _, err := s.Duplicate(ctx, "r1"); return err },
			[]string{"GetRequest r1", `CreateRequest c1 "listar (cópia)" pasta=p1 chave="" exemplos=2`},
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

func TestFailureReturnsNoWarnings(t *testing.T) {
	extra := makeExamples(collection.MaxExamples + 1)
	disk := errors.New("disco cheio")

	req, warnings, err := NewService(&fakeRepo{failures: map[string]error{"CreateRequest": disk}}).
		Create(t.Context(), &collection.Collection{ID: "c1"}, collection.Request{Name: "listar", Examples: extra})
	if err == nil || req != nil || warnings != nil {
		t.Errorf("criação que falhou = %+v, %+v, %v; quer só o erro", req, warnings, err)
	}
	req, warnings, err = NewService(&fakeRepo{failures: map[string]error{"UpdateRequest": disk}}).
		Update(t.Context(), savedReq(), collection.Request{Examples: extra}, dto.PresentFields{"examples": true})
	if err == nil || req != nil || warnings != nil {
		t.Errorf("PUT que falhou = %+v, %+v, %v; quer só o erro", req, warnings, err)
	}
}

func TestImmutablePUTFields(t *testing.T) {
	want := []string{"id", "collectionId", "folderId", "position", "sourceKey", "createdAt", "updatedAt"}
	if !slices.Equal(immutableFields, want) {
		t.Errorf("immutableFields = %q, quer %q", immutableFields, want)
	}
}
