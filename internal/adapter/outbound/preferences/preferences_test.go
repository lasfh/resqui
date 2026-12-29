package preferences

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/domain/network"
)

func TestStoreCentralizesAndPreservesSections(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "resqui")
	s := New(dir)

	if s.AllowLAN() {
		t.Fatalf("sem arquivo esperava allowLAN=false, obtido %v", s.AllowLAN())
	}

	if err := s.SetAllowLAN(true); err != nil {
		t.Fatalf("SetAllowLAN(true): %v", err)
	}

	// Outra instância lê as seções do mesmo config.json.
	other := New(dir)
	cfg, err := other.Read()
	if err != nil {
		t.Fatalf("Read(): %v", err)
	}
	if !cfg.Network.AllowLAN {
		t.Fatalf("config inesperada: %+v", cfg)
	}

	// Transport coexiste no mesmo config.json sem sobrescrever network.
	tr := network.TransportSettings{
		ProxyURL:    "http://127.0.0.1:8888",
		NoProxy:     "localhost",
		ExtraCAFile: "/tmp/ca.pem",
	}
	if err := s.SetTransport(tr); err != nil {
		t.Fatalf("SetTransport: %v", err)
	}
	if err := s.SetAllowLAN(false); err != nil {
		t.Fatalf("SetAllowLAN(false): %v", err)
	}
	gotTr := other.Transport()
	if gotTr.ProxyURL != tr.ProxyURL || gotTr.NoProxy != tr.NoProxy || gotTr.ExtraCAFile != tr.ExtraCAFile {
		t.Fatalf("transport inesperado após SetAllowLAN: %+v", gotTr)
	}
	if other.AllowLAN() {
		t.Fatalf("network alterado após SetTransport: allowLAN=%v", other.AllowLAN())
	}

	if !other.UpdateCheckEnabled() {
		t.Fatalf("esperava UpdateCheckEnabled()=true por padrão")
	}
	if err := s.SetUpdateCheckEnabled(false); err != nil {
		t.Fatalf("SetUpdateCheckEnabled(false): %v", err)
	}
	if other.UpdateCheckEnabled() {
		t.Fatalf("esperava UpdateCheckEnabled()=false após gravar")
	}
	if got := other.Transport(); got.ProxyURL != tr.ProxyURL {
		t.Fatalf("transport alterado após SetUpdateCheckEnabled: %+v", got)
	}
	if err := s.SetUpdateCheckEnabled(true); err != nil {
		t.Fatalf("SetUpdateCheckEnabled(true): %v", err)
	}
	if !other.UpdateCheckEnabled() {
		t.Fatalf("esperava UpdateCheckEnabled()=true após reativar")
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(s.Path())
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("permissão do arquivo = %v, %v", info.Mode().Perm(), err)
		}
		info, err = os.Stat(dir)
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("permissão do diretório = %v, %v", info.Mode().Perm(), err)
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != ConfigFile {
		t.Errorf("esperava apenas %s no diretório, obtido %v", ConfigFile, entries)
	}
}

func TestStoreIgnoresUnknownSection(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := New(dir)

	// Uma seção desconhecida em config.json continua sendo ignorada sem falhar.
	if err := os.WriteFile(p.Path(), []byte(`{"outraSecao":{"ativo":true},"network":{"allowLAN":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := p.Read()
	if err != nil {
		t.Fatalf("Read() erro = %v", err)
	}
	if !cfg.Network.AllowLAN {
		t.Fatalf("config inesperada para arquivo com seção desconhecida: %+v", cfg)
	}
}

func TestStoreUnreadableFileFailsClosed(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"não é JSON":      "processo",
		"lista":           `["process"]`,
		"grande demais":   `{"network":{"allowLAN":true` + strings.Repeat(" ", maxFileBytes) + `}}`,
		"objeto truncado": `{"network":{"allowLAN":true}`,
		"proxy inválido":  `{"transport":{"proxyUrl":"ftp://invalido"}}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, ConfigFile), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			s := New(dir)
			if s.AllowLAN() {
				t.Errorf("esperava allowLAN=false, obtido %v", s.AllowLAN())
			}
			if cfg, err := s.Read(); err == nil || cfg.Network.AllowLAN {
				t.Errorf("Read() = %+v, %v", cfg, err)
			}
		})
	}

	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ConfigFile), 0o700); err != nil {
		t.Fatal(err)
	}
	s := New(dir)
	if s.AllowLAN() {
		t.Errorf("diretório no lugar do arquivo: allowLAN=%v", s.AllowLAN())
	}
}

func TestStoreWithoutDir(t *testing.T) {
	t.Parallel()
	empty := New("")
	if empty.Path() != "" || empty.AllowLAN() {
		t.Errorf("sem diretório: path=%q allowLAN=%v", empty.Path(), empty.AllowLAN())
	}
	if err := empty.SetAllowLAN(true); err == nil {
		t.Error("SetAllowLAN gravou sem diretório")
	}
}

func TestStoreConcurrencyNeverCorruptsFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := New(dir)

	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(2)
		go func(n int) {
			defer wg.Done()
			if err := s.SetAllowLAN(n%2 == 0); err != nil {
				t.Error(err)
			}
		}(i)
		go func(n int) {
			defer wg.Done()
			url := "http://127.0.0.1:8888"
			if n%2 == 0 {
				url = "http://127.0.0.1:9999"
			}
			if err := s.SetTransport(network.TransportSettings{ProxyURL: url}); err != nil {
				t.Error(err)
			}
		}(i)
	}

	reader := New(dir)
	for range 200 {
		if _, err := reader.Read(); err != nil {
			t.Fatalf("leitura no meio das gravações falhou: %v", err)
		}
	}
	wg.Wait()
}
