package file

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

const fileJSON = `{"id":"a1","name":"dados.bin","size":4,"contentType":"application/pdf","createdAt":""}`

type fakeService struct {
	errs     map[string]error
	calls    []string
	contexts []context.Context
	content  io.Reader
	empty    bool
}

func (s *fakeService) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	s.calls = append(s.calls, call)
	s.contexts = append(s.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return s.errs[method]
}

func sampleFile() *environment.UploadedFile {
	return &environment.UploadedFile{ID: "a1", Name: "dados.bin", Size: 4, ContentType: "application/pdf"}
}

func (s *fakeService) Save(ctx context.Context, name, contentType string, content io.Reader) (*environment.UploadedFile, error) {
	s.content = content
	data, err := io.ReadAll(content)
	if err != nil {
		return nil, err
	}
	if err := s.record(ctx, "Save %q %q %d bytes: %q", name, contentType, len(data), data[:min(len(data), 8)]); err != nil {
		return nil, err
	}
	return sampleFile(), nil
}

func (s *fakeService) Get(ctx context.Context, id string) (*environment.UploadedFile, error) {
	if err := s.record(ctx, "Get %s", id); err != nil {
		return nil, err
	}
	if s.empty {
		return &environment.UploadedFile{}, nil
	}
	return sampleFile(), nil
}

// singleResponse garante que o handler escreva o status exatamente uma vez.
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

// Unwrap permite que http.ResponseController alcance Flush e SetWriteDeadline.
func (s *singleResponse) Unwrap() http.ResponseWriter { return s.ResponseWriter }

type upload struct {
	body        []byte
	contentType string
}

func multipartWith(t *testing.T, field, name, contentType string, content []byte) upload {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field, name))
	if contentType != "" {
		hdr.Set("Content-Type", contentType)
	}
	part, err := w.CreatePart(hdr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return upload{body: buf.Bytes(), contentType: w.FormDataContentType()}
}

func multipartOfSize(t *testing.T, total int) (upload, int) {
	t.Helper()
	const name = "limite.bin"
	overhead := len(multipartWith(t, "file", name, "", nil).body)
	u := multipartWith(t, "file", name, "", make([]byte, total-overhead))
	if len(u.body) != total {
		t.Fatalf("o envio saiu com %d bytes, quer %d", len(u.body), total)
	}
	return u, total - overhead
}

// Redireciona o diretório temporário para isolar arquivos multipart-* gerados pelo teste.
func testTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, envVar := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(envVar, dir)
	}
	return dir
}

func dirEntries(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names
}

func TestRoutes(t *testing.T) {
	failErr := func(kind apperr.Kind, text string) error { return apperr.Fail(kind, errors.New(text)) }
	pdf := multipartWith(t, "file", "dados.bin", "application/pdf", []byte("%PDF"))
	medium := multipartWith(t, "file", "medio.bin", "", bytes.Repeat([]byte{'m'}, handler.MaxRequestBody+1))
	large := multipartWith(t, "file", "grande.bin", "", make([]byte, handler.MaxUploadBody))
	atLimit, bytesAtLimit := multipartOfSize(t, handler.MaxUploadBody)
	overLimit, _ := multipartOfSize(t, handler.MaxUploadBody+1)
	wrongField := multipartWith(t, "arquivo", "fora.bin", "", make([]byte, shared.MaxFileBytes+1))
	noBoundary := upload{body: pdf.body, contentType: "multipart/form-data"}

	cases := []struct {
		name   string
		handle func(*Handler, http.ResponseWriter, *http.Request)
		method string
		id     string
		upload upload
		onDisk bool
		empty  bool
		errs   map[string]error

		status    int
		wantBody  string
		wantCalls []string
	}{
		{
			name: "enviar", handle: (*Handler).Upload, method: http.MethodPost, upload: pdf,
			status: http.StatusCreated, wantBody: fileJSON, wantCalls: []string{`Save "dados.bin" "application/pdf" 4 bytes: "%PDF"`},
		},
		{
			name: "enviar sem o tipo da parte", handle: (*Handler).Upload, method: http.MethodPost,
			upload: multipartWith(t, "file", "nota.txt", "", []byte("oi")),
			status: http.StatusCreated, wantBody: fileJSON, wantCalls: []string{`Save "nota.txt" "" 2 bytes: "oi"`},
		},
		{
			name: "enviar um arquivo maior que o teto do JSON comum", handle: (*Handler).Upload, method: http.MethodPost, upload: medium,
			status: http.StatusCreated, wantBody: fileJSON, wantCalls: []string{fmt.Sprintf(`Save "medio.bin" "" %d bytes: "mmmmmmmm"`, handler.MaxRequestBody+1)},
		},
		{
			name: "enviar um corpo do tamanho exato do teto", handle: (*Handler).Upload, method: http.MethodPost, upload: atLimit, onDisk: true,
			status: http.StatusCreated, wantBody: fileJSON, wantCalls: []string{fmt.Sprintf(`Save "limite.bin" "" %d bytes: "\x00\x00\x00\x00\x00\x00\x00\x00"`, bytesAtLimit)},
		},
		{
			name: "buscar", handle: (*Handler).Get, method: http.MethodGet, id: "a1",
			status: http.StatusOK, wantBody: fileJSON, wantCalls: []string{"Get a1"},
		},
		{
			name: "buscar um arquivo com tudo vazio", handle: (*Handler).Get, method: http.MethodGet, id: "a1", empty: true,
			status: http.StatusOK, wantBody: `{"id":"","name":"","size":0,"contentType":"","createdAt":""}`, wantCalls: []string{"Get a1"},
		},

		{
			name: "enviar um arquivo que passa do teto dele", handle: (*Handler).Upload, method: http.MethodPost, upload: pdf,
			errs:   map[string]error{"Save": failErr(apperr.TooLarge, "o arquivo passa de 32 MiB")},
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"o arquivo passa de 32 MiB"}`, wantCalls: []string{`Save "dados.bin" "application/pdf" 4 bytes: "%PDF"`},
		},
		{
			name: "enviar um arquivo que foi para o disco e passa do teto dele", handle: (*Handler).Upload, method: http.MethodPost, upload: atLimit, onDisk: true,
			errs:      map[string]error{"Save": failErr(apperr.TooLarge, "o arquivo passa de 32 MiB")},
			status:    http.StatusRequestEntityTooLarge,
			wantBody:  `{"error":"o arquivo passa de 32 MiB"}`,
			wantCalls: []string{fmt.Sprintf(`Save "limite.bin" "" %d bytes: "\x00\x00\x00\x00\x00\x00\x00\x00"`, bytesAtLimit)},
		},
		{
			name: "enviar com falha do banco", handle: (*Handler).Upload, method: http.MethodPost, upload: pdf,
			errs:   map[string]error{"Save": failErr(apperr.Internal, "salvar arquivo: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{`Save "dados.bin" "application/pdf" 4 bytes: "%PDF"`},
		},
		{
			name: "enviar com um erro que ninguém classificou", handle: (*Handler).Upload, method: http.MethodPost, upload: pdf,
			errs:   map[string]error{"Save": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{`Save "dados.bin" "application/pdf" 4 bytes: "%PDF"`},
		},
		{
			name: "buscar o que não existe", handle: (*Handler).Get, method: http.MethodGet, id: "nada",
			errs:   map[string]error{"Get": failErr(apperr.NotFound, "buscar arquivo: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar arquivo: não encontrado"}`, wantCalls: []string{"Get nada"},
		},
		{
			name: "buscar com falha do banco", handle: (*Handler).Get, method: http.MethodGet, id: "a1",
			errs:   map[string]error{"Get": failErr(apperr.Internal, "buscar arquivo: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Get a1"},
		},

		{
			name: "enviar o que não é multipart", handle: (*Handler).Upload, method: http.MethodPost,
			upload: upload{body: []byte(`{}`), contentType: "application/json"},
			status: http.StatusBadRequest, wantBody: `{"error":"envie o arquivo no campo \"file\": request Content-Type isn't multipart/form-data"}`,
		},
		{
			name: "enviar sem corpo", handle: (*Handler).Upload, method: http.MethodPost,
			status: http.StatusBadRequest, wantBody: `{"error":"envie o arquivo no campo \"file\": request Content-Type isn't multipart/form-data"}`,
		},
		{
			name: "enviar o arquivo em outro campo", handle: (*Handler).Upload, method: http.MethodPost,
			upload: multipartWith(t, "arquivo", "dados.bin", "application/pdf", []byte("%PDF")),
			status: http.StatusBadRequest, wantBody: `{"error":"envie o arquivo no campo \"file\": http: no such file"}`,
		},
		{
			name: "enviar um arquivo grande em outro campo", handle: (*Handler).Upload, method: http.MethodPost, upload: wrongField,
			status: http.StatusBadRequest, wantBody: `{"error":"envie o arquivo no campo \"file\": http: no such file"}`,
		},
		{
			name: "enviar um multipart sem a fronteira", handle: (*Handler).Upload, method: http.MethodPost, upload: noBoundary,
			status: http.StatusBadRequest, wantBody: `{"error":"envie o arquivo no campo \"file\": no multipart boundary param in Content-Type"}`,
		},
		{
			name: "enviar um corpo grande demais", handle: (*Handler).Upload, method: http.MethodPost, upload: large,
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"o envio passa do limite de 33 MiB"}`,
		},
		{
			name: "enviar um corpo um byte além do teto", handle: (*Handler).Upload, method: http.MethodPost, upload: overLimit,
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"o envio passa do limite de 33 MiB"}`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tmpDir := testTempDir(t)
			svc := &fakeService{errs: c.errs, empty: c.empty}
			var log bytes.Buffer
			h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

			r := httptest.NewRequest(c.method, "/", bytes.NewReader(c.upload.body))
			r.SetPathValue("id", c.id)
			if c.upload.contentType != "" {
				r.Header.Set("Content-Type", c.upload.contentType)
			}
			rr := httptest.NewRecorder()
			w := &singleResponse{ResponseWriter: rr}
			c.handle(h, w, r)
			// Garante que temporários em disco do multipart foram apagados e fechados.
			if left := dirEntries(t, tmpDir); len(left) != 0 {
				t.Errorf("o handler deixou no diretório temporário: %q", left)
			}
			opened, onDisk := svc.content.(*os.File)
			if onDisk != c.onDisk {
				t.Errorf("o serviço leu de um arquivo em disco: %v, quer %v", onDisk, c.onDisk)
			}
			if onDisk {
				if _, err := opened.Read(make([]byte, 1)); !errors.Is(err, os.ErrClosed) {
					t.Errorf("o arquivo do envio continuou aberto depois do handler (ler dele: %v)", err)
				}
				if dir := filepath.Dir(opened.Name()); dir != tmpDir {
					t.Errorf("o temporário do envio foi criado em %s, e não no diretório do teste (%s)", dir, tmpDir)
				}
			}

			if rr.Code != c.status {
				t.Errorf("status = %d, quer %d", rr.Code, c.status)
			}
			if w.count != 1 {
				t.Errorf("o status foi escrito %d vezes, quer 1", w.count)
			}
			if got := strings.TrimSuffix(rr.Body.String(), "\n"); got != c.wantBody {
				t.Errorf("corpo = %s\nquer   %s", got, c.wantBody)
			}
			if got := rr.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q", got)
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

func TestRejectedUploadUsesRequestLocale(t *testing.T) {
	cases := map[i18n.Locale]string{
		i18n.En: `{"error":"send the file in the \"file\" field: request Content-Type isn't multipart/form-data"}`,
		i18n.Es: `{"error":"envía el archivo en el campo \"file\": request Content-Type isn't multipart/form-data"}`,
	}
	for locale, want := range cases {
		t.Run(string(locale), func(t *testing.T) {
			svc := &fakeService{}
			h := NewHandler(svc, slog.New(slog.DiscardHandler))
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{}`))
			rr := httptest.NewRecorder()
			h.Upload(rr, r.WithContext(i18n.WithLocale(r.Context(), locale)))
			if got := strings.TrimSuffix(rr.Body.String(), "\n"); rr.Code != http.StatusBadRequest || got != want {
				t.Errorf("resposta = %d %s\nquer 400 %s", rr.Code, got, want)
			}
			if got := rr.Header().Get("Content-Language"); got != string(locale) {
				t.Errorf("Content-Language = %q, quer %q", got, locale)
			}
			if len(svc.calls) != 0 {
				t.Errorf("recusado, e o serviço foi chamado: %q", svc.calls)
			}
		})
	}
}
