package handler

import (
	"context"
	"net/http"
)

// Lifecycle sinaliza o início do encerramento do servidor para requisições de
// longa duração (como console de serviço e SSE). Um *Lifecycle nil nunca encerra.
type Lifecycle struct {
	ctx    context.Context
	cancel context.CancelFunc
}

// NewLifecycle cria um Lifecycle para o servidor HTTP.
func NewLifecycle() *Lifecycle {
	ctx, cancel := context.WithCancel(context.Background())
	return &Lifecycle{ctx: ctx, cancel: cancel}
}

// Shutdown cancela o contexto de vida longa de forma idempotente.
// Deve ser registrado em http.Server.RegisterOnShutdown porque Shutdown aguarda
// requisições em curso sem cancelar seus contextos.
func (l *Lifecycle) Shutdown() {
	if l != nil && l.cancel != nil {
		l.cancel()
	}
}

// Done devolve um contexto derivado de r.Context() que também é cancelado
// por Shutdown, junto com a função de limpeza (chame com defer).
func (l *Lifecycle) Done(r *http.Request) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(r.Context())
	if l == nil || l.ctx == nil {
		return ctx, cancel
	}
	stop := context.AfterFunc(l.ctx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}
