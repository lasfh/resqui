package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Decode lê o corpo JSON em dst com limite MaxRequestBody.
// Usa MaxBytesReader em vez de LimitReader para não truncar em silêncio e
// permitir distinguir 413 de JSON malformado (400).
func Decode(w http.ResponseWriter, r *http.Request, dst any) error {
	return DecodeLimit(w, r, dst, MaxRequestBody)
}

// DecodeLimit lê o corpo JSON em dst com um teto próprio, recusando campos desconhecidos.
func DecodeLimit(w http.ResponseWriter, r *http.Request, dst any, limit int64) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

// WriteInvalidBody responde 413 quando o corpo excede o limite ou 400 nos demais
// erros de decodificação, localizando apenas o prefixo (a causa do encoding/json
// permanece em inglês).
func WriteInvalidBody(w http.ResponseWriter, r *http.Request, err error) {
	if WriteTooLarge(w, r, err, BodyLimitExceeded) {
		return
	}
	WriteLocalizedError(w, r, http.StatusBadRequest, i18n.Errorf("corpo inválido: %w", err))
}

// BodyLimitKind identifica o recurso que excedeu o limite de tamanho para que a
// frase inteira possa ser traduzida conforme a ordem de cada idioma.
type BodyLimitKind int

const (
	// BodyLimitExceeded é o corpo JSON de uma chamada.
	BodyLimitExceeded BodyLimitKind = iota
	// UploadLimitExceeded é o payload de um multipart ou envelope fora do JSON comum.
	UploadLimitExceeded
	// FileLimitExceeded é o arquivo de uma importação.
	FileLimitExceeded
)

func (k BodyLimitKind) toError(mib int64) error {
	switch k {
	case UploadLimitExceeded:
		return i18n.Errorf("o envio passa do limite de %d MiB", mib)
	case FileLimitExceeded:
		return i18n.Errorf("o arquivo passa do limite de %d MiB", mib)
	default:
		return i18n.Errorf("o corpo passa do limite de %d MiB", mib)
	}
}

// WriteTooLarge responde 413 no idioma do pedido se err for *http.MaxBytesError
// e informa se tratou o erro.
func WriteTooLarge(w http.ResponseWriter, r *http.Request, err error, k BodyLimitKind) bool {
	maxBytesErr, ok := errors.AsType[*http.MaxBytesError](err)
	if !ok {
		return false
	}
	WriteLocalizedError(w, r, http.StatusRequestEntityTooLarge, k.toError(maxBytesErr.Limit>>20))
	return true
}

// DecodeJSONFields lê o corpo como objeto JSON em dst (recusando campos
// desconhecidos) e retorna as chaves de topo presentes.
func DecodeJSONFields(w http.ResponseWriter, r *http.Request, dst any) (dto.PresentFields, error) {
	return DecodeJSONFieldsLimit(w, r, dst, MaxRequestBody)
}

// DecodeJSONFieldsLimit é DecodeJSONFields com um teto próprio.
func DecodeJSONFieldsLimit(w http.ResponseWriter, r *http.Request, dst any, limit int64) (dto.PresentFields, error) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return nil, err
	}
	var top map[string]json.RawMessage
	// Corpo não-objeto falha na decodificação estrita logo abaixo.
	_ = json.Unmarshal(raw, &top)
	present := make(dto.PresentFields, len(top))
	for k := range top {
		present[k] = true
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return nil, err
	}
	return present, nil
}

// DecodePUT decodifica o corpo sobre base e devolve o valor e as chaves de topo
// presentes para que o serviço aplique apenas os campos enviados (ver
// apperr.ApplyPresentFields). Se limit for zero, usa MaxRequestBody.
func DecodePUT[T any](w http.ResponseWriter, r *http.Request, base T, limit int64) (T, dto.PresentFields, error) {
	next := base
	if limit == 0 {
		limit = MaxRequestBody
	}
	present, err := DecodeJSONFieldsLimit(w, r, &next, limit)
	if err != nil {
		var zero T
		return zero, nil, err
	}
	return next, present, nil
}
