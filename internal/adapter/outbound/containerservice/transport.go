package containerservice

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/domain/service"
)

// List devolve os serviços ligados da coleção para a porta rotear
// (mockserver.Services). Lê o banco a cada pedido para refletir mudanças de
// roteamento sem reiniciar contêineres.
func (m *Manager) List(ctx context.Context, collectionID string) ([]mockserver.PortService, error) {
	list, err := m.c.Store.ListServices(ctx, collectionID, false)
	if err != nil {
		return nil, err
	}
	out := make([]mockserver.PortService, 0, len(list))
	for _, s := range list {
		if !s.Enabled {
			continue
		}
		out = append(out, mockserver.PortService{ID: s.ID, Name: s.Name, Prefix: s.PathPrefix, StripPrefix: s.StripPrefix, CORS: s.CORS, Port: s.Port})
	}
	return out, nil
}

// Connect sobe o serviço dormindo, aguarda ficar pronto e reserva uma vaga
// (mockserver.Services). Serviços que precisam de download/build ou esperam
// ação do usuário respondem na hora. O erro é sempre *mockserver.ServiceError.
func (m *Manager) Connect(ctx context.Context, serviceID string) (*mockserver.Connection, error) {
	if m.isDeleted(serviceID) {
		// A porta leu a linha antes de ela sair do banco: o serviço já não
		// existe, e não sobe de novo.
		return nil, serviceDeletedError()
	}
	u := m.unit(serviceID, "")
	u.refreshIdle(ctx)
	limit := time.NewTimer(m.settings.requestWait)
	defer limit.Stop()
	woke := false
	for {
		st, info, notify, rs := u.snapshot()
		switch st.State {
		case service.ServiceStateReady:
			if rs == nil || rs.transport == nil {
				break
			}
			select {
			case u.slots <- struct{}{}:
			default:
				return nil, connectionsExhaustedError(info.name)
			}
			return u.connection(rs), nil
		case service.ServiceStateStarting:
		case service.ServiceStateSleeping, service.ServiceStateNoEngine, service.ServiceStateLimit:
			// Sem motor ou sem orçamento, tenta de novo uma vez por pedido
			// — durante o recuo global, nem isso: a resposta é a de agora.
			if woke || (st.State == service.ServiceStateNoEngine && m.inBackoff()) {
				return nil, statusError(st, info)
			}
			woke = true
			u.wake()
			continue
		default:
			return nil, statusError(st, info)
		}
		select {
		case <-notify:
		case <-limit.C:
			st, info, _, _ := u.snapshot()
			return nil, statusError(st, info)
		case <-ctx.Done():
			st, info, _, _ := u.snapshot()
			return nil, statusError(st, info)
		}
	}
}

// connection é a vaga de um pedido no serviço pronto.
func (u *unit) connection(rs *runningService) *mockserver.Connection {
	var once sync.Once
	return &mockserver.Connection{
		Transport: rs.transport,
		Release:   func() { once.Do(func() { <-u.slots }) },
		Record: func(method, path string, status int, d time.Duration, n int64) {
			// Sem a query: um token na URL não vai parar no console.
			path, _, _ = strings.Cut(path, "?")
			u.console.write(service.ServiceLogRequest, fmt.Sprintf("%s %s → %d · %d ms · %d B", method, path, status, d.Milliseconds(), n))
		},
	}
}

// serviceTransport escolhe entre HTTP/1.1 e HTTP/2 sem TLS (h2c) sobre o
// loopback publicado pelo contêiner. O ReverseProxy do net/http sempre
// reescreve outreq.ProtoMajor para 1 antes de chamar RoundTrip, então a
// decisão olha o Content-Type gRPC (não casa application/grpc-web, que trafega
// em HTTP/1.1).
type serviceTransport struct {
	http1 *http.Transport
	h2c   *http.Transport
}

func (t *serviceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if isGRPCContentType(req.Header.Get("Content-Type")) {
		return t.h2c.RoundTrip(req)
	}
	return t.http1.RoundTrip(req)
}

func (t *serviceTransport) CloseIdleConnections() {
	t.http1.CloseIdleConnections()
	t.h2c.CloseIdleConnections()
}

func isGRPCContentType(contentType string) bool {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	return ct == "application/grpc" ||
		strings.HasPrefix(ct, "application/grpc+") ||
		strings.HasPrefix(ct, "application/grpc;")
}

// newTransport cria o transporte duplo (HTTP/1.1 e h2c) direto para a porta
// publicada em 127.0.0.1, sem timeout de resposta/corpo para suportar streams.
func newTransport(eng engine, hostPort int, name func() string, containerPort int) *serviceTransport {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		c, err := eng.dial(ctx, hostPort)
		if err != nil {
			return nil, dialError(name(), containerPort, err)
		}
		return c, nil
	}
	var pHTTP1 http.Protocols
	pHTTP1.SetHTTP1(true)
	var pH2C http.Protocols
	pH2C.SetUnencryptedHTTP2(true)
	return &serviceTransport{
		http1: &http.Transport{
			DialContext:         dial,
			Protocols:           &pHTTP1,
			MaxIdleConnsPerHost: maxIdlePerService,
			IdleConnTimeout:     30 * time.Second,
			DisableCompression:  true,
		},
		h2c: &http.Transport{
			DialContext:        dial,
			Protocols:          &pH2C,
			IdleConnTimeout:    30 * time.Second,
			DisableCompression: true,
		},
	}
}
