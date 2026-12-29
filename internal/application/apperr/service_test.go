package apperr

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

var allKinds = []Kind{
	Internal, InvalidInput, Forbidden, NotFound, Conflict, TooLarge,
	Unprocessable, TooManyRequests, NotImplemented, ExternalFailure, Unavailable,
}

func TestKindsAreDistinctAndInternalIsZero(t *testing.T) {
	var zero Kind
	if zero != Internal {
		t.Errorf("o zero de Kind = %d, quer Internal", zero)
	}
	seen := map[Kind]bool{}
	for _, kind := range allKinds {
		if seen[kind] {
			t.Errorf("o tipo %d aparece duas vezes", kind)
		}
		seen[kind] = true
	}
	if len(seen) != 11 {
		t.Errorf("%d tipos, quer 11", len(seen))
	}
}

func TestFailAndKindOf(t *testing.T) {
	cause := errors.New("o nome é obrigatório")
	for _, kind := range allKinds {
		if err := Fail(kind, nil); err != nil {
			t.Errorf("Fail(%d, nil) = %v, quer nil", kind, err)
		}
		err := Fail(kind, cause)
		if err.Error() != cause.Error() {
			t.Errorf("Fail(%d).Error() = %q, quer %q", kind, err.Error(), cause.Error())
		}
		if !errors.Is(err, cause) {
			t.Errorf("Fail(%d): errors.Is não enxerga a causa", kind)
		}
		if got := KindOf(err); got != kind {
			t.Errorf("KindOf(Fail(%d)) = %d", kind, got)
		}
		if got := KindOf(fmt.Errorf("por fora: %w", err)); got != kind {
			t.Errorf("KindOf do erro embrulhado = %d, quer %d", got, kind)
		}
	}

	if got := KindOf(cause); got != Internal {
		t.Errorf("KindOf(erro sem tipo) = %d, quer Internal", got)
	}
	if got := KindOf(nil); got != Internal {
		t.Errorf("KindOf(nil) = %d, quer Internal", got)
	}
	if got := KindOf(Fail(Forbidden, Fail(NotFound, cause))); got != Forbidden {
		t.Errorf("KindOf(tipo sobre tipo) = %d, quer Forbidden", got)
	}

	if appErr, ok := errors.AsType[*Error](Fail(Conflict, cause)); !ok || appErr.Kind != Conflict || appErr.Err != cause {
		t.Errorf("errors.AsType = %+v", appErr)
	}
}

func TestFailRemainsLocalizable(t *testing.T) {
	err := Fail(InvalidInput, i18n.New("informe ao menos uma variável"))
	for l, want := range map[i18n.Locale]string{
		i18n.PtBR: "informe ao menos uma variável",
		i18n.En:   "provide at least one variable",
		i18n.Es:   "indica al menos una variable",
	} {
		if got := i18n.Localize(err, l); got != want {
			t.Errorf("em %s = %q, quer %q", l, got, want)
		}
	}
}

func TestUnwrapMessage(t *testing.T) {
	cause := errors.New("nada foi pedido nesta conexão")
	if got := UnwrapMessage(Fail(InvalidInput, cause)); got != cause {
		t.Errorf("UnwrapMessage(Fail) = %v, quer a causa", got)
	}
	if got := UnwrapMessage(fmt.Errorf("por fora: %w", Fail(InvalidInput, cause))); got != cause {
		t.Errorf("UnwrapMessage(embrulhado) = %v, quer a causa", got)
	}
	if got := UnwrapMessage(cause); got != cause {
		t.Errorf("UnwrapMessage(erro sem tipo) = %v, quer o mesmo erro", got)
	}
	if got := UnwrapMessage(nil); got != nil {
		t.Errorf("UnwrapMessage(nil) = %v, quer nil", got)
	}
}

func TestErrorWithoutCauseDoesNotPanic(t *testing.T) {
	if got := (&Error{Kind: Conflict}).Error(); got != "" {
		t.Errorf("Error() sem causa = %q, quer vazio", got)
	}
	var nilErr *Error
	if got := nilErr.Error(); got != "" {
		t.Errorf("Error() do ponteiro nil = %q, quer vazio", got)
	}
	if nilErr.Unwrap() != nil {
		t.Error("Unwrap() do ponteiro nil devia ser nil")
	}
	var err error = nilErr
	if got := KindOf(err); got != Internal {
		t.Errorf("KindOf(ponteiro nil) = %d, quer Internal", got)
	}
	if got := UnwrapMessage(err); got != err {
		t.Errorf("UnwrapMessage(ponteiro nil) = %v, quer o mesmo erro", got)
	}
}

func TestFromRepository(t *testing.T) {
	disk := errors.New("disco cheio")
	cases := []struct {
		name string
		err  error
		kind Kind
		text string
	}{
		{"não encontrado", shared.ErrNotFound, NotFound, "buscar coleção: não encontrado"},
		{"não encontrado embrulhado", fmt.Errorf("ler linha: %w", shared.ErrNotFound), NotFound, "buscar coleção: não encontrado"},
		{"ciclo", shared.ErrCycle, InvalidInput, "movimento criaria um ciclo na árvore"},
		{"teto de serviços", domsvc.ErrServiceLimit, Conflict, domsvc.ErrServiceLimit.Error()},
		{"conflito de serviço", domsvc.ErrServiceConflict, Conflict, "o nome ou o prefixo já é de outro serviço da coleção"},
		{"conflito de mock", dommock.ErrMockConflict, Conflict, dommock.ErrMockConflict.Error()},
		{
			"conflito de serviço embrulhado", fmt.Errorf("importar coleção: %w", domsvc.ErrServiceLimit), Conflict,
			"importar coleção: " + domsvc.ErrServiceLimit.Error(),
		},
		{"o resto", disk, Internal, "buscar coleção: disco cheio"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := FromRepository(c.err, i18n.New("buscar coleção"))
			if got := KindOf(err); got != c.kind {
				t.Errorf("tipo = %d, quer %d", got, c.kind)
			}
			if err.Error() != c.text {
				t.Errorf("mensagem = %q, quer %q", err.Error(), c.text)
			}
			// Exceto no 404, a causa original permanece na cadeia para errors.Is.
			if c.kind != NotFound && !errors.Is(err, c.err) {
				t.Error("errors.Is não enxerga a causa do repositório")
			}
		})
	}

	if err := FromRepository(nil, i18n.New("buscar coleção")); err != nil {
		t.Errorf("FromRepository(nil) = %v, quer nil", err)
	}
}

func TestFromRepositoryInRequestLocale(t *testing.T) {
	// Usa erro comum para não depender do catálogo de outro pacote.
	ctxErr := errors.New("contexto")
	notFound := FromRepository(shared.ErrNotFound, ctxErr)
	for l, want := range map[i18n.Locale]string{
		i18n.PtBR: "contexto: não encontrado",
		i18n.En:   "contexto: not found",
		i18n.Es:   "contexto: no encontrado",
	} {
		if got := i18n.Localize(notFound, l); got != want {
			t.Errorf("404 em %s = %q, quer %q", l, got, want)
		}
	}
	conflict := FromRepository(domsvc.ErrServiceConflict, ctxErr)
	if got := i18n.Localize(conflict, i18n.En); !strings.Contains(got, "already belongs to another service") {
		t.Errorf("409 em en = %q", got)
	}
	internal := FromRepository(errors.New("disk full"), ctxErr)
	if got := i18n.Localize(internal, i18n.En); got != "contexto: disk full" {
		t.Errorf("500 em en = %q", got)
	}
}
