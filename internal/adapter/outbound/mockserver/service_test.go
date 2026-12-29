package mockserver

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

func TestSelectService(t *testing.T) {
	root := PortService{ID: "1", Name: "api", Prefix: "/"}
	auth := PortService{ID: "2", Name: "auth", Prefix: "/auth"}
	deep := PortService{ID: "3", Name: "fundo", Prefix: "/auth/admin"}
	slash := PortService{ID: "4", Name: "barra", Prefix: "/pagamentos/"}
	empty := PortService{ID: "5", Name: "vazio", Prefix: ""}
	all := []PortService{root, auth, deep}

	cases := []struct {
		name       string
		services   []PortService
		path       string
		forced     string
		routeNames []string
		want       string // "" = nenhum
	}{
		{"sem serviço", nil, "/x", "", nil, ""},
		{"sem serviço e forçado", nil, "/x", "api", nil, ""},
		{"a raiz atende tudo", []PortService{root}, "/qualquer/coisa", "", nil, "api"},
		{"a raiz atende a própria raiz", []PortService{root}, "/", "", nil, "api"},
		{"prefixo mais longo vence", all, "/auth/login", "", nil, "auth"},
		{"o mais longo de todos", all, "/auth/admin/usuarios", "", nil, "fundo"},
		{"o prefixo exato", all, "/auth", "", nil, "auth"},
		{"o prefixo com barra final", all, "/auth/", "", nil, "auth"},
		{"casa por segmento, não por texto", all, "/authx", "", nil, "api"},
		{"segmento parecido no fundo", all, "/auth/administrador", "", nil, "auth"},
		{"fora de todos os prefixos, sem raiz", []PortService{auth, deep}, "/pedidos", "", nil, ""},
		{"texto parecido, sem raiz", []PortService{auth}, "/authx", "", nil, ""},
		{"prefixo guardado com barra final", []PortService{slash}, "/pagamentos/1", "", nil, "barra"},
		{"prefixo vazio vale como raiz", []PortService{empty}, "/x", "", nil, "vazio"},
		{"rota casada: o mock responde por cima", all, "/auth/login", "", []string{"login fixo"}, ""},
		{"rota casada e forçado: o serviço", all, "/auth/login", "auth", []string{"login fixo"}, "auth"},
		{"forçado fora do prefixo dele", all, "/pedidos", "fundo", nil, "api"},
		{"forçado fora do prefixo dele, sem raiz", []PortService{auth, deep}, "/pedidos", "fundo", nil, ""},
		{"forçado fora do prefixo com mock casado (go-1 em /grpc, pedido em /ola)", []PortService{{ID: "g", Name: "go-1", Prefix: "/grpc"}}, "/ola", "go-1", []string{"ola"}, ""},
		{"forçado sem rota", all, "/auth/login", "api", nil, "api"},
		{"mock com o mesmo nome do serviço vence", all, "/auth/login", "auth", []string{"outro", "auth"}, ""},
		{"forçado com nome de ninguém, rota casada", all, "/auth/login", "ninguém", []string{"login fixo"}, ""},
		{"forçado com nome de ninguém, sem rota", all, "/auth/login", "ninguém", nil, "auth"},
		{"forçado é exato na caixa", all, "/pedidos", "API", []string{"pedidos"}, ""},
		{"empate fica com o primeiro", []PortService{auth, {ID: "9", Name: "auth-2", Prefix: "/auth"}}, "/auth/x", "", nil, "auth"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, ok := SelectService(c.services, c.path, c.forced, c.routeNames)
			name := ""
			if ok {
				name = svc.Name
			}
			if name != c.want {
				t.Errorf("SelectService(%q, forced %q, route %v) = %q (%v), want %q", c.path, c.forced, c.routeNames, name, ok, c.want)
			}
		})
	}
}

func TestStripPrefix(t *testing.T) {
	cases := []struct {
		path, prefix, want string
		stripped           bool
	}{
		{"/auth/login", "/auth", "/login", true},
		{"/auth", "/auth", "/", true},
		{"/auth/", "/auth", "/", true},
		{"/auth/a/b", "/auth/a", "/b", true},
		{"/authx", "/auth", "/authx", false},
		{"/pedidos", "/auth", "/pedidos", false},
		{"/qualquer", "/", "/qualquer", false},
	}
	for _, c := range cases {
		got, stripped := stripPrefix(c.path, c.prefix)
		if got != c.want || stripped != c.stripped {
			t.Errorf("stripPrefix(%q, %q) = %q, %v; want %q, %v", c.path, c.prefix, got, stripped, c.want, c.stripped)
		}
	}
}

// Confere status, Retry-After e texto nos três idiomas dos erros de
// encaminhamento usados pelo gerente dos serviços.
func TestForwardingErrors(t *testing.T) {
	cases := []struct {
		name       string
		e          *ServiceError
		status     int
		retryAfter time.Duration
		pt, en     string
		containsEs string
	}{
		{"recusada", NewConnectionRefusedError("api", 8080), http.StatusBadGateway, 0,
			"o serviço api não aceitou a conexão na porta 8080 (ele escuta em 0.0.0.0?)",
			"the service api did not accept the connection on port 8080 (does it listen on 0.0.0.0?)", "puerto 8080"},
		{"prazo", NewConnectTimeoutError("api", 5*time.Second), http.StatusGatewayTimeout, 0,
			"o serviço api não aceitou a conexão em 5 s", "the service api did not accept the connection within 5 s", "en 5 s"},
		{"prazo quebrado arredonda para cima", NewConnectTimeoutError("api", 1500*time.Millisecond), http.StatusGatewayTimeout, 0,
			"o serviço api não aceitou a conexão em 2 s", "the service api did not accept the connection within 2 s", "en 2 s"},
		{"esgotadas", NewConnectionsExhaustedError("api", 256), http.StatusServiceUnavailable, time.Second,
			"o serviço api já tem 256 conexões abertas", "the service api already has 256 open connections", "256 conexiones"},
		{"túnel caiu", NewConnectionDroppedError("api"), http.StatusBadGateway, 0,
			"a ligação com o contêiner do serviço api caiu", "the connection to the container of service api dropped", "contenedor del servicio api"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.e.Status != c.status || c.e.RetryAfter != c.retryAfter {
				t.Errorf("status %d, retryAfter %v; want %d, %v", c.e.Status, c.e.RetryAfter, c.status, c.retryAfter)
			}
			if got := c.e.Error(); got != c.pt {
				t.Errorf("Error() = %q, want %q", got, c.pt)
			}
			if got := c.e.Message(i18n.En); got != c.en {
				t.Errorf("en = %q, want %q", got, c.en)
			}
			if got := c.e.Message(i18n.Es); !strings.Contains(got, c.containsEs) {
				t.Errorf("es = %q, want something containing %q", got, c.containsEs)
			}
		})
	}
}
