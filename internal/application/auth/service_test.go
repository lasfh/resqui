package auth

import (
	"encoding/base64"
	"errors"
	"sync"
	"testing"
	"time"
)

func newServiceWithClock(master string) (*Service, *time.Time) {
	now := time.Date(2026, 12, 25, 18, 0, 0, 0, time.UTC)
	svc := NewService(master)
	svc.now = func() time.Time { return now }
	return svc, &now
}

func TestAuthenticateMaster(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		master   string
		provided string
		want     bool
	}{
		{name: "igual", master: "segredo-mestre", provided: "segredo-mestre", want: true},
		{name: "diferente", master: "segredo-mestre", provided: "outro", want: false},
		{name: "vazio", master: "segredo-mestre", provided: "", want: false},
		{name: "sem mestre configurado", master: "", provided: "segredo-mestre", want: false},
		{name: "ambos vazios", master: "", provided: "", want: false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			svc := NewService(c.master)
			if got := svc.AuthenticateMaster(c.provided); got != c.want {
				t.Errorf("AuthenticateMaster = %v, quer %v", got, c.want)
			}
			if got := svc.AuthRequired(); got != (c.master != "") {
				t.Errorf("AuthRequired = %v, quer %v", got, c.master != "")
			}
		})
	}
}

func TestSessionsIsolationExpirationAndRenewal(t *testing.T) {
	t.Parallel()

	svc, now := newServiceWithClock("mestre")

	cookieID, err := svc.CreateSession(KindCookie)
	if err != nil {
		t.Fatalf("CreateSession(cookie): %v", err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(cookieID)
	if err != nil || len(raw) != 32 {
		t.Fatalf("sessão deve ter 32 bytes em base64url: %d bytes, err=%v", len(raw), err)
	}
	headerID, err := svc.CreateSession(KindHeader)
	if err != nil {
		t.Fatalf("CreateSession(header): %v", err)
	}
	if _, err := svc.CreateSession("invalido"); !errors.Is(err, ErrInvalidMode) {
		t.Fatalf("modo inválido devolveu %v, quer ErrInvalidMode", err)
	}

	if !svc.ValidateCookieSession(cookieID) || svc.ValidateHeaderSession(cookieID) {
		t.Error("sessão de cookie não deve valer como header")
	}
	if !svc.ValidateHeaderSession(headerID) || svc.ValidateCookieSession(headerID) {
		t.Error("sessão de header não deve valer como cookie")
	}

	// Passou da metade do TTL: validar renova por mais 24h.
	*now = now.Add(13 * time.Hour)
	if !svc.ValidateCookieSession(cookieID) {
		t.Fatal("sessão deveria continuar válida após 13h")
	}
	*now = now.Add(12 * time.Hour)
	if !svc.ValidateCookieSession(cookieID) {
		t.Error("sessão renovada deveria continuar válida 25h após criação")
	}
	// Header não foi validado em 13h, então já expirou com 25h.
	if svc.ValidateHeaderSession(headerID) {
		t.Error("sessão de header sem renovação deveria ter expirado")
	}

	svc.RevokeSession(cookieID)
	if svc.ValidateCookieSession(cookieID) {
		t.Error("sessão revogada não pode continuar válida")
	}
}

func TestLoginCodeSingleUseAndExpiration(t *testing.T) {
	t.Parallel()

	svc, now := newServiceWithClock("mestre")

	code, err := svc.IssueLoginCode()
	if err != nil {
		t.Fatalf("IssueLoginCode: %v", err)
	}
	sid, ok := svc.ExchangeLoginCode(code)
	if !ok || sid == "" {
		t.Fatalf("ExchangeLoginCode falhou: ok=%v sid=%q", ok, sid)
	}
	if !svc.ValidateCookieSession(sid) || svc.ValidateHeaderSession(sid) {
		t.Error("código de login deve criar apenas sessão de cookie")
	}
	// Reuso do mesmo código tem de falhar.
	if sid2, ok := svc.ExchangeLoginCode(code); ok || sid2 != "" {
		t.Errorf("replay de código deveria falhar: ok=%v sid=%q", ok, sid2)
	}

	expired, err := svc.IssueLoginCode()
	if err != nil {
		t.Fatalf("IssueLoginCode: %v", err)
	}
	*now = now.Add(loginCodeTTL)
	if sid2, ok := svc.ExchangeLoginCode(expired); ok || sid2 != "" {
		t.Errorf("código expirado deveria falhar: ok=%v sid=%q", ok, sid2)
	}
}

func TestWSTicketSingleUseAndExpiration(t *testing.T) {
	t.Parallel()

	svc, now := newServiceWithClock("mestre")

	ticket, err := svc.IssueWSTicket()
	if err != nil {
		t.Fatalf("IssueWSTicket: %v", err)
	}
	if !svc.ConsumeWSTicket(ticket) {
		t.Fatal("ticket válido foi recusado")
	}
	if svc.ConsumeWSTicket(ticket) {
		t.Error("replay de ticket deveria ser recusado")
	}

	expired, err := svc.IssueWSTicket()
	if err != nil {
		t.Fatalf("IssueWSTicket: %v", err)
	}
	*now = now.Add(wsTicketTTL)
	if svc.ConsumeWSTicket(expired) {
		t.Error("ticket expirado deveria ser recusado")
	}
}

func TestFailureRateLimit(t *testing.T) {
	t.Parallel()

	svc, now := newServiceWithClock("mestre")
	const ip = "127.0.0.1"

	for range maxFailures {
		if !svc.AllowAttempt(ip) {
			t.Fatal("não deveria bloquear antes de atingir o limite")
		}
		svc.RecordFailure(ip)
	}
	if svc.AllowAttempt(ip) {
		t.Error("deveria bloquear após atingir maxFailures")
	}
	// Outro IP continua livre.
	if !svc.AllowAttempt("10.0.0.2") {
		t.Error("bloqueio não deveria vazar para outro cliente")
	}
	// Depois da janela, libera de novo.
	*now = now.Add(failureWindow + time.Second)
	if !svc.AllowAttempt(ip) {
		t.Error("deveria liberar após o fim da janela")
	}
}

func TestCapacityLimitsAndConcurrency(t *testing.T) {
	t.Parallel()

	svc := NewService("mestre")
	for range maxSessions + 10 {
		if _, err := svc.CreateSession(KindCookie); err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
	}
	svc.mu.Lock()
	if len(svc.sessions) != maxSessions {
		t.Errorf("sessions = %d, quer no máximo %d", len(svc.sessions), maxSessions)
	}
	svc.mu.Unlock()

	code, _ := svc.IssueLoginCode()
	var (
		wg        sync.WaitGroup
		winners   int
		winnersMu sync.Mutex
	)
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok := svc.ExchangeLoginCode(code); ok {
				winnersMu.Lock()
				winners++
				winnersMu.Unlock()
			}
		}()
	}
	wg.Wait()
	if winners != 1 {
		t.Errorf("código consumido %d vezes em paralelo, quer exatamente 1", winners)
	}

	ticket, _ := svc.IssueWSTicket()
	winners = 0
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if svc.ConsumeWSTicket(ticket) {
				winnersMu.Lock()
				winners++
				winnersMu.Unlock()
			}
		}()
	}
	wg.Wait()
	if winners != 1 {
		t.Errorf("ticket consumido %d vezes em paralelo, quer exatamente 1", winners)
	}
}
