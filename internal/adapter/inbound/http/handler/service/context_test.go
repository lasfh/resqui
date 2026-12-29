package service

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/service"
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

type spyContainerService struct {
	*fakeContainerService
	spy *ctxSpy
}

func (s spyContainerService) CheckClient(ctx context.Context, fromMCP bool) error {
	s.spy.record(ctx, "ConferirCliente")
	return s.fakeContainerService.CheckClient(ctx, fromMCP)
}

func (s spyContainerService) ListPresets(ctx context.Context, fromMCP bool) ([]service.ServicePreset, error) {
	s.spy.record(ctx, "ListPresets")
	return s.fakeContainerService.ListPresets(ctx, fromMCP)
}

func (s spyContainerService) InspectImage(ctx context.Context, ref string, fromMCP bool) (service.ServiceImageInfo, error) {
	s.spy.record(ctx, "InspectImage")
	return s.fakeContainerService.InspectImage(ctx, ref, fromMCP)
}

func (s spyContainerService) ListImages(ctx context.Context, fromMCP bool) ([]string, error) {
	s.spy.record(ctx, "ListImages")
	return s.fakeContainerService.ListImages(ctx, fromMCP)
}

func (s spyContainerService) List(ctx context.Context, collectionID string, fromMCP bool) ([]dto.ServiceWithStatus, error) {
	s.spy.record(ctx, "List")
	return s.fakeContainerService.List(ctx, collectionID, fromMCP)
}

func (s spyContainerService) Create(ctx context.Context, collectionID string, svc service.MockService, fromMCP bool) (dto.ServiceWithStatus, error) {
	s.spy.record(ctx, "Create")
	return s.fakeContainerService.Create(ctx, collectionID, svc, fromMCP)
}

func (s spyContainerService) Get(ctx context.Context, id string, fromMCP bool) (dto.ServiceWithStatus, error) {
	s.spy.record(ctx, "Get")
	return s.fakeContainerService.Get(ctx, id, fromMCP)
}

func (s spyContainerService) Update(ctx context.Context, id string, svc service.MockService, fromMCP bool) (dto.ServiceWithStatus, error) {
	s.spy.record(ctx, "Update")
	return s.fakeContainerService.Update(ctx, id, svc, fromMCP)
}

func (s spyContainerService) Delete(ctx context.Context, id string, fromMCP bool) error {
	s.spy.record(ctx, "Delete")
	return s.fakeContainerService.Delete(ctx, id, fromMCP)
}

func (s spyContainerService) Approve(ctx context.Context, id string, fromMCP bool) (dto.ServiceStateResponse, error) {
	s.spy.record(ctx, "Approve")
	return s.fakeContainerService.Approve(ctx, id, fromMCP)
}

func (s spyContainerService) Start(ctx context.Context, id string, fromMCP bool) (dto.ServiceStateResponse, error) {
	s.spy.record(ctx, "Start")
	return s.fakeContainerService.Start(ctx, id, fromMCP)
}

func (s spyContainerService) Stop(ctx context.Context, id string, fromMCP bool) (dto.ServiceStateResponse, error) {
	s.spy.record(ctx, "Stop")
	return s.fakeContainerService.Stop(ctx, id, fromMCP)
}

func (s spyContainerService) Restart(ctx context.Context, id string, fromMCP bool) (dto.ServiceStateResponse, error) {
	s.spy.record(ctx, "Restart")
	return s.fakeContainerService.Restart(ctx, id, fromMCP)
}

func (s spyContainerService) PullImage(ctx context.Context, id string, req dto.PullRequest, fromMCP bool) (dto.ServiceStateResponse, error) {
	s.spy.record(ctx, "PullImage")
	return s.fakeContainerService.PullImage(ctx, id, req, fromMCP)
}

func (s spyContainerService) CancelPull(ctx context.Context, id string, fromMCP bool) (dto.ServiceStateResponse, error) {
	s.spy.record(ctx, "CancelPull")
	return s.fakeContainerService.CancelPull(ctx, id, fromMCP)
}

type spyConsoleService struct {
	*fakeConsoleService
	spy *ctxSpy
}

func (c spyConsoleService) CheckClientAndManager(ctx context.Context, fromMCP bool) error {
	c.spy.record(ctx, "ConferirClienteEGerente")
	return c.fakeConsoleService.CheckClientAndManager(ctx, fromMCP)
}

func (c spyConsoleService) Subscribe(ctx context.Context, id string, after uint64, locale i18n.Locale, fromMCP bool) (service.ServiceStatus, []service.ServiceLogLine, uint64, bool, <-chan service.ServiceEvent, func(), error) {
	c.spy.record(ctx, "Subscribe")
	return c.fakeConsoleService.Subscribe(ctx, id, after, locale, fromMCP)
}

// Garante que toda chamada ao serviço propaga o contexto da requisição
// (idioma e cancelamento).
func TestEveryServiceCallPropagatesRequestContext(t *testing.T) {
	const serviceBody = `{"name":"api","mode":"image","image":"x:1","port":8080}`
	cases := []struct {
		name   string
		serve  func(*Handler, http.ResponseWriter, *http.Request)
		method string
		body   string
		want   []string
	}{
		{"as predefinições", (*Handler).ListPresets, http.MethodGet, "", []string{"ListPresets"}},
		{"consultar a imagem", (*Handler).InspectImage, http.MethodGet, "", []string{"InspectImage"}},
		{"listar as imagens", (*Handler).ListImages, http.MethodGet, "", []string{"ListImages"}},
		{"listar os serviços", (*Handler).List, http.MethodGet, "", []string{"List"}},
		{"criar", (*Handler).Create, http.MethodPost, serviceBody, []string{"ConferirCliente", "Create"}},
		{"buscar", (*Handler).Get, http.MethodGet, "", []string{"Get"}},
		{"gravar", (*Handler).Update, http.MethodPut, serviceBody, []string{"ConferirCliente", "Update"}},
		{"apagar", (*Handler).Delete, http.MethodDelete, "", []string{"Delete"}},
		{"aprovar", (*Handler).Approve, http.MethodPost, "", []string{"Approve"}},
		{"iniciar", (*Handler).Start, http.MethodPost, "", []string{"Start"}},
		{"parar", (*Handler).Stop, http.MethodPost, "", []string{"Stop"}},
		{"reiniciar", (*Handler).Restart, http.MethodPost, "", []string{"Restart"}},
		{"baixar a imagem", (*Handler).PullImage, http.MethodPost, `{"image":"x:1"}`, []string{"ConferirCliente", "PullImage"}},
		{"cancelar o download", (*Handler).CancelPull, http.MethodPost, "", []string{"CancelPull"}},
		{"o console", (*Handler).Events, http.MethodGet, "", []string{"ConferirClienteEGerente", "Subscribe"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, spy := &recorder{}, &ctxSpy{}
			// O console acaba sozinho: o canal dos eventos já vem fechado.
			console := &fakeConsoleService{recorder: a, events: closedChan()}
			h := NewHandler(spyContainerService{&fakeContainerService{recorder: a}, spy}, spyConsoleService{console, spy}, slog.New(slog.DiscardHandler), nil, 0)

			reqCtx, cancel := context.WithCancel(context.WithValue(i18n.WithLocale(t.Context(), i18n.Es), requestMarker{}, c.name))
			defer cancel()
			r := httptest.NewRequest(c.method, "/?ref=x:1", strings.NewReader(c.body)).WithContext(reqCtx)
			r.SetPathValue("id", "s1")
			rec := httptest.NewRecorder()
			serve := func() { c.serve(h, rec, r) }
			if c.name == "o console" {
				serve = func() { serveConsole(t, h, rec, r) }
			}
			serve()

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

// Garante que Subscribe recebe r.Context() (e não o contexto de shutdown),
// evitando falha 500 se o console for aberto enquanto o servidor encerra.
func TestConsoleSubscribesWithRequestContext(t *testing.T) {
	a, spy := &recorder{}, &ctxSpy{}
	console := &fakeConsoleService{recorder: a, status: service.ServiceStatus{ServiceID: "s1", State: service.ServiceStateReady}, events: make(chan service.ServiceEvent)}
	lifecycle := handler.NewLifecycle()
	// O servidor começou a encerrar antes de o console ser pedido.
	lifecycle.Shutdown()
	h := NewHandler(&fakeContainerService{recorder: a}, spyConsoleService{console, spy}, slog.New(slog.DiscardHandler), lifecycle, time.Hour)

	reqCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(reqCtx)
	r.SetPathValue("id", "s1")
	rec := httptest.NewRecorder()
	serveConsole(t, h, rec, r)

	if rec.Code != http.StatusOK || rec.Body.String() != eventState {
		t.Errorf("console pedido com o servidor encerrando = %d %q; quer 200 e só o estado", rec.Code, rec.Body.String())
	}
	if console.cancels != 1 {
		t.Errorf("a assinatura foi cancelada %d vez(es), quer 1", console.cancels)
	}
	if !slices.Equal(spy.methods, []string{"ConferirClienteEGerente", "Subscribe"}) {
		t.Fatalf("o serviço foi chamado em %q, quer a recusa e a assinatura", spy.methods)
	}
	subCtx := spy.received[1]
	if err := subCtx.Err(); err != nil {
		t.Errorf("a assinatura recebeu um contexto que caiu com o encerramento (%v): tem de ser o do pedido", err)
	}
	cancel()
	if subCtx.Err() == nil {
		t.Error("a assinatura recebeu um contexto que não cai com o pedido")
	}
}
