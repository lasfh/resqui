// Package engine executa uma requisição completa (escopos, pré-scripts,
// heranças, autenticação, envio e scripts de teste) sem depender de HTTP nem banco.
//
// Ordem de Execute (estilo postman-runtime): validação -> escopos -> pré-scripts
// (coleção -> pastas -> requisição) -> auth/OAuth 2.0 -> envio -> testes -> mutações.
// Variáveis alteradas voltam em Result.Mutations e cookies no Jar do chamador.
package engine

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	domcol "github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	domscript "github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/variable"
)

// Sender abstrai a camada de transporte (implementada por *httpclient.Runner).
type Sender interface {
	Run(ctx context.Context, spec httpclient.Spec) *execution.Response
	Preview(ctx context.Context, spec httpclient.Spec) (execution.ExecutedRequest, error)
}

// Scripts abstrai o sandbox JS (implementado por *script.Engine).
type Scripts interface {
	RunChain(ctx context.Context, c script.Chain) *script.ChainOutput
}

// TokenSource obtém e consulta tokens OAuth 2.0 (adaptador sobre auth.TokenManager).
type TokenSource interface {
	Token(ctx context.Context, params map[string]string) (string, error)
	// CachedToken retorna apenas token já salvo e válido, sem ir à rede nem abrir login.
	CachedToken(ctx context.Context, params map[string]string) (token string, ok bool, err error)
}

// Context reúne coleção, pastas (da raiz até a requisição), ambiente e globais.
type Context struct {
	Collection  *domcol.Collection
	Folders     []*domcol.Folder
	Environment *environment.Environment
	Globals     []shared.KeyValue
}

var ErrEnvironmentFromOtherCollection = i18n.New("o ambiente informado é de outra coleção")

var ErrNoRequest = i18n.New("informe a requisição a executar")

// Check valida que a requisição existe e que o ambiente pertence à mesma coleção.
func (c Context) Check(req *domcol.Request) error {
	if req == nil {
		return ErrNoRequest
	}
	if c.Environment != nil && req.CollectionID != "" && c.Environment.CollectionID != req.CollectionID {
		return ErrEnvironmentFromOtherCollection
	}
	return nil
}

// Info identifica a execução para pm.info e para o relato.
type Info struct {
	RequestName, RequestID    string
	Iteration, IterationCount int // Iteration é 0-based; IterationCount <= 0 vale 1.
	Path                      []string
}

// Policy controla restrições opcionais da execução.
type Policy struct {
	SkipScripts bool
	// SendAfterPreRequestError reproduz o comportamento do Newman; o padrão
	// aborta o envio se o pré-script falhar.
	SendAfterPreRequestError bool
	// NoGlobals oculta variáveis globais em coleções de origem não confiável.
	NoGlobals bool
	// CancelTests propaga o cancelamento também para os testes (ex.: rodada de coleção).
	CancelTests bool
}

// Input reúne a requisição e o contexto necessário para executá-la.
type Input struct {
	Request *domcol.Request
	Context Context
	Options domcol.RunOptions
	Scopes  *Scopes
	Data    map[string]any
	Locals  map[string]string
	Jar     *httpclient.Jar
	Files   map[string]httpclient.File
	Stream  httpclient.Stream
	Info    Info
	Policy  Policy
}

// Mutation registra uma alteração em escopo persistível (globals, collection ou environment).
type Mutation struct {
	Scope, Key, Value string
	Unset             bool
}

// NextRequest representa o pedido de pm.execution.setNextRequest.
// Set=true com Target=nil encerra a iteração após esta requisição.
type NextRequest struct {
	Set    bool
	Target *string
}

// Result é o resultado de uma execução.
type Result struct {
	// Response nunca é nil (mesmo em erro de rede, pulo ou bloqueio por pré-script).
	Response  *execution.Response
	Mutations []Mutation
	Next      NextRequest
	Skipped   bool
	// RequestSent é true quando a requisição chegou ao transporte (inclui erro de rede).
	RequestSent bool
	Scopes      *Scopes
	// Sent conta envios totais, incluindo pm.sendRequest.
	Sent int
}

// Options configura um Engine. Todos os campos são opcionais.
type Options struct {
	Scripts Scripts
	Tokens  TokenSource
	Logger  *slog.Logger
	Dynamic *variable.Generator
	// PhaseTimeout limita cada cadeia inteira de scripts: zero usa defaultPhaseTimeout;
	// negativo remove o limite.
	PhaseTimeout time.Duration
}

// Prepared contém a requisição pronta para o transporte, sem envio à rede.
type Prepared struct {
	Spec    httpclient.Spec
	Options domcol.RunOptions
	Scopes  *Scopes
}

// Engine executa requisições de forma concorrente; não guarda estado entre execuções.
type Engine struct {
	sender       Sender
	scripts      Scripts
	tokens       TokenSource
	log          *slog.Logger
	dynamic      *variable.Generator
	phaseTimeout time.Duration // por fase; <= 0 significa sem limite
}

// New cria um Engine sobre sender.
func New(sender Sender, opts Options) *Engine {
	e := &Engine{sender: sender, scripts: opts.Scripts, tokens: opts.Tokens, log: opts.Logger, dynamic: opts.Dynamic, phaseTimeout: opts.PhaseTimeout}
	if e.log == nil {
		e.log = slog.New(slog.DiscardHandler)
	}
	if e.phaseTimeout == 0 {
		e.phaseTimeout = defaultPhaseTimeout
	}
	return e
}

func (e *Engine) withPhaseTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if e.phaseTimeout > 0 {
		return context.WithTimeout(ctx, e.phaseTimeout)
	}
	return context.WithCancel(ctx)
}

// defaultPhaseTimeout limita a soma dos scripts de coleção, pastas e requisição; na
// fase de teste é a trava principal quando CancelTests está desligado.
const defaultPhaseTimeout = 2 * time.Minute

// OptionsFor mescla as opções da coleção (ou padrão), do override e da requisição.
func OptionsFor(collection *domcol.Collection, override func(*domcol.RunOptions) error, req *domcol.Request) (domcol.RunOptions, error) {
	opts := domcol.DefaultRunOptions()
	if collection != nil {
		opts = collection.Options
	}
	if override != nil {
		if err := override(&opts); err != nil {
			return domcol.RunOptions{}, err
		}
	}
	if req != nil {
		opts = opts.Merge(req.Options)
	}
	return opts, nil
}

func toRunnerOptions(o domcol.RunOptions) httpclient.Options {
	return httpclient.Options{
		TimeoutSeconds:  o.TimeoutSeconds,
		FollowRedirects: o.FollowRedirects,
		SkipTLSVerify:   o.SkipTLSVerify,
		HTTPVersion:     httpclient.HTTPVersion(o.HTTPVersion),
		ProxyURL:        o.ProxyURL,
		DisableProxy:    o.DisableProxy,
	}
}

// Prepare monta a Spec sem rodar scripts nem enviar. Para OAuth 2.0, usa apenas
// token já em cache (CachedToken), sem ir à rede nem iniciar login.
func (e *Engine) Prepare(ctx context.Context, in Input) (*Prepared, error) {
	if err := in.Context.Check(in.Request); err != nil {
		return nil, err
	}
	x := e.newRunState(ctx, in)
	spec := x.spec()
	x.applyCachedToken(ctx, &spec)
	// Vars acompanha Lookup para chamadores que leem o mapa (ex.: exportação cURL).
	spec.Vars = x.scopes.Flatten()
	return &Prepared{Spec: spec, Options: in.Options, Scopes: x.scopes}, nil
}

// Preview devolve o retrato da requisição sem rodar scripts nem enviar.
func (e *Engine) Preview(ctx context.Context, in Input) (execution.ExecutedRequest, *Prepared, error) {
	prep, err := e.Prepare(ctx, in)
	if err != nil {
		return execution.ExecutedRequest{}, nil, err
	}
	sent, err := e.sender.Preview(ctx, prep.Spec)
	return sent, prep, err
}

// Execute executa a requisição completa. Só retorna error quando o pedido não
// pode iniciar; falhas de rede, script e auth voltam em Result.Response.
func (e *Engine) Execute(ctx context.Context, in Input) (*Result, error) {
	if err := in.Context.Check(in.Request); err != nil {
		return nil, err
	}
	x := e.newRunState(ctx, in)
	ctx = withRunState(ctx, x)

	if chain := x.buildChain(script.EventPrerequest); len(chain) > 0 {
		scriptReq, err := requestToScript(*x.req, x.headerLevels, x.effectiveAuth())
		if err != nil {
			// Falha interna na conversão para Postman; ainda assim aborta o envio.
			x.e.log.ErrorContext(ctx, "não foi possível montar pm.request", "error", err)
			return x.blockedResult(ctx, "", i18n.T(x.locale, "montar pm.request: %v", err)), nil
		}
		preCtx, cancel := e.withPhaseTimeout(ctx)
		out := runChain(preCtx, e.scripts, script.Chain{
			Event: script.EventPrerequest, Scripts: chain, Info: x.info(),
			Request: scriptReq, Scopes: x.scopes.toScript(),
		})
		cancel()
		x.absorb(out, domscript.PhasePreRequest)
		if out.Skip {
			return x.skipResult(ctx), nil
		}
		if out.Err() != nil && !in.Policy.SendAfterPreRequestError {
			return x.blockedResult(ctx, "", ""), nil
		}
		if out.RequestChanged && out.Request != nil {
			updated, err := requestFromScript(*out.Request, x.req)
			if err != nil {
				return x.blockedResult(ctx, "", i18n.Localize(err, x.locale)), nil
			}
			x.req, x.modified = updated, true
		}
	}

	spec := x.spec()
	if err := x.resolveOAuth2Token(ctx, &spec); err != nil {
		return x.blockedResult(ctx, i18n.Localize(err, x.locale), ""), nil
	}
	x.sentCount.Add(1)
	x.requestSent = true
	resp := e.sender.Run(ctx, spec)
	if resp == nil {
		// Garante Result.Response não nil para que os testes ainda rodem.
		resp = &execution.Response{Request: x.previewRequest(ctx), Error: i18n.T(x.locale, "o transporte não devolveu resposta")}
	}
	if resp.Error == "" && resp.Status > 0 && !resp.Stream && !resp.WebSocket && x.req.Contract != nil && !x.in.Options.SkipContractValidation {
		checks := domcol.ValidateResponseContract(
			x.req.Contract, resp.Status, resp.Headers, resp.ContentType,
			resp.Body, resp.BodyBase64, resp.BodyTruncated, x.locale,
		)
		x.tests = append(x.tests, checks...)
	}
	x.runTests(ctx, resp)
	return x.finish(resp), nil
}

// runState viaja no contexto dos scripts para que ScriptHost alcance opções,
// jar e contador desta execução no sandbox compartilhado pelo processo.
type runState struct {
	e      *Engine
	in     Input
	scopes *Scopes
	start  time.Time
	locale i18n.Locale
	// req é clonada para que mutações do script não alterem o original.
	req           *domcol.Request
	headerLevels  [][]shared.KeyValue
	inheritedAuth domcol.Auth
	// modified indica que req veio do script (heranças já aplicadas).
	modified bool

	ran         bool
	report      domscript.ScriptReport
	tests       []domscript.TestResult
	console     []domscript.ConsoleEntry
	mutations   []Mutation
	changes     []domscript.VariableRef
	warnings    []string
	next        NextRequest
	sentCount   atomic.Int64
	requestSent bool
	preErrorAt  *domscript.ScriptErrorAt
	testErrorAt *domscript.ScriptErrorAt
}

func (e *Engine) newRunState(ctx context.Context, in Input) *runState {
	x := &runState{e: e, in: in, start: time.Now(), req: cloneRequest(in.Request), locale: i18n.FromContext(ctx)}
	x.scopes = in.Scopes
	if x.scopes == nil {
		x.scopes = NewScopes(in.Context, in.Data, in.Locals)
	} else {
		if in.Data != nil {
			x.scopes.SetData(in.Data)
		}
		x.scopes.SetLocals(in.Locals)
	}
	if in.Policy.NoGlobals {
		x.scopes.hideGlobals()
	}
	if c := in.Context.Collection; c != nil {
		x.headerLevels = append(x.headerLevels, c.Headers)
		for _, f := range in.Context.Folders {
			x.headerLevels = append(x.headerLevels, f.Headers)
		}
	}
	x.inheritedAuth = inheritedAuth(in.Context)
	return x
}

func cloneRequest(req *domcol.Request) *domcol.Request {
	out := *req
	out.Headers = slices.Clone(req.Headers)
	out.Query = slices.Clone(req.Query)
	out.Cookies = slices.Clone(req.Cookies)
	out.PathVariables = slices.Clone(req.PathVariables)
	out.Body.Fields = slices.Clone(req.Body.Fields)
	if req.Body.GraphQL != nil {
		g := *req.Body.GraphQL
		out.Body.GraphQL = &g
	}
	return &out
}

// Tipo vazio é tratado como herdar por compatibilidade com requisições antigas.
func inheritsAuth(a domcol.Auth) bool { return a.Type == domcol.AuthInherit || a.Type == "" }

// inheritedAuth sobe das pastas à coleção; AuthNone em uma pasta interrompe a herança.
func inheritedAuth(c Context) domcol.Auth {
	for _, f := range slices.Backward(c.Folders) {
		if !inheritsAuth(f.Auth) {
			return f.Auth
		}
	}
	if c.Collection != nil && !inheritsAuth(c.Collection.Auth) {
		return c.Collection.Auth
	}
	return domcol.Auth{Type: domcol.AuthNone}
}

func (x *runState) effectiveAuth() domcol.Auth {
	if inheritsAuth(x.req.Auth) {
		return x.inheritedAuth
	}
	return x.req.Auth
}

// spec usa uma única expansão via Lookup para manter variáveis dinâmicas consistentes.
func (x *runState) spec() httpclient.Spec {
	r := x.req
	spec := httpclient.Spec{
		Method: r.Method, URL: r.URL, Headers: r.Headers, Query: r.Query,
		PathVariables: r.PathVariables, Cookies: r.Cookies, Body: r.Body, Auth: r.Auth,
		Options: toRunnerOptions(x.in.Options), Jar: x.in.Jar, Files: x.in.Files, Stream: x.in.Stream,
		Lookup: x.scopes.Lookup(), Dynamic: x.e.dynamic,
	}
	if x.modified {
		// Evita reaplicar heranças já mescladas em pm.request ou ressuscitar auth removida.
		if inheritsAuth(spec.Auth) {
			spec.Auth = domcol.Auth{Type: domcol.AuthNone}
		}
		return spec
	}
	spec.InheritedHeaderLevels = x.headerLevels
	spec.CollectionAuth = x.inheritedAuth
	return spec
}

func (x *runState) resolveOAuth2Token(ctx context.Context, spec *httpclient.Spec) error {
	target, params := x.missingOAuth2Token(spec)
	if target == nil {
		return nil
	}
	token, err := x.e.tokens.Token(ctx, params)
	if err != nil {
		// %v em vez de %w para não passar a expor o erro do TokenSource via errors.Is.
		return i18n.Errorf("obter o token OAuth 2.0: %v", err)
	}
	attachToken(target, token)
	return nil
}

func (x *runState) applyCachedToken(ctx context.Context, spec *httpclient.Spec) {
	target, params := x.missingOAuth2Token(spec)
	if target == nil {
		return
	}
	token, ok, err := x.e.tokens.CachedToken(ctx, params)
	if err != nil {
		x.e.log.WarnContext(ctx, "não foi possível ler o token OAuth 2.0 guardado", "error", err)
		return
	}
	if ok {
		attachToken(target, token)
	}
}

func (x *runState) missingOAuth2Token(spec *httpclient.Spec) (*domcol.Auth, map[string]string) {
	target := &spec.Auth
	if inheritsAuth(*target) {
		target = &spec.CollectionAuth
	}
	if target.Type != domcol.AuthOAuth2 || x.e.tokens == nil {
		return nil, nil
	}
	lookup := variable.WithDynamic(x.scopes.Lookup(), x.e.dynamic)
	if strings.TrimSpace(variable.Expand(target.Param("accessToken"), lookup)) != "" {
		return nil, nil
	}
	params := map[string]string{}
	for _, k := range target.ParamKeys() {
		params[k] = variable.Expand(target.Param(k), lookup)
	}
	return target, params
}

func attachToken(target *domcol.Auth, token string) {
	a := *target
	a.SetParam("accessToken", token)
	*target = a
}

// runChain protege contra implementações de Scripts que retornem nil.
func runChain(ctx context.Context, s Scripts, c script.Chain) *script.ChainOutput {
	if out := s.RunChain(ctx, c); out != nil {
		return out
	}
	return &script.ChainOutput{Scopes: c.Scopes}
}

func (x *runState) buildChain(event string) []script.Script {
	if x.e.scripts == nil || x.in.Policy.SkipScripts {
		return nil
	}
	codeOf := func(s domscript.Scripts) string {
		if event == script.EventPrerequest {
			return s.PreRequest
		}
		return s.Test
	}
	var out []script.Script
	add := func(owner, scriptName, ownerName string, s domscript.Scripts) {
		if strings.TrimSpace(codeOf(s)) == "" {
			return
		}
		out = append(out, script.Script{
			Name: strings.TrimSpace(scriptName), Owner: owner, OwnerName: ownerName, Code: codeOf(s),
		})
	}
	c := x.in.Context
	if c.Collection != nil {
		add(script.OwnerCollection, i18n.T(x.locale, "%s · coleção %s", event, c.Collection.Name), c.Collection.Name, c.Collection.Scripts)
	}
	for _, f := range c.Folders {
		add(script.OwnerFolder, i18n.T(x.locale, "%s · pasta %s", event, f.Name), f.Name, f.Scripts)
	}
	add(script.OwnerRequest, i18n.T(x.locale, "%s · requisição %s", event, x.in.Request.Name), x.in.Request.Name, x.in.Request.Scripts)
	return out
}

func (x *runState) info() script.Info {
	i := x.in.Info
	if i.RequestName == "" {
		i.RequestName = x.in.Request.Name
	}
	if i.RequestID == "" {
		i.RequestID = x.in.Request.ID
	}
	if i.IterationCount < 1 {
		i.IterationCount = 1
	}
	path := i.Path
	if len(path) == 0 {
		if c := x.in.Context.Collection; c != nil {
			path = append(path, c.Name)
		}
		for _, f := range x.in.Context.Folders {
			path = append(path, f.Name)
		}
		path = append(path, i.RequestName)
	}
	return script.Info{
		RequestName: i.RequestName, RequestID: i.RequestID,
		Iteration: i.Iteration, IterationCount: i.IterationCount, Path: path,
	}
}

// runTests roda scripts de teste mesmo após erro de rede (sem pm.response) e,
// sem CancelTests, também após cancelamento do contexto de quem chamou.
func (x *runState) runTests(ctx context.Context, resp *execution.Response) {
	chain := x.buildChain(script.EventTest)
	if len(chain) == 0 {
		return
	}
	if !x.in.Policy.CancelTests {
		ctx = context.WithoutCancel(ctx)
	}
	ctx, cancel := x.e.withPhaseTimeout(ctx)
	defer cancel()
	scriptResp := responseToScript(resp)
	if scriptResp != nil && resp.BodyTruncated {
		x.warn(i18n.T(x.locale,
			"O corpo da resposta passou do limite e chegou cortado aos scripts de teste: pm.response.json() pode falhar por isso."))
	}
	out := runChain(ctx, x.e.scripts, script.Chain{
		Event: script.EventTest, Scripts: chain, Info: x.info(),
		Request: executedToScript(resp.Request), Response: scriptResp,
		Cookies: x.responseCookies(resp), Scopes: x.scopes.toScript(),
	})
	x.absorb(out, domscript.PhaseTest)
}

func (x *runState) responseCookies(resp *execution.Response) []script.Cookie {
	if x.in.Jar != nil && resp.Request.URL != "" {
		if stored, err := x.in.Jar.CookiesFor(resp.Request.URL); err == nil {
			return cookiesToScript(stored)
		}
	}
	out := make([]script.Cookie, 0, len(resp.Cookies))
	for _, c := range resp.Cookies {
		out = append(out, script.Cookie{
			Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path,
			Secure: c.Secure, HTTPOnly: c.HTTPOnly, Expires: c.Expires.Time,
		})
	}
	return out
}

func (x *runState) absorb(out *script.ChainOutput, phase string) {
	x.ran = true
	for _, r := range out.Results {
		x.tests = append(x.tests, testsFromScript(r.Tests, phase)...)
		x.console = append(x.console, consoleFromScript(r.Console, phase, x.start)...)
		x.report.DurationMS += float64(r.Duration.Microseconds()) / 1000
		if r.Err == nil {
			continue
		}
		msg := r.Script.Name + ": " + scriptErrorText(r.Err, x.locale)
		at := &domscript.ScriptErrorAt{Level: r.Script.Owner, Name: r.Script.OwnerName, Line: r.Err.Line, Column: r.Err.Column}
		switch phase {
		case domscript.PhasePreRequest:
			if x.report.PreRequestError == "" {
				x.report.PreRequestError, x.preErrorAt = msg, at
			}
		default:
			if x.report.TestError == "" {
				x.report.TestError, x.testErrorAt = msg, at
			}
		}
	}
	x.scopes.Apply(out.Mutations)
	x.recordMutations(out.Mutations)
	if out.Next.Defined {
		x.next = NextRequest{Set: true, Target: out.Next.Value}
	}
}

func scriptErrorText(err error, l i18n.Locale) string {
	if e, ok := err.(interface{ Localize(i18n.Locale) string }); ok {
		return e.Localize(l)
	}
	return i18n.Localize(err, l)
}

// recordMutations separa o que deve ser persistido e relata apenas escopo e chave
// em Script.Changes (sem valores, para não vazar segredos no histórico).
func (x *runState) recordMutations(m script.Mutations) {
	var noEnv, noCol, noGlobals []string
	collect := func(scopeName string, list []script.Mutation, persist bool, lost *[]string) {
		for _, mu := range list {
			if mu.Key == "" {
				continue
			}
			unset := mu.Op == script.MutationUnset
			x.recordChange(domscript.VariableRef{Scope: scopeName, Key: mu.Key, Unset: unset})
			if scopeName == ScopeLocal {
				continue
			}
			if !persist {
				if !slices.Contains(*lost, mu.Key) {
					*lost = append(*lost, mu.Key)
				}
				continue
			}
			x.mutations = append(x.mutations, Mutation{Scope: scopeName, Key: mu.Key, Value: mu.Text, Unset: unset})
		}
	}
	collect(ScopeGlobals, m.Globals, !x.scopes.globalsHidden, &noGlobals)
	collect(ScopeCollection, m.Collection, x.scopes.hasCollection, &noCol)
	collect(ScopeEnvironment, m.Environment, x.scopes.hasEnvironment, &noEnv)
	collect(ScopeLocal, m.Local, false, nil)

	if len(noEnv) > 0 {
		x.warn(i18n.T(x.locale, "Nenhum ambiente selecionado: %s valeu só nesta execução e não foi gravada"+
			" (pm.environment precisa de um ambiente selecionado).", quoteKeys(noEnv)))
	}
	if len(noCol) > 0 {
		x.warn(i18n.T(x.locale, "A requisição não está numa coleção: %s valeu só nesta execução e não foi gravada"+
			" (pm.collectionVariables).", quoteKeys(noCol)))
	}
	if len(noGlobals) > 0 {
		x.warn(i18n.T(x.locale, "Esta coleção não pode alterar as variáveis globais: %s não foi gravada.", quoteKeys(noGlobals)))
	}
}

func (x *runState) warn(msg string) {
	if !slices.Contains(x.warnings, msg) {
		x.warnings = append(x.warnings, msg)
	}
}

func (x *runState) recordChange(ref domscript.VariableRef) {
	for i, r := range x.changes {
		if r.Scope == ref.Scope && r.Key == ref.Key {
			x.changes[i].Unset = ref.Unset
			return
		}
	}
	x.changes = append(x.changes, ref)
}

func quoteKeys(keys []string) string {
	quoted := make([]string, len(keys))
	for i, k := range keys {
		quoted[i] = `"` + k + `"`
	}
	return strings.Join(quoted, ", ")
}

func (x *runState) previewRequest(ctx context.Context) execution.ExecutedRequest {
	sent, err := x.e.sender.Preview(ctx, x.spec())
	if err != nil || sent.Method == "" {
		method := strings.ToUpper(strings.TrimSpace(x.req.Method))
		if method == "" {
			method = "GET"
		}
		return execution.ExecutedRequest{Method: method, URL: x.req.URL}
	}
	return sent
}

func (x *runState) skipResult(ctx context.Context) *Result {
	resp := &execution.Response{Request: x.previewRequest(ctx)}
	x.report.Skipped = true
	res := x.finish(resp)
	res.Skipped = true
	return res
}

func (x *runState) blockedResult(ctx context.Context, sendErr, scriptErr string) *Result {
	resp := &execution.Response{Request: x.previewRequest(ctx), Error: sendErr}
	if scriptErr != "" && x.report.PreRequestError == "" {
		x.report.PreRequestError = scriptErr
		x.ran = true
	}
	return x.finish(resp)
}

func (x *runState) finish(resp *execution.Response) *Result {
	resp.Tests = append(resp.Tests, x.tests...)
	resp.Console = append(resp.Console, x.console...)
	if x.ran || len(x.warnings) > 0 || x.report.Skipped {
		// Completa um relato já existente sem tocar em Response.Warnings.
		if resp.Script == nil {
			resp.Script = &domscript.ScriptReport{}
		}
		r := resp.Script
		r.PreRequestError, r.TestError = x.report.PreRequestError, x.report.TestError
		r.PreRequestErrorAt, r.TestErrorAt = x.preErrorAt, x.testErrorAt
		r.Skipped = x.report.Skipped
		r.DurationMS = x.report.DurationMS
		r.Changes = append(r.Changes, x.changes...)
		r.Warnings = append(r.Warnings, x.warnings...)
	}
	return &Result{
		Response: resp, Mutations: x.mutations, Next: x.next,
		Scopes: x.scopes, Sent: int(x.sentCount.Load()), RequestSent: x.requestSent,
	}
}
