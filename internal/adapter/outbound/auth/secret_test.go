package auth

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestSecretNeverLeaks(t *testing.T) {
	const value = "s3gr3d0-que-nao-pode-vazar"
	s := NewSecret(value)
	sample := struct {
		Usuario  string
		Senha    Secret
		Ponteiro *Secret
		Lista    []Secret
		Mapa     map[string]Secret
	}{"ana", s, &s, []Secret{s}, map[string]Secret{"k": s}}

	var outputs []string
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d", "%T%v"} {
		outputs = append(outputs, fmt.Sprintf(verb, s), fmt.Sprintf(verb, &s), fmt.Sprintf(verb, sample))
	}
	outputs = append(outputs, fmt.Sprint(s), fmt.Sprintln(sample), fmt.Errorf("falhou com %v: %w", s, errors.New("x")).Error())

	j, err := json.Marshal(sample)
	if err != nil {
		t.Fatal(err)
	}
	outputs = append(outputs, string(j))

	var textBuf, jsonBuf bytes.Buffer
	for _, h := range []slog.Handler{slog.NewTextHandler(&textBuf, nil), slog.NewJSONHandler(&jsonBuf, nil)} {
		l := slog.New(h)
		l.Info("auth", "senha", s, "ponteiro", &s, "tudo", sample, slog.Group("g", slog.Any("s", s)))
		l.Info("auth", slog.Any("lista", []Secret{s}), slog.String("fmt", fmt.Sprintf("%v", sample)))
	}
	outputs = append(outputs, textBuf.String(), jsonBuf.String())

	for _, out := range outputs {
		if strings.Contains(out, value) || strings.Contains(out, fmt.Sprintf("%x", value)) {
			t.Errorf("o segredo apareceu numa saída de %d bytes", len(out))
		}
	}
	if s.Reveal() != value {
		t.Error("Reveal tem de devolver o valor")
	}
	if s.IsZero() || !(Secret{}).IsZero() || !NewSecret("").IsZero() {
		t.Error("IsZero tem de dizer se há valor")
	}
	if (Secret{}).Reveal() != "" {
		t.Error("Secret zero revela vazio")
	}
	if string(j) != `{"Usuario":"ana","Senha":"•••","Ponteiro":"•••","Lista":["•••"],"Mapa":{"k":"•••"}}` {
		t.Errorf("JSON = %s", j)
	}
}

// valueSecret imita a primeira ideia que ocorre a qualquer um: o texto
// guardado direto no struct, com um Format que o esconde.
type valueSecret struct{ v string }

func (s valueSecret) Format(f fmt.State, _ rune) { fmt.Fprint(f, mask) }

// TestSecretInUnexportedField prende o motivo de o Secret guardar o texto
// atrás de um ponteiro: o fmt NÃO chama métodos (Formatter, Stringer) de
// valores alcançados por campo não exportado — ele imprime o conteúdo por
// reflexão. Um segredo guardado por valor vaza assim que o struct que o contém
// passa por um %v.
func TestSecretInUnexportedField(t *testing.T) {
	const value = "s3gr3d0-que-nao-pode-vazar"

	byValue := struct{ password valueSecret }{valueSecret{value}}
	if out := fmt.Sprintf("%v | %+v | %#v", byValue, byValue, byValue); !strings.Contains(out, value) {
		t.Fatal("o fmt passou a chamar Format por campo não exportado: o ponteiro do Secret pode ter deixado de ser necessário")
	}

	withSecret := struct{ password Secret }{NewSecret(value)}
	var buf bytes.Buffer
	slog.New(slog.NewTextHandler(&buf, nil)).Info("x", "cfg", withSecret)
	if out := fmt.Sprintf("%v | %+v | %#v | %s", withSecret, withSecret, withSecret, buf.String()); strings.Contains(out, value) {
		t.Error("o Secret vazou por campo não exportado")
	}
}
