package containerservice

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/mockgen"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Confere sincronia entre mockgen.ServiceSystemPrompt e as predefinições.
// O teste importa mockgen (o inverso criaria dependência indesejada).

// runtimeLine é a linha "- id (…): …" da seção # Runtimes do prompt.
func runtimeLine(t *testing.T, prompt, id string) string {
	t.Helper()
	for line := range strings.Lines(prompt) {
		if strings.HasPrefix(line, "- "+id+" (") {
			return strings.TrimSpace(line)
		}
	}
	t.Fatalf("o prompt não tem a linha da predefinição %s", id)
	return ""
}

// runAsRe é o comando que a linha do prompt diz ("run as X." ou "run as
// X;").
var runAsRe = regexp.MustCompile(`run as (.+?)(?:;|\. [A-Z])`)

func TestServicePromptMatchesPresets(t *testing.T) {
	prompt := mockgen.ServiceSystemPrompt()
	ps := presets()
	if len(ps) != len(service.ServicePresetIDs()) {
		t.Fatalf("%d predefinições, queria %d", len(ps), len(service.ServicePresetIDs()))
	}
	// Uma linha por predefinição, e nenhuma a mais.
	var inPrompt []string
	for line := range strings.Lines(prompt) {
		if m := regexp.MustCompile(`^- ([a-z]+) \(`).FindStringSubmatch(line); m != nil {
			inPrompt = append(inPrompt, m[1])
		}
	}
	if !slices.Equal(inPrompt, service.ServicePresetIDs()) {
		t.Errorf("predefinições no prompt = %v, queria %v", inPrompt, service.ServicePresetIDs())
	}
	for _, p := range ps {
		line := runtimeLine(t, prompt, p.ID)

		// O arquivo de entrada: o que a geração usa para inferir a
		// linguagem e avisar o que falta, o que o prompt cita e o que o
		// exemplo da predefinição tem.
		entry := mockgen.ServiceEntryFile(p.ID)
		if entry == "" || !strings.Contains(line, ": "+entry) {
			t.Errorf("%s: o prompt não cita o arquivo de entrada %q: %s", p.ID, entry, line)
		}
		if !slices.ContainsFunc(p.Files, func(f service.ServiceFile) bool { return f.Path == entry }) {
			t.Errorf("%s: o exemplo não tem o arquivo de entrada %q", p.ID, entry)
		}

		// O comando: o mesmo da predefinição; no que passa pelo sh, o que o
		// prompt diz está dentro do script.
		m := runAsRe.FindStringSubmatch(line)
		if m == nil || len(p.Command) == 0 {
			t.Errorf("%s: sem o comando no prompt (%s) ou na predefinição (%v)", p.ID, line, p.Command)
		} else if stated := m[1]; p.Command[0] == "sh" {
			if !strings.Contains(p.Command[len(p.Command)-1], stated) {
				t.Errorf("%s: o prompt diz %q, e o comando é %v", p.ID, stated, p.Command)
			}
		} else if stated != strings.Join(p.Command, " ") {
			t.Errorf("%s: o prompt diz %q, e o comando é %v", p.ID, stated, p.Command)
		}

		// O manifesto e a instalação.
		switch {
		case len(p.Manifests) == 0:
			if !strings.Contains(line, "No dependency installer") || len(p.Install) != 0 {
				t.Errorf("%s: sem manifesto, o prompt tem de dizer que não há instalação: %s", p.ID, line)
			}
		default:
			if !strings.Contains(line, p.Manifests[0]) {
				t.Errorf("%s: o prompt não cita o manifesto %s: %s", p.ID, p.Manifests[0], line)
			}
			if inst := strings.Join(p.Install, " "); inst == "" || !strings.Contains(line, inst) {
				t.Errorf("%s: o prompt não cita a instalação %q: %s", p.ID, inst, line)
			}
			// As travas de versão: o prompt manda não escrevê-las.
			for _, lock := range p.Manifests[1:] {
				if !strings.Contains(prompt, lock) {
					t.Errorf("%s: o prompt não cita a trava %s", p.ID, lock)
				}
			}
		}

		// O go.mod do exemplo: o módulo e a versão que o prompt manda usar.
		for _, f := range p.Files {
			if f.Path != "go.mod" {
				continue
			}
			for l := range strings.Lines(f.Content) {
				if l = strings.TrimSpace(l); l != "" && !strings.Contains(line, l) {
					t.Errorf("%s: o go.mod do exemplo tem %q, e o prompt não: %s", p.ID, l, line)
				}
			}
		}

		// A porta e o prazo para ficar pronto.
		if !strings.Contains(prompt, "("+strconv.Itoa(p.Port)+" when it is absent)") {
			t.Errorf("%s: o prompt não diz a porta %d", p.ID, p.Port)
		}
		if !strings.Contains(prompt, strconv.Itoa(p.ReadyTimeoutSec)+" seconds") && !strings.Contains(prompt, strconv.Itoa(p.ReadyTimeoutSec)+" for "+p.ID) {
			t.Errorf("%s: o prompt não diz o prazo de %d s", p.ID, p.ReadyTimeoutSec)
		}
	}
	// Confere que o prompt documenta o diretório de trabalho gravável e recriado.
	if !strings.Contains(prompt, "copied to "+service.DefaultServiceWorkdir+", the working directory. The server may write there and in /tmp, but everything is recreated on every save or restart") {
		t.Error("o prompt não diz que a pasta de trabalho é gravável e recriada")
	}
}
