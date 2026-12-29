package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// errInternalServer é a mensagem genérica localizada devolvida nas respostas
// HTTP 500 para que erros internos, mensagens SQL e stack traces nunca vazem ao cliente.
var errInternalServer = i18n.New("erro interno do servidor")

// StatusFor mapeia um Kind de erro de aplicação para o código de status HTTP
// semântico correspondente. Tipos desconhecidos caem em 500 Internal Server Error.
func StatusFor(k apperr.Kind) int {
	switch k {
	case apperr.InvalidInput:
		return http.StatusBadRequest
	case apperr.Forbidden:
		return http.StatusForbidden
	case apperr.NotFound:
		return http.StatusNotFound
	case apperr.Conflict:
		return http.StatusConflict
	case apperr.TooLarge:
		return http.StatusRequestEntityTooLarge
	case apperr.Unprocessable:
		return http.StatusUnprocessableEntity
	case apperr.TooManyRequests:
		return http.StatusTooManyRequests
	case apperr.NotImplemented:
		return http.StatusNotImplemented
	case apperr.ExternalFailure:
		return http.StatusBadGateway
	case apperr.Unavailable:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

// Fail traduz um erro de aplicação para uma resposta HTTP JSON localizada.
//
// Em 500 Internal Server Error, o erro completo é registrado uma vez no logger
// injetado (com o padrão da rota em vez do caminho bruto, para não vazar
// segredos da URL), enquanto a resposta devolve uma mensagem genérica localizada
// sem expor detalhes internos ou de SQL.
func Fail(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	status, msg := http.StatusInternalServerError, err
	if appErr, ok := errors.AsType[*apperr.Error](err); ok && appErr != nil {
		status, msg = StatusFor(appErr.Kind), appErr.Err
	}
	if status == http.StatusInternalServerError {
		if log != nil {
			ctx, route := context.Background(), ""
			if r != nil {
				ctx, route = r.Context(), r.Pattern
			}
			log.ErrorContext(ctx, "falha ao atender o pedido", "route", route, "error", err)
		}
		WriteLocalizedError(w, r, status, errInternalServer)
		return
	}
	WriteLocalizedError(w, r, status, msg)
}
