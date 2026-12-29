package engine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/postman"
	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// ScriptHost atende pm.sendRequest e pm.cookies.jar() para o sandbox único do
// processo. O estado de cada execução viaja no contexto de RunChain.
type ScriptHost struct{}

var (
	_ script.Sender      = ScriptHost{}
	_ script.CookieStore = ScriptHost{}
)

type runStateKey struct{}

func withRunState(ctx context.Context, x *runState) context.Context {
	return context.WithValue(ctx, runStateKey{}, x)
}

func runStateFrom(ctx context.Context) *runState {
	x, _ := ctx.Value(runStateKey{}).(*runState)
	return x
}

var errOutsideExecution = i18n.New("disponível só durante a execução de uma requisição")

// literalPlaceholder devolve o próprio marcador {{var}} para impedir que o
// transporte expanda variáveis dinâmicas em pm.sendRequest.
func literalPlaceholder(name string) (string, bool) { return "{{" + name + "}}", true }

// Send executa pm.sendRequest usando opções, limite de corpo e jar da execução
// atual, sem resolver variáveis nem herdar autenticação.
func (ScriptHost) Send(ctx context.Context, req script.Request) (*script.Response, error) {
	x := runStateFrom(ctx)
	if x == nil {
		return nil, i18n.Errorf("pm.sendRequest: %w", errOutsideExecution)
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, i18n.Errorf("pm.sendRequest: %w", err)
	}
	r, warnings, err := postman.RequestFromJSON(raw)
	if err != nil {
		return nil, i18n.Errorf("pm.sendRequest: %w", err)
	}
	for _, w := range warnings {
		if !slices.Contains(ignoredWarnings, w.Code) {
			return nil, i18n.Errorf("pm.sendRequest: a requisição não cabe no Resqui (%s): %s", w.Code, w.Message)
		}
	}
	if inheritsAuth(r.Auth) {
		r.Auth = collection.Auth{Type: collection.AuthNone}
	}
	// Restringe a arquivos já carregados pela execução atual.
	files := map[string]httpclient.File{}
	for _, id := range r.Body.FileIDs() {
		f, ok := x.in.Files[id]
		if !ok {
			return nil, i18n.New("pm.sendRequest: o arquivo do corpo não é um dos que esta requisição usa")
		}
		files[id] = f
	}
	x.sentCount.Add(1)
	resp := x.e.sender.Run(ctx, httpclient.Spec{
		Method: r.Method, URL: r.URL, Headers: r.Headers, Query: r.Query, PathVariables: r.PathVariables,
		Body: r.Body, Auth: r.Auth, Options: toRunnerOptions(x.in.Options), Jar: x.in.Jar, Files: files,
		Lookup: literalPlaceholder, Dynamic: x.e.dynamic,
	})
	if resp == nil {
		return nil, i18n.New("pm.sendRequest: o transporte não devolveu resposta")
	}
	if resp.Status == 0 && resp.Error != "" {
		return nil, errors.New(resp.Error)
	}
	return responseToScript(resp), nil
}

func jarFrom(ctx context.Context) (*httpclient.Jar, error) {
	x := runStateFrom(ctx)
	if x == nil {
		return nil, i18n.Errorf("pm.cookies.jar(): %w", errOutsideExecution)
	}
	if x.in.Jar == nil {
		return nil, i18n.New("pm.cookies.jar(): o guarda-cookies está desligado nesta execução (ligue a opção de cookies da coleção ou da requisição)")
	}
	return x.in.Jar, nil
}

// Cookies devolve os cookies do jar aplicáveis a url.
func (ScriptHost) Cookies(ctx context.Context, url string) ([]script.Cookie, error) {
	jar, err := jarFrom(ctx)
	if err != nil {
		return nil, err
	}
	cs, err := jar.CookiesFor(url)
	if err != nil {
		return nil, err
	}
	return cookiesToScript(cs), nil
}

// Set grava um cookie no jar da execução atual.
func (ScriptHost) Set(ctx context.Context, url string, c script.Cookie) error {
	jar, err := jarFrom(ctx)
	if err != nil {
		return err
	}
	return jar.SetCookie(url, cookieFromScript(c))
}

// Remove apaga os cookies de nome name do domínio de url.
func (ScriptHost) Remove(ctx context.Context, url, name string) error {
	jar, err := jarFrom(ctx)
	if err != nil {
		return err
	}
	return jar.RemoveCookie(url, name)
}

// Clear apaga todos os cookies do domínio de url.
func (ScriptHost) Clear(ctx context.Context, url string) error {
	jar, err := jarFrom(ctx)
	if err != nil {
		return err
	}
	return jar.ClearCookies(url)
}
