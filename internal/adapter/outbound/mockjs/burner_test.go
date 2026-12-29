package mockjs

import (
	"context"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Nenhum temporizador armado por um handle comum sobrevive à resposta.

const burner = `function handle(req, ctx) { setInterval(() => { for (;;) {} }, 10); return { status: 200 }; }`

// No trabalhador: o armar do queimador nem sai para o pai, e um vencimento
// forjado não acha closure.
func TestBurnerDoesNotArmAnything(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: burner})
	r := callStream(t, m, "m", getRequest("/x"), 9)
	if r.res == nil || r.res.Status != 200 || len(r.done.actions) != 0 || r.done.discarded != 1 {
		t.Fatalf("resposta = %+v", r)
	}
	for range 3 {
		startTime := time.Now()
		if a := runBatch(t, m, parentEvent{E: eventTimer, Tid: 1}); len(a) != 0 || time.Since(startTime) > 50*time.Millisecond {
			t.Fatalf("o queimador rodou: %+v em %v", a, time.Since(startTime))
		}
	}
}

// De ponta a ponta: depois de UM pedido ao queimador, nenhum temporizador no
// pai, o trabalhador parado e o pedido seguinte da coleção na hora.
func TestBurnerDoesNotSurviveResponse(t *testing.T) {
	s := newSupervisor(t, Config{})
	ctx := context.Background()
	prog := program("c1", source("queima", "/queima", burner), source("conta", "/conta", crud))
	if res := s.Handle(ctx, prog, "conta", getRequest("/conta")); res.Error != nil {
		t.Fatal(res.Error)
	}
	res := s.Handle(ctx, prog, "queima", getRequest("/queima"))
	line := i18n.T(i18n.PtBR, "%d temporizador(es) descartado(s): o handle já respondeu", 1)
	if res.Error != nil || res.Response.Status != 200 || len(res.Logs) != 1 || res.Logs[0] != line {
		t.Fatalf("queimador = %+v %+v %q", res.Response, res.Error, res.Logs)
	}
	if n, tm, p := s.count("c1"); n+tm+p != 0 {
		t.Fatalf("no pai: %d conexões, %d temporizadores, %d pendentes", n, tm, p)
	}
	cpuBefore, pid := workerCPU(t, s, "c1")
	time.Sleep(time.Second)
	var worst time.Duration
	for range 10 {
		startTime := time.Now()
		if res := s.Handle(ctx, prog, "conta", getRequest("/conta")); res.Error != nil {
			t.Fatal(res.Error)
		}
		worst = max(worst, time.Since(startTime))
	}
	if worst > 50*time.Millisecond {
		t.Errorf("o pedido seguinte levou %v", worst)
	}
	if pid > 0 {
		cpuAfter, _ := workerCPU(t, s, "c1")
		if spent := cpuAfter - cpuBefore; spent > 200*time.Millisecond {
			t.Errorf("o trabalhador gastou %v de CPU em 1 s sem cliente", spent)
		}
		t.Logf("CPU do trabalhador em ~1 s sem cliente: %v; pedido seguinte: pior de 10 em %v", cpuAfter-cpuBefore, worst)
	} else {
		t.Logf("pedido seguinte: pior de 10 em %v (a CPU do trabalhador não se lê neste modo)", worst)
	}
}

// workerCPU lê a CPU acumulada via ps (não disponível no Windows).
func workerCPU(t *testing.T, s *Supervisor, id string) (time.Duration, int) {
	t.Helper()
	if containerMode() || runtime.GOOS == "windows" {
		return 0, 0
	}
	s.mu.Lock()
	c := s.collections[id]
	s.mu.Unlock()
	c.mu.Lock()
	pid := c.proc.pid()
	c.mu.Unlock()
	outBuf, err := exec.Command("ps", "-o", "time=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		t.Logf("ps: %v", err)
		return 0, 0
	}
	// time= vem como [[dd-]hh:]mm:ss[.cc]
	var secs float64
	field := strings.TrimSpace(string(outBuf))
	if i := strings.IndexByte(field, '-'); i >= 0 {
		days, _ := strconv.ParseFloat(field[:i], 64)
		secs, field = days*24*3600, field[i+1:]
	}
	var part float64
	for p := range strings.SplitSeq(field, ":") {
		v, _ := strconv.ParseFloat(p, 64)
		part = part*60 + v
	}
	return time.Duration((secs + part) * float64(time.Second)), pid
}
