package oauth2

import (
	"crypto/subtle"
	"slices"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/auth"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// authorizationStatus guarda o erro original junto ao DTO para localizá-lo
// no idioma de quem consulta a pendência.
type authorizationStatus struct {
	dto.AuthorizationStatus
	cause error
}

func (s authorizationStatus) inLocale(l i18n.Locale) dto.AuthorizationStatus {
	if s.cause != nil {
		s.Error = i18n.Localize(s.cause, l)
	}
	return s.AuthorizationStatus
}

// authorization é um fluxo com navegador em andamento: o que a troca do code vai
// precisar e o desfecho, para a tela consultar.
type authorization struct {
	state        string
	cfg          auth.OAuth2Config
	verifier     auth.Secret
	redirect     string
	collectionID string
	expiresAt    time.Time

	stateLabel string
	// exchanging marca a autorização que já foi tomada por um retorno: o state
	// vale uma vez só, e um segundo retorno com ele não troca nada.
	exchanging bool
	// err fica como erro, e não como texto, para sair no idioma de quem
	// consultar a pendência.
	err   error
	token *dto.TokenInfo
}

// authorizations mantém em memória os fluxos OAuth 2.0 aguardando retorno do navegador.
type authorizations struct {
	mu   sync.Mutex
	list []*authorization
	now  func() time.Time
}

// newAuthorizations devolve a lista vazia, com o relógio de verdade.
func newAuthorizations() *authorizations {
	return &authorizations{now: time.Now}
}

// prune tira as vencidas. Chamado com a trava tomada.
func (a *authorizations) prune() {
	now := a.now()
	alive := a.list[:0]
	for _, x := range a.list {
		if now.Before(x.expiresAt) {
			alive = append(alive, x)
		}
	}
	clear(a.list[len(alive):])
	a.list = alive
}

// open registra uma autorização nova, recusando além do teto.
func (a *authorizations) open(x *authorization) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.prune()
	pending := 0
	for _, y := range a.list {
		if y.stateLabel == dto.AuthStatusPending {
			pending++
		}
	}
	if pending >= MaxPendingAuthorizations {
		return apperr.Fail(apperr.TooManyRequests,
			i18n.New("há autorizações demais à espera do navegador; conclua ou aguarde alguns minutos"))
	}
	// Segundo teto para evitar crescimento ilimitado ao abrir/concluir em laço.
	for len(a.list) >= maxStoredAuthorizations {
		i := slices.IndexFunc(a.list, func(y *authorization) bool { return y.stateLabel != dto.AuthStatusPending })
		if i < 0 {
			break
		}
		a.list = slices.Delete(a.list, i, i+1)
	}
	x.stateLabel = dto.AuthStatusPending
	x.expiresAt = a.now().Add(authorizationTTL)
	a.list = append(a.list, x)
	return nil
}

// find compara o state em tempo constante. Chamado com a trava tomada.
func (a *authorizations) find(state string) *authorization {
	a.prune()
	var found *authorization
	for _, x := range a.list {
		if subtle.ConstantTimeCompare([]byte(x.state), []byte(state)) == 1 && state != "" {
			found = x
		}
	}
	return found
}

// status devolve o desfecho de uma autorização; falso se não existe ou venceu.
func (a *authorizations) status(state string) (authorizationStatus, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	x := a.find(state)
	if x == nil {
		return authorizationStatus{}, false
	}
	st := authorizationStatus{
		AuthorizationStatus: dto.AuthorizationStatus{Status: x.stateLabel, Token: x.token},
		cause:               x.err,
	}
	if x.err != nil {
		st.Error = x.err.Error()
	}
	return st, true
}

// take marca a autorização como usada e devolve uma cópia do que a troca
// precisa. Falso quando não existe, venceu ou já foi tomada: é o uso único.
func (a *authorizations) take(state string) (authorization, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	x := a.find(state)
	if x == nil || x.exchanging || x.stateLabel != dto.AuthStatusPending {
		return authorization{}, false
	}
	x.exchanging = true
	return *x, true
}

// finish registra o desfecho da troca. O erro chega à tela pelas rotas de
// pendência; ele vem do auth, que nunca põe valor de credencial na mensagem.
func (a *authorizations) finish(state string, t *auth.Token, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	x := a.find(state)
	if x == nil {
		return
	}
	if err != nil {
		x.stateLabel, x.err = dto.AuthStatusFailed, err
	} else {
		x.stateLabel, x.token = dto.AuthStatusCompleted, tokenInfo(*t)
	}
	if end := a.now().Add(resultRetentionTTL); end.After(x.expiresAt) {
		x.expiresAt = end
	}
}
