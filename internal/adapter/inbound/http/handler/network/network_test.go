package network

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	domnet "github.com/lasfh/resqui/internal/domain/network"
)

type fakeNetworkService struct {
	status    domnet.Status
	transport domnet.TransportSettings
	err       error
	gotAllow  bool
	gotMCP    bool
}

func (f *fakeNetworkService) Get(context.Context) domnet.Status { return f.status }
func (f *fakeNetworkService) Set(_ context.Context, allowLAN, fromMCP bool) (domnet.Status, error) {
	f.gotAllow = allowLAN
	f.gotMCP = fromMCP
	if f.err != nil {
		return domnet.Status{}, f.err
	}
	f.status.AllowLAN = allowLAN
	return f.status, nil
}
func (f *fakeNetworkService) GetTransport(_ context.Context, fromMCP bool) (domnet.TransportSettings, error) {
	f.gotMCP = fromMCP
	if f.err != nil {
		return domnet.TransportSettings{}, f.err
	}
	return f.transport, nil
}
func (f *fakeNetworkService) SetTransport(_ context.Context, cfg domnet.TransportSettings, fromMCP bool) (domnet.TransportSettings, error) {
	f.gotMCP = fromMCP
	if f.err != nil {
		return domnet.TransportSettings{}, f.err
	}
	f.transport = cfg
	return f.transport, nil
}

func TestHandlerGet(t *testing.T) {
	t.Parallel()
	svc := &fakeNetworkService{status: domnet.Status{AllowLAN: false, Available: true, Addresses: []string{}}}
	h := NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rec := httptest.NewRecorder()
	h.Get(rec, httptest.NewRequest(http.MethodGet, "/api/network", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quer 200", rec.Code)
	}
	var got domnet.Status
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Available || got.AllowLAN || got.Addresses == nil {
		t.Errorf("resposta inesperada: %+v", got)
	}
}

func TestHandlerSet(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("repassa origem MCP ao servico", func(t *testing.T) {
		t.Parallel()
		svc := &fakeNetworkService{status: domnet.Status{Available: true, Addresses: []string{}}}
		h := NewHandler(svc, log)
		r := httptest.NewRequest(http.MethodPut, "/api/network", bytes.NewBufferString(`{"allowLAN":true}`))
		r.Header.Set("X-Resqui-Client", "mcp")
		rec := httptest.NewRecorder()
		h.Set(rec, r)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, quer 200", rec.Code)
		}
		if !svc.gotAllow || !svc.gotMCP {
			t.Errorf("flags = allow:%v mcp:%v, quer todas true", svc.gotAllow, svc.gotMCP)
		}
	})

	t.Run("corpo invalido devolve 400", func(t *testing.T) {
		t.Parallel()
		svc := &fakeNetworkService{}
		h := NewHandler(svc, log)
		r := httptest.NewRequest(http.MethodPut, "/api/network", bytes.NewBufferString(`{invalido`))
		rec := httptest.NewRecorder()
		h.Set(rec, r)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, quer 400", rec.Code)
		}
	})
}

func TestHandlerTransport(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("GET repassa origem MCP", func(t *testing.T) {
		t.Parallel()
		svc := &fakeNetworkService{transport: domnet.TransportSettings{ProxyURL: "http://127.0.0.1:8888"}}
		h := NewHandler(svc, log)
		r := httptest.NewRequest(http.MethodGet, "/api/network/transport", nil)
		r.Header.Set("X-Resqui-Client", "mcp")
		rec := httptest.NewRecorder()
		h.GetTransport(rec, r)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, quer 200", rec.Code)
		}
		if !svc.gotMCP {
			t.Errorf("esperava gotMCP=true")
		}
	})

	t.Run("PUT repassa origem MCP e payload", func(t *testing.T) {
		t.Parallel()
		svc := &fakeNetworkService{}
		h := NewHandler(svc, log)
		r := httptest.NewRequest(http.MethodPut, "/api/network/transport", bytes.NewBufferString(`{"proxyUrl":"http://127.0.0.1:8888"}`))
		r.Header.Set("X-Resqui-Client", "mcp")
		rec := httptest.NewRecorder()
		h.SetTransport(rec, r)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, quer 200", rec.Code)
		}
		if !svc.gotMCP || svc.transport.ProxyURL != "http://127.0.0.1:8888" {
			t.Errorf("resultado inesperado: mcp=%v transport=%+v", svc.gotMCP, svc.transport)
		}
	})
}
