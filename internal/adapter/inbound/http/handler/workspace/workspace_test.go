package workspace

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

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	domws "github.com/lasfh/resqui/internal/domain/workspace"
)

const savedJSON = `{"tabs":[],"activeTabId":"gravada"}`

func savedWorkspace() domws.Workspace {
	return domws.Workspace{Tabs: []domws.OpenTab{}, ActiveTabID: "gravada"}
}

type fakeWorkspaceService struct {
	errs     map[string]error
	calls    []string
	contexts []context.Context
	empty    bool
}

func (s *fakeWorkspaceService) workspace() domws.Workspace {
	if s.empty {
		return domws.Workspace{Tabs: []domws.OpenTab{}}
	}
	return savedWorkspace()
}

func (s *fakeWorkspaceService) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	s.calls = append(s.calls, call)
	s.contexts = append(s.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return s.errs[method]
}

func (s *fakeWorkspaceService) Get(ctx context.Context) (domws.Workspace, error) {
	if err := s.record(ctx, "Get"); err != nil {
		return domws.Workspace{}, err
	}
	return s.workspace(), nil
}

func (s *fakeWorkspaceService) Save(ctx context.Context, ws domws.Workspace) (domws.Workspace, error) {
	tabs := make([]string, len(ws.Tabs))
	for i, tab := range ws.Tabs {
		tabs[i] = tab.ID
	}
	if err := s.record(ctx, "Save %v ativa=%s", tabs, ws.ActiveTabID); err != nil {
		return domws.Workspace{}, err
	}
	return s.workspace(), nil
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

func TestRoutes(t *testing.T) {
	const wsBody = `{"tabs":[{"id":"draft:1","draft":{"name":"n"}}],"activeTabId":"draft:1"}`
	oversized := `{"activeTabId":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}`

	cases := []struct {
		name   string
		serve  func(*Handler, http.ResponseWriter, *http.Request)
		method string
		body   string
		empty  bool             // o serviço devolve a bancada sem nada
		errs   map[string]error // a falha de cada método do serviço

		status    int
		wantBody  string   // o corpo, sem a quebra de linha do fim
		wantCalls []string // o que o serviço recebeu, na ordem
	}{
		// O caminho feliz de cada rota.
		{
			name: "buscar", serve: (*Handler).Get, method: http.MethodGet,
			status: http.StatusOK, wantBody: savedJSON, wantCalls: []string{"Get"},
		},
		{
			// Nenhum campo some da resposta por estar vazio: a bancada de quem
			// nunca abriu uma aba tem a lista vazia e a aba ativa em branco.
			name: "buscar a bancada sem aba nenhuma", serve: (*Handler).Get, method: http.MethodGet, empty: true,
			status: http.StatusOK, wantBody: `{"tabs":[],"activeTabId":""}`, wantCalls: []string{"Get"},
		},
		{
			// A resposta do PUT é a bancada que o serviço devolve, e não a que
			// chegou no corpo.
			name: "gravar", serve: (*Handler).Update, method: http.MethodPut, body: wsBody,
			status: http.StatusOK, wantBody: savedJSON, wantCalls: []string{"Save [draft:1] ativa=draft:1"},
		},

		// As falhas do serviço: o status é o do tipo, a mensagem é a da causa.
		{
			name: "buscar com falha do banco", serve: (*Handler).Get, method: http.MethodGet,
			errs:   map[string]error{"Get": apperr.Fail(apperr.Internal, errors.New("buscar bancada: disco cheio"))},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Get"},
		},
		{
			name: "gravar com falha sem tipo", serve: (*Handler).Update, method: http.MethodPut, body: wsBody,
			errs:   map[string]error{"Save": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Save [draft:1] ativa=draft:1"},
		},

		// O corpo que não se lê é recusado aqui, e o serviço não é chamado.
		{
			name: "gravar com corpo malformado", serve: (*Handler).Update, method: http.MethodPut, body: `{"tabs":`,
			status: http.StatusBadRequest, wantBody: `{"error":"corpo inválido: unexpected EOF"}`,
		},
		{
			// A leitura é estrita também dentro de cada aba: o rascunho é uma
			// requisição, e campo que ela não tem é recusado.
			name: "gravar com campo desconhecido numa aba", serve: (*Handler).Update, method: http.MethodPut, body: `{"tabs":[{"id":"draft:1","draft":{"nome":"n"}}]}`,
			status: http.StatusBadRequest, wantBody: `{"error":"corpo inválido: json: unknown field \"nome\""}`,
		},
		{
			name: "gravar com corpo grande demais", serve: (*Handler).Update, method: http.MethodPut, body: oversized,
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"o corpo passa do limite de 5 MiB"}`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeWorkspaceService{errs: c.errs, empty: c.empty}
			var log bytes.Buffer
			h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

			rec := httptest.NewRecorder()
			w := &singleWriter{ResponseWriter: rec}
			c.serve(h, w, httptest.NewRequest(c.method, "/", strings.NewReader(c.body)))

			if rec.Code != c.status {
				t.Errorf("status = %d, quer %d", rec.Code, c.status)
			}
			if w.writes != 1 {
				t.Errorf("o status foi escrito %d vezes, quer 1", w.writes)
			}
			if got := strings.TrimSuffix(rec.Body.String(), "\n"); got != c.wantBody {
				t.Errorf("corpo = %s\nquer   %s", got, c.wantBody)
			}
			// A resposta com corpo é JSON; a sem corpo não diz tipo nenhum.
			contentType := ""
			if c.wantBody != "" {
				contentType = "application/json; charset=utf-8"
			}
			if got := rec.Header().Get("Content-Type"); got != contentType {
				t.Errorf("Content-Type = %q, quer %q", got, contentType)
			}
			if !slices.Equal(svc.calls, c.wantCalls) {
				t.Errorf("o serviço recebeu %q, quer %q", svc.calls, c.wantCalls)
			}
			// Só a falha do servidor vai para o log, e uma vez.
			wantLogs := 0
			if c.status == http.StatusInternalServerError {
				wantLogs = 1
			}
			if got := strings.Count(log.String(), "\n"); got != wantLogs {
				t.Errorf("%d registros no log, quer %d:\n%s", got, wantLogs, log.String())
			}
		})
	}
}
