package apperr

import "github.com/lasfh/resqui/internal/domain/shared"

// NonNilSlice devolve s intacto se não for nil, ou um slice vazio para que o
// JSON serialize [] em vez de null.
func NonNilSlice[T any](s []T) []T {
	return shared.NonNil(s)
}
