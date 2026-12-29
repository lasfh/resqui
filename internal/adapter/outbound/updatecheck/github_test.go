package updatecheck

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fakeRoundTripper struct {
	statusCode int
	body       string
	err        error
	lastReq    *http.Request
}

func (f *fakeRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	f.lastReq = req
	if f.err != nil {
		return nil, f.err
	}
	return &http.Response{
		StatusCode: f.statusCode,
		Body:       io.NopCloser(bytes.NewBufferString(f.body)),
		Header:     make(http.Header),
		Request:    req,
	}, nil
}

func TestFetchLatest(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		status      int
		body        string
		wantVersion string
		wantURL     string
		wantErr     bool
	}{
		{
			name:        "release estável válida",
			status:      http.StatusOK,
			body:        `{"tag_name":"v0.2.0","html_url":"https://github.com/lasfh/resqui/releases/tag/v0.2.0","draft":false,"prerelease":false,"published_at":"2026-12-28T12:00:00Z"}`,
			wantVersion: "0.2.0",
			wantURL:     "https://github.com/lasfh/resqui/releases/tag/v0.2.0",
		},
		{
			name:   "draft ignorado",
			status: http.StatusOK,
			body:   `{"tag_name":"v0.3.0","html_url":"https://github.com/lasfh/resqui/releases/tag/v0.3.0","draft":true,"prerelease":false}`,
		},
		{
			name:   "prerelease ignorada",
			status: http.StatusOK,
			body:   `{"tag_name":"v0.3.0-rc.1","html_url":"https://github.com/lasfh/resqui/releases/tag/v0.3.0-rc.1","draft":false,"prerelease":true}`,
		},
		{
			name:   "404 sem release publicada",
			status: http.StatusNotFound,
			body:   `{"message":"Not Found"}`,
		},
		{
			name:    "500 retorna erro",
			status:  http.StatusInternalServerError,
			body:    `{}`,
			wantErr: true,
		},
		{
			name:    "resposta acima do limite recusada",
			status:  http.StatusOK,
			body:    strings.Repeat("a", maxResponseBytes+1),
			wantErr: true,
		},
		{
			name:        "URL não confiável cai no fallback",
			status:      http.StatusOK,
			body:        `{"tag_name":"v0.2.1","html_url":"https://evil.example/payload","draft":false,"prerelease":false}`,
			wantVersion: "0.2.1",
			wantURL:     DefaultFallbackURL,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rt := &fakeRoundTripper{statusCode: tc.status, body: tc.body}
			client := NewGitHubClient("0.1.0").WithHTTPClient(&http.Client{Transport: rt})

			got, err := client.FetchLatest(context.Background())
			if tc.wantErr {
				if err == nil {
					t.Fatal("esperava erro, obteve nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("erro inesperado: %v", err)
			}
			if got.Version != tc.wantVersion || got.URL != tc.wantURL {
				t.Errorf("got = %+v, quer Version=%q URL=%q", got, tc.wantVersion, tc.wantURL)
			}
			if rt.lastReq == nil || rt.lastReq.Header.Get("Accept") != "application/vnd.github+json" {
				t.Errorf("headers inesperados: %v", rt.lastReq)
			}
			if rt.lastReq.Header.Get("User-Agent") != "resqui/0.1.0" {
				t.Errorf("User-Agent = %q, quer resqui/0.1.0", rt.lastReq.Header.Get("User-Agent"))
			}
		})
	}
}
