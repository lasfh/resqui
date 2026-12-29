package oci

import (
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/mock"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

func TestLocalEndpoint(t *testing.T) {
	cases := []struct {
		endpoint string
		local    bool
		host     string
	}{
		{"unix:///Users/a/.docker/run/docker.sock", true, ""},
		{"unix:///var/run/docker.sock", true, ""},
		{"npipe:////./pipe/docker_engine", true, ""},
		{"npipe:////./pipe/dockerDesktopLinuxEngine", true, ""},
		// O pipe de outra máquina (\\servidor\pipe\…, por SMB) não é local.
		{"npipe:////servidor/pipe/docker_engine", false, "servidor"},
		{"npipe:////10.1.2.3/pipe/docker_engine", false, "10.1.2.3"},
		{"npipe://evil.com/pipe/x", false, "evil.com"},
		{"tcp://127.0.0.1:2375", true, ""},
		{"tcp://127.8.9.10:2375", true, ""},
		{"tcp://[::1]:2375", true, ""},
		{"tcp://localhost:2375", true, ""},
		{"ssh://core@127.0.0.1:50123/run/user/501/podman/podman.sock", true, ""},
		{"tcp://10.1.2.3:2375", false, "10.1.2.3:2375"},
		{"tcp://usuario:senha@10.1.2.3:2375", false, "10.1.2.3:2375"},
		{"ssh://usuario@192.168.0.10", false, "192.168.0.10"},
		{"tcp://localhost.exemplo:2375", false, "localhost.exemplo:2375"},
		{"tcp://0.0.0.0:2375", false, "0.0.0.0:2375"},
		{"fd://", false, ""},
		{"http://127.0.0.1:2375", false, "127.0.0.1:2375"},
	}
	for _, c := range cases {
		if local, host := EndpointLocal(c.endpoint); local != c.local || host != c.host {
			t.Errorf("EndpointLocal(%q) = %v %q, quer %v %q", c.endpoint, local, host, c.local, c.host)
		}
	}
}

// O motor sai da saída de --version, com as maiúsculas: só o CLI do Docker
// escreve "Docker version …, build …"; o Podman escreve o nome com que foi
// chamado, em minúsculas — "docker version 5.x" por um link chamado docker.
func TestKindFromVersion(t *testing.T) {
	cases := map[string]string{
		"Docker version 29.10.2, build 57d3ebd\n": mock.MockEngineDocker,
		"podman version 5.3.1\n":                  mock.MockEnginePodman,
		"docker version 5.3.1\n":                  mock.MockEnginePodman,
		"podman-remote version 5.3.1\n":           mock.MockEnginePodman,
		"nerdctl version 1.7.0\n":                 "",
		"Docker\n":                                "",
		"":                                        "",
	}
	for output, want := range cases {
		if got := kindFromVersion(output); got != want {
			t.Errorf("kindFromVersion(%q) = %q, quer %q", output, got, want)
		}
	}
}

func TestCLIEnvBuiltFromScratch(t *testing.T) {
	userEnv := envList{"HOME=/casa", "PATH=/qualquer:/coisa", "HTTP_PROXY=http://u:segredo@p:1", "RESQUI_TOKEN=x",
		"ANTHROPIC_API_KEY=y", "DOCKER_CONFIG=/casa/.docker", "DOCKER_HOST=tcp://10.0.0.1:2375", "DOCKER_CONTEXT=remoto",
		"XDG_RUNTIME_DIR=/run/user/1000", "SSH_AUTH_SOCK=/tmp/agente"}
	cli := "/opt/docker/bin/docker"
	docker := cliEnv(mock.MockEngineDocker, cli, "unix:///s.sock", "", "/tmp/vazio", userEnv)
	want := []string{"HOME=/casa", "PATH=/opt/docker/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin",
		"DOCKER_HOST=unix:///s.sock", "DOCKER_CONFIG=/tmp/vazio"}
	if runtime.GOOS != "windows" && !slices.Equal(docker, want) {
		t.Errorf("docker = %q", docker)
	}
	podman := cliEnv(mock.MockEnginePodman, "/usr/bin/podman", "ssh://core@127.0.0.1:1/x", "/casa/.ssh/id", "/tmp/vazio", userEnv)
	want = []string{"HOME=/casa", "PATH=/usr/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin", "XDG_RUNTIME_DIR=/run/user/1000",
		"REGISTRY_AUTH_FILE=/tmp/vazio/auth.json",
		"CONTAINER_HOST=ssh://core@127.0.0.1:1/x", "CONTAINER_SSHKEY=/casa/.ssh/id"}
	if runtime.GOOS != "windows" && !slices.Equal(podman, want) {
		t.Errorf("podman = %q", podman)
	}
	for _, env := range [][]string{docker, podman} {
		for _, e := range env {
			if strings.Contains(e, "PROXY") || strings.Contains(e, "segredo") || strings.Contains(e, "TOKEN") ||
				strings.Contains(e, "API_KEY") || strings.Contains(e, "SSH_AUTH") || strings.Contains(e, "remoto") {
				t.Errorf("o ambiente da pessoa entrou no do CLI: %s", e)
			}
		}
	}
}

func TestCLIFailureClassified(t *testing.T) {
	cases := []struct {
		cliErr cliError
		reason string
	}{
		{cliError{stderr: "failed to connect to the docker API at unix:///tmp/nao-existe.sock; check if the path is correct and if the daemon is running"}, mock.MockIsolationReasonEngineDown},
		{cliError{stderr: "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?"}, mock.MockIsolationReasonEngineDown},
		{cliError{stderr: "Cannot connect to Podman. Please verify your connection to the Linux system"}, mock.MockIsolationReasonEngineDown},
		{cliError{stderr: "error during connect: open //./pipe/docker_engine: The system cannot find the file specified."}, mock.MockIsolationReasonEngineDown},
		{cliError{stderr: "permission denied while trying to connect to the docker API at unix:///var/run/docker.sock"}, mock.MockIsolationReasonPermission},
		{cliError{timedOut: true, stderr: "qualquer coisa"}, mock.MockIsolationReasonEngineSlow},
		{cliError{stderr: "Error response from daemon: conflict"}, mock.MockIsolationReasonEngineError},
	}
	for _, c := range cases {
		c.cliErr.command, c.cliErr.err = "version", exec.ErrNotFound
		f := cliFailure(mock.MockEngineDocker, &c.cliErr)
		if f.Reason != c.reason || f.Engine != mock.MockEngineDocker {
			t.Errorf("%q: %+v, quer %s", c.cliErr.stderr, f, c.reason)
		}
		if strings.ContainsAny(f.Detail, "\n\r") || len([]rune(f.Detail)) > mock.MaxMockIsolationDetailRunes {
			t.Errorf("detalhe sujo: %q", f.Detail)
		}
	}
}

func TestNormalizeArch(t *testing.T) {
	t.Parallel()
	cases := []struct {
		input string
		want  string
	}{
		{"x86_64", "amd64"},
		{"aarch64", "arm64"},
		{"amd64", "amd64"},
		{"arm64", "arm64"},
		{"s390x", "s390x"},
	}
	for _, c := range cases {
		if got := normalizeArch(c.input); got != c.want {
			t.Errorf("normalizeArch(%q) = %q, quer %q", c.input, got, c.want)
		}
	}
}
