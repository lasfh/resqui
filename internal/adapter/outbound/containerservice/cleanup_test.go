package containerservice

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/oci"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Testes de limpeza de imagens órfãs e de diretórios privados de sessões mortas.

// testDBID e otherDBID são os DatabaseID das instalações dos testes.
const (
	testDBID  = "00112233aabbccdd"
	otherDBID = "ffeeddcc99887766"
)

// waitRemoved espera o motor falso ter recebido o image rm de cada alvo,
// até 5 s (a limpeza corre em segundo plano), e devolve todos os alvos.
func (b *harness) waitRemoved(targets ...string) []string {
	b.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		done := b.eng.removedTargets()
		missing := slices.DeleteFunc(slices.Clone(targets), func(a string) bool { return slices.Contains(done, a) })
		if len(missing) == 0 {
			return done
		}
		if time.Now().After(deadline) {
			b.t.Fatalf("imagens removidas %q; faltam %q", done, missing)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// seedTestImages põe na máquina falsa as imagens construídas: de serviços
// que existem e que não existem, deste banco, de outro e sem banco.
func (b *harness) seedTestImages() {
	b.eng.mu.Lock()
	defer b.eng.mu.Unlock()
	b.eng.serviceImgs = []oci.ServiceImage{
		{ID: "sha256:orfa", Ref: "resqui-svc-aaaaaaaaaaaa:1", ServiceID: "sumiu", DatabaseID: testDBID},
		{ID: "sha256:orfa-sem-etiqueta", Ref: "<none>:<none>", ServiceID: "sumiu", DatabaseID: testDBID},
		{ID: "sha256:existe", Ref: "resqui-svc-bbbbbbbbbbbb:1", ServiceID: "api", DatabaseID: testDBID},
		{ID: "sha256:de-outro-banco", Ref: "resqui-svc-cccccccccccc:1", ServiceID: "sumiu", DatabaseID: otherDBID},
		{ID: "sha256:sem-banco", Ref: "resqui-svc-dddddddddddd:1", ServiceID: "sumiu"},
	}
}

func TestOrphanImagesRemovedOnFirstPreparation(t *testing.T) {
	b := newHarness(t)
	b.m.c.DatabaseID = testDBID
	b.seedTestImages()
	b.service("api")
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	done := b.waitRemoved("resqui-svc-aaaaaaaaaaaa:1", "sha256:orfa-sem-etiqueta")
	time.Sleep(50 * time.Millisecond)
	if done = b.eng.removedTargets(); len(done) != 2 {
		t.Fatalf("removidas = %q; só as duas órfãs deste banco", done)
	}
	// Uma vez por sessão: o motor de novo não limpa de novo.
	_ = b.m.Restart(context.Background(), "api")
	b.waitCreates(2)
	b.waitStatus("api", service.ServiceStateReady)
	if n := len(b.eng.removedTargets()); n != 2 {
		t.Fatalf("a limpeza rodou de novo: %q", b.eng.removedTargets())
	}
}

// TestBuiltImagesCarryDatabaseLabel: toda imagem construída leva o rótulo do
// banco desta instalação, e só a construção (não os contêineres).
func TestBuiltImagesCarryDatabaseLabel(t *testing.T) {
	b := newHarness(t)
	b.m.c.DatabaseID = testDBID
	b.m.c.ExtraLabels = [][2]string{{"dev.resqui.teste", "1"}}
	b.service("df", func(s *service.MockService) {
		s.Mode, s.Image = service.MockServiceModeDockerfile, ""
		s.Files = []service.ServiceFile{{Path: "Dockerfile", Content: "FROM imagem-de-teste:1\n"}}
	})
	_ = b.m.Start(context.Background(), "df")
	b.waitStatus("df", service.ServiceStateReady)
	b.eng.mu.Lock()
	c, s := b.eng.builds[0], b.eng.created[0]
	b.eng.mu.Unlock()
	if !slices.Contains(c.Extra, [2]string{oci.LabelDatabase, testDBID}) || !slices.Contains(c.Extra, [2]string{"dev.resqui.teste", "1"}) {
		t.Fatalf("rótulos da construção = %v", c.Extra)
	}
	if slices.ContainsFunc(s.Extra, func(r [2]string) bool { return r[0] == oci.LabelDatabase }) {
		t.Fatalf("o contêiner levou o rótulo do banco: %v", s.Extra)
	}
	if len(b.m.c.ExtraLabels) != 1 {
		t.Fatalf("o rótulo do banco vazou para os ExtraLabels: %v", b.m.c.ExtraLabels)
	}
	// Sem DatabaseID, sem o rótulo.
	b2 := newHarness(t)
	b2.service("df", func(s *service.MockService) {
		s.Mode, s.Image = service.MockServiceModeDockerfile, ""
		s.Files = []service.ServiceFile{{Path: "Dockerfile", Content: "FROM imagem-de-teste:1\n"}}
	})
	_ = b2.m.Start(context.Background(), "df")
	b2.waitStatus("df", service.ServiceStateReady)
	if r := b2.eng.builds[0].Extra; len(r) != 0 {
		t.Fatalf("rótulos sem BancoID = %v", r)
	}
}

func TestDeleteWithoutEngineFindsEngineAndCleans(t *testing.T) {
	b := newHarness(t)
	b.m.c.DatabaseID = testDBID
	b.eng.serviceImgs = []oci.ServiceImage{
		{ID: "sha256:a", Ref: "resqui-svc-aaaaaaaaaaaa:1", ServiceID: "api", DatabaseID: testDBID},
		{ID: "sha256:a-outro", Ref: "resqui-svc-aaaaaaaaaaaa:2", ServiceID: "api", DatabaseID: otherDBID},
		{ID: "sha256:fica", Ref: "resqui-svc-bbbbbbbbbbbb:1", ServiceID: "fica", DatabaseID: testDBID},
	}
	b.service("api")
	b.service("fica")
	_ = b.m.Status("api")
	if n := b.openCount(); n != 0 {
		t.Fatalf("o motor foi procurado antes do Delete")
	}
	if err := b.m.Delete(context.Background(), "api"); err != nil {
		t.Fatal(err)
	}
	b.waitRemoved("resqui-svc-aaaaaaaaaaaa:1")
	time.Sleep(50 * time.Millisecond)
	if done := b.eng.removedTargets(); len(done) != 1 {
		t.Fatalf("removidas = %q; a do outro banco e a do serviço que existe ficam", done)
	}
	if n := b.openCount(); n != 1 {
		t.Fatalf("aberturas do motor = %d, esperava 1 (a procura do Delete)", n)
	}
}

// TestRemoveCollectionCleansUnseenServices: a coleção já saiu
// do banco (a cascata levou os serviços); as imagens deles saem, mesmo as de
// um serviço que esta sessão nunca consultou.
func TestRemoveCollectionCleansUnseenServices(t *testing.T) {
	b := newHarness(t)
	b.m.c.DatabaseID = testDBID
	b.eng.serviceImgs = []oci.ServiceImage{
		{ID: "sha256:nunca-visto", Ref: "resqui-svc-eeeeeeeeeeee:1", ServiceID: "nunca-visto", DatabaseID: testDBID},
		{ID: "sha256:de-outro-banco", Ref: "resqui-svc-ffffffffffff:1", ServiceID: "nunca-visto", DatabaseID: otherDBID},
	}
	// A cascata: o serviço já não está no banco quando a API avisa.
	b.m.RemoveCollection("col")
	b.waitRemoved("resqui-svc-eeeeeeeeeeee:1")
	time.Sleep(50 * time.Millisecond)
	if done := b.eng.removedTargets(); len(done) != 1 {
		t.Fatalf("removidas = %q", done)
	}
}

// TestWithoutDatabaseIDOnlyCleansDeletedService: sem DatabaseID, a limpeza por banco
// fica desligada — nenhuma imagem sem serviço é tocada —, e o Delete apaga
// as do serviço apagado pelo id, como antes.
func TestWithoutDatabaseIDOnlyCleansDeletedService(t *testing.T) {
	b := newHarness(t)
	b.seedTestImages()
	b.service("api")
	if err := b.m.Delete(context.Background(), "api"); err != nil {
		t.Fatal(err)
	}
	b.waitCleanups("api")
	b.m.RemoveCollection("col")
	time.Sleep(100 * time.Millisecond)
	if done := b.eng.removedTargets(); len(done) != 0 {
		t.Fatalf("sem BancoID, imagens removidas = %q", done)
	}
	if n := b.openCount(); n != 1 {
		t.Fatalf("aberturas = %d; a coleção sem serviço conhecido não procura o motor", n)
	}
}

// TestNewBuildRemovesOnlyOldImagesOfThisDatabase: depois de uma construção, as
// imagens antigas do serviço saem — com DatabaseID, só as deste banco.
func TestNewBuildRemovesOnlyOldImagesOfThisDatabase(t *testing.T) {
	b := newHarness(t)
	b.m.c.DatabaseID = testDBID
	b.eng.serviceImgs = []oci.ServiceImage{
		{ID: "sha256:velha", Ref: "resqui-svc-aaaaaaaaaaaa:velha", ServiceID: "df", DatabaseID: testDBID},
		{ID: "sha256:velha-outro", Ref: "resqui-svc-aaaaaaaaaaaa:outro", ServiceID: "df", DatabaseID: otherDBID},
	}
	b.service("df", func(s *service.MockService) {
		s.Mode, s.Image = service.MockServiceModeDockerfile, ""
		s.Files = []service.ServiceFile{{Path: "Dockerfile", Content: "FROM imagem-de-teste:1\n"}}
	})
	_ = b.m.Start(context.Background(), "df")
	b.waitStatus("df", service.ServiceStateReady)
	b.waitRemoved("resqui-svc-aaaaaaaaaaaa:velha")
	time.Sleep(50 * time.Millisecond)
	if done := b.eng.removedTargets(); len(done) != 1 {
		t.Fatalf("removidas = %q", done)
	}
	b.eng.mu.Lock()
	cleanups := slices.Clone(b.eng.cleanups)
	b.eng.mu.Unlock()
	if len(cleanups) != 0 {
		t.Fatalf("com BancoID, a limpeza pelo id (de qualquer banco) rodou: %q", cleanups)
	}
}

func TestIsKeptNormalizesPodmanLocalhost(t *testing.T) {
	t.Parallel()
	img := oci.ServiceImage{ID: "sha256:abc", Ref: "localhost/resqui-svc-123456:tag1"}
	if !isKept(img, []string{"resqui-svc-123456:tag1"}) {
		t.Errorf("deveria reconhecer %q como mantida por resqui-svc-123456:tag1", img.Ref)
	}
	noPrefix := oci.ServiceImage{ID: "sha256:def", Ref: "resqui-svc-123456:tag2"}
	if !isKept(noPrefix, []string{"localhost/resqui-svc-123456:tag2"}) {
		t.Errorf("deveria reconhecer %q como mantida por localhost/resqui-svc-123456:tag2", noPrefix.Ref)
	}
	if isKept(img, []string{"resqui-svc-123456:outra"}) {
		t.Errorf("não deveria manter %q para outra tag", img.Ref)
	}
}

// deadPID devolve o pid de um processo que já saiu: um filho que
// termina na hora.
func deadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Run(); err != nil {
		t.Fatalf("filho: %v", err)
	}
	return cmd.Process.Pid
}

func TestDeadSessionDirsAreRemoved(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("o TMPDIR do teste é do Unix")
	}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	dead := deadPID(t)
	create := func(name string) string {
		d := filepath.Join(tmp, name)
		if err := os.MkdirAll(filepath.Join(d, "ambiente"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "ambiente", "resqui-env-1"), []byte("API_KEY=segredo\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return d
	}
	ofDead := create(dirPrefix + strconv.Itoa(dead) + "-abc")
	ofAlive := create(dirPrefix + strconv.Itoa(os.Getppid()) + "-def")
	legacy := create(dirPrefix + "123456789")
	target := create("alvo-do-link")
	link := filepath.Join(tmp, dirPrefix+strconv.Itoa(dead)+"-link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	b := newHarness(t)
	b.service("api")
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)

	if _, err := os.Stat(ofDead); !os.IsNotExist(err) {
		t.Fatalf("o diretório do processo morto ficou (%v)", err)
	}
	for _, d := range []string{ofAlive, legacy, target, link} {
		if _, err := os.Lstat(d); err != nil {
			t.Fatalf("%s sumiu: %v", filepath.Base(d), err)
		}
	}
	root := b.m.session.root
	if filepath.Dir(root) != tmp || !strings.HasPrefix(filepath.Base(root), dirPrefix+strconv.Itoa(os.Getpid())+"-") {
		t.Fatalf("diretório da sessão = %q; esperava o pid no nome", root)
	}
	if n := cleanDeadDirs(tmp, os.Getpid()); n != 0 {
		t.Fatalf("a segunda limpeza apagou %d", n)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("a limpeza apagou o diretório desta sessão: %v", err)
	}
}
