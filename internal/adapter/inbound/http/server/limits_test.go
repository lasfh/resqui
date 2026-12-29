package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	hrequest "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/request"
	hservice "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/service"
	hsync "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/sync"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Os tetos de corpo são limite de tamanho da API: cada um tem o valor de
// sempre, escrito aqui por extenso. Os outros testes de tamanho usam as
// próprias constantes — acompanhariam, sem reclamar, a que mudasse de valor.
//
// Cada constante é citada pelo nome dela, no pacote do handler do recurso.
func TestBodySizeLimitsKeepExpectedValues(t *testing.T) {
	const mib = 1 << 20
	limits := []struct {
		name  string
		value int64
		want  int64
	}{
		{"handler.MaxRequestBody (o JSON comum)", handler.MaxRequestBody, 5 * mib},
		{"handler.MaxImportBody (a importação)", handler.MaxImportBody, 64 * mib},
		{"handler.MaxUploadBody (o envio de um arquivo)", handler.MaxUploadBody, 33 * mib},
		{"request.MaxBodyBytes (a requisição com os exemplos dela)", hrequest.MaxBodyBytes, 64 * mib},
		{"sync.MaxEnvelope (o documento de uma coleção sincronizada)", hsync.MaxEnvelope, 65 * mib},
		{"service.MaxBodyBytes (um serviço inteiro)", hservice.MaxBodyBytes, 32 * mib},
		{"ai.MaxAIChatBodyBytes (o histórico do chat de IA)", ai.MaxAIChatBodyBytes, 1 * mib},
	}
	for _, c := range limits {
		if c.value != c.want {
			t.Errorf("%s = %d bytes, quer %d (%d MiB)", c.name, c.value, c.want, c.want/mib)
		}
	}
}

// O maior arquivo aceito passa pelo envio: o teto do corpo de POST /api/files
// é o do arquivo mais a folga do envelope multipart (handler.MaxUploadBody), e
// não o do JSON comum. Com um byte a mais quem recusa é a gravação, com a
// frase do arquivo — o envelope ainda cabia.
func TestLargestFileUploadSucceeds(t *testing.T) {
	h := newHarness(t)
	// upload sobe um arquivo de zeros com o tamanho dado e devolve o status e
	// o corpo da resposta.
	upload := func(size int) (int, []byte) {
		t.Helper()
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		part, err := w.CreateFormFile("file", "limite.bin")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(make([]byte, size)); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		res, err := http.Post(h.srv.URL+"/api/files", w.FormDataContentType(), &buf)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		var body bytes.Buffer
		_, _ = body.ReadFrom(res.Body)
		return res.StatusCode, body.Bytes()
	}

	code, raw := upload(shared.MaxFileBytes)
	var saved environment.UploadedFile
	if err := json.Unmarshal(raw, &saved); err != nil || code != http.StatusCreated || saved.ID == "" || saved.Size != shared.MaxFileBytes {
		t.Fatalf("o arquivo do tamanho máximo = %d %.200s (%v), quer 201 com os %d bytes", code, raw, err, shared.MaxFileBytes)
	}

	code, raw = upload(shared.MaxFileBytes + 1)
	var failure map[string]string
	_ = json.Unmarshal(raw, &failure)
	if code != http.StatusRequestEntityTooLarge || failure["error"] != "o arquivo passa de 32 MiB" {
		t.Errorf("um byte a mais = %d %s, quer 413 da gravação (\"o arquivo passa de 32 MiB\")", code, raw)
	}
}
