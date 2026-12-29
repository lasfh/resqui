package mockserver

import (
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

func TestProxyFallbackForwardsAndRecordsInInspector(t *testing.T) {
	t.Parallel()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Resqui-Mock") != "" {
			t.Errorf("header X-Resqui-Mock vazou para o upstream: %q", r.Header.Get("X-Resqui-Mock"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Access-Control-Allow-Origin", "https://exemplo.com")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"from":"upstream","path":"` + r.URL.Path + `","q":"` + r.URL.RawQuery + `"}`))
	}))
	defer upstream.Close()

	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) {
		return []Route{
			{
				Method: http.MethodGet,
				Path:   "/local",
				Mocks:  []dommock.Mock{{Name: "Local", Method: http.MethodGet, Path: "/local", Status: 200, Body: `{"from":"mock"}`, Enabled: true}},
			},
		}, nil
	}, slog.New(slog.DiscardHandler))
	defer m.Close()

	cfg := dommock.MockConfig{CollectionID: "col-proxy", Enabled: true, Port: freePort(t), ProxyEnabled: true, ProxyURL: upstream.URL + "/api"}
	if err := m.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	_, base := m.Status("col-proxy")

	_, _, _, ch, cancel := m.SubscribeTraffic("col-proxy", 0)
	defer cancel()

	// 1. Route mockada vence o proxy fallback.
	respLocal, err := http.Get(base + "/local")
	if err != nil {
		t.Fatal(err)
	}
	bodyLocal, _ := io.ReadAll(respLocal.Body)
	respLocal.Body.Close()
	if string(bodyLocal) != `{"from":"mock"}` {
		t.Fatalf("rota local respondeu %q", string(bodyLocal))
	}
	<-ch

	// 2. Route sem mock cai no proxy fallback e grava como proxied.
	reqProxy, _ := http.NewRequest(http.MethodGet, base+"/users?active=1", nil)
	reqProxy.Header.Set(MockHeader, "Local")
	respProxy, err := http.DefaultClient.Do(reqProxy)
	if err != nil {
		t.Fatal(err)
	}
	bodyProxy, _ := io.ReadAll(respProxy.Body)
	respProxy.Body.Close()
	if respProxy.StatusCode != http.StatusOK {
		t.Fatalf("proxy status = %d, corpo = %s", respProxy.StatusCode, string(bodyProxy))
	}
	if !strings.Contains(string(bodyProxy), `"/api/users"`) || !strings.Contains(string(bodyProxy), `"active=1"`) {
		t.Fatalf("resposta do upstream inesperada: %s", string(bodyProxy))
	}
	if respProxy.Header.Get(MockHeader) != "proxy" {
		t.Fatalf("header %s = %q, queria proxy", MockHeader, respProxy.Header.Get(MockHeader))
	}
	if respProxy.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("CORS não normalizado: %q", respProxy.Header.Get("Access-Control-Allow-Origin"))
	}

	select {
	case ev := <-ch:
		if ev.Entry == nil || ev.Entry.Outcome != dommock.MockOutcomeProxied || ev.Entry.MatchedName != "proxy" {
			t.Fatalf("evento de proxy inesperado: %+v", ev.Entry)
		}
		if !strings.Contains(ev.Entry.ResponseBody, `"upstream"`) {
			t.Fatalf("corpo gravado inesperado: %q", ev.Entry.ResponseBody)
		}
	case <-time.After(time.Second):
		t.Fatal("não recebeu evento de proxy no inspetor")
	}

	// 3. Desligar o proxy na mesma porta vale imediatamente.
	cfg.ProxyEnabled = false
	if err := m.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	resp404, err := http.Get(base + "/users")
	if err != nil {
		t.Fatal(err)
	}
	resp404.Body.Close()
	if resp404.StatusCode != http.StatusNotFound {
		t.Fatalf("após desligar proxy, status = %d, queria 404", resp404.StatusCode)
	}
}

func TestProxyFallbackBlocksSSRFWithOutboundTransport(t *testing.T) {
	t.Parallel()

	// Simula a própria API do Resqui protegida pela trava anti-SSRF.
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("segredo-da-api"))
	}))
	defer api.Close()

	runner := httpclient.New()
	if err := runner.ProtectListener(api.Listener.Addr()); err != nil {
		t.Fatal(err)
	}

	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) {
		return nil, nil
	}, slog.New(slog.DiscardHandler))
	m.UseProxyTransport(runner.OutboundTransport())
	defer m.Close()

	cfg := dommock.MockConfig{CollectionID: "col-ssrf", Enabled: true, Port: freePort(t), ProxyEnabled: true, ProxyURL: api.URL}
	if err := m.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	_, base := m.Status("col-ssrf")

	resp, err := http.Get(base + "/api/globals")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, queria 502 (SSRF bloqueado), corpo=%s", resp.StatusCode, string(body))
	}
	if strings.Contains(string(body), "segredo-da-api") {
		t.Fatalf("proxy fallback vazou resposta da própria API: %s", string(body))
	}
}

func TestProxyFallbackDecompressesBodyInInspector(t *testing.T) {
	t.Parallel()

	payload := []byte(`{"from":"upstream","compressed":true,"texto":"ação"}`)
	cases := []struct {
		name                 string
		clientAE             string
		upstreamEncoding     string
		wantUpstreamAE       string
		forbidUpstreamAE     []string
		clientReceivesGzip   bool
		upstreamUsesRawFlate bool
	}{
		{
			name:               "gzip com br e zstd filtrados",
			clientAE:           "gzip, deflate, br, zstd",
			upstreamEncoding:   "gzip",
			wantUpstreamAE:     "gzip, deflate",
			forbidUpstreamAE:   []string{"br", "zstd"},
			clientReceivesGzip: true,
		},
		{
			name:             "deflate zlib",
			clientAE:         "deflate",
			upstreamEncoding: "deflate",
			wantUpstreamAE:   "deflate",
		},
		{
			name:                 "deflate cru",
			clientAE:             "deflate",
			upstreamEncoding:     "deflate",
			wantUpstreamAE:       "deflate",
			upstreamUsesRawFlate: true,
		},
		{
			name:             "somente br e zstd sao removidos",
			clientAE:         "br, zstd",
			upstreamEncoding: "gzip",
			forbidUpstreamAE: []string{"br", "zstd"},
			// Sem Accept-Encoding sobrando, o http.Transport negocia gzip e descomprime.
			clientReceivesGzip: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ae := r.Header.Get("Accept-Encoding")
				if tc.wantUpstreamAE != "" && ae != tc.wantUpstreamAE {
					t.Errorf("upstream Accept-Encoding = %q, queria %q", ae, tc.wantUpstreamAE)
				}
				for _, forbidden := range tc.forbidUpstreamAE {
					if strings.Contains(strings.ToLower(ae), forbidden) {
						t.Errorf("Accept-Encoding %q não deveria conter %q", ae, forbidden)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				if tc.upstreamEncoding != "" {
					w.Header().Set("Content-Encoding", tc.upstreamEncoding)
				}
				w.WriteHeader(http.StatusOK)
				switch {
				case tc.upstreamEncoding == "gzip":
					_, _ = w.Write(compressGzip(t, payload))
				case tc.upstreamEncoding == "deflate" && tc.upstreamUsesRawFlate:
					_, _ = w.Write(compressFlate(t, payload))
				case tc.upstreamEncoding == "deflate":
					_, _ = w.Write(compressZlib(t, payload))
				default:
					_, _ = w.Write(payload)
				}
			}))
			defer upstream.Close()

			m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) {
				return nil, nil
			}, slog.New(slog.DiscardHandler))
			defer m.Close()

			colID := "col-gz-" + strings.ReplaceAll(tc.name, " ", "-")
			cfg := dommock.MockConfig{CollectionID: colID, Enabled: true, Port: freePort(t), ProxyEnabled: true, ProxyURL: upstream.URL}
			if err := m.Apply(cfg); err != nil {
				t.Fatal(err)
			}
			_, base := m.Status(colID)

			_, _, _, ch, cancel := m.SubscribeTraffic(colID, 0)
			defer cancel()

			req, err := http.NewRequest(http.MethodGet, base+"/dados", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Accept-Encoding", tc.clientAE)

			tr := http.DefaultTransport.(*http.Transport).Clone()
			tr.DisableCompression = true
			client := &http.Client{Transport: tr}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			rawResp, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil {
				t.Fatal(err)
			}

			if tc.clientReceivesGzip {
				zr, err := gzip.NewReader(strings.NewReader(string(rawResp)))
				if err != nil {
					t.Fatalf("cliente esperava gzip válido, erro=%v", err)
				}
				decoded, err := io.ReadAll(zr)
				_ = zr.Close()
				if err != nil {
					t.Fatal(err)
				}
				if string(decoded) != string(payload) {
					t.Fatalf("corpo do cliente descomprimido = %q, queria %q", string(decoded), string(payload))
				}
			} else if tc.upstreamEncoding == "gzip" && resp.Header.Get("Content-Encoding") == "" {
				if string(rawResp) != string(payload) {
					t.Fatalf("corpo do cliente = %q, queria %q", string(rawResp), string(payload))
				}
			}

			select {
			case ev := <-ch:
				if ev.Entry == nil {
					t.Fatal("esperava evento com Entry")
				}
				if ev.Entry.Outcome != dommock.MockOutcomeProxied {
					t.Fatalf("outcome = %q, queria proxied", ev.Entry.Outcome)
				}
				if ev.Entry.ResponseBody != string(payload) {
					t.Fatalf("corpo gravado no inspetor = %q, queria %q", ev.Entry.ResponseBody, string(payload))
				}
			case <-time.After(time.Second):
				t.Fatal("não recebeu evento no inspetor")
			}
		})
	}
}
