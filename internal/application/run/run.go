// Package run orquestra a execução de requisições HTTP pela API: lê o contexto
// no banco, delega ao engine (internal/application/engine) e persiste cookies,
// variáveis e histórico.
package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/application/oauth2"
	domcol "github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	domgrpc "github.com/lasfh/resqui/internal/domain/grpc"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type runRepo interface {
	GetRequest(ctx context.Context, id string) (*domcol.Request, error)
	GetCollection(ctx context.Context, id string) (*domcol.Collection, error)
	ListJarCookies(ctx context.Context, collectionID string) ([]execution.JarCookie, error)
	FolderChain(ctx context.Context, folderID *string) ([]*domcol.Folder, error)
	GetEnvironment(ctx context.Context, id string) (*environment.Environment, error)
	GetGlobals(ctx context.Context) (environment.Globals, error)
	SaveJarCookies(ctx context.Context, collectionID string, upsert, remove []execution.JarCookie) error
	MergeCollectionVariables(ctx context.Context, id string, patches []shared.VariablePatch) (*shared.MergeResult, error)
	MergeEnvironmentVariables(ctx context.Context, id string, patches []shared.VariablePatch) (*shared.MergeResult, error)
	MergeGlobalVariables(ctx context.Context, patches []shared.VariablePatch) (*shared.MergeResult, error)
	AddHistory(ctx context.Context, h *execution.HistoryEntry) error
}

type requestEngine interface {
	Execute(ctx context.Context, in engine.Input) (*engine.Result, error)
	Prepare(ctx context.Context, in engine.Input) (*engine.Prepared, error)
}

type fileResolver interface {
	Resolve(ctx context.Context, body domcol.Body) (map[string]httpclient.File, error)
}

// runCounter soma as requisições disparadas na sessão (exibido na bandeja).
type runCounter interface {
	Add(delta int64) int64
}

// Service orquestra a execução de requisições; seguro para uso concorrente.
type Service struct {
	repo   runRepo
	runner requestEngine
	files  fileResolver
	runs   runCounter
	log    *slog.Logger
}

// NewService devolve o serviço sobre repositório, engine, arquivos, contador e logger.
func NewService(repo runRepo, runner requestEngine, files fileResolver, runs runCounter, log *slog.Logger) *Service {
	return &Service{repo: repo, runner: runner, files: files, runs: runs, log: log}
}

// overrideOptions decodifica opções do corpo recusando campos desconhecidos.
func overrideOptions(raw json.RawMessage) func(*domcol.RunOptions) error {
	if len(raw) == 0 {
		return nil
	}
	return func(o *domcol.RunOptions) error {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(o); err != nil {
			return i18n.Errorf("opções inválidas: %w", err)
		}
		return nil
	}
}

// GetRequest busca a requisição salva antes de ler o corpo da execução.
func (s *Service) GetRequest(ctx context.Context, id string) (*domcol.Request, error) {
	saved, err := s.repo.GetRequest(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar requisição"))
	}
	return saved, nil
}

// Saved executa a requisição salva (ou o rascunho de payload.Request preservando
// identidade e contrato). Não relê saved. stream recebe SSE ao vivo quando não nil.
func (s *Service) Saved(ctx context.Context, saved *domcol.Request, payload dto.RunPayload, stream httpclient.Stream) (*execution.Response, error) {
	target := saved
	if payload.Request != nil {
		draft := *payload.Request
		// A identidade, o lugar na árvore e o contrato OpenAPI vêm sempre do
		// registro salvo: a interface não reenvia contract no payload de envio.
		draft.ID, draft.CollectionID, draft.FolderID = saved.ID, saved.CollectionID, saved.FolderID
		draft.Contract = saved.Contract
		if draft.SourceKey == "" {
			draft.SourceKey = saved.SourceKey
		}
		target = &draft
	}
	return s.execute(ctx, target, payload, stream)
}

// AdHoc executa a requisição enviada no corpo sem registro salvo.
func (s *Service) AdHoc(ctx context.Context, payload dto.RunPayload, stream httpclient.Stream) (*execution.Response, error) {
	if payload.Request == nil {
		return nil, apperr.Fail(apperr.InvalidInput, i18n.New("informe a requisição a executar"))
	}
	req := payload.Request
	if req.CollectionID == "" {
		req.CollectionID = payload.CollectionID
	}
	return s.execute(ctx, req, payload, stream)
}

// PreparedRun reúne o pedido ao engine e o contexto necessário para persistir
// cookies e variáveis após a execução.
type PreparedRun struct {
	In          engine.Input
	Collection  *domcol.Collection
	Environment *environment.Environment
	Options     domcol.RunOptions
	Jar         *httpclient.Jar
	// Spec só é preenchido por Prepare (WebSocket, exportação cURL).
	Spec httpclient.Spec
}

// MapEngineError converte recusas conhecidas do engine em apperr.InvalidInput.
func MapEngineError(err error) error {
	if errors.Is(err, engine.ErrEnvironmentFromOtherCollection) || errors.Is(err, engine.ErrNoRequest) {
		return apperr.Fail(apperr.InvalidInput, err)
	}
	return err
}

// WithTimeout garante um timeout positivo (zero no transporte significa sem limite).
func WithTimeout(opts domcol.RunOptions) domcol.RunOptions {
	if opts.TimeoutSeconds <= 0 {
		opts.TimeoutSeconds = domcol.DefaultRunOptions().TimeoutSeconds
	}
	return opts
}

// ParseInput carrega coleção, opções, cookies, pastas, ambiente e globais na ordem
// esperada de validação: coleção (404) → opções (400) → pastas (404) → ambiente.
func (s *Service) ParseInput(ctx context.Context, req *domcol.Request, payload dto.RunPayload) (*PreparedRun, error) {
	// A coleção vem primeiro: dela saem variáveis, auth e headers herdados, e
	// também as opções de execução sobre as quais o resto se sobrepõe.
	var collection *domcol.Collection
	if req.CollectionID != "" {
		c, err := s.repo.GetCollection(ctx, req.CollectionID)
		if err != nil {
			return nil, apperr.FromRepository(err, i18n.New("buscar coleção"))
		}
		collection = c
	}

	opts, err := engine.OptionsFor(collection, overrideOptions(payload.Options), req)
	if err != nil {
		return nil, apperr.Fail(apperr.InvalidInput, err)
	}
	opts = WithTimeout(opts)

	// O jar é da coleção: sem uma — execução avulsa —, ele vale só enquanto esta
	// execução dura, o que ainda basta para uma cadeia de redirecionamentos.
	var jar *httpclient.Jar
	if opts.CookieJar {
		var stored []execution.JarCookie
		if collection != nil {
			if stored, err = s.repo.ListJarCookies(ctx, collection.ID); err != nil {
				return nil, apperr.FromRepository(err, i18n.New("carregar os cookies guardados"))
			}
		}
		jar = httpclient.NewJar(stored)
	}

	c := engine.Context{Collection: collection}
	if collection != nil {
		chain, err := s.repo.FolderChain(ctx, req.FolderID)
		if err != nil {
			return nil, apperr.FromRepository(err, i18n.New("buscar pastas"))
		}
		c.Folders = chain
	}

	if payload.EnvironmentID != "" {
		env, err := s.repo.GetEnvironment(ctx, payload.EnvironmentID)
		if err != nil {
			return nil, apperr.FromRepository(err, i18n.New("buscar ambiente"))
		}
		c.Environment = env
	}
	// Um ambiente é de uma coleção: usá-lo em outra sobreporia variáveis de
	// uma API sobre as de outra. Conferido aqui, e não só no engine, para a
	// recusa vir antes da leitura dos arquivos, como sempre veio.
	if err := c.Check(req); err != nil {
		return nil, MapEngineError(err)
	}

	// Coleção escrita por outro (um agente, pelo MCP) não roda scripts nem
	// enxerga as globais até a pessoa confiar nela: um script que copiasse as
	// globais para a resposta as entregaria a quem escreveu a coleção.
	trusted := collection == nil || collection.Trusted()
	if trusted {
		globals, err := s.repo.GetGlobals(ctx)
		if err != nil {
			return nil, apperr.FromRepository(err, i18n.New("buscar variáveis globais"))
		}
		c.Globals = globals.Variables
	}

	return &PreparedRun{
		In: engine.Input{
			Request: req, Context: c, Options: opts, Jar: jar,
			Info:   engine.Info{RequestName: req.Name, RequestID: req.ID},
			Policy: engine.Policy{SkipScripts: payload.SkipScripts || !trusted, NoGlobals: !trusted},
		},
		Collection: collection, Environment: c.Environment, Options: opts, Jar: jar,
	}, nil
}

// Prepare executa ParseInput e monta a Spec sem scripts nem envio (WebSocket e cURL).
func (s *Service) Prepare(ctx context.Context, req *domcol.Request, payload dto.RunPayload) (*PreparedRun, error) {
	p, err := s.ParseInput(ctx, req, payload)
	if err != nil {
		return nil, err
	}
	// A coleção vai no contexto para o token OAuth 2.0 guardado ser achado na
	// chave certa, como em Execute.
	id := ""
	if p.Collection != nil {
		id = p.Collection.ID
	}
	prep, err := s.runner.Prepare(oauth2.WithTokenCollection(ctx, id), p.In)
	if err != nil {
		return nil, MapEngineError(err)
	}
	p.Spec = prep.Spec
	return p, nil
}

// Execute dispara o engine com o ID da coleção no contexto para tokens OAuth 2.0.
func (s *Service) Execute(ctx context.Context, in engine.Input) (*engine.Result, error) {
	id := ""
	if in.Context.Collection != nil {
		id = in.Context.Collection.ID
	}
	return s.runner.Execute(oauth2.WithTokenCollection(ctx, id), in)
}

// SaveCookies devolve ao banco o que a execução mudou no jar.
func (s *Service) SaveCookies(ctx context.Context, p *PreparedRun) {
	if p.Jar == nil || p.Collection == nil {
		return
	}
	upsert, remove := p.Jar.Changes()
	// Secundário: não invalida a resposta nem é cancelado se o cliente desconectar.
	ctx = context.WithoutCancel(ctx)
	if err := s.repo.SaveJarCookies(ctx, p.Collection.ID, upsert, remove); err != nil {
		s.log.WarnContext(ctx, "não foi possível guardar os cookies", "error", err)
	}
}

// SaveVariables mescla por escopo apenas as chaves alteradas pelos scripts.
// Um set força Enabled=true para que variáveis desligadas passem a valer.
func (s *Service) SaveVariables(ctx context.Context, p *PreparedRun, mutations []engine.Mutation) {
	if len(mutations) == 0 {
		return
	}
	enabled := true
	byScope := map[string][]shared.VariablePatch{}
	for _, m := range mutations {
		patch := shared.VariablePatch{Key: m.Key, Remove: m.Unset}
		if !m.Unset {
			patch.Value, patch.Enabled = m.Value, &enabled
		}
		byScope[m.Scope] = append(byScope[m.Scope], patch)
	}
	// Secundário: não morre se quem pediu fechar a conexão.
	ctx = context.WithoutCancel(ctx)
	logErr := func(scope string, err error) {
		if err != nil {
			s.log.WarnContext(ctx, "não foi possível gravar as variáveis alteradas pelos scripts", "scope", scope, "error", err)
		}
	}
	if patches := byScope[engine.ScopeCollection]; len(patches) > 0 && p.Collection != nil {
		_, err := s.repo.MergeCollectionVariables(ctx, p.Collection.ID, patches)
		logErr(engine.ScopeCollection, err)
	}
	if patches := byScope[engine.ScopeEnvironment]; len(patches) > 0 && p.Environment != nil {
		_, err := s.repo.MergeEnvironmentVariables(ctx, p.Environment.ID, patches)
		logErr(engine.ScopeEnvironment, err)
	}
	if patches := byScope[engine.ScopeGlobals]; len(patches) > 0 {
		_, err := s.repo.MergeGlobalVariables(ctx, patches)
		logErr(engine.ScopeGlobals, err)
	}
}

// RecordHistory guarda a execução, se ela deve ser guardada.
func (s *Service) RecordHistory(ctx context.Context, req *domcol.Request, resp *execution.Response, method string) {
	entry := &execution.HistoryEntry{
		Name: req.Name, Method: method, URL: resp.Request.URL,
		Status: resp.Status, DurationMS: resp.DurationMS, Size: resp.Size, Response: resp,
	}
	if req.ID != "" {
		id := req.ID
		entry.RequestID = &id
	}
	// Secundário: não invalida a execução nem morre com o cancelamento do pedido.
	ctx = context.WithoutCancel(ctx)
	if err := s.repo.AddHistory(ctx, entry); err != nil {
		s.log.WarnContext(ctx, "não foi possível gravar o histórico", "error", err)
	}
}

// execute dispara a requisição pelo engine e grava o que ela mudou.
func (s *Service) execute(ctx context.Context, req *domcol.Request, payload dto.RunPayload, stream httpclient.Stream) (*execution.Response, error) {
	p, err := s.ParseInput(ctx, req, payload)
	if err != nil {
		return nil, err
	}

	files, err := s.files.Resolve(ctx, req.Body)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("carregar os arquivos do corpo"))
	}
	p.In.Files = files

	// Nil sem tipo: um ponteiro tipado nil faria o transporte achar que há stream.
	p.In.Stream = stream

	res, err := s.Execute(ctx, p.In)
	if err != nil {
		return nil, MapEngineError(err)
	}
	resp := res.Response
	s.runs.Add(int64(res.Sent))

	s.SaveCookies(ctx, p)
	s.SaveVariables(ctx, p, res.Mutations)
	if payload.SaveHistory == nil || *payload.SaveHistory {
		method := resp.Request.Method
		if req.Body.Mode == domcol.BodyGRPC || domgrpc.IsGRPCURL(req.URL) {
			method = "gRPC"
		}
		s.RecordHistory(ctx, req, resp, method)
	}
	return resp, nil
}
