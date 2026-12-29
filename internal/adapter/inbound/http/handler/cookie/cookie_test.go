package cookie

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

const (
	cookieJSON = `{"domain":"exemplo.test","path":"/api","name":"sid","value":"abc","hostOnly":true,"secure":true,` +
		`"httpOnly":true,"sameSite":"lax","expires":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:05Z"}`
	emptyCookieJSON = `{"domain":"","path":"","name":"","value":"","hostOnly":false,"expires":"","updatedAt":""}`
)

type fakeService struct {
	*recorder
	empty   bool
	cookies *[]execution.JarCookie
}

func (s *fakeService) List(ctx context.Context, collectionID string) ([]execution.JarCookie, error) {
	if err := s.record(ctx, "List %s", collectionID); err != nil {
		return nil, err
	}
	if s.cookies != nil {
		return *s.cookies, nil
	}
	if s.empty {
		return []execution.JarCookie{{}}, nil
	}
	at := shared.NewTimestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	return []execution.JarCookie{{
		Domain: "exemplo.test", Path: "/api", Name: "sid", Value: "abc", HostOnly: true, Secure: true,
		HTTPOnly: true, SameSite: execution.SameSiteLax, Expires: at, UpdatedAt: at,
	}}, nil
}

func (s *fakeService) Clear(ctx context.Context, collectionID string) error {
	return s.record(ctx, "Clear %s", collectionID)
}

func (s *fakeService) Remove(ctx context.Context, collectionID string, target execution.JarCookie) error {
	return s.record(ctx, "Remove %s domain=%q path=%q name=%q value=%q secure=%t", collectionID, target.Domain, target.Path, target.Name, target.Value, target.Secure)
}

func TestRoutes(t *testing.T) {
	const (
		triple    = `{"domain":"exemplo.test","path":"/api","name":"sid"}`
		removeSid = `Remove c1 domain="exemplo.test" path="/api" name="sid" value="" secure=false`
		untyped   = "erro que ninguém classificou"
	)
	runCases(t, []testCase{
		{
			name: "listar", handle: (*Handler).List, method: http.MethodGet, id: "c1",
			status: http.StatusOK, wantBody: "[" + cookieJSON + "]", wantCalls: []string{"List c1"},
		},
		{
			name: "listar: um cookie sem nada", handle: (*Handler).List, method: http.MethodGet, id: "c1", empty: true,
			status: http.StatusOK, wantBody: "[" + emptyCookieJSON + "]", wantCalls: []string{"List c1"},
		},
		{
			name: "listar: nenhum cookie", handle: (*Handler).List, method: http.MethodGet, id: "c1", cookies: &[]execution.JarCookie{},
			status: http.StatusOK, wantBody: "[]", wantCalls: []string{"List c1"},
		},
		{
			name: "listar: a lista nula", handle: (*Handler).List, method: http.MethodGet, id: "c1", cookies: new([]execution.JarCookie),
			status: http.StatusOK, wantBody: "null", wantCalls: []string{"List c1"},
		},
		{
			name: "limpar", handle: (*Handler).Clear, method: http.MethodDelete, id: "c1",
			status: http.StatusNoContent, wantCalls: []string{"Clear c1"},
		},
		{
			name: "limpar: o corpo não é lido", handle: (*Handler).Clear, method: http.MethodDelete, id: "c1", body: malformedJSON,
			status: http.StatusNoContent, wantCalls: []string{"Clear c1"},
		},
		{
			name: "remover", handle: (*Handler).Remove, method: http.MethodPost, id: "c1", body: triple,
			status: http.StatusNoContent, wantCalls: []string{removeSid},
		},
		{
			name: "remover: com o cookie inteiro no corpo", handle: (*Handler).Remove, method: http.MethodPost, id: "c1",
			body:   `{"domain":"exemplo.test","path":"/","name":"sid","value":"abc","hostOnly":true,"secure":true,"expires":"2026-01-02T03:04:05Z","updatedAt":""}`,
			status: http.StatusNoContent, wantCalls: []string{`Remove c1 domain="exemplo.test" path="/" name="sid" value="abc" secure=true`},
		},

		{
			name: "listar da coleção que não existe", handle: (*Handler).List, method: http.MethodGet, id: "nada",
			errs:   map[string]error{"List": failErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`, wantCalls: []string{"List nada"},
		},
		{
			name: "listar da coleção que não existe, em inglês", handle: (*Handler).List, method: http.MethodGet, id: "nada", locale: i18n.En,
			errs:   map[string]error{"List": apperr.FromRepository(shared.ErrNotFound, i18n.New("buscar coleção"))},
			status: http.StatusNotFound, wantBody: `{"error":"get collection: not found"}`, wantCalls: []string{"List nada"},
		},
		{
			name: "listar com falha do banco", handle: (*Handler).List, method: http.MethodGet, id: "c1",
			errs:   map[string]error{"List": failErr(apperr.Internal, "listar cookies: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"List c1"},
		},
		{
			name: "limpar com falha do banco", handle: (*Handler).Clear, method: http.MethodDelete, id: "c1",
			errs:   map[string]error{"Clear": errors.New(untyped)},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Clear c1"},
		},
		{
			name: "remover sem o domínio e o nome", handle: (*Handler).Remove, method: http.MethodPost, id: "c1", body: `{}`,
			errs:      map[string]error{"Remove": failErr(apperr.InvalidInput, "informe o domínio e o nome do cookie")},
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"informe o domínio e o nome do cookie"}`,
			wantCalls: []string{`Remove c1 domain="" path="" name="" value="" secure=false`},
		},
		{
			name: "remover com falha do banco", handle: (*Handler).Remove, method: http.MethodPost, id: "c1", body: triple,
			errs:   map[string]error{"Remove": failErr(apperr.Internal, "remover cookie: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{removeSid},
		},

		{
			name: "remover com corpo malformado", handle: (*Handler).Remove, method: http.MethodPost, id: "c1", body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON,
		},
		{
			name: "remover com campo desconhecido", handle: (*Handler).Remove, method: http.MethodPost, id: "c1", body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON,
		},
		{
			name: "remover sem corpo", handle: (*Handler).Remove, method: http.MethodPost, id: "c1",
			status: http.StatusBadRequest, wantBody: emptyErrJSON,
		},
		{
			name: "remover com corpo um byte além do teto", handle: (*Handler).Remove, method: http.MethodPost, id: "c1",
			body:   atLimit(`{"domain":"d","name":"n","value":"`, `"}`, handler.MaxRequestBody+1),
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON,
		},
		{
			name: "remover com o maior corpo que cabe", handle: (*Handler).Remove, method: http.MethodPost, id: "c1",
			body:   atLimit(`{"domain":"d","name":"n","sameSite":"`, `"}`, handler.MaxRequestBody),
			status: http.StatusNoContent, wantCalls: []string{`Remove c1 domain="d" path="" name="n" value="" secure=false`},
		},
	})
}
