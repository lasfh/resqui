package portable

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// testSecretValue é o valor da variável secreta dos serviços de teste: o que
// não pode aparecer em arquivo exportado nenhum. Não é segredo de verdade.
const testSecretValue = "valor-que-nao-pode-sair"

// testServices monta dois serviços como o banco os devolve (saneados, com
// id, coleção, datas, ligados e aprovados): uma predefinição com dependências
// e um Dockerfile próprio com tudo o que não é padrão.
func testServices() []service.MockService {
	when := shared.NewTimestamp(time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC))
	node := service.MockService{
		ID: "s1", CollectionID: "c1", Name: "api", Enabled: true, Approved: true, Position: 1,
		Mode: service.MockServiceModePreset, Preset: service.ServicePresetNode, Image: "node:lts-alpine",
		Port: 8080, PathPrefix: "/",
		Env: []service.ServiceEnv{
			{Name: "NODE_ENV", Value: "development"},
			{Name: "DB_PASS", Value: testSecretValue, Secret: true},
		},
		Files: []service.ServiceFile{
			{Path: "package.json", Content: `{"dependencies":{"ws":"^8"}}`},
			{Path: "server.js", Content: "require('http').createServer((q, s) => s.end('oi')).listen(process.env.PORT)\n"},
		},
		// Alvos da geração com IA são ids locais e não saem no arquivo.
		AITargets: []string{"r1", "r2"},
		CreatedAt: when, UpdatedAt: when,
	}.Sanitized()
	auth := service.MockService{
		ID: "s2", CollectionID: "c1", Name: "auth", Enabled: false, Approved: true, Position: 2,
		Mode: service.MockServiceModeDockerfile, Dockerfile: "build/Dockerfile",
		Command: []string{"/srv/bin/run.sh", "--porta", "9000"}, OverrideEntrypoint: true,
		Port: 9000, PathPrefix: "/auth/v1", StripPrefix: true, CORS: service.MockServiceCORSService,
		Workdir: "/srv", BuildNetwork: service.MockServiceNetworkNone,
		User: "1000:1000", MemoryMiB: 256, CPUs: 0.5, ReadyTimeoutSec: 60,
		Files: []service.ServiceFile{
			{Path: "bin/run.sh", Content: "#!/bin/sh\nexec /srv/servidor\n", Executable: true},
			{Path: "build/Dockerfile", Content: "FROM alpine\nCOPY . /srv\n"},
		},
		CreatedAt: when, UpdatedAt: when,
	}.Sanitized()
	return []service.MockService{node, auth}
}

// collectionWithServices é a coleção mínima com os dois serviços de teste.
func collectionWithServices() Source {
	return Source{
		Collection: &collection.Collection{ID: "c1", Name: "Serviços", Options: collection.DefaultRunOptions()},
		Services:   testServices(),
	}
}

// stripMachineFields é o serviço como deve voltar de um arquivo: sem id,
// coleção, posição, datas e alvos da geração com IA, desligado, não aprovado
// e sem o valor dos segredos.
func stripMachineFields(svc service.MockService) service.MockService {
	svc.ID, svc.CollectionID, svc.Position = "", "", 0
	svc.Enabled, svc.Approved = false, false
	svc.CreatedAt, svc.UpdatedAt = shared.Timestamp{}, shared.Timestamp{}
	svc.AITargets = nil
	if svc.Env != nil {
		env := make([]service.ServiceEnv, len(svc.Env))
		for i, e := range svc.Env {
			if e.Secret {
				e.Value = ""
			}
			env[i] = e
		}
		svc.Env = env
	}
	return svc
}

// TestServicesRoundTrip: uma coleção com dois serviços e arquivos sai no
// formato 3 e volta, pelo JSON, com a mesma configuração e os mesmos arquivos
// — menos o que é desta máquina e o valor do segredo.
func TestServicesRoundTrip(t *testing.T) {
	src := collectionWithServices()
	doc := Export(src, nil)
	if doc.Format != FormatServices {
		t.Fatalf("formato = %q, quer %q", doc.Format, FormatServices)
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Decode(b)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if _, err := Validate(decoded); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(decoded.Services) != len(src.Services) {
		t.Fatalf("voltaram %d serviços, quer %d", len(decoded.Services), len(src.Services))
	}
	for i, s := range decoded.Services {
		got, want := s.ToService(), stripMachineFields(src.Services[i])
		if !reflect.DeepEqual(got, want) {
			t.Errorf("serviço %d:\n got %+v\nquer %+v", i, got, want)
		}
	}
}

// TestAITargetsNotExportedOrImported garante que o mapeamento explícito de
// ServiceFrom e ToService mantém AITargets fora do arquivo exportado.
func TestAITargetsNotExportedOrImported(t *testing.T) {
	src := collectionWithServices()
	if len(src.Services[0].AITargets) == 0 {
		t.Fatal("o serviço de teste perdeu os alvos: o teste não prova nada")
	}
	b, err := json.Marshal(Export(src, nil))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte(`"aiTargets"`)) || bytes.Contains(b, []byte(`"r1"`)) {
		t.Errorf("os alvos da geração saíram no arquivo: %s", b)
	}
	decoded, err := Decode(b)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	for _, s := range decoded.Services {
		if svc := s.ToService(); svc.AITargets != nil {
			t.Errorf("%s voltou com alvos: %q", svc.Name, svc.AITargets)
		}
	}
}

// TestWithoutServicesStaysVersion2: sem serviço — nem a lista vazia que
// o repositório devolve — o formato não sobe, e o JSON não ganha a chave nova
// (o arquivo inteiro está fixado em TestGoldenFormat).
func TestWithoutServicesStaysVersion2(t *testing.T) {
	for _, services := range [][]service.MockService{nil, {}} {
		src := collectionWithServices()
		src.Services = services
		doc := Export(src, nil)
		if doc.Format != Format || Format != "resqui/collection@2" {
			t.Errorf("formato = %q, quer resqui/collection@2", doc.Format)
		}
		b, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte(`"services"`)) {
			t.Errorf("o arquivo sem serviço não pode ter a chave services: %s", b)
		}
	}
}

// TestServiceSecretNotExported: o valor da variável secreta não vai no arquivo
// — nem vazio com a chave —, e o da variável comum vai.
func TestServiceSecretNotExported(t *testing.T) {
	src := collectionWithServices()
	b, err := json.Marshal(Export(src, nil))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte(testSecretValue)) {
		t.Fatalf("o valor secreto saiu no arquivo")
	}
	if !bytes.Contains(b, []byte(`{"name":"DB_PASS","secret":true}`)) {
		t.Errorf("a variável secreta deveria sair só com nome e marca: %s", b)
	}
	if !bytes.Contains(b, []byte(`{"name":"NODE_ENV","value":"development"}`)) {
		t.Errorf("a variável comum deveria sair com o valor: %s", b)
	}
	if src.Services[0].Env[1].Value != testSecretValue {
		t.Error("a exportação não pode mexer no serviço de origem")
	}
}

// TestGoldenFormatWithServices fixa a forma dos serviços no
// resqui/collection@3, como TestGoldenFormat fixa a do @2.
func TestGoldenFormatWithServices(t *testing.T) {
	got, err := json.MarshalIndent(Export(collectionWithServices(), nil), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	const file = "testdata/exportado-servicos.resqui.json"
	if *updateGolden {
		if err := os.WriteFile(file, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("ler o arquivo dourado (gere com -atualizar): %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("a exportação dos serviços mudou de forma; confira e regrave com -atualizar:\n%s", got)
	}
}

// TestValidateAppliesServiceLimits: cada linha é um arquivo que um Resqui
// não deveria gravar, com o pedaço da frase que diz por quê.
func TestValidateAppliesServiceLimits(t *testing.T) {
	valid := func(name, prefix string) Service {
		return Service{Name: name, Mode: service.MockServiceModeImage, Image: "redis:7", Port: 6379, PathPrefix: prefix}
	}
	four := []Service{valid("a", "/"), valid("b", "/b"), valid("c", "/c"), valid("d", "/d")}
	with := func(i int, mutate func(*Service)) []Service {
		out := make([]Service, len(four))
		copy(out, four)
		mutate(&out[i])
		return out
	}
	mega := strings.Repeat("a", service.MaxServiceFileBytes)
	var nine []ServiceFile
	for i := range 9 {
		nine = append(nine, ServiceFile{Path: fmt.Sprintf("dados/%d.txt", i), Content: mega})
	}

	cases := []struct {
		name     string
		services []Service
		wantErr  string
	}{
		{"quatro serviços", four, ""},
		{"cinco serviços", append(four[:4:4], valid("e", "/e")), "no máximo 4"},
		{"caminho que sobe", with(1, func(s *Service) { s.Files = []ServiceFile{{Path: "../x", Content: "x"}} }), `no serviço 2 do arquivo ("b"): caminho de arquivo inválido: "../x"`},
		{"caminho absoluto", with(0, func(s *Service) { s.Files = []ServiceFile{{Path: "/etc/x", Content: "x"}} }), "caminho de arquivo inválido"},
		{"9 MiB de arquivos", with(2, func(s *Service) { s.Files = nine }), "passam do limite de 8 MiB"},
		{"nome repetido", with(3, func(s *Service) { s.Name = " a " }), `dois serviços do arquivo se chamam "a"`},
		// O prefixo vazio vira "/" no saneamento, e aí é o mesmo do "a".
		{"prefixo repetido", with(1, func(s *Service) { s.PathPrefix = "" }), `os serviços "a" e "b" do arquivo atendem o mesmo prefixo "/"`},
		{"usuário por nome", with(0, func(s *Service) { s.User = "node" }), "usuário inválido"},
		{"variável do Resqui", with(0, func(s *Service) { s.Env = []ServiceEnv{{Name: "PORT", Value: "1"}} }), "o Resqui define a variável PORT"},
		{"modo desconhecido", with(0, func(s *Service) { s.Mode = "vm" }), "modo de serviço desconhecido"},
		{"imagem que vira flag", with(0, func(s *Service) { s.Image = "--privileged" }), "imagem inválida"},
		{"nome enorme cortado na frase", with(0, func(s *Service) { s.Name = strings.Repeat("x", 1000) }), `("` + strings.Repeat("x", 64) + `…")`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Validate(Collection{Name: "X", Services: tc.services})
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("erro inesperado: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("erro = %v, quer conter %q", err, tc.wantErr)
			}
		})
	}
}

// TestDecodeReadsVersion3File: o arquivo escrito à mão, na forma que a
// documentação mostra, é lido com os padrões do serviço preenchidos na
// gravação, e não no arquivo.
func TestDecodeReadsVersion3File(t *testing.T) {
	c, err := Decode([]byte(`{
	  "format": "resqui/collection@3",
	  "name": "Com servidor",
	  "services": [
	    {"name": "py", "mode": "preset", "preset": "python", "image": "python:3-alpine", "port": 8000,
	     "pathPrefix": "/py", "env": [{"name": "TOKEN", "secret": true}],
	     "files": [{"path": "server.py", "content": "print('oi')"}]}
	  ],
	  "items": []
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Validate(c); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(c.Services) != 1 {
		t.Fatalf("serviços = %+v", c.Services)
	}
	svc := c.Services[0].ToService()
	if svc.Enabled || svc.Approved || svc.Preset != service.ServicePresetPython || len(svc.Files) != 1 ||
		len(svc.Env) != 1 || !svc.Env[0].Secret || svc.Env[0].Value != "" {
		t.Errorf("serviço = %+v", svc)
	}
	if s := svc.Sanitized(); s.Workdir != "/app" || s.CORS != service.MockServiceCORSResqui {
		t.Errorf("padrões = %+v", s)
	}
}

// TestToServiceNeverEnablesOrApproves: um arquivo que traga "enabled" e
// "approved" — campos que a exportação não escreve — não liga nem aprova nada.
func TestToServiceNeverEnablesOrApproves(t *testing.T) {
	c, err := Decode([]byte(`{"format":"resqui/collection@3","name":"X","items":[],"services":[
	  {"name":"a","mode":"image","image":"redis:7","port":6379,"pathPrefix":"/","enabled":true,"approved":true,"id":"forjado"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	svc := c.Services[0].ToService()
	if svc.Enabled || svc.Approved || svc.ID != "" {
		t.Errorf("serviço = %+v, quer desligado, não aprovado e sem id", svc)
	}
}

// TestServiceWarningsLocalized: um aviso por serviço; o que tem
// variável secreta vazia diz quantas — a preenchida não conta.
func TestServiceWarningsLocalized(t *testing.T) {
	ws := ServiceWarnings([]Service{
		{Name: "api"},
		{Name: " auth ", Env: []ServiceEnv{
			{Name: "A", Secret: true}, {Name: "B", Secret: true}, {Name: "C", Value: "x", Secret: true}, {Name: "D"},
		}},
	})
	if len(ws) != 2 {
		t.Fatalf("avisos = %+v", ws)
	}
	for _, w := range ws {
		if w.Code != CodeServiceNeedsApproval || w.Path != "" {
			t.Errorf("aviso = %+v", w)
		}
	}
	want := map[i18n.Locale][2]string{
		i18n.PtBR: {
			`O serviço "api" chegou desligado: confira o que ele roda e aprove-o antes de ligar.`,
			`O serviço "auth" chegou desligado, com 2 variável(is) secreta(s) sem valor: preencha-as, confira o que ele roda e aprove-o antes de ligar.`,
		},
		i18n.En: {
			`The service "api" arrived turned off: check what it runs and approve it before turning it on.`,
			`The service "auth" arrived turned off, with 2 secret variable(s) without a value: fill them in, check what it runs and approve it before turning it on.`,
		},
		i18n.Es: {
			`El servicio "api" llegó apagado: revisa lo que ejecuta y apruébalo antes de encenderlo.`,
			`El servicio "auth" llegó apagado, con 2 variable(s) secreta(s) sin valor: complétalas, revisa lo que ejecuta y apruébalo antes de encenderlo.`,
		},
	}
	for l, messages := range want {
		for i, w := range Localize(ws, l) {
			if w.Message != messages[i] {
				t.Errorf("%s, aviso %d:\n got %q\nquer %q", l, i, w.Message, messages[i])
			}
		}
	}
	if ServiceWarnings(nil) != nil {
		t.Error("sem serviço, nenhum aviso")
	}
}
