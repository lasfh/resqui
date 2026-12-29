// Servidor de teste dos serviços em contêiner: faz o papel do servidor que a
// pessoa escreveria em qualquer linguagem. Binário Go estático, importado
// numa imagem só com ele (docker import) pelos testes de
// internal/servico/conteiner_test.go — nada de registro. Porte do srv de
// poc/sv-ciclo e do cmd/servidor de poc/sv-ingresso.
//
// Variáveis: PORT (8080), DELAY_MS antes de escutar, IGNORE_TERM=1 ignora o
// SIGTERM. Opção -escutar <endereço> troca o 0.0.0.0:$PORT (o caso do
// servidor preso a [::1]).
//
// Rotas: /ok, /sse?n=&ms=, /ws (eco), /sair?codigo=, /comer (aloca até o
// OOM), /interfaces, /arquivo?p=, /gravar?p=&v= (grava v em p, criando as
// pastas: o mock que guarda estado ao lado do código), /ambiente?nome=,
// /filho-orfao (deixa um neto órfão, que a guarda tem de colher), /zumbis
// (os processos Z que o /proc mostra).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

func inteiro(r *http.Request, nome string, padrao int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(nome)); err == nil {
		return v
	}
	return padrao
}

func main() {
	escutar := flag.String("escutar", "", "endereço de escuta (padrão 0.0.0.0:$PORT)")
	filho := flag.Bool("filho", false, "uso interno do /filho-orfao")
	intermediario := flag.Bool("intermediario", false, "uso interno do /filho-orfao")
	flag.Parse()
	if *intermediario {
		// Sobe o filho e sai na hora: o filho fica órfão.
		eu, _ := os.Executable()
		if err := exec.Command(eu, "-filho").Start(); err != nil {
			os.Exit(1)
		}
		return
	}
	if *filho {
		// O filho do /filho-orfao: sai logo, e o pai já não existe para
		// colhê-lo — vira zumbi até a guarda (PID 1) o colher.
		time.Sleep(200 * time.Millisecond)
		return
	}
	porta := os.Getenv("PORT")
	if porta == "" {
		porta = "8080"
	}
	fmt.Fprintf(os.Stderr, "servidor de teste: pid %d uid %d\n", os.Getpid(), os.Getuid())
	if ms, _ := strconv.Atoi(os.Getenv("DELAY_MS")); ms > 0 {
		time.Sleep(time.Duration(ms) * time.Millisecond)
	}
	sinais := make(chan os.Signal, 1)
	signal.Notify(sinais, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		s := <-sinais
		fmt.Fprintln(os.Stderr, "servidor de teste: sinal", s)
		if os.Getenv("IGNORE_TERM") == "1" && s == syscall.SIGTERM {
			select {}
		}
		os.Exit(0)
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		fmt.Println("pedido", r.Method, r.URL.Path)
		io.WriteString(w, "ok")
	})
	mux.HandleFunc("/sse", func(w http.ResponseWriter, r *http.Request) {
		n, ms := inteiro(r, "n", 3), inteiro(r, "ms", 50)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		rc := http.NewResponseController(w)
		for i := range n {
			if i > 0 {
				select {
				case <-time.After(time.Duration(ms) * time.Millisecond):
				case <-r.Context().Done():
					return
				}
			}
			fmt.Fprintf(w, "id: %d\ndata: %d\n\n", i, i)
			if rc.Flush() != nil {
				return
			}
		}
	})
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := context.Background()
		for {
			t, m, err := c.Read(ctx)
			if err != nil {
				return
			}
			if err := c.Write(ctx, t, m); err != nil {
				return
			}
		}
	})
	mux.HandleFunc("/sair", func(w http.ResponseWriter, r *http.Request) {
		codigo := inteiro(r, "codigo", 3)
		io.WriteString(w, "saindo")
		go func() {
			time.Sleep(50 * time.Millisecond)
			os.Exit(codigo)
		}()
	})
	mux.HandleFunc("/comer", func(w http.ResponseWriter, r *http.Request) {
		var blocos [][]byte
		for {
			b := make([]byte, 8<<20)
			for i := range b {
				b[i] = 1
			}
			blocos = append(blocos, b)
			fmt.Println("alocado MiB:", len(blocos)*8)
		}
	})
	mux.HandleFunc("/interfaces", func(w http.ResponseWriter, r *http.Request) {
		ifs, _ := net.Interfaces()
		var out []string
		for _, i := range ifs {
			as, _ := i.Addrs()
			var s []string
			for _, a := range as {
				s = append(s, a.String())
			}
			out = append(out, i.Name+"="+strings.Join(s, ","))
		}
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/arquivo", func(w http.ResponseWriter, r *http.Request) {
		b, err := os.ReadFile(r.URL.Query().Get("p"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.Write(b)
	})
	mux.HandleFunc("/gravar", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("p")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := os.WriteFile(p, []byte(r.URL.Query().Get("v")), 0o644); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		io.WriteString(w, "ok")
	})
	mux.HandleFunc("/ambiente", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, os.Getenv(r.URL.Query().Get("nome")))
	})
	mux.HandleFunc("/filho-orfao", func(w http.ResponseWriter, r *http.Request) {
		// Um intermediário que sai na hora deixa o neto órfão (a imagem não
		// tem shell: o próprio servidor faz os dois papéis).
		eu, _ := os.Executable()
		if err := exec.Command(eu, "-intermediario").Run(); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		io.WriteString(w, "ok")
	})
	mux.HandleFunc("/zumbis", func(w http.ResponseWriter, r *http.Request) {
		n := 0
		stats, _ := filepath.Glob("/proc/[0-9]*/stat")
		for _, p := range stats {
			b, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			if i := strings.LastIndexByte(string(b), ')'); i >= 0 && strings.HasPrefix(string(b[i+1:]), " Z") {
				n++
			}
		}
		io.WriteString(w, strconv.Itoa(n))
	})

	addr := *escutar
	if addr == "" {
		addr = "0.0.0.0:" + porta
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("servidor de teste escutando em", ln.Addr())
	log.Fatal(http.Serve(ln, mux))
}
