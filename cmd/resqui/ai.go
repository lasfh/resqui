package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/claude"
	"github.com/lasfh/resqui/internal/adapter/outbound/llm/gemini"
	"github.com/lasfh/resqui/internal/adapter/outbound/llm/lmstudio"
	"github.com/lasfh/resqui/internal/adapter/outbound/llm/ollama"
	"github.com/lasfh/resqui/internal/adapter/outbound/llm/openai"
	"github.com/lasfh/resqui/internal/adapter/outbound/mockjs"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
)

// aiKeyReader lê as chaves salvas dos provedores de AI (keyring ou SQLite).
type aiKeyReader interface {
	ReadAIKey(ctx context.Context) (string, error)
	ReadAIProviderKey(ctx context.Context, provider string) (string, error)
}

// buildAI registra todos os provedores no roteador. Cada provedor lê apenas a
// própria chave salva; bases de teste aceitam somente loopback.
func buildAI(keys aiKeyReader, getenv func(string) string, log *slog.Logger) *llm.Router {
	return llm.NewRouter(map[string]llm.Provider{
		ai.AIProviderAnthropic: claude.New(claude.Config{
			ReadKey:     keys.ReadAIKey,
			TestBaseURL: readTestBaseURL(getenv(anthropicTestBaseURLEnvVar), log),
			Getenv:      getenv,
			Log:         log,
		}).AsProvider(),
		ai.AIProviderOpenAI: openai.New(openai.Config{
			ReadKey:     keyReader(keys, ai.AIProviderOpenAI),
			TestBaseURL: openAITestBase.read(getenv(openAITestBaseURLEnvVar), log),
			Getenv:      getenv,
			Log:         log,
		}),
		ai.AIProviderGemini: gemini.New(gemini.Config{
			ReadKey:     keyReader(keys, ai.AIProviderGemini),
			TestBaseURL: geminiTestBase.read(getenv(geminiTestBaseURLEnvVar), log),
			Getenv:      getenv,
			Log:         log,
		}),
		ai.AIProviderLMStudio: lmstudio.New(lmstudio.Config{
			ReadKey: keyReader(keys, ai.AIProviderLMStudio),
			Getenv:  getenv,
			Log:     log,
		}),
		ai.AIProviderOllama: ollama.New(ollama.Config{Getenv: getenv, Log: log}),
	})
}

func keyReader(keys aiKeyReader, provider string) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) { return keys.ReadAIProviderKey(ctx, provider) }
}

// anthropicTestBaseURLEnvVar redireciona a API do Claude para um servidor local de teste.
const anthropicTestBaseURLEnvVar = "RESQUI_ANTHROPIC_BASE_URL"

// openAITestBaseURLEnvVar redireciona a API da OpenAI para um servidor local de teste.
const openAITestBaseURLEnvVar = "RESQUI_OPENAI_BASE_URL"

// geminiTestBaseURLEnvVar redireciona a API do Gemini para um servidor local de teste.
const geminiTestBaseURLEnvVar = "RESQUI_GEMINI_BASE_URL"

// testBaseURL agrupa a variável de teste e o aviso com a frase "servidor de teste local"
// usada pelos testes ponta a ponta.
type testBaseURL struct {
	envVar  string
	warning string
}

var (
	anthropicTestBase = testBaseURL{anthropicTestBaseURLEnvVar,
		"a API do Claude vai para um servidor de teste local, e não para a Anthropic"}
	openAITestBase = testBaseURL{openAITestBaseURLEnvVar,
		"a API da OpenAI vai para um servidor de teste local, e não para a OpenAI"}
	geminiTestBase = testBaseURL{geminiTestBaseURLEnvVar,
		"a API do Gemini vai para um servidor de teste local, e não para o Google"}
)

func readTestBaseURL(value string, log *slog.Logger) string {
	return anthropicTestBase.read(value, log)
}

// read aceita apenas http(s) em loopback sem credenciais na URL e nunca registra o
// valor no log, evitando vazar a chave via ambiente herdado. Na Anthropic,
// internal/adapter/outbound/llm/claude bloqueia credenciais do perfil ant nessa base.
func (b testBaseURL) read(value string, log *slog.Logger) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if !isLoopbackBaseURL(value) {
		log.Warn("variável ignorada: só vale um endereço http(s) de loopback, sem credencial na URL",
			"env_var", b.envVar)
		return ""
	}
	log.Warn(b.warning, "env_var", b.envVar)
	return value
}

// isLoopbackBaseURL compara o host com a lista exata sem resolver DNS, evitando
// desvios por /etc/hosts ou variantes como 127.0.0.2.
func isLoopbackBaseURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Opaque != "" {
		return false
	}
	host := u.Hostname()
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1":
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.Equal(net.IPv6loopback)
}

// runMockWorker atende o subcomando interno `resqui mock-worker`
// (supervisor em internal/adapter/outbound/mockjs). Escreve apenas o protocolo
// em stdout e encerra quando stdin fecha (inclusive em kill -9 do processo pai).
func runMockWorker() int {
	if err := mockjs.ServeWorker(context.Background(), os.Stdin, os.Stdout, workerOptions(os.Args[2:])); err != nil {
		fmt.Fprintln(os.Stderr, "trabalhador de mock:", err)
		return 2
	}
	return 0
}

func workerOptions(_ []string) mockjs.WorkerOptions {
	return mockjs.WorkerOptions{Version: version}
}
