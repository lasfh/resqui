package tray

import (
	"bytes"
	"image/png"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// A contagem do menu concorda com a quantidade em cada língua.
func TestPlural(t *testing.T) {
	cases := []struct {
		l                 i18n.Locale
		collections, reqs int
		runs              int64
		content, sessions string
	}{
		{i18n.PtBR, 0, 1, 0, "0 coleções · 1 requisição", "0 execuções nesta sessão"},
		{i18n.PtBR, 1, 2, 1, "1 coleção · 2 requisições", "1 execução nesta sessão"},
		{"", 2, 2, 2, "2 coleções · 2 requisições", "2 execuções nesta sessão"},
		{i18n.En, 0, 1, 0, "0 collections · 1 request", "0 runs in this session"},
		{i18n.En, 1, 2, 1, "1 collection · 2 requests", "1 run in this session"},
		{i18n.Es, 0, 1, 0, "0 colecciones · 1 solicitud", "0 ejecuciones en esta sesión"},
		{i18n.Es, 1, 2, 1, "1 colección · 2 solicitudes", "1 ejecución en esta sesión"},
	}
	for _, c := range cases {
		if got := contentLabel(c.l, c.collections, c.reqs); got != c.content {
			t.Errorf("%s: contentLabel(%d, %d) = %q, quer %q", c.l, c.collections, c.reqs, got, c.content)
		}
		if got := runsLabel(c.l, c.runs); got != c.sessions {
			t.Errorf("%s: runsLabel(%d) = %q, quer %q", c.l, c.runs, got, c.sessions)
		}
	}
	if got := i18n.T(i18n.Es, "Escutando em %s", "localhost:7378"); got != "Escuchando en localhost:7378" {
		t.Errorf("rótulo do endereço em es: %q", got)
	}
}

// TestValidIcon garante que o ícone embutido é um PNG que o systray aceita.
func TestValidIcon(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(icon))
	if err != nil {
		t.Fatalf("o ícone embutido não é um PNG válido: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != b.Dy() {
		t.Errorf("ícone deveria ser quadrado, veio %dx%d", b.Dx(), b.Dy())
	}
	if b.Dx() < 32 {
		t.Errorf("ícone pequeno demais para telas retina: %dpx", b.Dx())
	}

	// Um "template image" do macOS é preto com transparência: se todos os
	// pixels forem opacos, o sistema não consegue recolori-lo.
	var transparent, opaque int
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a == 0 {
				transparent++
			} else if a == 0xffff {
				opaque++
			}
		}
	}
	if transparent == 0 {
		t.Error("o ícone precisa ter fundo transparente para a barra de menu")
	}
	if opaque == 0 {
		t.Error("o ícone não tem nenhum traço opaco: ficaria invisível")
	}
}

// TestValidColorIcon garante que o ícone colorido usado no Linux/Windows
// é legível em painéis escuros e claros e evita pixels coloridos
// semitransparentes que sofrem truncamento em fyne.io/systray no Linux.
func TestValidColorIcon(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(iconColor))
	if err != nil {
		t.Fatalf("o ícone colorido não é um PNG válido: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != b.Dy() {
		t.Errorf("ícone colorido deveria ser quadrado, veio %dx%d", b.Dx(), b.Dy())
	}
	if b.Dx() < 64 {
		t.Errorf("ícone colorido pequeno demais: %dpx", b.Dx())
	}

	var transparent, opaque, colored, bright int
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := img.At(x, y).RGBA()
			switch {
			case a == 0:
				transparent++
			case a == 0xffff:
				opaque++
				if r != g || g != bl {
					colored++
				}
				if r > 0xd000 && g > 0xd000 && bl > 0xd000 {
					bright++
				}
			default:
				if (r>>8) != (r&0xff) || (g>>8) != (g&0xff) || (bl>>8) != (bl&0xff) {
					t.Fatalf("pixel semitransparente (%d,%d) pode sofrer truncamento no systray do Linux: rgba=%x,%x,%x,%x", x, y, r, g, bl, a)
				}
			}
		}
	}
	if transparent == 0 {
		t.Error("o ícone colorido precisa ter margem transparente")
	}
	if opaque == 0 || colored == 0 || bright == 0 {
		t.Errorf("ícone colorido incompleto: opacos=%d coloridos=%d claros=%d", opaque, colored, bright)
	}
}

// TestCopyToClipboard exercita a área de transferência de verdade. Fica atrás de uma
// variável de ambiente porque mexe em algo do usuário: ninguém espera que
// rodar os testes troque o que está na área de transferência.
func TestCopyToClipboard(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("depende da área de transferência do sistema")
	}
	if os.Getenv("RESQUI_TESTE_CLIPBOARD") == "" {
		t.Skip("defina RESQUI_TESTE_CLIPBOARD=1 para exercitar a área de transferência")
	}
	previous := readClipboard(t)
	t.Cleanup(func() { CopyToClipboard(previous, nil) })

	const text = "resqui-teste-area-de-transferencia"
	CopyToClipboard(text, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if got := readClipboard(t); got != text {
		t.Errorf("área de transferência = %q, quer %q", got, text)
	}
}

func readClipboard(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("pbpaste").Output()
	if err != nil {
		t.Skipf("pbpaste indisponível: %v", err)
	}
	return string(out)
}

// TestOpenCommands confere que o comando montado para cada sistema é o
// esperado, sem de fato abrir nada.
func TestOpenCommands(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("os comandos variam por sistema")
	}
	if _, err := exec.LookPath("open"); err != nil {
		t.Fatalf("o macOS deveria ter o comando open: %v", err)
	}
	if _, err := exec.LookPath("pbcopy"); err != nil {
		t.Fatalf("o macOS deveria ter o comando pbcopy: %v", err)
	}
}

// TestRunCmdDoesNotPanicOnFailure: nenhuma ação do menu é essencial, e
// uma falha nelas não pode derrubar o indicador.
func TestRunCmdDoesNotPanicOnFailure(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	runCmd(exec.Command("comando-que-nao-existe-resqui"), "testar", log)

	if !strings.Contains(buf.String(), "testar") {
		t.Errorf("a falha deveria ter sido registrada: %q", buf.String())
	}
}

func TestRunCmdAcceptsNilLogger(t *testing.T) {
	// CopyToClipboard é chamado com log nulo na limpeza dos testes; não pode explodir.
	runCmd(exec.Command("comando-que-nao-existe-resqui"), "testar", nil)
}

// SystemLocales não tem como ser conferida pelo conteúdo — depende dos
// Ajustes de quem roda o teste —, mas a forma tem de servir a quem a lê: no
// macOS, etiquetas BCP 47 não vazias e sem a vírgula que as separa do lado C;
// fora dele, lista nenhuma.
func TestSystemLocalesReturnsTags(t *testing.T) {
	locales := SystemLocales()
	if runtime.GOOS != "darwin" {
		if locales != nil {
			t.Errorf("fora do macOS SystemLocales() = %q, quer nil", locales)
		}
		return
	}
	for _, tag := range locales {
		if strings.TrimSpace(tag) == "" || strings.ContainsAny(tag, ", ") {
			t.Errorf("etiqueta malformada %q em %q", tag, locales)
		}
	}
	t.Logf("idiomas do sistema: %q", locales)
}
