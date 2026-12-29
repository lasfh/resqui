package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/dto"
)

// TestExportCurlUsesSameInheritanceAsExecution garante que o comando sai com
// o que o resqui mandaria: headers da coleção e da pasta, autenticação
// resolvida e variáveis do ambiente já aplicadas.
func TestExportCurlUsesSameInheritanceAsExecution(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":      "Demo",
		"auth":      map[string]any{"type": "bearer", "token": "{{tok}}"},
		"headers":   []map[string]any{{"key": "X-Colecao", "value": "c", "enabled": true}},
		"variables": []map[string]any{{"key": "tok", "value": "padrao", "enabled": true}},
	})
	folder := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{
		"name":    "v1",
		"headers": []map[string]any{{"key": "X-Pasta", "value": "p", "enabled": true}},
	})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "criar", "method": "POST", "url": "{{host}}/users", "folderId": folder,
		"body": map[string]any{
			"mode": "raw", "rawType": "json",
			// A aspa simples no corpo é o caso que quebra uma citação ingênua.
			"raw": `{"nome":"O'Brien"}`,
		},
	})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{
		"name": "local",
		"variables": []map[string]any{
			{"key": "host", "value": "https://api.exemplo.com", "enabled": true},
			{"key": "tok", "value": "do-ambiente", "enabled": true},
		},
	})

	var out dto.CurlExport
	if code := h.do(http.MethodPost, "/api/requests/"+req+"/curl",
		map[string]any{"environmentId": env}, &out); code != http.StatusOK {
		t.Fatalf("curl = %d", code)
	}

	// O alvo curl de internal/adapter/outbound/format/codegen usa opções na
	// forma longa (--header, --location) e omite POST quando há corpo.
	expected := []string{
		"curl 'https://api.exemplo.com/users'",
		"--header 'Authorization: Bearer do-ambiente'",
		"--header 'X-Colecao: c'",
		"--header 'X-Pasta: p'",
		`--data-raw '{"nome":"O'\''Brien"}'`,
		"--max-time 30",
		"--location",
	}
	for _, snippet := range expected {
		if !strings.Contains(out.Command, snippet) {
			t.Errorf("comando sem %q:\n%s", snippet, out.Command)
		}
	}
	if strings.Contains(out.Command, "Content-Length") {
		t.Errorf("Content-Length é do curl, não do comando:\n%s", out.Command)
	}
	if len(out.Notes) != 0 {
		t.Errorf("nada a avisar numa requisição sem arquivo: %v", out.Notes)
	}
}

// TestExportCurlWithFileWarnsAboutPath: os bytes ficam no resqui, então
// o comando leva o nome do arquivo e diz que ele precisa de um caminho local.
func TestExportCurlWithFileWarnsAboutPath(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	fileID := h.uploadArquivo("nota.txt", "text/plain", "conteúdo")
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "enviar", "method": "POST", "url": "https://api.exemplo.com/anexos",
		"body": map[string]any{
			"mode": "multipart",
			"fields": []map[string]any{
				{"key": "titulo", "value": "relatório", "enabled": true},
				{"key": "anexo", "type": "file", "fileId": fileID, "enabled": true},
			},
		},
	})

	var out dto.CurlExport
	if code := h.do(http.MethodPost, "/api/requests/"+req+"/curl", nil, &out); code != http.StatusOK {
		t.Fatalf("curl = %d", code)
	}

	// Campo de texto vai em --form-string: com -F, valores iniciados por @ ou <
	// fariam o curl ler um arquivo local.
	if !strings.Contains(out.Command, "--form-string 'titulo=relatório'") {
		t.Errorf("campo de texto faltando:\n%s", out.Command)
	}
	if !strings.Contains(out.Command, "--form 'anexo=@nota.txt;type=text/plain'") {
		t.Errorf("campo de arquivo faltando:\n%s", out.Command)
	}
	// O boundary é escolhido pelo curl na hora de montar o multipart.
	if strings.Contains(out.Command, "boundary") {
		t.Errorf("o Content-Type do multipart não deveria ir no comando:\n%s", out.Command)
	}
	if len(out.Notes) != 1 || !strings.Contains(out.Notes[0], "nota.txt") {
		t.Errorf("faltou avisar sobre o arquivo: %v", out.Notes)
	}
}

// TestExportCurlFromDraftDoesNotRequireSaving espelha o que a execução já faz: o
// que está na tela pode ser exportado sem passar pelo banco.
func TestExportCurlFromDraftDoesNotRequireSaving(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests",
		map[string]any{"name": "r", "method": "GET", "url": "https://api.exemplo.com/salvo"})

	var out dto.CurlExport
	h.do(http.MethodPost, "/api/requests/"+req+"/curl", map[string]any{
		"request": map[string]any{
			"name": "r", "method": "GET", "url": "https://api.exemplo.com/rascunho",
		},
	}, &out)

	if !strings.Contains(out.Command, "/rascunho") {
		t.Errorf("o rascunho deveria ter sido exportado:\n%s", out.Command)
	}
	// Na forma longa do alvo curl, -X é --request.
	if strings.Contains(out.Command, "--request") {
		t.Errorf("GET sem corpo é o padrão do curl e não precisa de --request:\n%s", out.Command)
	}
}

// TestExportCurlFixesMethodWithBody fixa as duas correções de método do
// alvo curl: GET com corpo leva --request GET (sem ele o curl trocaria por
// POST ao receber dados) e HEAD sai como --head (com -X HEAD o curl ficaria
// esperando um corpo que nunca vem).
func TestExportCurlFixesMethodWithBody(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	cases := []struct {
		name, method string
		body         map[string]any
		want         string
	}{
		{"GET com corpo", "GET", map[string]any{"mode": "raw", "raw": "x"}, "curl --request GET 'https://api.exemplo.com/'"},
		{"HEAD", "HEAD", nil, "curl --head 'https://api.exemplo.com/'"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]any{"name": tc.name, "method": tc.method, "url": "https://api.exemplo.com/"}
			if tc.body != nil {
				fields["body"] = tc.body
			}
			req := h.mustCreate("/api/collections/"+col+"/requests", fields)
			var out dto.CurlExport
			if code := h.do(http.MethodPost, "/api/requests/"+req+"/curl", nil, &out); code != http.StatusOK {
				t.Fatalf("curl = %d", code)
			}
			if !strings.HasPrefix(out.Command, tc.want) {
				t.Errorf("comando = %q, quer começo %q", out.Command, tc.want)
			}
		})
	}
}
