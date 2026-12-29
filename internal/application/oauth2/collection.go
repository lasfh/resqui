package oauth2

import "context"

// Propaga o ID da coleção pelo contexto até auth.TokenManager (CacheKey) sem
// alterar as assinaturas entre internal/application/run e o engine.
type tokenCollectionKey struct{}

// WithTokenCollection marca ctx com a coleção dona dos tokens (vazio = avulsa).
func WithTokenCollection(ctx context.Context, collectionID string) context.Context {
	return context.WithValue(ctx, tokenCollectionKey{}, collectionID)
}

// TokenCollectionFromContext devolve o ID da coleção marcado em ctx (vazio se ausente).
func TokenCollectionFromContext(ctx context.Context) string {
	id, _ := ctx.Value(tokenCollectionKey{}).(string)
	return id
}

// NormalizeTokenPrefix prefixa a chave com "collectionID:" (ou "avulsa:") para que
// apagar tokens de "c1" nunca alcance "c10".
func NormalizeTokenPrefix(collectionID string) string {
	if collectionID == "" {
		return "avulsa:"
	}
	return collectionID + ":"
}
