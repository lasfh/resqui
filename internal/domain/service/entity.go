// Package service define modelos de domínio, limites, regras de validação e
// eventos de estado para serviços mock em contêiner atrás da porta de mock da coleção.
package service

import (
	"regexp"

	"github.com/lasfh/resqui/internal/domain/shared"
)

// MockService é um servidor do usuário rodando em contêiner gerenciado pelo
// Resqui atrás da porta do mock da coleção. É uma entidade separada de Mock
// para que clientes antigos, geração com IA e travas MCP não o interpretem
// como mock de resposta fixa.
type MockService struct {
	ID           string `json:"id"`
	CollectionID string `json:"collectionId"`
	// Name vai no header X-Resqui-Mock (apenas minúsculas, dígitos e hífen).
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	// Approved indica que o usuário revisou o código. Nunca é exportado:
	// serviços importados chegam sempre desligados e não aprovados.
	Approved bool   `json:"approved"`
	Position int    `json:"position"`
	Mode     string `json:"mode"` // MockServiceMode*
	Preset   string `json:"preset,omitempty"`
	// Image é a referência da imagem (no modo preset, a base editável).
	Image      string   `json:"image"`
	Dockerfile string   `json:"dockerfile,omitempty"`
	Install    []string `json:"install,omitempty"`
	Command    []string `json:"command,omitempty"`
	// OverrideEntrypoint envia Command[0] via --entrypoint para não virar
	// argumento do ENTRYPOINT original da imagem.
	OverrideEntrypoint bool `json:"overrideEntrypoint,omitempty"`
	// Port é a porta interna (PORT), publicada apenas em 127.0.0.1:<efêmera>.
	Port        int          `json:"port"`
	PathPrefix  string       `json:"pathPrefix"`
	StripPrefix bool         `json:"stripPrefix,omitempty"`
	CORS        string       `json:"cors"` // MockServiceCORS*
	Workdir     string       `json:"workdir"`
	Env         []ServiceEnv `json:"env,omitempty"`
	// BuildNetwork controla a rede durante o build (MockServiceNetwork* ou auto).
	BuildNetwork string `json:"buildNetwork"`
	// User vazio usa o usuário da imagem; senão "uid" ou "uid:gid".
	User            string        `json:"user,omitempty"`
	MemoryMiB       int           `json:"memoryMiB"`
	CPUs            float64       `json:"cpus"`
	ReadyTimeoutSec int           `json:"readyTimeoutSec"`
	Files           []ServiceFile `json:"files,omitempty"`
	// AITargets guarda os ids de requisição usados na última geração por IA
	// (não exportados). No PUT, nil preserva o valor atual; lista (mesmo vazia) substitui.
	AITargets []string `json:"aiTargets,omitempty"`
	// Datas usam shared.Timestamp para aceitar string vazia em rascunhos não salvos.
	CreatedAt shared.Timestamp `json:"createdAt"`
	UpdatedAt shared.Timestamp `json:"updatedAt"`
}

// ServiceEnv é uma variável de ambiente do serviço. Secret sai da exportação
// sem o valor e nunca entra em log.
type ServiceEnv struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Secret bool   `json:"secret,omitempty"`
}

// ServiceFile é um arquivo do código do serviço, guardado no banco (e não em
// files/, que a limpeza da abertura varre).
type ServiceFile struct {
	// Path é relativo à pasta de trabalho, com /.
	Path string `json:"path"`
	// Content é texto UTF-8; arquivo binário fica fora desta entrega.
	Content string `json:"content"`
	// Executable vira 0777 em vez de 0666 dentro do contêiner (0755 em vez
	// de 0644 no contexto da construção de um Dockerfile).
	Executable bool `json:"executable,omitempty"`
	// Size é o tamanho do conteúdo, só nas listagens que vêm sem ele.
	Size int `json:"size,omitempty"`
}

// MockServiceBuildNetworkAuto decide em cada build se há acesso à rede
// conforme os arquivos atuais (BuildNeedsInternet), evitando congelar a escolha.
const (
	MockServiceModePreset     = "preset"
	MockServiceModeImage      = "image"
	MockServiceModeDockerfile = "dockerfile"

	MockServiceCORSResqui  = "resqui"
	MockServiceCORSService = "service"

	MockServiceNetworkNone      = "none"
	MockServiceNetworkInternet  = "internet"
	MockServiceBuildNetworkAuto = "auto"
)

// BuildNeedsInternet diz se a construção deste serviço roda com internet:
// "internet" e "none" são a escolha escrita; no automático, tem internet o
// modo dockerfile (o Dockerfile é da pessoa, e instalar é o que ele costuma
// fazer) e a predefinição com um manifesto de dependências entre os
// arquivos. Sem construção (imagem pronta, predefinição sem manifesto) a
// resposta não importa, e é false.
func (s MockService) BuildNeedsInternet() bool {
	switch s.BuildNetwork {
	case MockServiceNetworkInternet:
		return true
	case MockServiceNetworkNone:
		return false
	}
	switch s.Mode {
	case MockServiceModeDockerfile:
		return true
	case MockServiceModePreset:
		for _, manifest := range ServicePresetManifests(s.Preset) {
			for _, f := range s.Files {
				if f.Path == manifest {
					return true
				}
			}
		}
	}
	return false
}

// Predefinições conhecidas; os detalhes (imagem, comando, exemplo) vivem em
// internal/adapter/outbound/containerservice.
const (
	ServicePresetNode   = "node"
	ServicePresetPython = "python"
	ServicePresetBun    = "bun"
	ServicePresetPHP    = "php"
	ServicePresetGo     = "go"
)

// ServicePresetIDs devolve as predefinições conhecidas, na ordem da tela.
// Função, e não variável: uma lista exportada poderia ser mudada por quem a
// lê.
func ServicePresetIDs() []string {
	return []string{ServicePresetNode, ServicePresetPython, ServicePresetBun, ServicePresetPHP, ServicePresetGo}
}

// Limites do serviço (4 serviços de 8 MiB cabem com folga no limite de importação).
const (
	MaxServicesPerCollection = 4
	MaxServiceFiles          = 500
	MaxServiceFileBytes      = 1 << 20
	MaxServiceBytes          = 8 << 20
	MaxServiceEnv            = 64
	MaxServiceEnvValueBytes  = 8 << 10
	MaxServiceArgs           = 64
	MaxServiceArgsBytes      = 4 << 10
	MaxServiceNameBytes      = 48
	MaxServiceImageBytes     = 255
	MaxServicePrefixBytes    = 128
	MaxServiceWorkdirBytes   = 256
	MaxServiceFilePathBytes  = 256
	MaxServiceEnvNameBytes   = 128
	MaxServiceAITargets      = 20
	MaxServiceAITargetBytes  = 64

	MinServiceMemoryMiB       = 128
	MaxServiceMemoryMiB       = 4096
	MinServiceCPUs            = 0.25
	MaxServiceCPUs            = 4
	MinServiceReadyTimeoutSec = 1
	MaxServiceReadyTimeoutSec = 300
)

// Valores padrão aplicados por Sanitized.
const (
	DefaultServiceWorkdir         = "/app"
	DefaultServiceMemoryMiB       = 512
	DefaultServiceCPUs            = 1
	DefaultServiceReadyTimeoutSec = 30
	DefaultServiceDockerfile      = "Dockerfile"
	DefaultServicePathPrefix      = "/"
)

// As formas que a validação do serviço confere.
var (
	// serviceNamePattern é o alfabeto do nome: minúsculas, dígitos e hífen, sem
	// começar por hífen.
	serviceNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	// serviceImagePattern é a forma da referência de uma imagem; começa por
	// letra ou número (ver ValidateServiceImageRef).
	serviceImagePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]*$`)
	// prefixSegmentPattern é o alfabeto de um segmento do prefixo de caminho.
	prefixSegmentPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)
	// envVarNamePattern é a forma do nome de uma variável de ambiente.
	envVarNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
	// serviceUserPattern é a forma do usuário do servidor: uid ou uid:gid.
	serviceUserPattern = regexp.MustCompile(`^\d{1,10}(:\d{1,10})?$`)
	// goModRequirePattern acha um require num go.mod: é o que diz se a
	// predefinição do Go tem dependência a baixar (NeedsBuild).
	goModRequirePattern = regexp.MustCompile(`(?m)^\s*require[\s(]`)
)

// ServicePresetManifests são os arquivos de dependências de uma predefinição,
// na raiz da pasta de trabalho: o primeiro é o que pede a construção; os
// outros (as travas de versão) entram junto quando existem. Mora aqui, e não
// só nos dados da predefinição, porque o padrão de BuildNetwork depende dele.
func ServicePresetManifests(preset string) []string {
	switch preset {
	case ServicePresetNode:
		return []string{"package.json", "package-lock.json"}
	case ServicePresetBun:
		return []string{"package.json", "bun.lock"}
	case ServicePresetPython:
		return []string{"requirements.txt"}
	case ServicePresetGo:
		return []string{"go.mod", "go.sum"}
	}
	// PHP não tem gerenciador na imagem oficial: quem precisa do composer
	// usa um Dockerfile.
	return nil
}

// NeedsBuild diz se o serviço passa por uma construção antes de subir: no
// modo dockerfile, sempre; no preset, quando o manifesto principal da
// predefinição está entre os arquivos — e, no Go, só se o go.mod tem require:
// sem dependência não há o que baixar, e a construção só custaria tempo.
func (s MockService) NeedsBuild() bool {
	switch s.Mode {
	case MockServiceModeDockerfile:
		return true
	case MockServiceModePreset:
		manifests := ServicePresetManifests(s.Preset)
		if len(manifests) == 0 {
			return false
		}
		for _, f := range s.Files {
			if f.Path != manifests[0] {
				continue
			}
			if s.Preset == ServicePresetGo {
				return goModRequirePattern.MatchString(f.Content)
			}
			return true
		}
	}
	return false
}
