package containerservice

import (
	"context"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Status diz o estado do serviço agora.
func (m *Manager) Status(serviceID string) service.ServiceStatus {
	u := m.unit(serviceID, "")
	ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
	defer cancel()
	u.refreshIdle(ctx)
	st := u.status()
	if st.State == "" {
		st = service.ServiceStatus{ServiceID: serviceID, State: service.ServiceStateStopped, Since: m.now()}
	}
	return st
}

// Saved avisa que o serviço foi criado ou salvo pela tela: no ar, reinicia só
// se algo que roda mudou; parado, sobe na hora se pode.
func (m *Manager) Saved(ctx context.Context, svc service.MockService) {
	u := m.unit(svc.ID, svc.CollectionID)
	// Marca starting antes de agendar para que requisições simultâneas
	// aguardem o contêiner novo em vez de discar o antigo.
	u.mu.Lock()
	if u.st.State == service.ServiceStateReady && u.fingerprint != runtimeFingerprint(svc) {
		u.markStarting()
	}
	u.mu.Unlock()
	u.schedule(true, func(ctx context.Context) {
		current, col, err := m.loadService(ctx, u.id)
		if err != nil {
			return
		}
		idle, info, allowed := m.idleStatus(current, col)
		u.setInfo(current.CollectionID, info)
		if !allowed {
			u.stopAll()
			u.setStatus(idle)
			return
		}
		u.mu.Lock()
		rs := u.exec
		same := isStartingOrUp(u.st.State) && rs != nil && u.fingerprint == runtimeFingerprint(current)
		if same && u.st.State == service.ServiceStateStarting && rs.ready {
			// O starting de cima era de uma mudança que o banco já não tem.
			u.setStatusLocked(service.ServiceStatus{State: service.ServiceStateReady, ReadyMs: u.st.ReadyMs})
		}
		// Se o contêiner atual ainda esperava a porta abrir, este schedule
		// cancelou a espera; sem mudança, retoma sobre o mesmo contêiner e prazo.
		resume := same && !rs.ready
		u.mu.Unlock()
		if resume {
			u.waitReady(ctx, rs)
			return
		}
		if same {
			return
		}
		u.startUp(ctx)
	})
}

// Approve sobe o serviço recém-aprovado, se a porta está ligada (a API já
// gravou aprovado e ligado).
func (m *Manager) Approve(ctx context.Context, serviceID string) error {
	return m.startService(ctx, serviceID, false, false)
}

// Start sobe o serviço agora (a API já o ligou). Com a porta do mock
// desligada, não é erro: fica stopped/port-off e sobe quando a porta ligar.
// Devolve *mockserver.ServiceError (409) quando não pode subir (não aprovado,
// coleção de agente ou desligado).
func (m *Manager) Start(ctx context.Context, serviceID string) error {
	return m.startService(ctx, serviceID, false, true)
}

// Restart recria o contêiner do serviço.
func (m *Manager) Restart(ctx context.Context, serviceID string) error {
	return m.startService(ctx, serviceID, true, true)
}

// startService é o Start, o Restart e o Approve: confere, do banco e da porta, que
// o serviço pode subir; marca starting na hora (a resposta da API já diz
// isso) e agenda a subida.
func (m *Manager) startService(ctx context.Context, serviceID string, recreate, reject bool) error {
	svc, col, err := m.loadService(ctx, serviceID)
	if err != nil {
		return err
	}
	u := m.unit(serviceID, svc.CollectionID)
	idle, info, allowed := m.idleStatus(svc, col)
	u.setInfo(svc.CollectionID, info)
	if !allowed {
		if waitsForPort(idle) {
			// O Restart de quem estava no ar com a porta já desligada (a
			// porta caiu sem o OnPortStopped) também não deixa nada no ar.
			if !isIdle(u.status().State) {
				u.schedule(true, func(context.Context) {
					u.stopAll()
					u.setStatus(idle)
				})
				return nil
			}
			u.setStatusIfIdle(idle)
			return nil
		}
		u.setStatusIfIdle(idle)
		if reject {
			return conflictError(idle, info)
		}
		return nil
	}
	u.mu.Lock()
	// Só Restart recria um serviço no ar ou subindo, exceto quando há uma
	// parada pendente da porta recém-desligada.
	if isStartingOrUp(u.st.State) && !recreate && !u.stopping {
		u.mu.Unlock()
		return nil
	}
	u.markStarting()
	u.mu.Unlock()
	u.schedule(true, u.startUp)
	return nil
}

// Stop para o serviço (a API já o desligou) e espera os contêineres saírem,
// até o fim de ctx.
func (m *Manager) Stop(ctx context.Context, serviceID string) error {
	u := m.unit(serviceID, "")
	m.cancelPullFor(serviceID)
	done := u.schedule(true, func(ctx context.Context) {
		u.stopAll()
		if svc, col, err := m.loadService(ctx, serviceID); err == nil {
			idle, info, _ := m.idleStatus(svc, col)
			u.setInfo(svc.CollectionID, info)
			u.setStatus(idle)
			return
		}
		u.setStatus(service.ServiceStatus{State: service.ServiceStateStopped})
	})
	select {
	case <-done:
	case <-ctx.Done():
	}
	return nil
}

// Delete para o serviço e apaga as imagens construídas dele; a linha no
// banco é de quem chama (e vem depois, para o gerente ainda poder lê-la).
func (m *Manager) Delete(ctx context.Context, serviceID string) error {
	m.markDeleted(serviceID)
	u := m.existing(serviceID)
	m.cancelPullFor(serviceID)
	if u != nil {
		done := u.schedule(true, func(context.Context) { u.stopAll() })
		select {
		case <-done:
		case <-ctx.Done():
		}
		m.forget(u)
	}
	m.cleanDeletedImages(serviceID)
	return nil
}

// OnPortStarted avisa que a porta do mock da coleção ligou. Pela tela, os
// serviços ligados sobem na hora (inclusive os que saíram ou falharam); pelo
// MCP e na abertura do Resqui, ficam dormindo até o primeiro pedido.
func (m *Manager) OnPortStarted(collectionID string, fromUI bool) {
	list, err := m.c.Store.ListServices(m.ctx, collectionID, false)
	if err != nil {
		m.c.Log.Warn("não foi possível ler os serviços da coleção", "collection", collectionID, "error", err)
		return
	}
	for _, svc := range list {
		u := m.unit(svc.ID, collectionID)
		u.mu.Lock()
		running := isStartingOrUp(u.st.State) && !u.stopping
		u.mu.Unlock()
		if running {
			continue
		}
		if fromUI && svc.Enabled {
			// Passa por startService para marcar starting na hora e evitar que pedidos
			// no meio-tempo ainda vejam stopped/port-off.
			_ = m.startService(m.ctx, svc.ID, false, false)
			continue
		}
		u.schedule(false, func(ctx context.Context) {
			if isStartingOrUp(u.status().State) {
				return
			}
			current, col, err := m.loadService(ctx, u.id)
			if err != nil {
				return
			}
			idle, info, _ := m.idleStatus(current, col)
			u.setInfo(current.CollectionID, info)
			u.stopAll()
			u.setStatus(idle)
		})
	}
}

// OnPortStopped para os serviços da coleção: sem porta, não há por onde
// chegar a eles.
func (m *Manager) OnPortStopped(collectionID string) {
	for _, u := range m.forCollection(collectionID) {
		// Marca stopping já para que um religar rápido da porta não veja o
		// ready anterior e ignore a subida antes de a parada rodar.
		u.mu.Lock()
		u.stopping = true
		u.mu.Unlock()
		// Atualiza o estado já (o PUT do mock responde antes de os contêineres
		// saírem). Confere u.stopping sob a trava porque uma subida mais nova o
		// zera em markStarting.
		if svc, col, err := m.loadService(m.ctx, u.id); err == nil {
			idle, info, _ := m.idleStatusWithPort(svc, col, false)
			u.setInfo(svc.CollectionID, info)
			u.mu.Lock()
			if u.stopping {
				u.setStatusLocked(idle)
			}
			u.mu.Unlock()
		}
		u.schedule(true, func(ctx context.Context) {
			u.stopAll()
			u.mu.Lock()
			replaced := ctx.Err() != nil && !u.stopping
			u.mu.Unlock()
			if replaced {
				return
			}
			// Relê com m.ctx e o estado atual da porta: o MCP pode tê-la
			// religado sem cancelar esta tarefa, e o ctx dela pode ter caído.
			// Limpa u.stopping junto com o novo estado sob a mesma trava.
			idle := service.ServiceStatus{State: service.ServiceStateStopped}
			if svc, col, err := m.loadService(m.ctx, u.id); err == nil {
				var info messageInfo
				idle, info, _ = m.idleStatus(svc, col)
				u.setInfo(svc.CollectionID, info)
			}
			u.mu.Lock()
			u.setStatusLocked(idle)
			u.stopping = false
			u.mu.Unlock()
		})
	}
}

// forCollection são as unidades da coleção: as que a sessão conhece e as do
// banco.
func (m *Manager) forCollection(collectionID string) []*unit {
	if list, err := m.c.Store.ListServices(m.ctx, collectionID, false); err == nil {
		for _, svc := range list {
			m.unit(svc.ID, collectionID)
		}
	}
	return m.forKnownCollection(collectionID)
}

// RemoveCollection para os serviços da coleção apagada e limpa as imagens
// deles. A coleção já saiu do banco: os contêineres que valem são os que
// esta sessão subiu; as imagens, as deste banco cujo serviço sumiu — também
// as dos serviços que esta sessão nem chegou a ver.
func (m *Manager) RemoveCollection(collectionID string) {
	var deleted []string
	units := m.forKnownCollection(collectionID)
	for _, u := range units {
		deleted = append(deleted, u.id)
	}
	m.markDeleted(deleted...)
	for _, u := range units {
		m.cancelPullFor(u.id)
		done := u.schedule(true, func(context.Context) { u.stopAll() })
		<-done
		m.forget(u)
	}
	m.cleanDeletedImages(deleted...)
}

// Presets devolve as predefinições (node, python, bun, php, go).
func (m *Manager) Presets() []service.ServicePreset { return presets() }

// Subscribe assina o console e os estados do serviço: devolve o estado atual,
// o backlog com Seq > after, quantas linhas o anel descartou, reset (quando
// after é maior que o último Seq desta sessão) e o canal de eventos
// (service.ServiceStatus ou service.ServiceLogLine). Linhas do Resqui saem em
// locale (vazio usa Config.Locale); um estado que não cabe na fila fecha o canal.
func (m *Manager) Subscribe(serviceID string, after uint64, locale i18n.Locale) (status service.ServiceStatus, backlog []service.ServiceLogLine, dropped uint64, reset bool, ch <-chan service.ServiceEvent, cancel func()) {
	u := m.unit(serviceID, "")
	ctx, cancelCtx := context.WithTimeout(m.ctx, 5*time.Second)
	u.refreshIdle(ctx)
	cancelCtx()
	// Sob a trava da unidade: nenhuma mudança de estado cai entre o estado
	// devolvido e o canal.
	if locale == "" {
		locale = m.locale
	}
	u.mu.Lock()
	status = u.st
	backlog, dropped, reset, sub := u.console.subscribe(after, locale)
	u.mu.Unlock()
	if status.State == "" {
		status = service.ServiceStatus{ServiceID: serviceID, State: service.ServiceStateStopped, Since: m.now()}
	}
	return status, backlog, dropped, reset, sub.ch, func() { u.console.unsubscribe(sub) }
}
