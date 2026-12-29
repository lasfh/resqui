package oci

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Run roda o CLI do motor com prazo e entrada (o `create`, o `cp`, o
// `start` sem anexar) e devolve a saída padrão. O erro é *Failure, com o
// caminho do CLI e a primeira linha da saída de erro no detalhe. timeout zero
// é o do motor.
func (e *Engine) Run(ctx context.Context, timeout time.Duration, stdin io.Reader, args ...string) (string, error) {
	if timeout <= 0 {
		timeout = e.timeoutOrShort()
	}
	output, cliErr := execCLI(ctx, e.CLI, e.env, timeout, stdin, args...)
	if cliErr != nil {
		return "", e.withCLI(cliFailure(e.Kind, cliErr))
	}
	return output, nil
}

// timeoutOrShort é o prazo do motor, ou o curto num Engine montado à mão.
func (e *Engine) timeoutOrShort() time.Duration {
	if e.timeout > 0 {
		return e.timeout
	}
	return ShortTimeout
}

// inspectedImage é o pedaço do `image inspect --format '{{json .}}'` que
// a tela usa; os nomes são os do JSON do Docker e do Podman, que coincidem
// nestes campos.
type inspectedImage struct {
	ID           string `json:"Id"`
	Os           string `json:"Os"`
	Architecture string `json:"Architecture"`
	Size         int64  `json:"Size"`
	Config       struct {
		Entrypoint   []string            `json:"Entrypoint"`
		Cmd          []string            `json:"Cmd"`
		ExposedPorts map[string]struct{} `json:"ExposedPorts"`
		User         string              `json:"User"`
		WorkingDir   string              `json:"WorkingDir"`
	} `json:"Config"`
}

// InspectImage consulta uma imagem local sem acessar a rede. Image
// ausente devolve Present=false sem erro.
func (e *Engine) InspectImage(ctx context.Context, ref string) (service.ServiceImageInfo, error) {
	if err := service.ValidateServiceImageRef(ref); err != nil {
		return service.ServiceImageInfo{}, err
	}
	output, cliErr := e.run(ctx, nil, "image", "inspect", "--format", "{{json .}}", ref)
	if cliErr != nil {
		if imageMissing(cliErr.stderr) || strings.Contains(strings.ToLower(cliErr.stderr), "does not provide the specified platform") {
			return service.ServiceImageInfo{}, nil
		}
		return service.ServiceImageInfo{}, e.withCLI(cliFailure(e.Kind, cliErr))
	}
	return parseInspect(output, e.Arch)
}

// parseInspect lê a saída do inspect. O Docker devolve um objeto; o Podman,
// com o mesmo formato, também — e sem formato, os dois devolvem uma lista:
// aceita as duas formas.
func parseInspect(output, engineArch string) (service.ServiceImageInfo, error) {
	text := strings.TrimSpace(output)
	var img inspectedImage
	if strings.HasPrefix(text, "[") {
		var list []inspectedImage
		if err := json.Unmarshal([]byte(text), &list); err != nil || len(list) == 0 {
			return service.ServiceImageInfo{}, i18n.Errorf("ler o image inspect: saída inesperada (%s)", mock.MockIsolationDetail(text))
		}
		img = list[0]
	} else if err := json.Unmarshal([]byte(text), &img); err != nil {
		return service.ServiceImageInfo{}, i18n.Errorf("ler o image inspect: saída inesperada (%s)", mock.MockIsolationDetail(text))
	}
	if img.ID == "" {
		return service.ServiceImageInfo{}, i18n.Errorf("ler o image inspect: saída inesperada (%s)", mock.MockIsolationDetail(text))
	}
	info := service.ServiceImageInfo{Present: true, ID: img.ID, Os: img.Os, Arch: img.Architecture,
		Entrypoint: img.Config.Entrypoint, Cmd: img.Config.Cmd, User: img.Config.User,
		Workdir: img.Config.WorkingDir, Size: img.Size}
	info.Emulated = engineArch != "" && img.Architecture != "" && img.Architecture != engineArch
	for p := range img.Config.ExposedPorts {
		numStr, proto, _ := strings.Cut(p, "/")
		if proto != "" && proto != "tcp" {
			continue // apenas portas TCP
		}
		if n, err := strconv.Atoi(numStr); err == nil && n > 0 && n <= 65535 && !slices.Contains(info.ExposedPorts, n) {
			info.ExposedPorts = append(info.ExposedPorts, n)
		}
	}
	slices.Sort(info.ExposedPorts)
	return info, nil
}

// LocalImages lista repo:tag locais sem <none> nem imagens do próprio Resqui.
func (e *Engine) LocalImages(ctx context.Context) ([]string, error) {
	output, cliErr := e.run(ctx, nil, "image", "ls", "--format", "{{.Repository}}:{{.Tag}}")
	if cliErr != nil {
		return nil, e.withCLI(cliFailure(e.Kind, cliErr))
	}
	out := []string{}
	for line := range strings.Lines(output) {
		ref := strings.TrimSpace(line)
		repo, tag, _ := strings.Cut(ref, ":")
		if ref == "" || repo == "<none>" || tag == "<none>" || isResquiRepo(repo) || slices.Contains(out, ref) {
			continue
		}
		out = append(out, ref)
	}
	slices.Sort(out)
	return out, nil
}

// Env devolve uma cópia do ambiente isolado usado ao invocar o CLI do motor.
func (e *Engine) Env() []string {
	return append([]string(nil), e.env...)
}

// PublishedPort consulta a porta TCP publicada em 127.0.0.1 para internalPort.
func (e *Engine) PublishedPort(ctx context.Context, name string, internalPort int) (int, error) {
	output, cliErr := e.run(ctx, nil, "port", name, strconv.Itoa(internalPort)+"/tcp")
	if cliErr != nil {
		return 0, e.withCLI(cliFailure(e.Kind, cliErr))
	}
	for line := range strings.Lines(output) {
		_, portStr, err := net.SplitHostPort(strings.TrimSpace(line))
		if err != nil {
			continue
		}
		if p, err := strconv.Atoi(portStr); err == nil && p > 0 && p <= 65535 {
			return p, nil
		}
	}
	return 0, i18n.Errorf("ler a porta publicada do serviço %s: saída inesperada (%s)", name, mock.MockIsolationDetail(output))
}

// imageMissing reconhece o "não existe" do inspect e do run nos dois
// motores.
func imageMissing(stderr string) bool {
	s := strings.ToLower(stderr)
	return strings.Contains(s, "no such image") || strings.Contains(s, "no such object") ||
		strings.Contains(s, "image not known") || strings.Contains(s, "unable to find image")
}

// isResquiRepo diz se o repositório é de uma imagem que o Resqui cria (no
// Podman ele vem com localhost/ na frente).
func isResquiRepo(repo string) bool {
	return strings.HasPrefix(path.Base(repo), ServiceContainerPrefix)
}

// PullArgs monta o `pull` anônimo na arquitetura do servidor. No Podman,
// qualifica nomes curtos (docker.io/...) para não falhar em modo enforcing sem TTY.
func (e *Engine) PullArgs(ref string) []string {
	if e.Kind == mock.MockEnginePodman {
		ref = CanonicalRef(ref)
	}
	return []string{"pull", "--platform", "linux/" + e.Arch, ref}
}

// CanonicalRef qualifica o registro (e library/ para oficiais) seguindo
// a regra do BuildKit: primeiro segmento é registro se tiver '.', ':' ou
// maiúscula, ou for "localhost"; index.docker.io normaliza para docker.io.
func CanonicalRef(ref string) string {
	first, rest, hasSlash := strings.Cut(ref, "/")
	if hasSlash && first == "index.docker.io" {
		first = "docker.io"
		ref = first + "/" + rest
	}
	if first == "docker.io" && hasSlash && !strings.Contains(rest, "/") {
		// docker.io/python é a oficial, como python.
		return "docker.io/library/" + rest
	}
	if hasSlash && (strings.ContainsAny(first, ".:") || first == "localhost" || strings.ToLower(first) != first) {
		return ref
	}
	if !hasSlash {
		return "docker.io/library/" + ref
	}
	return "docker.io/" + first + "/" + rest
}

// ClassifyPullError mapeia o stderr de um pull para service.ServiceReasonPull*.
// Incompatibilidade de plataforma vem antes de "not found" (pois a mensagem
// inclui "not found"), e "repository does not exist" vem antes de "denied".
func ClassifyPullError(stderr string) string {
	s := strings.ToLower(stderr)
	switch {
	case strings.Contains(s, "toomanyrequests"), strings.Contains(s, "too many requests"),
		strings.Contains(s, "rate limit"):
		return service.ServiceReasonPullLimit
	case strings.Contains(s, "no matching manifest"), strings.Contains(s, "no match for platform"),
		strings.Contains(s, "does not match the specified platform"):
		return service.ServiceReasonPull
	case strings.Contains(s, "manifest unknown"), strings.Contains(s, "not found"),
		strings.Contains(s, "repository does not exist"), strings.Contains(s, "name unknown"):
		return service.ServiceReasonPullNotFound
	case strings.Contains(s, "unauthorized"), strings.Contains(s, "denied"),
		strings.Contains(s, "authentication required"):
		return service.ServiceReasonPullAuth
	}
	return service.ServiceReasonPull
}

// systemPluginDirs são os diretórios de plugins do CLI do Docker.
// Variável para permitir substituição em testes.
var systemPluginDirs = func() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{"/opt/homebrew/lib/docker/cli-plugins", "/usr/local/lib/docker/cli-plugins"}
	case "windows":
		pf := os.Getenv("ProgramFiles")
		if pf == "" {
			pf = `C:\Program Files`
		}
		data := os.Getenv("ProgramData")
		if data == "" {
			data = `C:\ProgramData`
		}
		return []string{filepath.Join(pf, "Docker", "cli-plugins"),
			filepath.Join(pf, "Docker", "Docker", "resources", "cli-plugins"),
			filepath.Join(data, "Docker", "cli-plugins")}
	}
	return []string{"/usr/local/lib/docker/cli-plugins", "/usr/local/libexec/docker/cli-plugins",
		"/usr/lib/docker/cli-plugins", "/usr/libexec/docker/cli-plugins"}
}()

// buildxConfig contém apenas cliPluginsExtraDirs para não herdar proxies,
// credsStore ou auths do usuário.
type buildxConfig struct {
	CliPluginsExtraDirs []string `json:"cliPluginsExtraDirs"`
}

// PrepareBuildx garante que o CLI com DOCKER_CONFIG privado ache o plugin
// BuildKit (sem ele o Docker cai no construtor legado). Escreve apenas
// cliPluginsExtraDirs em <configDir>/config.json (0600) se necessário.
// Podman constrói sem plugin.
func PrepareBuildx(e *Engine, configDir string) (bool, error) {
	if e == nil {
		return false, nil
	}
	if e.Kind == mock.MockEnginePodman {
		return true, nil
	}
	env := envWithConfig(e.env, configDir)
	if buildxAvailable(e.CLI, env) {
		return true, nil
	}
	dir := e.buildxDir()
	if dir == "" {
		return false, nil
	}
	content, _ := json.Marshal(buildxConfig{CliPluginsExtraDirs: []string{dir}})
	file := filepath.Join(configDir, "config.json")
	// Apagar antes: o WriteFile mantém a permissão de um arquivo que já
	// existe.
	_ = os.Remove(file)
	if err := os.WriteFile(file, content, 0o600); err != nil {
		return false, i18n.Errorf("preparar o buildx: %w", err)
	}
	if buildxAvailable(e.CLI, env) {
		return true, nil
	}
	// A pasta não serviu: o DOCKER_CONFIG volta a ser vazio.
	_ = os.Remove(file)
	return false, nil
}

// envWithConfig é o ambiente do CLI com o DOCKER_CONFIG trocado por dir.
func envWithConfig(env []string, dir string) []string {
	out := slices.DeleteFunc(slices.Clone(env), func(v string) bool { return strings.HasPrefix(v, "DOCKER_CONFIG=") })
	return append(out, "DOCKER_CONFIG="+dir)
}

// buildxAvailable diz se `buildx version` roda com o ambiente dado. Não fala
// com o servidor: o prazo é o do --version.
func buildxAvailable(cli string, env []string) bool {
	output, cliErr := execCLI(context.Background(), cli, env, identifyTimeout, nil, "buildx", "version")
	return cliErr == nil && strings.Contains(strings.ToLower(output), "buildx")
}

// buildxDir procura o plugin nos candidatos, em ordem, e devolve a pasta
// dele: a de verdade, resolvido o link (a ~/.docker/cli-plugins do Docker
// Desktop é um link para dentro do Docker.app, e apontar para a pasta da
// pessoa traria junto os outros plugins dela), a não ser que o alvo tenha
// outro nome — o CLI exige que o arquivo se chame docker-buildx.
func (e *Engine) buildxDir() string {
	name := "docker-buildx"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	var candidates []string
	for _, cli := range []string{e.DisplayName, e.CLI} {
		if cli != "" {
			candidates = append(candidates, filepath.Join(filepath.Dir(cli), "..", "cli-plugins"))
		}
	}
	if home := envList(e.env).home(); home != "" {
		candidates = append(candidates, filepath.Join(home, ".docker", "cli-plugins"))
	}
	candidates = append(candidates, systemPluginDirs...)
	for _, dir := range candidates {
		file := filepath.Join(dir, name)
		if !isExecutable(file) {
			continue
		}
		if real := resolveSymlinks(file); filepath.Base(real) == name {
			return filepath.Dir(real)
		}
		return filepath.Clean(dir)
	}
	return ""
}

// SweepKind remove (com `rm -f -v`) contêineres órfãos do tipo e prefixo
// dados cujo host seja o atual, instância seja diferente e PID dono não exista.
func (e *Engine) SweepKind(ctx context.Context, kind, prefix, host, instance string) (int, error) {
	format := `{{.Names}}|{{.Label "` + labelHost + `"}}|{{.Label "` + labelPID + `"}}|{{.Label "` + LabelInstance + `"}}`
	if e.Kind == mock.MockEnginePodman {
		format = `{{.Names}}|{{index .Labels "` + labelHost + `"}}|{{index .Labels "` + labelPID + `"}}|{{index .Labels "` + LabelInstance + `"}}`
	}
	output, cliErr := e.run(ctx, nil, "ps", "-a", "--filter", "label="+LabelKind+"="+kind, "--format", format)
	if cliErr != nil {
		return 0, cliErr
	}
	n := 0
	for line := range strings.Lines(output) {
		name, ok := orphanWithPrefix(strings.TrimSpace(line), prefix, host, instance)
		if !ok {
			continue
		}
		if err := e.RemoveWithVolumes(name); err == nil {
			n++
		}
	}
	return n, nil
}

// RemoveWithVolumes remove contêineres com `rm -f -v` para limpar volumes
// anônimos mesmo com --rm. Ignora "no such container" e aguarda "already in progress".
func (e *Engine) RemoveWithVolumes(names ...string) error {
	names = slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == "" })
	if len(names) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), removeTimeout)
	defer cancel()
	_, cliErr := execCLI(ctx, e.CLI, e.env, removeTimeout, nil, append([]string{"rm", "-f", "-v"}, names...)...)
	if cliErr == nil {
		return nil
	}
	if cliErr.timedOut {
		return e.withCLI(cliFailure(e.Kind, cliErr))
	}
	var waitNames []string
	understood := false
	for line := range strings.Lines(cliErr.stderr) {
		l := strings.ToLower(strings.TrimSpace(line))
		switch {
		case l == "":
			continue
		case strings.Contains(l, "no such container"):
			understood = true
		case strings.Contains(l, "already in progress"):
			understood = true
			// Compara a palavra inteira para evitar casar nomes com prefixo em comum.
			for _, p := range strings.Fields(line) {
				p = strings.Trim(p, `"':,.`)
				if slices.Contains(names, p) && !slices.Contains(waitNames, p) {
					waitNames = append(waitNames, p)
				}
			}
		default:
			return e.withCLI(cliFailure(e.Kind, cliErr))
		}
	}
	if !understood {
		return e.withCLI(cliFailure(e.Kind, cliErr))
	}
	for _, n := range waitNames {
		if err := e.waitRemoval(ctx, n); err != nil {
			return err
		}
	}
	return nil
}

// RejectLocalhostRef remove o prefixo "localhost/" adicionado pelo Podman
// às imagens construídas localmente.
func RejectLocalhostRef(ref string) string {
	return strings.TrimPrefix(ref, "localhost/")
}

// stripSHA256 remove o prefixo "sha256:" de IDs de imagem para comparação.
func stripSHA256(id string) string {
	return strings.TrimPrefix(id, "sha256:")
}

// CleanServiceImages apaga (sem -f) as imagens construídas do serviço
// exceto as listadas em keep. Usa a etiqueta quando disponível porque o
// `image rm` pelo ID recusa imagens com múltiplas etiquetas.
func (e *Engine) CleanServiceImages(ctx context.Context, serviceID string, keep ...string) int {
	if serviceID == "" {
		return 0
	}
	output, cliErr := e.run(ctx, nil, "image", "ls", "--no-trunc",
		"--filter", "label="+LabelKind+"="+KindValueServiceImage,
		"--filter", "label="+LabelService+"="+serviceID,
		"--format", "{{.ID}}|{{.Repository}}:{{.Tag}}")
	if cliErr != nil {
		return 0
	}
	keepSet := map[string]bool{}
	for _, x := range keep {
		keepSet[stripSHA256(x)] = true
		keepSet[RejectLocalhostRef(x)] = true
	}
	n := 0
	for line := range strings.Lines(output) {
		id, ref, ok := strings.Cut(strings.TrimSpace(line), "|")
		if !ok || id == "" || keepSet[stripSHA256(id)] || keepSet[ref] || keepSet[RejectLocalhostRef(ref)] {
			continue
		}
		target := ref
		if strings.Contains(ref, "<none>") {
			target = id
		}
		if _, cliErr := e.run(ctx, nil, "image", "rm", target); cliErr == nil {
			n++
		}
	}
	return n
}

// LabelDatabase marca, na imagem que o Resqui constrói para um serviço, o
// banco da instalação que a pediu (16 hex): a limpeza das imagens que
// ficaram sem serviço só toca nas do próprio banco.
const LabelDatabase = "dev.resqui.banco"

// ServiceImage é uma imagem construída pelo Resqui para um serviço, com
// os rótulos que dizem de quem ela é.
type ServiceImage struct {
	// ID é o da imagem; Ref, a etiqueta (repo:tag), vazia quando não tem.
	ID, Ref string
	// ServiceID é o rótulo dev.resqui.servico; DatabaseID, o dev.resqui.banco
	// (vazio nas imagens de antes de ele existir).
	ServiceID, DatabaseID string
}

// ServiceImages lista as imagens construídas para serviços (uma entrada por
// etiqueta, ou Ref vazia se sem etiqueta). Faz `image ls` seguido de `image
// inspect` em JSON porque `image ls` do Docker não expõe rótulos no --format;
// usa .ID para compatibilidade com Docker e Podman.
func (e *Engine) ServiceImages(ctx context.Context) ([]ServiceImage, error) {
	output, cliErr := e.run(ctx, nil, "image", "ls", "--no-trunc",
		"--filter", "label="+LabelKind+"="+KindValueServiceImage, "--format", "{{.ID}}")
	if cliErr != nil {
		return nil, e.withCLI(cliFailure(e.Kind, cliErr))
	}
	var ids []string
	for line := range strings.Lines(output) {
		// O image store do containerd lista a mesma imagem uma vez por
		// etiqueta.
		if id := strings.TrimSpace(line); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	out := []ServiceImage{}
	if len(ids) == 0 {
		return out, nil
	}
	parsed, err := e.inspectServiceImages(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, l := range parsed {
		// O filtro já foi do motor; conferir de novo custa nada e segura um
		// CLI que o ignore: só as do tipo saem daqui, para a limpeza.
		if l.labels[LabelKind] != KindValueServiceImage {
			continue
		}
		base := ServiceImage{ID: l.id, ServiceID: l.labels[LabelService], DatabaseID: l.labels[LabelDatabase]}
		tags := slices.DeleteFunc(slices.Clone(l.tags), func(t string) bool { return t == "" || strings.Contains(t, "<none>") })
		if len(tags) == 0 {
			out = append(out, base)
			continue
		}
		for _, t := range tags {
			withRef := base
			withRef.Ref = t
			if !slices.Contains(out, withRef) {
				out = append(out, withRef)
			}
		}
	}
	return out, nil
}

// serviceImageFormat é o --format do inspect de ServiceImages: três
// valores JSON por linha, lidos em sequência.
const serviceImageFormat = "{{json .ID}} {{json .RepoTags}} {{json .Config.Labels}}"

// parsedServiceImage é uma linha do inspect de ServiceImages.
type parsedServiceImage struct {
	id     string
	tags   []string
	labels map[string]string
}

// inspectServiceImages inspeciona as imagens de uma vez; quando uma
// sumiu no meio (o motor responde "No such image" e o CLI não devolve as
// outras), inspeciona uma por uma e deixa de fora as que sumiram.
func (e *Engine) inspectServiceImages(ctx context.Context, ids []string) ([]parsedServiceImage, error) {
	inspect := func(ids []string) (string, *cliError) {
		return e.run(ctx, nil, append([]string{"image", "inspect", "--format", serviceImageFormat}, ids...)...)
	}
	output, cliErr := inspect(ids)
	if cliErr != nil {
		if !imageMissing(cliErr.stderr) {
			return nil, e.withCLI(cliFailure(e.Kind, cliErr))
		}
		var b strings.Builder
		for _, id := range ids {
			s, cliErr := inspect([]string{id})
			if cliErr != nil {
				if imageMissing(cliErr.stderr) {
					continue
				}
				return nil, e.withCLI(cliFailure(e.Kind, cliErr))
			}
			b.WriteString(s)
		}
		output = b.String()
	}
	var parsed []parsedServiceImage
	for line := range strings.Lines(output) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var l parsedServiceImage
		dec := json.NewDecoder(strings.NewReader(line))
		if dec.Decode(&l.id) != nil || dec.Decode(&l.tags) != nil || dec.Decode(&l.labels) != nil || l.id == "" {
			return nil, i18n.Errorf("ler as imagens dos serviços: saída inesperada (%s)", mock.MockIsolationDetail(line))
		}
		parsed = append(parsed, l)
	}
	return parsed, nil
}
