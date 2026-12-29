package collection

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	domcol "github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

const (
	errMissingName   = "o nome da coleção é obrigatório"
	errInvalidOrigin = `origin aceita só "" (confiável) ou "mcp"`
	errReadOnly      = `a coleção "Loja" é sincronizada com api/loja.json e é somente leitura: altere o arquivo de origem ou desvincule a coleção`
	errOnlyHuman     = "só a pessoa, pela interface, pode confiar numa coleção criada por um agente"
)

func TestNewServiceHasNoSideEffects(t *testing.T) {
	f := newFixture(nil)
	if f.svc == nil {
		t.Fatal("NewService devolveu nil")
	}
	if len(f.calls) != 0 || len(f.contexts) != 0 || len(f.log) != 0 {
		t.Errorf("construir o serviço chamou %q, com os contextos %q, e escreveu no log %q", f.calls, f.contexts, f.log)
	}
}

func TestListAndGet(t *testing.T) {
	f := newFixture(nil)

	list, err := f.svc.List(callerCtx(t))
	if err != nil || !reflect.DeepEqual(list, []*domcol.Collection{savedCollection()}) {
		t.Errorf("List = %+v, %v", list, err)
	}
	col, err := f.svc.Get(callerCtx(t), "c1")
	if err != nil || !reflect.DeepEqual(col, savedCollection()) {
		t.Errorf("Get = %+v, %v", col, err)
	}
	if want := []string{"repo.ListCollections", "repo.GetCollection c1"}; !slices.Equal(f.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", f.calls, want)
	}
}

func TestNew(t *testing.T) {
	f := newFixture(nil)
	want := domcol.Collection{Options: domcol.RunOptions{TimeoutSeconds: 30, FollowRedirects: true, HTTPVersion: "auto"}}
	if got := f.svc.New(); !reflect.DeepEqual(got, want) {
		t.Errorf("New = %+v, quer %+v", got, want)
	}
	if got := f.svc.New().Options; got != domcol.DefaultRunOptions() {
		t.Errorf("as opções de uma coleção nova = %+v, quer as de domcol.DefaultRunOptions", got)
	}
	if len(f.calls) != 0 {
		t.Errorf("os padrões foram ao repositório: %q", f.calls)
	}
}

func TestCreate(t *testing.T) {
	cases := []struct {
		name       string
		input      domcol.Collection
		fromMCP    bool
		wantOrigin string
	}{
		{"pela interface, sem origem: confiável", domcol.Collection{Name: "Loja"}, false, ""},
		{"pela interface, já marcada: a marca fica", domcol.Collection{Name: "Loja", Origin: domcol.OriginMCP}, false, domcol.OriginMCP},
		{"pelo MCP, sem origem: nasce marcada", domcol.Collection{Name: "Loja"}, true, domcol.OriginMCP},
		{"pelo MCP, dizendo-se marcada", domcol.Collection{Name: "Loja", Origin: domcol.OriginMCP}, true, domcol.OriginMCP},
		{"o vínculo do corpo não entra", domcol.Collection{Name: "Loja", Source: sourceLink()}, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(nil)
			tc.input.Options = storedOptions
			created, err := f.svc.Create(callerCtx(t), tc.input, tc.fromMCP)
			if err != nil {
				t.Fatal(err)
			}
			want := &domcol.Collection{ID: "nova", Name: "Loja", Options: storedOptions, Origin: tc.wantOrigin}
			if !reflect.DeepEqual(created, want) {
				t.Errorf("criada = %+v\nquer     %+v", created, want)
			}
			if created != f.repo.written {
				t.Errorf("o que foi devolvido não é o que foi gravado: %+v", f.repo.written)
			}
			if wantCalls := []string{`repo.CreateCollection "Loja" origin="` + tc.wantOrigin + `"`}; !slices.Equal(f.calls, wantCalls) {
				t.Errorf("o repositório recebeu %q, quer %q", f.calls, wantCalls)
			}
		})
	}

	rejections := []struct {
		name    string
		input   domcol.Collection
		fromMCP bool
		msg     string
	}{
		{"sem nome", domcol.Collection{}, false, errMissingName},
		{"sem nome, pelo MCP", domcol.Collection{}, true, errMissingName},
		{"origem que não existe", domcol.Collection{Name: "Loja", Origin: "outra"}, false, errInvalidOrigin},
		{"origem que não existe, pelo MCP: a conferência vem antes da marca", domcol.Collection{Name: "Loja", Origin: "outra"}, true, errInvalidOrigin},
		{"origem em outra caixa", domcol.Collection{Name: "Loja", Origin: "MCP"}, false, errInvalidOrigin},
		{"sem nome e com origem que não existe: o nome vem antes", domcol.Collection{Origin: "outra"}, false, errMissingName},
	}
	for _, tc := range rejections {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(nil)
			created, err := f.svc.Create(callerCtx(t), tc.input, tc.fromMCP)
			assertFailure(t, err, apperr.InvalidInput, tc.msg)
			if created != nil || len(f.calls) != 0 {
				t.Errorf("recusada, e devolveu %+v ou foi ao repositório: %q", created, f.calls)
			}
		})
	}
}

func TestUpdate(t *testing.T) {
	otherDate := shared.NewTimestamp(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	otherVars := []shared.KeyValue{{Key: "b", Value: "2", Enabled: true}}
	otherOpts := domcol.RunOptions{TimeoutSeconds: 7, FollowRedirects: true, HTTPVersion: domcol.HTTPVersion11}
	otherScripts := script.Scripts{Test: "c()"}
	cases := []struct {
		name     string
		setup    func(*domcol.Collection)
		incoming domcol.Collection
		present  dto.PresentFields
		fromMCP  bool
		want     func(*domcol.Collection)
	}{
		{
			name:     "só o nome: o resto fica",
			incoming: domcol.Collection{Name: "Outra"}, present: dto.PresentFields{"name": true},
			want: func(c *domcol.Collection) { c.Name = "Outra" },
		},
		{
			name:     "a lista que vem substitui a gravada por inteiro, e a vazia é vazia",
			incoming: domcol.Collection{Headers: []shared.KeyValue{}, Variables: otherVars},
			present:  dto.PresentFields{"headers": true, "variables": true},
			want:     func(c *domcol.Collection) { c.Headers, c.Variables = []shared.KeyValue{}, otherVars },
		},
		{
			name:     "descrição, autenticação, opções e scripts vêm do corpo por inteiro",
			incoming: domcol.Collection{Description: "", Auth: domcol.Auth{Type: domcol.AuthNone}, Options: otherOpts, Scripts: otherScripts},
			present:  dto.PresentFields{"description": true, "auth": true, "options": true, "scripts": true},
			want: func(c *domcol.Collection) {
				c.Description, c.Auth, c.Options, c.Scripts = "", domcol.Auth{Type: domcol.AuthNone}, otherOpts, otherScripts
			},
		},
		{
			name:     "identidade, vínculo e datas são aceitos no corpo e ignorados",
			incoming: domcol.Collection{ID: "outro", Name: "Outra", Source: sourceLink(), CreatedAt: otherDate, UpdatedAt: otherDate},
			present:  dto.PresentFields{"id": true, "name": true, "source": true, "createdAt": true, "updatedAt": true},
			want:     func(c *domcol.Collection) { c.Name = "Outra" },
		},
		{
			name:     "o que não veio não muda, tenha o valor que tiver",
			incoming: domcol.Collection{Name: "ignorado", Origin: domcol.OriginMCP, Options: otherOpts}, present: dto.PresentFields{},
			want: func(*domcol.Collection) {},
		},
		{
			name:     "a presença casa sem distinguir a caixa, como o decodificador",
			incoming: domcol.Collection{Name: "Outra"}, present: dto.PresentFields{"NAME": true},
			want: func(c *domcol.Collection) { c.Name = "Outra" },
		},
		{
			name:     "sem origin no corpo, a marcada continua marcada",
			setup:    func(c *domcol.Collection) { c.Origin = domcol.OriginMCP },
			incoming: domcol.Collection{Name: "Outra"}, present: dto.PresentFields{"name": true},
			want: func(c *domcol.Collection) { c.Name, c.Origin = "Outra", domcol.OriginMCP },
		},
		{
			name:     "origin vazia no corpo, pela interface: passa a ser confiável",
			setup:    func(c *domcol.Collection) { c.Origin = domcol.OriginMCP },
			incoming: domcol.Collection{}, present: dto.PresentFields{"origin": true},
			want: func(*domcol.Collection) {},
		},
		{
			name:     "origin mcp no corpo, pela interface: passa a ser marcada",
			incoming: domcol.Collection{Origin: domcol.OriginMCP}, present: dto.PresentFields{"origin": true},
			want: func(c *domcol.Collection) { c.Origin = domcol.OriginMCP },
		},
		{
			name:     "a presença da origem também casa sem distinguir a caixa",
			incoming: domcol.Collection{Origin: domcol.OriginMCP}, present: dto.PresentFields{"ORIGIN": true},
			want: func(c *domcol.Collection) { c.Origin = domcol.OriginMCP },
		},
		{
			name:     "origin vazia no corpo, pelo MCP: a marca fica",
			setup:    func(c *domcol.Collection) { c.Origin = domcol.OriginMCP },
			incoming: domcol.Collection{}, present: dto.PresentFields{"origin": true}, fromMCP: true,
			want: func(c *domcol.Collection) { c.Origin = domcol.OriginMCP },
		},
		{
			name:     "origin que não existe, pelo MCP: ignorada sem recusa",
			incoming: domcol.Collection{Name: "Outra", Origin: "outra"}, present: dto.PresentFields{"name": true, "origin": true}, fromMCP: true,
			want: func(c *domcol.Collection) { c.Name = "Outra" },
		},
		{
			name:     "na sincronizada, o que é da pessoa muda",
			setup:    func(c *domcol.Collection) { c.Source = sourceLink() },
			incoming: domcol.Collection{Headers: []shared.KeyValue{}, Variables: otherVars, Options: otherOpts, Scripts: otherScripts},
			present:  dto.PresentFields{"headers": true, "variables": true, "options": true, "scripts": true},
			want: func(c *domcol.Collection) {
				c.Source = sourceLink()
				c.Headers, c.Variables, c.Options, c.Scripts = []shared.KeyValue{}, otherVars, otherOpts, otherScripts
			},
		},
		{
			name:     "na sincronizada, repetir o que é do arquivo passa",
			setup:    func(c *domcol.Collection) { c.Source = sourceLink() },
			incoming: domcol.Collection{Name: "Loja", Description: "A API da loja", Auth: domcol.Auth{Type: "bearer", Token: "t"}},
			present:  dto.PresentFields{"name": true, "description": true, "auth": true},
			want:     func(c *domcol.Collection) { c.Source = sourceLink() },
		},
		{
			name:     "na sincronizada, a origem ainda muda pela interface",
			setup:    func(c *domcol.Collection) { c.Source, c.Origin = sourceLink(), domcol.OriginMCP },
			incoming: domcol.Collection{}, present: dto.PresentFields{"origin": true},
			want: func(c *domcol.Collection) { c.Source = sourceLink() },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(nil)
			current, want := savedCollection(), savedCollection()
			if tc.setup != nil {
				tc.setup(current)
			}
			tc.want(want)
			col, err := f.svc.Update(callerCtx(t), current, tc.incoming, tc.present, tc.fromMCP)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(col, want) {
				t.Errorf("devolveu %+v\nquer     %+v", col, want)
			}
			if col != current || col != f.repo.written {
				t.Errorf("o que foi devolvido não é o registro recebido, ou não é o que foi gravado: %+v", f.repo.written)
			}
			// Garante uma gravação sem reler o registro antes.
			if wantCalls := []string{`repo.UpdateCollection c1 origin="` + want.Origin + `"`}; !slices.Equal(f.calls, wantCalls) {
				t.Errorf("o repositório recebeu %q, quer %q", f.calls, wantCalls)
			}
		})
	}
}

func TestUpdateRejects(t *testing.T) {
	synced := func(c *domcol.Collection) { c.Source = sourceLink() }
	cases := []struct {
		name     string
		setup    func(*domcol.Collection)
		incoming domcol.Collection
		present  dto.PresentFields
		fromMCP  bool
		kind     apperr.Kind
		msg      string
	}{
		{
			name:     "origem que não existe, pela interface",
			incoming: domcol.Collection{Origin: "outra"}, present: dto.PresentFields{"origin": true},
			kind: apperr.InvalidInput, msg: errInvalidOrigin,
		},
		{
			name:     "origem que não existe, com o resto do corpo valendo",
			incoming: domcol.Collection{Name: "Outra", Origin: "MCP"}, present: dto.PresentFields{"name": true, "origin": true},
			kind: apperr.InvalidInput, msg: errInvalidOrigin,
		},
		{
			name: "na sincronizada, mudar o nome", setup: synced,
			incoming: domcol.Collection{Name: "Outra"}, present: dto.PresentFields{"name": true},
			kind: apperr.Forbidden, msg: errReadOnly,
		},
		{
			name: "na sincronizada, mudar a descrição", setup: synced,
			incoming: domcol.Collection{Description: "outra"}, present: dto.PresentFields{"description": true},
			kind: apperr.Forbidden, msg: errReadOnly,
		},
		{
			name: "na sincronizada, apagar a descrição", setup: synced,
			incoming: domcol.Collection{}, present: dto.PresentFields{"description": true},
			kind: apperr.Forbidden, msg: errReadOnly,
		},
		{
			name: "na sincronizada, mudar a autenticação", setup: synced,
			incoming: domcol.Collection{Auth: domcol.Auth{Type: "bearer", Token: "outro"}}, present: dto.PresentFields{"auth": true},
			kind: apperr.Forbidden, msg: errReadOnly,
		},
		{
			name: "na sincronizada, mudar o nome pelo MCP", setup: synced,
			incoming: domcol.Collection{Name: "Outra"}, present: dto.PresentFields{"name": true}, fromMCP: true,
			kind: apperr.Forbidden, msg: errReadOnly,
		},
		{
			name: "na sincronizada, mudar o nome com origem que não existe", setup: synced,
			incoming: domcol.Collection{Name: "Outra", Origin: "outra"}, present: dto.PresentFields{"name": true, "origin": true},
			kind: apperr.Forbidden, msg: errReadOnly,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(nil)
			current := savedCollection()
			if tc.setup != nil {
				tc.setup(current)
			}
			col, err := f.svc.Update(callerCtx(t), current, tc.incoming, tc.present, tc.fromMCP)
			assertFailure(t, err, tc.kind, tc.msg)
			if col != nil || len(f.calls) != 0 {
				t.Errorf("recusado, e devolveu %+v ou foi ao repositório: %q", col, f.calls)
			}
		})
	}
}

func TestUpdateChecksLockOnPreviouslyReadState(t *testing.T) {
	f := newFixture(nil)
	current := savedCollection()
	current.Source = sourceLink()
	_, err := f.svc.Update(callerCtx(t), current, domcol.Collection{Name: "Nome que o PUT queria"}, dto.PresentFields{"name": true}, false)
	assertFailure(t, err, apperr.Forbidden, errReadOnly)
	for locale, want := range map[i18n.Locale]string{
		i18n.En: `the collection "Loja" is synced with api/loja.json and is read-only: edit the source file or unlink the collection`,
		i18n.Es: `la colección "Loja" está sincronizada con api/loja.json y es de solo lectura: modifica el archivo de origen o desvincula la colección`,
	} {
		if got := i18n.Localize(err, locale); got != want {
			t.Errorf("em %s = %q\nquer    %q", locale, got, want)
		}
	}
}

func TestDelete(t *testing.T) {
	f := newFixture(nil)
	if err := f.svc.Delete(callerCtx(t), "c1"); err != nil {
		t.Fatal(err)
	}
	want := []string{"repo.DeleteCollection c1", "mocks.EncerrarDaColecao c1", "repo.DeleteOAuthTokensByPrefix c1:"}
	if !slices.Equal(f.calls, want) {
		t.Errorf("as chamadas foram %q, quer %q", f.calls, want)
	}
	if len(f.log) != 0 {
		t.Errorf("o que deu certo foi para o log: %q", f.log)
	}

	for name, failure := range map[string]error{"não existe": shared.ErrNotFound, "o banco falhou": errors.New("disco cheio")} {
		t.Run("a que não foi apagada: "+name, func(t *testing.T) {
			f := newFixture(map[string]error{"repo.DeleteCollection": failure})
			if err := f.svc.Delete(callerCtx(t), "c1"); err == nil {
				t.Fatal("sem erro")
			}
			if want := []string{"repo.DeleteCollection c1"}; !slices.Equal(f.calls, want) {
				t.Errorf("as chamadas foram %q, quer %q: o mock e os tokens ficam", f.calls, want)
			}
		})
	}
}

func TestDeleteOnlyWarnsWhenTokensRemain(t *testing.T) {
	f := newFixture(map[string]error{"repo.DeleteOAuthTokensByPrefix": errors.New("disco cheio")})
	if err := f.svc.Delete(callerCtx(t), "c1"); err != nil {
		t.Fatalf("a remoção falhou por causa dos tokens: %v", err)
	}
	wantLog := []string{"WARN não foi possível apagar os tokens da coleção removida collection=c1 error=disco cheio"}
	if !slices.Equal(f.log, wantLog) {
		t.Errorf("o log ficou com %q, quer %q", f.log, wantLog)
	}
	if want := []string{"repo.DeleteCollection c1", "mocks.EncerrarDaColecao c1", "repo.DeleteOAuthTokensByPrefix c1:"}; !slices.Equal(f.calls, want) {
		t.Errorf("as chamadas foram %q, quer %q", f.calls, want)
	}
}

func TestTree(t *testing.T) {
	f := newFixture(nil)
	tree, err := f.svc.Tree(callerCtx(t), "c1")
	if err != nil {
		t.Fatal(err)
	}
	if want := domcol.BuildTree(sampleFolders(), sampleRequests()); !reflect.DeepEqual(tree, want) {
		t.Errorf("árvore = %+v, quer %+v", tree, want)
	}
	if len(tree) != 2 || tree[0].ID != "p1" || len(tree[0].Children) != 1 || tree[0].Children[0].ID != "r1" || tree[1].ID != "r2" {
		t.Errorf("a árvore não é a pasta com uma requisição e outra na raiz: %+v", tree)
	}
	if want := []string{"repo.GetCollection c1", "repo.ListFolders c1", "repo.ListRequests c1"}; !slices.Equal(f.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", f.calls, want)
	}

	f = newFixture(nil)
	_, err = f.svc.Tree(callerCtx(t), "nada")
	assertFailure(t, err, apperr.NotFound, "buscar coleção: não encontrado")
	if want := []string{"repo.GetCollection nada"}; !slices.Equal(f.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", f.calls, want)
	}
}

func TestPatchVariables(t *testing.T) {
	unmarkSecret := []shared.VariablePatch{{Key: "token", Value: "abc", Secret: new(false)}}

	f := newFixture(nil)
	resp, err := f.svc.PatchVariables(callerCtx(t), "c1", unmarkSecret, false)
	if err != nil {
		t.Fatal(err)
	}
	want := dto.VariablesMergeResponse{
		Name:      "Loja",
		Variables: []shared.KeyValue{{Key: "token", Value: "abc", Enabled: true}},
		Created:   []string{"token"},
	}
	if !reflect.DeepEqual(resp, want) {
		t.Errorf("resposta = %+v\nquer       %+v", resp, want)
	}
	if wantCalls := []string{`repo.MesclarVariaveisColecao c1 ["token"]`}; !slices.Equal(f.calls, wantCalls) {
		t.Errorf("o repositório recebeu %q, quer %q", f.calls, wantCalls)
	}

	rejections := []struct {
		name    string
		patches []shared.VariablePatch
		fromMCP bool
		kind    apperr.Kind
		msg     string
	}{
		{"nenhuma variável", nil, false, apperr.InvalidInput, "informe ao menos uma variável"},
		{"variável sem nome", []shared.VariablePatch{{Value: "x"}}, false, apperr.InvalidInput, "toda variável precisa de um nome"},
		{"tirar a marca de segredo pelo MCP", unmarkSecret, true, apperr.Forbidden, "a marca de segredo só pode ser retirada pela interface"},
	}
	for _, tc := range rejections {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(nil)
			resp, err := f.svc.PatchVariables(callerCtx(t), "c1", tc.patches, tc.fromMCP)
			assertFailure(t, err, tc.kind, tc.msg)
			if !reflect.DeepEqual(resp, dto.VariablesMergeResponse{}) || len(f.calls) != 0 {
				t.Errorf("recusado, e devolveu %+v ou foi ao repositório: %q", resp, f.calls)
			}
		})
	}
}

func TestTrust(t *testing.T) {
	t.Run("a marcada passa a ser confiável", func(t *testing.T) {
		f := newFixture(nil)
		f.repo.existing = savedCollection()
		f.repo.existing.Origin = domcol.OriginMCP
		col, err := f.svc.Trust(callerCtx(t), "c1", false)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(col, savedCollection()) || col != f.repo.written {
			t.Errorf("devolveu %+v, gravou %+v; quer a coleção salva, sem a marca, e a mesma nos dois", col, f.repo.written)
		}
		if want := []string{"repo.GetCollection c1", `repo.UpdateCollection c1 origin=""`}; !slices.Equal(f.calls, want) {
			t.Errorf("o repositório recebeu %q, quer %q", f.calls, want)
		}
	})

	t.Run("a que já é confiável não é gravada", func(t *testing.T) {
		f := newFixture(nil)
		col, err := f.svc.Trust(callerCtx(t), "c1", false)
		if err != nil || !reflect.DeepEqual(col, savedCollection()) {
			t.Errorf("Trust = %+v, %v", col, err)
		}
		if want := []string{"repo.GetCollection c1"}; !slices.Equal(f.calls, want) {
			t.Errorf("o repositório recebeu %q, quer %q", f.calls, want)
		}
	})

	t.Run("a que não existe", func(t *testing.T) {
		f := newFixture(nil)
		col, err := f.svc.Trust(callerCtx(t), "nada", false)
		assertFailure(t, err, apperr.NotFound, "buscar coleção: não encontrado")
		if col != nil {
			t.Errorf("não encontrada, e devolveu %+v", col)
		}
	})

	for _, id := range []string{"c1", "nada"} {
		t.Run("pelo MCP, a coleção "+id, func(t *testing.T) {
			f := newFixture(nil)
			f.repo.existing = savedCollection()
			f.repo.existing.Origin = domcol.OriginMCP
			col, err := f.svc.Trust(callerCtx(t), id, true)
			assertFailure(t, err, apperr.Forbidden, errOnlyHuman)
			if col != nil || len(f.calls) != 0 {
				t.Errorf("recusado, e devolveu %+v ou foi ao repositório: %q", col, f.calls)
			}
		})
	}
}

func TestRejectionsAllLocales(t *testing.T) {
	f := newFixture(nil)
	_, noName := f.svc.Create(callerCtx(t), domcol.Collection{}, false)
	_, badOrigin := f.svc.Create(callerCtx(t), domcol.Collection{Name: "Loja", Origin: "outra"}, false)
	_, byAgent := f.svc.Trust(callerCtx(t), "c1", true)
	cases := []struct {
		err        error
		pt, en, es string
	}{
		{noName, errMissingName, "the collection name is required", "el nombre de la colección es obligatorio"},
		{badOrigin, errInvalidOrigin, `origin only accepts "" (trusted) or "mcp"`, `origin solo acepta "" (de confianza) o "mcp"`},
		{byAgent, errOnlyHuman, "only a person, through the interface, can trust a collection created by an agent",
			"solo una persona, desde la interfaz, puede confiar en una colección creada por un agente"},
	}
	for _, tc := range cases {
		for locale, want := range map[i18n.Locale]string{i18n.PtBR: tc.pt, i18n.En: tc.en, i18n.Es: tc.es} {
			if got := i18n.Localize(tc.err, locale); got != want {
				t.Errorf("em %s = %q, quer %q", locale, got, want)
			}
		}
	}
}

func TestRepositoryErrors(t *testing.T) {
	disk := errors.New("disco cheio")
	marked := func(f *fixture) {
		f.repo.existing = savedCollection()
		f.repo.existing.Origin = domcol.OriginMCP
	}
	cases := []struct {
		name   string
		method string
		ctxMsg string
		setup  func(*fixture)
		call   func(context.Context, *Service) error
		calls  []string
	}{
		{
			name: "List", method: "repo.ListCollections", ctxMsg: "listar coleções",
			call:  func(ctx context.Context, s *Service) error { _, err := s.List(ctx); return err },
			calls: []string{"repo.ListCollections"},
		},
		{
			name: "Create", method: "repo.CreateCollection", ctxMsg: "criar coleção",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Create(ctx, domcol.Collection{Name: "Loja"}, false)
				return err
			},
			calls: []string{`repo.CreateCollection "Loja" origin=""`},
		},
		{
			name: "Get", method: "repo.GetCollection", ctxMsg: "buscar coleção",
			call:  func(ctx context.Context, s *Service) error { _, err := s.Get(ctx, "c1"); return err },
			calls: []string{"repo.GetCollection c1"},
		},
		{
			name: "Update", method: "repo.UpdateCollection", ctxMsg: "atualizar coleção",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Update(ctx, savedCollection(), domcol.Collection{}, nil, false)
				return err
			},
			calls: []string{`repo.UpdateCollection c1 origin=""`},
		},
		{
			name: "Delete", method: "repo.DeleteCollection", ctxMsg: "remover coleção",
			call:  func(ctx context.Context, s *Service) error { return s.Delete(ctx, "c1") },
			calls: []string{"repo.DeleteCollection c1"},
		},
		{
			name: "Tree, na busca", method: "repo.GetCollection", ctxMsg: "buscar coleção",
			call:  func(ctx context.Context, s *Service) error { _, err := s.Tree(ctx, "c1"); return err },
			calls: []string{"repo.GetCollection c1"},
		},
		{
			name: "Tree, nas pastas", method: "repo.ListFolders", ctxMsg: "listar pastas",
			call:  func(ctx context.Context, s *Service) error { _, err := s.Tree(ctx, "c1"); return err },
			calls: []string{"repo.GetCollection c1", "repo.ListFolders c1"},
		},
		{
			name: "Tree, nas requisições", method: "repo.ListRequests", ctxMsg: "listar requisições",
			call:  func(ctx context.Context, s *Service) error { _, err := s.Tree(ctx, "c1"); return err },
			calls: []string{"repo.GetCollection c1", "repo.ListFolders c1", "repo.ListRequests c1"},
		},
		{
			name: "PatchVariables", method: "repo.MesclarVariaveisColecao", ctxMsg: "definir variáveis",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.PatchVariables(ctx, "c1", []shared.VariablePatch{{Key: "a"}}, false)
				return err
			},
			calls: []string{`repo.MesclarVariaveisColecao c1 ["a"]`},
		},
		{
			name: "Trust, na busca", method: "repo.GetCollection", ctxMsg: "buscar coleção",
			call:  func(ctx context.Context, s *Service) error { _, err := s.Trust(ctx, "c1", false); return err },
			calls: []string{"repo.GetCollection c1"},
		},
		{
			name: "Trust, na gravação", method: "repo.UpdateCollection", ctxMsg: "confiar na coleção", setup: marked,
			call:  func(ctx context.Context, s *Service) error { _, err := s.Trust(ctx, "c1", false); return err },
			calls: []string{"repo.GetCollection c1", `repo.UpdateCollection c1 origin=""`},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(map[string]error{tc.method: shared.ErrNotFound})
			if tc.setup != nil {
				tc.setup(f)
			}
			assertFailure(t, tc.call(callerCtx(t), f.svc), apperr.NotFound, tc.ctxMsg+": não encontrado")
			if !slices.Equal(f.calls, tc.calls) {
				t.Errorf("os dublês receberam %q, quer %q", f.calls, tc.calls)
			}

			f = newFixture(map[string]error{tc.method: disk})
			if tc.setup != nil {
				tc.setup(f)
			}
			err := tc.call(callerCtx(t), f.svc)
			assertFailure(t, err, apperr.Internal, tc.ctxMsg+": disco cheio")
			if !errors.Is(err, disk) {
				t.Errorf("a causa se perdeu: %v", err)
			}
			if len(f.log) != 0 {
				t.Errorf("o serviço escreveu no log o erro que devolveu: %s", strings.Join(f.log, "\n"))
			}
		})
	}
}
