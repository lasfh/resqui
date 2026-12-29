// Package file contém os handlers HTTP de upload (POST /api/files) e metadados
// (GET /api/files/{id}) de arquivos enviados. O conteúdo nunca é exposto.
package file

import (
	"context"
	"io"
	"log/slog"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// FileService é o contrato consumido pelo handler de arquivos.
type FileService interface {
	Save(ctx context.Context, name, contentType string, content io.Reader) (*environment.UploadedFile, error)
	Get(ctx context.Context, id string) (*environment.UploadedFile, error)
}

// Handler atende as rotas dos arquivos enviados.
type Handler struct {
	svc FileService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc FileService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Upload atende POST /api/files (multipart/form-data com o campo "file").
func (h *Handler) Upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, handler.MaxUploadBody)
	uploaded, header, err := r.FormFile("file")
	// O middleware de idioma passa uma cópia de r (WithContext); o net/http só
	// limpa arquivos temporários do pedido original, então RemoveAll precisa
	// rodar aqui (após defer uploaded.Close(), em ordem LIFO).
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	if handler.WriteTooLarge(w, r, err, handler.UploadLimitExceeded) {
		return
	}
	if err != nil {
		handler.WriteLocalizedError(w, r, http.StatusBadRequest, i18n.Errorf("envie o arquivo no campo \"file\": %v", err))
		return
	}
	defer uploaded.Close()

	saved, err := h.svc.Save(r.Context(), header.Filename,
		header.Header.Get("Content-Type"), uploaded)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusCreated, httpdto.UploadedFileFromDomain(saved))
}

// Get atende GET /api/files/{id} (apenas metadados).
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	f, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.UploadedFileFromDomain(f))
}
