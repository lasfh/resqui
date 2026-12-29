package containerservice

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/lasfh/resqui/internal/domain/service"
)

// Predefinições (imagem base, comando, porta, variáveis, dependências e código
// de exemplo) usadas na criação de um serviço e na geração do Dockerfile de
// dependências. Os exemplos escutam em 0.0.0.0 na porta de PORT porque o
// Resqui alcança o serviço via 127.0.0.1 (um servidor preso a ::1 não fica pronto).
// Os tamanhos são estimativas arm64 exibidas no botão de download.

const presetDefaultPort = 8080

// presets devolve uma cópia nova das predefinições na ordem de
// service.ServicePresetIDs.
func presets() []service.ServicePreset {
	out := make([]service.ServicePreset, 0, len(service.ServicePresetIDs()))
	for _, id := range service.ServicePresetIDs() {
		if p, ok := preset(id); ok {
			out = append(out, p)
		}
	}
	return out
}

// preset devolve a predefinição id, numa cópia nova.
func preset(id string) (service.ServicePreset, bool) {
	p := service.ServicePreset{ID: id, Port: presetDefaultPort, Manifests: service.ServicePresetManifests(id), ReadyTimeoutSec: service.DefaultServiceReadyTimeoutSec}
	switch id {
	case service.ServicePresetNode:
		p.Name, p.Image, p.ImageSizeMB, p.MemoryMiB = "Node.js", "node:lts-alpine", 68, 512
		p.Command = []string{"node", "server.js"}
		p.Env = []service.ServiceEnv{{Name: "NODE_ENV", Value: "development"}}
		// Com package-lock.json, o Dockerfile gerado usa npm ci (ver
		// installCommand); sem ele, isto.
		p.Install = []string{"npm", "install", "--omit=dev"}
		p.Files = []service.ServiceFile{{Path: "server.js", Content: exampleNode}}
	case service.ServicePresetPython:
		p.Name, p.Image, p.ImageSizeMB, p.MemoryMiB = "Python", "python:3-alpine", 20, 512
		p.Command = []string{"python", "-u", "server.py"}
		p.Env = []service.ServiceEnv{{Name: "PYTHONDONTWRITEBYTECODE", Value: "1"}, {Name: "PYTHONUNBUFFERED", Value: "1"}}
		p.Install = []string{"pip", "install", "--no-cache-dir", "-r", "requirements.txt"}
		p.Files = []service.ServiceFile{{Path: "server.py", Content: examplePython}}
	case service.ServicePresetBun:
		p.Name, p.Image, p.ImageSizeMB, p.MemoryMiB = "Bun", "oven/bun:1-alpine", 81, 512
		p.Command = []string{"bun", "run", "server.ts"}
		p.Install = []string{"bun", "install", "--production"}
		p.Files = []service.ServiceFile{{Path: "server.ts", Content: exampleBun}}
	case service.ServicePresetPHP:
		p.Name, p.Image, p.ImageSizeMB, p.MemoryMiB = "PHP", "php:8-cli-alpine", 49, 256
		// O servidor embutido do PHP lê a porta da linha de comando, não do
		// ambiente: o sh a expande.
		p.Command = []string{"sh", "-c", "php -S 0.0.0.0:$PORT router.php"}
		p.Env = []service.ServiceEnv{{Name: "PHP_CLI_SERVER_WORKERS", Value: "4"}}
		p.Files = []service.ServiceFile{{Path: "router.php", Content: examplePHP}}
	case service.ServicePresetGo:
		p.Name, p.Image, p.ImageSizeMB, p.MemoryMiB = "Go", "golang:1-alpine", 72, 1024
		// O go.sum gravado na imagem pelo build é de root (0644), então go run
		// não consegue atualizá-lo in-place. Copia go.mod/go.sum para /tmp e
		// usa -modfile=/tmp/go.mod; sem go.mod, roda go run puro para manter
		// a mensagem original do Go.
		p.Command = []string{"sh", "-c", "test -f go.mod || exec go run .; cp go.mod /tmp/go.mod && { cp go.sum /tmp/go.sum 2>/dev/null || true; } && exec go run -modfile=/tmp/go.mod ."}
		// Cache e temporários em /var/tmp (em disco, 1777 no Alpine) em vez
		// de /tmp (tmpfs), evitando estourar RAM ao compilar módulos grandes.
		// Sem proxy/toolchain remota: o servidor roda sem buscar da rede.
		p.ReadyTimeoutSec = 120
		p.Env = []service.ServiceEnv{
			{Name: "GOCACHE", Value: "/var/tmp/go-cache"},
			{Name: "GOTMPDIR", Value: "/var/tmp"},
			{Name: "GOTOOLCHAIN", Value: "local"},
			{Name: "GOFLAGS", Value: "-mod=mod"},
			{Name: "GOPROXY", Value: "off"},
		}
		// "all" baixa todo o grafo de módulos (inclusive indiretos que o
		// usuário omitiu do go.mod) e grava o go.sum completo na imagem.
		p.Install = []string{"go", "mod", "download", "all"}
		p.Files = []service.ServiceFile{{Path: "go.mod", Content: exampleGoMod}, {Path: "main.go", Content: exampleGo}}
	default:
		return service.ServicePreset{}, false
	}
	return p, true
}

// installCommand é o comando de instalação das dependências do serviço no modo
// preset: o da pessoa, se ela pôs um; senão o da predefinição — e, no Node,
// npm ci quando há package-lock.json (instala exatamente o que a trava diz).
func installCommand(svc service.MockService) []string {
	if svc.Install != nil {
		return svc.Install
	}
	p, ok := preset(svc.Preset)
	if !ok {
		return nil
	}
	if svc.Preset == service.ServicePresetNode && serviceFile(svc, "package-lock.json") != nil {
		return []string{"npm", "ci", "--omit=dev"}
	}
	return p.Install
}

// presentManifests são os manifestos da predefinição que estão entre os
// arquivos do serviço, na ordem da predefinição.
func presentManifests(svc service.MockService) []service.ServiceFile {
	var out []service.ServiceFile
	for _, name := range service.ServicePresetManifests(svc.Preset) {
		if f := serviceFile(svc, name); f != nil {
			out = append(out, *f)
		}
	}
	return out
}

// serviceFile é o arquivo de caminho p, ou nil.
func serviceFile(svc service.MockService, p string) *service.ServiceFile {
	for i := range svc.Files {
		if svc.Files[i].Path == p {
			return &svc.Files[i]
		}
	}
	return nil
}

// depsDockerfile gera o Dockerfile para instalar dependências de
// uma predefinição. Usa a referência de base (o BuildKit interpreta "FROM
// sha256:…" como repositório) e RUN em forma JSON para evitar shell. O código
// entra depois por cp.
func depsDockerfile(base string, svc service.MockService) string {
	var b strings.Builder
	b.WriteString("FROM " + base + "\n")
	b.WriteString("WORKDIR " + svc.Workdir + "\n")
	names := make([]string, 0, 2)
	for _, f := range presentManifests(svc) {
		names = append(names, f.Path)
	}
	b.WriteString("COPY " + strings.Join(names, " ") + " ./\n")
	if cmd := installCommand(svc); len(cmd) > 0 {
		j, _ := json.Marshal(cmd)
		b.WriteString("RUN " + string(j) + "\n")
	}
	return b.String()
}

// depsDigest é a etiqueta da imagem de dependências: muda com a
// base (o ID), a predefinição, a instalação, a pasta e os manifestos — e não
// com o código, que entra por cp. Os campos vão com o tamanho na frente:
// nenhuma combinação de dois campos imita outra.
func depsDigest(baseID string, svc service.MockService) string {
	h := sha256.New()
	field := func(s string) {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(s)))
		h.Write(n[:])
		h.Write([]byte(s))
	}
	field("dependencias/1")
	field(baseID)
	field(svc.Preset)
	field(svc.Workdir)
	// A internet efetiva da construção entra no resumo: a mesma instalação
	// com e sem rede dá imagens diferentes (a sem rede pode ter passado sem
	// instalar o que precisava de download), e trocar uma pela outra pede
	// construir de novo.
	field(buildNetwork(svc))
	for _, a := range installCommand(svc) {
		field(a)
	}
	field("--")
	for _, f := range presentManifests(svc) {
		field(f.Path)
		field(f.Content)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// buildNetwork é a internet efetiva da construção, como campo do resumo.
func buildNetwork(svc service.MockService) string {
	if svc.BuildNeedsInternet() {
		return service.MockServiceNetworkInternet
	}
	return service.MockServiceNetworkNone
}

// dockerfileDigest gera a tag da imagem no modo dockerfile com base nos
// arquivos, no caminho do Dockerfile e na rede efetiva da construção.
func dockerfileDigest(svc service.MockService) string {
	h := sha256.New()
	field := func(s string) {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(s)))
		h.Write(n[:])
		h.Write([]byte(s))
	}
	field("dockerfile/1")
	field(svc.Dockerfile)
	field(buildNetwork(svc))
	field("--")
	files := slices.Clone(svc.Files)
	slices.SortFunc(files, func(a, b service.ServiceFile) int { return strings.Compare(a.Path, b.Path) })
	for _, f := range files {
		field(f.Path)
		if f.Executable {
			field("x")
		} else {
			field("-")
		}
		field(f.Content)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// Os exemplos: ~25 linhas cada, só a biblioteca padrão, GET /hello em JSON,
// GET /events em SSE (um evento por segundo) e, no Bun, /ws com o eco de
// WebSocket nativo dele. Os textos dentro do código ficam em inglês,
// como o código: é o que a pessoa copia para o projeto dela.

const exampleNode = `// Example server: only the Node.js standard library.
const http = require('node:http');

const port = Number(process.env.PORT || 8080);

const server = http.createServer((req, res) => {
  const { pathname } = new URL(req.url, 'http://localhost');
  if (req.method === 'GET' && pathname === '/hello') {
    res.writeHead(200, { 'Content-Type': 'application/json' });
    res.end(JSON.stringify({ message: 'hello from Node.js' }));
    return;
  }
  if (req.method === 'GET' && pathname === '/events') {
    res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache' });
    let n = 0;
    const timer = setInterval(() => res.write('data: ' + JSON.stringify({ n: n++ }) + '\n\n'), 1000);
    req.on('close', () => clearInterval(timer));
    return;
  }
  res.writeHead(404, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify({ error: 'not found' }));
});

// Listen on 0.0.0.0 (not localhost): Resqui reaches the server through 127.0.0.1.
server.listen(port, '0.0.0.0', () => console.log('listening on 0.0.0.0:' + port));
`

const examplePython = `# Example server: only the Python standard library.
import itertools, json, os, socketserver, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PORT = int(os.environ.get("PORT", "8080"))


class Server(ThreadingHTTPServer):
    def server_bind(self):
        # Skip the DNS lookup of the host name (getfqdn): with no network it
        # takes 5 s before the server listens.
        socketserver.TCPServer.server_bind(self)
        self.server_name, self.server_port = self.server_address[:2]


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        path = self.path.split("?", 1)[0]
        if path not in ("/hello", "/events"):
            return self.send_error(404)
        self.send_response(200)
        self.send_header("Content-Type", "application/json" if path == "/hello" else "text/event-stream")
        self.send_header("Cache-Control", "no-cache")
        self.end_headers()
        if path == "/hello":
            return self.wfile.write(json.dumps({"message": "hello from Python"}).encode())
        try:
            for n in itertools.count():
                self.wfile.write(("data: " + json.dumps({"n": n}) + "\n\n").encode())
                self.wfile.flush()
                time.sleep(1)
        except (BrokenPipeError, ConnectionResetError):
            pass


# Listen on 0.0.0.0 (not localhost): Resqui reaches the server through 127.0.0.1.
print("listening on 0.0.0.0:%d" % PORT, flush=True)
Server(("0.0.0.0", PORT), Handler).serve_forever()
`

const exampleBun = `// Example server: only Bun's built-in APIs.
const port = Number(process.env.PORT ?? 8080);
const encoder = new TextEncoder();

// Listen on 0.0.0.0 (not localhost): Resqui reaches the server through 127.0.0.1.
Bun.serve({
  hostname: "0.0.0.0",
  port,
  fetch(req, server) {
    const { pathname } = new URL(req.url);
    if (pathname === "/ws" && server.upgrade(req)) return;
    if (req.method === "GET" && pathname === "/hello") return Response.json({ message: "hello from Bun" });
    if (req.method === "GET" && pathname === "/events") {
      let timer: ReturnType<typeof setInterval>;
      const body = new ReadableStream({
        start(c) {
          let n = 0;
          timer = setInterval(() => c.enqueue(encoder.encode("data: " + JSON.stringify({ n: n++ }) + "\n\n")), 1000);
        },
        cancel() { clearInterval(timer); },
      });
      return new Response(body, { headers: { "Content-Type": "text/event-stream", "Cache-Control": "no-cache" } });
    }
    return Response.json({ error: "not found" }, { status: 404 });
  },
  websocket: { message(ws, message) { ws.send(message); } },
});
console.log("listening on 0.0.0.0:" + port);
`

const examplePHP = `<?php
// Example router: php -S runs this file for every request.
$path = parse_url($_SERVER['REQUEST_URI'], PHP_URL_PATH);
$method = $_SERVER['REQUEST_METHOD'];

if ($method === 'GET' && $path === '/hello') {
    header('Content-Type: application/json');
    echo json_encode(['message' => 'hello from PHP']);
    return;
}

if ($method === 'GET' && $path === '/events') {
    header('Content-Type: text/event-stream');
    header('Cache-Control: no-cache');
    set_time_limit(0);
    while (ob_get_level() > 0) {
        ob_end_flush();
    }
    for ($n = 0; !connection_aborted(); $n++) {
        echo 'data: ' . json_encode(['n' => $n]) . "\n\n";
        flush();
        sleep(1);
    }
    return;
}

http_response_code(404);
header('Content-Type: application/json');
echo json_encode(['error' => 'not found']);
`

const exampleGoMod = `module example.com/service

go 1.22
`

const exampleGo = `// Example server: only the Go standard library.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /hello", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"message": "hello from Go"})
	})
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		rc := http.NewResponseController(w)
		for n := 0; ; n++ {
			fmt.Fprintf(w, "data: {\"n\":%d}\n\n", n)
			if rc.Flush() != nil {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(time.Second):
			}
		}
	})
	// Listen on 0.0.0.0 (not localhost): Resqui reaches the server through 127.0.0.1.
	log.Printf("listening on 0.0.0.0:%s", port)
	log.Fatal(http.ListenAndServe("0.0.0.0:"+port, mux))
}
`
