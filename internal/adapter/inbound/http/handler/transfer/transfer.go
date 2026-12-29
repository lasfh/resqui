// Package transfer expõe os handlers HTTP de importação e exportação (coleção
// portátil em portable.go, detecção, cURL, ambientes e globais). Avisos de
// exportação seguem em handler.WarningsHeader via handler.WriteWarnings.
package transfer

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	svctransfer "github.com/lasfh/resqui/internal/application/transfer"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// TransferService é o contrato do serviço consumido pelo handler.
type TransferService interface {
	ExportCollection(ctx context.Context, id, format string, fromMCP bool) (svctransfer.ExportedCollection, error)
	ImportCollection(ctx context.Context, raw []byte, filename, origin string, fromMCP bool) (dto.ImportResult, error)
	DetectImport(ctx context.Context, raw []byte) (dto.Detection, error)
	ImportCurl(ctx context.Context, command string) (dto.CurlImport, error)
	GetCollection(ctx context.Context, id string) (*collection.Collection, error)
	ImportEnvironment(ctx context.Context, col *collection.Collection, raw []byte) (dto.EnvironmentImport, error)
	ExportEnvironment(ctx context.Context, id string) (svctransfer.ExportedFile, error)
	ImportGlobals(ctx context.Context, raw []byte) (dto.GlobalsImport, error)
	ExportGlobals(ctx context.Context) (svctransfer.ExportedFile, error)
}

// Handler atende as rotas de importação e de exportação.
type Handler struct {
	svc TransferService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc TransferService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// readFile lê o corpo cru de uma importação (JSON, YAML ou texto) até MaxImportBody.
func readFile(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, handler.MaxImportBody))
	if handler.WriteTooLarge(w, r, err, handler.FileLimitExceeded) {
		return nil, false
	}
	if err != nil {
		handler.WriteLocalizedError(w, r, http.StatusBadRequest, i18n.Errorf("não foi possível ler o arquivo: %v", err))
		return nil, false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		handler.WriteLocalizedError(w, r, http.StatusBadRequest, i18n.New("o arquivo enviado está vazio"))
		return nil, false
	}
	return raw, true
}

// DetectImport atende POST /api/import/detect (retorna 200 mesmo para formato desconhecido).
func (h *Handler) DetectImport(w http.ResponseWriter, r *http.Request) {
	raw, ok := readFile(w, r)
	if !ok {
		return
	}
	d, err := h.svc.DetectImport(r.Context(), raw)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, d)
}

// ImportCurl atende POST /api/import/curl e retorna o rascunho da requisição.
func (h *Handler) ImportCurl(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Command string `json:"command"`
	}
	if err := handler.Decode(w, r, &body); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	imported, err := h.svc.ImportCurl(r.Context(), body.Command)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, imported)
}

// ImportEnvironment atende POST /api/collections/{id}/environments/import (201).
func (h *Handler) ImportEnvironment(w http.ResponseWriter, r *http.Request) {
	// Busca antes de ler o arquivo para devolver 404 imediato e evitar reler no serviço.
	col, err := h.svc.GetCollection(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	raw, ok := readFile(w, r)
	if !ok {
		return
	}
	imported, err := h.svc.ImportEnvironment(r.Context(), col, raw)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusCreated, imported)
}

// ExportEnvironment atende GET /api/environments/{id}/export como download Postman.
func (h *Handler) ExportEnvironment(w http.ResponseWriter, r *http.Request) {
	file, err := h.svc.ExportEnvironment(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	serveFile(w, file.Filename, file.Content)
}

// ImportGlobals atende POST /api/globals/import mesclando globais Postman.
func (h *Handler) ImportGlobals(w http.ResponseWriter, r *http.Request) {
	raw, ok := readFile(w, r)
	if !ok {
		return
	}
	imported, err := h.svc.ImportGlobals(r.Context(), raw)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, imported)
}

// ExportGlobals atende GET /api/globals/export como download Postman.
func (h *Handler) ExportGlobals(w http.ResponseWriter, r *http.Request) {
	file, err := h.svc.ExportGlobals(r.Context())
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	serveFile(w, file.Filename, file.Content)
}

// serveFile responde um JSON já escrito como arquivo para baixar.
func serveFile(w http.ResponseWriter, name string, content []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", AttachmentDisposition(name))
	// O arquivo pode levar credenciais em texto claro; cache nenhum guarda.
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

// AttachmentDisposition monta Content-Disposition (RFC 6266) com fallback ASCII e filename* UTF-8.
// O chamador deve passar o nome já sanitizado pelo serviço.
func AttachmentDisposition(name string) string {
	var ascii, extended strings.Builder
	for _, r := range name {
		if r < 0x20 || r >= 0x7f || r == '"' || r == '\\' {
			ascii.WriteByte('_')
			continue
		}
		ascii.WriteRune(r)
	}
	const hex = "0123456789ABCDEF"
	for _, c := range []byte(name) {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			strings.IndexByte("!#$&+-.^_`|~", c) >= 0 {
			extended.WriteByte(c)
			continue
		}
		extended.WriteByte('%')
		extended.WriteByte(hex[c>>4])
		extended.WriteByte(hex[c&0x0f])
	}
	return `attachment; filename="` + ascii.String() + `"; filename*=UTF-8''` + extended.String()
}
