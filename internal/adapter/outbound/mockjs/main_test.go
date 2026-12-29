package mockjs

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// testVersion é a versão com que o binário de teste se anuncia quando faz
// o papel de trabalhador.
const testVersion = "teste"

// TestMain permite que o binário de teste atue como `resqui mock-worker` e
// nas sondas antes de m.Run.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case WorkerCommand:
			o := WorkerOptions{Version: testVersion}
			if len(os.Args) > 2 {
				o.Version = os.Args[2]
			}
			if err := ServeWorker(context.Background(), os.Stdin, os.Stdout, o); err != nil {
				fmt.Fprintln(os.Stderr, "trabalhador de teste:", err)
				os.Exit(2)
			}
			os.Exit(0)
		case "sonda-ambiente":
			_ = json.NewEncoder(os.Stdout).Encode(os.Environ())
			os.Exit(0)
		case "sonda-so":
			os.Exit(probeSystem(os.Args[2:]))
		case "calado":
			// Um "trabalhador" que nunca faz o aperto de mão.
			_, _ = io.Copy(io.Discard, os.Stdin)
			os.Exit(0)
		case "mentiroso":
			os.Exit(runLyingWorker(os.Args[2], os.Stdin, os.Stdout))
		}
	}
	os.Exit(m.Run())
}

// mentir faz o papel de um trabalhador adulterado (um escape do interpretador,
// por exemplo): faz o aperto de mão certo, carrega o que pedirem e responde
// às chamadas e ao estado com o que o cenário mandar — linha gigante, JSON
// quebrado, id de outro pedido, tipo errado, status e headers proibidos. É o
// que prova que o pai trata o que vem do filho como entrada não confiável.
func runLyingWorker(scenario string, in io.Reader, out io.Writer) int {
	write := func(v any) bool {
		b, _ := json.Marshal(v)
		_, err := out.Write(append(b, '\n'))
		return err == nil
	}
	write(map[string]any{"t": msgHello, "proto": ProtocolVersion, "versao": testVersion})
	input := bufio.NewScanner(in)
	input.Buffer(make([]byte, 0, 64<<10), maxParentLine)
	for input.Scan() {
		var msg parentMessage
		if json.Unmarshal(input.Bytes(), &msg) != nil {
			return 2
		}
		switch msg.T {
		case msgLoad:
			write(map[string]any{"t": msgLoaded, "id": msg.ID})
			continue
		case msgState:
			write(map[string]any{"t": msgState, "id": msg.ID, "json": `{"a":`})
			continue
		}
		res := func(r map[string]any) map[string]any {
			return map[string]any{"t": msgResponse, "id": msg.ID, "res": r}
		}
		ok := map[string]any{"status": 200, "body": "ok", "corpo": true}
		switch scenario {
		// Ações adulteradas do protocolo 2 que o prelúdio nunca produziria.
		case "acao-dono-zero":
			// Temporizador sem dono.
			r := res(ok)
			r["acoes"] = []map[string]any{{"a": actionArm, "tid": 1, "ms": 100, "rep": true, "dono": 0}}
			write(r)
		case "acao-crlf":
			// Um fluxo SSE aberto e um evento com quebra de linha no nome:
			// injetaria campos no fluxo.
			write(map[string]any{"t": msgResponse, "id": msg.ID,
				"fluxo": map[string]any{"tipo": "sse", "headers": [][2]string{}, "protocolo": ""},
				"acoes": []map[string]any{{"a": actionEvent, "con": msg.Con, "event": "x\r\ninjetado: 1", "data": "d"}}})
		case "acao-sem-tipo":
			// Uma ação sem o campo a.
			r := res(ok)
			r["acoes"] = []map[string]any{{"con": msg.Con, "texto": "x"}}
			write(r)
		case "acao-texto64-quebrado", "acao-texto-e-texto64", "acao-data64-nao-utf8", "body64-nao-utf8":
			// Os campos em base64 do protocolo (useBase64) fora da forma: que
			// não decodifica, junto do campo de texto, ou que não é UTF-8. A
			// linha nem decodifica, e o pai mata quem a manda.
			r := res(ok)
			switch scenario {
			case "acao-texto64-quebrado":
				r["acoes"] = []map[string]any{{"a": actionSend, "con": msg.Con, "texto64": "não é base64"}}
			case "acao-texto-e-texto64":
				r["acoes"] = []map[string]any{{"a": actionSend, "con": msg.Con, "texto": "x", "texto64": "eA=="}}
			case "acao-data64-nao-utf8":
				r["acoes"] = []map[string]any{{"a": actionEvent, "con": msg.Con, "data64": "//4="}}
			default:
				r = res(map[string]any{"status": 200, "body64": "//4=", "corpo": true})
			}
			write(r)
		case "bytes-alem-da-resposta", "envios-alem-da-resposta", "acoes-alem-da-resposta":
			// Mais do que um trabalhador honesto manda numa resposta: o limiar
			// do lote e uma chamada cheia (maxParentBytes,
			// maxParentSendsPerConnection, maxParentActions), por um byte, um envio
			// ou uma ação.
			var actions []map[string]any
			switch scenario {
			case "bytes-alem-da-resposta":
				for remaining := maxParentBytes + 1; remaining > 0; remaining -= maxStreamMessage {
					actions = append(actions, map[string]any{"a": actionSend, "con": msg.Con,
						"texto": strings.Repeat("x", min(remaining, maxStreamMessage))})
				}
			case "envios-alem-da-resposta":
				for range maxParentSendsPerConnection + 1 {
					actions = append(actions, map[string]any{"a": actionSend, "con": msg.Con, "texto": "x"})
				}
			default:
				for range maxParentActions + 1 {
					actions = append(actions, map[string]any{"a": actionDisarm, "tid": 1})
				}
			}
			r := res(ok)
			r["acoes"] = actions
			write(r)
		case "lote-calado":
			// Abre um WebSocket e nunca responde a um lote (preso numa
			// chamada nativa, ou adulterado): o pai espera doneTimeout e o
			// mata.
			if msg.T == msgEvents {
				continue
			}
			write(map[string]any{"t": msgResponse, "id": msg.ID,
				"fluxo": map[string]any{"tipo": "websocket", "headers": [][2]string{}, "protocolo": ""}})
		case "pendente-sem-armar":
			// Pendente sem nenhum temporizador do próprio pedido: nunca se
			// resolveria.
			write(map[string]any{"t": msgResponse, "id": msg.ID, "pendente": true, "acoes": []map[string]any{}})
		case "linha-gigante":
			write(res(map[string]any{"status": 200, "body": strings.Repeat("x", maxWorkerLine+1), "corpo": true}))
		case "json-quebrado":
			_, _ = fmt.Fprintf(out, `{"t":"resposta","id":%d,"res":{`+"\n", msg.ID)
		case "id-errado":
			// Respostas sem fim, todas com o id de outro pedido.
			for {
				msg.ID += 1000
				if !write(res(map[string]any{"status": 200, "body": "de outro pedido", "corpo": true})) {
					break
				}
			}
		case "tipo-errado":
			write(map[string]any{"t": msgLoaded, "id": msg.ID})
		case "status-999":
			write(res(map[string]any{"status": 999, "body": "x", "corpo": true}))
		case "corpo-grande":
			write(res(map[string]any{"status": 200, "body": strings.Repeat("x", maxOutputBody+1), "corpo": true}))
		case "atraso-negativo":
			write(res(map[string]any{"status": 200, "delayMs": -1}))
		case "hostil":
			logs := make([]string, 3*maxLogs)
			for i := range logs {
				logs[i] = strings.Repeat("l", 2*maxLogBytes) + "\xff"
			}
			write(map[string]any{"t": msgResponse, "id": msg.ID, "logs": logs, "res": map[string]any{
				"status": 200, "body": "ok", "corpo": true, "delayMs": 0,
				"headers": [][2]string{{"Set-Cookie", "a=1"}, {"Access-Control-Allow-Origin", "https://mau"},
					{"Content-Length", "999"}, {"Transfer-Encoding", "chunked"}, {"X-Resqui-Mock", "falso"},
					{"Proxy-Authenticate", "x"}, {"bad name", "x"}, {"X-Crlf", "a\r\nSet-Cookie: b=2"},
					{"X-Nul", "a\x00b"}, {"X-Grande", strings.Repeat("v", maxHeaderValue+1)}, {"X-Ok", "sim"}},
			}})
		case "erro-hostil":
			write(map[string]any{"t": msgResponse, "id": msg.ID, "erro": map[string]any{
				"tipo": errKindJS, "mensagem": strings.Repeat("m", 1<<20), "linha": 1 << 40, "coluna": -5}})
		}
	}
	return 0
}

// probeSystem tenta, de dentro do processo, o que o Seatbelt deve negar —
// ler um arquivo, listar um diretório, abrir um soquete, executar outro
// programa — e escreve o resultado de cada um, mais o fuso horário. Os
// argumentos são o arquivo, o diretório e o endereço TCP.
func probeSystem(args []string) int {
	if len(args) < 3 {
		return 2
	}
	res := map[string]string{}
	record := func(name string, err error) {
		if err != nil {
			res[name] = "negado: " + err.Error()
		} else {
			res[name] = "ok"
		}
	}
	_, err := os.ReadFile(args[0])
	record("ler", err)
	_, err = os.ReadDir(args[1])
	record("listar", err)
	err = os.WriteFile(filepath.Join(os.TempDir(), "sonda-escrita"), []byte("x"), 0o600)
	record("escrever", err)
	conn, err := net.DialTimeout("tcp", args[2], time.Second)
	if err == nil {
		conn.Close()
	}
	record("rede", err)
	// Os três descritores são os herdados: sem eles o os/exec abriria
	// /dev/null, e a negação seria a da abertura, não a do exec.
	echo := exec.Command("/bin/echo", "oi")
	echo.Stdin, echo.Stdout, echo.Stderr = os.Stdin, os.Stderr, os.Stderr
	record("exec", echo.Run())
	_, offset := time.Now().Zone()
	res["fuso"] = fmt.Sprint(offset)
	_ = json.NewEncoder(os.Stdout).Encode(res)
	return 0
}

// testCommand sobe o binário de teste como trabalhador, com os
// argumentos extras dados (uma versão diferente, por exemplo).
func testCommand(extra ...string) func() *exec.Cmd {
	return func() *exec.Cmd {
		return exec.Command(os.Args[0], append([]string{WorkerCommand}, extra...)...)
	}
}

// newSupervisor monta um supervisor que sobe o binário de teste, e o
// encerra no fim do teste.
func newSupervisor(t *testing.T, cfg Config) *Supervisor {
	t.Helper()
	if cfg.Command == nil {
		cfg.Command = testCommand()
	}
	if cfg.Version == "" {
		cfg.Version = testVersion
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	s := New(cfg)
	t.Cleanup(s.Close)
	return s
}

// processOnly mantém compatibilidade com os testes existentes (o executor JS
// roda sempre no processo local).
func processOnly(*testing.T) {}

// containerMode retorna sempre falso: mocks JS rodam apenas no processo local.
func containerMode() bool { return false }

// contem é strings.Contains com a ordem de quem lê o teste.
func contains(text, substr string) bool { return strings.Contains(text, substr) }
