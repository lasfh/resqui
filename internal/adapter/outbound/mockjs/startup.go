package mockjs

import (
	"context"
	"errors"
	"os/exec"
)

// Este arquivo gerencia a subida do trabalhador local (`resqui mock-worker`)
// e o estado do sandbox do sistema (Seatbelt no macOS), mantendo a regra
// "provado não degrada": depois de um trabalhador subir sob o Seatbelt, uma
// falha sob ele não rebaixa a sessão para execução sem perfil.

// Estados da camada do sistema (o Seatbelt no macOS) num Supervisor.
const (
	// isolationUnknown: nenhum trabalhador subiu ainda sob ela.
	isolationUnknown = iota
	// isolationActive: um trabalhador já subiu sob ela neste processo. Daqui
	// em diante, nenhum sobe sem ela.
	isolationActive
	// isolationUnavailable: a subida sob ela falhou e a sem ela deu
	// certo, antes de ela funcionar uma vez; os trabalhadores sobem sem ela
	// até o Resqui reiniciar.
	isolationUnavailable
)

// subir sobe um trabalhador no processo local à parte: sob o Seatbelt quando
// a plataforma o tem; sem ele, com aviso no log, só se ele nunca funcionou
// neste processo e a subida sem ele dá certo. O trabalhador de outra versão
// falha fechado, sem segunda tentativa.
func (s *Supervisor) spawn() (*process, error) {
	lp := &s.procLauncher
	if err := s.exe.verify(); err != nil {
		// Os trabalhadores que já estão no ar continuam: são do binário
		// certo. Só não sobe nenhum novo.
		if s.warnedReplace.CompareAndSwap(false, true) {
			s.cfg.Log.Warn("o executável do Resqui mudou com ele no ar: nenhum trabalhador de mock novo sobe até reiniciar", "error", err)
		}
		return nil, err
	}
	if !lp.withSystemLayer() {
		base, err := lp.workerCommand()
		if err != nil {
			return nil, err
		}
		return s.spawnCommand(base)
	}
	wrapped, err := lp.workerCommand()
	if err == nil {
		var p *process
		if p, err = startWithLauncher(lp, wrapped, "", s.cfg.Version, lp.handshakeTimeout()); err == nil {
			p.sandbox = true
			if s.isolation.CompareAndSwap(isolationUnknown, isolationActive) {
				s.cfg.Log.Info("trabalhadores de mock sob o sandbox do sistema (Seatbelt)")
			}
			return s.trackProcess(p)
		}
	}
	if errors.Is(err, errWrongVersion) || s.isolation.Load() == isolationActive {
		return nil, err
	}
	without, errWithout := s.workerCommand()
	if errWithout != nil {
		return nil, errWithout
	}
	prepareCommand(without)
	p, errWithout := startWithLauncher(lp, without, "", s.cfg.Version, lp.handshakeTimeout())
	if errWithout != nil {
		// Sem o perfil também não sobe: o problema é o binário ou o sistema,
		// e não o Seatbelt — a próxima subida tenta de novo com ele.
		return nil, errWithout
	}
	if s.isolation.CompareAndSwap(isolationUnknown, isolationUnavailable) {
		s.cfg.Log.Warn("sandbox do sistema indisponível: os trabalhadores de mock sobem sem ele", "error", err)
	} else if s.isolation.Load() == isolationActive {
		// Outra subida provou o Seatbelt enquanto esta tentava sem ele.
		p.shutdown()
		return nil, err
	}
	return s.trackProcess(p)
}

// spawnCommand sobe cmd como está, sem a camada do sistema.
func (s *Supervisor) spawnCommand(cmd *exec.Cmd) (*process, error) {
	prepareCommand(cmd)
	lp := &s.procLauncher
	p, err := startWithLauncher(lp, cmd, "", s.cfg.Version, lp.handshakeTimeout())
	if err != nil {
		return nil, err
	}
	return s.trackProcess(p)
}

// comando monta o comando de um trabalhador no processo: o de
// Config.Command ou o próprio executável do Resqui no subcomando do
// trabalhador — no caminho resolvido quando o supervisor nasceu
// (executavel), e não no de agora: o trabalhador tem de ser o mesmo binário
// do pai.
func (s *Supervisor) workerCommand() (*exec.Cmd, error) {
	if s.cfg.Command != nil {
		return s.cfg.Command(), nil
	}
	if s.exe.err != nil {
		return nil, s.exe.err
	}
	return exec.Command(s.exe.path, WorkerCommand), nil
}

// Isolation diz o isolamento em vigor nos trabalhadores (domain/mock.MockSandbox*):
// "seatbelt", "unavailable" ou "process"; vazio no macOS antes de o primeiro
// trabalhador subir.
func (s *Supervisor) Isolation() string {
	return s.procLauncher.sandbox()
}

// Reconfigure encerra todos os trabalhadores e conexões abertas (1012), sem
// fechar o supervisor. O estado dos mocks volta ao inicial.
func (s *Supervisor) Reconfigure() {
	s.stopAll(1012, "o código do mock mudou")
}

// prepareWorker é um gancho vazio antes do aperto de mão.
func prepareWorker(_ context.Context) {}
