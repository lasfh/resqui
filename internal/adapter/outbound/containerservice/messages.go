package containerservice

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/adapter/outbound/oci"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Frases dos estados usadas no 503 da porta, no console e no 409 das ações.
// Valores em ServiceStatus.Detail:
//   - limit: "<MiB em uso>/<limite>" (ou vazio no teto de maxRunningServices);
//   - building: manifesto principal no modo preset (vazio no dockerfile);
//   - build: passo que falhou ("[3/4] RUN npm ci");
//   - engine-refused e pull: primeira linha do erro.

// messageInfo são os dados do serviço que as frases citam e que não estão no
// estado.
type messageInfo struct {
	name         string
	port         int
	readyTimeout int // ReadyTimeoutSec
	memoryMiB    int // MemoryMiB
	// presetImage e sizeMB são os da predefinição: o tamanho só
	// é conhecido quando a imagem que falta é a dela.
	presetImage string
	sizeMB      int
}

// infoFor tira de svc os dados das frases.
func infoFor(svc service.MockService) messageInfo {
	i := messageInfo{name: svc.Name, port: svc.Port, readyTimeout: svc.ReadyTimeoutSec, memoryMiB: svc.MemoryMiB}
	if p, ok := preset(svc.Preset); ok {
		i.presetImage, i.sizeMB = p.Image, p.ImageSizeMB
	}
	return i
}

// statusMessage é a frase do estado st no idioma l.
func statusMessage(st service.ServiceStatus, i messageInfo, l i18n.Locale) string {
	switch st.State {
	case service.ServiceStateStopped:
		// O motivo, e não os dados do serviço: o estado é o que a API, a tela
		// e o console veem, e a frase tem de dizer o mesmo que ele.
		if st.Reason == service.ServiceReasonPortOff {
			return i18n.T(l, "Ligue o servidor mock para usar o serviço.")
		}
		return i18n.T(l, "Desligado.")
	case service.ServiceStateSleeping:
		return i18n.T(l, "Sobe na primeira requisição.")
	case service.ServiceStateNeedsApproval:
		return i18n.T(l, "Veio de um arquivo importado. Confira o que ele roda antes de ligar.")
	case service.ServiceStateUntrusted:
		return i18n.T(l, "Coleção criada por um agente. Os serviços só rodam depois que você confiar nela.")
	case service.ServiceStateNoEngine:
		return i18n.T(l, "Os serviços não sobem: %v. Os mocks fixos e em JavaScript continuam funcionando.",
			oci.NewFailure(st.Reason, st.Engine, st.Detail))
	case service.ServiceStateNeedsImage:
		return imageMessage(st, i, l)
	case service.ServiceStatePulling:
		return i18n.T(l, "Baixando %s…", st.Image)
	case service.ServiceStateBuilding:
		if st.Detail == "" {
			return i18n.T(l, "Construindo o Dockerfile…")
		}
		return i18n.T(l, "Instalando dependências (%s)…", st.Detail)
	case service.ServiceStateStarting:
		return i18n.T(l, "Iniciando… esperando a porta %d.", i.port)
	case service.ServiceStateReady:
		return i18n.T(l, "No ar — porta %d dentro do contêiner (pronto em %s).", i.port, shortDuration(st.ReadyMs))
	case service.ServiceStateExited:
		if st.Reason == service.ServiceReasonMemory {
			return i18n.T(l, "O servidor foi encerrado: passou do limite de memória (%d MiB) ou foi parado de fora.", i.memoryMiB)
		}
		code := -1
		if st.ExitCode != nil {
			code = *st.ExitCode
		}
		return i18n.T(l, "O servidor saiu com o código %d. Veja o console.", code)
	case service.ServiceStateFailed:
		return failureMessage(st, i, l)
	case service.ServiceStateLimit:
		usedStr, limitStr, ok := strings.Cut(st.Detail, "/")
		used, e1 := strconv.Atoi(usedStr)
		limit, e2 := strconv.Atoi(limitStr)
		if !ok || e1 != nil || e2 != nil {
			return i18n.T(l, "Já há %d serviços no ar.", maxRunningServices)
		}
		return i18n.T(l, "Já há serviços usando %d MiB; o limite deste computador é %d MiB (40%% da memória do %s). Pare outro serviço ou diminua a memória.", used, limit, oci.EngineDisplayName(st.Engine))
	}
	return st.State
}

// imageMessage é a do needs-image: a imagem que falta, ou o porquê de o
// download não ter dado certo.
func imageMessage(st service.ServiceStatus, i messageInfo, l i18n.Locale) string {
	switch st.Reason {
	case service.ServiceReasonPullAuth:
		return i18n.T(l, "O registro pediu login. O Resqui baixa só imagens públicas: rode `%s pull %s` no seu terminal e volte.", engineCLI(st.Engine), st.Image)
	case service.ServiceReasonPullLimit:
		return i18n.T(l, "O Docker Hub limitou os downloads anônimos deste endereço (100 a cada 6 horas). Tente mais tarde ou baixe no terminal com login.")
	case service.ServiceReasonPullNotFound:
		return i18n.T(l, "A imagem %s não existe no registro (ou é privada).", st.Image)
	case service.ServiceReasonPull:
		return i18n.T(l, "O download da imagem %s falhou: %s.", st.Image, st.Detail)
	}
	if st.Image == i.presetImage && i.sizeMB > 0 {
		return i18n.T(l, "A imagem %s não está neste computador. Baixe-a (≈ %d MB) para o serviço subir.", st.Image, i.sizeMB)
	}
	return i18n.T(l, "A imagem %s não está neste computador. Baixe-a para o serviço subir (o tamanho aparece depois de baixar).", st.Image)
}

// engineCLI devolve o nome do CLI do motor para instruções exibidas à pessoa.
func engineCLI(eng string) string {
	if eng == dommock.MockEnginePodman {
		return "podman"
	}
	return "docker"
}

// failureMessage é a do failed, pelo motivo.
func failureMessage(st service.ServiceStatus, i messageInfo, l i18n.Locale) string {
	switch st.Reason {
	case service.ServiceReasonNotListening:
		// Com publicação de porta (-p 127.0.0.1::<PORT>), um servidor preso
		// só a 127.0.0.1 ou ::1 dentro do contêiner nunca recebe tráfego vindo
		// do proxy do motor.
		return i18n.T(l, "O servidor não abriu a porta %d em %d s. Ele precisa escutar em 0.0.0.0 (e não só em 127.0.0.1 ou ::1), na porta da variável PORT.", i.port, i.readyTimeout)
	case service.ServiceReasonBuild:
		if st.Detail == "" {
			// O CLI falhou antes de o construtor dizer um passo.
			return i18n.T(l, "A construção falhou; veja o console.")
		}
		return i18n.T(l, "A construção falhou em %s; veja o console.", st.Detail)
	case service.ServiceReasonNoBuildx:
		return i18n.T(l, "O Docker deste computador não tem o BuildKit (buildx); atualize o Docker Desktop.")
	}
	return i18n.T(l, "O %s recusou o contêiner do serviço: %s.", oci.EngineDisplayName(st.Engine), st.Detail)
}

// shortDuration é a duração do "pronto em": milissegundos até 10 s, segundos
// depois. Sem palavra, só a unidade: serve aos três idiomas.
func shortDuration(ms int64) string {
	if ms < 10_000 {
		return strconv.FormatInt(ms, 10) + " ms"
	}
	return strconv.FormatInt(ms/1000, 10) + " s"
}

// Avisos que vão ao console quando o serviço sobe.

// emulationWarning é o da imagem de outra arquitetura.
func emulationWarning(image string, l i18n.Locale) string {
	return i18n.T(l, "Imagem %s: vai rodar emulada, mais lenta.", image)
}

// retryAfter é o Retry-After do 503 de um serviço que não está pronto:
// curto enquanto sobe; mais longo baixando, construindo e sem motor (o
// recuo global); nenhum nos estados que só a pessoa resolve.
func retryAfter(state string) time.Duration {
	switch state {
	case service.ServiceStateStarting:
		return 2 * time.Second
	case service.ServiceStatePulling, service.ServiceStateBuilding, service.ServiceStateNoEngine:
		return 5 * time.Second
	}
	return 0
}

// statusError é o 503 que a porta dá em nome do serviço que não está
// pronto: o estado vai no JSON, e o texto é a frase dele no idioma do
// pedido.
func statusError(st service.ServiceStatus, i messageInfo) *mockserver.ServiceError {
	return &mockserver.ServiceError{
		Status:     http.StatusServiceUnavailable,
		RetryAfter: retryAfter(st.State),
		State:      st.State,
		Message:    func(l i18n.Locale) string { return statusMessage(st, i, l) },
	}
}

// conflictError é a recusa de uma ação pelo estado (409 na API), com a frase
// dele.
func conflictError(st service.ServiceStatus, i messageInfo) *mockserver.ServiceError {
	e := statusError(st, i)
	e.Status, e.RetryAfter = http.StatusConflict, 0
	return e
}

// pullInProgressError recusa um segundo download simultâneo (um por vez).
func pullInProgressError(image string) *mockserver.ServiceError {
	return &mockserver.ServiceError{
		Status: http.StatusConflict,
		State:  service.ServiceStatePulling,
		Message: func(l i18n.Locale) string {
			return i18n.T(l, "já há um download de imagem em curso (%s); espere ele terminar ou cancele", image)
		},
	}
}

// serviceDeletedError é a resposta da porta ao pedido que chegou ao serviço
// apagado (a porta leu a linha antes de ela sair do banco): 404, como o
// de uma rota que não existe.
func serviceDeletedError() *mockserver.ServiceError {
	return &mockserver.ServiceError{
		Status:  http.StatusNotFound,
		State:   service.ServiceStateStopped,
		Message: func(l i18n.Locale) string { return i18n.T(l, "O serviço foi apagado.") },
	}
}

// dialError traduz a discagem TCP direta que falhou na resposta que a
// porta dá: conexão recusada (502), prazo esgotado (504) ou queda da ligação
// (502). O pedido cancelado volta como veio: o cliente desistiu, e não há a
// quem responder.
func dialError(name string, port int, err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	var e *mockserver.ServiceError
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		e = mockserver.NewConnectionRefusedError(name, port)
	case errors.Is(err, os.ErrDeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
		e = mockserver.NewConnectTimeoutError(name, dialTimeout)
	default:
		e = mockserver.NewConnectionDroppedError(name)
	}
	e.State = service.ServiceStateReady
	return e
}

// connectionsExhaustedError responde 503 imediato quando todas as vagas estão
// ocupadas, evitando que a requisição fique pendurada sem erro.
func connectionsExhaustedError(name string) *mockserver.ServiceError {
	e := mockserver.NewConnectionsExhaustedError(name, maxInFlightRequests)
	e.State = service.ServiceStateReady
	return e
}

// noEngineError é o erro de Image e LocalImages sem motor: a API o responde
// com o estado do motor, como o quadro do isolamento dos mocks com código.
type noEngineError struct{ f *oci.Failure }

func (e *noEngineError) Error() string { return e.f.Error() }
func (e *noEngineError) Unwrap() error { return e.f }

// EngineStatus é o estado do motor, no formato do isolamento.
func (e *noEngineError) EngineStatus() dommock.MockIsolationStatus {
	return dommock.MockIsolationStatus{Engine: e.f.Engine, Reason: e.f.Reason, Detail: e.f.Detail, CLI: e.f.CLI}
}
