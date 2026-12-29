package sqlite

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/script"
)

func TestHistoryLimitsScriptOutput(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	resp := &execution.Response{Status: 200, Script: &script.ScriptReport{}}
	for i := range 300 {
		resp.Tests = append(resp.Tests, script.TestResult{Name: fmt.Sprint(i), Passed: true})
		resp.Console = append(resp.Console, script.ConsoleEntry{Level: "log", Message: fmt.Sprint(i)})
	}
	for i := range 30 {
		resp.Script.Changes = append(resp.Script.Changes, script.VariableRef{Scope: "globals", Key: fmt.Sprint(i)})
		resp.Script.Warnings = append(resp.Script.Warnings, fmt.Sprint(i))
	}
	if err := st.AddHistory(ctx, &execution.HistoryEntry{Method: "GET", URL: "http://x", Response: resp}); err != nil {
		t.Fatal(err)
	}

	if len(resp.Tests) != 300 || len(resp.Console) != 300 ||
		len(resp.Script.Changes) != 30 || len(resp.Script.Warnings) != 30 {
		t.Errorf("trimResponse mexeu na resposta original: %d testes, %d linhas, %d mudanças, %d avisos",
			len(resp.Tests), len(resp.Console), len(resp.Script.Changes), len(resp.Script.Warnings))
	}

	entries, err := st.ListHistory(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	g := entries[0].Response
	if len(g.Tests) != maxHistoryTests || len(g.Console) != maxHistoryConsole {
		t.Errorf("guardou %d testes e %d linhas, quer %d e %d", len(g.Tests), len(g.Console), maxHistoryTests, maxHistoryConsole)
	}
	if g.Script == nil || len(g.Script.Changes) != maxHistoryScriptItems || len(g.Script.Warnings) != maxHistoryScriptItems {
		t.Errorf("relato guardado = %+v", g.Script)
	}
	// Ficam os primeiros: é a ordem em que as coisas aconteceram.
	if g.Tests[0].Name != "0" || g.Console[maxHistoryConsole-1].Message != fmt.Sprint(maxHistoryConsole-1) {
		t.Errorf("não guardou os primeiros: %q ... %q", g.Tests[0].Name, g.Console[maxHistoryConsole-1].Message)
	}
}

func TestHistoryLimitsConsoleBySize(t *testing.T) {
	cases := []struct {
		name      string
		lines     []int // tamanho de cada mensagem
		wantLines int
		truncated bool // a última guardada leva a marca de corte
	}{
		{"cabe inteiro", []int{1000, 1000}, 2, false},
		{"exatamente no teto", []int{maxHistoryConsoleBytes}, 1, false},
		{"a que atravessa entra cortada", []int{40 * 1024, 40 * 1024, 10}, 2, true},
		{"uma linha enorme só", []int{200 * 1024}, 1, true},
		{"sobra menos que a marca", []int{maxHistoryConsoleBytes - 3, 100}, 1, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var lines []script.ConsoleEntry
			for i, n := range c.lines {
				// Caracteres de dois bytes: o corte não pode parti-los.
				msg := strings.Repeat("é", n/2) + strings.Repeat("x", n%2)
				lines = append(lines, script.ConsoleEntry{Level: "log", Message: msg, ElapsedMS: float64(i)})
			}
			got := trimResponse(&execution.Response{Console: lines}).Console
			if len(got) != c.wantLines {
				t.Fatalf("guardou %d linhas, quer %d", len(got), c.wantLines)
			}
			total := 0
			for _, l := range got {
				total += len(l.Message)
				if !strings.HasPrefix(l.Message, "é") && !strings.HasPrefix(l.Message, "x") {
					t.Errorf("mensagem com começo estranho: %.10q", l.Message)
				}
			}
			if total > maxHistoryConsoleBytes {
				t.Errorf("guardou %d bytes, teto %d", total, maxHistoryConsoleBytes)
			}
			last := got[len(got)-1].Message
			if strings.HasSuffix(last, truncationMark) != c.truncated {
				t.Errorf("marca de corte na última = %v, quer %v", !c.truncated, c.truncated)
			}
			if strings.ContainsRune(last, '�') || !strings.HasPrefix(strings.TrimSuffix(last, truncationMark), "é") {
				t.Errorf("corte partiu caractere")
			}
			// A original continua do tamanho que tinha.
			if len(lines[len(got)-1].Message) != c.lines[len(got)-1] {
				t.Errorf("trimResponse cortou a mensagem original")
			}
		})
	}
}

func TestHistoryLimitsTransportWarnings(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)

	long := strings.Repeat("é", maxHistoryScriptText) // 4 KiB, em caracteres de dois bytes
	resp := &execution.Response{Status: 200}
	for i := range 30 {
		resp.Warnings = append(resp.Warnings, fmt.Sprintf("%d:", i)+long)
	}
	original := slices.Clone(resp.Warnings)
	if err := st.AddHistory(ctx, &execution.HistoryEntry{Method: "GET", URL: "http://x", Response: resp}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(resp.Warnings, original) {
		t.Error("trimResponse mexeu nos avisos da resposta original")
	}

	entries, err := st.ListHistory(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	g := entries[0].Response.Warnings
	if len(g) != maxHistoryScriptItems {
		t.Fatalf("guardou %d avisos, quer %d", len(g), maxHistoryScriptItems)
	}
	for i, a := range g {
		if len(a) > maxHistoryScriptText || !strings.HasSuffix(a, truncationMark) || !utf8.ValidString(a) {
			t.Errorf("aviso %d: %d bytes, marca %v, UTF-8 válido %v", i, len(a), strings.HasSuffix(a, truncationMark), utf8.ValidString(a))
		}
		// Ficam os primeiros, na ordem em que aconteceram.
		if !strings.HasPrefix(a, fmt.Sprintf("%d:", i)) {
			t.Errorf("aviso %d fora de ordem: %.10q", i, a)
		}
	}

	// Aviso curto passa como está, sem cópia nem marca.
	short := trimResponse(&execution.Response{Warnings: []string{"codificação desconhecida: x-foo"}}).Warnings
	if len(short) != 1 || short[0] != "codificação desconhecida: x-foo" {
		t.Errorf("aviso curto = %q", short)
	}
}
