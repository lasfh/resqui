package handler

import (
	"encoding/json"
	"net/http"

	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// WriteJSON responde v em JSON com o status informado (ou só status se v for nil).
// Erros de serialização ou escrita são ignorados porque o status já foi enviado
// e esta função não recebe o logger injetado da API.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

// LocalizeResponse define Content-Language, acrescenta Vary: Accept-Language
// (preservando valores anteriores, como Origin do CORS) e devolve o locale do
// pedido (pt-BR se r for nil).
func LocalizeResponse(w http.ResponseWriter, r *http.Request) i18n.Locale {
	l := i18n.PtBR
	if r != nil {
		l = i18n.FromContext(r.Context())
	}
	w.Header().Set("Content-Language", string(l))
	w.Header().Add("Vary", "Accept-Language")
	return l
}

// WriteLocalizedError responde err no formato {"error": "..."} no idioma do
// pedido (pt-BR se r for nil). Destinada a erros originados na camada HTTP;
// erros vindos dos serviços passam por Fail.
func WriteLocalizedError(w http.ResponseWriter, r *http.Request, status int, err error) {
	l := LocalizeResponse(w, r)
	WriteJSON(w, status, dto.ErrorResponse{Error: i18n.Localize(err, l)})
}
