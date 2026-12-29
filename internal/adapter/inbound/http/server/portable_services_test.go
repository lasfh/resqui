package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/postman"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Serviços em contêiner na importação/exportação, lidos direto do repositório
// para validar o que a importação gravou sem depender das rotas de serviço.

func harnessComLoja(t *testing.T) (*harness, *sqlite.Repository) {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s := New(Config{}, Deps{Repository: st}, slog.New(slog.DiscardHandler))
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv}, st
}

const fileSecret = "valor-secreto-de-teste"

// archiveWithServices cria um resqui/collection@3 forjado com enabled/approved=true.
func archiveWithServices() map[string]any {
	return map[string]any{
		"format": portable.FormatServices,
		"name":   "Com servidor",
		"items":  []map[string]any{{"type": "request", "name": "ping", "url": "http://x/ping"}},
		"services": []map[string]any{
			{
				"name": "api", "mode": "preset", "preset": "node", "image": "node:lts-alpine", "port": 8080,
				"pathPrefix": "/", "enabled": true, "approved": true,
				"env": []map[string]any{
					{"name": "NODE_ENV", "value": "development"},
					{"name": "DB_PASS", "value": fileSecret, "secret": true},
				},
				"files": []map[string]any{
					{"path": "server.js", "content": "console.log('oi')"},
					{"path": "package.json", "content": `{"dependencies":{}}`},
				},
			},
			{
				"name": "auth", "mode": "image", "image": "redis:7", "port": 6379, "pathPrefix": "/auth",
				"stripPrefix": true, "env": []map[string]any{{"name": "TOKEN", "secret": true}},
			},
		},
	}
}

// Serviços importados nascem sempre desligados e não aprovados, mesmo quando
// o arquivo declara o contrário.
func TestImportWithServicesStartsDisabledAndUnapproved(t *testing.T) {
	h, st := harnessComLoja(t)
	var res dto.ImportResult
	if code := h.do(http.MethodPost, "/api/collections/import", archiveWithServices(), &res); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}
	services, err := st.ListServices(t.Context(), res.Collection.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(services) != 2 || services[0].Name != "api" || services[1].Name != "auth" {
		t.Fatalf("serviços = %+v", services)
	}
	for _, svc := range services {
		if svc.Enabled || svc.Approved {
			t.Errorf("%s: ligado=%v aprovado=%v, quer os dois falsos", svc.Name, svc.Enabled, svc.Approved)
		}
	}
	if len(services[0].Files) != 2 || services[0].Env[1].Value != fileSecret {
		t.Errorf("api = %+v", services[0])
	}

	warnings := 0
	for _, w := range res.WarningDetails {
		if w.Code == portable.CodeServiceNeedsApproval {
			warnings++
		}
	}
	if warnings != 2 || !strings.Contains(strings.Join(res.Warnings, "\n"), `O serviço "auth" chegou desligado, com 1 variável(is) secreta(s) sem valor`) {
		t.Errorf("avisos = %+v", res.Warnings)
	}
}

// Ida e volta @3 preserva serviços e arquivos sem exportar segredos nem marcas internas.
func TestExportWithServicesUsesVersion3WithoutSecret(t *testing.T) {
	h, st := harnessComLoja(t)
	var res dto.ImportResult
	if code := h.do(http.MethodPost, "/api/collections/import", archiveWithServices(), &res); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}

	raw := exportRaw(t, h, res.Collection.ID, "")
	if bytes.Contains(raw, []byte(fileSecret)) {
		t.Fatal("o valor da variável secreta saiu na exportação")
	}
	for _, mark := range []string{`"approved"`, `"enabled":true`, `"collectionId"`, `"createdAt"`} {
		if bytes.Contains(raw, []byte(mark)) {
			t.Errorf("a exportação não pode levar %s:\n%s", mark, raw)
		}
	}
	var doc portable.Collection
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Format != portable.FormatServices || len(doc.Services) != 2 {
		t.Fatalf("formato = %q, %d serviços", doc.Format, len(doc.Services))
	}
	if svc := doc.Services[0]; len(svc.Files) != 2 || svc.Files[0].Content == "" || svc.Env[1].Value != "" || !svc.Env[1].Secret {
		t.Errorf("serviço exportado = %+v", svc)
	}

	doc.Name = "De volta"
	var back dto.ImportResult
	if code := h.do(http.MethodPost, "/api/collections/import", doc, &back); code != http.StatusCreated {
		t.Fatalf("reimportar = %d", code)
	}
	services, err := st.ListServices(t.Context(), back.Collection.ID, true)
	if err != nil || len(services) != 2 {
		t.Fatalf("serviços reimportados = %+v, %v", services, err)
	}
	if a := services[1]; a.Name != "auth" || a.PathPrefix != "/auth" || !a.StripPrefix || a.Image != "redis:7" {
		t.Errorf("auth = %+v", a)
	}
}

// AITargets são IDs locais do banco e não devem sair na exportação.
func TestExportOmitsGenerationTargets(t *testing.T) {
	h, st := harnessComLoja(t)
	ctx := t.Context()
	var res dto.ImportResult
	if code := h.do(http.MethodPost, "/api/collections/import", archiveWithServices(), &res); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}
	services, err := st.ListServices(ctx, res.Collection.ID, true)
	if err != nil || len(services) == 0 {
		t.Fatalf("serviços = %+v, %v", services, err)
	}
	withTargets := services[0]
	withTargets.AITargets = []string{"alvo-de-teste-1", "alvo-de-teste-2"}
	if err := st.UpdateService(ctx, &withTargets); err != nil {
		t.Fatal(err)
	}
	if read, err := st.GetService(ctx, withTargets.ID); err != nil || len(read.AITargets) != 2 {
		t.Fatalf("o serviço não guardou os alvos: %+v, %v", read.AITargets, err)
	}

	raw := exportRaw(t, h, res.Collection.ID, "")
	if bytes.Contains(raw, []byte(`"aiTargets"`)) || bytes.Contains(raw, []byte("alvo-de-teste")) {
		t.Fatalf("os alvos da geração saíram na exportação:\n%s", raw)
	}
	var doc portable.Collection
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc.Name = "De volta"
	var back dto.ImportResult
	if code := h.do(http.MethodPost, "/api/collections/import", doc, &back); code != http.StatusCreated {
		t.Fatalf("reimportar = %d", code)
	}
	reimported, err := st.ListServices(ctx, back.Collection.ID, true)
	if err != nil || len(reimported) != len(services) {
		t.Fatalf("serviços reimportados = %+v, %v", reimported, err)
	}
	for _, svc := range reimported {
		if svc.AITargets != nil {
			t.Errorf("%s voltou com alvos: %q", svc.Name, svc.AITargets)
		}
	}
}

// Coleções sem serviço e exportações para o cliente MCP saem no formato @2 sem serviços.
func TestExportWithoutServicesStaysVersion2(t *testing.T) {
	h, _ := harnessComLoja(t)
	var res dto.ImportResult
	if code := h.do(http.MethodPost, "/api/collections/import", archiveWithServices(), &res); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}
	forMCP := exportRaw(t, h, res.Collection.ID, handler.ClientMCP)
	if !bytes.Contains(forMCP, []byte(`"format":"resqui/collection@2"`)) || bytes.Contains(forMCP, []byte(`"services"`)) {
		t.Errorf("para o MCP, a coleção sai sem serviços, no @2:\n%s", forMCP)
	}

	without := h.mustCreate("/api/collections", map[string]any{"name": "Sem servidor"})
	if raw := exportRaw(t, h, without, ""); !bytes.Contains(raw, []byte(`"format":"resqui/collection@2"`)) || bytes.Contains(raw, []byte(`"services"`)) {
		t.Errorf("coleção sem serviço:\n%s", raw)
	}
}

func TestImportRejectsServicesAboveLimits(t *testing.T) {
	makeSvc := func(name, prefix string) map[string]any {
		return map[string]any{"name": name, "mode": "image", "image": "redis:7", "port": 6379, "pathPrefix": prefix}
	}
	five := []map[string]any{makeSvc("a", "/"), makeSvc("b", "/b"), makeSvc("c", "/c"), makeSvc("d", "/d"), makeSvc("e", "/e")}
	outside := makeSvc("a", "/")
	outside["files"] = []map[string]any{{"path": "../x", "content": "x"}}
	large := makeSvc("a", "/")
	var files []map[string]any
	for i := range 9 {
		files = append(files, map[string]any{"path": "d/" + string(rune('a'+i)), "content": strings.Repeat("a", service.MaxServiceFileBytes)})
	}
	large["files"] = files

	cases := []struct {
		name     string
		services []map[string]any
		reason   string
	}{
		{"cinco serviços", five, "no máximo 4"},
		{"caminho que sai da pasta", []map[string]any{outside}, "caminho de arquivo inválido"},
		{"9 MiB de arquivos", []map[string]any{large}, "passam do limite de 8 MiB"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, _ := harnessComLoja(t)
			var errResp struct {
				Error string `json:"error"`
			}
			doc := map[string]any{"format": portable.FormatServices, "name": "X", "items": []any{}, "services": c.services}
			if code := h.do(http.MethodPost, "/api/collections/import", doc, &errResp); code != http.StatusBadRequest {
				t.Fatalf("importar = %d (%s), quer 400", code, errResp.Error)
			}
			if !strings.Contains(errResp.Error, c.reason) {
				t.Errorf("erro = %q, quer conter %q", errResp.Error, c.reason)
			}
			var cols []*collection.Collection
			h.do(http.MethodGet, "/api/collections", nil, &cols)
			if len(cols) != 0 {
				t.Errorf("sobrou coleção: %+v", cols)
			}
		})
	}
}

func TestExportToPostmanWarnsAboutServices(t *testing.T) {
	h, _ := harnessComLoja(t)
	var res dto.ImportResult
	if code := h.do(http.MethodPost, "/api/collections/import", archiveWithServices(), &res); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}
	req, _ := http.NewRequest(http.MethodGet, h.srv.URL+"/api/collections/"+res.Collection.ID+"/export?format=postman", nil)
	req.Header.Set("Accept-Language", "en")
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || bytes.Contains(body, []byte("server.js")) {
		t.Fatalf("exportar = %d:\n%s", resp.StatusCode, body)
	}
	var warnings []portable.Warning
	if err := json.Unmarshal([]byte(resp.Header.Get(handler.WarningsHeader)), &warnings); err != nil {
		t.Fatal(err)
	}
	for _, a := range warnings {
		if a.Code == postman.CodeExportServices {
			if a.Message != "The 2 container services do not exist in a Postman collection and were left out." {
				t.Errorf("aviso = %q", a.Message)
			}
			return
		}
	}
	t.Errorf("faltou o aviso %s: %+v", postman.CodeExportServices, warnings)
}

func exportRaw(t *testing.T, h *harness, collectionID, client string) []byte {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, h.srv.URL+"/api/collections/"+collectionID+"/export", nil)
	if err != nil {
		t.Fatal(err)
	}
	if client != "" {
		req.Header.Set(handler.ClientHeader, client)
	}
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("exportar = %d, %v:\n%s", resp.StatusCode, err, raw)
	}
	return raw
}
