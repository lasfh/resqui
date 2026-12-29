package oauth2

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/auth"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// As autorizações vencem: passado o prazo, o state não vale mais.
func TestAuthorizationsExpire(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	a := &authorizations{now: func() time.Time { return now }}
	if err := a.open(&authorization{state: "s1"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.status("s1"); !ok {
		t.Fatal("recém-aberta não encontrada")
	}
	if _, ok := a.status("s"); ok {
		t.Error("state parcial casou")
	}
	now = now.Add(authorizationTTL + time.Second)
	if _, ok := a.take("s1"); ok {
		t.Error("autorização vencida foi tomada")
	}
}

// Abrir e concluir autorizações em laço não faz a lista crescer: as
// concluídas mais antigas saem, e as pendentes continuam no teto delas.
func TestCompletedAuthorizationsDoNotGrowUnbounded(t *testing.T) {
	a := newAuthorizations()
	rejection := errors.New("access_denied")
	last := ""
	for round := range 20 {
		for i := range MaxPendingAuthorizations {
			state := fmt.Sprintf("s-%d-%d", round, i)
			if err := a.open(&authorization{state: state}); err != nil {
				t.Fatalf("abrir %s: %v", state, err)
			}
			if _, ok := a.take(state); !ok {
				t.Fatalf("tomar %s falhou", state)
			}
			a.finish(state, nil, rejection)
			last = state
		}
	}
	if n := len(a.list); n > maxStoredAuthorizations {
		t.Errorf("a lista cresceu para %d, teto %d", n, maxStoredAuthorizations)
	}
	if st, ok := a.status(last); !ok || st.Status != dto.AuthStatusFailed {
		t.Errorf("a concluída mais recente sumiu: %+v %v", st, ok)
	}
	for i := range MaxPendingAuthorizations {
		if err := a.open(&authorization{state: fmt.Sprintf("p-%d", i)}); err != nil {
			t.Fatalf("pendente %d: %v", i, err)
		}
	}
	if err := a.open(&authorization{state: "p-a-mais"}); err == nil {
		t.Error("o teto de pendentes deixou de valer")
	}
}

// A falha de uma autorização fica guardada como erro e sai no idioma de quem
// consulta a pendência, não no de quem a concluiu.
func TestAuthorizationStatusInCallerLocale(t *testing.T) {
	a := newAuthorizations()
	if err := a.open(&authorization{state: "s1"}); err != nil {
		t.Fatal(err)
	}
	a.finish("s1", nil, i18n.New("o retorno trouxe um token pronto, mas este fluxo só aceita o código de autorização"))
	st, ok := a.status("s1")
	if !ok || st.Status != dto.AuthStatusFailed {
		t.Fatalf("situação = %+v, %v", st, ok)
	}
	want := map[i18n.Locale]string{
		i18n.PtBR: "o retorno trouxe um token pronto, mas este fluxo só aceita o código de autorização",
		i18n.En:   "the redirect returned a token directly, but this flow only accepts the authorization code",
		i18n.Es:   "la redirección trajo un token ya emitido, pero este flujo solo acepta el código de autorización",
	}
	if st.Error != want[i18n.PtBR] {
		t.Errorf("Error sem idioma = %q, quer o português", st.Error)
	}
	for l, text := range want {
		if got := st.inLocale(l).Error; got != text {
			t.Errorf("%s = %q, quer %q", l, got, text)
		}
	}
}

// fakeClock é um relógio que só anda quando o teste manda.
type fakeClock struct{ now time.Time }

// read devolve a hora do relógio: é o que a lista recebe no lugar do time.Now.
func (c *fakeClock) read() time.Time { return c.now }

// advance adianta o relógio.
func (c *fakeClock) advance(d time.Duration) { c.now = c.now.Add(d) }

// newClockedAuthorizations devolve uma lista vazia com um relógio parado.
func newClockedAuthorizations() (*authorizations, *fakeClock) {
	clk := &fakeClock{now: time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)}
	return &authorizations{now: clk.read}, clk
}

// A lista nova está vazia e usa o relógio de verdade: a que ela abre vence
// daqui a dez minutos.
func TestNewAuthorizations(t *testing.T) {
	a := newAuthorizations()
	if len(a.list) != 0 {
		t.Fatalf("a lista nova tem %d autorizações", len(a.list))
	}
	before := time.Now()
	x := &authorization{state: "s1"}
	if err := a.open(x); err != nil {
		t.Fatal(err)
	}
	if min, max := before.Add(authorizationTTL), time.Now().Add(authorizationTTL); x.expiresAt.Before(min) || x.expiresAt.After(max) {
		t.Errorf("a autorização vence em %v, quer entre %v e %v", x.expiresAt, min, max)
	}
	if x.stateLabel != dto.AuthStatusPending {
		t.Errorf("a recém-aberta está %q, quer pendente", x.stateLabel)
	}
}

// Os prazos e os tetos têm os valores de sempre: a tela e o provedor contam
// com eles.
func TestAuthorizationTTLsAndLimits(t *testing.T) {
	if authorizationTTL != 10*time.Minute || resultRetentionTTL != 2*time.Minute || exchangeTimeout != 45*time.Second {
		t.Errorf("prazos = %v, %v e %v; quer 10 min, 2 min e 45 s", authorizationTTL, resultRetentionTTL, exchangeTimeout)
	}
	if MaxPendingAuthorizations != 16 || maxStoredAuthorizations != 64 {
		t.Errorf("tetos = %d pendentes e %d guardadas; quer 16 e 64", MaxPendingAuthorizations, maxStoredAuthorizations)
	}
}

// O state vale uma vez: a autorização tomada por um retorno não é tomada por
// outro, nem depois de concluída. Quem a toma recebe uma cópia do que a troca
// precisa.
func TestAuthorizationIsSingleUse(t *testing.T) {
	a, _ := newClockedAuthorizations()
	cfg := auth.OAuth2Config{GrantType: auth.GrantAuthorizationCodePKCE, ClientID: "cliente"}
	orig := &authorization{state: "s1", cfg: cfg, verifier: auth.NewSecret("verificador"), redirect: "http://r/cb", collectionID: "c1"}
	if err := a.open(orig); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.take("outro"); ok {
		t.Error("tomou uma autorização que não existe")
	}
	x, ok := a.take("s1")
	if !ok {
		t.Fatal("a autorização pendente não foi tomada")
	}
	if x.state != "s1" || x.cfg.ClientID != "cliente" || x.verifier.Reveal() != "verificador" || x.redirect != "http://r/cb" || x.collectionID != "c1" {
		t.Errorf("tomada = %+v", x)
	}
	// É cópia: mexer nela não mexe na guardada.
	x.collectionID = "outra"
	if orig.collectionID != "c1" {
		t.Error("quem tomou recebeu a própria autorização, e não uma cópia")
	}
	// Tomada, continua pendente para quem consulta — a troca está em curso —,
	// e não é tomada de novo.
	if st, ok := a.status("s1"); !ok || st.Status != dto.AuthStatusPending {
		t.Errorf("tomada e ainda sem desfecho = %+v, %v; quer pendente", st, ok)
	}
	if _, ok := a.take("s1"); ok {
		t.Error("a mesma autorização foi tomada duas vezes")
	}
	token := providerToken()
	a.finish("s1", &token, nil)
	if _, ok := a.take("s1"); ok {
		t.Error("a autorização concluída foi tomada")
	}
}

// A autorização que nunca foi tomada mas já tem desfecho também não se toma:
// vale a situação, e não só a marca de quem a tomou.
func TestFinishedAuthorizationCannotBeTaken(t *testing.T) {
	a, _ := newClockedAuthorizations()
	if err := a.open(&authorization{state: "s1"}); err != nil {
		t.Fatal(err)
	}
	a.finish("s1", nil, errors.New("recusada"))
	if _, ok := a.take("s1"); ok {
		t.Error("a autorização que já falhou foi tomada")
	}
}

// O state vazio não casa com nada — nem com uma autorização que, por engano,
// tivesse sido aberta sem state: sem state o retorno não tem proteção.
func TestEmptyStateNeverMatches(t *testing.T) {
	a, _ := newClockedAuthorizations()
	if err := a.open(&authorization{state: ""}); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.status(""); ok {
		t.Error("o state vazio achou uma autorização")
	}
	if _, ok := a.take(""); ok {
		t.Error("o state vazio tomou uma autorização")
	}
}

// O state é procurado na lista inteira, e casa só o igual: nem o começo, nem
// o fim, nem outra caixa.
func TestStateMatchesExactString(t *testing.T) {
	a, _ := newClockedAuthorizations()
	for _, state := range []string{"primeira", "segunda", "terceira"} {
		if err := a.open(&authorization{state: state, collectionID: "de-" + state}); err != nil {
			t.Fatal(err)
		}
	}
	for _, state := range []string{"primeira", "segunda", "terceira"} {
		if x, ok := a.take(state); !ok || x.collectionID != "de-"+state {
			t.Errorf("take(%q) = %+v, %v", state, x, ok)
		}
	}
	for _, state := range []string{"segund", "segundaa", "egunda", "SEGUNDA", " segunda"} {
		if _, ok := a.status(state); ok {
			t.Errorf("status(%q) achou uma autorização", state)
		}
	}
}

// finish registra o desfecho: com o token, só o que se pode contar dele (e
// nunca o valor); com o erro, a falha, sem token. Concluir o que não existe
// não faz nada.
func TestFinishRecordsOutcome(t *testing.T) {
	a, _ := newClockedAuthorizations()
	for _, state := range []string{"boa", "ruim"} {
		if err := a.open(&authorization{state: state}); err != nil {
			t.Fatal(err)
		}
	}
	token := providerToken()
	a.finish("boa", &token, nil)
	st, ok := a.status("boa")
	if !ok || st.Status != dto.AuthStatusCompleted || st.Error != "" || st.cause != nil || !sameTokenInfo(st.Token, freshTokenInfo()) {
		t.Errorf("concluída = %+v (token %+v), %v", st, st.Token, ok)
	}

	rejection := errors.New("o provedor recusou")
	// O token que vem junto de um erro (o zero, de uma troca que falhou) não
	// é guardado.
	a.finish("ruim", &auth.Token{}, rejection)
	st, ok = a.status("ruim")
	if !ok || st.Status != dto.AuthStatusFailed || st.Error != "o provedor recusou" || st.cause != rejection || st.Token != nil {
		t.Errorf("falhou = %+v, %v", st, ok)
	}
	// E a situação devolvida é a de quem responde, sem a causa.
	if got := st.inLocale(i18n.PtBR); got != (dto.AuthorizationStatus{Status: dto.AuthStatusFailed, Error: "o provedor recusou"}) {
		t.Errorf("no idioma = %+v", got)
	}

	a.finish("nao-existe", &token, nil)
	if len(a.list) != 2 {
		t.Errorf("concluir o que não existe mudou a lista: %d", len(a.list))
	}
}

// A situação sem falha sai igual em qualquer idioma: não há o que traduzir.
func TestStatusWithoutErrorIsLocaleIndependent(t *testing.T) {
	a, _ := newClockedAuthorizations()
	if err := a.open(&authorization{state: "s1"}); err != nil {
		t.Fatal(err)
	}
	st, _ := a.status("s1")
	for _, l := range []i18n.Locale{i18n.PtBR, i18n.En, i18n.Es} {
		if got := st.inLocale(l); got != (dto.AuthorizationStatus{Status: dto.AuthStatusPending}) {
			t.Errorf("%s = %+v, quer só pendente", l, got)
		}
	}
}

// O desfecho fica consultável por dois minutos depois do retorno, mesmo que a
// validade da autorização acabasse antes; o que veio cedo não encurta a
// validade.
func TestOutcomeRemainsQueryableAfterRedirect(t *testing.T) {
	a, clk := newClockedAuthorizations()
	for _, state := range []string{"cedo", "tarde"} {
		if err := a.open(&authorization{state: state}); err != nil {
			t.Fatal(err)
		}
	}
	rejection := errors.New("recusada")
	// Um minuto depois de aberta: a sobrevida acabaria aos três, e vale a
	// validade, que vai até os dez.
	clk.advance(time.Minute)
	a.finish("cedo", nil, rejection)
	// Trinta segundos antes de vencer: o desfecho ganha dois minutos, e a
	// autorização passa a valer até os onze e meio.
	clk.advance(8*time.Minute + 30*time.Second)
	a.finish("tarde", nil, rejection)

	clk.advance(29 * time.Second) // 9 min 59 s
	if _, ok := a.status("cedo"); !ok {
		t.Error("a concluída cedo sumiu antes de a validade acabar")
	}
	clk.advance(time.Second) // 10 min: a validade acabou
	if _, ok := a.status("cedo"); ok {
		t.Error("a concluída cedo passou da validade")
	}
	if _, ok := a.status("tarde"); !ok {
		t.Error("a concluída tarde sumiu com a validade, sem a sobrevida do desfecho")
	}
	clk.advance(89 * time.Second) // 11 min 29 s
	if _, ok := a.status("tarde"); !ok {
		t.Error("a concluída tarde sumiu antes do fim da sobrevida")
	}
	clk.advance(time.Second) // 11 min 30 s
	if _, ok := a.status("tarde"); ok {
		t.Error("a concluída tarde passou da sobrevida")
	}
}

// A autorização vale até o último instante antes do prazo, e não no prazo.
func TestAuthorizationExpiresAtExactDeadline(t *testing.T) {
	a, clk := newClockedAuthorizations()
	if err := a.open(&authorization{state: "s1"}); err != nil {
		t.Fatal(err)
	}
	clk.advance(authorizationTTL - time.Nanosecond)
	if _, ok := a.status("s1"); !ok {
		t.Error("um instante antes do prazo, a autorização já não valia")
	}
	clk.advance(time.Nanosecond)
	if _, ok := a.status("s1"); ok {
		t.Error("no prazo, a autorização ainda valia")
	}
}

// As vencidas saem da lista a cada consulta, e a lista não fica segurando o
// que saiu: a autorização guarda a configuração do cliente, com o segredo.
func TestExpiredAuthorizationsAreClearedFromList(t *testing.T) {
	a, clk := newClockedAuthorizations()
	for i := range 3 {
		if err := a.open(&authorization{state: fmt.Sprintf("s%d", i)}); err != nil {
			t.Fatal(err)
		}
		clk.advance(time.Minute)
	}
	// 3 min depois da primeira; aos 10 min ela vence, e as outras duas não.
	clk.advance(7 * time.Minute)
	if _, ok := a.status("s1"); !ok {
		t.Fatal("a segunda venceu junto com a primeira")
	}
	if _, ok := a.status("s0"); ok {
		t.Error("a primeira não venceu")
	}
	if len(a.list) != 2 || a.list[0].state != "s1" || a.list[1].state != "s2" {
		t.Fatalf("ficaram %d na lista", len(a.list))
	}
	if leftover := a.list[:3][2]; leftover != nil {
		t.Errorf("a lista ainda segura a que saiu: %+v", leftover)
	}
	// Todas vencidas: a lista esvazia.
	clk.advance(time.Hour)
	if _, ok := a.status("s2"); ok || len(a.list) != 0 {
		t.Errorf("uma hora depois sobraram %d", len(a.list))
	}
}

// O teto é das pendentes: a décima sétima é recusada com a frase de sempre,
// e volta a caber quando uma das dezesseis vence ou ganha desfecho. A recusa
// não põe nada na lista.
func TestMaxPendingAuthorizations(t *testing.T) {
	a, clk := newClockedAuthorizations()
	for i := range MaxPendingAuthorizations {
		if err := a.open(&authorization{state: fmt.Sprintf("p%d", i)}); err != nil {
			t.Fatalf("pendente %d: %v", i, err)
		}
		clk.advance(time.Second)
	}
	err := a.open(&authorization{state: "a-mais"})
	assertFailure(t, err, apperr.TooManyRequests, "há autorizações demais à espera do navegador; conclua ou aguarde alguns minutos")
	for locale, want := range map[i18n.Locale]string{
		i18n.En: "too many authorizations are waiting for the browser; finish one or wait a few minutes",
		i18n.Es: "hay demasiadas autorizaciones esperando al navegador; completa alguna o espera unos minutos",
	} {
		if got := i18n.Localize(err, locale); got != want {
			t.Errorf("em %s = %q, quer %q", locale, got, want)
		}
	}
	if _, ok := a.status("a-mais"); ok || len(a.list) != MaxPendingAuthorizations {
		t.Errorf("a recusada entrou na lista (%d)", len(a.list))
	}

	// Uma com desfecho deixa de contar.
	a.finish("p3", nil, errors.New("recusada"))
	if err := a.open(&authorization{state: "no-lugar-da-concluida"}); err != nil {
		t.Errorf("com uma concluída, a nova não coube: %v", err)
	}
	if err := a.open(&authorization{state: "a-mais"}); err == nil {
		t.Error("o teto deixou de valer depois de uma concluída")
	}
	// A primeira vence (foi aberta 16 s antes de agora): a vaga dela volta.
	clk.advance(authorizationTTL - 16*time.Second)
	if err := a.open(&authorization{state: "no-lugar-da-vencida"}); err != nil {
		t.Errorf("com uma vencida, a nova não coube: %v", err)
	}
	if err := a.open(&authorization{state: "a-mais"}); err == nil {
		t.Error("o teto deixou de valer depois de uma vencida")
	}
}

// Com a lista cheia, quem sai para a nova entrar é a concluída mais antiga —
// nunca uma pendente, e nunca mais de uma além do preciso.
func TestFullListEvictsOldestFinished(t *testing.T) {
	a, _ := newClockedAuthorizations()
	// 15 pendentes que ficam, e concluídas até encher a lista (64).
	for i := range MaxPendingAuthorizations - 1 {
		if err := a.open(&authorization{state: fmt.Sprintf("p%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	finished := maxStoredAuthorizations - (MaxPendingAuthorizations - 1)
	for i := range finished {
		state := fmt.Sprintf("c%d", i)
		if err := a.open(&authorization{state: state}); err != nil {
			t.Fatalf("abrir %s: %v", state, err)
		}
		a.finish(state, nil, errors.New("recusada"))
	}
	if len(a.list) != maxStoredAuthorizations {
		t.Fatalf("a lista tem %d, quer cheia (%d)", len(a.list), maxStoredAuthorizations)
	}
	if err := a.open(&authorization{state: "nova"}); err != nil {
		t.Fatal(err)
	}
	if len(a.list) != maxStoredAuthorizations {
		t.Errorf("depois da nova a lista tem %d, quer %d: saiu mais de uma, ou nenhuma", len(a.list), maxStoredAuthorizations)
	}
	if _, ok := a.status("c0"); ok {
		t.Error("a concluída mais antiga ficou")
	}
	for _, state := range []string{"c1", "nova", "p0", fmt.Sprintf("p%d", MaxPendingAuthorizations-2)} {
		if _, ok := a.status(state); !ok {
			t.Errorf("%s saiu da lista", state)
		}
	}
}

// A autorização que um retorno já tomou, e cuja troca ainda está em curso,
// continua pendente para a lista: conta no teto das pendentes — a vaga dela só
// volta com o desfecho — e não é a que sai quando a lista enche, nem sendo a
// mais antiga. Sem ela na lista, o desfecho da troca não teria onde ficar.
func TestExchangingAuthorizationRemainsPending(t *testing.T) {
	// No teto: dezesseis pendentes, uma delas já tomada.
	a, _ := newClockedAuthorizations()
	for i := range MaxPendingAuthorizations {
		if err := a.open(&authorization{state: fmt.Sprintf("p%d", i)}); err != nil {
			t.Fatalf("pendente %d: %v", i, err)
		}
	}
	if _, ok := a.take("p0"); !ok {
		t.Fatal("a pendente não foi tomada")
	}
	assertFailure(t, a.open(&authorization{state: "a-mais"}), apperr.TooManyRequests,
		"há autorizações demais à espera do navegador; conclua ou aguarde alguns minutos")
	token := providerToken()
	a.finish("p0", &token, nil)
	if err := a.open(&authorization{state: "no-lugar-da-trocada"}); err != nil {
		t.Errorf("com o desfecho da que estava sendo trocada, a nova não coube: %v", err)
	}

	// Com a lista cheia: a mais antiga é a que está sendo trocada, e quem sai é
	// a concluída mais antiga.
	a, _ = newClockedAuthorizations()
	if err := a.open(&authorization{state: "trocando"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.take("trocando"); !ok {
		t.Fatal("a pendente não foi tomada")
	}
	for i := range maxStoredAuthorizations - 1 {
		state := fmt.Sprintf("c%d", i)
		if err := a.open(&authorization{state: state}); err != nil {
			t.Fatalf("abrir %s: %v", state, err)
		}
		a.finish(state, nil, errors.New("recusada"))
	}
	if len(a.list) != maxStoredAuthorizations {
		t.Fatalf("a lista tem %d, quer cheia (%d)", len(a.list), maxStoredAuthorizations)
	}
	if err := a.open(&authorization{state: "nova"}); err != nil {
		t.Fatal(err)
	}
	if st, ok := a.status("trocando"); !ok || st.Status != dto.AuthStatusPending {
		t.Errorf("a que estava sendo trocada = %+v, %v; quer na lista, pendente", st, ok)
	}
	if _, ok := a.status("c0"); ok {
		t.Error("a concluída mais antiga ficou")
	}
	// E o desfecho da troca ainda tem onde ficar.
	a.finish("trocando", &token, nil)
	if st, ok := a.status("trocando"); !ok || st.Status != dto.AuthStatusCompleted {
		t.Errorf("depois da troca = %+v, %v; quer concluída", st, ok)
	}
}

// Tomar a autorização não renova a validade dela: o retorno que chega no fim
// do prazo tem só o que resta dele (a troca tem o prazo dela, bem menor), e a
// autorização vence na hora de sempre.
func TestTakeDoesNotExtendTTL(t *testing.T) {
	a, clk := newClockedAuthorizations()
	if err := a.open(&authorization{state: "s1"}); err != nil {
		t.Fatal(err)
	}
	clk.advance(authorizationTTL - time.Minute)
	if _, ok := a.take("s1"); !ok {
		t.Fatal("a pendente não foi tomada")
	}
	clk.advance(time.Minute - time.Nanosecond)
	if _, ok := a.status("s1"); !ok {
		t.Error("um instante antes do prazo, a autorização tomada já não valia")
	}
	clk.advance(time.Nanosecond)
	if _, ok := a.status("s1"); ok {
		t.Error("no prazo de sempre, a autorização tomada ainda valia: tomar renovou a validade")
	}
}

// A lista serve a pedidos simultâneos: com muitos retornos disputando as
// mesmas autorizações, cada uma é tomada uma vez só. (Com -race, é também o
// que confere a trava.)
func TestAuthorizationsConcurrentAccess(t *testing.T) {
	a := newAuthorizations()
	const openCount, contenders = MaxPendingAuthorizations, 8
	for i := range openCount {
		if err := a.open(&authorization{state: fmt.Sprintf("s%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	var taken atomic.Int32
	var wg sync.WaitGroup
	for i := range openCount {
		state := fmt.Sprintf("s%d", i)
		for range contenders {
			wg.Go(func() {
				if _, ok := a.take(state); ok {
					taken.Add(1)
					token := providerToken()
					a.finish(state, &token, nil)
				}
				a.status(state)
				// Abrir disputa a mesma trava; além do teto, só é recusada.
				_ = a.open(&authorization{state: "outra-" + state})
			})
		}
	}
	wg.Wait()
	if n := taken.Load(); n != openCount {
		t.Errorf("%d autorizações tomadas, quer %d: uma por state", n, openCount)
	}
	for i := range openCount {
		if st, ok := a.status(fmt.Sprintf("s%d", i)); !ok || st.Status != dto.AuthStatusCompleted {
			t.Errorf("s%d = %+v, %v; quer concluída", i, st, ok)
		}
	}
}
