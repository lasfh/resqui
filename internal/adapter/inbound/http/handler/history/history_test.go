package history

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/execution"
)

const entryJSON = `{"id":"h1","requestId":null,"name":"Listar","method":"GET","url":"http://exemplo.test/","status":200,"durationMs":1.5,"size":2,"createdAt":""}`

type fakeService struct {
	errs     map[string]error
	calls    []string
	contexts []context.Context
	empty    bool
}

func (s *fakeService) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	s.calls = append(s.calls, call)
	s.contexts = append(s.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return s.errs[method]
}

func (s *fakeService) List(ctx context.Context, limit int) ([]*execution.HistoryEntry, error) {
	if err := s.record(ctx, "List %d", limit); err != nil {
		return nil, err
	}
	if s.empty {
		return []*execution.HistoryEntry{{}}, nil
	}
	return []*execution.HistoryEntry{{
		ID: "h1", Name: "Listar", Method: http.MethodGet, URL: "http://exemplo.test/",
		Status: http.StatusOK, DurationMS: 1.5, Size: 2,
	}}, nil
}

func (s *fakeService) Clear(ctx context.Context) error {
	return s.record(ctx, "Clear")
}

// singleResponse garante que WriteHeader seja chamado uma única vez por resposta.
type singleResponse struct {
	http.ResponseWriter
	count int
}

func (s *singleResponse) WriteHeader(status int) {
	s.count++
	s.ResponseWriter.WriteHeader(status)
}

func (s *singleResponse) Write(b []byte) (int, error) {
	if s.count == 0 {
		s.count++
	}
	return s.ResponseWriter.Write(b)
}

// Unwrap permite que http.ResponseController alcance Flush e prazos de escrita.
func (s *singleResponse) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func TestRoutes(t *testing.T) {
	cases := []struct {
		name   string
		handle func(*Handler, http.ResponseWriter, *http.Request)
		method string
		target string
		empty  bool
		errs   map[string]error

		status    int
		wantBody  string
		wantCalls []string
	}{
		{
			name: "listar", handle: (*Handler).List, method: http.MethodGet, target: "/api/history",
			status: http.StatusOK, wantBody: "[" + entryJSON + "]", wantCalls: []string{"List 0"},
		},
		{
			name: "listar com limite", handle: (*Handler).List, method: http.MethodGet, target: "/api/history?limit=7",
			status: http.StatusOK, wantBody: "[" + entryJSON + "]", wantCalls: []string{"List 7"},
		},
		{
			name: "listar com limite que não é número", handle: (*Handler).List, method: http.MethodGet, target: "/api/history?limit=muitos",
			status: http.StatusOK, wantBody: "[" + entryJSON + "]", wantCalls: []string{"List 0"},
		},
		{
			name: "listar uma execução com tudo vazio", handle: (*Handler).List, method: http.MethodGet, target: "/api/history", empty: true,
			status:    http.StatusOK,
			wantBody:  `[{"id":"","requestId":null,"name":"","method":"","url":"","status":0,"durationMs":0,"size":0,"createdAt":""}]`,
			wantCalls: []string{"List 0"},
		},
		{
			name: "limpar", handle: (*Handler).Clear, method: http.MethodDelete, target: "/api/history",
			status: http.StatusNoContent, wantCalls: []string{"Clear"},
		},

		{
			name: "listar com falha do banco", handle: (*Handler).List, method: http.MethodGet, target: "/api/history",
			errs:   map[string]error{"List": apperr.Fail(apperr.Internal, errors.New("listar histórico: disco cheio"))},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"List 0"},
		},
		{
			name: "limpar com falha sem tipo", handle: (*Handler).Clear, method: http.MethodDelete, target: "/api/history",
			errs:   map[string]error{"Clear": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Clear"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeService{errs: c.errs, empty: c.empty}
			var log bytes.Buffer
			h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

			rr := httptest.NewRecorder()
			w := &singleResponse{ResponseWriter: rr}
			c.handle(h, w, httptest.NewRequest(c.method, c.target, nil))

			if rr.Code != c.status {
				t.Errorf("status = %d, quer %d", rr.Code, c.status)
			}
			if w.count != 1 {
				t.Errorf("o status foi escrito %d vezes, quer 1", w.count)
			}
			if got := strings.TrimSuffix(rr.Body.String(), "\n"); got != c.wantBody {
				t.Errorf("corpo = %s\nquer   %s", got, c.wantBody)
			}
			contentType := ""
			if c.wantBody != "" {
				contentType = "application/json; charset=utf-8"
			}
			if got := rr.Header().Get("Content-Type"); got != contentType {
				t.Errorf("Content-Type = %q, quer %q", got, contentType)
			}
			if !slices.Equal(svc.calls, c.wantCalls) {
				t.Errorf("o serviço recebeu %q, quer %q", svc.calls, c.wantCalls)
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
