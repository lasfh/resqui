package example

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type fakeRepo struct {
	failures       map[string]error
	calls          []string
	contexts       []context.Context
	stored         *collection.Request
	written        collection.Request
	writtenPtr     *collection.Request
	mock           mock.Mock
	mockPtr        *mock.Mock
	conflictOnSave bool
	conflictName   string
	existingMocks  []*mock.Mock
}

func (r *fakeRepo) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	r.calls = append(r.calls, call)
	r.contexts = append(r.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return r.failures[method]
}

func savedReq(n int) *collection.Request {
	req := &collection.Request{
		ID: "r1", CollectionID: "c1", Name: "buscar", Method: "GET", URL: "{{host}}/users/:id?campos=todos",
		Headers: []shared.KeyValue{}, Query: []shared.KeyValue{}, PathVariables: []shared.KeyValue{}, Cookies: []shared.KeyValue{},
		Body: collection.Body{Mode: collection.BodyNone}, Auth: collection.Auth{Type: collection.AuthInherit},
		Examples: make([]collection.Example, n), Position: 1,
	}
	for i := range req.Examples {
		req.Examples[i] = collection.Example{ID: fmt.Sprintf("e%d", i+1), Name: fmt.Sprintf("exemplo %d", i+1), Status: 200 + i, Headers: []shared.KeyValue{}, Body: "{}"}
	}
	return req
}

func (r *fakeRepo) GetRequest(ctx context.Context, id string) (*collection.Request, error) {
	if err := r.record(ctx, "GetRequest %s", id); err != nil {
		return nil, err
	}
	if r.stored != nil {
		return r.stored, nil
	}
	return savedReq(2), nil
}

// UpdateRequest captura o corpo antes de Normalize truncá-lo, como o banco faz.
func (r *fakeRepo) UpdateRequest(ctx context.Context, req *collection.Request) error {
	if err := r.record(ctx, "UpdateRequest %s exemplos=%d", req.ID, len(req.Examples)); err != nil {
		return err
	}
	r.written, r.writtenPtr = *req, req
	req.Normalize()
	return nil
}

func (r *fakeRepo) ListMocks(ctx context.Context, _ string) ([]*mock.Mock, error) {
	if err := r.record(ctx, "ListMocks"); err != nil {
		return nil, err
	}
	return r.existingMocks, nil
}

func (r *fakeRepo) CreateMock(ctx context.Context, m *mock.Mock) error {
	if err := r.record(ctx, "CreateMock %s %q", m.CollectionID, m.Name); err != nil {
		return err
	}
	if r.conflictOnSave && m.Name == r.conflictName {
		return mock.ErrMockConflict
	}
	r.mock, r.mockPtr = *m, m
	m.ID = "novo"
	return nil
}

func newService(repo *fakeRepo) *Service {
	return NewService(repo)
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

var largeBody = strings.Repeat("a", collection.MaxExampleBodyBytes+1)

var serverIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

func TestGetRequest(t *testing.T) {
	repo := &fakeRepo{}
	req, err := newService(repo).GetRequest(t.Context(), "r1")
	if err != nil || !reflect.DeepEqual(req, savedReq(2)) {
		t.Errorf("GetRequest = %+v, %v", req, err)
	}
	if want := []string{"GetRequest r1"}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
}

func TestCreate(t *testing.T) {
	repo := &fakeRepo{}
	req := savedReq(1)
	// Capacidade acima de MaxExamples garante que o limite olha len, não cap.
	received := make([]collection.Example, 1, collection.MaxExamples+14)
	copy(received, req.Examples)
	req.Examples = received

	ex := collection.Example{
		ID: "do-cliente", Name: "  Achado ", Status: 200, StatusText: "200 OK",
		Headers: []shared.KeyValue{{Key: "A", Value: "1", Enabled: true}}, Body: `{"id":42}`, Language: "json", Method: "GET", URL: "http://x",
	}
	saved, warnings, err := newService(repo).Create(t.Context(), req, ex)
	if err != nil {
		t.Fatal(err)
	}
	if saved != req || saved != repo.writtenPtr {
		t.Errorf("a requisição devolvida não é a recebida, ou não é a que foi gravada")
	}
	if len(saved.Examples) != 2 || !reflect.DeepEqual(saved.Examples[0], savedReq(1).Examples[0]) {
		t.Fatalf("exemplos = %+v, quer o de antes e o novo, nessa ordem", saved.Examples)
	}
	created := saved.Examples[1]
	if !serverIDPattern.MatchString(created.ID) {
		t.Errorf("id do exemplo novo = %q, quer um id do servidor", created.ID)
	}
	ex.ID, ex.Name = created.ID, "Achado"
	if !reflect.DeepEqual(created, ex) {
		t.Errorf("exemplo novo = %+v\nquer          %+v", created, ex)
	}
	if warnings != nil {
		t.Errorf("avisos = %+v, quer nenhum", warnings)
	}
	if want := []string{"UpdateRequest r1 exemplos=2"}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
	// Não pode mutar o slice do chamador.
	if got := received[:2][1]; !reflect.DeepEqual(got, collection.Example{}) {
		t.Errorf("o exemplo novo foi escrito na lista recebida: %+v", got)
	}

	other, _, err := newService(&fakeRepo{}).Create(t.Context(), savedReq(0), collection.Example{Status: 200})
	if err != nil || other.Examples[0].ID == created.ID {
		t.Errorf("o segundo exemplo ganhou o id do primeiro (%q), ou falhou: %v", created.ID, err)
	}
}

func TestCreateRejects(t *testing.T) {
	const (
		limitMsg  = "a requisição já tem 50 exemplos, o máximo: apague um antes de guardar outro"
		statusMsg = "o status do exemplo precisa estar entre 100 e 599"
	)
	cases := []struct {
		name     string
		examples int
		status   int
		kind     apperr.Kind
		msg      string
	}{
		{"no teto", collection.MaxExamples, 200, apperr.Unprocessable, limitMsg},
		{"além do teto", collection.MaxExamples + 3, 200, apperr.Unprocessable, limitMsg},
		{"no teto e com o status fora da faixa: o teto vem primeiro", collection.MaxExamples, 42, apperr.Unprocessable, limitMsg},
		{"um a menos que o teto", collection.MaxExamples - 1, 200, 0, ""},
		{"status 99", 0, 99, apperr.InvalidInput, statusMsg},
		{"status 600", 0, 600, apperr.InvalidInput, statusMsg},
		{"status zero", 0, 0, apperr.InvalidInput, statusMsg},
		{"status negativo", 0, -200, apperr.InvalidInput, statusMsg},
		{"status 100", 0, 100, 0, ""},
		{"status 599", 0, 599, 0, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			req := savedReq(c.examples)
			saved, warnings, err := newService(repo).Create(t.Context(), req, collection.Example{Name: "novo", Status: c.status, Body: largeBody})
			if c.msg == "" {
				if err != nil || len(saved.Examples) != c.examples+1 {
					t.Fatalf("o exemplo devia ser guardado: %v", err)
				}
				return
			}
			assertFailure(t, err, c.kind, c.msg)
			if saved != nil || warnings != nil {
				t.Errorf("a recusa devolveu a requisição (%v) ou avisos (%+v)", saved != nil, warnings)
			}
			if len(repo.calls) != 0 {
				t.Errorf("recusado, e o repositório foi chamado: %q", repo.calls)
			}
			if len(req.Examples) != c.examples {
				t.Errorf("a requisição recusada ficou com %d exemplos, tinha %d", len(req.Examples), c.examples)
			}
		})
	}
}

func TestExampleName(t *testing.T) {
	cases := []struct {
		name string
		ex   collection.Example
		want string
	}{
		{"o nome que veio", collection.Example{Name: "Achado", Status: 200, StatusText: "OK"}, "Achado"},
		{"o nome aparado", collection.Example{Name: " \tAchado\n", Status: 200}, "Achado"},
		{"sem nome, com o texto do status", collection.Example{Status: 404, StatusText: "Not Found"}, "404 Not Found"},
		{"o texto que já começa pelo status não o repete", collection.Example{Status: 404, StatusText: "404 Not Found"}, "404 Not Found"},
		{"o texto do status aparado", collection.Example{Status: 200, StatusText: "  OK "}, "200 OK"},
		{"o texto de outro status é o que veio", collection.Example{Status: 200, StatusText: "404 Not Found"}, "200 404 Not Found"},
		// Só o texto que COMEÇA pelo status o dispensa: o que o traz no meio
		// ou no fim ganha o status na frente, como qualquer outro.
		{"o texto que traz o status no meio", collection.Example{Status: 200, StatusText: "HTTP 200 OK"}, "200 HTTP 200 OK"},
		{"o texto que acaba no status", collection.Example{Status: 404, StatusText: "erro 404"}, "404 erro 404"},
		{"o nome só de espaços vale como nenhum", collection.Example{Name: "   ", Status: 201, StatusText: "Created"}, "201 Created"},
		{"sem nome e sem texto: o texto padrão do status", collection.Example{Status: 404}, "404 Not Found"},
		{"o texto só de espaços vale como nenhum", collection.Example{Status: 503, StatusText: " "}, "503 Service Unavailable"},
	}
	s := NewService(&fakeRepo{})
	for _, c := range cases {
		if got := s.exampleName(c.ex); got != c.want {
			t.Errorf("%s: %q, quer %q", c.name, got, c.want)
		}
	}

	s = newService(&fakeRepo{})
	for status, want := range map[int]string{200: "200 OK", 404: "404 Not Found", 418: "418 I'm a teapot", 299: "299 "} {
		if got := s.exampleName(collection.Example{Status: status}); got != want {
			t.Errorf("status %d sem nome: %q, quer %q", status, got, want)
		}
	}
}

func TestBodyTruncationWarning(t *testing.T) {
	texts := map[i18n.Locale]string{
		i18n.PtBR: `O corpo do exemplo "404 Not Found" passava de 1024 KiB e foi cortado.`,
		i18n.En:   `The body of example "404 Not Found" exceeded 1024 KiB and was truncated.`,
		i18n.Es:   `El cuerpo del ejemplo "404 Not Found" superaba los 1024 KiB y se truncó.`,
	}
	big := collection.Example{Status: 404, Body: largeBody}
	for locale, msg := range texts {
		ctx := i18n.WithLocale(t.Context(), locale)
		want := []portable.Warning{{Code: portable.CodeExamplesTruncated, Path: "buscar", Message: msg}}

		repo := &fakeRepo{}
		saved, warnings, err := newService(repo).Create(ctx, savedReq(1), big)
		if err != nil || !reflect.DeepEqual(warnings, want) {
			t.Errorf("%s, ao guardar: %+v (%v)\nquer %+v", locale, warnings, err, want)
		}
		if len(repo.written.Examples[1].Body) != collection.MaxExampleBodyBytes+1 || len(saved.Examples[1].Body) != collection.MaxExampleBodyBytes {
			t.Errorf("%s, ao guardar: o repositório recebeu %d bytes e devolveu %d", locale, len(repo.written.Examples[1].Body), len(saved.Examples[1].Body))
		}

		repo = &fakeRepo{}
		saved, warnings, err = newService(repo).Update(ctx, savedReq(2), "e2", big)
		if err != nil || !reflect.DeepEqual(warnings, want) {
			t.Errorf("%s, ao trocar: %+v (%v)\nquer %+v", locale, warnings, err, want)
		}
		if len(repo.written.Examples[1].Body) != collection.MaxExampleBodyBytes+1 || len(saved.Examples[1].Body) != collection.MaxExampleBodyBytes {
			t.Errorf("%s, ao trocar: o repositório recebeu %d bytes e devolveu %d", locale, len(repo.written.Examples[1].Body), len(saved.Examples[1].Body))
		}
	}
}

func TestExampleWarnings(t *testing.T) {
	atLimit := collection.Example{Name: "ok", Status: 200, Body: largeBody[:collection.MaxExampleBodyBytes]}
	for _, ex := range []collection.Example{{Name: "vazio", Status: 200}, atLimit} {
		if warnings := exampleWarnings(i18n.PtBR, "R", ex); warnings != nil {
			t.Errorf("o exemplo %q, com %d bytes, avisou: %+v", ex.Name, len(ex.Body), warnings)
		}
	}
	texts := map[i18n.Locale]string{
		i18n.PtBR: `O corpo do exemplo "ok" passava de 1024 KiB e foi cortado.`,
		i18n.En:   `The body of example "ok" exceeded 1024 KiB and was truncated.`,
		i18n.Es:   `El cuerpo del ejemplo "ok" superaba los 1024 KiB y se truncó.`,
	}
	for locale, msg := range texts {
		want := []portable.Warning{{Code: portable.CodeExamplesTruncated, Path: "R", Message: msg}}
		if warnings := exampleWarnings(locale, "R", collection.Example{Name: "ok", Status: 200, Body: largeBody}); !reflect.DeepEqual(warnings, want) {
			t.Errorf("%s: %+v\nquer %+v", locale, warnings, want)
		}
	}
}

func TestCheckExample(t *testing.T) {
	repo := &fakeRepo{}
	s := newService(repo)
	req := savedReq(3)
	for _, id := range []string{"e1", "e2", "e3"} {
		if err := s.CheckExample(t.Context(), req, id); err != nil {
			t.Errorf("CheckExample(%s) = %v, quer nil", id, err)
		}
	}
	for _, id := range []string{"e4", "", "E1", "r1"} {
		assertFailure(t, s.CheckExample(t.Context(), req, id), apperr.NotFound, "buscar exemplo: não encontrado")
	}
	assertFailure(t, s.CheckExample(t.Context(), savedReq(0), "e1"), apperr.NotFound, "buscar exemplo: não encontrado")
	if len(repo.calls) != 0 {
		t.Errorf("a conferência foi ao repositório: %q", repo.calls)
	}
}

func TestUpdate(t *testing.T) {
	repo := &fakeRepo{}
	req := savedReq(3)
	received := req.Examples

	ex := collection.Example{ID: "outro", Name: " Renomeado ", Status: 202, Language: "xml"}
	saved, warnings, err := newService(repo).Update(t.Context(), req, "e2", ex)
	if err != nil {
		t.Fatal(err)
	}
	if saved != req || saved != repo.writtenPtr {
		t.Errorf("a requisição devolvida não é a recebida, ou não é a que foi gravada")
	}
	want := savedReq(3).Examples
	want[1] = collection.Example{ID: "e2", Name: "Renomeado", Status: 202, Language: "xml"}
	if !reflect.DeepEqual(repo.written.Examples, want) {
		t.Errorf("gravou  %+v\nquer    %+v", repo.written.Examples, want)
	}
	if warnings != nil {
		t.Errorf("avisos = %+v, quer nenhum", warnings)
	}
	if wantCalls := []string{"UpdateRequest r1 exemplos=3"}; !slices.Equal(repo.calls, wantCalls) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, wantCalls)
	}
	if !reflect.DeepEqual(received, savedReq(3).Examples) {
		t.Errorf("a lista recebida foi mexida: %+v", received)
	}
}

func TestUpdateRejects(t *testing.T) {
	const statusMsg = "o status do exemplo precisa estar entre 100 e 599"
	cases := []struct {
		name      string
		exampleID string
		status    int
		kind      apperr.Kind
		msg       string
	}{
		{"o exemplo que não existe", "nada", 200, apperr.NotFound, "buscar exemplo: não encontrado"},
		{"o exemplo que não existe, com o status fora da faixa", "nada", 42, apperr.NotFound, "buscar exemplo: não encontrado"},
		{"sem id", "", 200, apperr.NotFound, "buscar exemplo: não encontrado"},
		{"status 99", "e1", 99, apperr.InvalidInput, statusMsg},
		{"status 600", "e1", 600, apperr.InvalidInput, statusMsg},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			req := savedReq(2)
			saved, warnings, err := newService(repo).Update(t.Context(), req, c.exampleID, collection.Example{Name: "novo", Status: c.status, Body: largeBody})
			assertFailure(t, err, c.kind, c.msg)
			if saved != nil || warnings != nil {
				t.Errorf("a recusa devolveu a requisição (%v) ou avisos (%+v)", saved != nil, warnings)
			}
			if len(repo.calls) != 0 {
				t.Errorf("recusado, e o repositório foi chamado: %q", repo.calls)
			}
			if !reflect.DeepEqual(req, savedReq(2)) {
				t.Errorf("a requisição recusada foi mexida: %+v", req.Examples)
			}
		})
	}
}

func TestDelete(t *testing.T) {
	for i, id := range []string{"e1", "e2", "e3"} {
		t.Run(id, func(t *testing.T) {
			read := savedReq(3)
			before := read.Examples
			repo := &fakeRepo{stored: read}
			saved, err := newService(repo).Delete(t.Context(), "r1", id)
			if err != nil {
				t.Fatal(err)
			}
			if saved != read || saved != repo.writtenPtr {
				t.Errorf("a requisição devolvida não é a lida, ou não é a que foi gravada")
			}
			want := slices.Delete(savedReq(3).Examples, i, i+1)
			if !reflect.DeepEqual(repo.written.Examples, want) {
				t.Errorf("gravou  %+v\nquer    %+v", repo.written.Examples, want)
			}
			if wantCalls := []string{"GetRequest r1", "UpdateRequest r1 exemplos=2"}; !slices.Equal(repo.calls, wantCalls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, wantCalls)
			}
			if !reflect.DeepEqual(before, savedReq(3).Examples) {
				t.Errorf("a lista lida foi mexida: %+v", before)
			}
		})
	}

	repo := &fakeRepo{stored: savedReq(1)}
	saved, err := newService(repo).Delete(t.Context(), "r1", "e1")
	if err != nil || len(saved.Examples) != 0 {
		t.Errorf("apagar o único exemplo = %+v, %v", saved, err)
	}

	repo = &fakeRepo{}
	_, err = newService(repo).Delete(t.Context(), "r1", "nada")
	assertFailure(t, err, apperr.NotFound, "buscar exemplo: não encontrado")
	if want := []string{"GetRequest r1"}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
}

func TestCreateMock(t *testing.T) {
	read := savedReq(2)
	read.Examples[1] = collection.Example{
		ID: "e2", Name: "Achado", Status: 201, Body: `{"id":42}`, Language: "json",
		Headers: []shared.KeyValue{
			{Key: "Content-Type", Value: "application/json; charset=utf-8", Enabled: true},
			{Key: "Content-Length", Value: "999", Enabled: true},
			{Key: "X-Rastro", Value: "abc", Enabled: true},
		},
	}
	repo := &fakeRepo{stored: read}
	m, err := newService(repo).CreateMock(t.Context(), "r1", "e2")
	if err != nil {
		t.Fatal(err)
	}
	want := mock.Mock{
		CollectionID: "c1", Name: "buscar — Achado", Method: "GET", Path: "/users/:id", Status: 201, Body: `{"id":42}`,
		ContentType: "application/json; charset=utf-8", Enabled: true,
		Headers: []shared.KeyValue{
			{Key: "Content-Type", Value: "application/json; charset=utf-8", Enabled: true},
			{Key: "X-Rastro", Value: "abc", Enabled: true},
		},
	}
	if !reflect.DeepEqual(repo.mock, want) {
		t.Errorf("gravou  %+v\nquer    %+v", repo.mock, want)
	}
	if m != repo.mockPtr || m.ID != "novo" {
		t.Errorf("o mock devolvido não é o que o repositório gravou: %+v", m)
	}
	if wantCalls := []string{"GetRequest r1", `CreateMock c1 "buscar — Achado"`}; !slices.Equal(repo.calls, wantCalls) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, wantCalls)
	}

	repo = &fakeRepo{}
	_, err = newService(repo).CreateMock(t.Context(), "r1", "nada")
	assertFailure(t, err, apperr.NotFound, "buscar exemplo: não encontrado")
	if wantCalls := []string{"GetRequest r1"}; !slices.Equal(repo.calls, wantCalls) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, wantCalls)
	}

	// Segundo clique no mesmo exemplo deve desambiguar com sufixo livre.
	repo = &fakeRepo{
		stored:         read,
		conflictOnSave: true,
		conflictName:   "buscar — Achado",
		existingMocks:  []*mock.Mock{{Name: "buscar — Achado"}},
	}
	m, err = newService(repo).CreateMock(t.Context(), "r1", "e2")
	if err != nil {
		t.Fatalf("CreateMock com conflito falhou: %v", err)
	}
	if m.Name != "buscar — Achado 2" {
		t.Errorf("nome desambiguado = %q, quer %q", m.Name, "buscar — Achado 2")
	}
}

func TestMockFromExample(t *testing.T) {
	req := &collection.Request{CollectionID: "c9", Name: "R", Method: "POST", URL: "https://usuario:senha@api.exemplo.com/pedidos/{{id}}?x=1#frag"}
	kv := func(key, value string, enabled bool) shared.KeyValue {
		return shared.KeyValue{Key: key, Value: value, Enabled: enabled}
	}
	cases := []struct {
		name        string
		ex          collection.Example
		contentType string
		headers     []shared.KeyValue
	}{
		{"sem header e sem linguagem", collection.Example{Name: "E", Status: 200}, "", []shared.KeyValue{}},
		{"a linguagem json", collection.Example{Language: "json"}, "application/json", []shared.KeyValue{}},
		{"a linguagem xml", collection.Example{Language: "xml"}, "application/xml", []shared.KeyValue{}},
		{"a linguagem html", collection.Example{Language: "html"}, "text/html; charset=utf-8", []shared.KeyValue{}},
		{"a linguagem text", collection.Example{Language: "text"}, "text/plain; charset=utf-8", []shared.KeyValue{}},
		{"a linguagem em outra caixa", collection.Example{Language: "JSON"}, "application/json", []shared.KeyValue{}},
		{"a linguagem que o mock não conhece", collection.Example{Language: "yaml"}, "", []shared.KeyValue{}},
		{
			"o header ligado vale mais que a linguagem",
			collection.Example{Language: "json", Headers: []shared.KeyValue{kv("content-type", "text/csv", true)}},
			"text/csv", []shared.KeyValue{kv("content-type", "text/csv", true)},
		},
		{
			// O header desligado continua na lista do mock, mas não diz o tipo.
			"o Content-Type desligado não vale: fica a linguagem",
			collection.Example{Language: "xml", Headers: []shared.KeyValue{kv("Content-Type", "text/csv", false)}},
			"application/xml", []shared.KeyValue{kv("Content-Type", "text/csv", false)},
		},
		{
			"de dois Content-Type, o primeiro ligado",
			collection.Example{Headers: []shared.KeyValue{kv("Content-Type", "a/desligado", false), kv("Content-Type", "b/primeiro", true), kv("CONTENT-TYPE", "c/segundo", true)}},
			"b/primeiro", []shared.KeyValue{kv("Content-Type", "a/desligado", false), kv("Content-Type", "b/primeiro", true), kv("CONTENT-TYPE", "c/segundo", true)},
		},
		{
			"os headers de enquadramento ficam de fora, em qualquer caixa",
			collection.Example{Headers: []shared.KeyValue{
				kv("Content-Length", "9", true), kv("X-A", "1", true), kv("transfer-encoding", "chunked", true),
				kv("CONTENT-ENCODING", "gzip", true), kv("Connection", "close", false), kv("Keep-Alive", "timeout=5", true),
				kv("X-B", "2", false),
			}},
			"", []shared.KeyValue{kv("X-A", "1", true), kv("X-B", "2", false)},
		},
		{
			// Só o nome exato sai: o que só começa igual fica.
			"o header de nome parecido fica",
			collection.Example{Headers: []shared.KeyValue{kv("Content-Length-Original", "9", true), kv("X-Connection", "x", true)}},
			"", []shared.KeyValue{kv("Content-Length-Original", "9", true), kv("X-Connection", "x", true)},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.ex.Name, c.ex.Status, c.ex.Body = "E", 418, "corpo"
			m := mockFromExample(req, c.ex)
			want := mock.Mock{
				CollectionID: "c9", Name: "R — E", Method: "POST", Path: "/pedidos/{{id}}", Status: 418, Body: "corpo",
				ContentType: c.contentType, Headers: c.headers, Enabled: true,
			}
			if !reflect.DeepEqual(m, want) {
				t.Errorf("mock = %+v\nquer   %+v", m, want)
			}
			if m.Headers == nil {
				t.Error("a lista de headers do mock saiu nula")
			}
		})
	}
}

func TestFramingHeaders(t *testing.T) {
	want := []string{"Content-Length", "Transfer-Encoding", "Content-Encoding", "Connection", "Keep-Alive"}
	if !slices.Equal(framingHeaders, want) {
		t.Errorf("framingHeaders = %q, quer %q", framingHeaders, want)
	}
}

func TestRepositoryErrors(t *testing.T) {
	ctx := t.Context()
	disk := errors.New("disco cheio")
	cases := []struct {
		name   string
		method string
		ctxMsg string
		call   func(*Service) error
		calls  []string
	}{
		{
			"GetRequest", "GetRequest", "buscar requisição",
			func(s *Service) error { _, err := s.GetRequest(ctx, "r1"); return err },
			[]string{"GetRequest r1"},
		},
		{
			// A requisição apagada entre a busca do handler e a gravação é o
			// não encontrado da gravação, com o contexto dela.
			"Create", "UpdateRequest", "guardar exemplo",
			func(s *Service) error {
				_, _, err := s.Create(ctx, savedReq(1), collection.Example{Name: "novo", Status: 200, Body: largeBody})
				return err
			},
			[]string{"UpdateRequest r1 exemplos=2"},
		},
		{
			"Update", "UpdateRequest", "atualizar exemplo",
			func(s *Service) error {
				_, _, err := s.Update(ctx, savedReq(2), "e1", collection.Example{Name: "novo", Status: 200, Body: largeBody})
				return err
			},
			[]string{"UpdateRequest r1 exemplos=2"},
		},
		{
			"Delete, ao buscar", "GetRequest", "buscar requisição",
			func(s *Service) error { _, err := s.Delete(ctx, "r1", "e1"); return err },
			[]string{"GetRequest r1"},
		},
		{
			"Delete, ao gravar", "UpdateRequest", "apagar exemplo",
			func(s *Service) error { _, err := s.Delete(ctx, "r1", "e1"); return err },
			[]string{"GetRequest r1", "UpdateRequest r1 exemplos=1"},
		},
		{
			"CreateMock, ao buscar", "GetRequest", "buscar requisição",
			func(s *Service) error { _, err := s.CreateMock(ctx, "r1", "e1"); return err },
			[]string{"GetRequest r1"},
		},
		{
			// A coleção que sumiu entre a busca e a gravação do mock.
			"CreateMock, ao gravar", "CreateMock", "criar mock",
			func(s *Service) error { _, err := s.CreateMock(ctx, "r1", "e1"); return err },
			[]string{"GetRequest r1", `CreateMock c1 "buscar — exemplo 1"`},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{failures: map[string]error{c.method: shared.ErrNotFound}}
			assertFailure(t, c.call(newService(repo)), apperr.NotFound, c.ctxMsg+": não encontrado")
			if !slices.Equal(repo.calls, c.calls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, c.calls)
			}

			repo = &fakeRepo{failures: map[string]error{c.method: disk}}
			err := c.call(newService(repo))
			assertFailure(t, err, apperr.Internal, c.ctxMsg+": disco cheio")
			if !errors.Is(err, disk) {
				t.Errorf("a causa se perdeu: %v", err)
			}
		})
	}
}

func TestFailureReturnsNoWarnings(t *testing.T) {
	disk := errors.New("disco cheio")
	big := collection.Example{Name: "novo", Status: 200, Body: largeBody}

	req, warnings, err := newService(&fakeRepo{failures: map[string]error{"UpdateRequest": disk}}).Create(t.Context(), savedReq(1), big)
	if err == nil || req != nil || warnings != nil {
		t.Errorf("guardar que falhou = %v, %+v, %v; quer só o erro", req != nil, warnings, err)
	}
	req, warnings, err = newService(&fakeRepo{failures: map[string]error{"UpdateRequest": disk}}).Update(t.Context(), savedReq(1), "e1", big)
	if err == nil || req != nil || warnings != nil {
		t.Errorf("trocar que falhou = %v, %+v, %v; quer só o erro", req != nil, warnings, err)
	}
	req, err = newService(&fakeRepo{failures: map[string]error{"UpdateRequest": disk}}).Delete(t.Context(), "r1", "e1")
	if err == nil || req != nil {
		t.Errorf("apagar que falhou = %v, %v; quer só o erro", req != nil, err)
	}
	m, err := newService(&fakeRepo{failures: map[string]error{"CreateMock": disk}}).CreateMock(t.Context(), "r1", "e1")
	if err == nil || m != nil {
		t.Errorf("criar o mock que falhou = %+v, %v; quer só o erro", m, err)
	}
}
