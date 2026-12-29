package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
)

func isAlive(ctx context.Context) bool {
	synctest.Wait()
	return ctx.Err() == nil
}

func longRequest(ctx context.Context) *http.Request {
	return httptest.NewRequest(http.MethodGet, "/api/services/s1/events", nil).WithContext(ctx)
}

func TestLifecycleCancelsLongRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lc := NewLifecycle()
		ctx, stop := lc.Done(longRequest(t.Context()))
		defer stop()
		other, stopOther := lc.Done(longRequest(t.Context()))
		defer stopOther()
		if !isAlive(ctx) || !isAlive(other) {
			t.Fatal("o contexto caiu antes do Shutdown")
		}

		lc.Shutdown()
		lc.Shutdown()
		if isAlive(ctx) || isAlive(other) {
			t.Fatal("o Shutdown não derrubou os pedidos de vida longa")
		}
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Errorf("ctx.Err() = %v, quer Canceled", ctx.Err())
		}

		late, stopLate := lc.Done(longRequest(t.Context()))
		defer stopLate()
		if isAlive(late) {
			t.Error("o pedido que chegou depois do Shutdown ficou de pé")
		}
	})
}

func TestLifecycleFollowsRequestContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lc := NewLifecycle()
		reqCtx, reqCancel := context.WithCancel(t.Context())
		ctx, stop := lc.Done(longRequest(reqCtx))
		defer stop()
		neighbor, stopNeighbor := lc.Done(longRequest(t.Context()))

		reqCancel()
		if isAlive(ctx) {
			t.Fatal("o contexto não caiu com o do pedido")
		}
		if !isAlive(neighbor) {
			t.Fatal("o pedido que foi embora derrubou o vizinho")
		}

		stopNeighbor()
		if isAlive(neighbor) {
			t.Error("a função devolvida não soltou o contexto")
		}
		fresh, stopFresh := lc.Done(longRequest(t.Context()))
		defer stopFresh()
		if !isAlive(fresh) {
			t.Error("soltar um pedido encerrou a vida do servidor")
		}
		lc.Shutdown()
		if isAlive(fresh) {
			t.Error("o Shutdown não derrubou o pedido que seguia de pé")
		}
	})
}

func TestNilLifecycleNeverCancels(t *testing.T) {
	for name, lc := range map[string]*Lifecycle{"nil": nil, "zero": {}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reqCtx, reqCancel := context.WithCancel(t.Context())
				ctx, stop := lc.Done(longRequest(reqCtx))
				defer stop()

				lc.Shutdown()
				if !isAlive(ctx) {
					t.Fatal("o Shutdown de uma vida nula derrubou o pedido")
				}
				reqCancel()
				if isAlive(ctx) {
					t.Error("o contexto não caiu com o do pedido")
				}
			})
		})
	}
}
