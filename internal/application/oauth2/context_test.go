package oauth2

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/auth"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/variable"
)

// Leituras e pedidos síncronos propagam o contexto do chamador ("caiu");
// conclusão do retorno usa context.WithoutCancel com exchangeTimeout.
func TestContextPropagationPerCall(t *testing.T) {
	full := dto.OAuth2Payload{Auth: nonInteractiveAuth(), CollectionID: "c1", EnvironmentID: "e1"}
	reads := []string{"GetCollection: caiu", "GetEnvironment: caiu", "GetGlobals: caiu"}
	cases := []struct {
		name string
		// open dá o corpo da autorização que o caso precisa aberta antes;
		// nil é nenhuma.
		open func() dto.OAuth2Payload
		call func(ctx context.Context, s *Service, state string) error
		want []string
	}{
		{
			name: "estado",
			call: func(ctx context.Context, s *Service, _ string) error {
				_, err := s.Status(ctx, full, resquiCallbackURL)
				return err
			},
			want: append(slices.Clone(reads), "Stored: caiu"),
		},
		{
			name: "obter, sem navegador",
			call: func(ctx context.Context, s *Service, _ string) error {
				_, err := s.Token(ctx, full, resquiCallbackURL)
				return err
			},
			want: append(slices.Clone(reads), "Token: caiu"),
		},
		{
			name: "obter com force, sem navegador",
			call: func(ctx context.Context, s *Service, _ string) error {
				payload := full
				payload.Force = true
				_, err := s.Token(ctx, payload, resquiCallbackURL)
				return err
			},
			want: append(slices.Clone(reads), "Refresh: caiu"),
		},
		{
			name: "obter, com navegador",
			call: func(ctx context.Context, s *Service, _ string) error {
				_, err := s.Token(ctx, dto.OAuth2Payload{Auth: interactiveAuth(), CollectionID: "c1", EnvironmentID: "e1"}, resquiCallbackURL)
				return err
			},
			want: append(slices.Clone(reads), "Token: caiu"),
		},
		{
			name: "esquecer",
			call: func(ctx context.Context, s *Service, _ string) error {
				return s.Forget(ctx, full)
			},
			want: append(slices.Clone(reads), "Forget: caiu"),
		},
		{
			name: "consultar a pendência",
			open: func() dto.OAuth2Payload { return dto.OAuth2Payload{Auth: interactiveAuth()} },
			call: func(ctx context.Context, s *Service, state string) error {
				_, err := s.Pending(ctx, state)
				return err
			},
		},
		{
			name: "colar o code",
			open: func() dto.OAuth2Payload { return dto.OAuth2Payload{Auth: interactiveAuth(), CollectionID: "c1"} },
			call: func(ctx context.Context, s *Service, state string) error {
				_, err := s.Paste(ctx, state, "http://127.0.0.1/cb?code=c&state="+state)
				return err
			},
			want: []string{"Exchange: vale, com o prazo da troca"},
		},
		{
			name: "colar o token do fluxo implícito",
			open: func() dto.OAuth2Payload { return dto.OAuth2Payload{Auth: implicitAuth()} },
			call: func(ctx context.Context, s *Service, state string) error {
				_, err := s.Paste(ctx, state, "http://127.0.0.1/cb#access_token=abc&state="+state)
				return err
			},
			want: []string{"Save: vale, com o prazo da troca"},
		},
		{
			name: "o retorno do provedor",
			open: func() dto.OAuth2Payload { return dto.OAuth2Payload{Auth: interactiveAuth(), CollectionID: "c1"} },
			call: func(ctx context.Context, s *Service, state string) error {
				_, err := s.Callback(ctx, state, "/oauth2/callback?code=c&state="+state)
				return err
			},
			want: []string{"Exchange: vale, com o prazo da troca"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(nil)
			state := ""
			if tc.open != nil {
				payload := tc.open()
				state, _ = f.openAuth(t, payload.Auth, payload.CollectionID)
			}
			before := len(f.seenContexts())

			ctx, cancel := context.WithCancel(requestCtx(t))
			cancel()
			if err := tc.call(ctx, f.svc, state); err != nil {
				t.Fatal(err)
			}
			if got := f.seenContexts()[before:]; !slices.Equal(got, tc.want) {
				t.Errorf("os contextos recebidos foram\n  %s\nquer\n  %s", strings.Join(got, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}

// A coleção do token vai no contexto de cada chamada ao gerente: a do corpo,
// nas rotas de token — e não a que o contexto de quem pediu já trouxesse —, e
// a da autorização, na conclusão do retorno. A leitura do banco que vem antes
// (a configuração) usa o contexto como chegou.
func TestTokenCollectionIsPassedInContext(t *testing.T) {
	f := newFixture(nil)
	// Quem pede vem com o contexto marcado por outra coleção.
	outer := WithTokenCollection(requestCtx(t), "de-fora")
	state, _ := f.openAuth(t, interactiveAuth(), "c1")
	before := len(f.recorded())

	payload := dto.OAuth2Payload{Auth: nonInteractiveAuth(), CollectionID: "c1"}
	if _, err := f.svc.Status(outer, payload, resquiCallbackURL); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Token(outer, payload, resquiCallbackURL); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Forget(outer, payload); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Callback(outer, state, "/oauth2/callback?code=c&state="+state); err != nil {
		t.Fatal(err)
	}
	var managerCalls []string
	for _, call := range f.recorded()[before:] {
		if method, rest, _ := strings.Cut(call, " "); !strings.HasPrefix(method, "Get") {
			collectionID, _, _ := strings.Cut(rest, " ")
			managerCalls = append(managerCalls, method+" "+collectionID)
		}
	}
	if want := []string{"Stored [c1]", "Token [c1]", "Forget [c1]", "Exchange [c1]"}; !slices.Equal(managerCalls, want) {
		t.Errorf("o gerente recebeu %q, quer %q", managerCalls, want)
	}
}

// contextCapturingManager é o gerente de mentira que guarda o contexto da
// troca, para o teste olhar o que acontece com ele depois.
type contextCapturingManager struct {
	*fakeTokenManager
	// exchangeCtx é o contexto que Exchange recebeu.
	exchangeCtx context.Context
}

// Exchange guarda o contexto e repassa.
func (m *contextCapturingManager) Exchange(ctx context.Context, cfg auth.OAuth2Config, code string, verifier auth.Secret, redirectURI string) (auth.Token, error) {
	m.exchangeCtx = ctx
	return m.fakeTokenManager.Exchange(ctx, cfg, code, verifier, redirectURI)
}

// ctxCapturingLogHandler é um slog.Handler que guarda cada registro com o estado
// do contexto com que ele foi feito.
type ctxCapturingLogHandler struct {
	mu sync.Mutex
	// records é "NÍVEL mensagem: estado do contexto", na ordem.
	records []string
}

// Enabled aceita todo nível.
func (h *ctxCapturingLogHandler) Enabled(context.Context, slog.Level) bool { return true }

// Handle guarda o registro com o estado do contexto dele.
func (h *ctxCapturingLogHandler) Handle(ctx context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r.Level.String()+" "+r.Message+": "+describeContext(ctx))
	return nil
}

// WithAttrs devolve o mesmo registrador: os atributos não interessam aqui.
func (h *ctxCapturingLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

// WithGroup devolve o mesmo registrador.
func (h *ctxCapturingLogHandler) WithGroup(string) slog.Handler { return h }

// A troca não morre com o pedido: quem desiste no meio dela (o navegador que
// fecha a aba) não a interrompe, e o desfecho fica registrado. O contexto da
// troca vale enquanto ela dura, com o prazo dela, e é solto quando ela acaba.
// E o aviso da troca que falha é registrado com esse mesmo contexto.
func TestExchangeSurvivesCallerCancel(t *testing.T) {
	log := &callLog{failures: map[string]error{"Exchange": errors.New("sem rede")}}
	manager := &contextCapturingManager{fakeTokenManager: &fakeTokenManager{callLog: log, next: providerToken()}}
	handler := &ctxCapturingLogHandler{}
	svc := NewService(&fakeRepo{callLog: log}, manager, &variable.Generator{}, slog.New(handler))

	got, err := svc.Token(requestCtx(t), dto.OAuth2Payload{Auth: interactiveAuth()}, resquiCallbackURL)
	if err != nil {
		t.Fatal(err)
	}
	reqCtx, leave := context.WithCancel(requestCtx(t))
	defer leave()
	// Quem pediu vai embora com a troca em curso.
	manager.onExchange = func() {
		leave()
		if err := manager.exchangeCtx.Err(); err != nil {
			t.Errorf("o contexto da troca caiu com o pedido: %v", err)
		}
	}
	outcome, err := svc.Callback(reqCtx, got.State, "/oauth2/callback?code=c&state="+got.State)
	if err != nil || outcome != OutcomeFailed {
		t.Fatalf("desfecho = %d, %v", outcome, err)
	}
	if manager.exchangeCtx == nil {
		t.Fatal("a troca não aconteceu")
	}
	// Acabada a troca, o contexto dela é solto: o prazo não fica contando.
	if manager.exchangeCtx.Err() == nil {
		t.Error("o contexto da troca não foi solto depois dela")
	}
	// O desfecho ficou registrado, embora quem pediu já tivesse ido embora.
	st, err := svc.Pending(requestCtx(t), got.State)
	if err != nil || st != (dto.AuthorizationStatus{Status: dto.AuthStatusFailed, Error: "sem rede"}) {
		t.Errorf("a pendência depois da troca = %+v, %v", st, err)
	}
	if want := []string{"WARN a troca do código OAuth 2.0 falhou: vale, com o prazo da troca"}; !slices.Equal(handler.records, want) {
		t.Errorf("o log recebeu %q, quer %q", handler.records, want)
	}
}
