package oci

import (
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
)

// Failure representa um erro classificado na preparação do motor ou na execução
// de um contêiner. Reason usa mock.MockIsolationReason* e Detail carrega o
// dado cru sanitizado (host remoto, arquitetura ou primeira linha do stderr).
type Failure struct {
	Reason string
	Detail string
	Engine string
	CLI    string
	cause  error
}

func (f *Failure) Error() string { return f.cause.Error() }

func (f *Failure) Unwrap() error { return f.cause }

// Permanent indica se a falha decorre da configuração da máquina (CLI ausente,
// daemon parado, permissão, endpoint remoto, SO não Linux) em vez de lentidão
// ou recusa pontual do contêiner.
func (f *Failure) Permanent() bool {
	switch f.Reason {
	case mock.MockIsolationReasonEngineSlow, mock.MockIsolationReasonEngineError:
		return false
	}
	return true
}

// NewFailure cria uma Failure classificada (mock.MockIsolationReason*) com o
// motor (mock.MockEngine*) e o detalhe sanitizado.
func NewFailure(reason, engine, detail string) *Failure {
	detail = mock.MockIsolationDetail(detail)
	name := EngineDisplayName(engine)
	var cause error
	switch reason {
	case mock.MockIsolationReasonNoEngine:
		cause = i18n.New("o Docker e o Podman não foram encontrados neste computador")
	case mock.MockIsolationReasonEngineDown:
		cause = i18n.Errorf("o %s não está rodando", name)
	case mock.MockIsolationReasonPermission:
		cause = i18n.Errorf("o seu usuário não tem permissão para usar o %s", name)
	case mock.MockIsolationReasonRemote:
		cause = i18n.Errorf("o %s aponta para outra máquina (%s)", name, detail)
	case mock.MockIsolationReasonOS:
		cause = i18n.Errorf("o %s está no modo de contêineres Windows", name)
	case mock.MockIsolationReasonEngineSlow:
		cause = i18n.Errorf("o %s não respondeu a tempo", name)
	default:
		reason = mock.MockIsolationReasonEngineError
		cause = i18n.Errorf("o %s recusou o contêiner (%s)", name, detail)
	}
	return &Failure{Reason: reason, Detail: detail, Engine: engine, cause: cause}
}

// EngineDisplayName é o nome que a pessoa conhece ("Docker", "Podman"): na tela o
// motor aparece pelo nome do produto, nunca como "motor". Sem motor
// conhecido, "Docker", o que o Resqui procura primeiro.
func EngineDisplayName(engine string) string {
	if engine == mock.MockEnginePodman {
		return "Podman"
	}
	return "Docker"
}
