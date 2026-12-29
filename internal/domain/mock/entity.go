// Package mock define modelos de domínio para rotas de mock fixas e com código,
// configuração do servidor mock, isolamento do sandbox e programas de mock.
package mock

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type Mock struct {
	ID           string `json:"id"`
	CollectionID string `json:"collectionId"`
	Name         string `json:"name"`
	Method       string `json:"method"`
	// Path é o caminho atendido; um segmento `{{nome}}` casa com qualquer valor.
	Path        string            `json:"path"`
	Status      int               `json:"status"`
	Headers     []shared.KeyValue `json:"headers"`
	Body        string            `json:"body,omitempty"`
	ContentType string            `json:"contentType,omitempty"`
	// DelayMS atrasa a resposta, para exercitar telas de carregamento.
	DelayMS int `json:"delayMs,omitempty"`
	// Kind vazio usa resposta fixa; MockKindCode usa o manipulador em Code.
	Kind string `json:"kind,omitempty"`
	// Code é o JavaScript do manipulador; roda apenas em subprocesso local
	// (resqui mock-worker) e só em coleções confiáveis.
	Code      string           `json:"code,omitempty"`
	Enabled   bool             `json:"enabled"`
	Position  int              `json:"position"`
	CreatedAt shared.Timestamp `json:"createdAt"`
	UpdatedAt shared.Timestamp `json:"updatedAt"`
}

// MockKindCode identifica mocks cuja resposta vem de código JavaScript.
// Resposta fixa usa Kind vazio para manter compatibilidade com registros antigos.
const MockKindCode = "code"

// Limites de código e estado inicial dos mocks (compilados a cada recarga no trabalhador).
const (
	MaxMockCodeBytes      = 64 << 10
	MaxMockCodeTotalBytes = 512 << 10
	MaxMockSeedBytes      = 1 << 20
	// MaxMockSeedDepth espelha o teto do sandbox (internal/adapter/outbound/mockjs)
	// porque o stringify nativo recursa e é quadrático na profundidade.
	MaxMockSeedDepth = 64
)

// IsCode diz se a resposta do mock sai do manipulador em Code.
func (m Mock) IsCode() bool { return m.Kind == MockKindCode }

// UniqueName devolve o primeiro nome livre a partir de base, sem colidir com
// existing (comparação exata após TrimSpace). Se base estiver vazia, usa "Mock".
func UniqueName(base string, existing []string) string {
	root := strings.TrimSpace(base)
	if root == "" {
		root = "Mock"
	}
	used := make(map[string]bool, len(existing))
	for _, n := range existing {
		if clean := strings.TrimSpace(n); clean != "" {
			used[clean] = true
		}
	}
	if !used[root] {
		return root
	}
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s %d", root, n)
		if !used[candidate] {
			return candidate
		}
	}
}

func validateKindAndCode(kind, code string) error {
	if kind != "" && kind != MockKindCode {
		return i18n.Errorf("tipo de mock desconhecido: %q", kind)
	}
	if kind == MockKindCode && len(code) > MaxMockCodeBytes {
		return i18n.Errorf("o código do mock passa do limite de %d KiB", MaxMockCodeBytes>>10)
	}
	return nil
}

// Validate recusa Kind desconhecido, código acima do teto (em mocks com
// código) e nome vazio (necessário para seleção via X-Resqui-Mock).
func (m Mock) Validate() error {
	if err := validateKindAndCode(m.Kind, m.Code); err != nil {
		return err
	}
	if strings.TrimSpace(m.Name) == "" {
		return i18n.New("informe o nome do mock")
	}
	return nil
}

// CodeBytes soma o código dos mocks com código da lista, que é o que conta
// para MaxMockCodeTotalBytes.
func CodeBytes(mocks []*Mock) int {
	total := 0
	for _, m := range mocks {
		if m != nil && m.IsCode() {
			total += len(m.Code)
		}
	}
	return total
}

// ValidateMockCodeTotal recusa o código somado de uma coleção acima de
// MaxMockCodeTotalBytes.
func ValidateMockCodeTotal(total int) error {
	if total > MaxMockCodeTotalBytes {
		return i18n.Errorf("o código dos mocks da coleção passa do limite de %d KiB", MaxMockCodeTotalBytes>>10)
	}
	return nil
}

// ValidateMockSeed valida o estado inicial JSON dos mocks com código: vazio
// (equivale a {}) ou um objeto dentro de MaxMockSeedBytes e MaxMockSeedDepth.
func ValidateMockSeed(seed string) error {
	if seed == "" {
		return nil
	}
	if len(seed) > MaxMockSeedBytes {
		return i18n.Errorf("o estado inicial passa do limite de %d MiB", MaxMockSeedBytes>>20)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(seed), &obj); err != nil || obj == nil {
		return i18n.New("o estado inicial tem de ser o JSON de um objeto")
	}
	if jsonDepth(seed) > MaxMockSeedDepth {
		return i18n.Errorf("o estado inicial passa de %d níveis de aninhamento", MaxMockSeedDepth)
	}
	return nil
}

// jsonDepth conta o maior aninhamento de objetos e listas de um texto
// JSON já validado: {} é 1, {"a":[1]} é 2. Lê token a token, sem montar a
// árvore, e para de contar ao passar de MaxMockSeedDepth.
func jsonDepth(text string) int {
	dec := json.NewDecoder(strings.NewReader(text))
	cur, maxDepth := 0, 0
	for {
		tok, err := dec.Token()
		if err != nil {
			return maxDepth
		}
		switch tok {
		case json.Delim('{'), json.Delim('['):
			cur++
			maxDepth = max(maxDepth, cur)
			if maxDepth > MaxMockSeedDepth {
				return maxDepth
			}
		case json.Delim('}'), json.Delim(']'):
			cur--
		}
	}
}

// Sanitized normaliza os campos do mock para faixas válidas e descarta Code
// em mocks de resposta fixa para não pesar no teto, exportação ou contexto de IA.
func (m Mock) Sanitized() Mock {
	m.Name = strings.TrimSpace(m.Name)
	if !m.IsCode() {
		m.Code = ""
	}
	m.Method = strings.ToUpper(strings.TrimSpace(m.Method))
	if m.Method == "" {
		m.Method = "GET"
	}
	if m.Status < 100 || m.Status > 599 {
		m.Status = 200
	}
	if m.DelayMS < 0 || m.DelayMS > 60_000 {
		m.DelayMS = 0
	}
	if m.ContentType == "" {
		m.ContentType = "application/json"
	}
	if m.Headers == nil {
		m.Headers = []shared.KeyValue{}
	}
	return m
}

type MockConfig struct {
	Enabled      bool   `json:"enabled"`
	CollectionID string `json:"collectionId"`
	Port         int    `json:"port"`
	// Seed é o objeto JSON inicial compartilhado (ctx.state) dos mocks com código.
	Seed string `json:"seed,omitempty"`
	// ProxyEnabled encaminha para ProxyURL as requisições que não casam com
	// nenhum mock nem serviço da coleção.
	ProxyEnabled bool `json:"proxyEnabled,omitempty"`
	// ProxyURL é a URL base HTTP/HTTPS do servidor upstream de fallback.
	ProxyURL string `json:"proxyUrl,omitempty"`
}

// MaxMockProxyURLBytes limita o tamanho da URL de proxy fallback.
const MaxMockProxyURLBytes = 2048

// ValidateMockProxyURL confere a URL upstream de fallback do mock: vazia é
// permitida; preenchida precisa ser HTTP ou HTTPS válida, com host, sem
// caracteres de controle e dentro do limite de tamanho.
func ValidateMockProxyURL(raw string) error {
	if !utf8.ValidString(raw) || strings.ContainsFunc(raw, unicode.IsControl) {
		return i18n.New("a URL de proxy do mock precisa ser texto sem caracteres de controle")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if len(raw) > MaxMockProxyURLBytes {
		return i18n.Errorf("a URL de proxy do mock passa de %d bytes", MaxMockProxyURLBytes)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return i18n.Errorf("URL de proxy do mock inválida: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return i18n.New("a URL de proxy do mock deve começar com http:// ou https:// e informar o host")
	}
	return nil
}

// DefaultMockConfig é a configuração de quem nunca ligou o mock.
func DefaultMockConfig() MockConfig { return MockConfig{Port: 8081} }

// Sanitized recusa porta fora de faixa e desliga um mock sem coleção.
func (m MockConfig) Sanitized() MockConfig {
	if m.Port < 1 || m.Port > 65535 {
		m.Port = DefaultMockConfig().Port
	}
	m.ProxyURL = strings.TrimSpace(m.ProxyURL)
	if m.CollectionID == "" {
		m.Enabled = false
	}
	return m
}
