// Package update define as entidades, regras de comparação de versão e
// saneamento de URLs da verificação de novas versões do Resqui.
package update

import (
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Settings guarda a preferência do computador para verificação automática de
// novas versões em config.json.
type Settings struct {
	CheckEnabled *bool `json:"checkEnabled,omitempty"`
}

// Enabled devolve true por padrão quando CheckEnabled ainda não foi gravado.
func (s Settings) Enabled() bool {
	return s.CheckEnabled == nil || *s.CheckEnabled
}

// ToggleRequest é o corpo de PUT /api/update.
type ToggleRequest struct {
	Enabled bool `json:"enabled"`
}

// Release representa a última versão estável publicada.
type Release struct {
	Version     string    `json:"version"`
	URL         string    `json:"url"`
	PublishedAt time.Time `json:"publishedAt,omitempty"`
}

// Status descreve o estado atual da verificação de atualizações para a API/UI.
type Status struct {
	CurrentVersion  string     `json:"currentVersion"`
	Enabled         bool       `json:"enabled"`
	Available       bool       `json:"available"`
	Managed         bool       `json:"managed"`
	UpdateAvailable bool       `json:"updateAvailable"`
	LatestVersion   string     `json:"latestVersion,omitempty"`
	ReleaseURL      string     `json:"releaseUrl,omitempty"`
	CheckedAt       *time.Time `json:"checkedAt,omitempty"`
	LastError       string     `json:"lastError,omitempty"`
}

// NormalizeVersion remove espaços e um único prefixo "v" ou "V".
func NormalizeVersion(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) > 0 && (s[0] == 'v' || s[0] == 'V') {
		s = s[1:]
	}
	return s
}

type semver struct {
	major int
	minor int
	patch int
	pre   []string
}

func parseSemver(raw string) (semver, bool) {
	s := NormalizeVersion(raw)
	if s == "" {
		return semver{}, false
	}
	// Ignora build metadata (+...), que não participa da precedência SemVer.
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var prePart string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		prePart = s[idx+1:]
		if prePart == "" {
			return semver{}, false
		}
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 2 && len(parts) != 3 {
		return semver{}, false
	}
	nums := [3]int{}
	for i, p := range parts {
		n, ok := parseNonNegativeInt(p)
		if !ok {
			return semver{}, false
		}
		nums[i] = n
	}
	var pre []string
	if prePart != "" {
		pre = strings.Split(prePart, ".")
		for _, p := range pre {
			if p == "" {
				return semver{}, false
			}
		}
	}
	return semver{
		major: nums[0],
		minor: nums[1],
		patch: nums[2],
		pre:   pre,
	}, true
}

func parseNonNegativeInt(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// CompareVersions compara duas versões SemVer (aceitando major.minor como
// major.minor.0 e prefixo "v"/"V"). Devolve (-1, 0 ou 1, true) ou (0, false)
// quando alguma versão não pode ser interpretada.
func CompareVersions(a, b string) (int, bool) {
	va, ok := parseSemver(a)
	if !ok {
		return 0, false
	}
	vb, ok := parseSemver(b)
	if !ok {
		return 0, false
	}
	if cmp := compareInt(va.major, vb.major); cmp != 0 {
		return cmp, true
	}
	if cmp := compareInt(va.minor, vb.minor); cmp != 0 {
		return cmp, true
	}
	if cmp := compareInt(va.patch, vb.patch); cmp != 0 {
		return cmp, true
	}
	return comparePrerelease(va.pre, vb.pre), true
}

func compareInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func comparePrerelease(a, b []string) int {
	if len(a) == 0 && len(b) == 0 {
		return 0
	}
	if len(a) == 0 {
		return 1
	}
	if len(b) == 0 {
		return -1
	}
	limit := min(len(a), len(b))
	for i := range limit {
		if a[i] == b[i] {
			continue
		}
		na, aNum := parseNonNegativeInt(a[i])
		nb, bNum := parseNonNegativeInt(b[i])
		switch {
		case aNum && bNum:
			return compareInt(na, nb)
		case aNum:
			return -1
		case bNum:
			return 1
		default:
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return compareInt(len(a), len(b))
}

// IsNewer informa se latest é estritamente mais nova que current.
func IsNewer(current, latest string) bool {
	cmp, ok := CompareVersions(latest, current)
	return ok && cmp > 0
}

// SanitizeReleaseURL aceita apenas links HTTPS para domínios oficiais do
// projeto, evitando redirecionar o usuário para destinos inesperados.
func SanitizeReleaseURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" {
		return ""
	}
	switch strings.ToLower(u.Hostname()) {
	case "github.com", "resqui.com", "www.resqui.com":
		return s
	default:
		return ""
	}
}
