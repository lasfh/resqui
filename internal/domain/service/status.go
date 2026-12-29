package service

import "time"

const (
	ServiceStateStopped = "stopped"
	// ServiceStateSleeping sobe sob demanda no primeiro pedido ou ao abrir a aba.
	ServiceStateSleeping      = "sleeping"
	ServiceStateNeedsApproval = "needs-approval"
	ServiceStateUntrusted     = "untrusted"
	ServiceStateNoEngine      = "no-engine"
	ServiceStateNeedsImage    = "needs-image"
	ServiceStatePulling       = "pulling"
	ServiceStateBuilding      = "building"
	ServiceStateStarting      = "starting"
	ServiceStateReady         = "ready"
	ServiceStateExited        = "exited"
	ServiceStateFailed        = "failed"
	ServiceStateLimit         = "limit"
)

// ServiceStates devolve os estados, na ordem em que a tela os explica.
func ServiceStates() []string {
	return []string{
		ServiceStateStopped, ServiceStateSleeping, ServiceStateNeedsApproval, ServiceStateUntrusted,
		ServiceStateNoEngine, ServiceStateNeedsImage, ServiceStatePulling, ServiceStateBuilding,
		ServiceStateStarting, ServiceStateReady, ServiceStateExited, ServiceStateFailed, ServiceStateLimit,
	}
}

// Motivos de um estado (ServiceStatus.Reason). No estado no-engine o motivo é
// um MockIsolationReason*, o mesmo dos mocks com código.
const (
	// ServiceReasonExit: o servidor saiu com o código em ExitCode.
	ServiceReasonExit = "exit"
	// ServiceReasonMemory: saída 137 sem o Resqui ter parado — o limite de
	// memória ou alguém de fora (os dois dão o mesmo código).
	ServiceReasonMemory = "memory"
	// ServiceReasonNotListening: o servidor não abriu a porta no prazo.
	ServiceReasonNotListening = "not-listening"
	// ServiceReasonEngineRefused: o motor recusou create, cp ou start.
	ServiceReasonEngineRefused = "engine-refused"
	// ServiceReasonBuild: a construção falhou (o passo em Detail).
	ServiceReasonBuild = "build"
	// ServiceReasonNoBuildx: o motor não tem o BuildKit (buildx).
	ServiceReasonNoBuildx = "no-buildx"
	// ServiceReasonPullAuth: o registro pediu login.
	ServiceReasonPullAuth = "pull-auth"
	// ServiceReasonPullLimit: o registro limitou os downloads anônimos.
	ServiceReasonPullLimit = "pull-limit"
	// ServiceReasonPullNotFound: a imagem não existe no registro (ou é
	// privada).
	ServiceReasonPullNotFound = "pull-not-found"
	// ServiceReasonPull: o download falhou por outro motivo.
	ServiceReasonPull = "pull"
	// ServiceReasonPortOff: o serviço está ligado, mas o mock da coleção
	// não; ele sobe quando a porta ligar. Acompanha o estado stopped, e é o
	// que separa "Desligado." de "Ligue o mock da coleção para o serviço
	// subir.".
	ServiceReasonPortOff = "port-off"
)

// ServiceStatus é o estado de um serviço agora. Só em memória, nunca no
// banco: depende do motor e dos contêineres desta sessão.
type ServiceStatus struct {
	ServiceID string `json:"serviceId"`
	State     string `json:"state"` // ServiceState*
	// Reason é um ServiceReason* ou, no no-engine, um MockIsolationReason*.
	Reason string `json:"reason,omitempty"`
	// Detail é o dado cru do motivo, limpo como o de MockIsolationStatus
	// (MockIsolationDetail).
	Detail   string `json:"detail,omitempty"`
	ExitCode *int   `json:"exitCode,omitempty"`
	// Image é a imagem que precisa baixar, no needs-image.
	Image string `json:"image,omitempty"`
	// Emulated diz que a imagem é de outra arquitetura e roda emulada.
	Emulated bool `json:"emulated,omitempty"`
	// ReadyMs é o tempo da ordem de subir até pronto.
	ReadyMs int64 `json:"readyMs,omitempty"`
	// Engine é o motor (MockEngine*).
	Engine string    `json:"engine,omitempty"`
	Since  time.Time `json:"since"`
}

// Fontes de uma linha do console do serviço (ServiceLogLine.Src).
const (
	// ServiceLogStdout é a saída padrão do servidor.
	ServiceLogStdout = "stdout"
	// ServiceLogStderr é a saída de erro do servidor.
	ServiceLogStderr = "stderr"
	// ServiceLogResqui são os passos do Resqui: estados, download e
	// construção.
	ServiceLogResqui = "resqui"
	// ServiceLogRequest é uma linha por pedido encaminhado: método, caminho,
	// status, duração e bytes.
	ServiceLogRequest = "request"
)

// ServiceLogLine é uma linha do console do serviço. Fica só em memória: nunca
// vai ao disco, à exportação nem ao MCP — a saída de um servidor pode ter
// segredo.
type ServiceLogLine struct {
	// Seq é monótono por serviço: é o after de quem reconecta ao console.
	Seq  uint64    `json:"seq"`
	T    time.Time `json:"t"`
	Src  string    `json:"src"` // ServiceLog*
	Text string    `json:"text"`
}

// ServicePreset descreve uma predefinição inicial (dados em internal/adapter/outbound/containerservice).
type ServicePreset struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Image string `json:"image"`
	// ImageSizeMB é o tamanho aproximado da imagem comprimida, para o botão
	// de baixar dizer quanto vem.
	ImageSizeMB int          `json:"imageSizeMB"`
	Command     []string     `json:"command,omitempty"`
	Port        int          `json:"port"`
	Env         []ServiceEnv `json:"env,omitempty"`
	MemoryMiB   int          `json:"memoryMiB"`
	// Manifests são os arquivos de dependências (ServicePresetManifests).
	Manifests []string `json:"manifests,omitempty"`
	// Install é o comando de instalação na construção.
	Install []string `json:"install,omitempty"`
	// Files é o exemplo.
	Files []ServiceFile `json:"files,omitempty"`
	// ReadyTimeoutSec é o prazo padrão da predefinição: o Go compila na
	// partida com 1 CPU e precisa de mais que os outros.
	ReadyTimeoutSec int `json:"readyTimeoutSec"`
}

// ServiceImageInfo é o que o motor diz de uma imagem local (image inspect).
type ServiceImageInfo struct {
	Present bool   `json:"present"`
	ID      string `json:"id,omitempty"`
	Os      string `json:"os,omitempty"`
	Arch    string `json:"arch,omitempty"`
	// Emulated diz que a arquitetura da imagem não é a do motor.
	Emulated     bool     `json:"emulated,omitempty"`
	Entrypoint   []string `json:"entrypoint,omitempty"`
	Cmd          []string `json:"cmd,omitempty"`
	ExposedPorts []int    `json:"exposedPorts,omitempty"`
	User         string   `json:"user,omitempty"`
	Workdir      string   `json:"workdir,omitempty"`
	Size         int64    `json:"size,omitempty"`
}

// ServiceEvent é um evento tipado emitido por uma assinatura de serviço,
// carregando uma mudança de estado de ciclo de vida ou uma linha do console.
type ServiceEvent struct {
	Status *ServiceStatus
	Log    *ServiceLogLine
}
