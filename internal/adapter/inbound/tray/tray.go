// Package tray mostra o resqui como um indicador na barra de menu do sistema.
//
// Um cliente HTTP de mesa não tem janela própria — a interface vive no
// navegador —, então o indicador é o que dá ao processo um lugar visível: de
// onde abrir a interface, de onde ler o token, e de onde encerrar sem procurar
// o terminal que o iniciou.
package tray

import (
	"context"
	_ "embed"
	"log/slog"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"fyne.io/systray"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

//go:embed icon.png
var icon []byte

//go:embed icon_color.png
var iconColor []byte

// Info descreve o que o menu exibe sobre a instância em execução.
type Info struct {
	Version string
	// URL da interface, já com o token quando ele é necessário para abri-la.
	URL string
	// Address é o host:porta de escuta, mostrado como rótulo.
	Address  string
	Token    string
	DBPath   string
	Loopback bool
}

// Stats é consultada periodicamente para atualizar os contadores do menu.
type Stats func(context.Context) (collections, requests int, runs int64)

// Options reúne as dependências do indicador.
type Options struct {
	Info  Info
	Stats Stats
	Log   *slog.Logger
	// OnQuit é chamado quando o usuário escolhe sair; deve desligar o servidor.
	OnQuit func()
	// OpenURL gera o endereço ao abrir a interface (ex.: com código
	// descartável de uso único). Sem ela, usa Info.URL diretamente.
	OpenURL func() string
	// ExposedOnLAN permite que o aviso do menu acompanhe a troca dinâmica da
	// escuta (loopback ↔ todas as interfaces). Sem ela, usa !Info.Loopback.
	ExposedOnLAN func() bool
	// UpdateAvailable informa à bandeja se há uma nova versão estável.
	UpdateAvailable func() (version, url string, ok bool)
	// Locale é o do menu. O indicador não tem pedido nem navegador: quem o
	// sobe decide, pela opção -lang, pelo ambiente (i18n.LookupEnv) ou, sem
	// preferência no ambiente, pelo idioma do macOS (SystemLocales). Vazio
	// vale pt-BR, o texto de sempre.
	Locale i18n.Locale
}

// Run mostra o indicador e bloqueia até o usuário encerrar.
//
// Precisa ser chamado da goroutine principal: no macOS a barra de menu só pode
// ser tocada pela thread principal do processo.
func Run(o Options) {
	systray.Run(func() { onReady(o) }, func() {
		if o.OnQuit != nil {
			o.OnQuit()
		}
	})
}

// Quit fecha o indicador de fora, por exemplo quando o processo recebe SIGTERM.
func Quit() { systray.Quit() }

func onReady(o Options) {
	openURL := func() string {
		if o.OpenURL != nil {
			return o.OpenURL()
		}
		return o.Info.URL
	}
	// Acionar de novo um app que já está rodando é um pedido para voltar a ele.
	// Como o resqui não tem janela, o equivalente é reabrir a interface.
	onReopen(func() { OpenBrowser(openURL(), o.Log) })

	l := o.Locale
	// No macOS o ícone template é preto com alpha e o sistema o recolore
	// conforme o tema; no Linux/Windows vai a versão colorida.
	systray.SetTemplateIcon(icon, iconColor)
	if runtime.GOOS == "linux" {
		// No StatusNotifierItem (KDE/GNOME), Title define também o Id estável
		// do indicador; no macOS SetTitle escreveria texto ao lado do ícone.
		systray.SetTitle("Resqui")
	}
	header := systray.AddMenuItem("Resqui "+o.Info.Version, "")
	header.Disable()
	address := systray.AddMenuItem(i18n.T(l, "Escutando em %s", o.Info.Address), "")
	address.Disable()
	updateItem := systray.AddMenuItem("", "")
	var updateURL string
	refreshUpdateNotice := func() {
		if o.UpdateAvailable == nil {
			updateItem.Hide()
			updateURL = ""
			return
		}
		version, url, ok := o.UpdateAvailable()
		if !ok || version == "" || url == "" {
			updateItem.Hide()
			updateURL = ""
			return
		}
		updateURL = url
		updateItem.SetTitle(i18n.T(l, "Nova versão disponível (v%s)", version))
		updateItem.Show()
	}
	refreshUpdateNotice()

	systray.AddSeparator()
	openItem := systray.AddMenuItem(i18n.T(l, "Abrir no navegador"), "")
	copyURL := systray.AddMenuItem(i18n.T(l, "Copiar link da interface"), "")
	copyToken := systray.AddMenuItem(i18n.T(l, "Copiar token de acesso"), "")
	if o.Info.Token == "" {
		copyToken.SetTitle(i18n.T(l, "Token desligado"))
		copyToken.Disable()
	}

	systray.AddSeparator()
	contentItem := systray.AddMenuItem(i18n.T(l, "Carregando…"), "")
	contentItem.Disable()
	runsItem := systray.AddMenuItem("", "")
	runsItem.Disable()

	systray.AddSeparator()
	revealItem := systray.AddMenuItem(i18n.T(l, "Mostrar banco de dados"), o.Info.DBPath)
	alertItem := systray.AddMenuItem(i18n.T(l, "⚠︎ Exposto na rede"), "")
	alertItem.Disable()
	refreshAlert := func() {
		exposed := !o.Info.Loopback
		if o.ExposedOnLAN != nil {
			exposed = o.ExposedOnLAN()
		}
		if exposed {
			alertItem.Show()
		} else {
			alertItem.Hide()
		}
	}
	refreshAlert()

	systray.AddSeparator()
	quitItem := systray.AddMenuItem(i18n.T(l, "Encerrar Resqui"), "")

	refresh := func() {
		refreshAlert()
		refreshUpdateNotice()
		if o.Stats == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		collections, requests, runs := o.Stats(ctx)
		contentItem.SetTitle(contentLabel(l, collections, requests))
		runsItem.SetTitle(runsLabel(l, runs))
	}
	refresh()

	tick := time.NewTicker(5 * time.Second)
	go func() {
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				refresh()

			case <-openItem.ClickedCh:
				OpenBrowser(openURL(), o.Log)

			case <-updateItem.ClickedCh:
				if updateURL != "" {
					OpenBrowser(updateURL, o.Log)
				}

			case <-copyURL.ClickedCh:
				CopyToClipboard(o.Info.URL, o.Log)

			case <-copyToken.ClickedCh:
				CopyToClipboard(o.Info.Token, o.Log)

			case <-revealItem.ClickedCh:
				revealFile(o.Info.DBPath, o.Log)

			case <-quitItem.ClickedCh:
				systray.Quit()
				return
			}
		}
	}()
}

// contentLabel é a linha de contagem do menu: coleções e requisições
// guardadas. Cada contagem é uma mensagem inteira, no singular e no plural —
// a concordância é de cada língua, e não se monta juntando pedaços. As três
// línguas daqui usam o singular só para 1.
func contentLabel(l i18n.Locale, collections, requests int) string {
	c := i18n.T(l, "%d coleções", collections)
	if collections == 1 {
		c = i18n.T(l, "%d coleção", collections)
	}
	r := i18n.T(l, "%d requisições", requests)
	if requests == 1 {
		r = i18n.T(l, "%d requisição", requests)
	}
	return c + " · " + r
}

// runsLabel conta as requisições executadas desde que o processo subiu.
func runsLabel(l i18n.Locale, n int64) string {
	if n == 1 {
		return i18n.T(l, "%d execução nesta sessão", n)
	}
	return i18n.T(l, "%d execuções nesta sessão", n)
}

// OpenBrowser abre a URL no navegador padrão do sistema.
func OpenBrowser(url string, log *slog.Logger) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	runCmd(cmd, "abrir o navegador", log)
}

// CopyToClipboard coloca o texto na área de transferência do sistema.
func CopyToClipboard(text string, log *slog.Logger) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("pbcopy")
	case "windows":
		cmd = exec.Command("clip")
	default:
		// wl-copy cobre Wayland; xclip, X11. Tenta o que existir.
		if _, err := exec.LookPath("wl-copy"); err == nil {
			cmd = exec.Command("wl-copy")
		} else {
			cmd = exec.Command("xclip", "-selection", "clipboard")
		}
	}
	cmd.Stdin = strings.NewReader(text)
	runCmd(cmd, "copiar para a área de transferência", log)
}

// revealFile mostra o arquivo no gerenciador de arquivos do sistema.
func revealFile(path string, log *slog.Logger) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", "-R", path)
	case "windows":
		cmd = exec.Command("explorer", "/select,"+path)
	default:
		cmd = exec.Command("xdg-open", path[:strings.LastIndex(path, "/")+1])
	}
	runCmd(cmd, "mostrar o banco de dados", log)
}

// runCmd roda o comando e registra a falha sem derrubar o indicador: nenhuma
// dessas ações é essencial para o servidor seguir funcionando.
func runCmd(cmd *exec.Cmd, action string, log *slog.Logger) {
	if err := cmd.Run(); err != nil && log != nil {
		log.Warn("não foi possível "+action, "error", err)
	}
}
