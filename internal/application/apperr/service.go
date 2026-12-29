// Package apperr fornece classificação compartilhada de erros da camada de
// aplicação, tradução de erros de repositório, cópia parcial de campos em PUT,
// validação de patch de variáveis e normalização de slices não nulos.
//
// Os casos de uso classificam erros com Kind em vez de códigos HTTP; os
// adaptadores de entrada traduzem cada Kind para o status do protocolo.
package apperr

import (
	"errors"

	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Kind classifica uma falha da aplicação independentemente do protocolo de transporte.
type Kind int

const (
	// Internal indica falha inesperada do servidor (HTTP 500).
	// É o valor zero de propósito para que erros não classificados virem Internal.
	Internal Kind = iota
	// InvalidInput indica entrada malformada ou semanticamente inválida (HTTP 400).
	InvalidInput
	// Forbidden indica ação não permitida para quem chamou (HTTP 403).
	Forbidden
	// NotFound indica que a entidade ou sessão pedida não existe (HTTP 404).
	NotFound
	// Conflict indica conflito de estado com recursos existentes (HTTP 409).
	Conflict
	// TooLarge indica conteúdo acima de um limite da aplicação (HTTP 413).
	TooLarge
	// Unprocessable indica entrada bem formada que não pode ser processada (HTTP 422).
	Unprocessable
	// TooManyRequests indica que o limite de concorrência ou taxa foi atingido (HTTP 429).
	TooManyRequests
	// NotImplemented indica operação indisponível nesta compilação ou ambiente (HTTP 501).
	NotImplemented
	// ExternalFailure indica falha ao falar com uma dependência externa (HTTP 502).
	ExternalFailure
	// Unavailable indica que um colaborador opcional em tempo de execução não está ativo (HTTP 503).
	Unavailable
)

// Error embrulha uma causa subjacente com um Kind de aplicação.
type Error struct {
	Kind Kind
	Err  error
}

// Error devolve a mensagem da causa subjacente.
func (e *Error) Error() string {
	if e == nil || e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

// Unwrap expõe a causa subjacente para errors.Is, errors.As e i18n.Localize.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Fail associa o tipo k a err. Se err for nil, devolve nil.
func Fail(k Kind, err error) error {
	if err == nil {
		return nil
	}
	return &Error{Kind: k, Err: err}
}

// KindOf devolve o Kind do *Error mais externo na cadeia de err, ou Internal se não houver.
func KindOf(err error) Kind {
	if appErr, ok := errors.AsType[*Error](err); ok && appErr != nil {
		return appErr.Kind
	}
	return Internal
}

// UnwrapMessage devolve o erro subjacente sem o embrulho *Error mais externo.
func UnwrapMessage(err error) error {
	if appErr, ok := errors.AsType[*Error](err); ok && appErr != nil {
		return appErr.Err
	}
	return err
}

// FromRepository mapeia sentinelas conhecidas de domínio/repositório para
// erros classificados da aplicação, preservando a mensagem de contexto localizada.
func FromRepository(err, op error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, shared.ErrNotFound):
		return Fail(NotFound, i18n.Errorf("%v: não encontrado", op))
	case errors.Is(err, shared.ErrCycle):
		return Fail(InvalidInput, err)
	case errors.Is(err, domsvc.ErrServiceLimit), errors.Is(err, domsvc.ErrServiceConflict), errors.Is(err, dommock.ErrMockConflict):
		return Fail(Conflict, err)
	default:
		return Fail(Internal, i18n.Errorf("%v: %w", op, err))
	}
}
