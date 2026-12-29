package containerservice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/oci"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// startUp põe o serviço no ar em um único contêiner com porta aleatória em
// loopback (-p 127.0.0.1::<PORT> --init) até a porta responder. Cada passo
// que falha deixa o estado com o motivo e nada no ar; uma ação mais nova que
// cancela esta deixa os recursos para ela.
func (u *unit) startUp(ctx context.Context) {
	m := u.m
	// Conferido já na vez da unidade: o Delete marca o apagado antes de
	// agendar a parada, então a subida que entrou na fila antes dela (um
	// pedido, um salvar) não põe nada no ar depois.
	if m.isDeleted(u.id) {
		return
	}
	startedAt := m.now()
	svc, col, err := m.loadService(ctx, u.id)
	if err != nil {
		if ctx.Err() == nil {
			m.c.Log.Warn("não foi possível ler o serviço para subir", "service", u.id, "error", err)
		}
		return
	}
	idle, info, allowed := m.idleStatus(svc, col)
	u.setInfo(svc.CollectionID, info)
	if !allowed {
		u.stopAll()
		u.setStatus(idle)
		return
	}
	// Recriar: o contêiner anterior sai (SIGKILL, o mock não tem estado a
	// preservar).
	if u.removeContainer() {
		u.mu.Lock()
		u.markStarting()
		u.mu.Unlock()
	}
	eng, err := m.engine(ctx)
	if err != nil {
		if ctx.Err() == nil {
			u.stopAll()
			u.setStatus(noEngineStatus(err))
		}
		return
	}
	if st, ok := m.reserve(u, svc.MemoryMiB, eng.memory()); !ok {
		u.stopAll()
		u.setStatus(st)
		return
	}
	img, fail := u.prepareImage(ctx, eng, svc)
	if ctx.Err() != nil {
		return
	}
	if fail != nil {
		u.stopAll()
		u.setStatus(*fail)
		return
	}
	u.setStatus(service.ServiceStatus{State: service.ServiceStateStarting, Emulated: img.emulated})
	if img.emulated {
		ref := img.ref
		u.console.writeLocal(service.ServiceLogResqui, func(l i18n.Locale) string { return emulationWarning(ref, l) })
	}
	rs, fail := u.createContainer(ctx, eng, svc, img, startedAt)
	if ctx.Err() != nil {
		return
	}
	if fail != nil {
		u.stopAll()
		u.setStatus(*fail)
		return
	}
	u.waitReady(ctx, rs)
}

// readyImage é a imagem que o contêiner do serviço roda.
type readyImage struct {
	// id é o ID conferido (roda-se pelo ID: um `docker tag` não troca o que
	// roda); ref é o que a pessoa escreveu ou a etiqueta construída.
	id, ref  string
	emulated bool
}

// prepareImage resolve a imagem do serviço: no modo dockerfile envia direto
// ao construtor; nos demais exige a imagem base local e, se houver manifesto
// no preset, constrói antes a imagem de dependências.
func (u *unit) prepareImage(ctx context.Context, eng engine, svc service.MockService) (readyImage, *service.ServiceStatus) {
	if svc.Mode == service.MockServiceModeDockerfile {
		return u.prepareDockerfile(ctx, eng, svc)
	}
	base, fail := u.localImage(ctx, eng, svc.Image)
	if fail != nil {
		return readyImage{}, fail
	}
	if svc.Mode != service.MockServiceModePreset || !svc.NeedsBuild() {
		// Roda pelo ID: a referência só precisou achar a imagem.
		return readyImage{id: base.ID, ref: svc.Image, emulated: base.Emulated}, nil
	}
	tag := serviceTag(svc.ID, depsDigest(base.ID, svc))
	buildCtx := map[string]service.ServiceFile{}
	for _, f := range presentManifests(svc) {
		buildCtx[f.Path] = f
	}
	manifests := service.ServicePresetManifests(svc.Preset)
	// No Podman com short-name-mode=enforcing, o FROM do Dockerfile gerado
	// precisa de referência totalmente qualificada para não falhar sem TTY.
	baseRef := svc.Image
	if eng.kind() == mock.MockEnginePodman {
		baseRef = oci.CanonicalRef(baseRef)
	}
	return u.buildImage(ctx, eng, svc, buildCtx, depsDockerfile(baseRef, svc), tag, manifests[0])
}

// prepareDockerfile constrói o Dockerfile da pessoa quando os arquivos (ou
// a rede efetiva da construção) mudaram: um `docker buildx build` comum,
// com todos os arquivos do serviço no contexto, o Dockerfile inclusive. Um
// Dockerfile que não está entre os arquivos (o modelo já o recusa) faz o
// construtor falhar, e o erro dele aparece no console.
func (u *unit) prepareDockerfile(ctx context.Context, eng engine, svc service.MockService) (readyImage, *service.ServiceStatus) {
	buildCtx := map[string]service.ServiceFile{}
	for _, f := range svc.Files {
		buildCtx[f.Path] = f
	}
	return u.buildImage(ctx, eng, svc, buildCtx, "", serviceTag(svc.ID, dockerfileDigest(svc)), "")
}

// localImage inspeciona ref no motor: ausente é needs-image (ou pulling,
// se o download dela já está em curso).
func (u *unit) localImage(ctx context.Context, eng engine, ref string) (service.ServiceImageInfo, *service.ServiceStatus) {
	info, err := eng.inspect(ctx, ref)
	if err != nil {
		st := u.m.errorStatus(eng, err)
		return info, &st
	}
	if !info.Present {
		if u.m.pullingImage(u.id) == ref {
			return info, &service.ServiceStatus{State: service.ServiceStatePulling, Image: ref}
		}
		return info, &service.ServiceStatus{State: service.ServiceStateNeedsImage, Image: ref}
	}
	return info, nil
}

// buildImage constrói a imagem de tag, se ela ainda não existe: uma
// construção por vez no Resqui, a saída linha a linha no console e o passo
// que falhou no estado. Na pasta privada da construção: contexto/ com os
// arquivos do contexto, escritos pelo Go (sem xattr), e o Dockerfile — o da
// pessoa, dentro do contexto, no caminho que ela deu (generated vazio), ou o
// gerado da predefinição, em <workDir>/Dockerfile, ao lado do contexto
// para não colidir com nenhum arquivo dele. Depois, apaga as imagens
// antigas do serviço (fica a nova e a anterior).
func (u *unit) buildImage(ctx context.Context, eng engine, svc service.MockService, buildCtx map[string]service.ServiceFile, generated,
	tag, manifest string) (readyImage, *service.ServiceStatus) {
	m := u.m
	if info, err := eng.inspect(ctx, tag); err == nil && info.Present {
		return readyImage{id: info.ID, ref: tag, emulated: info.Emulated}, nil
	}
	if ok, err := eng.prepareBuild(ctx); !ok {
		detail := ""
		if err != nil {
			detail = err.Error()
		}
		return readyImage{}, &service.ServiceStatus{State: service.ServiceStateFailed, Reason: service.ServiceReasonNoBuildx, Detail: detail}
	}
	select {
	case m.builds <- struct{}{}:
		defer func() { <-m.builds }()
	case <-ctx.Done():
		return readyImage{}, nil
	}
	u.setStatus(service.ServiceStatus{State: service.ServiceStateBuilding, Detail: manifest})

	failed := func(err error) (readyImage, *service.ServiceStatus) {
		return readyImage{}, &service.ServiceStatus{State: service.ServiceStateFailed, Reason: service.ServiceReasonBuild, Detail: err.Error()}
	}
	workDir, err := os.MkdirTemp(m.session.root, "construcao-")
	if err != nil {
		return failed(err)
	}
	defer os.RemoveAll(workDir)
	dir := filepath.Join(workDir, "contexto")
	if err := writeContext(dir, buildCtx); err != nil {
		return failed(err)
	}
	dockerfilePath := filepath.Join(dir, filepath.FromSlash(svc.Dockerfile))
	if generated != "" {
		dockerfilePath = filepath.Join(workDir, "Dockerfile")
		if err := os.WriteFile(dockerfilePath, []byte(generated), 0o600); err != nil {
			return failed(err)
		}
	}
	// No automático, habilita rede quando a construção precisa instalar dependências.
	internet := svc.BuildNeedsInternet()
	steps := &buildSteps{titles: map[string]string{}}
	out := &lineWriter{c: u.console, src: service.ServiceLogResqui, onLine: steps.observe, skipEmpty: true, skipBuildKitEmpty: true}
	err = eng.build(ctx, oci.BuildSpec{
		Dir: dir, Dockerfile: dockerfilePath, Tag: tag,
		Internet:     internet,
		MetadataFile: filepath.Join(workDir, "metadados.json"),
		Labels:       u.imageLabels(),
	}, out)
	out.close()
	if ctx.Err() != nil {
		return readyImage{}, nil
	}
	if err != nil {
		var f *oci.Failure
		if errors.As(err, &f) && f.Permanent() {
			st := m.errorStatus(eng, err)
			return readyImage{}, &st
		}
		return readyImage{}, &service.ServiceStatus{State: service.ServiceStateFailed, Reason: service.ServiceReasonBuild, Detail: steps.failedStep()}
	}
	info, err := eng.inspect(ctx, tag)
	if err != nil || !info.Present {
		return readyImage{}, &service.ServiceStatus{State: service.ServiceStateFailed, Reason: service.ServiceReasonBuild, Detail: tag}
	}
	u.mu.Lock()
	prev := u.builtTag
	u.builtTag = tag
	u.mu.Unlock()
	keep := []string{tag, info.ID}
	if prev != "" {
		keep = append(keep, prev)
	}
	m.goBackground(func() {
		if n := m.cleanServiceImages(m.ctx, eng, u.id, keep...); n > 0 {
			m.c.Log.Info("imagens antigas do serviço apagadas", "service", u.id, "count", n)
		}
	})
	return readyImage{id: info.ID, ref: tag, emulated: info.Emulated}, nil
}

// writeContext escreve os arquivos da construção em dir: pastas 0755,
// arquivos 0644 (0755 os executáveis). Os caminhos já passaram pelo
// Validate do modelo; IsLocal é a segunda trava.
func writeContext(dir string, files map[string]service.ServiceFile) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range files {
		rel := filepath.FromSlash(f.Path)
		if !filepath.IsLocal(rel) {
			return fmt.Errorf("caminho fora do contexto: %q", f.Path) //i18n:keep vai só ao Detail, como o dado cru de um erro do motor
		}
		dest := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if f.Executable {
			mode = 0o755
		}
		if err := os.WriteFile(dest, []byte(f.Content), mode); err != nil {
			return err
		}
	}
	return nil
}

// buildSteps acompanha a saída da construção para dizer em que passo
// ela falhou: no BuildKit, "#7 [3/4] RUN npm ci" abre o passo 7 e "#7
// ERROR: …" é a falha dele; no Podman e no construtor legado, "STEP 3/4:" e
// "Step 3/4 :".
type buildSteps struct {
	mu     sync.Mutex
	titles map[string]string
	last   string
	failed string
}

func (p *buildSteps) observe(line string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	t := strings.TrimSpace(line)
	if strings.HasPrefix(t, "#") {
		num, rest, ok := strings.Cut(t, " ")
		if !ok {
			return
		}
		switch {
		case strings.HasPrefix(rest, "["):
			p.titles[num], p.last = rest, rest
		case strings.HasPrefix(rest, "ERROR") && p.failed == "":
			p.failed = p.titles[num]
		}
		return
	}
	if strings.HasPrefix(t, "STEP ") || strings.HasPrefix(t, "Step ") {
		p.last = t
	}
}

// failedStep é o passo que falhou, ou o último que começou.
func (p *buildSteps) failedStep() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failed != "" {
		return p.failed
	}
	return p.last
}

// serviceTag é resqui-svc-<12 hex>:<digest>; os 12 hex vêm do id do
// serviço, para todas as imagens dele ficarem no mesmo repositório.
func serviceTag(id, digest string) string {
	h := sha256.Sum256([]byte(id))
	return oci.ServiceContainerPrefix + hex.EncodeToString(h[:6]) + ":" + digest
}

// currentName é o nome do serviço, para as mensagens do encaminhamento.
func (u *unit) currentName() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.info.name
}

// createContainer cria o contêiner único do serviço com --init e porta aleatória
// em 127.0.0.1, copia o código e dá o `start -a`, com as duas saídas no
// console. O --env-file nasce 0600 no diretório da sessão e é apagado logo
// depois do create, dê certo ou não: os valores não ficam no disco nem no `ps`.
func (u *unit) createContainer(ctx context.Context, eng engine, svc service.MockService, img readyImage, startedAt time.Time) (*runningService, *service.ServiceStatus) {
	m := u.m
	envFile, err := m.hooks.writeEnvFile(m.session.envDir, serviceEnv(svc))
	if err != nil {
		return nil, &service.ServiceStatus{State: service.ServiceStateFailed, Reason: service.ServiceReasonEngineRefused, Detail: err.Error()}
	}
	// No modo preset, copia o tar mesmo sem arquivos para criar a pasta de
	// trabalho com permissão gravável: diferente do Docker, o Podman recusa
	// `start` quando `--workdir` não existe na imagem.
	shouldCopy := svc.Mode != service.MockServiceModeDockerfile && (svc.Mode == service.MockServiceModePreset || len(svc.Files) > 0)
	workdir := ""
	if shouldCopy {
		workdir = svc.Workdir
	}
	name := oci.NewServiceContainerName()
	err = eng.create(ctx, oci.ServiceSpec{
		Image: img.id, Name: name, Port: svc.Port,
		User: svc.User, Workdir: workdir, EnvFile: envFile,
		Command: serviceCommand(svc), OverrideEntrypoint: svc.OverrideEntrypoint,
		MemoryMiB: svc.MemoryMiB, CPUs: svc.CPUs, Labels: u.labels(),
	})
	_ = os.Remove(envFile)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil
		}
		st := m.errorStatus(eng, err)
		return nil, &st
	}
	undo := func() { _ = eng.remove(name) }
	if shouldCopy {
		tar, err := m.hooks.tarFiles(svc.Workdir, svc.Files)
		if err == nil {
			err = eng.copy(ctx, name, tar)
		}
		if err != nil {
			undo()
			if ctx.Err() != nil {
				return nil, nil
			}
			st := m.errorStatus(eng, err)
			return nil, &st
		}
	}
	stdout := &lineWriter{c: u.console, src: service.ServiceLogStdout}
	stderr := &lineWriter{c: u.console, src: service.ServiceLogStderr}
	ex, err := eng.start(name, stdout, stderr)
	if err != nil {
		undo()
		if ctx.Err() != nil {
			return nil, nil
		}
		st := m.errorStatus(eng, err)
		return nil, &st
	}
	rs := &runningService{name: name, port: svc.Port, eng: eng, exec: ex, exited: make(chan struct{}), startedAt: startedAt,
		deadline: time.Now().Add(time.Duration(svc.ReadyTimeoutSec) * time.Second), emulated: img.emulated}
	go u.watchContainer(rs, stdout, stderr)
	u.mu.Lock()
	if ctx.Err() != nil {
		rs.stopped = true
		u.mu.Unlock()
		undo()
		return nil, nil
	}
	u.exec = rs
	u.fingerprint = runtimeFingerprint(svc)
	u.mu.Unlock()
	return rs, nil
}

// probePort confirma que o servidor dentro do contêiner realmente aceitou
// a conexão, evitando o falso-positivo do proxy de loopback do Docker Desktop
// ou Podman (que aceita TCP no host antes do listen() interno e envia EOF/RST).
func probePort(ctx context.Context, eng engine, hostPort int) bool {
	pctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	conn, err := eng.dial(pctx, hostPort)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(80 * time.Millisecond))
	var buf [1]byte
	n, err := conn.Read(buf[:])
	// Se o servidor falou primeiro ou manteve o socket aberto por 80 ms
	// aguardando o pedido HTTP/gRPC do cliente, a porta está pronta.
	if n > 0 || errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	// EOF ou connection reset imediato: proxy aceitou antes do servidor ouvir.
	if errors.Is(err, io.EOF) || err != nil {
		return false
	}
	return false
}

// waitReady descobre a porta publicada no loopback e sonda até o servidor
// aceitar conexões de verdade, até o prazo do serviço (contado do `start -a`).
func (u *unit) waitReady(ctx context.Context, rs *runningService) {
	m := u.m
	startedAt, emulated := rs.startedAt, rs.emulated
	pctx, cancel := context.WithDeadline(ctx, rs.deadline)
	defer cancel()

	hostPort := rs.hostPort
	for {
		if ctx.Err() != nil {
			return
		}
		select {
		case <-rs.exited:
			if ctx.Err() != nil {
				return
			}
			st := u.exitStatus(rs)
			u.stopAll()
			u.setStatus(st)
			return
		case <-pctx.Done():
			if ctx.Err() != nil {
				return
			}
			u.stopAll()
			u.setStatus(service.ServiceStatus{State: service.ServiceStateFailed, Reason: service.ServiceReasonNotListening})
			return
		default:
		}
		if hostPort == 0 {
			p, err := rs.eng.publishedPort(pctx, rs.name, rs.port)
			if err == nil && p > 0 {
				hostPort = p
			}
		}
		if hostPort > 0 && probePort(pctx, rs.eng, hostPort) {
			tr := newTransport(rs.eng, hostPort, u.currentName, rs.port)
			u.mu.Lock()
			select {
			case <-rs.exited:
				u.mu.Unlock()
				tr.CloseIdleConnections()
				if ctx.Err() != nil {
					return
				}
				st := u.exitStatus(rs)
				u.stopAll()
				u.setStatus(st)
				return
			default:
				if u.exec == rs {
					rs.hostPort = hostPort
					rs.transport = tr
					rs.ready = true
					u.setStatusLocked(service.ServiceStatus{State: service.ServiceStateReady, ReadyMs: m.now().Sub(startedAt).Milliseconds(), Emulated: emulated})
					u.mu.Unlock()
					return
				}
				u.mu.Unlock()
				tr.CloseIdleConnections()
				return
			}
		}
		select {
		case <-rs.exited:
			if ctx.Err() != nil {
				return
			}
			st := u.exitStatus(rs)
			u.stopAll()
			u.setStatus(st)
			return
		case <-pctx.Done():
			if ctx.Err() != nil {
				return
			}
			u.stopAll()
			u.setStatus(service.ServiceStatus{State: service.ServiceStateFailed, Reason: service.ServiceReasonNotListening})
			return
		case <-time.After(m.settings.readyInterval):
		}
	}
}

// watchContainer espera o `start -a` voltar. A saída que o Resqui não
// provocou depois de o serviço ficar pronto vira exited; antes disso, quem
// decide é a subida.
func (u *unit) watchContainer(rs *runningService, stdout, stderr *lineWriter) {
	code, _ := rs.exec.wait()
	stdout.close()
	stderr.close()
	rs.exitCode = code
	close(rs.exited)
	u.mu.Lock()
	current := u.exec == rs && !rs.stopped && rs.ready
	u.mu.Unlock()
	if !current {
		return
	}
	u.schedule(false, func(context.Context) {
		u.mu.Lock()
		current := u.exec == rs && !rs.stopped
		u.mu.Unlock()
		if !current {
			return
		}
		st := u.exitStatus(rs)
		u.setStatus(st)
		u.stopAll()
	})
}

// exitStatus é o estado do servidor que saiu sem ser o Resqui: o código;
// 137 (SIGKILL) é a memória ou alguém de fora.
func (u *unit) exitStatus(rs *runningService) service.ServiceStatus {
	code := rs.exitCode
	if code == 137 {
		return service.ServiceStatus{State: service.ServiceStateExited, Reason: service.ServiceReasonMemory, ExitCode: &code}
	}
	return service.ServiceStatus{State: service.ServiceStateExited, Reason: service.ServiceReasonExit, ExitCode: &code}
}

// serviceCommand é o comando do contêiner: o da pessoa; senão, no modo
// preset, o da predefinição; senão nenhum (o CMD da imagem).
func serviceCommand(svc service.MockService) []string {
	if len(svc.Command) > 0 {
		return svc.Command
	}
	if svc.Mode == service.MockServiceModePreset {
		if p, ok := preset(svc.Preset); ok {
			return p.Command
		}
	}
	return nil
}

// serviceEnv são as variáveis do --env-file: PORT e HOME do Resqui
// (o HOME no /tmp gravável: npm, pip e go escrevem cache nele), as da
// predefinição como padrão e as da pessoa por cima delas.
func serviceEnv(svc service.MockService) [][2]string {
	vars := [][2]string{{"PORT", strconv.Itoa(svc.Port)}, {"HOME", "/tmp"}}
	custom := map[string]bool{}
	for _, e := range svc.Env {
		custom[e.Name] = true
	}
	if svc.Mode == service.MockServiceModePreset {
		if p, ok := preset(svc.Preset); ok {
			for _, e := range p.Env {
				if !custom[e.Name] {
					vars = append(vars, [2]string{e.Name, e.Value})
				}
			}
		}
	}
	for _, e := range svc.Env {
		vars = append(vars, [2]string{e.Name, e.Value})
	}
	return vars
}

// runtimeFingerprint resume apenas os campos que exigem recriar o contêiner,
// ignorando metadados de roteamento (lidos do banco a cada pedido) e AITargets.
func runtimeFingerprint(svc service.MockService) string {
	runtime := struct {
		Mode, Preset, Image, Dockerfile string
		Install, Command                []string
		OverrideEntrypoint              bool
		Port                            int
		Workdir                         string
		Env                             []service.ServiceEnv
		User                            string
		// A internet da construção pelo valor efetivo: trocar "auto" por
		// "internet" quando o automático já dava internet não muda nada.
		BuildInternet   bool
		MemoryMiB       int
		CPUs            float64
		ReadyTimeoutSec int
		Files           []service.ServiceFile
	}{svc.Mode, svc.Preset, svc.Image, svc.Dockerfile, svc.Install, svc.Command, svc.OverrideEntrypoint, svc.Port,
		svc.Workdir, svc.Env, svc.User, svc.BuildNeedsInternet(), svc.MemoryMiB, svc.CPUs, svc.ReadyTimeoutSec,
		slices.Clone(svc.Files)}
	slices.SortFunc(runtime.Files, func(a, b service.ServiceFile) int { return strings.Compare(a.Path, b.Path) })
	for i := range runtime.Files {
		runtime.Files[i].Size = 0
	}
	b, _ := json.Marshal(runtime)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// errorText é a primeira linha de err, para o Detail.
func errorText(err error) string {
	if err == nil {
		return ""
	}
	return i18n.Localize(err, i18n.PtBR)
}
