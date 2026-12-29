package mock

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

type requestMarker struct{}

type ctxSpy struct {
	methods  []string
	received []context.Context
}

func (o *ctxSpy) record(ctx context.Context, method string) {
	o.methods = append(o.methods, method)
	o.received = append(o.received, ctx)
}

type spyMockService struct {
	*fakeMockService
	spy *ctxSpy
}

func (s spyMockService) ListServers(ctx context.Context) ([]dto.MockSummary, error) {
	s.spy.record(ctx, "ListServers")
	return s.fakeMockService.ListServers(ctx)
}

func (s spyMockService) GetCollection(ctx context.Context, collectionID string) (dto.MockPayload, error) {
	s.spy.record(ctx, "GetCollection")
	return s.fakeMockService.GetCollection(ctx, collectionID)
}

func (s spyMockService) GetConfig(ctx context.Context, collectionID string) (dommock.MockConfig, error) {
	s.spy.record(ctx, "GetConfig")
	return s.fakeMockService.GetConfig(ctx, collectionID)
}

func (s spyMockService) UpdateCollection(ctx context.Context, collectionID string, current, cfg dommock.MockConfig, fromMCP bool) (dto.MockPayload, error) {
	s.spy.record(ctx, "UpdateCollection")
	return s.fakeMockService.UpdateCollection(ctx, collectionID, current, cfg, fromMCP)
}

func (s spyMockService) List(ctx context.Context, collectionID string) ([]*dommock.Mock, error) {
	s.spy.record(ctx, "List")
	return s.fakeMockService.List(ctx, collectionID)
}

func (s spyMockService) Create(ctx context.Context, collectionID string, m dommock.Mock, fromMCP bool) (*dommock.Mock, error) {
	s.spy.record(ctx, "Create")
	return s.fakeMockService.Create(ctx, collectionID, m, fromMCP)
}

func (s spyMockService) GetByID(ctx context.Context, id string) (*dommock.Mock, error) {
	s.spy.record(ctx, "GetByID")
	return s.fakeMockService.GetByID(ctx, id)
}

func (s spyMockService) CheckEdit(ctx context.Context, m *dommock.Mock, fromMCP bool) error {
	s.spy.record(ctx, "ConferirEdicao")
	return s.fakeMockService.CheckEdit(ctx, m, fromMCP)
}

func (s spyMockService) UpdateByID(ctx context.Context, current *dommock.Mock, next dommock.Mock, present dto.PresentFields, fromMCP bool) (*dommock.Mock, error) {
	s.spy.record(ctx, "UpdateByID")
	return s.fakeMockService.UpdateByID(ctx, current, next, present, fromMCP)
}

func (s spyMockService) Delete(ctx context.Context, id string) error {
	s.spy.record(ctx, "Delete")
	return s.fakeMockService.Delete(ctx, id)
}

type spyCodeService struct {
	*fakeCodeService
	spy *ctxSpy
}

func (s spyCodeService) CheckTryClient(ctx context.Context, fromMCP bool) error {
	s.spy.record(ctx, "ConferirClienteDoTeste")
	return s.fakeCodeService.CheckTryClient(ctx, fromMCP)
}

func (s spyCodeService) TryCode(ctx context.Context, collectionID string, body dommock.MockTryRequest, fromMCP bool) (dommock.MockTryResult, error) {
	s.spy.record(ctx, "TryCode")
	return s.fakeCodeService.TryCode(ctx, collectionID, body, fromMCP)
}

func (s spyCodeService) GetState(ctx context.Context, collectionID string) (dommock.MockState, error) {
	s.spy.record(ctx, "GetState")
	return s.fakeCodeService.GetState(ctx, collectionID)
}

func (s spyCodeService) ResetState(ctx context.Context, collectionID string, fromMCP bool) (dommock.MockState, error) {
	s.spy.record(ctx, "ResetState")
	return s.fakeCodeService.ResetState(ctx, collectionID, fromMCP)
}

// Garante que toda chamada ao serviço propaga o contexto da requisição
// (idioma e cancelamento).
func TestEveryServiceCallPropagatesRequestContext(t *testing.T) {
	cases := []struct {
		name   string
		serve  func(*Handler, http.ResponseWriter, *http.Request)
		method string
		body   string
		want   []string
	}{
		{"a visão geral", (*Handler).ListServers, http.MethodGet, "", []string{"ListServers"}},
		{"o servidor de mock", (*Handler).GetCollection, http.MethodGet, "", []string{"GetCollection"}},
		{"configurar", (*Handler).UpdateCollection, http.MethodPut, `{"port":9001}`, []string{"GetConfig", "UpdateCollection"}},
		{"listar os mocks", (*Handler).List, http.MethodGet, "", []string{"List"}},
		{"criar mock", (*Handler).Create, http.MethodPost, `{"name":"novo"}`, []string{"Create"}},
		{"buscar mock", (*Handler).GetByID, http.MethodGet, "", []string{"GetByID"}},
		{"atualizar mock", (*Handler).UpdateByID, http.MethodPut, `{"name":"outro"}`, []string{"GetByID", "ConferirEdicao", "UpdateByID"}},
		{"apagar mock", (*Handler).Delete, http.MethodDelete, "", []string{"Delete"}},
		{"testar", (*Handler).TryCode, http.MethodPost, `{"code":"function handle(){}"}`, []string{"ConferirClienteDoTeste", "TryCode"}},
		{"ler o estado", (*Handler).GetState, http.MethodGet, "", []string{"GetState"}},
		{"zerar o estado", (*Handler).ResetState, http.MethodPost, "", []string{"ResetState"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, spy := &recorder{}, &ctxSpy{}
			h := NewHandler(spyMockService{&fakeMockService{recorder: a}, spy}, spyCodeService{&fakeCodeService{recorder: a}, spy},
				slog.New(slog.DiscardHandler))

			reqCtx, cancel := context.WithCancel(context.WithValue(i18n.WithLocale(t.Context(), i18n.Es), requestMarker{}, c.name))
			defer cancel()
			r := httptest.NewRequest(c.method, "/", strings.NewReader(c.body)).WithContext(reqCtx)
			r.SetPathValue("id", "c1")
			rec := httptest.NewRecorder()
			c.serve(h, rec, r)

			if rec.Code >= 400 {
				t.Fatalf("a rota respondeu %d %s", rec.Code, rec.Body.String())
			}
			if !slices.Equal(spy.methods, c.want) {
				t.Fatalf("o serviço foi chamado em %q, quer %q", spy.methods, c.want)
			}
			for i, ctx := range spy.received {
				if ctx.Value(requestMarker{}) != c.name || i18n.FromContext(ctx) != i18n.Es {
					t.Errorf("%s recebeu um contexto que não é o do pedido: sem a marca dele, ou com o idioma %s", spy.methods[i], i18n.FromContext(ctx))
				}
				if err := ctx.Err(); err != nil {
					t.Errorf("%s recebeu um contexto que já caiu (%v)", spy.methods[i], err)
				}
			}
			cancel()
			for i, ctx := range spy.received {
				if ctx.Err() == nil {
					t.Errorf("%s recebeu um contexto que não cai com o pedido", spy.methods[i])
				}
			}
		})
	}
}
