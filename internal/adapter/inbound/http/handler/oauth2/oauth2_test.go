package oauth2

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	svcoauth2 "github.com/lasfh/resqui/internal/application/oauth2"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

const (
	testCallbackURL = "http://example.com/oauth2/callback"
	tokenJSON       = `{"tokenType":"Bearer","scope":"leitura","expiresAt":"2026-12-23T11:00:00Z","obtainedAt":"2026-12-23T10:00:00Z","hasRefreshToken":true}`
	emptyTokenJSON  = `{"tokenType":"","obtainedAt":"0001-01-01T00:00:00Z","hasRefreshToken":false}`
	stateJSON       = `{"grant":"client_credentials","interactive":false,"redirectUri":"` + testCallbackURL + `","cached":true,"token":` + tokenJSON + `}`
	emptyStateJSON  = `{"grant":"","interactive":false,"redirectUri":"","cached":false}`
	acquiredJSON    = `{"token":` + tokenJSON + `}`
	authURLJSON     = `{"authUrl":"https://provedor.test/authorize?state=s1","state":"s1"}`
	completedJSON   = `{"status":"done","token":` + tokenJSON + `}`
)

func sampleToken() *dto.TokenInfo {
	obtained := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	expires := obtained.Add(time.Hour)
	return &dto.TokenInfo{TokenType: "Bearer", Scope: "leitura", ExpiresAt: &expires, ObtainedAt: obtained, HasRefreshToken: true}
}

type fakeOAuth2Service struct {
	*recorder
	tokenState *dto.TokenState
	acquired   *dto.AcquiredToken
	authStatus *dto.AuthorizationStatus
	outcome    svcoauth2.CallbackOutcome
}

func quoteValue(text string) string {
	if len(text) > 200 {
		return fmt.Sprintf("(%d bytes)", len(text))
	}
	return fmt.Sprintf("%q", text)
}

func summarizePayload(c dto.OAuth2Payload) string {
	return fmt.Sprintf("tipo=%q grant=%q coleção=%s ambiente=%q force=%t", c.Auth.Type, c.Auth.Param("grant_type"), quoteValue(c.CollectionID), c.EnvironmentID, c.Force)
}

func (s *fakeOAuth2Service) Status(ctx context.Context, c dto.OAuth2Payload, callbackURL string) (dto.TokenState, error) {
	if err := s.record(ctx, "Status %s retorno=%s", summarizePayload(c), callbackURL); err != nil {
		return dto.TokenState{}, err
	}
	if s.tokenState != nil {
		return *s.tokenState, nil
	}
	return dto.TokenState{Grant: "client_credentials", RedirectURI: callbackURL, Cached: true, Token: sampleToken()}, nil
}

func (s *fakeOAuth2Service) Token(ctx context.Context, c dto.OAuth2Payload, callbackURL string) (dto.AcquiredToken, error) {
	if err := s.record(ctx, "Token %s retorno=%s", summarizePayload(c), callbackURL); err != nil {
		return dto.AcquiredToken{}, err
	}
	if s.acquired != nil {
		return *s.acquired, nil
	}
	return dto.AcquiredToken{Token: sampleToken()}, nil
}

func (s *fakeOAuth2Service) Forget(ctx context.Context, c dto.OAuth2Payload) error {
	return s.record(ctx, "Forget %s", summarizePayload(c))
}

func (s *fakeOAuth2Service) currentStatus() dto.AuthorizationStatus {
	if s.authStatus != nil {
		return *s.authStatus
	}
	return dto.AuthorizationStatus{Status: dto.AuthStatusCompleted, Token: sampleToken()}
}

func (s *fakeOAuth2Service) Pending(ctx context.Context, state string) (dto.AuthorizationStatus, error) {
	if err := s.record(ctx, "Pending %q", state); err != nil {
		return dto.AuthorizationStatus{}, err
	}
	return s.currentStatus(), nil
}

func (s *fakeOAuth2Service) Paste(ctx context.Context, state, rawURL string) (dto.AuthorizationStatus, error) {
	if err := s.record(ctx, "Paste %q %s", state, quoteValue(rawURL)); err != nil {
		return dto.AuthorizationStatus{}, err
	}
	return s.currentStatus(), nil
}

func (s *fakeOAuth2Service) Callback(ctx context.Context, state, rawURL string) (svcoauth2.CallbackOutcome, error) {
	if err := s.record(ctx, "Callback %q %q", state, rawURL); err != nil {
		// Com erro, o desfecho não pode ser tratado como concluído.
		return svcoauth2.OutcomeCompleted, err
	}
	return s.outcome, nil
}

func TestRoutes(t *testing.T) {
	const (
		clientBody    = `{"auth":{"type":"oauth2","params":{"grant_type":"client_credentials"}},"collectionId":"c1","environmentId":"e1"}`
		clientSummary = `tipo="oauth2" grant="client_credentials" coleção="c1" ambiente="e1" force=false`
		emptySummary  = `tipo="" grant="" coleção="" ambiente="" force=false`
		pasteBody     = `{"url":"http://127.0.0.1/cb?code=c&state=s1"}`
	)
	runCases(t, []testCase{
		{
			name: "estado", serve: (*Handler).Status, method: http.MethodPost, body: clientBody,
			status: http.StatusOK, wantBody: stateJSON, wantCalls: []string{"Status " + clientSummary + " retorno=" + testCallbackURL},
		},
		{
			name: "estado sem nada", serve: (*Handler).Status, method: http.MethodPost, body: `{}`, tokenSt: &dto.TokenState{},
			status: http.StatusOK, wantBody: emptyStateJSON, wantCalls: []string{"Status " + emptySummary + " retorno=" + testCallbackURL},
		},
		{
			name: "estado com force", serve: (*Handler).Status, method: http.MethodPost, body: `{"auth":{"type":"oauth2"},"force":true}`,
			status: http.StatusOK, wantBody: stateJSON,
			wantCalls: []string{`Status tipo="oauth2" grant="" coleção="" ambiente="" force=true retorno=` + testCallbackURL},
		},
		{
			// O redirect_uri deve usar o endereço da escuta, não o Host do pedido.
			name: "estado: o retorno é o da escuta", serve: (*Handler).Status, method: http.MethodPost, body: clientBody,
			listener: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 7117},
			status:   http.StatusOK, wantBody: strings.Replace(stateJSON, testCallbackURL, "http://127.0.0.1:7117/oauth2/callback", 1),
			wantCalls: []string{"Status " + clientSummary + " retorno=http://127.0.0.1:7117/oauth2/callback"},
		},
		{
			name: "obter o token", serve: (*Handler).Token, method: http.MethodPost, body: clientBody,
			status: http.StatusOK, wantBody: acquiredJSON, wantCalls: []string{"Token " + clientSummary + " retorno=" + testCallbackURL},
		},
		{
			name: "obter o token com force", serve: (*Handler).Token, method: http.MethodPost, body: `{"auth":{"type":"oauth2"},"force":true}`,
			listener: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 7117},
			status:   http.StatusOK, wantBody: acquiredJSON,
			wantCalls: []string{`Token tipo="oauth2" grant="" coleção="" ambiente="" force=true retorno=http://127.0.0.1:7117/oauth2/callback`},
		},
		{
			name: "obter o token abre uma autorização", serve: (*Handler).Token, method: http.MethodPost, body: clientBody,
			acquired: &dto.AcquiredToken{AuthURL: "https://provedor.test/authorize?state=s1", State: "s1"},
			status:   http.StatusOK, wantBody: authURLJSON, wantCalls: []string{"Token " + clientSummary + " retorno=" + testCallbackURL},
		},
		{
			name: "obter o token sem nada na resposta", serve: (*Handler).Token, method: http.MethodPost, body: `{}`, acquired: &dto.AcquiredToken{},
			status: http.StatusOK, wantBody: `{}`, wantCalls: []string{"Token " + emptySummary + " retorno=" + testCallbackURL},
		},
		{
			name: "obter o token sem nada no token", serve: (*Handler).Token, method: http.MethodPost, body: `{}`, acquired: &dto.AcquiredToken{Token: &dto.TokenInfo{}},
			status: http.StatusOK, wantBody: `{"token":` + emptyTokenJSON + `}`, wantCalls: []string{"Token " + emptySummary + " retorno=" + testCallbackURL},
		},
		{
			name: "esquecer", serve: (*Handler).Forget, method: http.MethodDelete, body: clientBody,
			status: http.StatusNoContent, wantCalls: []string{"Forget " + clientSummary},
		},
		{
			name: "consultar a pendência", serve: (*Handler).Pending, method: http.MethodGet, state: "s1",
			status: http.StatusOK, wantBody: completedJSON, wantCalls: []string{`Pending "s1"`},
		},
		{
			name: "consultar a pendência à espera", serve: (*Handler).Pending, method: http.MethodGet, state: "s1",
			authSt: &dto.AuthorizationStatus{Status: dto.AuthStatusPending},
			status: http.StatusOK, wantBody: `{"status":"pending"}`, wantCalls: []string{`Pending "s1"`},
		},
		{
			// Falha de autorização retorna 200 (status do fluxo, não erro HTTP).
			name: "consultar a pendência que falhou", serve: (*Handler).Pending, method: http.MethodGet, state: "s1", locale: i18n.En,
			authSt: &dto.AuthorizationStatus{Status: dto.AuthStatusFailed, Error: "authorization server rejected the request (access_denied)"},
			status: http.StatusOK, wantBody: `{"status":"error","error":"authorization server rejected the request (access_denied)"}`, wantCalls: []string{`Pending "s1"`},
		},
		{
			name: "consultar a pendência sem nada", serve: (*Handler).Pending, method: http.MethodGet, state: "s1",
			authSt: &dto.AuthorizationStatus{},
			status: http.StatusOK, wantBody: `{"status":""}`, wantCalls: []string{`Pending "s1"`},
		},
		{
			name: "colar a URL", serve: (*Handler).Paste, method: http.MethodPost, state: "s1", body: pasteBody,
			status: http.StatusOK, wantBody: completedJSON, wantCalls: []string{`Paste "s1" "http://127.0.0.1/cb?code=c&state=s1"`},
		},
		{
			name: "colar a URL de uma troca que falha", serve: (*Handler).Paste, method: http.MethodPost, state: "s1", body: pasteBody,
			authSt: &dto.AuthorizationStatus{Status: dto.AuthStatusFailed, Error: "sem rede"},
			status: http.StatusOK, wantBody: `{"status":"error","error":"sem rede"}`, wantCalls: []string{`Paste "s1" "http://127.0.0.1/cb?code=c&state=s1"`},
		},
		{
			name: "colar sem a URL", serve: (*Handler).Paste, method: http.MethodPost, state: "s1", body: `{}`,
			status: http.StatusOK, wantBody: completedJSON, wantCalls: []string{`Paste "s1" ""`},
		},
		{
			name: "colar a URL null", serve: (*Handler).Paste, method: http.MethodPost, state: "s1", body: `{"url":null}`,
			status: http.StatusOK, wantBody: completedJSON, wantCalls: []string{`Paste "s1" ""`},
		},

		{
			name: "estado de autenticação que não é OAuth 2.0", serve: (*Handler).Status, method: http.MethodPost, body: `{"auth":{"type":"bearer"}}`,
			errs:   map[string]error{"Status": appErr(apperr.InvalidInput, "a autenticação não é OAuth 2.0")},
			status: http.StatusBadRequest, wantBody: `{"error":"a autenticação não é OAuth 2.0"}`,
			wantCalls: []string{`Status tipo="bearer" grant="" coleção="" ambiente="" force=false retorno=` + testCallbackURL},
		},
		{
			name: "estado de autenticação que não é OAuth 2.0, em espanhol", serve: (*Handler).Status, method: http.MethodPost, body: `{}`, locale: i18n.Es,
			errs:   map[string]error{"Status": apperr.Fail(apperr.InvalidInput, i18n.New("a autenticação não é OAuth 2.0"))},
			status: http.StatusBadRequest, wantBody: `{"error":"la autenticación no es OAuth 2.0"}`,
			wantCalls: []string{"Status " + emptySummary + " retorno=" + testCallbackURL},
		},
		{
			name: "estado em coleção que não existe", serve: (*Handler).Status, method: http.MethodPost, body: clientBody,
			errs:   map[string]error{"Status": appErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`, wantCalls: []string{"Status " + clientSummary + " retorno=" + testCallbackURL},
		},
		{
			name: "estado com erro que ninguém classificou", serve: (*Handler).Status, method: http.MethodPost, body: clientBody,
			errs:   map[string]error{"Status": errors.New(untypedErr)},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Status " + clientSummary + " retorno=" + testCallbackURL},
		},
		{
			name: "obter o token com a configuração incompleta", serve: (*Handler).Token, method: http.MethodPost, body: clientBody,
			errs:   map[string]error{"Token": appErr(apperr.InvalidInput, "configurar autenticação oauth2: campo accessTokenUrl obrigatório")},
			status: http.StatusBadRequest, wantBody: `{"error":"configurar autenticação oauth2: campo accessTokenUrl obrigatório"}`,
			wantCalls: []string{"Token " + clientSummary + " retorno=" + testCallbackURL},
		},
		{
			name: "obter o token que o provedor recusa", serve: (*Handler).Token, method: http.MethodPost, body: clientBody,
			errs:   map[string]error{"Token": appErr(apperr.ExternalFailure, "obter o token OAuth 2.0: sem rede")},
			status: http.StatusBadGateway, wantBody: `{"error":"obter o token OAuth 2.0: sem rede"}`, wantCalls: []string{"Token " + clientSummary + " retorno=" + testCallbackURL},
		},
		{
			name: "obter o token além do teto de autorizações", serve: (*Handler).Token, method: http.MethodPost, body: clientBody, locale: i18n.En,
			errs:   map[string]error{"Token": apperr.Fail(apperr.TooManyRequests, i18n.New("há autorizações demais à espera do navegador; conclua ou aguarde alguns minutos"))},
			status: http.StatusTooManyRequests, wantBody: `{"error":"too many authorizations are waiting for the browser; finish one or wait a few minutes"}`,
			wantCalls: []string{"Token " + clientSummary + " retorno=" + testCallbackURL},
		},
		{
			name: "obter o token com erro que ninguém classificou", serve: (*Handler).Token, method: http.MethodPost, body: clientBody,
			errs:   map[string]error{"Token": errors.New(untypedErr)},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Token " + clientSummary + " retorno=" + testCallbackURL},
		},
		{
			name: "esquecer de autenticação que não é OAuth 2.0", serve: (*Handler).Forget, method: http.MethodDelete, body: `{}`,
			errs:   map[string]error{"Forget": appErr(apperr.InvalidInput, "a autenticação não é OAuth 2.0")},
			status: http.StatusBadRequest, wantBody: `{"error":"a autenticação não é OAuth 2.0"}`, wantCalls: []string{"Forget " + emptySummary},
		},
		{
			name: "esquecer com falha ao apagar", serve: (*Handler).Forget, method: http.MethodDelete, body: clientBody,
			errs:   map[string]error{"Forget": appErr(apperr.Internal, "apagar o token guardado: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Forget " + clientSummary},
		},
		{
			name: "consultar a pendência que não existe", serve: (*Handler).Pending, method: http.MethodGet, state: "nao-existe",
			errs:   map[string]error{"Pending": appErr(apperr.NotFound, "autorização não encontrada ou expirada; peça o token de novo")},
			status: http.StatusNotFound, wantBody: `{"error":"autorização não encontrada ou expirada; peça o token de novo"}`, wantCalls: []string{`Pending "nao-existe"`},
		},
		{
			name: "consultar a pendência com erro que ninguém classificou", serve: (*Handler).Pending, method: http.MethodGet, state: "s1",
			errs:   map[string]error{"Pending": errors.New(untypedErr)},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{`Pending "s1"`},
		},
		{
			name: "colar em pendência que não existe", serve: (*Handler).Paste, method: http.MethodPost, state: "nao-existe", body: pasteBody,
			errs:   map[string]error{"Paste": appErr(apperr.NotFound, "autorização não encontrada ou expirada; peça o token de novo")},
			status: http.StatusNotFound, wantBody: `{"error":"autorização não encontrada ou expirada; peça o token de novo"}`,
			wantCalls: []string{`Paste "nao-existe" "http://127.0.0.1/cb?code=c&state=s1"`},
		},
		{
			name: "colar a URL de outra autorização", serve: (*Handler).Paste, method: http.MethodPost, state: "s2", body: pasteBody, locale: i18n.Es,
			errs:   map[string]error{"Paste": apperr.Fail(apperr.InvalidInput, i18n.New("a URL colada não é o retorno desta autorização (o state não confere)"))},
			status: http.StatusBadRequest, wantBody: `{"error":"la URL pegada no es la redirección de esta autorización (el state no coincide)"}`,
			wantCalls: []string{`Paste "s2" "http://127.0.0.1/cb?code=c&state=s1"`},
		},
		{
			name: "colar com erro que ninguém classificou", serve: (*Handler).Paste, method: http.MethodPost, state: "s1", body: pasteBody,
			errs:   map[string]error{"Paste": errors.New(untypedErr)},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{`Paste "s1" "http://127.0.0.1/cb?code=c&state=s1"`},
		},
	})
}

func TestUnreadableBody(t *testing.T) {
	routes := []struct {
		name      string
		serve     func(*Handler, http.ResponseWriter, *http.Request)
		method    string
		before    string
		after     string
		wrongType string
		typeErr   string
		call      func(text string) string
	}{
		{
			"estado", (*Handler).Status, http.MethodPost, `{"collectionId":"`, `"}`,
			`{"force":"sim"}`, `{"error":"corpo inválido: json: cannot unmarshal string into Go struct field OAuth2Payload.force of type bool"}`,
			func(text string) string {
				return fmt.Sprintf(`Status tipo="" grant="" coleção=%s ambiente="" force=false retorno=%s`, quoteValue(text), testCallbackURL)
			},
		},
		{
			"obter o token", (*Handler).Token, http.MethodPost, `{"collectionId":"`, `"}`,
			`{"auth":[]}`, `{"error":"corpo inválido: json: cannot unmarshal array into Go struct field OAuth2Payload.auth of type collection.Auth"}`,
			func(text string) string {
				return fmt.Sprintf(`Token tipo="" grant="" coleção=%s ambiente="" force=false retorno=%s`, quoteValue(text), testCallbackURL)
			},
		},
		{
			"esquecer", (*Handler).Forget, http.MethodDelete, `{"collectionId":"`, `"}`,
			`[]`, `{"error":"corpo inválido: json: cannot unmarshal array into Go value of type dto.OAuth2Payload"}`,
			func(text string) string {
				return fmt.Sprintf(`Forget tipo="" grant="" coleção=%s ambiente="" force=false`, quoteValue(text))
			},
		},
		{
			"colar", (*Handler).Paste, http.MethodPost, `{"url":"`, `"}`,
			`{"url":1}`, `{"error":"corpo inválido: json: cannot unmarshal number into Go struct field .url of type string"}`,
			func(text string) string { return `Paste "nao-existe" ` + quoteValue(text) },
		},
	}
	var cases []testCase
	for _, r := range routes {
		wrapperLen := len(r.before) + len(r.after)
		base := testCase{serve: r.serve, method: r.method, state: "nao-existe", status: http.StatusBadRequest}
		reject := func(name, body, wantBody string) testCase {
			c := base
			c.name, c.body, c.wantBody = r.name+" "+name, body, wantBody
			return c
		}
		oversized := reject("com corpo um byte além do teto", fillToLimit(r.before, r.after, handler.MaxRequestBody+1), errTooLarge)
		oversized.status = http.StatusRequestEntityTooLarge
		fits := base
		fits.name, fits.body = r.name+" com o maior corpo que cabe", fillToLimit(r.before, r.after, handler.MaxRequestBody)
		fits.wantCalls = []string{r.call(strings.Repeat("a", handler.MaxRequestBody-wrapperLen))}
		// json.Decoder para no fim do primeiro valor, então o que vem depois não conta para o teto.
		trailing := base
		trailing.name, trailing.body = r.name+" com sobra depois do JSON, além do teto", r.before+"x"+r.after+strings.Repeat(" ", handler.MaxRequestBody)
		trailing.wantCalls = []string{r.call("x")}
		garbage := base
		garbage.name, garbage.body = r.name+" com lixo depois do JSON", r.before+"x"+r.after+" lixo"
		garbage.wantCalls = []string{r.call("x")}
		for _, c := range []*testCase{&fits, &trailing, &garbage} {
			c.status, c.wantBody = http.StatusOK, completedJSON
			switch r.name {
			case "estado":
				c.wantBody = stateJSON
			case "obter o token":
				c.wantBody = acquiredJSON
			case "esquecer":
				c.status, c.wantBody = http.StatusNoContent, ""
			}
		}
		cases = append(cases,
			reject("com corpo malformado", malformed, errEOF),
			reject("com campo desconhecido", unknownField, errUnknownField),
			reject("sem corpo", "", errEmpty),
			reject("com tipo errado", r.wrongType, r.typeErr),
			reject("com um texto solto", `"x"`, bareStringErr(r.name)),
			oversized, fits, trailing, garbage,
		)
	}
	runCases(t, cases)
}

func bareStringErr(route string) string {
	if route == "colar" {
		return `{"error":"corpo inválido: json: cannot unmarshal string into Go value of type struct { URL string \"json:\\\"url\\\"\" }"}`
	}
	return `{"error":"corpo inválido: json: cannot unmarshal string into Go value of type dto.OAuth2Payload"}`
}

// Garante que a página de retorno é fixa e não ecoa code, state nem error_description.
func TestCallbackPages(t *testing.T) {
	const target = "/oauth2/callback?code=c0d1g0-secreto&state=s1&error_description=%3Cscript%3Ealert(1)%3C/script%3E"
	call := []string{`Callback "s1" "` + target + `"`}
	type texts struct{ title, text string }
	pages := []struct {
		name    string
		outcome svcoauth2.CallbackOutcome
		status  int
		in      map[i18n.Locale]texts
	}{
		{
			"não reconhecido", svcoauth2.OutcomeUnrecognized, http.StatusBadRequest,
			map[i18n.Locale]texts{
				i18n.PtBR: {"Autorização não reconhecida", "Este retorno não corresponde a nenhuma autorização em andamento, ou ela já foi usada ou expirou. Volte ao Resqui e peça o token de novo."},
				i18n.En:   {"Authorization not recognized", "This redirect does not match any authorization in progress, or it was already used or has expired. Go back to Resqui and request the token again."},
				i18n.Es:   {"Autorización no reconocida", "Esta redirección no corresponde a ninguna autorización en curso, o ya se usó o caducó. Vuelve a Resqui y pide el token de nuevo."},
			},
		},
		{
			"incompleto", svcoauth2.OutcomeIncomplete, http.StatusBadRequest,
			map[i18n.Locale]texts{
				i18n.PtBR: {"Retorno incompleto", "O provedor não mandou o código de autorização. Copie a URL desta página e cole-a no Resqui para concluir."},
				i18n.En:   {"Incomplete redirect", "The provider did not send the authorization code. Copy the URL of this page and paste it into Resqui to finish."},
				i18n.Es:   {"Redirección incompleta", "El proveedor no envió el código de autorización. Copia la URL de esta página y pégala en Resqui para terminar."},
			},
		},
		{
			"não concluído", svcoauth2.OutcomeFailed, http.StatusBadGateway,
			map[i18n.Locale]texts{
				i18n.PtBR: {"A autorização não foi concluída", "O Resqui não conseguiu obter o token. Volte ao Resqui para ver o motivo."},
				i18n.En:   {"The authorization was not completed", "Resqui could not get the token. Go back to Resqui to see why."},
				i18n.Es:   {"La autorización no se completó", "Resqui no pudo obtener el token. Vuelve a Resqui para ver el motivo."},
			},
		},
		{
			"concluído", svcoauth2.OutcomeCompleted, http.StatusOK,
			map[i18n.Locale]texts{
				i18n.PtBR: {"Autorização concluída", "O token foi guardado no Resqui. Pode fechar esta aba e voltar ao aplicativo."},
				i18n.En:   {"Authorization complete", "The token was saved in Resqui. You can close this tab and go back to the app."},
				i18n.Es:   {"Autorización completada", "El token se guardó en Resqui. Puedes cerrar esta pestaña y volver a la aplicación."},
			},
		},
		{
			"desconhecido", svcoauth2.CallbackOutcome(99), http.StatusBadRequest,
			map[i18n.Locale]texts{
				i18n.PtBR: {"Autorização não reconhecida", "Este retorno não corresponde a nenhuma autorização em andamento, ou ela já foi usada ou expirou. Volte ao Resqui e peça o token de novo."},
			},
		},
	}
	var cases []testCase
	for _, p := range pages {
		for _, locale := range []i18n.Locale{i18n.PtBR, i18n.En, i18n.Es} {
			x, ok := p.in[locale]
			if !ok {
				continue
			}
			cases = append(cases, testCase{
				name: p.name + ", em " + string(locale), serve: (*Handler).Callback, method: http.MethodGet, target: target, locale: locale, outcome: p.outcome,
				status: p.status, wantBody: htmlPage(locale, x.title, x.text), isPage: true, wantCalls: call,
			})
		}
	}
	cases = append(cases, testCase{
		name: "concluído, sem idioma no pedido", serve: (*Handler).Callback, method: http.MethodGet, target: target, outcome: svcoauth2.OutcomeCompleted,
		status:   http.StatusOK,
		wantBody: htmlPage(i18n.PtBR, "Autorização concluída", "O token foi guardado no Resqui. Pode fechar esta aba e voltar ao aplicativo."),
		isPage:   true, wantCalls: call,
	})
	cases = append(cases,
		testCase{
			name: "sem consulta nenhuma", serve: (*Handler).Callback, method: http.MethodGet, target: "/oauth2/callback",
			status:   http.StatusBadRequest,
			wantBody: htmlPage(i18n.PtBR, "Autorização não reconhecida", "Este retorno não corresponde a nenhuma autorização em andamento, ou ela já foi usada ou expirou. Volte ao Resqui e peça o token de novo."),
			isPage:   true, wantCalls: []string{`Callback "" "/oauth2/callback"`},
		},
		testCase{
			name: "o state escapado, e repetido", serve: (*Handler).Callback, method: http.MethodGet, target: "/oauth2/callback?state=a%2Bb%20c&state=outro",
			status:   http.StatusBadRequest,
			wantBody: htmlPage(i18n.PtBR, "Autorização não reconhecida", "Este retorno não corresponde a nenhuma autorização em andamento, ou ela já foi usada ou expirou. Volte ao Resqui e peça o token de novo."),
			isPage:   true, wantCalls: []string{`Callback "a+b c" "/oauth2/callback?state=a%2Bb%20c&state=outro"`},
		},
		testCase{
			name: "com erro que ninguém classificou", serve: (*Handler).Callback, method: http.MethodGet, target: "/oauth2/callback?state=s1",
			errs:   map[string]error{"Callback": errors.New(untypedErr)},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{`Callback "s1" "/oauth2/callback?state=s1"`},
		},
		testCase{
			name: "com erro classificado", serve: (*Handler).Callback, method: http.MethodGet, target: "/oauth2/callback?state=s1", locale: i18n.En,
			errs:   map[string]error{"Callback": apperr.Fail(apperr.NotFound, i18n.New("autorização não encontrada ou expirada; peça o token de novo"))},
			status: http.StatusNotFound, wantBody: `{"error":"authorization not found or expired; request the token again"}`, wantCalls: []string{`Callback "s1" "/oauth2/callback?state=s1"`},
		},
	)
	runCases(t, cases)
}

func TestCallbackPageEscapesContent(t *testing.T) {
	rec := httptest.NewRecorder()
	writeCallbackPage(rec, i18n.Locale(`x"><script>`), http.StatusTeapot, `<b>título</b> & "aspas"`, `<img src=x onerror=alert(1)> 'texto'`)
	const want = `<!DOCTYPE html>
<html lang="x&#34;&gt;&lt;script&gt;"><head><meta charset="utf-8"><title>Resqui — &lt;b&gt;título&lt;/b&gt; &amp; &#34;aspas&#34;</title></head>
<body><h1>&lt;b&gt;título&lt;/b&gt; &amp; &#34;aspas&#34;</h1><p>&lt;img src=x onerror=alert(1)&gt; &#39;texto&#39;</p></body></html>
`
	if rec.Code != http.StatusTeapot || rec.Body.String() != want {
		t.Errorf("página = %d\n%s\nquer\n%s", rec.Code, rec.Body.String(), want)
	}
	if got := rec.Result().Header.Get("Content-Language"); got != `x"><script>` {
		t.Errorf("Content-Language = %q", got)
	}
}

func TestCallbackPageAppendsVary(t *testing.T) {
	rec := httptest.NewRecorder()
	rec.Header().Add("Vary", "Origin")
	writeCallbackPage(rec, i18n.En, http.StatusOK, "t", "x")
	if got := rec.Result().Header.Values("Vary"); len(got) != 2 || got[0] != "Origin" || got[1] != "Accept-Language" {
		t.Errorf("Vary = %q, quer Origin e Accept-Language", got)
	}
}

func TestOAuthCallbackURL(t *testing.T) {
	cases := []struct {
		name     string
		listener net.Addr
		host     string
		want     string
	}{
		{"o loopback", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 7117}, "localhost:7117", "http://127.0.0.1:7117/oauth2/callback"},
		{"o loopback como o servidor o entrega (4 bytes)", &net.TCPAddr{IP: net.IP{127, 0, 0, 1}, Port: 7117}, "localhost:7117", "http://127.0.0.1:7117/oauth2/callback"},
		{"outro endereço de loopback vira 127.0.0.1", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 53), Port: 80}, "resqui.test", "http://127.0.0.1:80/oauth2/callback"},
		{"a escuta em todas as interfaces vira 127.0.0.1", &net.TCPAddr{IP: net.IPv4zero, Port: 7117}, "resqui.test", "http://127.0.0.1:7117/oauth2/callback"},
		{"o loopback IPv4 escrito em IPv6", &net.TCPAddr{IP: net.ParseIP("::ffff:127.0.0.1"), Port: 7117}, "resqui.test", "http://127.0.0.1:7117/oauth2/callback"},
		{"o endereço da rede fica como é", &net.TCPAddr{IP: net.IPv4(192, 168, 0, 10), Port: 7117}, "resqui.test", "http://192.168.0.10:7117/oauth2/callback"},
		{"o loopback IPv6 fica como é", &net.TCPAddr{IP: net.IPv6loopback, Port: 7117}, "resqui.test", "http://[::1]:7117/oauth2/callback"},
		{"o IPv6 de todas as interfaces fica como é", &net.TCPAddr{IP: net.IPv6unspecified, Port: 7117}, "resqui.test", "http://[::]:7117/oauth2/callback"},
		{"sem a escuta no contexto, o Host", nil, "resqui.test:8080", "http://resqui.test:8080/oauth2/callback"},
		{"com uma escuta que não é TCP, o Host", &net.UnixAddr{Name: "/tmp/resqui.sock", Net: "unix"}, "resqui.test", "http://resqui.test/oauth2/callback"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/api/oauth2/token/status", nil)
			r.Host = c.host
			if c.listener != nil {
				r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, c.listener))
			}
			if got := oauthCallbackURL(r); got != c.want {
				t.Errorf("retorno = %q, quer %q", got, c.want)
			}
		})
	}
}
