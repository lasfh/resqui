package updatecheck

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	domupdate "github.com/lasfh/resqui/internal/domain/update"
)

const (
	// DefaultEndpoint é o endpoint público da última release estável no GitHub.
	DefaultEndpoint = "https://api.github.com/repos/lasfh/resqui/releases/latest"
	// DefaultFallbackURL é o link usado quando html_url falha no saneamento.
	DefaultFallbackURL = "https://github.com/lasfh/resqui/releases/latest"

	maxResponseBytes = 256 << 10
	requestTimeout   = 10 * time.Second
)

// GitHubClient consulta a API pública de releases do GitHub com timeout e teto
// de tamanho de resposta.
type GitHubClient struct {
	endpoint  string
	userAgent string
	client    *http.Client
}

// NewGitHubClient cria um cliente pronto para consultar a última release.
func NewGitHubClient(version string) *GitHubClient {
	ua := "resqui"
	if v := strings.TrimSpace(version); v != "" {
		ua = "resqui/" + v
	}
	return &GitHubClient{
		endpoint:  DefaultEndpoint,
		userAgent: ua,
		client:    &http.Client{Timeout: requestTimeout},
	}
}

// WithEndpoint troca o endpoint consultado (útil para testes).
func (c *GitHubClient) WithEndpoint(endpoint string) *GitHubClient {
	c.endpoint = endpoint
	return c
}

// WithHTTPClient troca o http.Client usado (útil para testes).
func (c *GitHubClient) WithHTTPClient(client *http.Client) *GitHubClient {
	c.client = client
	return c
}

type githubRelease struct {
	TagName     string    `json:"tag_name"`
	HTMLURL     string    `json:"html_url"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
}

// FetchLatest devolve a última release estável publicada ou um Release vazio
// quando ainda não há release (HTTP 404), draft ou prerelease.
func (c *GitHubClient) FetchLatest(ctx context.Context) (domupdate.Release, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, requestTimeout)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint, nil)
	if err != nil {
		return domupdate.Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return domupdate.Release{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return domupdate.Release{}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return domupdate.Release{}, i18n.Errorf("consultar última versão: HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return domupdate.Release{}, err
	}
	if len(body) > maxResponseBytes {
		return domupdate.Release{}, i18n.New("resposta da verificação de atualizações grande demais")
	}

	var raw githubRelease
	if err := json.Unmarshal(body, &raw); err != nil {
		return domupdate.Release{}, err
	}
	if raw.Draft || raw.Prerelease {
		return domupdate.Release{}, nil
	}
	version := domupdate.NormalizeVersion(raw.TagName)
	if version == "" {
		return domupdate.Release{}, nil
	}
	releaseURL := domupdate.SanitizeReleaseURL(raw.HTMLURL)
	if releaseURL == "" {
		releaseURL = DefaultFallbackURL
	}
	return domupdate.Release{
		Version:     version,
		URL:         releaseURL,
		PublishedAt: raw.PublishedAt,
	}, nil
}
