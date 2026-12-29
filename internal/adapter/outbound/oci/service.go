package oci

import (
	"archive/tar"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Constantes e montagem de comandos para serviços em contêiner (create, cp,
// build), tar dos arquivos e --env-file. A sessão fica em
// internal/adapter/outbound/containerservice.

// Nomes e rótulos dos serviços no motor.
const (
	// KindValueService e KindValueServiceImage são os valores de
	// LabelKind do contêiner do serviço e da imagem construída para um serviço.
	KindValueService, KindValueServiceImage = "service", "service-image"
	// LabelService identifica o serviço (service.MockService.ID).
	LabelService = "dev.resqui.servico"
	// ServiceContainerPrefix é o prefixo do nome do contêiner e do repositório da imagem.
	ServiceContainerPrefix = "resqui-svc-"
)

// Os tetos fixos do serviço. Os que a pessoa ajusta (memória e CPU) chegam em
// ServiceSpec.
const (
	// servicePIDsLimit e serviceNofileLimit são os de um servidor comum:
	// cabem um Node com o pool de threads e um Go com centenas de conexões.
	servicePIDsLimit   = 256
	serviceNofileLimit = 4096
)

func serviceTmpfs(memoryMiB int) string {
	sizeMiB := min(max(serviceMemoryMiB(memoryMiB)/2, 256), 1024)
	return "/tmp:rw,exec,nosuid,nodev,size=" + strconv.Itoa(sizeMiB) + "m,mode=1777"
}

// Labels são os rótulos usados pela varredura de órfãos.
type Labels struct {
	Instance, Host string
	PID            int
	ServiceID      string
	Extra          [][2]string // rótulos extras (ex.: testes, LabelDatabase)
}

// labelArgs gera os --label na ordem: tipo, serviço, instância, host, pid e extras.
func (l Labels) labelArgs(kind string) []string {
	args := []string{
		"--label", LabelKind + "=" + kind,
		"--label", LabelService + "=" + l.ServiceID,
		"--label", LabelInstance + "=" + l.Instance,
		"--label", labelHost + "=" + l.Host,
		"--label", labelPID + "=" + strconv.Itoa(l.PID),
	}
	for _, r := range l.Extra {
		args = append(args, "--label", r[0]+"="+r[1])
	}
	return args
}

// ServiceSpec é o que muda de um contêiner de serviço para outro (ServiceArgs).
type ServiceSpec struct {
	// Image é o ID conferido; Port, a porta interna publicada em
	// 127.0.0.1::<Port>; User, o que a pessoa escreveu no serviço
	// (vazio: o da imagem); EnvFile, o --env-file 0600.
	Image, Name, User, Workdir, EnvFile string
	Port                                int
	Command                             []string
	// OverrideEntrypoint manda Command[0] no --entrypoint.
	OverrideEntrypoint bool
	MemoryMiB          int
	CPUs               float64
	Labels
}

// NewServiceContainerName gera um nome único para o contêiner do serviço
// (prefixo + 12 hex ao acaso), evitando colisão quando o app e a extensão do
// VS Code sobem o mesmo serviço simultaneamente.
func NewServiceContainerName() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return ServiceContainerPrefix + hex.EncodeToString(b[:])
}

// ServiceArgs são os argumentos do `create` do serviço, flag por flag. O
// serviço sobe em um único contêiner com --init (que colhe processos zumbis
// como PID 1) e publica apenas em 127.0.0.1::<Port> na rede padrão do
// motor — nunca exposto na rede local.
//
// Não entram, em nenhuma combinação: -v, --mount, --privileged, --cap-add,
// --cap-drop, --network, --pid, --device, --userns, --security-opt,
// --env-host, --env. O que vem da pessoa (comando, entrada, pasta, usuário,
// memória, CPU e porta) só entra como VALOR de uma flag fixa ou depois da
// imagem, onde o CLI já não lê flags.
func (e *Engine) ServiceArgs(s ServiceSpec) []string {
	memory := strconv.Itoa(serviceMemoryMiB(s.MemoryMiB)) + "m"
	nofile := strconv.Itoa(serviceNofileLimit)
	port := max(s.Port, 1)
	args := []string{"create", "--rm", "--init", "--pull=never",
		// Port do host omitida (127.0.0.1::<porta>): tanto o Docker quanto o
		// Podman sorteiam uma porta efêmera em loopback; o Podman recusa "0"
		// explícito como porta inválida.
		"-p", "127.0.0.1::" + strconv.Itoa(port),
		"--tmpfs", serviceTmpfs(s.MemoryMiB),
		"--memory", memory, "--memory-swap", memory,
		"--cpus", serviceCPUs(s.CPUs), "--pids-limit", strconv.Itoa(servicePIDsLimit),
		"--ulimit", "core=0", "--ulimit", "nofile=" + nofile + ":" + nofile,
		"--log-driver", "none",
	}
	if s.User != "" {
		args = append(args, "--user", s.User)
	}
	if s.Workdir != "" {
		args = append(args, "--workdir", s.Workdir)
	}
	if s.EnvFile != "" {
		args = append(args, "--env-file", s.EnvFile)
	}
	args = append(args, "--name", s.Name)
	args = append(args, s.Labels.labelArgs(KindValueService)...)
	command := s.Command
	if s.OverrideEntrypoint && len(command) > 0 {
		// O --entrypoint toma o argumento seguinte como valor mesmo que ele
		// comece com "-" (o pflag do CLI não confere): o comando da pessoa
		// não vira flag.
		args = append(args, "--entrypoint", command[0])
		command = command[1:]
	}
	if e.Kind == mock.MockEnginePodman {
		args = append(args, "--http-proxy=false")
	}
	args = append(args, s.Image)
	return append(args, command...)
}

// serviceMemoryMiB põe a memória pedida dentro dos tetos do modelo: um 0
// esquecido viraria `--memory 0m`, que o motor lê como sem limite.
func serviceMemoryMiB(mib int) int {
	if mib <= 0 {
		return service.DefaultServiceMemoryMiB
	}
	return min(max(mib, service.MinServiceMemoryMiB), service.MaxServiceMemoryMiB)
}

// serviceCPUs faz o mesmo com a CPU: `--cpus 0` também é sem limite.
func serviceCPUs(c float64) string {
	if !(c > 0) {
		c = service.DefaultServiceCPUs
	}
	c = min(max(c, service.MinServiceCPUs), service.MaxServiceCPUs)
	return strconv.FormatFloat(c, 'f', -1, 64)
}

// CopyArgs monta `cp -` para extrair o tar na raiz do contêiner. No Podman,
// --archive=false preserva uid 0 do tar em vez de trocar pelo usuário do contêiner.
func (e *Engine) CopyArgs(name string) []string {
	if e.Kind == mock.MockEnginePodman {
		return []string{"cp", "--archive=false", "-", name + ":/"}
	}
	return []string{"cp", "-", name + ":/"}
}

// TarFiles gera o tar com prefixo do workdir (para `cp -` na raiz criar
// pastas inexistentes), entradas explícitas para cada diretório, uid/gid 0,
// permissões graváveis do workdir para dentro (0666/0777) e 0755 acima dele,
// sem xattr e com ModTime atual (evita 304 obsoleto em servidores estáticos).
func TarFiles(workdir string, files []service.ServiceFile) ([]byte, error) {
	if !validWorkdir(workdir) {
		return nil, i18n.Errorf("montar os arquivos do serviço: a pasta de trabalho %q tem de ser absoluta, limpa e diferente de /", workdir)
	}
	base := strings.TrimPrefix(workdir, "/")
	dirs := map[string]bool{}
	for p := base; p != "."; p = path.Dir(p) {
		dirs[p] = true
	}
	contents := map[string]service.ServiceFile{}
	for _, f := range files {
		if !validRelPath(f.Path) {
			return nil, i18n.Errorf("montar os arquivos do serviço: o caminho %q é inválido", f.Path)
		}
		name := path.Join(base, f.Path)
		if _, dup := contents[name]; dup {
			return nil, i18n.Errorf("montar os arquivos do serviço: o caminho %q aparece mais de uma vez", f.Path)
		}
		contents[name] = f
		for p := path.Dir(name); p != "."; p = path.Dir(p) {
			dirs[p] = true
		}
	}
	for name, f := range contents {
		if dirs[name] {
			return nil, i18n.Errorf("montar os arquivos do serviço: o caminho %q é arquivo e pasta ao mesmo tempo", f.Path)
		}
	}
	type entry struct {
		name  string
		isDir bool
	}
	entries := make([]entry, 0, len(dirs)+len(contents))
	for p := range dirs {
		entries = append(entries, entry{p, true})
	}
	for name := range contents {
		entries = append(entries, entry{name, false})
	}
	// Pela profundidade e depois pelo caminho: toda pasta vem antes do que
	// tem dentro, e a ordem não depende do mapa.
	slices.SortFunc(entries, func(a, b entry) int {
		if d := strings.Count(a.name, "/") - strings.Count(b.name, "/"); d != 0 {
			return d
		}
		return strings.Compare(a.name, b.name)
	})
	now := time.Now().Truncate(time.Second)
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, ent := range entries {
		h := &tar.Header{Name: ent.name, Mode: 0o666, ModTime: now}
		if ent.isDir {
			h.Typeflag, h.Name, h.Mode = tar.TypeDir, ent.name+"/", 0o777
			// Acima da pasta de trabalho, a pasta é só o caminho até ela.
			if ent.name != base && !strings.HasPrefix(ent.name, base+"/") {
				h.Mode = 0o755
			}
		} else {
			f := contents[ent.name]
			h.Typeflag, h.Size = tar.TypeReg, int64(len(f.Content))
			if f.Executable {
				h.Mode = 0o777
			}
		}
		if err := tw.WriteHeader(h); err != nil {
			return nil, i18n.Errorf("montar os arquivos do serviço: %w", err)
		}
		if !ent.isDir {
			if _, err := tw.Write([]byte(contents[ent.name].Content)); err != nil {
				return nil, i18n.Errorf("montar os arquivos do serviço: %w", err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		return nil, i18n.Errorf("montar os arquivos do serviço: %w", err)
	}
	return buf.Bytes(), nil
}

// validWorkdir: absoluta, limpa, diferente de / e sem caractere de
// controle — a mesma regra do modelo.
func validWorkdir(w string) bool {
	return strings.HasPrefix(w, "/") && w != "/" && path.Clean(w) == w && !hasControlChar(w)
}

// validRelPath: relativo com /, sem segmento vazio, "." ou "..",
// sem barra invertida e sem caractere de controle.
func validRelPath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, `\`) || hasControlChar(p) {
		return false
	}
	for s := range strings.SplitSeq(p, "/") {
		if s == "" || s == "." || s == ".." {
			return false
		}
	}
	return true
}

func hasControlChar(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// envVarNamePattern é o nome que o --env-file aceita sem surpresa: o Docker
// recusa espaço no nome, uma linha que começa com # é comentário, um nome
// sem = puxaria o valor do ambiente do CLI e o Podman lê * como prefixo do
// ambiente do hospedeiro.
var envVarNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// WriteEnvFile cria um --env-file 0600 em dir (quem chama remove após o
// create). Rejeita nomes inválidos e quebras de linha/NUL nos valores, sem
// nunca incluir o valor nas mensagens de erro.
func WriteEnvFile(dir string, vars [][2]string) (filePath string, err error) {
	var b strings.Builder
	for _, v := range vars {
		if !envVarNamePattern.MatchString(v[0]) {
			return "", i18n.Errorf("escrever as variáveis do serviço: o nome %q é inválido", v[0])
		}
		if strings.ContainsAny(v[1], "\r\n\x00") {
			return "", i18n.Errorf("escrever as variáveis do serviço: o valor de %s tem quebra de linha ou NUL", v[0])
		}
		b.WriteString(v[0] + "=" + v[1] + "\n")
	}
	// CreateTemp cria com 0600 e um nome que ninguém adivinha.
	f, err := os.CreateTemp(dir, "resqui-env-*")
	if err != nil {
		return "", i18n.Errorf("escrever as variáveis do serviço: %w", err)
	}
	filePath = f.Name()
	_, err = f.WriteString(b.String())
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(filePath)
		return "", i18n.Errorf("escrever as variáveis do serviço: %w", err)
	}
	return filepath.Clean(filePath), nil
}

// BuildSpec é uma construção de imagem de serviço (BuildArgs).
type BuildSpec struct {
	// Dir é o contexto (um diretório temporário privado), com os arquivos do
	// serviço como estão; Dockerfile, o caminho do Dockerfile: no modo
	// Dockerfile, o arquivo da pessoa DENTRO do contexto (Dir/<caminho>); na
	// predefinição com manifesto, o gerado pelo Resqui. Tag,
	// resqui-svc-<12 hex>:<16 hex>.
	Dir, Dockerfile, Tag string
	Internet             bool
	// MetadataFile é o --metadata-file (Docker), de onde sai o ID.
	MetadataFile string
	Labels
}

// BuildArgs monta o comando `build` usando diretório de contexto (evita
// entradas extras no cache do BuildKit e mantém compatibilidade com Podman).
// No Podman omite --provenance/--metadata-file/--network default e inclui
// --http-proxy=false para não herdar proxy da VM nos passos RUN.
func (e *Engine) BuildArgs(spec BuildSpec) []string {
	podman := e.Kind == mock.MockEnginePodman
	args := []string{"build"}
	if podman {
		args = append(args, "--http-proxy=false")
	}
	switch {
	case !spec.Internet:
		args = append(args, "--network", "none")
	case !podman:
		args = append(args, "--network", "default")
	}
	if !podman {
		args = append(args, "--progress=plain", "--provenance=false")
	}
	args = append(args, spec.Labels.labelArgs(KindValueServiceImage)...)
	if !podman && spec.MetadataFile != "" {
		args = append(args, "--metadata-file", spec.MetadataFile)
	}
	return append(args, "-t", spec.Tag, "-f", filepath.Clean(spec.Dockerfile), spec.Dir)
}

// BuildEnv define BUILDX_GIT_INFO=false no Docker para impedir que o
// buildx execute comandos git em pastas .git/ vindas de serviços importados.
func (e *Engine) BuildEnv() []string {
	if e.Kind == mock.MockEnginePodman {
		return nil
	}
	return []string{"BUILDX_GIT_INFO=false"}
}

// BuildCommand é o comando da construção: o CLI com BuildArgs e o
// ambiente do motor mais BuildEnv (a variável com o mesmo nome que já
// estivesse no ambiente sai antes, para valer a daqui).
func (e *Engine) BuildCommand(spec BuildSpec) *exec.Cmd {
	cmd := e.Command(e.BuildArgs(spec)...)
	if extra := e.BuildEnv(); len(extra) > 0 {
		cmd.Env = slices.DeleteFunc(cmd.Env, func(v string) bool {
			return strings.HasPrefix(v, "BUILDX_GIT_INFO=")
		})
		cmd.Env = append(cmd.Env, extra...)
	}
	return cmd
}
