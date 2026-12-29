// Package preferences guarda as preferências do computador (fora dos bancos
// por workspace) em os.UserConfigDir()/resqui/config.json: exposição na rede
// local (network), transporte global HTTP/TLS (transport) e verificação de
// atualizações (update).
//
// Arquivo ausente, ilegível ou inválido sempre cai nos padrões seguros
// (network.allowLAN = false).
package preferences

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/network"
	domupdate "github.com/lasfh/resqui/internal/domain/update"
)

// ConfigFile é o nome do arquivo centralizado de preferências do usuário,
// dentro do diretório de configuração do Resqui.
const ConfigFile = "config.json"

// maxFileBytes é o maior arquivo que vale a pena ler. Maior que isso,
// algo estranho foi escrito ali e valem os padrões seguros.
const maxFileBytes = 64 << 10

// Config reúne todas as preferências do computador persistidas em config.json.
type Config struct {
	Network   network.Settings          `json:"network"`
	Transport network.TransportSettings `json:"transport,omitempty"`
	Update    domupdate.Settings        `json:"update,omitempty"`
}

func defaultConfig() Config {
	return Config{
		Network: network.Settings{AllowLAN: false},
	}
}

// Store lê e grava config.json de forma atômica e segura para uso concorrente.
// Entre processos (o app e a extensão), a escrita em arquivo temporário com
// os.Rename garante que quem lê vê sempre o arquivo antigo ou o novo inteiro.
type Store struct {
	path string
	// mu serializa leitura-modificação-escrita neste processo para que gravar
	// uma seção não sobrescreva a atualização simultânea de outra.
	mu sync.Mutex
}

// New devolve o repositório de preferências em dir (o diretório de
// configuração do Resqui). Com dir vazio, lê sempre os padrões seguros e
// recusa gravar.
func New(dir string) *Store {
	if dir == "" {
		return &Store{}
	}
	return &Store{path: filepath.Join(dir, ConfigFile)}
}

// Path é o caminho do config.json; vazio quando não há onde guardá-lo.
func (s *Store) Path() string { return s.path }

// Read lê config.json e devolve o motivo quando ele não pode ser usado.
// Ausente vale os padrões seguros sem erro; ilegível, inválido ou grande demais
// também devolve os padrões seguros acompanhados do erro.
func (s *Store) Read() (Config, error) {
	return s.readLocked()
}

func (s *Store) readLocked() (Config, error) {
	def := defaultConfig()
	if s.path == "" {
		return def, nil
	}
	f, err := os.Open(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return def, nil
	}
	if err != nil {
		return def, i18n.Errorf("ler a configuração do usuário: %w", err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return def, i18n.Errorf("ler a configuração do usuário: %w", err)
	}
	if len(b) > maxFileBytes {
		return def, i18n.Errorf("a configuração do usuário passa de %d KiB", maxFileBytes>>10)
	}
	cfg := defaultConfig()
	if err := json.Unmarshal(b, &cfg); err != nil {
		return def, i18n.Errorf("ler a configuração do usuário: %w", err)
	}
	cfg.Transport = cfg.Transport.Sanitized()
	if err := cfg.Transport.Validate(); err != nil {
		return def, err
	}
	return cfg, nil
}

// AllowLAN devolve se a exposição na rede está ligada. Ausente ou ilegível
// vale sempre false (falha fechada em localhost).
func (s *Store) AllowLAN() bool {
	cfg, err := s.Read()
	if err != nil {
		return false
	}
	return cfg.Network.AllowLAN
}

// SetAllowLAN grava a preferência de exposição na rede preservando as demais
// seções do config.json.
func (s *Store) SetAllowLAN(allow bool) error {
	return s.update(func(cfg *Config) {
		cfg.Network.AllowLAN = allow
	})
}

// Transport devolve as configurações globais de proxy, CA extra e mTLS.
func (s *Store) Transport() network.TransportSettings {
	cfg, err := s.Read()
	if err != nil {
		return network.TransportSettings{}
	}
	return cfg.Transport.Sanitized()
}

// SetTransport valida e grava as configurações globais de proxy, CA extra e
// mTLS preservando as demais seções do config.json.
func (s *Store) SetTransport(t network.TransportSettings) error {
	t = t.Sanitized()
	if err := t.Validate(); err != nil {
		return err
	}
	return s.update(func(cfg *Config) {
		cfg.Transport = t
	})
}

// UpdateCheckEnabled informa se a verificação automática de novas versões está
// ligada. Ausente ou ilegível vale true (padrão).
func (s *Store) UpdateCheckEnabled() bool {
	cfg, err := s.Read()
	if err != nil {
		return true
	}
	return cfg.Update.Enabled()
}

// SetUpdateCheckEnabled grava a preferência de verificação de atualizações
// preservando as demais seções do config.json.
func (s *Store) SetUpdateCheckEnabled(enabled bool) error {
	return s.update(func(cfg *Config) {
		v := enabled
		cfg.Update.CheckEnabled = &v
	})
}

func (s *Store) update(fn func(*Config)) error {
	if s.path == "" {
		return i18n.New("o sistema não diz onde fica a configuração do usuário: não há onde guardar a escolha")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.readLocked()
	if err != nil {
		// Se o arquivo existente estiver corrompido, parte dos padrões seguros.
		cfg = defaultConfig()
	}
	fn(&cfg)

	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return i18n.Errorf("gravar a configuração do usuário: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return i18n.Errorf("gravar a configuração do usuário: %w", err)
	}
	tmpName := tmp.Name()
	fail := func(err error) error {
		tmp.Close()
		os.Remove(tmpName)
		return i18n.Errorf("gravar a configuração do usuário: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return fail(err)
	}
	if _, err := tmp.Write(b); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return i18n.Errorf("gravar a configuração do usuário: %w", err)
	}
	// No Windows, os.Rename troca o arquivo existente; nos demais, rename(2)
	// já é atômico.
	if err := os.Rename(tmpName, s.path); err != nil {
		os.Remove(tmpName)
		return i18n.Errorf("gravar a configuração do usuário: %w", err)
	}
	return nil
}
