// Package script reúne a conferência de sintaxe de scripts (sem executá-los)
// e a lista de variáveis dinâmicas.
//
// Neste pacote, script.X refere-se ao sandbox em internal/adapter/outbound/script.
package script

import (
	"context"

	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/variable"
)

// Service oferece conferência de script e variáveis dinâmicas sem estado.
type Service struct{}

// NewService devolve o serviço.
func NewService() *Service {
	return &Service{}
}

// Check valida a sintaxe de um script sem executá-lo. Acima de MaxCodeSize
// retorna apperr.TooLarge; erros de sintaxe voltam como OK=false com a posição.
func (s *Service) Check(ctx context.Context, code string) (dto.CheckResult, error) {
	if len(code) > script.MaxCodeSize {
		return dto.CheckResult{}, apperr.Fail(apperr.TooLarge,
			i18n.Errorf("o script passa do limite de %d MiB", script.MaxCodeSize>>20))
	}
	// A mensagem do erro de sintaxe sai no idioma do pedido.
	if e := script.CheckContext(ctx, code); e != nil {
		return dto.CheckResult{Error: &dto.ScriptError{
			Name: e.Name, Message: e.Message, Line: e.Line, Column: e.Column,
		}}, nil
	}
	return dto.CheckResult{OK: true}, nil
}

// DynamicVariables lista as variáveis dinâmicas ({{$guid}}, {{$timestamp}}...)
// para o autocompletar usar a mesma lista do servidor.
func (s *Service) DynamicVariables(_ context.Context) ([]string, error) {
	return variable.DynamicNames(), nil
}
