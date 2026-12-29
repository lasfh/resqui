package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	svcsuite "github.com/lasfh/resqui/internal/application/suite"
)

// Ordem das recusas: validação do corpo/faixas (400) antes da vaga (429),
// vaga antes da coleção (404), depois ambiente, pasta, dados e seleção.
func TestSuiteRunRejectsInOrder(t *testing.T) {
	h, srvInstance := harnessWithServer(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": "http://127.0.0.1:1"})
	emptyCol := h.mustCreate("/api/collections", map[string]any{"name": "Vazia"})
	other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})
	otherFolder := h.mustCreate("/api/collections/"+other+"/folders", map[string]any{"name": "p"})
	otherEnv := h.mustCreate("/api/collections/"+other+"/environments", map[string]any{"name": "e"})

	// run manda o corpo cru e devolve o status e a mensagem de erro.
	run := func(colID, body string) (int, string) {
		t.Helper()
		code, raw := h.rawHTTPRequestBytes(http.MethodPost, "/api/collections/"+colID+"/run", []byte(body), nil)
		var failure map[string]string
		_ = json.Unmarshal(raw, &failure)
		return code, failure["error"]
	}
	check := func(t *testing.T, name string, code int, errMsg string, status int, want string) {
		t.Helper()
		if code != status || errMsg != want {
			t.Errorf("%s = %d %q\nquer %d %q", name, code, errMsg, status, want)
		}
	}

	// As vagas são quatro, por extenso: é o número que a recusa diz, e não
	// pode acompanhar uma constante que mude de valor ao mudar de lugar.
	if n := cap(srvInstance.rodadas); n != 4 || svcsuite.MaxConcurrentRuns != 4 {
		t.Fatalf("o semáforo das rodadas tem %d vagas (MaxConcurrentRuns = %d), quer 4", n, svcsuite.MaxConcurrentRuns)
	}

	t.Run("sem vaga", func(t *testing.T) {
		for range svcsuite.MaxConcurrentRuns {
			srvInstance.rodadas <- struct{}{}
		}
		const noSlot = "já há 4 rodadas em andamento; espere uma terminar"
		// O corpo é conferido antes da vaga.
		code, errMsg := run(col, `{"folderId":`)
		check(t, "corpo malformado", code, errMsg, 400, "corpo inválido: unexpected EOF")
		code, errMsg = run(col, `{"iterations":0}`)
		check(t, "iterações fora da faixa", code, errMsg, 400, "iterations vai de 1 a 100000")
		code, errMsg = run("nao-existe", `{"delayMs":600001}`)
		check(t, "atraso fora da faixa, em coleção que não existe", code, errMsg, 400, "delayMs vai de 0 a 600000")
		code, errMsg = run(col, `{"data":{"format":"xml"}}`)
		check(t, "formato de dados desconhecido", code, errMsg, 400, `o formato do arquivo de dados é "csv" ou "json"`)
		// A vaga vem antes da coleção e de tudo o que se lê do banco.
		code, errMsg = run(col, `{}`)
		check(t, "a coleção que existe", code, errMsg, 429, noSlot)
		code, errMsg = run("nao-existe", `{}`)
		check(t, "a coleção que não existe", code, errMsg, 429, noSlot)
		code, errMsg = run(col, `{"environmentId":"nao-existe"}`)
		check(t, "o ambiente que não existe", code, errMsg, 429, noSlot)
		// Nenhuma das recusas mexeu nas vagas dos outros.
		if n := len(srvInstance.rodadas); n != svcsuite.MaxConcurrentRuns {
			t.Errorf("depois das recusas há %d vagas ocupadas, quer as %d de antes", n, svcsuite.MaxConcurrentRuns)
		}
		// Sem esperar: a vaga que não estiver lá é defeito, e não motivo para
		// o teste ficar parado.
		for range svcsuite.MaxConcurrentRuns {
			select {
			case <-srvInstance.rodadas:
			default:
				t.Fatal("o semáforo das rodadas não é o que o teste encheu")
			}
		}
	})

	t.Run("com vaga", func(t *testing.T) {
		cases := []struct {
			name   string
			col    string
			body   string
			status int
			errMsg string
		}{
			{"a coleção, antes do ambiente e da pasta", "nao-existe", `{"environmentId":"nao-existe","folderId":"nao-existe"}`, 404, "buscar coleção: não encontrado"},
			{"o ambiente, antes da pasta", col, `{"environmentId":"nao-existe","folderId":"nao-existe"}`, 404, "buscar ambiente: não encontrado"},
			{"o ambiente de outra coleção, antes da pasta", col, `{"environmentId":"` + otherEnv + `","folderId":"nao-existe"}`, 400, "o ambiente informado é de outra coleção"},
			{"a pasta, antes dos dados", col, `{"folderId":"nao-existe","data":{"format":"json","content":"{"}}`, 404, "buscar pasta: não encontrado"},
			{"a pasta de outra coleção, antes dos dados", col, `{"folderId":"` + otherFolder + `","data":{"format":"json","content":"{"}}`, 400, "a pasta informada é de outra coleção"},
			{"os dados, antes da seleção", col, `{"data":{"format":"json","content":"{\"a\":1}"},"requestIds":["nao-existe"]}`, 400, "arquivo de dados: o arquivo de dados precisa ser uma lista de objetos"},
			{"a coleção sem requisições", emptyCol, `{}`, 400, "não há requisições para rodar nesta seleção"},
		}
		for _, c := range cases {
			code, errMsg := run(c.col, c.body)
			check(t, c.name, code, errMsg, c.status, c.errMsg)
			// A rodada recusada depois de tomar a vaga a devolve.
			if n := len(srvInstance.rodadas); n != 0 {
				t.Errorf("%s: a rodada recusada ficou com %d vaga(s)", c.name, n)
			}
		}
	})
}

// A rodada lê o corpo que vier, declare ele o tamanho ou não: o arquivo de
// dados viaja nele, e a tela não é a única que o manda. (A execução de um
// fluxo, ao contrário, só lê o corpo de tamanho declarado.) E o corpo em
// branco vale como ausente.
func TestSuiteRunReadsAnyBody(t *testing.T) {
	target, called := recordingTarget(t)
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": target.URL + "/a"})
	b := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "b", "url": target.URL + "/b"})

	// send manda o corpo em pedaços, sem declarar o tamanho, e devolve o
	// status e a resposta inteira.
	send := func(body string) (int, string) {
		t.Helper()
		// Um leitor que o cliente não conhece: ele não sabe o tamanho, e manda
		// em pedaços.
		r, err := http.NewRequest(http.MethodPost, h.srv.URL+"/api/collections/"+col+"/run", io.MultiReader(strings.NewReader(body)))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := h.srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		read, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(read)
	}

	if code, body := send(`{"requestIds":["` + b + `"]}`); code != http.StatusOK || !strings.Contains(body, "event: done") {
		t.Fatalf("a rodada em pedaços = %d %.200s, quer o fluxo até o done", code, body)
	}
	if seen := called(); !slices.Equal(seen, []string{"/b"}) {
		t.Errorf("o destino recebeu %q, quer só /b: a seleção que veio no corpo em pedaços", seen)
	}
	if code, body := send(`{"requestIds":`); code != http.StatusBadRequest || !strings.Contains(body, "corpo inválido") {
		t.Errorf("o corpo malformado em pedaços = %d %s, quer 400", code, body)
	}
	if seen := called(); len(seen) != 0 {
		t.Errorf("a rodada recusada disparou %q", seen)
	}
	// O corpo só de espaços vale como ausente: roda a coleção inteira.
	if code, body := send(" \n\t "); code != http.StatusOK || !strings.Contains(body, "event: done") {
		t.Fatalf("a rodada com o corpo em branco = %d %.200s, quer o fluxo até o done", code, body)
	}
	if seen := called(); !slices.Equal(seen, []string{"/a", "/b"}) {
		t.Errorf("o destino recebeu %q, quer /a e /b: a coleção inteira", seen)
	}
}

// O corpo da rodada tem o teto da importação, 64 MiB, byte a byte: o arquivo
// de dados viaja dentro dele. O corpo que alcança o teto é lido inteiro — só
// de espaços, vale como ausente, e a rodada roda —, e com um byte a mais é
// recusado pelo tamanho, sem que nada rode.
func TestSuiteRunHasExactImportBodyLimit(t *testing.T) {
	target, called := recordingTarget(t)
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": target.URL + "/a"})

	const limit = 64 << 20
	spaces := bytes.Repeat([]byte(" "), limit+1)
	code, raw := h.rawHTTPRequestBytes(http.MethodPost, "/api/collections/"+col+"/run", spaces[:limit], nil)
	if code != http.StatusOK || !bytes.Contains(raw, []byte("event: done")) {
		t.Errorf("o corpo de 64 MiB = %d %.200s, quer a rodada até o done", code, raw)
	}
	if seen := called(); !slices.Equal(seen, []string{"/a"}) {
		t.Errorf("com o corpo no teto o destino recebeu %q, quer /a", seen)
	}

	code, raw = h.rawHTTPRequestBytes(http.MethodPost, "/api/collections/"+col+"/run", spaces, nil)
	var failure map[string]string
	_ = json.Unmarshal(raw, &failure)
	if code != http.StatusRequestEntityTooLarge || failure["error"] != "o corpo passa do limite de 64 MiB" {
		t.Errorf("um byte a mais = %d %.200s, quer 413 com o limite de 64 MiB", code, raw)
	}
	if seen := called(); len(seen) != 0 {
		t.Errorf("a rodada recusada pelo tamanho disparou %q", seen)
	}
}

// A rota drena o corpo inteiro (mesmo com espaços após o objeto JSON) para que
// o servidor HTTP detecte o fechamento da conexão e cancele scripts em laço.
func TestClosingConnectionStopsSuiteRunWithTrailingBody(t *testing.T) {
	var calls atomic.Int32
	target := echoTarget(t, &calls)
	h, srvInstance := harnessWithServer(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": target.URL,
		"scripts": map[string]any{"test": `while (true) {}`}})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// O objeto e, depois dele, 1 MiB de espaços: mais do que o servidor HTTP
	// se dispõe a ler sozinho do corpo que um handler deixa pela metade.
	body := "{}" + strings.Repeat(" ", 1<<20)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.srv.URL+"/api/collections/"+col+"/run", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	for {
		name, _ := readSSEBlock(t, reader)
		if name == "progress" {
			break
		}
	}
	// A requisição saiu: o que roda agora é o script de teste, em laço, e
	// nenhum evento é escrito enquanto ele não acabar.
	for start := time.Now(); calls.Load() == 0; time.Sleep(5 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatal("a requisição da rodada não saiu")
		}
	}
	start := time.Now()
	cancel()
	resp.Body.Close()
	for len(srvInstance.rodadas) > 0 && time.Since(start) < 10*time.Second {
		time.Sleep(10 * time.Millisecond)
	}
	if waited := time.Since(start); waited > 5*time.Second {
		t.Errorf("a rodada levou %v para parar depois de a conexão fechar", waited)
	}
}
