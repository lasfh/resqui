package containerservice

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/oci"
	"github.com/lasfh/resqui/internal/domain/service"
)

// imageCleanupTimeout é o da limpeza das imagens depois de apagar um
// serviço ou uma coleção, inclusive achar o motor quando a sessão ainda não
// o achou (o prazo longo da primeira preparação cabe nele).
const imageCleanupTimeout = 2 * time.Minute

// cleanDeletedImages apaga, em segundo plano, as imagens construídas
// dos serviços apagados — e as de qualquer outro serviço deste banco que já
// não existe. Com o motor ainda não achado nesta sessão (o Resqui reaberto,
// os serviços dormindo), ele é procurado agora, com prazo: senão as imagens
// ficariam para sempre, porque nada mais as alcança depois que o serviço
// sai do banco.
func (m *Manager) cleanDeletedImages(deleted ...string) {
	if m.c.DatabaseID == "" && len(deleted) == 0 {
		// Sem o banco e sem id, não há imagem que se possa apagar com
		// certeza de que é desta instalação: nem vale procurar o motor.
		return
	}
	m.goBackground(func() {
		ctx, cancel := context.WithTimeout(m.ctx, imageCleanupTimeout)
		defer cancel()
		eng, err := m.engine(ctx)
		if err != nil {
			m.c.Log.Debug("sem motor para apagar as imagens dos serviços apagados", "error", err)
			return
		}
		if m.c.DatabaseID == "" {
			// Sem o banco, não há como saber quais imagens sem serviço são
			// desta instalação: só as dos serviços apagados agora, pelo id.
			for _, id := range deleted {
				if n := eng.cleanImages(ctx, id); n > 0 {
					m.c.Log.Info("imagens do serviço apagadas", "service", id, "count", n)
				}
			}
			return
		}
		m.cleanOrphanImages(ctx, eng, deleted...)
	})
}

// cleanOrphanImages apaga (image rm, sem -f: a imagem em uso fica) as
// imagens construídas com o rótulo do banco desta instalação cujo serviço
// não está mais no banco — ou está em deleted, que quem chama vai apagar.
// Imagens sem o rótulo do banco, ou de outro banco (outra instância no mesmo
// motor), nunca são tocadas; sem a lista dos serviços, nada é apagado.
func (m *Manager) cleanOrphanImages(ctx context.Context, eng engine, deleted ...string) int {
	if m.c.DatabaseID == "" {
		return 0
	}
	images, err := eng.serviceImages(ctx)
	if err != nil {
		m.c.Log.Debug("não foi possível listar as imagens dos serviços", "error", err)
		return 0
	}
	ids, err := m.c.Store.ServiceIDs(ctx)
	if err != nil {
		m.c.Log.Debug("não foi possível ler os serviços para limpar as imagens", "error", err)
		return 0
	}
	exists := make(map[string]bool, len(ids))
	for _, id := range ids {
		exists[id] = true
	}
	for _, id := range deleted {
		delete(exists, id)
	}
	n := 0
	for _, img := range images {
		if img.DatabaseID != m.c.DatabaseID || img.ServiceID == "" || exists[img.ServiceID] {
			continue
		}
		if eng.removeImage(ctx, imageTarget(img)) == nil {
			n++
		}
	}
	if n > 0 {
		m.c.Log.Info("imagens de serviços apagados removidas", "count", n)
	}
	return n
}

// cleanServiceImages apaga as imagens construídas do serviço que não
// estão em keep (etiqueta ou ID): as antigas, depois de uma construção
// nova. Com o banco, só as deste banco; sem ele, pelo id do serviço.
func (m *Manager) cleanServiceImages(ctx context.Context, eng engine, serviceID string, keep ...string) int {
	if m.c.DatabaseID == "" {
		return eng.cleanImages(ctx, serviceID, keep...)
	}
	images, err := eng.serviceImages(ctx)
	if err != nil {
		return 0
	}
	n := 0
	for _, img := range images {
		if img.DatabaseID != m.c.DatabaseID || img.ServiceID != serviceID || isKept(img, keep) {
			continue
		}
		if eng.removeImage(ctx, imageTarget(img)) == nil {
			n++
		}
	}
	return n
}

// imageTarget é o que vai no `image rm`: a etiqueta, quando há (pelo ID, a
// imagem com duas etiquetas é recusada), senão o ID.
func imageTarget(img oci.ServiceImage) string {
	if img.Ref != "" && !strings.Contains(img.Ref, "<none>") {
		return img.Ref
	}
	return img.ID
}

// isKept diz se a imagem é uma das de keep, pela etiqueta ou pelo ID (com
// ou sem o sha256:).
func isKept(img oci.ServiceImage, keep []string) bool {
	stripPrefix := func(s string) string { return strings.TrimPrefix(s, "sha256:") }
	for _, x := range keep {
		if x == "" {
			continue
		}
		if x == img.Ref || oci.RejectLocalhostRef(x) == oci.RejectLocalhostRef(img.Ref) || stripPrefix(x) == stripPrefix(img.ID) {
			return true
		}
	}
	return false
}

// Pull baixa a imagem anonimamente (um por vez): devolve 202 na API, envia
// progresso ao console e sobe o serviço ao concluir. Um segundo download
// simultâneo retorna 409 (*mockserver.ServiceError).
func (m *Manager) Pull(ctx context.Context, serviceID, image string) error {
	if err := service.ValidateServiceImageRef(image); err != nil {
		return err
	}
	u := m.unit(serviceID, "")
	m.dl.Lock()
	if m.dl.service != "" {
		current := m.dl.image
		m.dl.Unlock()
		return pullInProgressError(current)
	}
	pctx, cancel := context.WithCancel(m.ctx)
	m.dl.service, m.dl.image, m.dl.cancel = serviceID, image, cancel
	m.dl.Unlock()
	u.setStatus(service.ServiceStatus{State: service.ServiceStatePulling, Image: image})

	free := func() {
		cancel()
		m.dl.Lock()
		m.dl.service, m.dl.image, m.dl.cancel = "", "", nil
		m.dl.Unlock()
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		free()
		return nil
	}
	m.bg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.bg.Done()
		err := m.pull(pctx, u, image)
		canceled := pctx.Err() != nil
		free()
		switch {
		case m.ctx.Err() != nil:
			return
		case canceled:
			u.setStatusIf(service.ServiceStatePulling, service.ServiceStatus{State: service.ServiceStateNeedsImage, Image: image})
		case err != nil:
			u.setStatus(pullStatus(err, image))
		default:
			u.schedule(true, u.startUp)
		}
	}()
	return nil
}

// pull faz o download com o motor da sessão.
func (m *Manager) pull(ctx context.Context, u *unit, image string) error {
	eng, err := m.engine(ctx)
	if err != nil {
		return err
	}
	out := &lineWriter{c: u.console, src: service.ServiceLogResqui, skipEmpty: true}
	defer out.close()
	if err := eng.pull(ctx, image, out); err != nil {
		// Se o motor caiu ou perdeu permissão durante o pull, descarta o cache
		// para que a próxima ação o redescubra do zero.
		var f *oci.Failure
		if errors.As(err, &f) && f.Permanent() {
			m.forgetEngine(eng, err)
		}
		return err
	}
	return nil
}

// pullStatus é o needs-image com o motivo do download que falhou; sem
// motor, o no-engine.
func pullStatus(err error, image string) service.ServiceStatus {
	var pe *pullError
	if errors.As(err, &pe) {
		return service.ServiceStatus{State: service.ServiceStateNeedsImage, Reason: pe.reason, Image: image, Detail: pe.detail}
	}
	var f *oci.Failure
	if errors.As(err, &f) {
		return noEngineStatus(err)
	}
	return service.ServiceStatus{State: service.ServiceStateNeedsImage, Reason: service.ServiceReasonPull, Image: image, Detail: errorText(err)}
}

// setStatusIf troca o estado só se o de agora é before.
func (u *unit) setStatusIf(before string, st service.ServiceStatus) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.st.State == before {
		u.setStatusLocked(st)
	}
}

// CancelPull cancela o download em curso do serviço.
func (m *Manager) CancelPull(serviceID string) { m.cancelPullFor(serviceID) }

func (m *Manager) cancelPullFor(serviceID string) {
	m.dl.Lock()
	defer m.dl.Unlock()
	if m.dl.service == serviceID && m.dl.cancel != nil {
		m.dl.cancel()
	}
}

// Image devolve os metadados de uma imagem local; sem motor, o erro expõe
// EngineStatus.
func (m *Manager) Image(ctx context.Context, ref string) (service.ServiceImageInfo, error) {
	eng, err := m.engine(ctx)
	if err != nil {
		return service.ServiceImageInfo{}, withEngineStatus(err)
	}
	return eng.inspect(ctx, ref)
}

// LocalImages lista as imagens locais (repo:tag).
func (m *Manager) LocalImages(ctx context.Context) ([]string, error) {
	eng, err := m.engine(ctx)
	if err != nil {
		return nil, withEngineStatus(err)
	}
	return eng.images(ctx)
}

func withEngineStatus(err error) error {
	var f *oci.Failure
	if errors.As(err, &f) {
		return &noEngineError{f: f}
	}
	return err
}
