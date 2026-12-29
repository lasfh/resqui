package codegen

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/codegen"
	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestTargets(t *testing.T) {
	c := newScenario(nil)
	targets, err := c.svc.Targets(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	fromGen := codegen.Targets()
	if len(targets) != len(fromGen) || len(targets) == 0 {
		t.Fatalf("%d alvos, quer os %d do gerador", len(targets), len(fromGen))
	}
	for i, tgt := range fromGen {
		if targets[i] != (dto.CodegenTarget{ID: tgt.ID, Label: tgt.Label, Language: tgt.Language}) {
			t.Errorf("alvo %d = %+v, quer %+v", i, targets[i], tgt)
		}
	}
	if targets[0] != (dto.CodegenTarget{ID: "curl", Label: "cURL", Language: "shell"}) {
		t.Errorf("o primeiro alvo = %+v, quer o cURL", targets[0])
	}
	assertCalls(t, c.callLog)
}

func TestGenerateRejectsInOrder(t *testing.T) {
	const (
		fromSaved = `execucao.Preparar id="r1" coleção="c1" pasta=p1 nome="Salva" GET https://api.exemplo.com/salva | rascunho=nenhum coleção="" ambiente="" opções= histórico=ausente stream=false semScripts=false`
		noFiles   = `arquivos.Resolve modo="" ids=[]`
		resolve   = `runner.Resolve GET https://api.exemplo.com/salva arquivos=[]`
	)
	draftWithBody := &collection.Request{Name: "com corpo", Method: "GET", URL: "https://api.exemplo.com/x", Body: collection.Body{Mode: collection.BodyRaw, Raw: "x"}}
	cases := []struct {
		name     string
		payload  dto.CodegenPayload
		shell    string
		failures map[string]error
		resBody  httpclient.ResolvedBody
		kind     apperr.Kind
		msg      string
		calls    []string
	}{
		{
			name: "alvo desconhecido, com tudo o mais errado", payload: dto.CodegenPayload{Target: "cobol", RequestID: "nada", EnvironmentID: "nada"},
			kind: apperr.InvalidInput, msg: `alvo de geração de código desconhecido: "cobol"`,
		},
		{
			name: "sem alvo", payload: dto.CodegenPayload{RequestID: "r1"},
			kind: apperr.InvalidInput, msg: `alvo de geração de código desconhecido: ""`,
		},
		{
			name: "o alvo em outra caixa", payload: dto.CodegenPayload{Target: "CURL", RequestID: "r1"},
			kind: apperr.InvalidInput, msg: `alvo de geração de código desconhecido: "CURL"`,
		},
		{
			name: "alvo comprido demais para a mensagem", payload: dto.CodegenPayload{Target: strings.Repeat("á", 41)},
			kind: apperr.InvalidInput, msg: `alvo de geração de código desconhecido: "` + strings.Repeat("á", 40) + `…"`,
		},
		{
			name: "alvo de 40 caracteres cabe inteiro", payload: dto.CodegenPayload{Target: strings.Repeat("á", 40)},
			kind: apperr.InvalidInput, msg: `alvo de geração de código desconhecido: "` + strings.Repeat("á", 40) + `"`,
		},
		{
			name: "sem requisição nem rascunho", payload: dto.CodegenPayload{Target: "curl", EnvironmentID: "e1"},
			kind: apperr.InvalidInput, msg: "informe a requisição: requestId ou draft",
		},
		{
			name: "a requisição salva não existe", payload: dto.CodegenPayload{Target: "curl", RequestID: "nada"},
			failures: map[string]error{"repo.GetRequest": shared.ErrNotFound},
			kind:     apperr.NotFound, msg: "buscar requisição: não encontrado",
			calls: []string{"repo.GetRequest nada"},
		},
		{
			name: "o banco falha na busca da salva", payload: dto.CodegenPayload{Target: "curl", RequestID: "r1"},
			failures: map[string]error{"repo.GetRequest": errDB},
			kind:     apperr.Internal, msg: "buscar requisição: disco cheio",
			calls: []string{"repo.GetRequest r1"},
		},
		{
			name: "o preparo recusa", payload: dto.CodegenPayload{Target: "curl", RequestID: "r1"},
			failures: map[string]error{"execucao.Preparar": apperr.Fail(apperr.InvalidInput, errors.New("o ambiente informado é de outra coleção"))},
			kind:     apperr.InvalidInput, msg: "o ambiente informado é de outra coleção",
			calls: []string{"repo.GetRequest r1", fromSaved},
		},
		{
			name: "o preparo falha sem tipo", payload: dto.CodegenPayload{Target: "curl", RequestID: "r1"},
			failures: map[string]error{"execucao.Preparar": errors.New("o engine quebrou")},
			kind:     apperr.Internal, msg: "o engine quebrou",
			calls: []string{"repo.GetRequest r1", fromSaved},
		},
		{
			name: "um arquivo do corpo sumiu", payload: dto.CodegenPayload{Target: "curl", RequestID: "r1"},
			failures: map[string]error{"arquivos.Resolve": shared.ErrNotFound},
			kind:     apperr.NotFound, msg: "carregar os arquivos do corpo: não encontrado",
			calls: []string{"repo.GetRequest r1", fromSaved, noFiles},
		},
		{
			name: "o banco falha ao carregar os arquivos", payload: dto.CodegenPayload{Target: "curl", RequestID: "r1"},
			failures: map[string]error{"arquivos.Resolve": errDB},
			kind:     apperr.Internal, msg: "carregar os arquivos do corpo: disco cheio",
			calls: []string{"repo.GetRequest r1", fromSaved, noFiles},
		},
		{
			name: "o runner não monta a requisição", payload: dto.CodegenPayload{Target: "curl", RequestID: "r1"},
			failures: map[string]error{"runner.Resolve": errors.New("a URL não se monta")},
			kind:     apperr.InvalidInput, msg: "a URL não se monta",
			calls: []string{"repo.GetRequest r1", fromSaved, noFiles, resolve},
		},
		{
			name: "o alvo não consegue escrever a requisição", payload: dto.CodegenPayload{Target: "java-okhttp", Draft: draftWithBody},
			resBody: httpclient.ResolvedBody{Mode: collection.BodyRaw, Raw: "x"},
			kind:    apperr.Unprocessable, msg: "gerar código: o alvo não consegue escrever esta requisição: o OkHttp não envia corpo em GET",
			calls: []string{
				`execucao.Preparar id="" coleção="" pasta=nenhuma nome="com corpo" GET https://api.exemplo.com/x | rascunho=nenhum coleção="" ambiente="" opções= histórico=ausente stream=false semScripts=false`,
				`arquivos.Resolve modo="raw" ids=[]`, `runner.Resolve GET https://api.exemplo.com/x arquivos=[]`,
			},
		},
		{
			name: "shell desconhecido", payload: dto.CodegenPayload{Target: "curl", RequestID: "r1"}, shell: "fish",
			kind: apperr.InvalidInput, msg: `gerar código: shell desconhecido: "fish"`,
			calls: []string{"repo.GetRequest r1", fromSaved, noFiles, resolve},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newScenario(tc.failures)
			c.runner.body = tc.resBody
			tc.payload.Options.Shell = tc.shell
			got, err := c.svc.Generate(t.Context(), tc.payload)
			assertFailure(t, err, tc.kind, tc.msg)
			if got.Code != "" || got.Language != "" || got.Warnings != nil {
				t.Errorf("a recusa devolveu um resultado: %+v", got)
			}
			assertCalls(t, c.callLog, tc.calls...)
		})
	}
}

func TestGeneratePreservesCause(t *testing.T) {
	c := newScenario(map[string]error{"repo.GetRequest": errDB})
	if _, err := c.svc.Generate(t.Context(), dto.CodegenPayload{Target: "curl", RequestID: "r1"}); !errors.Is(err, errDB) {
		t.Errorf("a falha do banco não está na cadeia de %v", err)
	}

	c = newScenario(map[string]error{"arquivos.Resolve": errDB})
	if _, err := c.svc.Generate(t.Context(), dto.CodegenPayload{Target: "curl", RequestID: "r1"}); !errors.Is(err, errDB) {
		t.Errorf("a falha dos arquivos não está na cadeia de %v", err)
	}

	c = newScenario(nil)
	c.runner.body = httpclient.ResolvedBody{Mode: collection.BodyRaw, Raw: "x"}
	_, err := c.svc.Generate(t.Context(), dto.CodegenPayload{Target: "java-okhttp", RequestID: "r1"})
	if !errors.Is(err, codegen.ErrUnsupported) {
		t.Errorf("a sentinela do gerador não está na cadeia de %v", err)
	}
}

func TestGenerateSelectsRequest(t *testing.T) {
	draftFolder := "outra-pasta"
	const payloadSuffix = ` | rascunho=nenhum coleção="" ambiente="e1" opções= histórico=ausente stream=false semScripts=false`

	t.Run("a salva", func(t *testing.T) {
		c := newScenario(nil)
		got, err := c.svc.Generate(t.Context(), dto.CodegenPayload{Target: "curl", RequestID: "r1", EnvironmentID: "e1"})
		if err != nil {
			t.Fatal(err)
		}
		assertCalls(t, c.callLog, "repo.GetRequest r1",
			`execucao.Preparar id="r1" coleção="c1" pasta=p1 nome="Salva" GET https://api.exemplo.com/salva`+payloadSuffix,
			`arquivos.Resolve modo="" ids=[]`, `runner.Resolve GET https://api.exemplo.com/salva arquivos=[]`)
		if c.exec.received != c.repo.saved {
			t.Error("o preparo recebeu outra requisição, e não a que o banco devolveu")
		}
		if want := generated(t, "curl", codegen.Request{Method: "GET", URL: "https://api.exemplo.com/salva"}, codegen.Options{}); got.Code != want {
			t.Errorf("código = %q, quer %q", got.Code, want)
		}
		if got.Language != "shell" || got.Warnings != nil {
			t.Errorf("linguagem %q e avisos %v, quer shell e nenhum aviso", got.Language, got.Warnings)
		}
	})

	t.Run("o rascunho por cima da salva", func(t *testing.T) {
		c := newScenario(nil)
		draft := &collection.Request{ID: "do-rascunho", CollectionID: "outra", FolderID: &draftFolder, Name: "Rascunho", Method: "DELETE", URL: "https://api.exemplo.com/rascunho"}
		got, err := c.svc.Generate(t.Context(), dto.CodegenPayload{Target: "http", RequestID: "r1", Draft: draft, EnvironmentID: "e1"})
		if err != nil {
			t.Fatal(err)
		}
		assertCalls(t, c.callLog, "repo.GetRequest r1",
			`execucao.Preparar id="r1" coleção="c1" pasta=p1 nome="Rascunho" DELETE https://api.exemplo.com/rascunho`+payloadSuffix,
			`arquivos.Resolve modo="" ids=[]`, `runner.Resolve DELETE https://api.exemplo.com/rascunho arquivos=[]`)
		if *c.repo.saved.FolderID != "p1" || c.repo.saved.Name != "Salva" || c.repo.saved.URL != "https://api.exemplo.com/salva" {
			t.Errorf("a requisição salva foi alterada: %+v", c.repo.saved)
		}
		if draft.ID != "do-rascunho" || draft.CollectionID != "outra" || draft.FolderID != &draftFolder {
			t.Errorf("o rascunho do corpo foi alterado: %+v", draft)
		}
		if c.exec.received == draft || c.exec.received == c.repo.saved {
			t.Error("o preparo recebeu o rascunho ou a salva, e não a cópia com a identidade trocada")
		}
		if got.Language != "http" || !strings.HasPrefix(got.Code, "DELETE /rascunho HTTP/1.1") {
			t.Errorf("resultado = %+v, quer a mensagem HTTP do rascunho", got)
		}
	})

	t.Run("só o rascunho", func(t *testing.T) {
		c := newScenario(nil)
		draft := &collection.Request{ID: "do-rascunho", CollectionID: "outra", FolderID: &draftFolder, Name: "Rascunho", Method: "PUT", URL: "https://api.exemplo.com/rascunho"}
		if _, err := c.svc.Generate(t.Context(), dto.CodegenPayload{Target: "curl", Draft: draft, EnvironmentID: "e1"}); err != nil {
			t.Fatal(err)
		}
		assertCalls(t, c.callLog,
			`execucao.Preparar id="do-rascunho" coleção="outra" pasta=outra-pasta nome="Rascunho" PUT https://api.exemplo.com/rascunho`+payloadSuffix,
			`arquivos.Resolve modo="" ids=[]`, `runner.Resolve PUT https://api.exemplo.com/rascunho arquivos=[]`)
		if c.exec.received != draft {
			t.Error("o preparo recebeu outra requisição, e não o rascunho do corpo")
		}
	})
}

func TestGeneratePassesResolvedSnapshotAndOptions(t *testing.T) {
	c := newScenario(nil)
	c.repo.saved.Method = "POST"
	c.exec.options = collection.RunOptions{TimeoutSeconds: 7, FollowRedirects: true, SkipTLSVerify: true, HTTPVersion: "http3", CookieJar: true}
	c.runner.headers = []httpclient.Header{{Name: "X-Colecao", Value: "c"}, {Name: "Accept", Value: "*/*"}}
	c.runner.body = httpclient.ResolvedBody{Mode: collection.BodyRaw, Raw: `{"a":1}`, ContentType: "application/json"}
	c.runner.warnings = []string{"o retrato sai sem a credencial"}

	cgReq := codegen.Request{
		Method: "POST", URL: "https://api.exemplo.com/salva",
		Headers: []codegen.Header{{Name: "X-Colecao", Value: "c"}, {Name: "Accept", Value: "*/*"}},
		Body:    codegen.Body{Kind: codegen.BodyRaw, Raw: `{"a":1}`, ContentType: "application/json"},
	}
	opts := codegen.Options{TimeoutSeconds: 7, FollowRedirects: true, SkipTLSVerify: true, HTTPVersion: "http3"}

	for _, target := range []string{"curl", "httpie", "python-requests", "go", "php-curl"} {
		for _, shell := range []string{"", "powershell"} {
			for _, l := range []i18n.Locale{i18n.PtBR, i18n.En, i18n.Es} {
				payload := dto.CodegenPayload{Target: target, RequestID: "r1"}
				payload.Options.Shell = shell
				got, err := c.svc.Generate(i18n.WithLocale(t.Context(), l), payload)
				if err != nil {
					t.Fatalf("%s/%s/%s: %v", target, shell, l, err)
				}
				expected := opts
				expected.Shell, expected.Locale = shell, l
				if want := generated(t, target, cgReq, expected); got.Code != want {
					t.Errorf("%s/%s/%s: código =\n%s\nquer\n%s", target, shell, l, got.Code, want)
				}
				if !slices.Equal(got.Warnings, []string{"o retrato sai sem a credencial"}) {
					t.Errorf("%s/%s/%s: avisos = %q, quer o do retrato", target, shell, l, got.Warnings)
				}
			}
		}
	}

	for _, tgt := range codegen.Targets() {
		got, err := c.svc.Generate(t.Context(), dto.CodegenPayload{Target: tgt.ID, RequestID: "r1"})
		if err != nil {
			t.Fatalf("%s: %v", tgt.ID, err)
		}
		if got.Language != tgt.Language {
			t.Errorf("%s: linguagem = %q, quer %q", tgt.ID, got.Language, tgt.Language)
		}
	}

	c = newScenario(nil)
	got, err := c.svc.Generate(t.Context(), dto.CodegenPayload{Target: "curl", RequestID: "r1"})
	if err != nil {
		t.Fatal(err)
	}
	if want := "curl 'https://api.exemplo.com/salva'\n"; got.Code != want {
		t.Errorf("código sem opção nenhuma = %q, quer %q", got.Code, want)
	}
}

func TestRequestForCodegenPassesFilesToRunner(t *testing.T) {
	c := newScenario(nil)
	c.repo.saved.Method = "POST"
	c.repo.saved.Body = collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{
		{Key: "anexo", Type: "file", FileID: "f1", Enabled: true},
		{Key: "outro", Type: "file", FileID: "f2", Enabled: true},
	}}
	c.runner.body = httpclient.ResolvedBody{Mode: collection.BodyMultipart, Fields: []httpclient.ResolvedField{
		{Name: "titulo", Value: "relatório"},
		{Name: "anexo", IsFile: true, FileID: "f1", FileName: "nota.txt", ContentType: "text/plain"},
		{Name: "outro", IsFile: true, FileID: "f2"},
	}}
	got, err := c.svc.Generate(t.Context(), dto.CodegenPayload{Target: "curl", RequestID: "r1"})
	if err != nil {
		t.Fatal(err)
	}
	assertCalls(t, c.callLog, "repo.GetRequest r1",
		`execucao.Preparar id="r1" coleção="c1" pasta=p1 nome="Salva" POST https://api.exemplo.com/salva | rascunho=nenhum coleção="" ambiente="" opções= histórico=ausente stream=false semScripts=false`,
		`arquivos.Resolve modo="multipart" ids=[f1 f2]`,
		`runner.Resolve POST https://api.exemplo.com/salva arquivos=[f1=f1.bin f2=f2.bin]`)
	if f := c.runner.received.Files["f1"]; f.ContentType != "application/octet-stream" || string(f.Content) != "f1" {
		t.Errorf("o arquivo f1 chegou ao runner como %+v", f)
	}
	if c.runner.received.Body.Mode != collection.BodyMultipart || len(c.runner.received.Body.Fields) != 2 {
		t.Errorf("o corpo da requisição montada = %+v, quer o da salva", c.runner.received.Body)
	}

	want := generated(t, "curl", codegen.Request{Method: "POST", URL: "https://api.exemplo.com/salva", Body: codegen.Body{
		Kind: codegen.BodyMultipart, Fields: []codegen.Field{
			{Name: "titulo", Value: "relatório"},
			{Name: "anexo", IsFile: true, FilePath: "nota.txt", FileName: "nota.txt", ContentType: "text/plain"},
			{Name: "outro", IsFile: true, FilePath: "arquivo", FileName: "arquivo"},
		}}}, codegen.Options{})
	if got.Code != want {
		t.Errorf("código =\n%s\nquer\n%s", got.Code, want)
	}
	warnings := []string{
		`O campo "anexo" envia o arquivo "nota.txt", que está guardado no resqui: troque pelo caminho dele na sua máquina.`,
		`O campo "outro" envia o arquivo "arquivo", que está guardado no resqui: troque pelo caminho dele na sua máquina.`,
	}
	if !slices.Equal(got.Warnings, warnings) {
		t.Errorf("avisos = %q\nquer   %q", got.Warnings, warnings)
	}
}

func TestRequestForCodegenIncludesJarCookies(t *testing.T) {
	jar := httpclient.NewJar([]execution.JarCookie{
		{Domain: "api.exemplo.com", Path: "/", Name: "sessao", Value: "abc", HostOnly: true, UpdatedAt: shared.NewTimestamp(time.Unix(1, 0))},
		{Domain: "api.exemplo.com", Path: "/", Name: "tema", Value: "escuro", HostOnly: true, UpdatedAt: shared.NewTimestamp(time.Unix(2, 0))},
	})
	for _, withJar := range []bool{true, false} {
		c := newScenario(nil)
		if withJar {
			c.exec.jar = jar
		}
		c.runner.headers = []httpclient.Header{{Name: "Cookie", Value: "tema=claro"}}
		got, err := c.svc.Generate(t.Context(), dto.CodegenPayload{Target: "curl", RequestID: "r1"})
		if err != nil {
			t.Fatal(err)
		}
		cookie := "tema=claro"
		if withJar {
			cookie = "tema=claro; sessao=abc"
		}
		want := generated(t, "curl", codegen.Request{Method: "GET", URL: "https://api.exemplo.com/salva",
			Headers: []codegen.Header{{Name: "Cookie", Value: cookie}}}, codegen.Options{})
		if got.Code != want {
			t.Errorf("com jar: %v: código =\n%s\nquer\n%s", withJar, got.Code, want)
		}
	}
}

// Busca os cookies pela URL resolvida pelo runner (não pelo template {{host}}).
func TestRequestForCodegenLooksUpCookiesByResolvedURL(t *testing.T) {
	jar := httpclient.NewJar([]execution.JarCookie{
		{Domain: "api.exemplo.com", Path: "/", Name: "sessao", Value: "abc", HostOnly: true, UpdatedAt: shared.NewTimestamp(time.Unix(1, 0))},
		{Domain: "outro.exemplo.com", Path: "/", Name: "de-outro", Value: "x", HostOnly: true, UpdatedAt: shared.NewTimestamp(time.Unix(2, 0))},
	})
	c := newScenario(nil)
	c.repo.saved.URL = "{{host}}/salva"
	c.exec.jar = jar
	c.runner.url = "https://api.exemplo.com/salva"

	got, err := c.svc.Generate(t.Context(), dto.CodegenPayload{Target: "curl", RequestID: "r1"})
	if err != nil {
		t.Fatal(err)
	}
	assertCalls(t, c.callLog, "repo.GetRequest r1",
		`execucao.Preparar id="r1" coleção="c1" pasta=p1 nome="Salva" GET {{host}}/salva | rascunho=nenhum coleção="" ambiente="" opções= histórico=ausente stream=false semScripts=false`,
		`arquivos.Resolve modo="" ids=[]`, `runner.Resolve GET {{host}}/salva arquivos=[]`)
	want := generated(t, "curl", codegen.Request{Method: "GET", URL: "https://api.exemplo.com/salva",
		Headers: []codegen.Header{{Name: "Cookie", Value: "sessao=abc"}}}, codegen.Options{})
	if got.Code != want {
		t.Errorf("código =\n%s\nquer\n%s", got.Code, want)
	}

	exported, err := c.svc.ExportCurl(t.Context(), c.repo.saved, dto.RunPayload{})
	if err != nil {
		t.Fatal(err)
	}
	if exported.Command != want {
		t.Errorf("comando =\n%s\nquer\n%s", exported.Command, want)
	}
}

func TestRequestForCodegenWarnsOAuth2WithoutToken(t *testing.T) {
	oauth2 := func(token string) collection.Auth {
		return collection.Auth{Type: collection.AuthOAuth2, Params: map[string]string{"accessToken": token}}
	}
	cases := []struct {
		name      string
		reqAuth   collection.Auth
		inherited collection.Auth
		warns     bool
	}{
		{"da requisição, sem token", oauth2(""), collection.Auth{}, true},
		{"da requisição, com o token em branco", oauth2("  \t"), collection.Auth{}, true},
		{"da requisição, com token", oauth2("tk-123"), collection.Auth{}, false},
		{"herdada, sem token", collection.Auth{Type: collection.AuthInherit}, oauth2(""), true},
		{"herdada pela requisição sem tipo, sem token", collection.Auth{}, oauth2(""), true},
		{"herdada, com token", collection.Auth{Type: collection.AuthInherit}, oauth2("tk-123"), false},
		{"a da requisição vale no lugar da herdada", collection.Auth{Type: collection.AuthBearer, Token: "x"}, oauth2(""), false},
		{"a requisição sem autenticação (none) não herda", collection.Auth{Type: collection.AuthNone}, oauth2(""), false},
		{"a da requisição é OAuth 2.0 com token, e a herdada sem", oauth2("tk-123"), oauth2(""), false},
		{"sem autenticação nenhuma", collection.Auth{}, collection.Auth{}, false},
		{"herdando uma que não é OAuth 2.0", collection.Auth{Type: collection.AuthInherit}, collection.Auth{Type: collection.AuthBearer}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newScenario(nil)
			c.repo.saved.Auth = tc.reqAuth
			c.exec.inherited = tc.inherited
			c.runner.warnings = []string{"do retrato"}
			got, err := c.svc.Generate(t.Context(), dto.CodegenPayload{Target: "curl", RequestID: "r1"})
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"do retrato"}
			if tc.warns {
				want = append(want, WarnOAuth2WithoutToken)
			}
			if !slices.Equal(got.Warnings, want) {
				t.Errorf("avisos = %q\nquer   %q", got.Warnings, want)
			}
		})
	}

	translations := map[i18n.Locale]string{
		i18n.PtBR: "A autenticação OAuth 2.0 não tem um token válido guardado",
		i18n.En:   "The OAuth 2.0 authentication has no valid stored token",
		i18n.Es:   "La autenticación OAuth 2.0 no tiene un token válido guardado",
	}
	for l, prefix := range translations {
		c := newScenario(nil)
		c.repo.saved.Auth = oauth2("")
		got, err := c.svc.Generate(i18n.WithLocale(t.Context(), l), dto.CodegenPayload{Target: "curl", RequestID: "r1"})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Warnings) != 1 || !strings.HasPrefix(got.Warnings[0], prefix) {
			t.Errorf("%s: avisos = %q, quer o que começa por %q", l, got.Warnings, prefix)
		}
	}
}

func TestWithJarCookies(t *testing.T) {
	jar := httpclient.NewJar([]execution.JarCookie{
		{Domain: "api.exemplo.com", Path: "/", Name: "a", Value: "1", HostOnly: true, UpdatedAt: shared.NewTimestamp(time.Unix(1, 0))},
		{Domain: "api.exemplo.com", Path: "/", Name: "b", Value: "2", HostOnly: true, UpdatedAt: shared.NewTimestamp(time.Unix(2, 0))},
	})
	cases := []struct {
		name    string
		headers []httpclient.Header
		url     string
		want    []httpclient.Header
	}{
		{"sem Cookie escrito", []httpclient.Header{{Name: "Accept", Value: "*/*"}}, "https://api.exemplo.com/x",
			[]httpclient.Header{{Name: "Accept", Value: "*/*"}, {Name: "Cookie", Value: "a=1; b=2"}}},
		{"escrito vence o guardado", []httpclient.Header{{Name: "cookie", Value: "a=9"}}, "https://api.exemplo.com/x",
			[]httpclient.Header{{Name: "cookie", Value: "a=9; b=2"}}},
		{"outro domínio", []httpclient.Header{{Name: "Accept", Value: "*/*"}}, "https://outro.exemplo.com/x",
			[]httpclient.Header{{Name: "Accept", Value: "*/*"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := withJarCookies(c.headers, c.url, jar)
			if len(got) != len(c.want) {
				t.Fatalf("headers = %+v, quer %+v", got, c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Errorf("header %d = %+v, quer %+v", i, got[i], c.want[i])
				}
			}
		})
	}
	if got := withJarCookies([]httpclient.Header{{Name: "X", Value: "1"}}, "https://api.exemplo.com", nil); len(got) != 1 {
		t.Errorf("sem jar nada muda: %+v", got)
	}
}

func TestWithJarCookiesEdgeCases(t *testing.T) {
	jar := httpclient.NewJar([]execution.JarCookie{
		{Domain: "api.exemplo.com", Path: "/", Name: "a", Value: "1", HostOnly: true, UpdatedAt: shared.NewTimestamp(time.Unix(1, 0))},
		{Domain: "api.exemplo.com", Path: "/", Name: "b", Value: "2", HostOnly: true, UpdatedAt: shared.NewTimestamp(time.Unix(2, 0))},
	})
	cases := []struct {
		name    string
		headers []httpclient.Header
		url     string
		want    []httpclient.Header
	}{
		{"os dois já escritos: nada a acrescentar", []httpclient.Header{{Name: "Cookie", Value: "b=8; a=9"}}, "https://api.exemplo.com/x",
			[]httpclient.Header{{Name: "Cookie", Value: "b=8; a=9"}}},
		{"o Cookie escrito vazio recebe os guardados sem separador", []httpclient.Header{{Name: "Cookie", Value: "  "}}, "https://api.exemplo.com/x",
			[]httpclient.Header{{Name: "Cookie", Value: "a=1; b=2"}}},
		{"o Cookie escrito com espaços em volta", []httpclient.Header{{Name: "Cookie", Value: " a=9 "}}, "https://api.exemplo.com/x",
			[]httpclient.Header{{Name: "Cookie", Value: "a=9; b=2"}}},
		{
			"duas linhas de Cookie", []httpclient.Header{{Name: "Cookie", Value: "x=1"}, {Name: "Accept", Value: "*/*"}, {Name: "COOKIE", Value: "b=7"}}, "https://api.exemplo.com/x",
			[]httpclient.Header{{Name: "Cookie", Value: "x=1; a=1"}, {Name: "Accept", Value: "*/*"}, {Name: "COOKIE", Value: "b=7"}},
		},
		{"a URL que não se lê", []httpclient.Header{{Name: "Accept", Value: "*/*"}}, "https://api.exemplo.com/%zz",
			[]httpclient.Header{{Name: "Accept", Value: "*/*"}}},
		{"nenhum header", nil, "https://api.exemplo.com/x", []httpclient.Header{{Name: "Cookie", Value: "a=1; b=2"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := slices.Clone(c.headers)
			got := withJarCookies(c.headers, c.url, jar)
			if !slices.Equal(got, c.want) {
				t.Errorf("headers = %+v\nquer      %+v", got, c.want)
			}
			if !slices.Equal(c.headers, before) {
				t.Errorf("a lista que entrou foi alterada: %+v, era %+v", c.headers, before)
			}
		})
	}
}

func TestToCodegen(t *testing.T) {
	headers := []httpclient.Header{{Name: "B", Value: "2"}, {Name: "A", Value: "1"}, {Name: "B", Value: "3"}}
	modes := []struct {
		mode string
		want string
	}{
		{collection.BodyRaw, codegen.BodyRaw},
		{collection.BodyGraphQL, codegen.BodyGraphQL},
		{collection.BodyForm, codegen.BodyURLEncoded},
		{collection.BodyMultipart, codegen.BodyMultipart},
		{collection.BodyBinary, codegen.BodyBinary},
		{collection.BodyNone, codegen.BodyNone},
		{"", codegen.BodyNone},
		{"modo-que-não-existe", codegen.BodyNone},
	}
	for _, m := range modes {
		cgReq, _ := toCodegen(httpclient.Resolved{Method: "POST", URL: "https://x/y?z=1", Headers: headers,
			Body: httpclient.ResolvedBody{Mode: m.mode, Raw: "cru", ContentType: "text/plain"}}, i18n.PtBR)
		if cgReq.Method != "POST" || cgReq.URL != "https://x/y?z=1" {
			t.Errorf("%q: método e URL = %s %s", m.mode, cgReq.Method, cgReq.URL)
		}
		if !slices.Equal(cgReq.Headers, []codegen.Header{{Name: "B", Value: "2"}, {Name: "A", Value: "1"}, {Name: "B", Value: "3"}}) {
			t.Errorf("%q: headers = %+v, quer os do retrato, na ordem e com as linhas repetidas", m.mode, cgReq.Headers)
		}
		if cgReq.Body.Kind != m.want || cgReq.Body.Raw != "cru" || cgReq.Body.ContentType != "text/plain" {
			t.Errorf("%q: corpo = %+v, quer o tipo %q com o texto e o tipo do conteúdo", m.mode, cgReq.Body, m.want)
		}
	}

	cgReq, warnings := toCodegen(httpclient.Resolved{Method: "GET", URL: "https://x"}, i18n.PtBR)
	if cgReq.Headers != nil || cgReq.Body.Fields != nil || len(warnings) != 0 {
		t.Errorf("retrato vazio = %+v, avisos %q", cgReq, warnings)
	}

	fromSnapshot := []string{"aviso do retrato"}
	cgReq, warnings = toCodegen(httpclient.Resolved{Body: httpclient.ResolvedBody{Mode: collection.BodyMultipart, Fields: []httpclient.ResolvedField{
		{Name: "titulo", Value: "relatório", ContentType: "text/plain"},
		{Name: "anexo", Value: "ignorado", IsFile: true, FileID: "f1", FileName: "nota.txt", ContentType: "text/markdown"},
		{Name: "vazio", IsFile: true, FileName: "  "},
	}}, Warnings: fromSnapshot}, i18n.PtBR)
	fields := []codegen.Field{
		{Name: "titulo", Value: "relatório", ContentType: "text/plain"},
		{Name: "anexo", Value: "ignorado", IsFile: true, FilePath: "nota.txt", FileName: "nota.txt", ContentType: "text/markdown"},
		{Name: "vazio", IsFile: true, FilePath: "arquivo", FileName: "arquivo"},
	}
	if !slices.Equal(cgReq.Body.Fields, fields) {
		t.Errorf("campos = %+v\nquer     %+v", cgReq.Body.Fields, fields)
	}
	wantWarnings := []string{
		"aviso do retrato",
		`O campo "anexo" envia o arquivo "nota.txt", que está guardado no resqui: troque pelo caminho dele na sua máquina.`,
		`O campo "vazio" envia o arquivo "arquivo", que está guardado no resqui: troque pelo caminho dele na sua máquina.`,
	}
	if !slices.Equal(warnings, wantWarnings) {
		t.Errorf("avisos = %q\nquer   %q", warnings, wantWarnings)
	}
	// Os avisos do retrato não devem ser mutados ao anexar novos avisos.
	if len(fromSnapshot) != 1 || cap(fromSnapshot) != 1 {
		t.Errorf("a lista de avisos do retrato foi mexida: %q", fromSnapshot)
	}
	withSpareCap := make([]string, 1, 4)
	withSpareCap[0] = "do retrato"
	_, warnings = toCodegen(httpclient.Resolved{Body: httpclient.ResolvedBody{Mode: collection.BodyBinary, FileName: "a.bin"}, Warnings: withSpareCap}, i18n.PtBR)
	if len(warnings) != 2 || withSpareCap[:2][1] != "" {
		t.Errorf("o aviso novo foi escrito na folga da lista do retrato: %q, devolvidos %q", withSpareCap[:2], warnings)
	}
}

func TestToCodegenBinaryBodyAllLocales(t *testing.T) {
	cases := []struct {
		locale i18n.Locale
		name   string
		path   string
		msg    string
	}{
		{i18n.PtBR, "foto.png", "foto.png", `O corpo é o arquivo "foto.png", guardado no resqui: troque pelo caminho dele na sua máquina.`},
		{i18n.En, "foto.png", "foto.png", `The body is the file "foto.png", stored in Resqui: replace it with its path on your machine.`},
		{i18n.Es, "foto.png", "foto.png", `El cuerpo es el archivo "foto.png", guardado en Resqui: reemplázalo por su ruta en tu equipo.`},
		{i18n.PtBR, "", "arquivo", `O corpo é o arquivo "arquivo", guardado no resqui: troque pelo caminho dele na sua máquina.`},
		{i18n.En, " ", "file", `The body is the file "file", stored in Resqui: replace it with its path on your machine.`},
		{i18n.Es, "\t", "archivo", `El cuerpo es el archivo "archivo", guardado en Resqui: reemplázalo por su ruta en tu equipo.`},
	}
	for _, c := range cases {
		cgReq, warnings := toCodegen(httpclient.Resolved{Body: httpclient.ResolvedBody{Mode: collection.BodyBinary, FileName: c.name}}, c.locale)
		if cgReq.Body.Kind != codegen.BodyBinary || cgReq.Body.BinaryPath != c.path {
			t.Errorf("%s %q: corpo = %+v, quer o binário com o caminho %q", c.locale, c.name, cgReq.Body, c.path)
		}
		if len(warnings) != 1 || warnings[0] != c.msg {
			t.Errorf("%s %q: avisos = %q\nquer   %q", c.locale, c.name, warnings, c.msg)
		}
	}
}

func TestNameOrPlaceholder(t *testing.T) {
	for _, c := range []struct {
		name   string
		locale i18n.Locale
		want   string
	}{
		{"dados.bin", i18n.PtBR, "dados.bin"},
		{" relatório de março.pdf ", i18n.En, " relatório de março.pdf "},
		{"", i18n.PtBR, "arquivo"},
		{"   ", i18n.En, "file"},
		{"\n", i18n.Es, "archivo"},
	} {
		if got := nameOrPlaceholder(c.name, c.locale); got != c.want {
			t.Errorf("nameOrPlaceholder(%q, %s) = %q, quer %q", c.name, c.locale, got, c.want)
		}
	}
}

func TestTruncateText(t *testing.T) {
	for _, c := range []struct {
		text     string
		maxRunes int
		want     string
	}{
		{"curl", 40, "curl"},
		{"", 40, ""},
		{"ação", 4, "ação"},
		{"ações", 4, "açõe…"},
		{strings.Repeat("a", 41), 40, strings.Repeat("a", 40) + "…"},
		{"日本語のターゲット", 3, "日本語…"},
	} {
		if got := truncateText(c.text, c.maxRunes); got != c.want {
			t.Errorf("truncateText(%q, %d) = %q, quer %q", c.text, c.maxRunes, got, c.want)
		}
	}
}

func TestFindTarget(t *testing.T) {
	for _, tgt := range codegen.Targets() {
		if got, ok := findTarget(tgt.ID); !ok || got != tgt {
			t.Errorf("findTarget(%q) = %+v, %v", tgt.ID, got, ok)
		}
	}
	for _, id := range []string{"", "cobol", "cURL", " curl", "curl "} {
		if got, ok := findTarget(id); ok || got != (codegen.Target{}) {
			t.Errorf("findTarget(%q) = %+v, %v; quer nenhum", id, got, ok)
		}
	}
}
