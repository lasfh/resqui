// Package suite orquestra rodadas de coleção sobre internal/application/suiteengine:
// carrega árvore, ambiente, globais e arquivos do banco, encaminha eventos ao
// Observer e persiste histórico, cookies e variáveis ao final.
//
// Erros anteriores ao primeiro evento retornam de Run; depois disso, o desfecho
// vai no evento done. Cancelar ctx interrompe a rodada.
package suite

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/application/run"
	"github.com/lasfh/resqui/internal/application/suiteengine"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

const (
	// MaxConcurrentRuns limita rodadas concorrentes (arquivos ficam em memória).
	MaxConcurrentRuns = 4
	maxIterations     = suiteengine.MaxDataRows
	maxDelayMS        = 10 * 60 * 1000
)

type suiteRepo interface {
	GetCollection(ctx context.Context, id string) (*collection.Collection, error)
	GetEnvironment(ctx context.Context, id string) (*environment.Environment, error)
	GetFolder(ctx context.Context, id string) (*collection.Folder, error)
	GetGlobals(ctx context.Context) (environment.Globals, error)
	ListFolders(ctx context.Context, collectionID string) ([]*collection.Folder, error)
	ListRequests(ctx context.Context, collectionID string) ([]*collection.Request, error)
	ListJarCookies(ctx context.Context, collectionID string) ([]execution.JarCookie, error)
}

type runExecutor interface {
	Execute(ctx context.Context, in engine.Input) (*engine.Result, error)
	SaveCookies(ctx context.Context, p *run.PreparedRun)
	SaveVariables(ctx context.Context, p *run.PreparedRun, mutations []engine.Mutation)
	RecordHistory(ctx context.Context, req *collection.Request, resp *execution.Response, method string)
}

type fileResolver interface {
	Resolve(ctx context.Context, body collection.Body) (map[string]httpclient.File, error)
}

type counter interface {
	Add(delta int64) int64
}

// Service orquestra rodadas de coleção; seguro para uso concorrente via semáforo.
type Service struct {
	repo  suiteRepo
	exec  runExecutor
	files fileResolver
	runs  counter
	slots chan struct{}
}

// NewService devolve o serviço sobre o repositório, exec, files, runs e o
// semáforo compartilhado de rodadas simultâneas.
func NewService(repo suiteRepo, exec runExecutor, files fileResolver, runs counter, slots chan struct{}) *Service {
	return &Service{repo: repo, exec: exec, files: files, runs: runs, slots: slots}
}

// Run executa a coleção enviando eventos a obs. Erros retornados ocorrem apenas
// antes do primeiro evento; após iniciar, falhas seguem no evento done.
func (s *Service) Run(ctx context.Context, collectionID string, payload dto.SuiteRunPayload, obs suiteengine.Observer) error {
	if err := validatePayload(payload); err != nil {
		return apperr.Fail(apperr.InvalidInput, err)
	}

	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return apperr.Fail(apperr.TooManyRequests,
			i18n.Errorf("já há %d rodadas em andamento; espere uma terminar", MaxConcurrentRuns))
	}

	cfg, state, err := s.buildRunConfig(ctx, collectionID, payload)
	if err != nil {
		return err
	}

	out, err := suiteengine.Run(ctx, suiteExecutor{s: s}, cfg, obs)
	if err != nil {
		// A suite só devolve erro antes do primeiro evento: a rodada não
		// começou, e a recusa ainda cabe numa resposta comum.
		return classifySelectionError(err)
	}

	// O que se grava no fim não depende de quem pediu continuar conectado: a
	// rodada aconteceu, e as requisições já saíram.
	s.exec.SaveCookies(ctx, &run.PreparedRun{Jar: state.jar, Collection: cfg.Collection})
	if payload.PersistVariables {
		s.exec.SaveVariables(ctx, &run.PreparedRun{Collection: cfg.Collection, Environment: cfg.Environment}, out.Mutations)
	}
	return nil
}

func validatePayload(c dto.SuiteRunPayload) error {
	switch {
	case c.Iterations != nil && (*c.Iterations < 1 || *c.Iterations > maxIterations):
		return i18n.Errorf("iterations vai de 1 a %d", maxIterations)
	case c.DelayMS < 0 || c.DelayMS > maxDelayMS:
		return i18n.Errorf("delayMs vai de 0 a %d", maxDelayMS)
	case c.Data != nil && c.Data.Format != "" && c.Data.Format != suiteengine.DataCSV && c.Data.Format != suiteengine.DataJSON:
		return i18n.New(`o formato do arquivo de dados é "csv" ou "json"`)
	}
	return nil
}

type runState struct {
	jar *httpclient.Jar
}

// buildRunConfig carrega os dados da rodada na ordem de validação: coleção,
// ambiente, pasta, dados, seleção e arquivos.
func (s *Service) buildRunConfig(ctx context.Context, id string, payload dto.SuiteRunPayload) (suiteengine.Config, runState, error) {
	var state runState
	col, err := s.repo.GetCollection(ctx, id)
	if err != nil {
		return suiteengine.Config{}, state, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	cfg := suiteengine.Config{
		Collection:    col,
		RequestIDs:    payload.RequestIDs,
		Delay:         time.Duration(payload.DelayMS) * time.Millisecond,
		StopOnError:   payload.StopOnError,
		StopOnFailure: payload.StopOnFailure,
		FullResponses: payload.SaveResponses,
		KeepVariables: payload.PersistVariables,
		Policy:        engine.Policy{SkipScripts: payload.SkipScripts},
	}
	if payload.Iterations != nil {
		cfg.Iterations = *payload.Iterations
	}

	if payload.EnvironmentID != "" {
		env, err := s.repo.GetEnvironment(ctx, payload.EnvironmentID)
		if err != nil {
			return cfg, state, apperr.FromRepository(err, i18n.New("buscar ambiente"))
		}
		if env.CollectionID != col.ID {
			return cfg, state, apperr.Fail(apperr.InvalidInput, engine.ErrEnvironmentFromOtherCollection)
		}
		cfg.Environment = env
	}

	if payload.FolderID != "" {
		folder, err := s.repo.GetFolder(ctx, payload.FolderID)
		if err != nil {
			return cfg, state, apperr.FromRepository(err, i18n.New("buscar pasta"))
		}
		if folder.CollectionID != col.ID {
			return cfg, state, apperr.Fail(apperr.InvalidInput, i18n.New("a pasta informada é de outra coleção"))
		}
		cfg.Folders = []string{folder.ID}
	}

	if payload.Data != nil && payload.Data.Content != "" {
		rows, err := suiteengine.ParseData([]byte(payload.Data.Content), payload.Data.Format)
		if errors.Is(err, suiteengine.ErrDataTooLarge) {
			return cfg, state, apperr.Fail(apperr.InvalidInput, err)
		}
		if err != nil {
			return cfg, state, apperr.Fail(apperr.InvalidInput, i18n.Errorf("arquivo de dados: %v", err))
		}
		cfg.Data = rows
	}

	// Coleção de agente não roda scripts nem lê globais (mesma política de run.Service.ParseInput).
	if col.Trusted() {
		globals, err := s.repo.GetGlobals(ctx)
		if err != nil {
			return cfg, state, apperr.FromRepository(err, i18n.New("buscar variáveis globais"))
		}
		cfg.Globals = globals.Variables
	} else {
		cfg.Policy = engine.Policy{SkipScripts: true, NoGlobals: true}
	}

	folders, err := s.repo.ListFolders(ctx, col.ID)
	if err != nil {
		return cfg, state, apperr.FromRepository(err, i18n.New("listar pastas"))
	}
	requests, err := s.repo.ListRequests(ctx, col.ID)
	if err != nil {
		return cfg, state, apperr.FromRepository(err, i18n.New("listar requisições"))
	}
	// A ordem é a da tela: a mesma árvore que /tree devolve.
	cfg.Tree = suiteengine.TreeFrom(collection.BuildTree(folders, requests), folders, requests)

	plan, err := suiteengine.BuildPlan(cfg.Tree, cfg.Folders, cfg.RequestIDs)
	if err != nil {
		return cfg, state, classifySelectionError(err)
	}
	if len(plan) == 0 {
		return cfg, state, apperr.Fail(apperr.InvalidInput, i18n.New("não há requisições para rodar nesta seleção"))
	}

	// Pré-carrega os arquivos uma vez para evitar leituras repetidas nas iterações.
	cfg.Files = map[string]httpclient.File{}
	for _, item := range plan {
		files, err := s.files.Resolve(ctx, item.Request.Body)
		if err != nil {
			return cfg, state, apperr.FromRepository(err, i18n.Errorf("carregar os arquivos do corpo de %q", item.Request.Name))
		}
		maps.Copy(cfg.Files, files)
	}

	// Cookies: vale a opção da coleção, como no Enviar. Ligada, a rodada
	// parte do jar guardado e o devolve no fim; desligada, nenhum cookie é
	// guardado nem mandado sozinho.
	if col.Options.CookieJar {
		stored, err := s.repo.ListJarCookies(ctx, col.ID)
		if err != nil {
			return cfg, state, apperr.FromRepository(err, i18n.New("carregar os cookies guardados"))
		}
		state.jar = httpclient.NewJar(stored)
		cfg.Jar = state.jar
	} else {
		cfg.DisableCookies = true
	}
	return cfg, state, nil
}

func classifySelectionError(err error) error {
	if _, ok := errors.AsType[*apperr.Error](err); ok {
		return err
	}
	return apperr.Fail(apperr.InvalidInput, err)
}

type suiteExecutor struct{ s *Service }

func (x suiteExecutor) Execute(ctx context.Context, in engine.Input) (*engine.Result, error) {
	in.Options = run.WithTimeout(in.Options)
	res, err := x.s.exec.Execute(ctx, in)
	if err != nil {
		return nil, err
	}
	x.s.runs.Add(int64(res.Sent))
	if !res.Skipped {
		x.s.exec.RecordHistory(ctx, in.Request, res.Response, res.Response.Request.Method)
	}
	return res, nil
}
