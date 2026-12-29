package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

func TestWriteJSON(t *testing.T) {
	cases := []struct {
		name   string
		status int
		value  any
		body   string
	}{
		{"objeto", http.StatusCreated, map[string]string{"id": "1"}, "{\"id\":\"1\"}\n"},
		{"lista vazia", http.StatusOK, []string{}, "[]\n"},
		{"lista nula com tipo", http.StatusOK, []string(nil), "null\n"},
		{"texto com HTML", http.StatusOK, "<b>&</b>", "\"\\u003cb\\u003e\\u0026\\u003c/b\\u003e\"\n"},
		{"sem valor", http.StatusNoContent, nil, ""},
		{"sem valor num erro", http.StatusForbidden, nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			WriteJSON(rec, c.status, c.value)
			if rec.Code != c.status {
				t.Errorf("status = %d, quer %d", rec.Code, c.status)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q", got)
			}
			if got := rec.Body.String(); got != c.body {
				t.Errorf("corpo = %q, quer %q", got, c.body)
			}
		})
	}
}

func TestWriteJSONUnserializable(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteJSON(rec, http.StatusOK, map[string]any{"canal": make(chan int)})
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("resposta = %d %q, quer 200 sem corpo", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
}

type failingWriter struct {
	header http.Header
	status int
}

func (f *failingWriter) Header() http.Header       { return f.header }
func (f *failingWriter) WriteHeader(status int)    { f.status = status }
func (f *failingWriter) Write([]byte) (int, error) { return 0, errors.New("conexão fechada") }

func TestWriteJSONClosedConnection(t *testing.T) {
	w := &failingWriter{header: http.Header{}}
	WriteJSON(w, http.StatusCreated, map[string]string{"id": "1"})
	if w.status != http.StatusCreated {
		t.Errorf("status = %d, quer 201", w.status)
	}
}

func TestLocalizeResponse(t *testing.T) {
	for _, l := range locales {
		rec := httptest.NewRecorder()
		if got := LocalizeResponse(rec, newRequest(http.MethodGet, "", l)); got != l {
			t.Errorf("em %s devolveu %q", l, got)
		}
		if got := rec.Header().Get("Content-Language"); got != string(l) {
			t.Errorf("em %s: Content-Language = %q", l, got)
		}
		if got := rec.Header().Values("Vary"); len(got) != 1 || got[0] != "Accept-Language" {
			t.Errorf("em %s: Vary = %q, quer só Accept-Language", l, got)
		}
		if rec.Body.Len() != 0 || rec.Flushed {
			t.Errorf("em %s: escreveu a resposta (%q)", l, rec.Body.String())
		}
	}

	rec := httptest.NewRecorder()
	rec.Header().Add("Vary", "Origin")
	if got := LocalizeResponse(rec, nil); got != i18n.PtBR {
		t.Errorf("sem pedido devolveu %q, quer pt-BR", got)
	}
	if got := rec.Header().Get("Content-Language"); got != string(i18n.PtBR) {
		t.Errorf("sem pedido: Content-Language = %q", got)
	}
	if got := rec.Header().Values("Vary"); len(got) != 2 || got[0] != "Origin" || got[1] != "Accept-Language" {
		t.Errorf("Vary = %q, quer Origin e Accept-Language", got)
	}
}

func errorBodyFromMap(t *testing.T, msg string) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := json.NewEncoder(&b).Encode(map[string]string{"error": msg}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestWriteLocalizedErrorExactBytes(t *testing.T) {
	messages := []string{
		"buscar coleção: não encontrado",
		`corpo inválido: json: unknown field "outro"`,
		"<script>alert(1)</script> & cia",
		"duas\nlinhas\te um tab",
		"emoji 😀 e separador \u2028 de linha",
		"byte inválido \xff no meio",
		`barra \ invertida`,
		"",
	}
	for _, msg := range messages {
		rec := httptest.NewRecorder()
		WriteLocalizedError(rec, nil, http.StatusBadRequest, errors.New(msg))
		if want := errorBodyFromMap(t, msg); !bytes.Equal(rec.Body.Bytes(), want) {
			t.Errorf("mensagem %q:\n   %q\nquer %q", msg, rec.Body.Bytes(), want)
		}
	}

	rec := httptest.NewRecorder()
	WriteLocalizedError(rec, nil, http.StatusNotFound, errors.New("buscar coleção: não encontrado"))
	if got, want := rec.Body.String(), "{\"error\":\"buscar coleção: não encontrado\"}\n"; got != want {
		t.Errorf("corpo = %q, quer %q", got, want)
	}
}

func TestWriteLocalizedErrorInRequestLocale(t *testing.T) {
	err := i18n.Errorf("corpo inválido: %w", io.ErrUnexpectedEOF)
	texts := map[i18n.Locale]string{
		// A causa vem de fora do i18n e fica em inglês nos três.
		i18n.PtBR: "corpo inválido: unexpected EOF",
		i18n.En:   "invalid body: unexpected EOF",
		i18n.Es:   "cuerpo no válido: unexpected EOF",
	}
	for _, l := range locales {
		rec := httptest.NewRecorder()
		WriteLocalizedError(rec, newRequest(http.MethodPost, "", l), http.StatusBadRequest, err)
		if got := responseError(t, rec, http.StatusBadRequest, l); got != texts[l] {
			t.Errorf("em %s = %q, quer %q", l, got, texts[l])
		}
	}

	rec := httptest.NewRecorder()
	WriteLocalizedError(rec, nil, http.StatusTeapot, err)
	if got := responseError(t, rec, http.StatusTeapot, i18n.PtBR); got != texts[i18n.PtBR] {
		t.Errorf("sem pedido = %q, quer %q", got, texts[i18n.PtBR])
	}

	rec = httptest.NewRecorder()
	WriteLocalizedError(rec, httptest.NewRequest(http.MethodGet, "/", nil), http.StatusBadRequest, err)
	if got := responseError(t, rec, http.StatusBadRequest, i18n.PtBR); got != texts[i18n.PtBR] {
		t.Errorf("pedido sem idioma = %q, quer %q", got, texts[i18n.PtBR])
	}
}

func TestWriteLocalizedErrorPreservesVary(t *testing.T) {
	rec := httptest.NewRecorder()
	rec.Header().Add("Vary", "Origin")
	WriteLocalizedError(rec, nil, http.StatusUnauthorized, errors.New("x"))
	if got := rec.Header().Values("Vary"); len(got) != 2 || got[0] != "Origin" || got[1] != "Accept-Language" {
		t.Errorf("Vary = %q, quer Origin e Accept-Language", got)
	}
}
