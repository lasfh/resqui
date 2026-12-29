package dto_test

import (
	"encoding/json"
	"testing"
	"time"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/flow"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/workspace"
)

func TestHTTPDTOMappersPreserveExactJSONContract(t *testing.T) {
	t.Parallel()

	ts := shared.NewTimestamp(time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC))
	col := &collection.Collection{
		ID: "c1", Name: "Store", Description: "API",
		Auth:      collection.Auth{Type: collection.AuthBearer, Token: "tok"},
		Headers:   []shared.KeyValue{{Key: "Accept", Value: "application/json", Enabled: true}},
		Variables: []shared.KeyValue{{Key: "host", Value: "localhost", Enabled: true, Secret: true}},
		Options:   collection.DefaultRunOptions(),
		Scripts:   script.Scripts{PreRequest: "a()", Test: "b()"},
		CreatedAt: ts, UpdatedAt: ts,
	}
	folder := &collection.Folder{
		ID: "f1", CollectionID: "c1", Name: "Orders",
		Headers: []shared.KeyValue{}, Auth: collection.Auth{Type: collection.AuthInherit},
		Position: 1, CreatedAt: ts, UpdatedAt: ts,
	}
	req := &collection.Request{
		ID: "r1", CollectionID: "c1", Name: "Create", Method: "POST", URL: "{{host}}/orders",
		Headers: []shared.KeyValue{}, Query: []shared.KeyValue{}, PathVariables: []shared.KeyValue{}, Cookies: []shared.KeyValue{},
		Body:      collection.Body{Mode: collection.BodyGraphQL, GraphQL: &collection.GraphQLBody{Query: "{ ok }"}},
		Auth:      collection.Auth{Type: collection.AuthInherit},
		Examples:  []collection.Example{{ID: "ex1", Name: "OK", Status: 200, Headers: []shared.KeyValue{}}},
		CreatedAt: ts, UpdatedAt: ts,
	}
	env := &environment.Environment{
		ID: "e1", CollectionID: "c1", Name: "Prod",
		Variables: []shared.KeyValue{{Key: "k", Value: "v", Enabled: true}},
		CreatedAt: ts, UpdatedAt: ts,
	}
	fl := &flow.Flow{
		ID: "fl1", CollectionID: "c1", Name: "Login",
		Steps:     []flow.FlowStep{{ID: "s1", RequestID: "r1", Captures: []flow.FlowCapture{{Var: "tok", From: flow.CaptureBody, Path: "token"}}}},
		CreatedAt: ts, UpdatedAt: ts,
	}
	m := &dommock.Mock{
		ID: "m1", CollectionID: "c1", Name: "OK", Method: "GET", Path: "/ok", Status: 200,
		Headers: []shared.KeyValue{}, Body: "{}", ContentType: "application/json", Enabled: true,
		CreatedAt: ts, UpdatedAt: ts,
	}
	svc := &service.MockService{
		ID: "sv1", CollectionID: "c1", Name: "api", Enabled: true, Approved: true, Mode: service.MockServiceModePreset,
		Preset: service.ServicePresetGo, Image: "golang:1.25", Port: 8080, PathPrefix: "/", CORS: service.MockServiceCORSResqui,
		Workdir: "/app", BuildNetwork: service.MockServiceBuildNetworkAuto,
		MemoryMiB: 256, CPUs: 0.5, ReadyTimeoutSec: 30, CreatedAt: ts, UpdatedAt: ts,
	}
	ws := workspace.Workspace{
		Tabs:        []workspace.OpenTab{{ID: "t1", Draft: *req, Mock: m, Service: svc}},
		ActiveTabID: "t1",
	}
	resp := &execution.Response{
		Status: 200, StatusText: "200 OK", Headers: map[string][]string{"X-A": {"1"}},
		Body: "ok", Size: 2, DurationMS: 5.5, ContentType: "text/plain",
		Request: execution.ExecutedRequest{Method: "GET", URL: "http://example.com", Headers: map[string][]string{}},
		Tests:   []script.TestResult{{Name: "skip", Skipped: true, Phase: script.PhaseTest}},
		Console: []script.ConsoleEntry{{Level: "log", Message: "hi", ElapsedMS: 1.2}},
		Script: &script.ScriptReport{
			Skipped:    true,
			Changes:    []script.VariableRef{{Scope: "environment", Key: "k", Unset: true}},
			DurationMS: 3.4,
		},
	}
	aiStatus := ai.AIStatus{
		Provider: ai.AIProviderAnthropic, Model: ai.DefaultAIModel, Effort: ai.DefaultAIEffort,
		Endpoint: "api.anthropic.com", Destination: ai.AIDestinationInternet, EffortSupported: true,
		Credential: ai.AICredential{Source: ai.AICredentialSaved, Hint: "…1234"},
		Providers:  []ai.AIProviderStatus{{ID: ai.AIProviderAnthropic, Model: ai.DefaultAIModel, KeyAllowed: true, KeyRequired: true}},
	}
	aiModels := ai.AIModelList{Provider: ai.AIProviderAnthropic, Models: ai.AIFallbackModels(), Live: false}
	aiPreview := ai.MockGenerationPreview{
		Context: "ctx", Bytes: 3, Targets: []ai.MockGenerationTarget{{ID: "T1", Method: "GET", Path: "/x", RequestID: "r1"}},
		Warnings: []string{}, Provider: ai.AIProviderAnthropic, Model: ai.DefaultAIModel, Fit: ai.MockGenerationFitOK,
	}
	aiResult := ai.MockGenerationResult{
		Mocks:    []ai.GeneratedMock{{Target: "T1", Method: "GET", Path: "/x", Name: "X", Code: "function handle(){}", Error: &ai.MockSyntaxError{Message: "err", Line: 1, Column: 2}}},
		Warnings: []string{}, Model: ai.DefaultAIModel, DurationMS: 42,
		Service: &ai.GeneratedService{Preset: "go", Name: "srv", Files: []ai.GeneratedServiceFile{{Path: "main.go", Content: "package main"}}, Remove: []string{}},
	}
	aiChat := ai.AIChat{Entries: []ai.AIChatEntry{{ID: "e1", At: ts, Prompt: "hi", Status: ai.AIChatStatusOK, Changes: []ai.AIChatChange{{Path: "a.go", Kind: ai.AIChatChangeNew}}}}}
	mockCfg := dommock.MockConfig{Enabled: true, CollectionID: "c1", Port: 8081, Seed: `{"a":1}`}
	mockTryRes := dommock.MockTryResult{
		Response: &dommock.MockHTTPResponse{Status: 200, Headers: [][2]string{{"Content-Type", "text/plain"}}, Body: "ok"},
		Logs:     []string{"hi"}, State: "{}", DurationMS: 5, Type: dommock.MockTryTypeHTTP,
	}
	mockState := dommock.MockState{Running: true, State: "{}", Bytes: 2, Sandbox: dommock.MockSandboxProcess}
	preset := service.ServicePreset{ID: "go", Name: "Go", Image: "golang:1.25", ImageSizeMB: 300, Port: 8080, MemoryMiB: 256, ReadyTimeoutSec: 30}
	imgInfo := service.ServiceImageInfo{Present: true, ID: "sha256:1", Os: "linux", Arch: "arm64", Size: 1024}
	svcStatus := service.ServiceStatus{ServiceID: "sv1", State: service.ServiceStateReady, Since: ts.Time}
	svcLog := service.ServiceLogLine{Seq: 1, T: ts.Time, Src: service.ServiceLogStdout, Text: "ready"}

	cases := []struct {
		name   string
		domain any
		mapped any
	}{
		{name: "collection", domain: col, mapped: httpdto.CollectionFromDomain(col)},
		{name: "collection roundtrip", domain: col, mapped: func() *collection.Collection {
			c := httpdto.CollectionToDomain(*httpdto.CollectionFromDomain(col))
			return &c
		}()},
		{name: "folder", domain: folder, mapped: httpdto.FolderFromDomain(folder)},
		{name: "request", domain: req, mapped: httpdto.RequestFromDomain(req)},
		{name: "environment", domain: env, mapped: httpdto.EnvironmentFromDomain(env)},
		{name: "flow", domain: fl, mapped: httpdto.FlowFromDomain(fl)},
		{name: "mock", domain: m, mapped: httpdto.MockFromDomain(m)},
		{name: "service", domain: svc, mapped: httpdto.MockServiceFromDomain(svc)},
		{name: "workspace", domain: ws, mapped: httpdto.WorkspaceFromDomain(ws)},
		{name: "response", domain: resp, mapped: httpdto.ResponseFromDomain(resp)},
		{name: "ai status", domain: aiStatus, mapped: httpdto.AIStatusFromDomain(aiStatus)},
		{name: "ai models", domain: aiModels, mapped: httpdto.AIModelListFromDomain(aiModels)},
		{name: "ai preview", domain: aiPreview, mapped: httpdto.MockGenerationPreviewFromDomain(aiPreview)},
		{name: "ai result", domain: aiResult, mapped: httpdto.MockGenerationResultFromDomain(aiResult)},
		{name: "ai chat", domain: aiChat, mapped: httpdto.AIChatFromDomain(aiChat)},
		{name: "ai chat roundtrip", domain: aiChat, mapped: httpdto.AIChatToDomain(httpdto.AIChatFromDomain(aiChat))},
		{name: "mock config", domain: mockCfg, mapped: httpdto.MockConfigFromDomain(mockCfg)},
		{name: "mock try result", domain: mockTryRes, mapped: httpdto.MockTryResultFromDomain(mockTryRes)},
		{name: "mock state", domain: mockState, mapped: httpdto.MockStateFromDomain(mockState)},
		{name: "service presets", domain: []service.ServicePreset{preset}, mapped: httpdto.ServicePresetsFromDomain([]service.ServicePreset{preset})},
		{name: "service image info", domain: imgInfo, mapped: httpdto.ServiceImageInfoFromDomain(imgInfo)},
		{name: "service status", domain: svcStatus, mapped: httpdto.ServiceStatusFromDomain(svcStatus)},
		{name: "service log line", domain: svcLog, mapped: httpdto.ServiceLogLineFromDomain(svcLog)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			wantBytes, err := json.Marshal(tc.domain)
			if err != nil {
				t.Fatalf("marshal domain: %v", err)
			}
			gotBytes, err := json.Marshal(tc.mapped)
			if err != nil {
				t.Fatalf("marshal dto: %v", err)
			}
			if string(gotBytes) != string(wantBytes) {
				t.Errorf("JSON mismatch:\ngot:  %s\nwant: %s", gotBytes, wantBytes)
			}
		})
	}
}
