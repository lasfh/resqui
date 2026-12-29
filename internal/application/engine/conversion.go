package engine

import (
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/postman"
	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	domscript "github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Conversões entre o modelo do Resqui e a fronteira do sandbox (formato Postman),
// reutilizando postman.RequestToJSON e postman.RequestFromJSON.

// requestToScript monta o pm.request da pré-requisição com headers herdados, query
// mesclada, variáveis de caminho e autenticação ainda com {{variáveis}}.
func requestToScript(r collection.Request, levels [][]shared.KeyValue, auth collection.Auth) (script.Request, error) {
	r.Auth = auth
	b, err := postman.RequestToJSON(r, levels...)
	if err != nil {
		return script.Request{}, err
	}
	var out script.Request
	if err := json.Unmarshal(b, &out); err != nil {
		return script.Request{}, i18n.Errorf("ler a requisição para o script: %w", err)
	}
	return out, nil
}

var ignoredWarnings = []string{postman.CodeRowUnnamed, postman.CodeURLRawIgnored, postman.CodeDescriptionDropped}

// requestFromScript valida a requisição modificada pelo script como entrada não confiável
// e bloqueia referências a arquivos que a requisição original não usa.
func requestFromScript(sr script.Request, original *collection.Request) (*collection.Request, error) {
	raw, err := json.Marshal(sr)
	if err != nil {
		return nil, i18n.Errorf("ler a requisição alterada pelo script: %w", err)
	}
	r, warnings, err := postman.RequestFromJSON(raw)
	if err != nil {
		return nil, i18n.Errorf("ler a requisição alterada pelo script: %w", err)
	}
	for _, w := range warnings {
		if !slices.Contains(ignoredWarnings, w.Code) {
			return nil, i18n.Errorf("a requisição alterada pelo script não cabe no Resqui (%s): %s", w.Code, w.Message)
		}
	}
	allowed := original.Body.FileIDs()
	for _, id := range r.Body.FileIDs() {
		if !slices.Contains(allowed, id) {
			return nil, i18n.New("a requisição alterada pelo script aponta um arquivo que a requisição original não usa")
		}
	}
	// Preserva identidade e metadados salvos; o script altera apenas o envio.
	r.ID, r.CollectionID, r.FolderID, r.Name = original.ID, original.CollectionID, original.FolderID, original.Name
	r.Description, r.Scripts, r.Options = original.Description, original.Scripts, original.Options
	r.Examples, r.Position, r.CreatedAt, r.UpdatedAt = original.Examples, original.Position, original.CreatedAt, original.UpdatedAt
	return &r, nil
}

// executedToScript monta o pm.request da fase de teste com headers ordenados
// (o retrato os guarda em mapa).
func executedToScript(sent execution.ExecutedRequest) script.Request {
	out := script.Request{Method: sent.Method, URL: script.URL{Raw: sent.URL}, Header: headersToScript(sent.Headers)}
	if sent.Body != "" {
		out.Body = &script.Body{Mode: "raw", Raw: sent.Body}
	}
	return out
}

func headersToScript(h map[string][]string) []script.Header {
	out := make([]script.Header, 0, len(h))
	for _, name := range slices.Sorted(maps.Keys(h)) {
		for _, v := range h[name] {
			out = append(out, script.Header{Key: name, Value: v})
		}
	}
	return out
}

// responseToScript devolve nil quando não houve resposta HTTP (ex.: erro de rede).
func responseToScript(resp *execution.Response) *script.Response {
	if resp == nil || resp.Status == 0 {
		return nil
	}
	out := &script.Response{
		Code: resp.Status, Status: resp.StatusText, Header: headersToScript(resp.Headers),
		Body: resp.Body, ResponseTime: resp.DurationMS, ResponseSize: resp.Size,
	}
	for _, c := range resp.Cookies {
		out.Cookie = append(out.Cookie, script.Cookie{
			Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path,
			Secure: c.Secure, HTTPOnly: c.HTTPOnly, Expires: c.Expires.Time,
		})
	}
	return out
}

func cookiesToScript(cs []execution.JarCookie) []script.Cookie {
	out := make([]script.Cookie, 0, len(cs))
	for _, c := range cs {
		out = append(out, script.Cookie{
			Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path,
			Secure: c.Secure, HTTPOnly: c.HTTPOnly, HostOnly: c.HostOnly, Expires: c.Expires.Time,
		})
	}
	return out
}

func cookieFromScript(c script.Cookie) execution.JarCookie {
	return execution.JarCookie{
		Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path,
		Secure: c.Secure, HTTPOnly: c.HTTPOnly, HostOnly: c.HostOnly, Expires: shared.NewTimestamp(c.Expires),
	}
}

// testsFromScript converte pm.test omitindo o nome apenas para AssertionError.
func testsFromScript(ts []script.TestResult, phase string) []domscript.TestResult {
	out := make([]domscript.TestResult, 0, len(ts))
	for _, t := range ts {
		r := domscript.TestResult{Name: t.Name, Passed: t.Passed, Skipped: t.Skipped, Phase: phase}
		if t.Error != nil {
			r.Error = t.Error.Message
			if t.Error.Name != "" && t.Error.Name != "AssertionError" {
				r.Error = t.Error.Name + ": " + t.Error.Message
			}
		}
		out = append(out, r)
	}
	return out
}

func consoleFromScript(cs []script.ConsoleEntry, phase string, start time.Time) []domscript.ConsoleEntry {
	out := make([]domscript.ConsoleEntry, 0, len(cs))
	for _, c := range cs {
		elapsed := 0.0
		if !c.At.IsZero() {
			elapsed = float64(c.At.Sub(start).Microseconds()) / 1000
		}
		out = append(out, domscript.ConsoleEntry{Level: c.Level, Message: c.Message, Phase: phase, ElapsedMS: elapsed})
	}
	return out
}
