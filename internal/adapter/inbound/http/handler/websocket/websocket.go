// Package websocket expõe o handler HTTP do socket de controle WebSocket
// (GET /api/ws): faz o handshake e delega a sessão ao serviço.
package websocket

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	svcwebsocket "github.com/lasfh/resqui/internal/application/websocket"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// maxControlFrame limita cada mensagem vinda da interface (1 MiB).
const maxControlFrame = 1 << 20

// WebsocketService é o contrato do serviço consumido pelo handler.
type WebsocketService interface {
	Proxy(ctx context.Context, control svcwebsocket.ConnControl) error
}

type Handler struct {
	svc     WebsocketService
	log     *slog.Logger
	origins []string
}

// NewHandler devolve o handler HTTP sobre svc. origins lista padrões host:porta
// extras aceitos além da própria origem (usado apenas em desenvolvimento).
func NewHandler(svc WebsocketService, log *slog.Logger, origins []string) *Handler {
	return &Handler{svc: svc, log: log, origins: origins}
}

// Proxy atende GET /api/ws.
func (h *Handler) Proxy(w http.ResponseWriter, r *http.Request) {
	browser, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: h.origins})
	if err != nil {
		h.log.DebugContext(r.Context(), "aperto de mão do socket de controle recusado", "error", err)
		return
	}
	defer browser.CloseNow()
	browser.SetReadLimit(maxControlFrame)

	// O idioma chega via ?lang= no handshake (WebSocket não envia headers customizados).
	ctx := r.Context()
	l := i18n.FromContext(ctx)
	if err := h.svc.Proxy(ctx, &connControl{browser: browser}); err != nil {
		closeWithError(browser, l, err)
	}
}

// connControl adapta websocket.Conn para svcwebsocket.ConnControl.
type connControl struct {
	browser *websocket.Conn
	// Serializa escritas concorrentes das goroutines de leitura e envio.
	writeMu sync.Mutex
}

// Read aguarda a próxima mensagem JSON; cancelamento ou erro fecha a conexão.
func (c *connControl) Read(ctx context.Context) (dto.WSClientFrame, error) {
	var in dto.WSClientFrame
	err := wsjson.Read(ctx, c.browser, &in)
	return in, err
}

func (c *connControl) Write(ctx context.Context, out dto.WSServerFrame) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return writeFrame(ctx, c.browser, out)
}

func (c *connControl) Close() {
	c.browser.Close(websocket.StatusNormalClosure, "")
}

func writeFrame(ctx context.Context, browser *websocket.Conn, out dto.WSServerFrame) error {
	return wsjson.Write(ctx, browser, out)
}

// closeWithError envia o motivo localizado pelo próprio socket antes de fechá-lo.
func closeWithError(browser *websocket.Conn, l i18n.Locale, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = writeFrame(ctx, browser, dto.WSServerFrame{Type: "error", Error: i18n.Localize(apperr.UnwrapMessage(err), l)})
	browser.Close(websocket.StatusNormalClosure, "")
}
