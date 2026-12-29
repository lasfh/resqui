package service

import (
	"encoding/json"
	"strings"
	"testing"
)

// validService é um serviço que passa em Validate depois de Sanitized: cada
// caso da tabela muda um campo dele.
func validService() MockService {
	return MockService{
		Name:   "node-1",
		Mode:   MockServiceModePreset,
		Preset: ServicePresetNode,
		Image:  "node:lts-alpine",
		Port:   8080,
		Files:  []ServiceFile{{Path: "server.js", Content: "console.log(1)"}},
	}
}

func TestSanitizedAppliesDefaults(t *testing.T) {
	s := MockService{Name: "  api ", Image: " node:lts-alpine ", Preset: " node ", Workdir: "/srv/app/", Env: []ServiceEnv{{Name: " A ", Value: " v "}}}.Sanitized()
	if s.Name != "api" || s.Image != "node:lts-alpine" || s.Preset != "node" {
		t.Errorf("espaços ficaram: %+v", s)
	}
	if s.Mode != MockServiceModePreset || s.CORS != MockServiceCORSResqui {
		t.Errorf("modo ou CORS sem padrão: %q %q", s.Mode, s.CORS)
	}
	if s.Workdir != "/srv/app" || s.MemoryMiB != 512 || s.CPUs != 1 || s.ReadyTimeoutSec != 30 || s.PathPrefix != "/" {
		t.Errorf("padrões: workdir %q memória %d cpus %v prazo %d prefixo %q", s.Workdir, s.MemoryMiB, s.CPUs, s.ReadyTimeoutSec, s.PathPrefix)
	}
	if s.Env[0].Name != "A" || s.Env[0].Value != " v " {
		t.Errorf("a variável perdeu o valor ou manteve o espaço no nome: %+v", s.Env[0])
	}
	if s.Dockerfile != "" {
		t.Errorf("Dockerfile fora do modo dockerfile: %q", s.Dockerfile)
	}
	if empty := (MockService{}).Sanitized(); empty.Workdir != "/app" {
		t.Errorf("workdir padrão = %q", empty.Workdir)
	}
	if d := (MockService{Mode: MockServiceModeDockerfile}).Sanitized(); d.Dockerfile != "Dockerfile" {
		t.Errorf("Dockerfile padrão = %q", d.Dockerfile)
	}
	// Um valor que a pessoa escolheu não é trocado pelo padrão.
	chosen := MockService{BuildNetwork: MockServiceNetworkNone, CORS: MockServiceCORSService,
		MemoryMiB: 256, CPUs: 0.5, ReadyTimeoutSec: 120, PathPrefix: "/auth"}.Sanitized()
	if chosen.BuildNetwork != "none" || chosen.CORS != "service" ||
		chosen.MemoryMiB != 256 || chosen.CPUs != 0.5 || chosen.ReadyTimeoutSec != 120 || chosen.PathPrefix != "/auth" {
		t.Errorf("o saneamento trocou o que a pessoa escolheu: %+v", chosen)
	}
}

func TestAutoBuildNetwork(t *testing.T) {
	cases := []struct {
		name    string
		service MockService
		want    bool
	}{
		{"node sem package.json", MockService{Preset: "node", Files: []ServiceFile{{Path: "server.js"}}}, false},
		{"node com package.json", MockService{Preset: "node", Files: []ServiceFile{{Path: "package.json", Content: "{}"}}}, true},
		{"package.json fora da raiz não conta", MockService{Preset: "node", Files: []ServiceFile{{Path: "web/package.json"}}}, false},
		{"bun com package.json", MockService{Preset: "bun", Files: []ServiceFile{{Path: "package.json"}}}, true},
		{"python com requirements.txt", MockService{Preset: "python", Files: []ServiceFile{{Path: "requirements.txt"}}}, true},
		{"go com go.mod", MockService{Preset: "go", Files: []ServiceFile{{Path: "go.mod", Content: "module x\n\nrequire a v1\n"}}}, true},
		{"php nunca", MockService{Preset: "php", Files: []ServiceFile{{Path: "composer.json"}}}, false},
		{"imagem pronta nunca", MockService{Mode: "image", Files: []ServiceFile{{Path: "package.json"}}}, false},
		{"dockerfile sempre", MockService{Mode: "dockerfile"}, true},
		{"none escrito com manifesto", MockService{Preset: "node", BuildNetwork: "none", Files: []ServiceFile{{Path: "package.json"}}}, false},
		{"internet escrita sem manifesto", MockService{Preset: "node", BuildNetwork: "internet"}, true},
		{"none escrito no dockerfile", MockService{Mode: "dockerfile", BuildNetwork: "none"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := c.service.Sanitized()
			if c.service.BuildNetwork == "" && s.BuildNetwork != MockServiceBuildNetworkAuto {
				t.Errorf("BuildNetwork = %q, queria auto", s.BuildNetwork)
			}
			if c.service.BuildNetwork != "" && s.BuildNetwork != c.service.BuildNetwork {
				t.Errorf("o saneamento trocou a escolha %q por %q", c.service.BuildNetwork, s.BuildNetwork)
			}
			if got := s.BuildNeedsInternet(); got != c.want {
				t.Errorf("BuildNeedsInternet() = %v, queria %v", got, c.want)
			}
		})
	}

	// Manifesto adicionado após a criação deve habilitar rede automaticamente no modo auto.
	s := MockService{Name: "api", Preset: "node", Image: "node:lts-alpine", Port: 8080,
		Files: []ServiceFile{{Path: "server.js", Content: "x"}}}.Sanitized()
	if s.NeedsBuild() || s.BuildNeedsInternet() {
		t.Fatalf("sem manifesto: NeedsBuild=%v BuildNeedsInternet=%v", s.NeedsBuild(), s.BuildNeedsInternet())
	}
	s.Files = append(s.Files, ServiceFile{Path: "package.json", Content: `{"dependencies":{"ws":"^8"}}`})
	s = s.Sanitized()
	if err := s.Validate(); err != nil || s.BuildNetwork != MockServiceBuildNetworkAuto || !s.NeedsBuild() || !s.BuildNeedsInternet() {
		t.Errorf("com o manifesto acrescentado: BuildNetwork=%q NeedsBuild=%v BuildNeedsInternet=%v Validate=%v",
			s.BuildNetwork, s.NeedsBuild(), s.BuildNeedsInternet(), err)
	}
}

func TestServiceValidate(t *testing.T) {
	repeatA := func(n int) string { return strings.Repeat("a", n) }
	makeFiles := func(n int) []ServiceFile {
		fs := make([]ServiceFile, n)
		for i := range fs {
			fs[i] = ServiceFile{Path: "f" + strings.Repeat("x", i%7) + "/" + string(rune('a'+i%26)) + repeatA(i/26), Content: "x"}
		}
		return fs
	}
	cases := []struct {
		name   string
		mutate func(*MockService)
		want   string // trecho da mensagem; vazio = passa
		after  bool   // muda depois do Sanitized (para testar o valor cru)
	}{
		{"válido", func(*MockService) {}, "", false},
		{"nome vazio", func(s *MockService) { s.Name = "" }, "o nome do serviço", false},
		{"nome com maiúscula", func(s *MockService) { s.Name = "Api" }, "o nome do serviço", false},
		{"nome com espaço no meio", func(s *MockService) { s.Name = "a b" }, "o nome do serviço", false},
		{"nome começando por hífen", func(s *MockService) { s.Name = "-a" }, "o nome do serviço", false},
		{"nome com 48", func(s *MockService) { s.Name = repeatA(48) }, "", false},
		{"nome com 49", func(s *MockService) { s.Name = repeatA(49) }, "o nome do serviço", false},
		{"modo desconhecido", func(s *MockService) { s.Mode = "pasta" }, "modo de serviço desconhecido", false},
		{"predefinição desconhecida", func(s *MockService) { s.Preset = "ruby" }, "predefinição desconhecida", false},
		{"predefinição vazia no modo preset", func(s *MockService) { s.Preset = "" }, "predefinição desconhecida", false},
		{"predefinição no modo image", func(s *MockService) { s.Mode = "image" }, "a predefinição só vale no modo preset", false},
		{"modo image", func(s *MockService) { s.Mode = "image"; s.Preset = "" }, "", false},
		{"imagem vazia no preset", func(s *MockService) { s.Image = "" }, "informe a imagem", false},
		{"imagem vazia no image", func(s *MockService) { s.Mode = "image"; s.Preset = ""; s.Image = "" }, "informe a imagem", false},
		{"imagem começando por hífen", func(s *MockService) { s.Image = "--privileged" }, "imagem inválida", false},
		{"imagem com espaço", func(s *MockService) { s.Image = "node lts" }, "imagem inválida", false},
		{"imagem por resumo", func(s *MockService) { s.Image = "registry.example:5000/a/b@sha256:" + strings.Repeat("0", 64) }, "", false},
		{"imagem com 256", func(s *MockService) { s.Image = repeatA(256) }, "a imagem passa do limite", false},
		{"dockerfile sem imagem", func(s *MockService) {
			s.Mode, s.Preset, s.Image, s.Dockerfile = "dockerfile", "", "", "Dockerfile"
			s.Files = []ServiceFile{{Path: "Dockerfile", Content: "FROM scratch"}}
		}, "", false},
		{"dockerfile que não está nos arquivos", func(s *MockService) {
			s.Mode, s.Preset, s.Dockerfile = "dockerfile", "", "build/Dockerfile"
		}, "não está entre os arquivos", false},
		{"comando com 64", func(s *MockService) { s.Command = make([]string, 64) }, "", false},
		{"comando com 65", func(s *MockService) { s.Command = make([]string, 65) }, "o comando pode ter até 64", false},
		{"comando grande", func(s *MockService) { s.Command = []string{repeatA(4097)} }, "o comando passa do limite de 4 KiB", false},
		{"comando com NUL", func(s *MockService) { s.Command = []string{"a\x00b"} }, "o comando não pode ter o caractere NUL", false},
		{"instalação com 65", func(s *MockService) { s.Install = make([]string, 65) }, "o comando de instalação pode ter até", false},
		{"instalação grande", func(s *MockService) { s.Install = []string{repeatA(2049), repeatA(2048)} }, "o comando de instalação passa do limite", false},
		{"instalação com NUL", func(s *MockService) { s.Install = []string{"\x00"} }, "o comando de instalação não pode ter", false},
		{"entrypoint sem comando", func(s *MockService) { s.OverrideEntrypoint = true }, "trocar o entrypoint exige um comando", false},
		{"entrypoint com programa vazio", func(s *MockService) { s.OverrideEntrypoint = true; s.Command = []string{"", "x"} }, "trocar o entrypoint", false},
		{"entrypoint com comando", func(s *MockService) { s.OverrideEntrypoint = true; s.Command = []string{"/bin/sh", "-c", "x"} }, "", false},
		{"porta zero", func(s *MockService) { s.Port = 0 }, "a porta do serviço", false},
		{"porta 65536", func(s *MockService) { s.Port = 65536 }, "a porta do serviço", false},
		{"porta 65535", func(s *MockService) { s.Port = 65535 }, "", false},
		{"prefixo com dois segmentos", func(s *MockService) { s.PathPrefix = "/api/v1.2_~-x" }, "", false},
		{"prefixo sem barra", func(s *MockService) { s.PathPrefix = "api" }, "prefixo inválido", false},
		{"prefixo com barra no fim", func(s *MockService) { s.PathPrefix = "/api/" }, "prefixo inválido", false},
		{"prefixo com segmento vazio", func(s *MockService) { s.PathPrefix = "/a//b" }, "prefixo inválido", false},
		{"prefixo com ..", func(s *MockService) { s.PathPrefix = "/a/.." }, "prefixo inválido", false},
		{"prefixo com .", func(s *MockService) { s.PathPrefix = "/." }, "prefixo inválido", false},
		{"prefixo com caractere fora", func(s *MockService) { s.PathPrefix = "/a%20b" }, "prefixo inválido", false},
		{"prefixo com 129", func(s *MockService) { s.PathPrefix = "/" + repeatA(128) }, "prefixo inválido", false},
		{"prefixo com 128", func(s *MockService) { s.PathPrefix = "/" + repeatA(127) }, "", false},
		{"CORS desconhecido", func(s *MockService) { s.CORS = "ambos" }, "CORS desconhecido", true},
		{"rede da construção desconhecida", func(s *MockService) { s.BuildNetwork = "bridge" }, "rede da construção desconhecida: \"bridge\" (use auto, none ou internet)", true},
		{"rede da construção auto", func(s *MockService) { s.BuildNetwork = "auto" }, "", true},
		{"rede da construção none", func(s *MockService) { s.BuildNetwork = "none" }, "", true},
		{"rede da construção internet", func(s *MockService) { s.BuildNetwork = "internet" }, "", true},
		{"rede da construção vazia sem saneamento", func(s *MockService) { s.BuildNetwork = "" }, "rede da construção desconhecida", true},
		{"pasta relativa", func(s *MockService) { s.Workdir = "app" }, "pasta de trabalho inválida", true},
		{"pasta raiz", func(s *MockService) { s.Workdir = "/" }, "pasta de trabalho inválida", true},
		{"pasta com ..", func(s *MockService) { s.Workdir = "/app/../etc" }, "pasta de trabalho inválida", true},
		{"pasta suja", func(s *MockService) { s.Workdir = "/app//x" }, "pasta de trabalho inválida", true},
		{"pasta com quebra de linha", func(s *MockService) { s.Workdir = "/app\nx" }, "pasta de trabalho inválida", true},
		{"pasta com 257", func(s *MockService) { s.Workdir = "/" + repeatA(256) }, "pasta de trabalho inválida", true},
		{"pasta /tmp", func(s *MockService) { s.Workdir = "/tmp" }, "não pode ficar em /tmp", true},
		{"pasta dentro de /tmp", func(s *MockService) { s.Workdir = "/tmp/app" }, "não pode ficar em /tmp", true},
		{"pasta dentro de /proc", func(s *MockService) { s.Workdir = "/proc/x" }, "não pode ficar em /proc", true},
		{"pasta dentro de /sys", func(s *MockService) { s.Workdir = "/sys/app" }, "não pode ficar em /sys", true},
		{"pasta dentro de /dev", func(s *MockService) { s.Workdir = "/dev/shm/app" }, "não pode ficar em /dev", true},
		{"pasta que só começa com tmp", func(s *MockService) { s.Workdir = "/tmpapp" }, "", true},
		{"pasta com tmp no meio", func(s *MockService) { s.Workdir = "/srv/tmp/app" }, "", true},
		{"variáveis demais", func(s *MockService) {
			for i := range 65 {
				s.Env = append(s.Env, ServiceEnv{Name: "V" + strings.Repeat("A", i)})
			}
		}, "até 64 variáveis", false},
		{"nome de variável começando por número", func(s *MockService) { s.Env = []ServiceEnv{{Name: "1A"}} }, "nome de variável inválido", false},
		{"nome de variável com hífen", func(s *MockService) { s.Env = []ServiceEnv{{Name: "A-B"}} }, "nome de variável inválido", false},
		{"nome de variável com 129", func(s *MockService) { s.Env = []ServiceEnv{{Name: repeatA(129)}} }, "nome de variável inválido", false},
		{"PORT", func(s *MockService) { s.Env = []ServiceEnv{{Name: "PORT", Value: "1"}} }, "o Resqui define a variável PORT", false},
		{"HOME", func(s *MockService) { s.Env = []ServiceEnv{{Name: "HOME"}} }, "o Resqui define a variável HOME", false},
		{"RESQUI_", func(s *MockService) { s.Env = []ServiceEnv{{Name: "RESQUI_X"}} }, "o Resqui define a variável RESQUI_X", false},
		{"variável repetida", func(s *MockService) { s.Env = []ServiceEnv{{Name: "A"}, {Name: "A"}} }, "aparece mais de uma vez", false},
		{"valor grande", func(s *MockService) { s.Env = []ServiceEnv{{Name: "A", Value: repeatA(8193)}} }, "passa do limite de 8 KiB", false},
		{"valor com quebra de linha", func(s *MockService) { s.Env = []ServiceEnv{{Name: "A", Value: "x\nB=1"}} }, "quebra de linha", false},
		{"valor com retorno de carro", func(s *MockService) { s.Env = []ServiceEnv{{Name: "A", Value: "x\r"}} }, "quebra de linha", false},
		{"valor com NUL", func(s *MockService) { s.Env = []ServiceEnv{{Name: "A", Value: "x\x00"}} }, "quebra de linha", false},
		{"valor com = e espaço", func(s *MockService) { s.Env = []ServiceEnv{{Name: "A", Value: "a=b c", Secret: true}} }, "", false},
		{"usuário uid:gid", func(s *MockService) { s.User = "1000:1000" }, "", false},
		{"usuário 0:0", func(s *MockService) { s.User = "0:0" }, "", false},
		{"usuário por nome", func(s *MockService) { s.User = "node" }, "usuário inválido", false},
		{"usuário grande demais", func(s *MockService) { s.User = "9999999999" }, "usuário inválido", false},
		{"usuário 0", func(s *MockService) { s.User = "0" }, "", false},
		{"usuário com zero à esquerda", func(s *MockService) { s.User = "065533:0" }, "", false},
		{"memória 127", func(s *MockService) { s.MemoryMiB = 127 }, "a memória do serviço", false},
		{"memória 4097", func(s *MockService) { s.MemoryMiB = 4097 }, "a memória do serviço", false},
		{"memória 4096", func(s *MockService) { s.MemoryMiB = 4096 }, "", false},
		{"CPU 0,2", func(s *MockService) { s.CPUs = 0.2 }, "as CPUs do serviço", false},
		{"CPU 4,25", func(s *MockService) { s.CPUs = 4.25 }, "as CPUs do serviço", false},
		{"CPU 1,3", func(s *MockService) { s.CPUs = 1.3 }, "as CPUs do serviço", false},
		{"CPU 0,25", func(s *MockService) { s.CPUs = 0.25 }, "", false},
		{"CPU 3,75", func(s *MockService) { s.CPUs = 3.75 }, "", false},
		{"CPU negativa", func(s *MockService) { s.CPUs = -1 }, "as CPUs do serviço", false},
		{"prazo 301", func(s *MockService) { s.ReadyTimeoutSec = 301 }, "o prazo para o serviço", false},
		{"prazo negativo", func(s *MockService) { s.ReadyTimeoutSec = -1 }, "o prazo para o serviço", false},
		{"prazo 300", func(s *MockService) { s.ReadyTimeoutSec = 300 }, "", false},
		{"500 arquivos", func(s *MockService) { s.Files = makeFiles(500) }, "", false},
		{"501 arquivos", func(s *MockService) { s.Files = makeFiles(501) }, "até 500 arquivos", false},
		{"arquivo de 1 MiB", func(s *MockService) { s.Files = []ServiceFile{{Path: "a", Content: repeatA(1 << 20)}} }, "", false},
		{"arquivo acima de 1 MiB", func(s *MockService) { s.Files = []ServiceFile{{Path: "a", Content: repeatA(1<<20 + 1)}} }, "passa do limite de 1 MiB", false},
		{"arquivos acima de 8 MiB", func(s *MockService) {
			s.Files = nil
			for i := range 9 {
				s.Files = append(s.Files, ServiceFile{Path: "a" + string(rune('0'+i)), Content: repeatA(1 << 20)})
			}
		}, "passam do limite de 8 MiB", false},
		{"caminho absoluto", func(s *MockService) { s.Files = []ServiceFile{{Path: "/etc/passwd"}} }, "caminho de arquivo inválido", false},
		{"caminho com ..", func(s *MockService) { s.Files = []ServiceFile{{Path: "a/../../x"}} }, "caminho de arquivo inválido", false},
		{"caminho com .", func(s *MockService) { s.Files = []ServiceFile{{Path: "./a"}} }, "caminho de arquivo inválido", false},
		{"caminho com barra invertida", func(s *MockService) { s.Files = []ServiceFile{{Path: `a\b`}} }, "caminho de arquivo inválido", false},
		{"caminho com segmento vazio", func(s *MockService) { s.Files = []ServiceFile{{Path: "a//b"}} }, "caminho de arquivo inválido", false},
		{"caminho com barra no fim", func(s *MockService) { s.Files = []ServiceFile{{Path: "a/"}} }, "caminho de arquivo inválido", false},
		{"caminho vazio", func(s *MockService) { s.Files = []ServiceFile{{Path: ""}} }, "caminho de arquivo inválido", false},
		{"caminho com NUL", func(s *MockService) { s.Files = []ServiceFile{{Path: "a\x00"}} }, "caminho de arquivo inválido", false},
		{"caminho com quebra de linha", func(s *MockService) { s.Files = []ServiceFile{{Path: "a\nb"}} }, "caminho de arquivo inválido", false},
		{"caminho com 257 bytes", func(s *MockService) { s.Files = []ServiceFile{{Path: repeatA(257)}} }, "caminho de arquivo inválido", false},
		{"caminho com 256 bytes", func(s *MockService) { s.Files = []ServiceFile{{Path: repeatA(256)}} }, "", false},
		{"caminho em subpasta com acento", func(s *MockService) { s.Files = []ServiceFile{{Path: "src/ação.ts"}} }, "", false},
		{"caminho repetido na caixa", func(s *MockService) {
			s.Files = []ServiceFile{{Path: "Server.js"}, {Path: "server.js"}}
		}, "aparece mais de uma vez", false},
		{"arquivo e pasta com o mesmo caminho", func(s *MockService) {
			s.Files = []ServiceFile{{Path: "src", Content: "x"}, {Path: "src/a.js", Content: "y"}}
		}, `o caminho "src" é arquivo e também a pasta de "src/a.js"`, false},
		{"arquivo e pasta na outra ordem", func(s *MockService) {
			s.Files = []ServiceFile{{Path: "lib/util.js"}, {Path: "lib"}}
		}, `o caminho "lib" é arquivo e também a pasta de "lib/util.js"`, false},
		{"arquivo e pasta só na caixa", func(s *MockService) {
			s.Files = []ServiceFile{{Path: "Src"}, {Path: "src/a.js"}}
		}, `o caminho "Src" é arquivo e também a pasta de "src/a.js"`, false},
		{"arquivo e pasta mais fundo", func(s *MockService) {
			s.Files = []ServiceFile{{Path: "a/b"}, {Path: "a/b/c/d.js"}}
		}, `o caminho "a/b" é arquivo e também a pasta de "a/b/c/d.js"`, false},
		{"pasta com nome de arquivo parecido", func(s *MockService) {
			s.Files = []ServiceFile{{Path: "src.js"}, {Path: "src/a.js"}, {Path: "srcx/b.js"}}
		}, "", false},
		{"conteúdo que não é UTF-8", func(s *MockService) { s.Files = []ServiceFile{{Path: "a", Content: "\xff\xfe"}} }, "não é texto UTF-8", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := validService()
			if c.after {
				s = s.Sanitized()
				c.mutate(&s)
			} else {
				c.mutate(&s)
				s = s.Sanitized()
			}
			err := s.Validate()
			if c.want == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, queria nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Validate() = %v, queria %q", err, c.want)
			}
		})
	}
}

// No PUT, nil mantém o que está gravado e lista vazia limpa.
func TestSanitizedCleansAITargets(t *testing.T) {
	input := []string{" r2 ", "r1", "", "  ", "r2", "r3", "r1 "}
	s := MockService{AITargets: input}.Sanitized()
	if got := strings.Join(s.AITargets, ","); got != "r2,r1,r3" {
		t.Errorf("AITargets = %q, queria r2,r1,r3", got)
	}
	if input[0] != " r2 " {
		t.Errorf("o saneamento mexeu na lista de quem chamou: %q", input)
	}
	if nilSvc := (MockService{}).Sanitized(); nilSvc.AITargets != nil {
		t.Errorf("nil virou %#v", nilSvc.AITargets)
	}
	for _, empty := range [][]string{{}, {"", " "}} {
		s := MockService{AITargets: empty}.Sanitized()
		if s.AITargets == nil || len(s.AITargets) != 0 {
			t.Errorf("%q virou %#v, queria a lista vazia", empty, s.AITargets)
		}
	}
}

// TestValidateAITargets: o teto é o de uma geração (20) e cada id tem
// até 64 bytes, sem espaço nem caractere de controle. Se a requisição existe
// não é conferido.
func TestValidateAITargets(t *testing.T) {
	ids := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = strings.Repeat("a", 31) + string(rune('A'+i))
		}
		return out
	}
	for _, c := range []struct {
		name    string
		targets []string
		want    string
	}{
		{"nenhum", nil, ""},
		{"lista vazia", []string{}, ""},
		{"20 ids", ids(MaxServiceAITargets), ""},
		{"id de 64 bytes", []string{strings.Repeat("f", MaxServiceAITargetBytes)}, ""},
		{"21 ids", ids(MaxServiceAITargets + 1), "o serviço pode guardar até 20 alvos da geração com IA"},
		{"id de 65 bytes", []string{strings.Repeat("f", MaxServiceAITargetBytes+1)}, "alvo da geração inválido"},
		{"id com espaço", []string{"r 1"}, "alvo da geração inválido: \"r 1\""},
		{"id com tabulação", []string{"r\t1"}, "alvo da geração inválido"},
		{"id com caractere de controle", []string{"r\x001"}, "alvo da geração inválido"},
		{"id com DEL", []string{"r\x7f"}, "alvo da geração inválido"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := validService()
			s.AITargets = c.targets
			err := s.Sanitized().Validate()
			if c.want == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, queria nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Validate() = %v, queria %q", err, c.want)
			}
		})
	}
}

// TestValidateTruncatesMessageValue: o valor de fora que volta numa
// mensagem tem teto — um arquivo importado pode trazer um nome de megabytes.
func TestValidateTruncatesMessageValue(t *testing.T) {
	s := validService().Sanitized()
	s.Preset = strings.Repeat("x", 1<<20)
	err := s.Validate()
	if err == nil || len(err.Error()) > 300 || !strings.Contains(err.Error(), "…") {
		t.Fatalf("mensagem sem corte: %d bytes", len(err.Error()))
	}
}

// TestValidateServiceImageRef: a referência que chega sozinha (o
// "Verificar" da tela e o download) passa pela regra da imagem do serviço —
// as duas vão do mesmo jeito ao CLI do motor.
func TestValidateServiceImageRef(t *testing.T) {
	for _, c := range []struct {
		ref, want string
	}{
		{"python:3-alpine", ""},
		{"ghcr.io/dono/api@sha256:0123abcd", ""},
		{"localhost:5000/x/y:1.0", ""},
		{"", "informe a imagem"},
		{"--privileged", "imagem inválida"},
		{"-x", "imagem inválida"},
		{"node lts", "imagem inválida"},
		{"node\n:lts", "imagem inválida"},
		{strings.Repeat("a", MaxServiceImageBytes+1), "passa do limite"},
	} {
		err := ValidateServiceImageRef(c.ref)
		if c.want == "" {
			if err != nil {
				t.Errorf("%q: %v", c.ref, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q = %v, queria %q", c.ref, err, c.want)
		}
	}
}

// TestKnownPresets fixa a lista compartilhada com
// internal/adapter/outbound/containerservice.
func TestKnownPresets(t *testing.T) {
	if got := strings.Join(ServicePresetIDs(), ","); got != "node,python,bun,php,go" {
		t.Errorf("ServicePresetIDs() = %s", got)
	}
	list := ServicePresetIDs()
	list[0] = "mudado"
	if ServicePresetIDs()[0] != "node" {
		t.Error("quem lê a lista consegue mudá-la")
	}
	for _, p := range ServicePresetIDs() {
		s := validService()
		s.Preset = p
		if err := s.Sanitized().Validate(); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}

// TestServiceStatesAndReasons fixa os valores que vão no JSON e que a tela
// (web/src/lib/servicos-types.ts) espelha.
func TestServiceStatesAndReasons(t *testing.T) {
	if got := strings.Join(ServiceStates(), ","); got != "stopped,sleeping,needs-approval,untrusted,no-engine,needs-image,pulling,building,starting,ready,exited,failed,limit" {
		t.Errorf("ServiceStates() = %s", got)
	}
	reasons := []string{ServiceReasonExit, ServiceReasonMemory, ServiceReasonNotListening,
		ServiceReasonEngineRefused, ServiceReasonBuild, ServiceReasonNoBuildx,
		ServiceReasonPullAuth, ServiceReasonPullLimit, ServiceReasonPullNotFound, ServiceReasonPull}
	if got := strings.Join(reasons, ","); got != "exit,memory,not-listening,engine-refused,build,no-buildx,pull-auth,pull-limit,pull-not-found,pull" {
		t.Errorf("motivos = %s", got)
	}
}

// TestServiceJSON fixa o contrato JSON e aceita datas em branco de rascunhos.
func TestServiceJSON(t *testing.T) {
	var s MockService
	body := `{"id":"","collectionId":"c1","name":"api","enabled":true,"approved":false,"position":1,"mode":"preset",
		"preset":"node","image":"node:lts-alpine","install":["npm","ci"],"command":["node","server.js"],"overrideEntrypoint":true,
		"port":8080,"pathPrefix":"/api","stripPrefix":true,"cors":"service","workdir":"/app",
		"env":[{"name":"A","value":"1","secret":true}],"buildNetwork":"none","user":"1000",
		"memoryMiB":256,"cpus":0.5,"readyTimeoutSec":60,"files":[{"path":"a.js","content":"x","executable":true,"size":1}],
		"aiTargets":["r1","r2"],"createdAt":"","updatedAt":""}`
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		t.Fatalf("o rascunho com datas em branco foi recusado: %v", err)
	}
	if !s.Enabled || s.Approved || s.Position != 1 || s.Install[1] != "ci" || !s.OverrideEntrypoint || !s.StripPrefix ||
		s.CORS != "service" || !s.Env[0].Secret || s.BuildNetwork != "none" || s.User != "1000" ||
		s.MemoryMiB != 256 || s.CPUs != 0.5 || s.ReadyTimeoutSec != 60 || !s.Files[0].Executable || s.Files[0].Size != 1 ||
		strings.Join(s.AITargets, ",") != "r1,r2" {
		t.Errorf("campos lidos errado: %+v", s)
	}
	b, err := json.Marshal(MockService{Name: "a"})
	if err != nil {
		t.Fatal(err)
	}
	for _, absent := range []string{`"preset"`, `"dockerfile"`, `"install"`, `"command"`, `"overrideEntrypoint"`, `"stripPrefix"`, `"env"`, `"user"`, `"files"`, `"aiTargets"`} {
		if strings.Contains(string(b), absent) {
			t.Errorf("%s saiu vazio: %s", absent, b)
		}
	}
}
