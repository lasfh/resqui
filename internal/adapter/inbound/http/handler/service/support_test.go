package service

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/lasfh/resqui/internal/application/apperr"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type recorder struct {
	errs  map[string]error
	calls []string
}

func (a *recorder) record(format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	a.calls = append(a.calls, call)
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

// Unwrap permite que http.ResponseController alcance Flush e prazos de escrita do SSEStream.
func (u *singleWriter) Unwrap() http.ResponseWriter { return u.ResponseWriter }

func appErr(kind apperr.Kind, text string) error { return apperr.Fail(kind, errors.New(text)) }

func newTestHandler(a *recorder, console *fakeConsoleService, log *bytes.Buffer) *Handler {
	if console == nil {
		console = &fakeConsoleService{}
	}
	console.recorder = a
	return NewHandler(&fakeContainerService{recorder: a}, console, slog.New(slog.NewTextHandler(log, nil)), nil, 0)
}
