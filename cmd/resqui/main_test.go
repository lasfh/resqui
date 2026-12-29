package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestInterfaceURL(t *testing.T) {
	cases := []struct {
		name string
		addr string
		want string
	}{
		{name: "loopback", addr: "127.0.0.1:8080", want: "http://localhost:8080"},
		{name: "loopback ipv6", addr: "[::1]:8080", want: "http://localhost:8080"},
		{name: "ip de rede", addr: "192.168.0.5:8080", want: "http://192.168.0.5:8080"},
		{name: "wildcard ipv4", addr: "0.0.0.0:8080", want: "http://localhost:8080"},
		{name: "wildcard vazio", addr: ":8080", want: "http://localhost:8080"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := interfaceURL(c.addr); got != c.want {
				t.Errorf("interfaceURL = %q, quer %q", got, c.want)
			}
		})
	}
}

func TestRunningInstanceURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/auth/code" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-Resqui-Token") != "tok-mestre" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"code":"codigo-xyz"}`))
	}))
	defer srv.Close()

	addr := strings.TrimPrefix(srv.URL, "http://")
	want := interfaceURL(addr)
	if got := runningInstanceURL(addr, "tok-mestre"); got != want+"/auth/callback?code=codigo-xyz" {
		t.Errorf("com token válido = %q, quer %q", got, want+"/auth/callback?code=codigo-xyz")
	}
	if got := runningInstanceURL(addr, "errado"); got != want {
		t.Errorf("fallback com recusa = %q, quer %q", got, want)
	}
	if got := runningInstanceURL(addr, ""); got != want {
		t.Errorf("sem token = %q, quer %q", got, want)
	}
}

func TestIsInstanceRunning(t *testing.T) {
	resqui := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"service":"resqui","status":"ok"}`))
	}))
	defer resqui.Close()

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"service":"outra-coisa"}`))
	}))
	defer other.Close()

	nonJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html>um servidor web qualquer</html>"))
	}))
	defer nonJSON.Close()

	resquiAddr := strings.TrimPrefix(resqui.URL, "http://")
	cases := []struct {
		name string
		addr string
		want bool
	}{
		{"outra instância do resqui", resquiAddr, true},
		{"outro serviço na porta", strings.TrimPrefix(other.URL, "http://"), false},
		{"servidor que não fala JSON", strings.TrimPrefix(nonJSON.URL, "http://"), false},
		{"nada escutando", "127.0.0.1:1", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isInstanceRunning(c.addr); got != c.want {
				t.Errorf("isInstanceRunning(%q) = %v, quer %v", c.addr, got, c.want)
			}
		})
	}
}

func TestValidateListenAddr(t *testing.T) {
	t.Parallel()
	cases := []struct {
		addr     string
		accepted bool
	}{
		{"127.0.0.1:7378", true},
		{"127.0.0.1:0", true},
		{"localhost:7378", true},
		{"[::1]:7378", true},
		{":7378", false},
		{"0.0.0.0:7378", false},
		{"[::]:7378", false},
		{"192.168.1.10:7378", false},
		{"8.8.8.8:7378", false},
	}
	for _, c := range cases {
		t.Run(c.addr, func(t *testing.T) {
			t.Parallel()
			err := validateListenAddr(c.addr)
			if (err == nil) != c.accepted {
				t.Errorf("validateListenAddr(%q) erro = %v, aceito quer %v", c.addr, err, c.accepted)
			}
		})
	}
}

func TestFriendlyAddr(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:8080": "127.0.0.1:8080",
		":8080":          "localhost:8080",
		"0.0.0.0:8080":   "localhost:8080",
		"[::]:8080":      "localhost:8080",
	}
	for in, want := range cases {
		if got := friendlyAddr(in); got != want {
			t.Errorf("friendlyAddr(%q) = %q, quer %q", in, got, want)
		}
	}
}

// Apenas o diretório padrão tem permissão ajustada para 0700; caminhos de -db são preservados.
func TestPrepareDataDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permissões de arquivo do Unix")
	}
	mode := func(path string) os.FileMode {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode().Perm()
	}

	defaultDir := filepath.Join(t.TempDir(), "resqui")
	if err := prepareDataDir(filepath.Join(defaultDir, "resqui.db"), defaultDir); err != nil {
		t.Fatal(err)
	}
	if m := mode(defaultDir); m != 0o700 {
		t.Errorf("diretório padrão novo = %o, quer 700", m)
	}

	if err := os.Chmod(defaultDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := prepareDataDir(filepath.Join(defaultDir, "resqui.db"), defaultDir); err != nil {
		t.Fatal(err)
	}
	if m := mode(defaultDir); m != 0o700 {
		t.Errorf("diretório padrão antigo = %o, quer 700", m)
	}

	otherDir := filepath.Join(t.TempDir(), "projeto")
	if err := os.Mkdir(otherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := prepareDataDir(filepath.Join(otherDir, "testes.db"), defaultDir); err != nil {
		t.Fatal(err)
	}
	if m := mode(otherDir); m != 0o755 {
		t.Errorf("diretório de -db = %o, deveria continuar 755", m)
	}

	// Sem diretório padrão, o banco cai na pasta atual, que não pertence ao Resqui.
	if err := os.Chmod(otherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := prepareDataDir(filepath.Join(otherDir, "resqui.db"), ""); err != nil {
		t.Fatal(err)
	}
	if m := mode(otherDir); m != 0o755 {
		t.Errorf("sem diretório padrão, a pasta = %o, deveria continuar 755", m)
	}
}

func TestTokenSource(t *testing.T) {
	if got := tokenSource("abc", "do-ambiente", "/dados/resqui.db"); got != "flag -token" {
		t.Errorf("token informado: %q", got)
	}
	if got := tokenSource("", "do-ambiente", "/dados/resqui.db"); got != "variável RESQUI_TOKEN" {
		t.Errorf("token do ambiente: %q", got)
	}
	if got := tokenSource("", "", filepath.Join("dados", "resqui.db")); got != filepath.Join("dados", "token") {
		t.Errorf("token do disco: %q", got)
	}
}

func TestSetUserAgentVersion(t *testing.T) {
	prev := version
	t.Cleanup(func() {
		version = prev
		httpclient.SetUserAgent("")
	})
	version = "9.8.7"
	setUserAgentVersion()
	if ua := httpclient.UserAgent(); ua != "resqui/9.8.7" {
		t.Errorf("User-Agent = %q, quer resqui/9.8.7", ua)
	}
}

type fakeStatsReader struct {
	stats shared.Stats
	err   error
	ctx   context.Context
}

func (f *fakeStatsReader) Stats(ctx context.Context) (shared.Stats, error) {
	f.ctx = ctx
	return f.stats, f.err
}

func TestTrayStats(t *testing.T) {
	ctx := context.WithValue(t.Context(), contextKey{}, "o do indicador")
	activeRuns := func() int64 { return 7 }

	var h contextRecordingHandler
	db := &fakeStatsReader{stats: shared.Stats{Collections: 2, Folders: 9, Requests: 5, History: 9}}
	collections, requests, runs := trayStats(db, activeRuns, slog.New(&h))(ctx)
	if collections != 2 || requests != 5 || runs != 7 {
		t.Errorf("números = %d coleções, %d requisições, %d execuções; quer 2, 5 e 7", collections, requests, runs)
	}
	if db.ctx != ctx {
		t.Error("a leitura do banco não recebeu o contexto do indicador")
	}
	if len(h.records) != 0 {
		t.Errorf("%d registros no log sem falha nenhuma", len(h.records))
	}

	db = &fakeStatsReader{stats: shared.Stats{Collections: 2, Requests: 5}, err: errors.New("banco fechado")}
	collections, requests, runs = trayStats(db, activeRuns, slog.New(&h))(ctx)
	if collections != 0 || requests != 0 || runs != 7 {
		t.Errorf("com a leitura falhando: %d coleções, %d requisições, %d execuções; quer 0, 0 e 7", collections, requests, runs)
	}
	if len(h.records) != 1 {
		t.Fatalf("%d registros no log, quer 1", len(h.records))
	}
	r := h.records[0]
	if r.Level != slog.LevelDebug || r.Message != "não foi possível ler as estatísticas" {
		t.Errorf("registro = %s %q", r.Level, r.Message)
	}
	fields := map[string]string{}
	r.Attrs(func(a slog.Attr) bool {
		fields[a.Key] = a.Value.String()
		return true
	})
	if len(fields) != 1 || fields["error"] != "banco fechado" {
		t.Errorf("campos do registro = %v, quer só error=banco fechado", fields)
	}
	if got := h.contexts[0].Value(contextKey{}); got != "o do indicador" {
		t.Errorf("o registro chegou com %v no contexto, quer o valor posto no do indicador: não é o contexto recebido", got)
	}
}

func TestShouldOpenBrowser(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		open         bool
		openExplicit bool
		managed      bool
		noTray       bool
		devCORS      bool
		hasUI        bool
		want         bool
	}{
		{"padrao com UI e bandeja", true, false, false, false, false, true, true},
		{"explicitamente desativado", false, true, false, false, false, true, false},
		{"headless com -no-tray", true, false, false, true, false, true, false},
		{"-no-tray com -open explicito", true, true, false, true, false, true, true},
		{"modo -dev com padrao", true, false, false, false, true, true, false},
		{"modo -dev com -open explicito", true, true, false, false, true, true, true},
		{"modo -managed nunca abre", true, true, true, false, false, true, false},
		{"sem UI embutida", true, true, false, false, false, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := shouldOpenBrowser(c.open, c.openExplicit, c.managed, c.noTray, c.devCORS, c.hasUI); got != c.want {
				t.Errorf("shouldOpenBrowser(%+v) = %v, quer %v", c, got, c.want)
			}
		})
	}
}
