package oauth2

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	svcoauth2 "github.com/lasfh/resqui/internal/application/oauth2"
	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type recorder struct {
	errs     map[string]error
	calls    []string
	received []context.Context
}

func (a *recorder) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	a.calls = append(a.calls, call)
	a.received = append(a.received, ctx)
	method, _, _ := strings.Cut(call, " ")
	return a.errs[method]
}

// singleWriter garante que WriteHeader seja chamado uma única vez por resposta.
type singleWriter struct {
	http.ResponseWriter
	writes int
}

func (u *singleWriter) WriteHeader(status int) {
	u.writes++
	u.ResponseWriter.WriteHeader(status)
}

func (u *singleWriter) Write(b []byte) (int, error) {
	if u.writes == 0 {
		u.writes++
	}
	return u.ResponseWriter.Write(b)
}

// Unwrap permite que http.ResponseController alcance Flush e prazos de escrita.
func (u *singleWriter) Unwrap() http.ResponseWriter { return u.ResponseWriter }

func appErr(kind apperr.Kind, text string) error { return apperr.Fail(kind, errors.New(text)) }

const (
	malformed       = `{"auth":`
	unknownField    = `{"nome":"x"}`
	errEOF          = `{"error":"corpo inválido: unexpected EOF"}`
	errUnknownField = `{"error":"corpo inválido: json: unknown field \"nome\""}`
	errEmpty        = `{"error":"corpo inválido: EOF"}`
	errTooLarge     = `{"error":"o corpo passa do limite de 5 MiB"}`
	untypedErr      = "erro que ninguém classificou"
)

func fillToLimit(before, after string, n int) string {
	return before + strings.Repeat("a", n-len(before)-len(after)) + after
}

const (
	pageContentType = "text/html; charset=utf-8"
	pageCSP         = "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

func htmlPage(locale i18n.Locale, title, text string) string {
	return `<!DOCTYPE html>
<html lang="` + string(locale) + `"><head><meta charset="utf-8"><title>Resqui — ` + title + `</title></head>
<body><h1>` + title + `</h1><p>` + text + `</p></body></html>`
}

type testCase struct {
	name     string
	serve    func(*Handler, http.ResponseWriter, *http.Request)
	method   string
	target   string
	state    string
	body     string
	locale   i18n.Locale
	listener net.Addr
	tokenSt  *dto.TokenState
	acquired *dto.AcquiredToken
	authSt   *dto.AuthorizationStatus
	outcome  svcoauth2.CallbackOutcome
	errs     map[string]error

	status    int
	wantBody  string
	isPage    bool
	wantCalls []string
}

func (c testCase) request() *http.Request {
	r := httptest.NewRequest(c.method, cmp.Or(c.target, "/"), strings.NewReader(c.body))
	r.SetPathValue("state", c.state)
	// Rotas OAuth 2.0 ignoram o cliente; o header MCP não deve alterar nada.
	r.Header.Set(handler.ClientHeader, handler.ClientMCP)
	ctx := r.Context()
	if c.locale != "" {
		ctx = i18n.WithLocale(ctx, c.locale)
	}
	if c.listener != nil {
		ctx = context.WithValue(ctx, http.LocalAddrContextKey, c.listener)
	}
	return r.WithContext(ctx)
}

func runCases(t *testing.T, cases []testCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeOAuth2Service{recorder: &recorder{errs: c.errs}, tokenState: c.tokenSt, acquired: c.acquired, authStatus: c.authSt, outcome: c.outcome}
			var log bytes.Buffer
			h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

			rec := httptest.NewRecorder()
			w := &singleWriter{ResponseWriter: rec}
			c.serve(h, w, c.request())

			if rec.Code != c.status {
				t.Errorf("status = %d, quer %d", rec.Code, c.status)
			}
			if w.writes != 1 {
				t.Errorf("o status foi escrito %d vezes, quer 1", w.writes)
			}
			if got := strings.TrimSuffix(rec.Body.String(), "\n"); got != c.wantBody {
				t.Errorf("corpo = %s\nquer   %s", got, c.wantBody)
			}
			// Lê rec.Result().Header porque headers gravados após WriteHeader são ignorados.
			headers := rec.Result().Header
			lang := string(cmp.Or(c.locale, i18n.PtBR))
			switch {
			case c.isPage:
				checkPageHeaders(t, headers, lang)
			default:
				contentType := ""
				if c.wantBody != "" {
					contentType = "application/json; charset=utf-8"
				}
				if got := headers.Get("Content-Type"); got != contentType {
					t.Errorf("Content-Type = %q, quer %q", got, contentType)
				}
				if c.status < 400 {
					lang = ""
				}
				if got := headers.Get("Content-Language"); got != lang {
					t.Errorf("Content-Language = %q, quer %q", got, lang)
				}
				if got, want := headers.Values("Vary"), lang != ""; (len(got) == 1 && got[0] == "Accept-Language") != want || (!want && len(got) != 0) {
					t.Errorf("Vary = %q; quer Accept-Language só na resposta de erro", got)
				}
				for _, name := range []string{"Cache-Control", "Content-Security-Policy", "X-Frame-Options"} {
					if got := headers.Get(name); got != "" {
						t.Errorf("%s = %q numa resposta JSON", name, got)
					}
				}
			}
			if !slices.Equal(svc.calls, c.wantCalls) {
				t.Errorf("o serviço recebeu\n  %s\nquer\n  %s", strings.Join(svc.calls, "\n  "), strings.Join(c.wantCalls, "\n  "))
			}
			want := 0
			if c.status == http.StatusInternalServerError {
				want = 1
			}
			if got := strings.Count(log.String(), "\n"); got != want {
				t.Errorf("%d registros no log, quer %d:\n%s", got, want, log.String())
			}
		})
	}
}

func checkPageHeaders(t *testing.T, headers http.Header, lang string) {
	t.Helper()
	want := map[string][]string{
		"Content-Type":            {pageContentType},
		"Cache-Control":           {"no-store"},
		"Content-Security-Policy": {pageCSP},
		"X-Frame-Options":         {"DENY"},
		"Content-Language":        {lang},
		"Vary":                    {"Accept-Language"},
	}
	for name, values := range want {
		if got := headers.Values(name); !slices.Equal(got, values) {
			t.Errorf("%s = %q, quer %q", name, got, values)
		}
	}
	if len(headers) != len(want) {
		t.Errorf("a página foi com %d cabeçalhos, quer só os %d dela: %v", len(headers), len(want), headers)
	}
}
