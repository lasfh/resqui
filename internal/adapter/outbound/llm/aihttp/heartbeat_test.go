package aihttp

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHeartbeatOnSilence(t *testing.T) {
	var beats atomic.Int32
	h := StartHeartbeat(30*time.Millisecond, func(v string) {
		if v != "waiting" {
			t.Errorf("batida com %q", v)
		}
		beats.Add(1)
	}, "waiting")
	time.Sleep(250 * time.Millisecond)
	h.Stop()
	n := beats.Load()
	if n < 3 {
		t.Errorf("%d batidas em 250 ms com intervalo de 30 ms", n)
	}
	time.Sleep(100 * time.Millisecond)
	if beats.Load() != n {
		t.Error("houve batida depois de Stop")
	}
	// Emit depois de Stop continua emitindo.
	h.Emit("waiting")
	if beats.Load() != n+1 {
		t.Error("Emit depois de Stop não emitiu")
	}
}

func TestHeartbeatDefersOnActivity(t *testing.T) {
	var beats, emitted atomic.Int32
	h := StartHeartbeat(120*time.Millisecond, func(v int) {
		if v == 0 {
			beats.Add(1)
		} else {
			emitted.Add(1)
		}
	}, 0)
	defer h.Stop()
	// 360 ms de atividade a cada 20 ms: nenhuma batida.
	for i := range 18 {
		if i%2 == 0 {
			h.Touch()
		} else {
			h.Emit(1)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n := beats.Load(); n != 0 {
		t.Errorf("%d batidas no meio da atividade", n)
	}
	// Em silêncio, a batida volta.
	deadline := time.Now().Add(2 * time.Second)
	for beats.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if beats.Load() == 0 {
		t.Error("nenhuma batida depois que a atividade parou")
	}
	if emitted.Load() != 9 {
		t.Errorf("%d emissões de Emit, queria 9", emitted.Load())
	}
}

func TestHeartbeatSerializesEmits(t *testing.T) {
	var active, maxActive atomic.Int32
	emit := func(int) {
		n := active.Add(1)
		for {
			m := maxActive.Load()
			if n <= m || maxActive.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(time.Millisecond)
		active.Add(-1)
	}
	h := StartHeartbeat(time.Millisecond, emit, 0)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 20 {
				h.Emit(1)
			}
		})
	}
	wg.Wait()
	h.Stop()
	if m := maxActive.Load(); m != 1 {
		t.Errorf("%d emissões ao mesmo tempo", m)
	}
}

func TestHeartbeatNoGoroutineLeak(t *testing.T) {
	before := runtime.NumGoroutine()
	var hs []*Heartbeat[int]
	for range 50 {
		hs = append(hs, StartHeartbeat(time.Millisecond, func(int) {}, 0))
	}
	if runtime.NumGoroutine() < before+50 {
		t.Fatal("as goroutines do batimento não subiram")
	}
	time.Sleep(20 * time.Millisecond)
	for _, h := range hs {
		h.Stop()
		h.Stop()
	}
	waitForGoroutines(t, before)

	// Sem função de progresso, nem goroutine.
	noop := StartHeartbeat[int](0, nil, 0)
	if runtime.NumGoroutine() > before {
		t.Error("o batimento sem emit subiu goroutine")
	}
	noop.Emit(1)
	noop.Touch()
	noop.Stop()
}
