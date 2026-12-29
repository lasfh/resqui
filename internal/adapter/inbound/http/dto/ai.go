package dto

import (
	"github.com/lasfh/resqui/internal/domain/ai"
)

// AISettingsUpdate é o corpo JSON HTTP de PUT /api/ai.
type AISettingsUpdate struct {
	Provider *string `json:"provider,omitempty"`
	Model    *string `json:"model,omitempty"`
	Effort   *string `json:"effort,omitempty"`
	BaseURL  *string `json:"baseURL,omitempty"`
}

func AISettingsUpdateToDomain(u AISettingsUpdate) ai.AISettingsUpdate {
	return ai.AISettingsUpdate{
		Provider: u.Provider,
		Model:    u.Model,
		Effort:   u.Effort,
		BaseURL:  u.BaseURL,
	}
}

// AIKeyUpdate é o corpo JSON HTTP de PUT /api/ai/key.
type AIKeyUpdate struct {
	APIKey   string `json:"apiKey"`
	Provider string `json:"provider,omitempty"`
}

func AIKeyUpdateToDomain(u AIKeyUpdate) ai.AIKeyUpdate {
	return ai.AIKeyUpdate{APIKey: u.APIKey, Provider: u.Provider}
}

// AICredential é a representação JSON HTTP dos metadados da origem da credencial.
type AICredential struct {
	Source   string `json:"source"`
	Hint     string `json:"hint,omitempty"`
	Profile  string `json:"profile,omitempty"`
	Detail   string `json:"detail,omitempty"`
	Variable string `json:"variable,omitempty"`
}

func aiCredentialFromDomain(c ai.AICredential) AICredential {
	return AICredential{
		Source: c.Source, Hint: c.Hint, Profile: c.Profile, Detail: c.Detail, Variable: c.Variable,
	}
}

// AIProviderStatus é a representação JSON HTTP do estado de um provedor de IA.
type AIProviderStatus struct {
	ID              string       `json:"id"`
	Model           string       `json:"model"`
	Effort          string       `json:"effort"`
	BaseURL         string       `json:"baseURL"`
	Endpoint        string       `json:"endpoint"`
	Destination     string       `json:"destination"`
	EffortSupported bool         `json:"effortSupported"`
	Local           bool         `json:"local"`
	TestEndpoint    bool         `json:"testEndpoint"`
	KeyAllowed      bool         `json:"keyAllowed"`
	KeyRequired     bool         `json:"keyRequired"`
	Credential      AICredential `json:"credential"`
}

// AIStatus é a representação JSON HTTP do estado da configuração de IA.
type AIStatus struct {
	Provider        string             `json:"provider"`
	Credential      AICredential       `json:"credential"`
	Model           string             `json:"model"`
	Effort          string             `json:"effort"`
	TestEndpoint    bool               `json:"testEndpoint"`
	BaseURL         string             `json:"baseURL"`
	Endpoint        string             `json:"endpoint"`
	Destination     string             `json:"destination"`
	EffortSupported bool               `json:"effortSupported"`
	Local           bool               `json:"local"`
	TokenRemoved    bool               `json:"tokenRemoved,omitempty"`
	Providers       []AIProviderStatus `json:"providers"`
}

func AIStatusFromDomain(s ai.AIStatus) AIStatus {
	var providers []AIProviderStatus
	if s.Providers != nil {
		providers = make([]AIProviderStatus, len(s.Providers))
		for i, p := range s.Providers {
			providers[i] = AIProviderStatus{
				ID: p.ID, Model: p.Model, Effort: p.Effort, BaseURL: p.BaseURL,
				Endpoint: p.Endpoint, Destination: p.Destination,
				EffortSupported: p.EffortSupported, Local: p.Local,
				TestEndpoint: p.TestEndpoint, KeyAllowed: p.KeyAllowed,
				KeyRequired: p.KeyRequired, Credential: aiCredentialFromDomain(p.Credential),
			}
		}
	}
	return AIStatus{
		Provider: s.Provider, Credential: aiCredentialFromDomain(s.Credential),
		Model: s.Model, Effort: s.Effort, TestEndpoint: s.TestEndpoint,
		BaseURL: s.BaseURL, Endpoint: s.Endpoint, Destination: s.Destination,
		EffortSupported: s.EffortSupported, Local: s.Local,
		TokenRemoved: s.TokenRemoved, Providers: providers,
	}
}

// AIModel é a representação JSON HTTP de um modelo de IA selecionável.
type AIModel struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ContextLength int    `json:"contextLength,omitempty"`
	Loaded        bool   `json:"loaded,omitempty"`
	Detail        string `json:"detail,omitempty"`
	Unavailable   string `json:"unavailable,omitempty"`
}

// AIModelList é a representação JSON HTTP de GET /api/ai/models.
type AIModelList struct {
	Provider string    `json:"provider"`
	Models   []AIModel `json:"models"`
	Live     bool      `json:"live"`
	Detail   string    `json:"detail,omitempty"`
}

func AIModelListFromDomain(l ai.AIModelList) AIModelList {
	var models []AIModel
	if l.Models != nil {
		models = make([]AIModel, len(l.Models))
		for i, m := range l.Models {
			models[i] = AIModel{
				ID: m.ID, Name: m.Name, ContextLength: m.ContextLength,
				Loaded: m.Loaded, Detail: m.Detail, Unavailable: m.Unavailable,
			}
		}
	}
	return AIModelList{Provider: l.Provider, Models: models, Live: l.Live, Detail: l.Detail}
}

// AITestResult é a representação JSON HTTP de POST /api/ai/test.
type AITestResult struct {
	OK bool `json:"ok"`
}

func AITestResultFromDomain(r ai.AITestResult) AITestResult {
	return AITestResult{OK: r.OK}
}

// AIError é o corpo JSON HTTP de erro das rotas de IA e dos eventos SSE de erro.
type AIError struct {
	Error string `json:"error"`
	Kind  string `json:"kind"`
}

// MockGenerationTurn é a representação JSON HTTP de um turno anterior da conversa com a IA.
type MockGenerationTurn struct {
	Prompt string `json:"prompt"`
	Output string `json:"output"`
}

// ServiceGeneration é a opção JSON HTTP que direciona a geração para arquivos de serviço em contêiner.
type ServiceGeneration struct {
	ServiceID string `json:"serviceId,omitempty"`
	Preset    string `json:"preset,omitempty"`
	Console   string `json:"console,omitempty"`
}

// MockGenerationRequest é o corpo JSON HTTP da geração de mocks/serviço e da prévia.
type MockGenerationRequest struct {
	Prompt               string               `json:"prompt"`
	RequestIDs           []string             `json:"requestIds"`
	MockIDs              []string             `json:"mockIds"`
	IncludeExampleBodies bool                 `json:"includeExampleBodies"`
	IncludeRequestBodies bool                 `json:"includeRequestBodies"`
	IncludeLastResponses bool                 `json:"includeLastResponses"`
	Language             string               `json:"language"`
	Turns                []MockGenerationTurn `json:"turns"`
	Provider             string               `json:"provider,omitempty"`
	Model                string               `json:"model,omitempty"`
	Service              *ServiceGeneration   `json:"service,omitempty"`
}

func MockGenerationRequestToDomain(r MockGenerationRequest) ai.MockGenerationRequest {
	var turns []ai.MockGenerationTurn
	if r.Turns != nil {
		turns = make([]ai.MockGenerationTurn, len(r.Turns))
		for i, t := range r.Turns {
			turns[i] = ai.MockGenerationTurn{Prompt: t.Prompt, Output: t.Output}
		}
	}
	var svc *ai.ServiceGeneration
	if r.Service != nil {
		svc = &ai.ServiceGeneration{
			ServiceID: r.Service.ServiceID,
			Preset:    r.Service.Preset,
			Console:   r.Service.Console,
		}
	}
	return ai.MockGenerationRequest{
		Prompt:               r.Prompt,
		RequestIDs:           r.RequestIDs,
		MockIDs:              r.MockIDs,
		IncludeExampleBodies: r.IncludeExampleBodies,
		IncludeRequestBodies: r.IncludeRequestBodies,
		IncludeLastResponses: r.IncludeLastResponses,
		Language:             r.Language,
		Turns:                turns,
		Provider:             r.Provider,
		Model:                r.Model,
		Service:              svc,
	}
}

// MockGenerationTarget é a representação JSON HTTP de um alvo da geração.
type MockGenerationTarget struct {
	ID        string `json:"id"`
	Method    string `json:"method"`
	Path      string `json:"path"`
	RequestID string `json:"requestId"`
	MockID    string `json:"mockId"`
}

// MockGenerationPreview é a representação JSON HTTP da resposta da prévia de geração.
type MockGenerationPreview struct {
	Context         string                 `json:"context"`
	Bytes           int                    `json:"bytes"`
	Targets         []MockGenerationTarget `json:"targets"`
	Warnings        []string               `json:"warnings"`
	Provider        string                 `json:"provider"`
	Model           string                 `json:"model"`
	Endpoint        string                 `json:"endpoint"`
	Destination     string                 `json:"destination"`
	EstimatedTokens int                    `json:"estimatedTokens"`
	ContextWindow   int                    `json:"contextWindow"`
	Fit             string                 `json:"fit"`
}

func MockGenerationPreviewFromDomain(p ai.MockGenerationPreview) MockGenerationPreview {
	var targets []MockGenerationTarget
	if p.Targets != nil {
		targets = make([]MockGenerationTarget, len(p.Targets))
		for i, t := range p.Targets {
			targets[i] = MockGenerationTarget{
				ID: t.ID, Method: t.Method, Path: t.Path, RequestID: t.RequestID, MockID: t.MockID,
			}
		}
	}
	return MockGenerationPreview{
		Context: p.Context, Bytes: p.Bytes, Targets: targets, Warnings: p.Warnings,
		Provider: p.Provider, Model: p.Model, Endpoint: p.Endpoint, Destination: p.Destination,
		EstimatedTokens: p.EstimatedTokens, ContextWindow: p.ContextWindow, Fit: p.Fit,
	}
}

// MockGenerationStatus é o evento SSE JSON HTTP de progresso durante a geração.
type MockGenerationStatus struct {
	Stage string `json:"stage"`
	Chars int    `json:"chars"`
}

// MockSyntaxError descreve em JSON HTTP um erro de sintaxe no código de mock gerado.
type MockSyntaxError struct {
	Message string `json:"message"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
}

// GeneratedMock é a representação JSON HTTP de um rascunho de mock gerado.
type GeneratedMock struct {
	Target   string           `json:"target"`
	Method   string           `json:"method"`
	Path     string           `json:"path"`
	Name     string           `json:"name"`
	Code     string           `json:"code"`
	Replaces string           `json:"replaces"`
	Error    *MockSyntaxError `json:"error"`
}

// MockGenerationUsage é o resumo JSON HTTP do uso de tokens.
type MockGenerationUsage struct {
	InputTokens         int64 `json:"inputTokens"`
	OutputTokens        int64 `json:"outputTokens"`
	CacheReadTokens     int64 `json:"cacheReadTokens"`
	CacheCreationTokens int64 `json:"cacheCreationTokens"`
}

// GeneratedServiceFile é a representação JSON HTTP de um arquivo de serviço em contêiner gerado.
type GeneratedServiceFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// GeneratedService é a representação JSON HTTP de um rascunho de serviço em contêiner gerado.
type GeneratedService struct {
	ServiceID string                 `json:"serviceId"`
	Preset    string                 `json:"preset"`
	Name      string                 `json:"name"`
	Files     []GeneratedServiceFile `json:"files"`
	Remove    []string               `json:"remove"`
}

// MockGenerationResult é o evento SSE JSON HTTP de resultado da geração por IA.
type MockGenerationResult struct {
	Mocks      []GeneratedMock     `json:"mocks"`
	State      string              `json:"state"`
	Notes      string              `json:"notes"`
	Warnings   []string            `json:"warnings"`
	Output     string              `json:"output"`
	Model      string              `json:"model"`
	Usage      MockGenerationUsage `json:"usage"`
	DurationMS int64               `json:"durationMs"`
	Service    *GeneratedService   `json:"service,omitempty"`
}

func MockGenerationResultFromDomain(r ai.MockGenerationResult) MockGenerationResult {
	var mocks []GeneratedMock
	if r.Mocks != nil {
		mocks = make([]GeneratedMock, len(r.Mocks))
		for i, m := range r.Mocks {
			var syn *MockSyntaxError
			if m.Error != nil {
				syn = &MockSyntaxError{Message: m.Error.Message, Line: m.Error.Line, Column: m.Error.Column}
			}
			mocks[i] = GeneratedMock{
				Target: m.Target, Method: m.Method, Path: m.Path,
				Name: m.Name, Code: m.Code, Replaces: m.Replaces, Error: syn,
			}
		}
	}
	var svc *GeneratedService
	if r.Service != nil {
		var files []GeneratedServiceFile
		if r.Service.Files != nil {
			files = make([]GeneratedServiceFile, len(r.Service.Files))
			for i, f := range r.Service.Files {
				files[i] = GeneratedServiceFile{Path: f.Path, Content: f.Content}
			}
		}
		svc = &GeneratedService{
			ServiceID: r.Service.ServiceID, Preset: r.Service.Preset,
			Name: r.Service.Name, Files: files, Remove: r.Service.Remove,
		}
	}
	return MockGenerationResult{
		Mocks: mocks, State: r.State, Notes: r.Notes, Warnings: r.Warnings,
		Output: r.Output, Model: r.Model,
		Usage: MockGenerationUsage{
			InputTokens:         r.Usage.InputTokens,
			OutputTokens:        r.Usage.OutputTokens,
			CacheReadTokens:     r.Usage.CacheReadTokens,
			CacheCreationTokens: r.Usage.CacheCreationTokens,
		},
		DurationMS: r.DurationMS, Service: svc,
	}
}

// AIChatChange é a representação JSON HTTP de uma mudança de arquivo no histórico do chat de IA.
type AIChatChange struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

// AIChatEntry é a representação JSON HTTP de uma entrada do histórico do chat de IA.
type AIChatEntry struct {
	ID         string         `json:"id"`
	At         Timestamp      `json:"at"`
	Prompt     string         `json:"prompt"`
	Status     string         `json:"status"`
	Notes      string         `json:"notes,omitempty"`
	Warnings   []string       `json:"warnings,omitempty"`
	Error      string         `json:"error,omitempty"`
	Provider   string         `json:"provider,omitempty"`
	Model      string         `json:"model,omitempty"`
	DurationMS int64          `json:"durationMs,omitempty"`
	Changes    []AIChatChange `json:"changes,omitempty"`
	Applied    bool           `json:"applied,omitempty"`
	Discarded  bool           `json:"discarded,omitempty"`
	Targets    int            `json:"targets,omitempty"`
	Console    bool           `json:"console,omitempty"`
	Fresh      bool           `json:"fresh,omitempty"`
}

// AIChat é a representação JSON HTTP do histórico do chat de IA.
type AIChat struct {
	Entries []AIChatEntry `json:"entries"`
}

func AIChatFromDomain(c ai.AIChat) AIChat {
	var entries []AIChatEntry
	if c.Entries != nil {
		entries = make([]AIChatEntry, len(c.Entries))
		for i, e := range c.Entries {
			var changes []AIChatChange
			if e.Changes != nil {
				changes = make([]AIChatChange, len(e.Changes))
				for j, ch := range e.Changes {
					changes[j] = AIChatChange{Path: ch.Path, Kind: ch.Kind}
				}
			}
			entries[i] = AIChatEntry{
				ID: e.ID, At: e.At, Prompt: e.Prompt, Status: e.Status,
				Notes: e.Notes, Warnings: e.Warnings, Error: e.Error,
				Provider: e.Provider, Model: e.Model, DurationMS: e.DurationMS,
				Changes: changes, Applied: e.Applied, Discarded: e.Discarded,
				Targets: e.Targets, Console: e.Console, Fresh: e.Fresh,
			}
		}
	}
	return AIChat{Entries: entries}
}

func AIChatToDomain(c AIChat) ai.AIChat {
	var entries []ai.AIChatEntry
	if c.Entries != nil {
		entries = make([]ai.AIChatEntry, len(c.Entries))
		for i, e := range c.Entries {
			var changes []ai.AIChatChange
			if e.Changes != nil {
				changes = make([]ai.AIChatChange, len(e.Changes))
				for j, ch := range e.Changes {
					changes[j] = ai.AIChatChange{Path: ch.Path, Kind: ch.Kind}
				}
			}
			entries[i] = ai.AIChatEntry{
				ID: e.ID, At: e.At, Prompt: e.Prompt, Status: e.Status,
				Notes: e.Notes, Warnings: e.Warnings, Error: e.Error,
				Provider: e.Provider, Model: e.Model, DurationMS: e.DurationMS,
				Changes: changes, Applied: e.Applied, Discarded: e.Discarded,
				Targets: e.Targets, Console: e.Console, Fresh: e.Fresh,
			}
		}
	}
	return ai.AIChat{Entries: entries}
}

// BodyGenerationRequest é o corpo JSON HTTP de POST /api/requests/{id}/body/generate.
type BodyGenerationRequest struct {
	Prompt    string `json:"prompt,omitempty"`
	MediaType string `json:"mediaType,omitempty"`
	Language  string `json:"language,omitempty"`
	Provider  string `json:"provider,omitempty"`
	Model     string `json:"model,omitempty"`
}

func BodyGenerationRequestToDomain(r BodyGenerationRequest) ai.BodyGenerationRequest {
	return ai.BodyGenerationRequest{
		Prompt:    r.Prompt,
		MediaType: r.MediaType,
		Language:  r.Language,
		Provider:  r.Provider,
		Model:     r.Model,
	}
}

// BodyGenerationResult é a resposta JSON HTTP com o rascunho de corpo gerado pela IA.
type BodyGenerationResult struct {
	Body       Body                `json:"body"`
	MediaType  string              `json:"mediaType"`
	Notes      string              `json:"notes,omitempty"`
	Warnings   []string            `json:"warnings,omitempty"`
	Model      string              `json:"model"`
	Usage      MockGenerationUsage `json:"usage"`
	DurationMS int64               `json:"durationMs"`
}

func BodyGenerationResultFromDomain(r ai.BodyGenerationResult) BodyGenerationResult {
	return BodyGenerationResult{
		Body:      BodyFromDomain(r.Body),
		MediaType: r.MediaType,
		Notes:     r.Notes,
		Warnings:  r.Warnings,
		Model:     r.Model,
		Usage: MockGenerationUsage{
			InputTokens:         r.Usage.InputTokens,
			OutputTokens:        r.Usage.OutputTokens,
			CacheReadTokens:     r.Usage.CacheReadTokens,
			CacheCreationTokens: r.Usage.CacheCreationTokens,
		},
		DurationMS: r.DurationMS,
	}
}
