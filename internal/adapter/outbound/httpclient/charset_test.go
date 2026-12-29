package httpclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// latin1 codifica texto ASCII-estendido byte a byte, como faz o ISO-8859-1.
func latin1(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		out = append(out, byte(r))
	}
	return out
}

func TestDecodeBodyUTF8PassesThrough(t *testing.T) {
	got := decodeBody([]byte("acentuação e emoji ✅"), "application/json")
	if got.Base64 || got.Charset != "" {
		t.Fatalf("UTF-8 não deveria ser convertido: %+v", got)
	}
	if got.Text != "acentuação e emoji ✅" {
		t.Errorf("texto = %q", got.Text)
	}
}

func TestDecodeBodyDeclaredCharset(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
		want        string
	}{
		{"iso-8859-1", "text/plain; charset=iso-8859-1", "Reunião de orçamento"},
		{"latin1 alias", "text/plain; charset=latin1", "Reunião de orçamento"},
		{"windows-1252", "text/plain; charset=windows-1252", "Reunião de orçamento"},
		{"json em latin-1", "application/json; charset=ISO-8859-1", "Reunião de orçamento"},
		{"aspas no valor", `text/plain; charset="iso-8859-1"`, "Reunião de orçamento"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := decodeBody(latin1(c.want), c.contentType)
			if got.Base64 {
				t.Fatalf("deveria ter decodificado em vez de virar base64: %+v", got)
			}
			if got.Text != c.want {
				t.Errorf("texto = %q, quer %q", got.Text, c.want)
			}
			if got.Charset == "" {
				t.Error("a conversão deveria informar o charset de origem")
			}
		})
	}
}

func TestDecodeBodyTextualWithoutCharset(t *testing.T) {
	// Sem charset declarado, um tipo textual ainda deve ser resgatado.
	got := decodeBody(latin1("Informações"), "text/html")
	if got.Base64 {
		t.Fatalf("HTML em latin-1 sem charset virou base64: %+v", got)
	}
	if got.Text != "Informações" {
		t.Errorf("texto = %q", got.Text)
	}
}

func TestDecodeBodyBinaryRemainsBase64(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
	got := decodeBody(png, "image/png")
	if !got.Base64 {
		t.Errorf("imagem deveria continuar em base64: %+v", got)
	}
	if got.Charset != "" {
		t.Errorf("binário não deveria anunciar charset: %q", got.Charset)
	}
}

func TestDecodeBodyUnknownCharset(t *testing.T) {
	got := decodeBody([]byte{0xff, 0xfe, 0x03}, "application/octet-stream; charset=inventado-9999")
	if !got.Base64 {
		t.Errorf("charset desconhecido deveria cair em base64: %+v", got)
	}
}

func TestCharsetFromContentType(t *testing.T) {
	cases := map[string]string{
		"text/plain; charset=iso-8859-1":   "iso-8859-1",
		"text/plain; charset=UTF-8":        "",
		"application/json":                 "",
		"":                                 "",
		"text/plain;charset=windows-1252;": "windows-1252",
		"lixo sem estrutura; charset=big5": "big5",
	}
	for in, want := range cases {
		if got := charsetFromContentType(in); got != want {
			t.Errorf("charsetFromContentType(%q) = %q, quer %q", in, got, want)
		}
	}
}

func TestIsTextual(t *testing.T) {
	textual := []string{"text/plain", "text/html; charset=x", "application/json",
		"application/xml", "application/x-ndjson", "text/csv", "application/javascript"}
	for _, ct := range textual {
		if !isTextual(ct) {
			t.Errorf("isTextual(%q) = false", ct)
		}
	}
	binary := []string{"image/png", "application/pdf", "application/octet-stream", ""}
	for _, ct := range binary {
		if isTextual(ct) {
			t.Errorf("isTextual(%q) = true", ct)
		}
	}
}

// TestRunLatin1Response fecha o ciclo: uma API que responde em ISO-8859-1
// precisa chegar legível ao painel de resposta.
func TestRunLatin1Response(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=iso-8859-1")
		_, _ = w.Write(latin1(`{"nome":"João","cidade":"Belo Horizonte"}`))
	}))
	defer srv.Close()

	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL})
	if resp.BodyBase64 {
		t.Fatalf("resposta em latin-1 chegou como binária: %q", resp.Body)
	}
	if !strings.Contains(resp.Body, "João") {
		t.Errorf("corpo = %q", resp.Body)
	}
	if resp.BodyCharset != "iso-8859-1" {
		t.Errorf("charset informado = %q", resp.BodyCharset)
	}
}
