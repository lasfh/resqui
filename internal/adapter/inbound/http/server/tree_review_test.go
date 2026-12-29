package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/domain/collection"
)

// Conferências da árvore da coleção (pastas, requisições e exemplos) vistas pela API.

// Regras de handler.WarningsHeader: rotas que gravam a requisição inteira
// (POST/PUT) só enviam o header quando há aviso; rotas de exemplo o enviam
// sempre (vazio "[]" quando sem avisos); demais rotas não o enviam.
func TestWarningsHeaderForRequestsAndExamples(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})

	const noHeader = "<sem o header>"
	// send manda o corpo e devolve o status, o header de avisos como veio e a
	// requisição da resposta (quando a resposta é uma).
	send := func(method, path, body string) (int, string, collection.Request) {
		t.Helper()
		var raw []byte
		if body != "" {
			raw = []byte(body)
		}
		resp, read := transferFile(h, method, path, raw)
		var r collection.Request
		_ = json.Unmarshal(read, &r)
		values, present := resp.Header[handler.WarningsHeader]
		if !present {
			return resp.StatusCode, noHeader, r
		}
		return resp.StatusCode, strings.Join(values, " | "), r
	}
	check := func(name string, code, want int, header, wantHeader string) {
		t.Helper()
		if code != want || header != wantHeader {
			t.Errorf("%s = %d, com o header de avisos %q; quer %d e %q", name, code, header, want, wantHeader)
		}
	}

	requests := "/api/collections/" + col + "/requests"
	code, header, _ := send(http.MethodPost, requests, `{"name":"sem exemplos","url":"http://x"}`)
	check("criar sem exemplos", code, http.StatusCreated, header, noHeader)
	code, header, _ = send(http.MethodPost, requests, `{"name":"lista vazia","examples":[]}`)
	check("criar com a lista de exemplos vazia", code, http.StatusCreated, header, noHeader)
	code, header, req := send(http.MethodPost, requests, `{"name":"com dois","url":"http://x","examples":[{"name":"a","status":200},{"name":"b","status":404}]}`)
	check("criar com dois exemplos dentro dos tetos", code, http.StatusCreated, header, noHeader)
	if len(req.Examples) != 2 {
		t.Fatalf("a requisição criada tem %d exemplos, quer 2", len(req.Examples))
	}
	ofRequest := "/api/requests/" + req.ID

	code, header, _ = send(http.MethodPut, ofRequest, `{"name":"outro nome"}`)
	check("PUT só com o nome", code, http.StatusOK, header, noHeader)
	// A lista de exemplos veio, e nada dela foi cortado: não há o que avisar.
	code, header, req = send(http.MethodPut, ofRequest, `{"examples":[{"name":"a","status":200},{"name":"b","status":404}]}`)
	check("PUT com os exemplos, dentro dos tetos", code, http.StatusOK, header, noHeader)
	if len(req.Examples) != 2 {
		t.Fatalf("a requisição ficou com %d exemplos, quer 2", len(req.Examples))
	}

	// As duas rotas que recebem um exemplo: o header vai sempre.
	code, header, req = send(http.MethodPost, ofRequest+"/examples", `{"name":"novo","status":201}`)
	check("guardar um exemplo sem corte", code, http.StatusCreated, header, "[]")
	if len(req.Examples) != 3 {
		t.Fatalf("a requisição ficou com %d exemplos, quer 3", len(req.Examples))
	}
	ofExample := ofRequest + "/examples/" + req.Examples[2].ID
	code, header, _ = send(http.MethodPut, ofExample, `{"name":"trocado","status":202}`)
	check("trocar um exemplo sem corte", code, http.StatusOK, header, "[]")
	// E a recusa de uma delas não o leva.
	code, header, _ = send(http.MethodPut, ofExample, `{"name":"x","status":42}`)
	check("trocar com o status fora da faixa", code, http.StatusBadRequest, header, noHeader)

	// As que não gravam o que chega.
	code, header, _ = send(http.MethodPost, ofExample+"/mock", "")
	check("criar o mock do exemplo", code, http.StatusCreated, header, noHeader)
	code, header, _ = send(http.MethodDelete, ofExample, "")
	check("apagar o exemplo", code, http.StatusOK, header, noHeader)
	code, header, _ = send(http.MethodPost, ofRequest+"/duplicate", "")
	check("duplicar", code, http.StatusCreated, header, noHeader)
}

// Duplicar mantém a cópia na mesma pasta e posição do original sem alterá-lo.
func TestDuplicateKeepsCopyInOriginalSpot(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	folder := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "P"})
	// Três requisições na pasta, e uma na raiz: a do meio é a que se copia.
	var inFolder [3]string
	for i, name := range []string{"primeira", "do meio", "última"} {
		inFolder[i] = h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": name, "url": "http://x", "folderId": folder})
	}
	atRoot := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "na raiz", "url": "http://x"})

	for _, id := range []string{inFolder[1], atRoot} {
		orig := h.requisicao(id)
		if orig.Position == 0 {
			t.Fatalf("a requisição %q não tem posição", orig.Name)
		}
		var dup collection.Request
		if code := h.do(http.MethodPost, "/api/requests/"+id+"/duplicate", nil, &dup); code != http.StatusCreated {
			t.Fatalf("duplicar %q = %d", orig.Name, code)
		}
		sameFolder := func(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
		for label, r := range map[string]collection.Request{"a resposta": dup, "o que ficou gravado": h.requisicao(dup.ID)} {
			if r.ID == id || r.CollectionID != col || !sameFolder(r.FolderID, orig.FolderID) || r.Position != orig.Position {
				t.Errorf("a cópia de %q, em %s: id %s, coleção %s, pasta %v, posição %d; quer outro id, na coleção %s, na pasta %v e na posição %d",
					orig.Name, label, r.ID, r.CollectionID, r.FolderID, r.Position, col, orig.FolderID, orig.Position)
			}
		}
		if after := h.requisicao(id); after.Position != orig.Position || !sameFolder(after.FolderID, orig.FolderID) {
			t.Errorf("duplicar mexeu no original %q: pasta %v, posição %d", orig.Name, after.FolderID, after.Position)
		}
	}
}

// Exemplo sem nome prefixa o status ao texto, exceto quando o texto já começa
// pelo próprio status.
func TestUnnamedExamplePrefixesStatusToText(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "buscar", "url": "http://x"})
	cases := []struct {
		status int
		text   string
		want   string
	}{
		{404, "Not Found", "404 Not Found"},
		{404, "404 Not Found", "404 Not Found"},
		{404, "  404 Not Found ", "404 Not Found"},
		{200, "HTTP 200 OK", "200 HTTP 200 OK"},
		{404, "erro 404", "404 erro 404"},
		{200, "404 Not Found", "200 404 Not Found"},
		{418, "", "418 I'm a teapot"},
		{299, "   ", "299 "},
	}
	for _, c := range cases {
		var r collection.Request
		code := h.do(http.MethodPost, "/api/requests/"+req+"/examples", map[string]any{"status": c.status, "statusText": c.text}, &r)
		if code != http.StatusCreated || len(r.Examples) == 0 {
			t.Fatalf("guardar o exemplo %d %q = %d", c.status, c.text, code)
		}
		created := r.Examples[len(r.Examples)-1]
		if created.Name != c.want {
			t.Errorf("o exemplo sem nome, com o status %d e o texto %q, ficou %q; quer %q", c.status, c.text, created.Name, c.want)
		}
		// O mesmo vale para a troca, que batiza do mesmo jeito.
		var swapped collection.Request
		code = h.do(http.MethodPut, "/api/requests/"+req+"/examples/"+created.ID, map[string]any{"name": "  ", "status": c.status, "statusText": c.text}, &swapped)
		if code != http.StatusOK || len(swapped.Examples) != len(r.Examples) || swapped.Examples[len(swapped.Examples)-1].Name != c.want {
			t.Errorf("a troca pelo exemplo sem nome, com o status %d e o texto %q = %d %+v; quer o nome %q", c.status, c.text, code, swapped.Examples, c.want)
		}
	}
}

// Criar, mover e rotas de exemplo decodificam em stream (param ao fim do JSON e
// acusam erro de sintaxe antes do teto). O PUT lê o corpo inteiro antes do parse
// e responde 413 nos dois casos. (As rotas de requisição inteira têm teto de
// 64 MiB e são cobertas em internal/adapter/inbound/http/handler/request.)
func TestTrailingBytesOnlyMatterOnTreePUT(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	folder := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "a de antes"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "r", "url": "http://x", "examples": []map[string]any{{"name": "de antes", "status": 200}},
	})
	example := h.requisicao(req).Examples[0].ID

	// trailing devolve o corpo com espaços depois dele, até passar do teto; e
	// broken tem um erro de sintaxe logo no começo, e passa do teto.
	trailing := func(body string) []byte { return []byte(body + strings.Repeat(" ", handler.MaxRequestBody)) }
	broken := []byte(`{"name":]` + strings.Repeat("a", handler.MaxRequestBody))
	const (
		limitErr  = "o corpo passa do limite de 5 MiB"
		syntaxErr = "corpo inválido: invalid character ']' looking for beginning of value"
		noErr     = ""
	)
	cases := []struct {
		name, method, path, valid string
		validStatus               int    // o status do corpo que vale, seguido de espaços
		validErr                  string // a recusa dele, se houver
		syntaxStatus              int    // o status do corpo com o erro de sintaxe
		syntaxErr                 string
	}{
		{"criar pasta", http.MethodPost, "/api/collections/" + col + "/folders", `{"name":"depois do objeto"}`, http.StatusCreated, noErr, http.StatusBadRequest, syntaxErr},
		{"PUT da pasta", http.MethodPut, "/api/folders/" + folder, `{"name":"outro nome"}`, http.StatusRequestEntityTooLarge, limitErr, http.StatusRequestEntityTooLarge, limitErr},
		{"mover pasta", http.MethodPost, "/api/folders/" + folder + "/move", `{"position":1}`, http.StatusOK, noErr, http.StatusBadRequest, syntaxErr},
		{"mover requisição", http.MethodPost, "/api/requests/" + req + "/move", `{"position":1}`, http.StatusOK, noErr, http.StatusBadRequest, syntaxErr},
		{"guardar exemplo", http.MethodPost, "/api/requests/" + req + "/examples", `{"name":"novo","status":201}`, http.StatusCreated, noErr, http.StatusBadRequest, syntaxErr},
		{"trocar exemplo", http.MethodPut, "/api/requests/" + req + "/examples/" + example, `{"name":"trocado","status":202}`, http.StatusOK, noErr, http.StatusBadRequest, syntaxErr},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp, raw := transferFile(h, c.method, c.path, trailing(c.valid))
			if resp.StatusCode != c.validStatus || errorFrom(raw) != c.validErr {
				t.Errorf("o corpo que vale, seguido de espaços além do teto = %d %q; quer %d %q", resp.StatusCode, errorFrom(raw), c.validStatus, c.validErr)
			}
			resp, raw = transferFile(h, c.method, c.path, broken)
			if resp.StatusCode != c.syntaxStatus || errorFrom(raw) != c.syntaxErr {
				t.Errorf("o erro de sintaxe no começo de um corpo além do teto = %d %q; quer %d %q", resp.StatusCode, errorFrom(raw), c.syntaxStatus, c.syntaxErr)
			}
		})
	}
	// O PUT recusado não gravou nada, e os pedidos que valiam gravaram: a
	// pasta tem o nome de antes, e a requisição, o exemplo trocado e o novo.
	var stored collection.Folder
	if code := h.do(http.MethodGet, "/api/folders/"+folder, nil, &stored); code != http.StatusOK || stored.Name != "a de antes" {
		t.Errorf("a pasta depois do PUT recusado = %d %q, quer o nome de antes", code, stored.Name)
	}
	if r := h.requisicao(req); len(r.Examples) != 2 || r.Examples[0].Name != "trocado" || r.Examples[1].Name != "novo" {
		t.Errorf("os exemplos depois dos pedidos que valiam = %+v; quer o trocado e o novo", r.Examples)
	}
}
