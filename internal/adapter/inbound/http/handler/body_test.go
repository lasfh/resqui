package handler

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type testBody struct {
	Name string `json:"nome"`
}

func decodeAndWrite(w http.ResponseWriter, r *http.Request) {
	var c testBody
	if err := Decode(w, r, &c); err != nil {
		WriteInvalidBody(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, c)
}

func TestDecodeAndWriteInvalidBody(t *testing.T) {
	rec := httptest.NewRecorder()
	decodeAndWrite(rec, newRequest(http.MethodPost, `{"nome":"ana"}`, i18n.PtBR))
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"nome\":\"ana\"}\n" {
		t.Fatalf("corpo bom = %d %q", rec.Code, rec.Body.String())
	}

	oversized := `{"nome":"` + strings.Repeat("a", MaxRequestBody) + `"}`
	cases := []struct {
		name   string
		body   string
		status int
		texts  map[i18n.Locale]string
	}{
		{
			"malformado", `{"nome":`, http.StatusBadRequest,
			map[i18n.Locale]string{
				// A causa vem do encoding/json e fica em inglês nas três.
				i18n.PtBR: "corpo inválido: unexpected EOF",
				i18n.En:   "invalid body: unexpected EOF",
				i18n.Es:   "cuerpo no válido: unexpected EOF",
			},
		},
		{
			"vazio", ``, http.StatusBadRequest,
			map[i18n.Locale]string{
				i18n.PtBR: "corpo inválido: EOF",
				i18n.En:   "invalid body: EOF",
				i18n.Es:   "cuerpo no válido: EOF",
			},
		},
		{
			"campo desconhecido", `{"outro":1}`, http.StatusBadRequest,
			map[i18n.Locale]string{
				i18n.PtBR: `corpo inválido: json: unknown field "outro"`,
				i18n.En:   `invalid body: json: unknown field "outro"`,
				i18n.Es:   `cuerpo no válido: json: unknown field "outro"`,
			},
		},
		{
			"grande demais", oversized, http.StatusRequestEntityTooLarge,
			map[i18n.Locale]string{
				i18n.PtBR: "o corpo passa do limite de 5 MiB",
				i18n.En:   "the body exceeds the 5 MiB limit",
				i18n.Es:   "el cuerpo supera el límite de 5 MiB",
			},
		},
	}
	for _, c := range cases {
		for _, l := range locales {
			t.Run(c.name+"/"+string(l), func(t *testing.T) {
				rec := httptest.NewRecorder()
				decodeAndWrite(rec, newRequest(http.MethodPost, c.body, l))
				if got := responseError(t, rec, c.status, l); got != c.texts[l] {
					t.Errorf("erro = %q, quer %q", got, c.texts[l])
				}
			})
		}
	}
}

func TestDecodeLimitCustomLimit(t *testing.T) {
	const limit = 1 << 20
	var c testBody
	fits := `{"nome":"` + strings.Repeat("a", limit-20) + `"}`
	if err := DecodeLimit(httptest.NewRecorder(), newRequest(http.MethodPost, fits, i18n.PtBR), &c, limit); err != nil {
		t.Fatalf("corpo dentro do teto: %v", err)
	}

	rec := httptest.NewRecorder()
	r := newRequest(http.MethodPost, `{"nome":"`+strings.Repeat("a", limit)+`"}`, i18n.PtBR)
	err := DecodeLimit(rec, r, &c, limit)
	var maxBytesErr *http.MaxBytesError
	if !errors.As(err, &maxBytesErr) || maxBytesErr.Limit != limit {
		t.Fatalf("erro = %v, quer o limite de %d bytes", err, limit)
	}
	WriteInvalidBody(rec, r, err)
	if got := responseError(t, rec, http.StatusRequestEntityTooLarge, i18n.PtBR); got != "o corpo passa do limite de 1 MiB" {
		t.Errorf("erro = %q", got)
	}
}

func TestWriteTooLarge(t *testing.T) {
	var maxBytesErr error = &http.MaxBytesError{Limit: 64 << 20}
	for _, c := range []struct {
		kind BodyLimitKind
		want string
	}{
		{BodyLimitExceeded, "o corpo passa do limite de 64 MiB"},
		{UploadLimitExceeded, "o envio passa do limite de 64 MiB"},
		{FileLimitExceeded, "o arquivo passa do limite de 64 MiB"},
	} {
		// r nil cai em pt-BR.
		rec := httptest.NewRecorder()
		if !WriteTooLarge(rec, nil, maxBytesErr, c.kind) {
			t.Fatalf("WriteTooLarge(%d) não respondeu", c.kind)
		}
		if got := responseError(t, rec, http.StatusRequestEntityTooLarge, i18n.PtBR); got != c.want {
			t.Errorf("WriteTooLarge(%d) = %q, quer %q", c.kind, got, c.want)
		}
	}

	rec := httptest.NewRecorder()
	if !WriteTooLarge(rec, nil, fmt.Errorf("ler o envio: %w", maxBytesErr), UploadLimitExceeded) {
		t.Error("o limite embrulhado não foi reconhecido")
	}

	for _, err := range []error{nil, io.ErrUnexpectedEOF} {
		rec := httptest.NewRecorder()
		if WriteTooLarge(rec, nil, err, BodyLimitExceeded) {
			t.Errorf("respondeu a %v, que não é limite", err)
		}
		if rec.Body.Len() != 0 || len(rec.Header()) != 0 {
			t.Errorf("escreveu na resposta sem responder: %v %q", rec.Header(), rec.Body.String())
		}
	}

	rec = httptest.NewRecorder()
	WriteInvalidBody(rec, nil, io.ErrUnexpectedEOF)
	if got := responseError(t, rec, http.StatusBadRequest, i18n.PtBR); got != "corpo inválido: unexpected EOF" {
		t.Errorf("WriteInvalidBody sem pedido = %q", got)
	}
}

func TestBodyLimitMessagesLocalized(t *testing.T) {
	want := map[BodyLimitKind]map[i18n.Locale]string{
		BodyLimitExceeded:   {i18n.PtBR: "o corpo passa do limite de 5 MiB", i18n.En: "the body exceeds the 5 MiB limit", i18n.Es: "el cuerpo supera el límite de 5 MiB"},
		UploadLimitExceeded: {i18n.PtBR: "o envio passa do limite de 5 MiB", i18n.En: "the upload exceeds the 5 MiB limit", i18n.Es: "el envío supera el límite de 5 MiB"},
		FileLimitExceeded:   {i18n.PtBR: "o arquivo passa do limite de 5 MiB", i18n.En: "the file exceeds the 5 MiB limit", i18n.Es: "el archivo supera el límite de 5 MiB"},
	}
	for kind, texts := range want {
		for l, text := range texts {
			if got := i18n.Localize(kind.toError(5), l); got != text {
				t.Errorf("%d em %s = %q, quer %q", kind, l, got, text)
			}
		}
	}
}

type testOptions struct {
	Timeout int  `json:"timeout"`
	Follow  bool `json:"seguir"`
}

type testRecord struct {
	ID      string      `json:"id"`
	Name    string      `json:"name"`
	List    []string    `json:"lista"`
	Options testOptions `json:"options"`
}

// DecodeJSONFields retorna apenas chaves de topo (subobjetos não entram).
func TestDecodeJSONFieldsReturnsTopKeys(t *testing.T) {
	var reg testRecord
	present, err := DecodeJSONFields(httptest.NewRecorder(),
		newRequest(http.MethodPut, `{"NAME":"novo","lista":null,"options":{"timeout":7}}`, i18n.PtBR), &reg)
	if err != nil {
		t.Fatal(err)
	}
	if reg.Name != "novo" || reg.List != nil || reg.Options.Timeout != 7 {
		t.Errorf("valor lido = %+v", reg)
	}
	if len(present) != 3 || !present["NAME"] || !present["lista"] || !present["options"] {
		t.Errorf("presentes = %v, quer NAME, lista e options", present)
	}
	if !present.Has("name") || present.Has("id") || present.Has("timeout") {
		t.Errorf("Has: name %v, id %v, timeout %v", present.Has("name"), present.Has("id"), present.Has("timeout"))
	}

	present, err = DecodeJSONFields(httptest.NewRecorder(), newRequest(http.MethodPut, `{}`, i18n.PtBR), &reg)
	if err != nil || len(present) != 0 {
		t.Errorf("corpo {} = %v, %v", present, err)
	}
}

func TestDecodePUTDecodesOverBase(t *testing.T) {
	base := testRecord{Options: testOptions{Timeout: 30, Follow: true}}
	next, present, err := DecodePUT(httptest.NewRecorder(),
		newRequest(http.MethodPut, `{"name":"novo","options":{"timeout":7}}`, i18n.PtBR), base, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := testRecord{Name: "novo", Options: testOptions{Timeout: 7, Follow: true}}
	if !reflect.DeepEqual(next, want) {
		t.Errorf("valor = %+v, quer %+v", next, want)
	}
	if len(present) != 2 || !present.Has("name") || !present.Has("options") || present.Has("lista") {
		t.Errorf("presentes = %v", present)
	}
	if base.Name != "" || base.Options.Timeout != 30 {
		t.Errorf("a base de quem chamou mudou: %+v", base)
	}
}

// Em erro, DecodePUT deve devolver zero e nil para evitar aplicação parcial.
func TestDecodePUTRejectsInvalidBody(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		limit  int64
		status int
		// Terminar com "…" compara apenas o prefixo (o sufixo cita o tipo Go).
		wantErr string
	}{
		{"campo desconhecido", `{"nome":"x"}`, 0, http.StatusBadRequest, `corpo inválido: json: unknown field "nome"`},
		{"lista no lugar do objeto", `[1,2]`, 0, http.StatusBadRequest, "corpo inválido: json: cannot unmarshal array…"},
		{"texto no lugar do objeto", `"x"`, 0, http.StatusBadRequest, "corpo inválido: json: cannot unmarshal string…"},
		{"pela metade", `{"name":`, 0, http.StatusBadRequest, "corpo inválido: unexpected EOF"},
		{"vazio", ``, 0, http.StatusBadRequest, "corpo inválido: EOF"},
		{
			"acima do teto geral", `{"name":"` + strings.Repeat("a", MaxRequestBody) + `"}`, 0,
			http.StatusRequestEntityTooLarge, "o corpo passa do limite de 5 MiB",
		},
		{
			"acima do teto próprio", `{"name":"` + strings.Repeat("a", 1<<20) + `"}`, 1 << 20,
			http.StatusRequestEntityTooLarge, "o corpo passa do limite de 1 MiB",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			r := newRequest(http.MethodPut, c.body, i18n.PtBR)
			next, present, err := DecodePUT(rec, r, testRecord{Name: "da base"}, c.limit)
			if err == nil {
				t.Fatal("o corpo foi aceito")
			}
			if !reflect.DeepEqual(next, testRecord{}) || present != nil {
				t.Errorf("em erro devolveu %+v e %v, quer o zero e nenhuma presença", next, present)
			}
			WriteInvalidBody(rec, r, err)
			got := responseError(t, rec, c.status, i18n.PtBR)
			if prefix, onlyPrefix := strings.CutSuffix(c.wantErr, "…"); onlyPrefix {
				if !strings.HasPrefix(got, prefix) {
					t.Errorf("erro = %q, quer começando por %q", got, prefix)
				}
			} else if got != c.wantErr {
				t.Errorf("erro = %q, quer %q", got, c.wantErr)
			}
		})
	}

	body := `{"name":"` + strings.Repeat("a", MaxRequestBody) + `"}`
	if _, _, err := DecodePUT(httptest.NewRecorder(), newRequest(http.MethodPut, body, i18n.PtBR), testRecord{}, MaxImportBody); err != nil {
		t.Errorf("com o teto da importação: %v", err)
	}
}

func TestDecodePUTWithApplyPresentFields(t *testing.T) {
	saved := testRecord{
		ID: "id-1", Name: "antigo", List: []string{"a", "b", "c"},
		Options: testOptions{Timeout: 30, Follow: true},
	}
	apply := func(t *testing.T, body string) testRecord {
		t.Helper()
		current := saved
		next, present, err := DecodePUT(httptest.NewRecorder(), newRequest(http.MethodPut, body, i18n.PtBR),
			testRecord{Options: current.Options}, 0)
		if err != nil {
			t.Fatal(err)
		}
		apperr.ApplyPresentFields(&current, next, present, []string{"id"})
		return current
	}

	if got := apply(t, `{"name":"novo"}`); got.Name != "novo" || !reflect.DeepEqual(got.List, saved.List) || got.Options != saved.Options {
		t.Errorf("PUT que só renomeia mexeu no resto: %+v", got)
	}
	if got := apply(t, `{"lista":["x"]}`); !reflect.DeepEqual(got.List, []string{"x"}) || got.Name != "antigo" {
		t.Errorf("a lista não foi substituída por inteiro: %+v", got)
	}
	if got := apply(t, `{"id":"forjado","NAME":"novo"}`); got.ID != "id-1" || got.Name != "novo" {
		t.Errorf("o campo fixo mudou, ou a chave em maiúsculas ficou de fora: %+v", got)
	}
	if got := apply(t, `{"options":{"timeout":7}}`); got.Options != (testOptions{Timeout: 7, Follow: true}) {
		t.Errorf("as opções não se mesclaram sobre as gravadas: %+v", got.Options)
	}
	if got := apply(t, `{}`); !reflect.DeepEqual(got, saved) {
		t.Errorf("o corpo vazio mudou o registro: %+v", got)
	}
}
