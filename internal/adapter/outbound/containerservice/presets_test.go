package containerservice

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/service"
)

// TestUIManifestsMatchServer: a tela guarda a lista de todos os
// manifestos das predefinições (web/src/lib/servicos.ts,
// MANIFESTOS_DAS_PREDEFINICOES) para o lado seguro de quando GET
// /services/presets não pôde ser lido, e o tipo com os ids
// (servicos-types.ts, ServicePresetId). As duas listas são cópias à mão das
// do modelo: tirar ou pôr uma predefinição só de um lado passava em tudo.
func TestUIManifestsMatchServer(t *testing.T) {
	read := func(parts ...string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(append([]string{"..", "..", "..", "..", "web", "src", "lib"}, parts...)...))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	quoted := regexp.MustCompile(`'([^']+)'`)
	names := func(text string) []string {
		var out []string
		for _, m := range quoted.FindAllStringSubmatch(text, -1) {
			out = append(out, m[1])
		}
		slices.Sort(out)
		return out
	}

	_, after, ok := strings.Cut(read("servicos.ts"), "export const MANIFESTOS_DAS_PREDEFINICOES: readonly string[] = [")
	if !ok {
		t.Fatal("não achei MANIFESTOS_DAS_PREDEFINICOES em web/src/lib/servicos.ts")
	}
	list, _, _ := strings.Cut(after, "]")
	var serverManifests []string
	for _, id := range service.ServicePresetIDs() {
		for _, m := range service.ServicePresetManifests(id) {
			if !slices.Contains(serverManifests, m) {
				serverManifests = append(serverManifests, m)
			}
		}
	}
	slices.Sort(serverManifests)
	if got := names(list); !slices.Equal(got, serverManifests) {
		t.Errorf("manifestos da tela = %v; os do servidor = %v", got, serverManifests)
	}

	_, after, ok = strings.Cut(read("servicos-types.ts"), "export type ServicePresetId = ")
	if !ok {
		t.Fatal("não achei ServicePresetId em web/src/lib/servicos-types.ts")
	}
	line, _, _ := strings.Cut(after, "\n")
	ids := service.ServicePresetIDs()
	slices.Sort(ids)
	if got := names(line); !slices.Equal(got, ids) {
		t.Errorf("ids da tela = %v; os do servidor = %v", got, ids)
	}
}

func TestPresetsMatchSpecTags(t *testing.T) {
	want := map[string]string{
		"node": "node:lts-alpine", "python": "python:3-alpine",
		"bun": "oven/bun:1-alpine", "php": "php:8-cli-alpine", "go": "golang:1-alpine",
	}
	ps := presets()
	var ids []string
	for _, p := range ps {
		ids = append(ids, p.ID)
		if p.Image != want[p.ID] {
			t.Errorf("%s: imagem %q, esperava %q", p.ID, p.Image, want[p.ID])
		}
		timeout := 30
		if p.ID == service.ServicePresetGo {
			timeout = 120
		}
		if p.ReadyTimeoutSec != timeout {
			t.Errorf("%s: prazo %d, esperava %d (adendo 12.6)", p.ID, p.ReadyTimeoutSec, timeout)
		}
		if !slices.Equal(p.Manifests, service.ServicePresetManifests(p.ID)) {
			t.Errorf("%s: manifestos %v", p.ID, p.Manifests)
		}
		if p.Port != 8080 || p.ImageSizeMB <= 0 || p.Name == "" || len(p.Command) == 0 || p.MemoryMiB < service.MinServiceMemoryMiB {
			t.Errorf("%s: incompleta: %+v", p.ID, p)
		}
		// O serviço criado pela predefinição tem de passar no Validate.
		svc := service.MockService{Name: "s", Mode: service.MockServiceModePreset, Preset: p.ID, Image: p.Image, Command: p.Command,
			Install: p.Install, Port: p.Port, Env: p.Env, MemoryMiB: p.MemoryMiB, ReadyTimeoutSec: p.ReadyTimeoutSec, Files: p.Files}.Sanitized()
		if err := svc.Validate(); err != nil {
			t.Errorf("%s: o serviço da predefinição não valida: %v", p.ID, err)
		}
	}
	if !slices.Equal(ids, service.ServicePresetIDs()) {
		t.Fatalf("ids = %v", ids)
	}
	// Cópia nova a cada chamada.
	ps[0].Files[0].Content = "mexido"
	if presets()[0].Files[0].Content == "mexido" {
		t.Fatal("a predefinição devolvida é compartilhada")
	}
}

func TestExamplesReadPORTListenOn0000AndExposeRoutes(t *testing.T) {
	portRe := regexp.MustCompile(`PORT`)
	listenRe := regexp.MustCompile(`(?i)listen|serve\(|-S `)
	for _, p := range presets() {
		code := ""
		for _, f := range p.Files {
			code += f.Content
		}
		lines := strings.Count(code, "\n")
		if lines < 15 || lines > 45 {
			t.Errorf("%s: exemplo com %d linhas", p.ID, lines)
		}
		// O PHP lê a porta no comando (sh -c), não no código.
		target := code
		if p.ID == service.ServicePresetPHP {
			target = strings.Join(p.Command, " ")
		}
		if !portRe.MatchString(target) || !strings.Contains(target, "0.0.0.0") {
			t.Errorf("%s: não lê PORT ou não escuta em 0.0.0.0", p.ID)
		}
		for _, route := range []string{"/hello", "/events", "text/event-stream"} {
			if !strings.Contains(code, route) {
				t.Errorf("%s: sem %s", p.ID, route)
			}
		}
		if p.ID == service.ServicePresetBun && !strings.Contains(code, "/ws") {
			t.Errorf("%s: sem /ws", p.ID)
		}
		// A escuta nunca em localhost: ele pode resolver para ::1, que o
		// Resqui não alcança.
		for _, line := range strings.Split(code, "\n") {
			comment := strings.HasPrefix(strings.TrimSpace(line), "//") || strings.HasPrefix(strings.TrimSpace(line), "#")
			if !comment && listenRe.MatchString(line) && strings.Contains(line, "localhost") {
				t.Errorf("%s: escuta em localhost: %q", p.ID, line)
			}
		}
	}
}

func TestDepsDockerfileByPreset(t *testing.T) {
	cases := []struct {
		preset  string
		files   []service.ServiceFile
		install []string
		want    string
	}{
		{"node", []service.ServiceFile{{Path: "package.json"}}, nil,
			"FROM base:1\nWORKDIR /app\nCOPY package.json ./\nRUN [\"npm\",\"install\",\"--omit=dev\"]\n"},
		{"node", []service.ServiceFile{{Path: "package.json"}, {Path: "package-lock.json"}}, nil,
			"FROM base:1\nWORKDIR /app\nCOPY package.json package-lock.json ./\nRUN [\"npm\",\"ci\",\"--omit=dev\"]\n"},
		{"python", []service.ServiceFile{{Path: "requirements.txt"}}, nil,
			"FROM base:1\nWORKDIR /app\nCOPY requirements.txt ./\nRUN [\"pip\",\"install\",\"--no-cache-dir\",\"-r\",\"requirements.txt\"]\n"},
		{"bun", []service.ServiceFile{{Path: "package.json"}, {Path: "bun.lock"}}, nil,
			"FROM base:1\nWORKDIR /app\nCOPY package.json bun.lock ./\nRUN [\"bun\",\"install\",\"--production\"]\n"},
		{"go", []service.ServiceFile{{Path: "go.mod", Content: "module x\nrequire a v1\n"}, {Path: "go.sum"}}, nil,
			"FROM base:1\nWORKDIR /app\nCOPY go.mod go.sum ./\nRUN [\"go\",\"mod\",\"download\",\"all\"]\n"},
		{"python", []service.ServiceFile{{Path: "requirements.txt"}}, []string{"pip", "install", "-r", "requirements.txt", "; rm -rf /"},
			"FROM base:1\nWORKDIR /app\nCOPY requirements.txt ./\nRUN [\"pip\",\"install\",\"-r\",\"requirements.txt\",\"; rm -rf /\"]\n"},
	}
	for _, tc := range cases {
		svc := service.MockService{Mode: service.MockServiceModePreset, Preset: tc.preset, Workdir: "/app", Files: append(tc.files, service.ServiceFile{Path: "main.x"}), Install: tc.install}
		if got := depsDockerfile("base:1", svc); got != tc.want {
			t.Errorf("%s %v:\n%s\nesperava:\n%s", tc.preset, tc.files, got, tc.want)
		}
	}
}

func TestDepsDigestChangesWithManifestNotCode(t *testing.T) {
	base := service.MockService{ID: "s", Mode: service.MockServiceModePreset, Preset: "node", Workdir: "/app",
		Files: []service.ServiceFile{{Path: "package.json", Content: `{"a":1}`}, {Path: "server.js", Content: "1"}}}
	r := depsDigest("sha256:b", base)
	if len(r) != 16 || r != depsDigest("sha256:b", base) {
		t.Fatalf("resumo instável: %q", r)
	}
	codeOnly := base
	codeOnly.Files = []service.ServiceFile{{Path: "package.json", Content: `{"a":1}`}, {Path: "server.js", Content: "2"}, {Path: "novo.js"}}
	if depsDigest("sha256:b", codeOnly) != r {
		t.Fatal("o resumo mudou com o código")
	}
	for name, mutate := range map[string]func(*service.MockService){
		"manifesto": func(s *service.MockService) {
			s.Files = []service.ServiceFile{{Path: "package.json", Content: `{"a":2}`}}
		},
		"trava": func(s *service.MockService) {
			s.Files = append(s.Files, service.ServiceFile{Path: "package-lock.json"})
		},
		"instalação": func(s *service.MockService) { s.Install = []string{"npm", "i"} },
		"pasta":      func(s *service.MockService) { s.Workdir = "/srv" },
	} {
		s := base
		s.Files = slices.Clone(base.Files)
		mutate(&s)
		if depsDigest("sha256:b", s) == r {
			t.Errorf("o resumo não mudou com %s", name)
		}
	}
	if depsDigest("sha256:outra", base) == r {
		t.Error("o resumo não mudou com a base")
	}
}

func TestDockerfileDigestChangesWithAnyFileOrNetwork(t *testing.T) {
	svc := service.MockService{Mode: service.MockServiceModeDockerfile, Dockerfile: "Dockerfile",
		Files: []service.ServiceFile{{Path: "Dockerfile", Content: "FROM x"}, {Path: "a", Content: "1"}}}
	r := dockerfileDigest(svc)
	reversed := svc
	reversed.Files = []service.ServiceFile{svc.Files[1], svc.Files[0]}
	if dockerfileDigest(reversed) != r {
		t.Fatal("a ordem dos arquivos mudou o resumo")
	}
	execFile := svc
	execFile.Files = []service.ServiceFile{svc.Files[0], {Path: "a", Content: "1", Executable: true}}
	noNet := svc
	noNet.BuildNetwork = service.MockServiceNetworkNone
	if dockerfileDigest(execFile) == r || dockerfileDigest(noNet) == r {
		t.Fatal("o resumo não mudou com o executável ou com a rede da construção")
	}
}

func TestServiceTagIsStablePerService(t *testing.T) {
	tag := serviceTag("abc", "0123456789abcdef")
	if !regexp.MustCompile(`^resqui-svc-[0-9a-f]{12}:0123456789abcdef$`).MatchString(tag) || tag != serviceTag("abc", "0123456789abcdef") {
		t.Fatalf("etiqueta = %q", tag)
	}
	if strings.Split(tag, ":")[0] == strings.Split(serviceTag("abd", "x"), ":")[0] {
		t.Fatal("dois serviços no mesmo repositório")
	}
}

func TestGoPresetUsesVarTmpForCacheAndTmp(t *testing.T) {
	t.Parallel()
	p, ok := preset(service.ServicePresetGo)
	if !ok {
		t.Fatal("predefinição Go ausente")
	}
	envMap := func(vars []service.ServiceEnv) map[string]string {
		m := make(map[string]string, len(vars))
		for _, v := range vars {
			m[v.Name] = v.Value
		}
		return m
	}
	gotPreset := envMap(p.Env)
	if gotPreset["GOCACHE"] != "/var/tmp/go-cache" || gotPreset["GOTMPDIR"] != "/var/tmp" {
		t.Fatalf("env da predefinição Go = %v, quer GOCACHE=/var/tmp/go-cache e GOTMPDIR=/var/tmp", gotPreset)
	}

	// Serviços Go já salvos com GOCACHE=/tmp/go-cache ainda herdam GOTMPDIR=/var/tmp.
	saved := service.MockService{
		Mode:   service.MockServiceModePreset,
		Preset: service.ServicePresetGo,
		Port:   8080,
		Env:    []service.ServiceEnv{{Name: "GOCACHE", Value: "/tmp/go-cache"}},
	}
	merged := map[string]string{}
	for _, kv := range serviceEnv(saved) {
		merged[kv[0]] = kv[1]
	}
	if merged["GOTMPDIR"] != "/var/tmp" {
		t.Errorf("GOTMPDIR herdado = %q, quer /var/tmp (env=%v)", merged["GOTMPDIR"], merged)
	}
	if merged["GOCACHE"] != "/tmp/go-cache" {
		t.Errorf("GOCACHE explícito deveria ser preservado, obteve %q", merged["GOCACHE"])
	}
}

func TestDepsDockerfilePodmanQualifiesRef(t *testing.T) {
	t.Parallel()
	svc := service.MockService{
		Mode:    service.MockServiceModePreset,
		Preset:  service.ServicePresetNode,
		Image:   "node:lts-alpine",
		Workdir: "/app",
		Files:   []service.ServiceFile{{Path: "package.json", Content: "{}"}},
	}
	df := depsDockerfile("docker.io/library/node:lts-alpine", svc)
	if !strings.HasPrefix(df, "FROM docker.io/library/node:lts-alpine\n") {
		t.Fatalf("Dockerfile gerado inesperado:\n%s", df)
	}
}
