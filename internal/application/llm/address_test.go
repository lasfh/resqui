package llm

import (
	"net/url"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/domain/ai"
)

// addressForms reúne entradas usadas para garantir que
// ai.NormalizeAILocalBaseURL, aihttp.CheckLocalBase e LocalEndpoint concordem.
var addressForms = []string{
	// medidas
	"http://127.0.0.1:99999", "http://127.0.0.1:0", "http://127.1:1234", "http://0x7f.0.0.1:1234",
	"http://2130706433:1234", "http://localhost.:1234", "http://[::ffff:127.0.0.1]:1234",
	"http://127.0.0.1:1234@evil.example", "http://evil.example#@127.0.0.1", "http://%31%32%37.0.0.1:1234",
	"http://127.0.0.1:1234\n", "http://127.0.0.1:+80", "127.0.0.1:11434", "HTTP://LOCALHOST:1234",
	// as que valem
	"http://127.0.0.1:1234", "http://127.0.0.1:1234/", "https://127.0.0.1:1234", "http://localhost:11434",
	"http://[::1]:1234", "http://[::1]:1234/", "http://127.0.0.1:1", "http://127.0.0.1:65535",
	// caixa e IDN
	"http://Localhost:1234", "HTTPS://127.0.0.1:1234", "hTTp://localhost:1234", "http://lоcalhost:1234",
	"http://xn--lcalhost-9ug:1234", "http://LOCALHOST:1234/",
	// IPv6
	"http://[::1]", "http://[::1]:", "http://[::1%25lo0]:1234", "http://[::1%lo0]:1234", "http://[0:0:0:0:0:0:0:1]:1234",
	"http://[::0001]:1234", "http://[::1]:1234]", "http://::1:1234", "http://[::]:1234", "http://[::ffff:7f00:1]:1234",
	// porta
	"http://127.0.0.1", "http://localhost", "http://127.0.0.1:", "http://127.0.0.1:01234", "http://127.0.0.1:65536",
	"http://127.0.0.1:+1234", "http://127.0.0.1:-1", "http://127.0.0.1:1234:5678", "http://127.0.0.1:١٢٣٤",
	"http://127.0.0.1:0x50", "http://127.0.0.1:1e3",
	// espaços, quebras, nulos e invisíveis
	" http://127.0.0.1:1234 ", "\thttp://localhost:1234\n", "http://127.0.0.1:1234\r\n", "http://127.0.0.1:1234\x00",
	"http://127.0.0.1:1234/\x00", "http://127.0.0.1 :1234", "http://127.0.0.1:1234 /", "http://127.0.0.1:1234​",
	"http://‮127.0.0.1:1234", "http://127.0.0.1。:1234", "http://127.0.0.1:1234\xff",
	// caminho, query, fragmento, usuário
	"http://127.0.0.1:1234//", "http://127.0.0.1:1234/v1", "http://127.0.0.1:1234/.", "http://127.0.0.1:1234/%2F",
	"http://127.0.0.1:1234?", "http://127.0.0.1:1234/?", "http://127.0.0.1:1234#", "http://127.0.0.1:1234/#x",
	"http://127.0.0.1:1234?x=1", "http://u@127.0.0.1:1234", "http://:@127.0.0.1:1234", "http://u:s@localhost:1234",
	"http:///127.0.0.1:1234", "http:127.0.0.1:1234", "//127.0.0.1:1234", "http://127.0.0.1:1234\\@evil.example",
	"http://127.0.0.1%2f@evil.example:1234",
	// outros loopbacks e quase-loopbacks
	"http://127.0.0.2:1234", "http://127.0.0.1.:1234", "http://127.000.000.001:1234", "http://017700000001:1234",
	"http://0.0.0.0:1234", "http://localhost.localdomain:1234", "http://evil.example:1234", "http://evil.example",
	// esquema
	"ftp://127.0.0.1:21", "file://127.0.0.1:1234", "ws://127.0.0.1:1234", "javascript://127.0.0.1:1234",
	// tamanho
	"http://127.0.0.1:1234/" + strings.Repeat("a", 190), "http://localhost:1234" + strings.Repeat(" ", 300),
	strings.Repeat(" ", 300) + "http://localhost:1234",
	"",
}

// TestLocalEndpointAgreesOnEveryForm garante que gravação, cliente e UI
// concordem sobre o que é endereço local válido e qual destino será usado.
func TestLocalEndpointAgreesOnEveryForm(t *testing.T) {
	for _, raw := range addressForms {
		normal, errN := ai.NormalizeAILocalBaseURL(raw)
		u, errC := aihttp.CheckLocalBase(raw)
		if errC == nil {
			if errN != nil {
				t.Errorf("%q: o cliente aceita e a gravação recusa", raw)
				continue
			}
			if endpointHost(t, normal) != u.Host {
				t.Errorf("%q: o cliente iria a %q e a gravação gravaria %q", raw, u.Host, normal)
			}
		}
		if errN == nil && normal != "" {
			if _, err := aihttp.CheckLocalBase(normal); err != nil {
				t.Errorf("%q: a gravação gravaria %q, que o cliente recusa", raw, normal)
			}
			if again, err := ai.NormalizeAILocalBaseURL(normal); err != nil || again != normal {
				t.Errorf("%q: normalizar %q de novo deu %q, %v", raw, normal, again, err)
			}
			if len(normal) > ai.MaxAIBaseURLBytes || strings.ContainsFunc(normal, func(r rune) bool { return r <= ' ' || r >= 0x7f }) {
				t.Errorf("%q: forma gravada fora da regra: %q", raw, normal)
			}
		}
		for _, p := range []string{ai.AIProviderLMStudio, ai.AIProviderOllama} {
			used, err := ai.NormalizeAILocalBaseURL(raw)
			if err == nil && used == "" {
				used = ai.DefaultAIBaseURL(p)
			}
			if err == nil {
				_, err = aihttp.CheckLocalBase(used)
			}
			e := LocalEndpoint(ai.AIProviderSettings{Provider: p, BaseURL: raw})
			switch {
			case err != nil && e.URL != "":
				t.Errorf("%s %q: a tela mostra %q, que o cliente não usa", p, raw, e.URL)
			case err == nil && e.URL != used:
				t.Errorf("%s %q: a tela mostra %q, e o cliente usa %q", p, raw, e.URL, used)
			}
			if e.Destination != ai.AIDestinationThisMachine {
				t.Errorf("%s %q: destino %q", p, raw, e.Destination)
			}
		}
	}
}

func endpointHost(t *testing.T, base string) string {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("base normalizada que não é URL: %q", base)
	}
	return u.Host
}
