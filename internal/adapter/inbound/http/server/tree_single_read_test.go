package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
)

// Testes da árvore com o corpo do pedido segurado (Expect: 100-continue):
// garantem que registros buscados antes do corpo (pasta/requisição do PUT,
// requisição do exemplo, coleção na criação) são lidos uma única vez, e que o
// teto de exemplos é checado antes do status.

// errorFrom tira a mensagem de um corpo de erro ({"error": ...}).
func errorFrom(raw []byte) string {
	var failure struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &failure)
	return failure.Error
}

// PUT de pasta/requisição lê o registro uma única vez antes do corpo (last-write-wins).
func TestFolderAndRequestPUTUsesRecordReadBeforeBody(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})

	entities := []struct {
		name, route string // a entidade, e a rota de um registro dela
		create      func(name string) string
		deleted     map[string]string // por idioma, o não encontrado da gravação
	}{
		{
			"pasta", "/api/folders/",
			func(name string) string {
				return h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": name, "description": "a de antes"})
			},
			map[string]string{
				"":   "atualizar pasta: não encontrado",
				"en": "update folder: not found",
				"es": "actualizar la carpeta: no encontrado",
			},
		},
		{
			"requisição", "/api/requests/",
			func(name string) string {
				return h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": name, "description": "a de antes", "url": "http://x"})
			},
			map[string]string{
				"":   "atualizar requisição: não encontrado",
				"en": "update request: not found",
				"es": "actualizar la solicitud: no encontrado",
			},
		},
	}
	for _, e := range entities {
		for lang, want := range e.deleted {
			t.Run(e.name+" apagada enquanto o corpo chegava "+lang, func(t *testing.T) {
				id := e.create("alvo")
				put := h.startPUT(e.route+id, lang)
				if code := h.do(http.MethodDelete, e.route+id, nil, nil); code != http.StatusNoContent {
					t.Fatalf("DELETE = %d", code)
				}
				code, raw := put.terminar(t, `{"name":"novo nome"}`)
				if code != http.StatusNotFound || errorFrom(raw) != want {
					t.Errorf("PUT = %d %s, quer 404 %q", code, raw, want)
				}
			})
		}

		t.Run("outro PUT na "+e.name+" enquanto o corpo chegava", func(t *testing.T) {
			id := e.create("original")
			// O PUT A só muda o nome; o B, que entra e termina no meio, só a
			// descrição.
			a := h.startPUT(e.route+id, "")
			if code := h.do(http.MethodPut, e.route+id, map[string]any{"description": "a do B"}, nil); code != http.StatusOK {
				t.Fatalf("PUT B = %d", code)
			}
			code, raw := a.terminar(t, `{"name":"nome do A"}`)
			if code != http.StatusOK {
				t.Fatalf("PUT A = %d %s", code, raw)
			}
			// nameAndDescription são os dois campos que a pasta e a requisição têm
			// em comum.
			type nameAndDescription struct {
				Name        string `json:"name"`
				Description string `json:"description"`
			}
			var responded, stored nameAndDescription
			if err := json.Unmarshal(raw, &responded); err != nil {
				t.Fatal(err)
			}
			h.do(http.MethodGet, e.route+id, nil, &stored)
			// O A gravou o que leu antes do corpo, com o nome dele por cima: a
			// descrição do B não foi relida, e se perdeu.
			want := nameAndDescription{"nome do A", "a de antes"}
			if responded != want || stored != want {
				t.Errorf("a resposta do PUT A = %+v e o que ficou gravado = %+v; quer os dois com %+v", responded, stored, want)
			}
		})
	}
}

// As rotas que guardam e trocam um exemplo leem a requisição UMA vez, antes
// do corpo, e é ela que gravam, com o exemplo que chegou. O que outro pedido
// fizer com a requisição enquanto o corpo ainda está chegando não é relido: a
// requisição apagada nesse meio-tempo é o não encontrado da gravação, e o que
// foi gravado nela — outro exemplo, outro nome — é sobrescrito com o que a
// rota leu.
func TestExampleUsesRequestReadBeforeBody(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	// newWithExample cria uma requisição com um exemplo e devolve os dois ids.
	newWithExample := func(t *testing.T) (string, string) {
		t.Helper()
		req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "original", "url": "http://x"})
		var r collection.Request
		if code := h.do(http.MethodPost, "/api/requests/"+req+"/examples", map[string]any{"name": "de antes", "status": 200}, &r); code != http.StatusCreated {
			t.Fatalf("criar exemplo = %d", code)
		}
		return req, r.Examples[0].ID
	}
	names := func(r collection.Request) string {
		list := make([]string, len(r.Examples))
		for i, e := range r.Examples {
			list[i] = e.Name
		}
		return r.Name + ": " + strings.Join(list, ", ")
	}

	t.Run("outra escrita enquanto o corpo do exemplo novo chegava", func(t *testing.T) {
		req, _ := newWithExample(t)
		created := h.holdSyncBody(http.MethodPost, "/api/requests/"+req+"/examples", nil)
		created.waitBodyRead(t)
		// No meio-tempo a requisição ganha outro nome e outro exemplo.
		if code := h.do(http.MethodPut, "/api/requests/"+req, map[string]any{"name": "renomeada no meio"}, nil); code != http.StatusOK {
			t.Fatalf("PUT no meio = %d", code)
		}
		if code := h.do(http.MethodPost, "/api/requests/"+req+"/examples", map[string]any{"name": "do meio", "status": 201}, nil); code != http.StatusCreated {
			t.Fatalf("exemplo no meio = %d", code)
		}
		code, raw := created.terminar(t, `{"name":"do fim","status":202}`)
		var responded collection.Request
		if err := json.Unmarshal(raw, &responded); err != nil || code != http.StatusCreated {
			t.Fatalf("o exemplo que esperava o corpo = %d %s (%v)", code, raw, err)
		}
		// A requisição gravada é a lida antes do corpo, com o exemplo novo: o
		// nome e o exemplo do meio não foram relidos, e se perderam.
		const want = "original: de antes, do fim"
		if got := names(responded); got != want {
			t.Errorf("a resposta = %q, quer %q", got, want)
		}
		if got := names(h.requisicao(req)); got != want {
			t.Errorf("o que ficou gravado = %q, quer %q", got, want)
		}
	})

	t.Run("o exemplo apagado enquanto o corpo da troca chegava", func(t *testing.T) {
		req, eid := newWithExample(t)
		swap := h.holdSyncBody(http.MethodPut, "/api/requests/"+req+"/examples/"+eid, nil)
		swap.waitBodyRead(t)
		if code := h.do(http.MethodDelete, "/api/requests/"+req+"/examples/"+eid, nil, nil); code != http.StatusOK {
			t.Fatalf("apagar no meio = %d", code)
		}
		code, raw := swap.terminar(t, `{"name":"trocado","status":203}`)
		var responded collection.Request
		if err := json.Unmarshal(raw, &responded); err != nil || code != http.StatusOK {
			t.Fatalf("a troca que esperava o corpo = %d %s (%v)", code, raw, err)
		}
		// A lista gravada é a lida antes do corpo, com o exemplo trocado no
		// lugar: o que foi apagado no meio volta, com o id que tinha.
		const want = "original: trocado"
		stored := h.requisicao(req)
		if names(responded) != want || names(stored) != want || len(stored.Examples) != 1 || stored.Examples[0].ID != eid {
			t.Errorf("a resposta = %q e o que ficou gravado = %q (%+v); quer os dois com %q e o exemplo %s", names(responded), names(stored), stored.Examples, want, eid)
		}
	})

	// A requisição apagada enquanto o corpo chegava: a rota já a tinha lido, e
	// quem não a encontra é a gravação, com o contexto dela.
	deleted := []struct {
		name, method string
		route        func(req, eid string) string
		want         map[string]string // por idioma, o não encontrado da gravação
	}{
		{
			"guardar", http.MethodPost, func(req, _ string) string { return "/api/requests/" + req + "/examples" },
			map[string]string{"": "guardar exemplo: não encontrado", "en": "save example: not found", "es": "guardar el ejemplo: no encontrado"},
		},
		{
			"trocar", http.MethodPut, func(req, eid string) string { return "/api/requests/" + req + "/examples/" + eid },
			map[string]string{"": "atualizar exemplo: não encontrado", "en": "update example: not found", "es": "actualizar el ejemplo: no encontrado"},
		},
	}
	for _, c := range deleted {
		for lang, want := range c.want {
			t.Run(c.name+" na requisição apagada enquanto o corpo chegava "+lang, func(t *testing.T) {
				req, eid := newWithExample(t)
				headers := map[string]string{}
				if lang != "" {
					headers["Accept-Language"] = lang
				}
				call := h.holdSyncBody(c.method, c.route(req, eid), headers)
				call.waitBodyRead(t)
				if code := h.do(http.MethodDelete, "/api/requests/"+req, nil, nil); code != http.StatusNoContent {
					t.Fatalf("DELETE = %d", code)
				}
				code, raw := call.terminar(t, `{"name":"tarde demais","status":200}`)
				if code != http.StatusNotFound || errorFrom(raw) != want {
					t.Errorf("= %d %s, quer 404 %q", code, raw, want)
				}
			})
		}
	}
}

// Criar uma pasta ou uma requisição lê a coleção UMA vez, antes do corpo — é
// a busca que dá o 404 da coleção que não existe. A coleção apagada enquanto
// o corpo ainda está chegando não é procurada de novo: quem esbarra na falta
// dela é a gravação, e a resposta é a falha da gravação, com o contexto dela
// ("criar pasta", "criar requisição"), e não o não encontrado da busca.
func TestCreateInCollectionDeletedWhileBodyArrived(t *testing.T) {
	h := newHarness(t)
	cases := []struct{ name, route, context string }{
		{"pasta", "/folders", "criar pasta: "},
		{"requisição", "/requests", "criar requisição: "},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			col := h.mustCreate("/api/collections", map[string]any{"name": "Efêmera"})
			call := h.holdSyncBody(http.MethodPost, "/api/collections/"+col+c.route, nil)
			call.waitBodyRead(t)
			if code := h.do(http.MethodDelete, "/api/collections/"+col, nil, nil); code != http.StatusNoContent {
				t.Fatalf("DELETE da coleção = %d", code)
			}
			code, raw := call.terminar(t, `{"name":"tarde demais"}`)
			if errMsg := errorFrom(raw); code != http.StatusInternalServerError || errMsg != "erro interno do servidor" {
				t.Errorf("= %d %s, quer 500 com mensagem genérica", code, raw)
			}
			// E nada ficou gravado: a coleção continua não existindo.
			if code := h.do(http.MethodGet, "/api/collections/"+col+"/tree", nil, nil); code != http.StatusNotFound {
				t.Errorf("a árvore da coleção apagada = %d, quer 404", code)
			}
		})
	}
}

// O que cada rota de escrita confere antes de LER o corpo. A pasta, a
// requisição, o exemplo e a coleção que não existem são recusados (404) sem
// que o servidor peça o corpo — nas rotas de criar, do PUT e dos exemplos. As
// duas rotas de mover são a exceção de sempre: leem o corpo primeiro, e só
// depois procuram o que vão mover.
func TestTreeNotFoundComesBeforeBody(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "url": "http://x"})

	withoutReading := []struct{ method, path, want string }{
		{http.MethodPost, "/api/collections/nao-existe/folders", "buscar coleção: não encontrado"},
		{http.MethodPut, "/api/folders/nao-existe", "buscar pasta: não encontrado"},
		{http.MethodPost, "/api/collections/nao-existe/requests", "buscar coleção: não encontrado"},
		{http.MethodPut, "/api/requests/nao-existe", "buscar requisição: não encontrado"},
		{http.MethodPost, "/api/requests/nao-existe/examples", "buscar requisição: não encontrado"},
		{http.MethodPut, "/api/requests/nao-existe/examples/x", "buscar requisição: não encontrado"},
		{http.MethodPut, "/api/requests/" + req + "/examples/nao-existe", "buscar exemplo: não encontrado"},
	}
	for _, c := range withoutReading {
		t.Run(c.method+" "+c.path, func(t *testing.T) {
			code, errMsg := h.holdSyncBody(c.method, c.path, nil).withoutReadingBody(t)
			if code != http.StatusNotFound || errMsg != c.want {
				t.Errorf("= %d %q, quer 404 %q", code, errMsg, c.want)
			}
		})
	}

	reading := []struct{ path, want string }{
		{"/api/folders/nao-existe/move", "mover pasta: não encontrado"},
		{"/api/requests/nao-existe/move", "mover requisição: não encontrado"},
	}
	for _, c := range reading {
		t.Run("POST "+c.path, func(t *testing.T) {
			call := h.holdSyncBody(http.MethodPost, c.path, nil)
			call.waitBodyRead(t)
			code, raw := call.terminar(t, `{"parentId":null,"position":1}`)
			if code != http.StatusNotFound || errorFrom(raw) != c.want {
				t.Errorf("= %d %s, quer 404 %q", code, raw, c.want)
			}
		})
	}
}

// A requisição que já tem o máximo de exemplos recusa o próximo (422, com o
// teto na frase) antes de olhar o que ele traz: o exemplo com o status fora
// da faixa, que numa requisição com lugar seria 400, aqui é o 422 do teto.
// Antes das duas recusas vem o corpo: o que não se lê é 400 mesmo na
// requisição cheia.
func TestExampleOverLimitIsRejectedBeforeStatus(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	filled := make([]map[string]any, collection.MaxExamples)
	for i := range filled {
		filled[i] = map[string]any{"name": "e", "status": 200}
	}
	full := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "cheia", "url": "http://x", "examples": filled})
	withRoom := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "com lugar", "url": "http://x"})

	const (
		limitErr  = "a requisição já tem 50 exemplos, o máximo: apague um antes de guardar outro"
		statusErr = "o status do exemplo precisa estar entre 100 e 599"
	)
	badStatus := map[string]any{"name": "x", "status": 42}
	cases := []struct {
		name, request string
		body          any
		status        int
		want          string
	}{
		{"na cheia, o exemplo que valeria", full, map[string]any{"name": "x", "status": 200}, http.StatusUnprocessableEntity, limitErr},
		{"na cheia, com o status fora da faixa", full, badStatus, http.StatusUnprocessableEntity, limitErr},
		{"na que tem lugar, com o status fora da faixa", withRoom, badStatus, http.StatusBadRequest, statusErr},
		{"na cheia, com um campo que o exemplo não tem", full, map[string]any{"inventado": true}, http.StatusBadRequest, `corpo inválido: json: unknown field "inventado"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, raw := h.rawSyncRequest(http.MethodPost, "/api/requests/"+c.request+"/examples", c.body, nil)
			if code != c.status || errorFrom(raw) != c.want {
				t.Errorf("= %d %s, quer %d %q", code, raw, c.status, c.want)
			}
		})
	}
	// Nenhuma das recusas gravou nada.
	if n := len(h.requisicao(full).Examples); n != collection.MaxExamples {
		t.Errorf("a requisição cheia ficou com %d exemplos, quer os %d de antes", n, collection.MaxExamples)
	}
	if n := len(h.requisicao(withRoom).Examples); n != 0 {
		t.Errorf("a requisição com lugar ficou com %d exemplos, quer nenhum", n)
	}
}
