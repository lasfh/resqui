package containerservice

import (
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/service"
)

func TestRingKeepsAtMost5000Lines(t *testing.T) {
	c := newConsole()
	for range maxConsoleLines + 10 {
		c.write(service.ServiceLogStdout, "x")
	}
	backlog, dropped, _, sub := c.subscribe(0, i18n.PtBR)
	defer c.unsubscribe(sub)
	if len(backlog) != maxConsoleLines || dropped != 10 {
		t.Fatalf("guardadas %d, descartadas %d", len(backlog), dropped)
	}
	if backlog[0].Seq != 11 || backlog[len(backlog)-1].Seq != maxConsoleLines+10 {
		t.Fatalf("seq de %d a %d", backlog[0].Seq, backlog[len(backlog)-1].Seq)
	}
}

func TestRingKeepsAtMost2MiB(t *testing.T) {
	c := newConsole()
	line := strings.Repeat("y", 4<<10)
	for range 600 { // 2,4 MiB
		c.write(service.ServiceLogStdout, line)
	}
	backlog, dropped, _, sub := c.subscribe(0, i18n.PtBR)
	defer c.unsubscribe(sub)
	total := 0
	for _, l := range backlog {
		total += len(l.Text)
	}
	if total > maxConsoleBytes || total < maxConsoleBytes-len(line) || dropped == 0 {
		t.Fatalf("bytes guardados %d, descartadas %d", total, dropped)
	}
	if uint64(len(backlog))+dropped != 600 {
		t.Fatalf("guardadas %d + descartadas %d != 600", len(backlog), dropped)
	}
}

func TestSubscribeWithAfterReturnsOnlyMissingLines(t *testing.T) {
	c := newConsole()
	for range 5 {
		c.write(service.ServiceLogStdout, "l")
	}
	backlog, dropped, _, sub := c.subscribe(3, i18n.PtBR)
	defer c.unsubscribe(sub)
	if len(backlog) != 2 || backlog[0].Seq != 4 || dropped != 0 {
		t.Fatalf("backlog %+v, descartadas %d", backlog, dropped)
	}
	c.write(service.ServiceLogStderr, "nova")
	if v := <-sub.ch; v.Log == nil || v.Log.Seq != 6 {
		t.Fatalf("ao vivo = %+v", v)
	}
	// O after do fim exato não traz nada nem acusa descarte.
	backlog, dropped, reset, sub2 := c.subscribe(6, i18n.PtBR)
	defer c.unsubscribe(sub2)
	if len(backlog) != 0 || dropped != 0 || reset {
		t.Fatalf("after no fim: %d linhas, %d descartadas, reset %v", len(backlog), dropped, reset)
	}
}

func TestSlowSubscriberDropsLinesButNotStatuses(t *testing.T) {
	c := newConsole()
	_, _, _, sub := c.subscribe(0, i18n.PtBR)
	for range subscriberBuffer + 5 {
		c.write(service.ServiceLogStdout, "l")
	}
	if len(sub.ch) != subscriberBuffer {
		t.Fatalf("fila = %d", len(sub.ch))
	}
	// O estado que não cabe fecha a assinatura: quem reconecta com o after
	// recebe o que faltou.
	c.publishStatus(service.ServiceStatus{State: service.ServiceStateReady})
	n := 0
	for range sub.ch {
		n++
	}
	if n != subscriberBuffer {
		t.Fatalf("eventos antes do fim = %d", n)
	}
	c.unsubscribe(sub) // depois de fechado, não entra em pânico
}

func TestLongLineIsTruncatedAt8KiB(t *testing.T) {
	c := newConsole()
	w := &lineWriter{c: c, src: service.ServiceLogStdout}
	long := strings.Repeat("é", 6<<10) // 12 KiB, dois bytes por caractere
	w.Write([]byte(long[:5000]))
	w.Write([]byte(long[5000:] + "\ncurta\n"))
	w.Write([]byte("sem quebra"))
	w.close()
	backlog, _, _, sub := c.subscribe(0, i18n.PtBR)
	defer c.unsubscribe(sub)
	if len(backlog) != 3 {
		t.Fatalf("linhas = %d: %v", len(backlog), backlog)
	}
	truncated := backlog[0].Text
	if !strings.HasSuffix(truncated, truncationMark) || len(truncated) > maxLineBytes+len(truncationMark) || !utf8.ValidString(truncated) {
		t.Fatalf("linha cortada com %d bytes, válida %v", len(truncated), utf8.ValidString(truncated))
	}
	if backlog[1].Text != "curta" || backlog[2].Text != "sem quebra" {
		t.Fatalf("linhas seguintes = %q, %q", backlog[1].Text, backlog[2].Text)
	}
}

func TestLineWithInvalidBytesAndCRLFIsSanitized(t *testing.T) {
	c := newConsole()
	w := &lineWriter{c: c, src: service.ServiceLogStderr}
	w.Write([]byte("ab\xffcd\r\n"))
	backlog, _, _, sub := c.subscribe(0, i18n.PtBR)
	defer c.unsubscribe(sub)
	if backlog[0].Text != "ab\uFFFDcd" {
		t.Fatalf("linha = %q", backlog[0].Text)
	}
}

// TestSlowSubscriberSeesSeqGap verifica que linhas descartadas aparecem
// como saltos no Seq, tanto no meio quanto no fim de uma rajada (via recuperação).
func TestSlowSubscriberSeesSeqGap(t *testing.T) {
	c := newConsole()
	_, _, _, sub := c.subscribe(0, i18n.PtBR)
	defer c.unsubscribe(sub)
	var received []uint64
	read := func(n int) {
		t.Helper()
		for range n {
			select {
			case v := <-sub.ch:
				received = append(received, v.Log.Seq)
			case <-time.After(2 * time.Second):
				t.Fatalf("faltou evento: recebidas %d", len(received))
			}
		}
	}
	// Meio da rajada: 600 linhas sem ler, 88 puladas; a seguinte, que cabe,
	// chega com o salto.
	for range 600 {
		c.write(service.ServiceLogStdout, "l")
	}
	read(subscriberBuffer)
	c.write(service.ServiceLogStdout, "depois")
	read(1)
	if got := received[len(received)-1]; got != 601 {
		t.Fatalf("a linha depois do buraco = %d, esperava 601", got)
	}
	// Fim da rajada: 600 linhas sem ler e nenhuma depois; a recuperação
	// entrega a última, com o salto até ela.
	for range 600 {
		c.write(service.ServiceLogStdout, "l")
	}
	read(subscriberBuffer)
	read(1)
	if got := received[len(received)-1]; got != 1201 {
		t.Fatalf("a última linha recuperada = %d, esperava 1201", got)
	}
	// Como a API conta: cada salto são linhas descartadas, e entregues mais
	// descartadas é o total escrito.
	var last, dropped uint64
	for _, s := range received {
		if s <= last {
			t.Fatalf("seq fora de ordem: %d depois de %d", s, last)
		}
		dropped += s - last - 1
		last = s
	}
	if uint64(len(received))+dropped != 1201 {
		t.Fatalf("entregues %d + descartadas %d != 1201", len(received), dropped)
	}
}

func TestBurstWithSlowReaderDoesNotHideLines(t *testing.T) {
	c := newConsole()
	_, _, _, sub := c.subscribe(0, i18n.PtBR)
	defer c.unsubscribe(sub)
	const total = 6000
	done := make(chan [2]uint64)
	go func() {
		var delivered, dropped, last uint64
		for v := range sub.ch {
			s := v.Log.Seq
			dropped += s - last - 1
			last = s
			delivered++
			if delivered%64 == 0 {
				time.Sleep(time.Millisecond)
			}
			if s == total {
				break
			}
		}
		done <- [2]uint64{delivered, dropped}
	}()
	for i := range total {
		c.write(service.ServiceLogStdout, "linha "+strconv.Itoa(i))
	}
	select {
	case r := <-done:
		if r[0]+r[1] != total {
			t.Fatalf("entregues %d + descartadas %d != %d", r[0], r[1], total)
		}
		t.Logf("entregues %d, descartadas %d", r[0], r[1])
	case <-time.After(5 * time.Second):
		t.Fatal("a última linha da rajada nunca chegou")
	}
}

func TestResquiLinesUseSubscriberLocale(t *testing.T) {
	c := newConsole()
	info := messageInfo{port: 8080}
	status := service.ServiceStatus{State: service.ServiceStateStarting}
	c.writeLocal(service.ServiceLogResqui, func(l i18n.Locale) string { return statusMessage(status, info, l) })
	c.write(service.ServiceLogStdout, "listening on 8080")
	backlog, _, _, en := c.subscribe(0, i18n.En)
	defer c.unsubscribe(en)
	if backlog[0].Text != "Starting… waiting for port 8080." || backlog[1].Text != "listening on 8080" {
		t.Fatalf("backlog em inglês = %q, %q", backlog[0].Text, backlog[1].Text)
	}
	_, _, _, es := c.subscribe(2, i18n.Es)
	defer c.unsubscribe(es)
	_, _, _, pt := c.subscribe(2, i18n.PtBR)
	defer c.unsubscribe(pt)
	c.writeLocal(service.ServiceLogResqui, func(l i18n.Locale) string { return emulationWarning("alpine:3", l) })
	for _, tc := range []struct {
		sub  *subscriber
		want string
	}{
		{en, "Image alpine:3: it will run emulated"},
		{es, "Imagen alpine:3: se ejecutará emulada"},
		{pt, "Imagem alpine:3: vai rodar emulada"},
	} {
		line := (<-tc.sub.ch).Log
		if line.Seq != 3 || !strings.HasPrefix(line.Text, tc.want) {
			t.Fatalf("%s: linha = %+v", tc.sub.locale, line)
		}
	}
}

func TestAfterFromAnotherSessionResetsFromZero(t *testing.T) {
	c := newConsole()
	for range 5 {
		c.write(service.ServiceLogStdout, "l")
	}
	backlog, dropped, reset, sub := c.subscribe(300, i18n.PtBR)
	if !reset || len(backlog) != 5 || backlog[0].Seq != 1 || dropped != 0 {
		t.Fatalf("after 300 num anel de 5: reset %v, %d linhas, descartadas %d", reset, len(backlog), dropped)
	}
	c.write(service.ServiceLogStdout, "nova")
	if v := (<-sub.ch).Log; v == nil || v.Seq != 6 {
		t.Fatalf("ao vivo depois do reset = %+v", v)
	}
	c.unsubscribe(sub)
	// Com o anel já girado, o reset diz também o que saiu dele.
	for range maxConsoleLines + 10 {
		c.write(service.ServiceLogStdout, "l")
	}
	backlog, dropped, reset, sub2 := c.subscribe(1<<40, i18n.PtBR)
	defer c.unsubscribe(sub2)
	if !reset || len(backlog) != maxConsoleLines || dropped != 16 {
		t.Fatalf("anel girado: reset %v, %d linhas, descartadas %d", reset, len(backlog), dropped)
	}
}

func TestBuildOutputSkipsEmptyLines(t *testing.T) {
	c := newConsole()
	build := &lineWriter{c: c, src: service.ServiceLogResqui, skipEmpty: true}
	build.Write([]byte("#1 [internal] load build definition\n\n   \n#1 DONE 0.0s\n\n"))
	build.close()
	server := &lineWriter{c: c, src: service.ServiceLogStdout}
	server.Write([]byte("a\n\nb\n"))
	backlog, _, _, sub := c.subscribe(0, i18n.PtBR)
	defer c.unsubscribe(sub)
	var texts []string
	for _, l := range backlog {
		texts = append(texts, l.Src+":"+l.Text)
	}
	if got := strings.Join(texts, "|"); got != "resqui:#1 [internal] load build definition|resqui:#1 DONE 0.0s|stdout:a|stdout:|stdout:b" {
		t.Fatalf("linhas = %q", got)
	}
}

// Linhas vazias dentro de um passo do BuildKit chegam só com o prefixo
// "#N <tempo>" e devem ser filtradas na construção; linhas com conteúdo e
// saída do servidor permanecem intactas.
func TestBuildOutputSkipsBuildKitPrefixOnlyLines(t *testing.T) {
	c := newConsole()
	build := &lineWriter{c: c, src: service.ServiceLogResqui, skipEmpty: true, skipBuildKitEmpty: true}
	build.Write([]byte(strings.Join([]string{
		"#8 [3/3] RUN [\"npm\",\"install\",\"--omit=dev\"]",
		"#8 0.677 ",
		"#8 0.678 ",
		"#8 0.679\t",
		"#8 0.680 added 1 package in 1s",
		"#8 0.681 0.677",
		"#8 0.682 #8 0.677 ",
		"#12 12.5 ",
		"#8 DONE 0.9s",
		"#8 CACHED",
		"# 0.677 ",
		"#x 0.677 ",
		"",
	}, "\n")))
	build.close()
	server := &lineWriter{c: c, src: service.ServiceLogStdout}
	server.Write([]byte("#8 0.677 \n"))
	backlog, _, _, sub := c.subscribe(0, i18n.PtBR)
	defer c.unsubscribe(sub)
	var texts []string
	for _, l := range backlog {
		texts = append(texts, l.Src+":"+l.Text)
	}
	want := strings.Join([]string{
		"resqui:#8 [3/3] RUN [\"npm\",\"install\",\"--omit=dev\"]",
		"resqui:#8 0.680 added 1 package in 1s",
		"resqui:#8 0.681 0.677",
		"resqui:#8 0.682 #8 0.677 ",
		"resqui:#8 DONE 0.9s",
		"resqui:#8 CACHED",
		"resqui:# 0.677 ",
		"resqui:#x 0.677 ",
		"stdout:#8 0.677 ",
	}, "|")
	if got := strings.Join(texts, "|"); got != want {
		t.Fatalf("linhas:\n%q\nqueria:\n%q", got, want)
	}
}

func TestIsEmptyBuildKitLine(t *testing.T) {
	for line, want := range map[string]bool{
		"#8 0.677 ":          true,
		"#8 0.677":           true,
		"#8 12 ":             true,
		"#8":                 true,
		"#8 0.677 x":         false,
		"#8 DONE 0.4s":       false,
		"#8 0.677 0.678":     false,
		"8 0.677 ":           false,
		"#8a 0.677 ":         false,
		" #8 0.677 ":         false,
		"#8 0.6.7 ":          false,
		"":                   false,
		"#8 sha256:abc 1.2s": false,
	} {
		if got := isEmptyBuildKitLine(line); got != want {
			t.Errorf("isEmptyBuildKitLine(%q) = %v; queria %v", line, got, want)
		}
	}
}
