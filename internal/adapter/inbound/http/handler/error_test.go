package handler

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
)

var statusByKind = map[apperr.Kind]int{
	apperr.Internal:        http.StatusInternalServerError,
	apperr.InvalidInput:    http.StatusBadRequest,
	apperr.Forbidden:       http.StatusForbidden,
	apperr.NotFound:        http.StatusNotFound,
	apperr.Conflict:        http.StatusConflict,
	apperr.TooLarge:        http.StatusRequestEntityTooLarge,
	apperr.Unprocessable:   http.StatusUnprocessableEntity,
	apperr.TooManyRequests: http.StatusTooManyRequests,
	apperr.NotImplemented:  http.StatusNotImplemented,
	apperr.ExternalFailure: http.StatusBadGateway,
	apperr.Unavailable:     http.StatusServiceUnavailable,
}

func TestStatusFor(t *testing.T) {
	t.Parallel()

	if len(statusByKind) != 11 {
		t.Fatalf("table has %d kinds, want 11", len(statusByKind))
	}
	for kind, want := range statusByKind {
		if got := StatusFor(kind); got != want {
			t.Errorf("StatusFor(%d) = %d, want %d", kind, got, want)
		}
	}
	for _, unknown := range []apperr.Kind{-1, 11, 99} {
		if got := StatusFor(unknown); got != http.StatusInternalServerError {
			t.Errorf("StatusFor(%d) = %d, want 500", unknown, got)
		}
	}
}

func TestFailTranslatesKindAndLogsOnly500(t *testing.T) {
	t.Parallel()

	cause := errors.New("o nome da coleção é obrigatório")
	for kind, status := range statusByKind {
		var g logRecorder
		rec := httptest.NewRecorder()
		Fail(rec, newRequest(http.MethodPost, "", i18n.PtBR), slog.New(&g), apperr.Fail(kind, cause))
		wantMsg := cause.Error()
		wantLogs := 0
		if status == http.StatusInternalServerError {
			wantMsg = "erro interno do servidor"
			wantLogs = 1
		}
		if got := responseError(t, rec, status, i18n.PtBR); got != wantMsg {
			t.Errorf("kind %d: message = %q, want %q", kind, got, wantMsg)
		}
		if got := len(g.all()); got != wantLogs {
			t.Errorf("kind %d (status %d): %d log records, want %d", kind, status, got, wantLogs)
		}
	}
}

func TestFailSanitizes500AndLogsFullCause(t *testing.T) {
	t.Parallel()

	diskErr := errors.New("SQLITE_FULL: database or disk is full")
	cases := []struct {
		name      string
		err       error
		wantLog   string
		locale    i18n.Locale
		wantReply string
	}{
		{
			name:      "repository error sanitized in pt-BR",
			err:       apperr.FromRepository(diskErr, i18n.New("buscar coleção")),
			wantLog:   "buscar coleção: SQLITE_FULL: database or disk is full",
			locale:    i18n.PtBR,
			wantReply: "erro interno do servidor",
		},
		{
			name:      "unclassified error sanitized in en",
			err:       fmt.Errorf("montar a resposta: %w", diskErr),
			wantLog:   "montar a resposta: SQLITE_FULL: database or disk is full",
			locale:    i18n.En,
			wantReply: "internal server error",
		},
		{
			name:      "explicit internal error sanitized in es",
			err:       apperr.Fail(apperr.Internal, diskErr),
			wantLog:   "SQLITE_FULL: database or disk is full",
			locale:    i18n.Es,
			wantReply: "error interno del servidor",
		},
		{
			name:      "wrapped internal error keeps full chain in log only",
			err:       fmt.Errorf("preparar a execução: %w", apperr.Fail(apperr.Internal, diskErr)),
			wantLog:   "preparar a execução: SQLITE_FULL: database or disk is full",
			locale:    i18n.PtBR,
			wantReply: "erro interno do servidor",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var g logRecorder
			log := slog.New(&g)
			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/colecoes/{id}", func(w http.ResponseWriter, r *http.Request) {
				r = r.WithContext(i18n.WithLocale(r.Context(), tc.locale))
				Fail(w, r, log, tc.err)
			})
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/colecoes/secret-in-path", nil))

			got := responseError(t, rec, http.StatusInternalServerError, tc.locale)
			if got != tc.wantReply {
				t.Errorf("response = %q, want %q", got, tc.wantReply)
			}
			if strings.Contains(got, "SQLITE_FULL") {
				t.Errorf("internal SQL error leaked in HTTP response: %q", got)
			}
			logs := g.all()
			if len(logs) != 1 {
				t.Fatalf("got %d log records, want 1", len(logs))
			}
			if logs[0].Level != slog.LevelError || logs[0].Message != "falha ao atender o pedido" {
				t.Errorf("record = %s %q", logs[0].Level, logs[0].Message)
			}
			fields := fieldsOf(logs[0])
			if fields["route"] != "GET /api/colecoes/{id}" {
				t.Errorf("route = %v", fields["route"])
			}
			if loggedErr, ok := fields["error"].(error); !ok || !errors.Is(loggedErr, diskErr) || loggedErr.Error() != tc.wantLog {
				t.Errorf("logged error = %v, want %q", fields["error"], tc.wantLog)
			}
		})
	}
}

func TestFailWithWrappedNon500Error(t *testing.T) {
	t.Parallel()

	var g logRecorder
	notFound := apperr.FromRepository(shared.ErrNotFound, i18n.New("buscar coleção"))
	rec := httptest.NewRecorder()
	Fail(rec, newRequest(http.MethodGet, "", i18n.PtBR), slog.New(&g), fmt.Errorf("preparar a execução: %w", notFound))
	if got := responseError(t, rec, http.StatusNotFound, i18n.PtBR); got != "buscar coleção: não encontrado" {
		t.Errorf("message = %q", got)
	}
	if n := len(g.all()); n != 0 {
		t.Errorf("404 should not be logged (got %d records)", n)
	}

	rec = httptest.NewRecorder()
	Fail(rec, newRequest(http.MethodGet, "", i18n.PtBR), slog.New(&g), apperr.Fail(apperr.Forbidden, notFound))
	if got := responseError(t, rec, http.StatusForbidden, i18n.PtBR); got != "buscar coleção: não encontrado" {
		t.Errorf("wrapped kind override: message = %q", got)
	}
}

func TestFailLocalizesNon500Errors(t *testing.T) {
	t.Parallel()

	denial := apperr.ValidateVariablePatch(nil, false)
	texts := map[i18n.Locale]string{
		i18n.PtBR: "informe ao menos uma variável",
		i18n.En:   "provide at least one variable",
		i18n.Es:   "indica al menos una variable",
	}
	for _, l := range locales {
		rec := httptest.NewRecorder()
		Fail(rec, newRequest(http.MethodPatch, "", l), slog.New(slog.DiscardHandler), denial)
		if got := responseError(t, rec, http.StatusBadRequest, l); got != texts[l] {
			t.Errorf("in %s = %q, want %q", l, got, texts[l])
		}
	}
}

func TestFailNilLoggerAndNilRequest(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	Fail(rec, nil, nil, errors.New("internal details"))
	if got := responseError(t, rec, http.StatusInternalServerError, i18n.PtBR); got != "erro interno do servidor" {
		t.Errorf("message = %q, want generic internal error", got)
	}

	var g logRecorder
	rec = httptest.NewRecorder()
	Fail(rec, nil, slog.New(&g), errors.New("internal details"))
	if logs := g.all(); len(logs) != 1 || fieldsOf(logs[0])["route"] != "" {
		t.Errorf("nil request log = %+v", logs)
	}
}

func TestFailServiceConflictErrors(t *testing.T) {
	t.Parallel()

	for _, err := range []error{
		service.ErrServiceLimit,
		service.ErrServiceConflict,
		mock.ErrMockConflict,
		fmt.Errorf("importar coleção: %w", service.ErrServiceLimit),
	} {
		var g logRecorder
		rec := httptest.NewRecorder()
		Fail(rec, newRequest(http.MethodPost, "", i18n.PtBR), slog.New(&g), apperr.FromRepository(err, i18n.New("importar coleção")))
		if got := responseError(t, rec, http.StatusConflict, i18n.PtBR); got != err.Error() {
			t.Errorf("%v: message = %q", err, got)
		}
		if n := len(g.all()); n != 0 {
			t.Errorf("%v: 409 should not be logged (got %d records)", err, n)
		}
	}

	rec := httptest.NewRecorder()
	Fail(rec, newRequest(http.MethodPost, "", i18n.En), slog.New(slog.DiscardHandler),
		apperr.FromRepository(service.ErrServiceConflict, i18n.New("importar coleção")))
	if got := responseError(t, rec, http.StatusConflict, i18n.En); !strings.Contains(got, "already belongs to another service") {
		t.Errorf("409 in en = %q", got)
	}

	rec = httptest.NewRecorder()
	Fail(rec, newRequest(http.MethodPost, "", i18n.En), slog.New(slog.DiscardHandler),
		apperr.FromRepository(mock.ErrMockConflict, i18n.New("criar mock")))
	if got := responseError(t, rec, http.StatusConflict, i18n.En); !strings.Contains(got, "a mock with this name already exists") {
		t.Errorf("409 mock in en = %q", got)
	}
}
