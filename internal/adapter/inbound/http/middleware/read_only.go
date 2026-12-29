package middleware

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
)

// ReadOnly embrulha rotas que escrevem na árvore de uma coleção. Antes
// do handler (e antes de ler o corpo), consulta check(ctx, {id}); se houver
// erro, responde via handler.Fail (403 para coleção sincronizada, 500 em falha
// interna) e não chama next. IDs inexistentes devem devolver nil para que o
// handler responda 404. Não entra na cadeia global: envolve cada rota em routes.SyncGuards.
func ReadOnly(check func(ctx context.Context, id string) error, log *slog.Logger) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if err := check(r.Context(), r.PathValue("id")); err != nil {
				handler.Fail(w, r, log, err)
				return
			}
			next(w, r)
		}
	}
}
