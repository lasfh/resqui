package httpclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// jarWith monta um jar já com os cookies dados, como quem o carrega do banco.
func jarWith(cookies ...execution.JarCookie) *Jar { return NewJar(cookies) }

func storedCookie(domain, path, name, value string) execution.JarCookie {
	return execution.JarCookie{Domain: domain, Path: path, Name: name, Value: value, HostOnly: true}
}

func TestJarStoresAndResendsResponseCookie(t *testing.T) {
	var got captured
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.header = r.Header.Clone()
		http.SetCookie(w, &http.Cookie{Name: "sessao", Value: "abc", Path: "/"})
	}))
	t.Cleanup(srv.Close)

	jar := NewJar(nil)
	r := New()
	if resp := r.Run(context.Background(), Spec{Method: "GET", URL: srv.URL, Jar: jar}); resp.Error != "" {
		t.Fatalf("primeira execução: %s", resp.Error)
	}
	if c := got.header.Get("Cookie"); c != "" {
		t.Errorf("a primeira execução não tinha cookie a mandar, mandou %q", c)
	}

	// A segunda já leva o que a primeira guardou — o ponto do jar.
	if resp := r.Run(context.Background(), Spec{Method: "GET", URL: srv.URL, Jar: jar}); resp.Error != "" {
		t.Fatalf("segunda execução: %s", resp.Error)
	}
	if c := got.header.Get("Cookie"); c != "sessao=abc" {
		t.Errorf("Cookie = %q, quer sessao=abc", c)
	}

	upsert, remove := jar.Changes()
	if len(upsert) != 1 || upsert[0].Name != "sessao" || !upsert[0].HostOnly {
		t.Errorf("alterações a gravar = %+v", upsert)
	}
	if len(remove) != 0 {
		t.Errorf("nada deveria ser apagado: %+v", remove)
	}
}

func TestWithoutJarNothingIsStoredOrSent(t *testing.T) {
	var got captured
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.header = r.Header.Clone()
		http.SetCookie(w, &http.Cookie{Name: "sessao", Value: "abc", Path: "/"})
	}))
	t.Cleanup(srv.Close)

	r := New()
	r.Run(context.Background(), Spec{Method: "GET", URL: srv.URL})
	r.Run(context.Background(), Spec{Method: "GET", URL: srv.URL})
	if c := got.header.Get("Cookie"); c != "" {
		t.Errorf("com o jar desligado nada deveria voltar, veio %q", c)
	}
}

func TestJarFollowsRedirects(t *testing.T) {
	var received string
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sessao", Value: "abc", Path: "/"})
		http.Redirect(w, r, "/perfil", http.StatusFound)
	})
	mux.HandleFunc("/perfil", func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Get("Cookie")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	// O cookie chega no 302 e precisa ir já na chamada seguinte, ainda dentro
	// da mesma execução — é o caminho de um login que redireciona.
	resp := New().Run(context.Background(), Spec{
		Method: "GET", URL: srv.URL + "/login", Jar: NewJar(nil),
		Options: Options{FollowRedirects: true},
	})
	if resp.Error != "" {
		t.Fatalf("erro inesperado: %s", resp.Error)
	}
	if received != "sessao=abc" {
		t.Errorf("cookie no destino do redirecionamento = %q, quer sessao=abc", received)
	}
}

func TestRequestCookieOverridesStored(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)

	u, _ := url.Parse(srv.URL)
	resp := New().Run(context.Background(), Spec{
		Method:  "GET",
		URL:     srv.URL,
		Cookies: []shared.KeyValue{kv("sessao", "da-tela", true)},
		Jar:     jarWith(storedCookie(canonicalHost(u.Host), "/", "sessao", "guardada"), storedCookie(canonicalHost(u.Host), "/", "tema", "escuro")),
	})
	if resp.Error != "" {
		t.Fatalf("erro inesperado: %s", resp.Error)
	}
	// O guardado de mesmo nome fica de fora; os outros continuam indo.
	if c := got.header.Get("Cookie"); c != "sessao=da-tela; tema=escuro" {
		t.Errorf("Cookie = %q, quer %q", c, "sessao=da-tela; tema=escuro")
	}
}

func TestJarDeletesCookieExpiredByServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sessao", Value: "", Path: "/", MaxAge: -1})
	}))
	t.Cleanup(srv.Close)

	u, _ := url.Parse(srv.URL)
	jar := jarWith(storedCookie(canonicalHost(u.Host), "/", "sessao", "abc"))
	New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL, Jar: jar})

	if c := jar.Cookies(u); len(c) != 0 {
		t.Errorf("o cookie deveria ter sumido do jar: %+v", c)
	}
	upsert, remove := jar.Changes()
	if len(upsert) != 0 || len(remove) != 1 || remove[0].Name != "sessao" {
		t.Errorf("alterações = gravar %+v, apagar %+v", upsert, remove)
	}
}

func TestJarRejectsForeignDomainCookie(t *testing.T) {
	jar := NewJar(nil)
	u, _ := url.Parse("https://api.exemplo.com/v1/pedidos")
	jar.SetCookies(u, []*http.Cookie{
		{Name: "certo", Value: "1", Domain: "exemplo.com"},
		{Name: "vizinho", Value: "1", Domain: "outrosite.com"},
		{Name: "amplo", Value: "1", Domain: "com"},
	})

	upsert, _ := jar.Changes()
	if len(upsert) != 1 || upsert[0].Name != "certo" {
		t.Fatalf("só o cookie do próprio domínio deveria entrar: %+v", upsert)
	}
	// Sem atributo Domain o cookie vale para o host exato; com ele, também
	// para os subdomínios — por isso este chega em outro host da casa. O
	// caminho continua sendo o de onde ele veio, `/v1`.
	if c := jar.Cookies(mustURL(t, "https://loja.exemplo.com/v1/pedidos")); len(c) != 1 {
		t.Errorf("o cookie de domínio deveria valer no subdomínio: %+v", c)
	}
}

func TestJarRespectsPathSecureAndExpiry(t *testing.T) {
	now := time.Now()
	jar := NewJar([]execution.JarCookie{
		{Domain: "exemplo.com", Path: "/v1", Name: "escopo", Value: "1"},
		{Domain: "exemplo.com", Path: "/", Name: "so-https", Value: "1", Secure: true},
		{Domain: "exemplo.com", Path: "/", Name: "vencido", Value: "1",
			Expires: shared.NewTimestamp(now.Add(-time.Hour))},
	})

	names := func(u string) []string {
		var out []string
		for _, c := range jar.Cookies(mustURL(t, u)) {
			out = append(out, c.Name)
		}
		return out
	}

	if got := names("https://exemplo.com/v1/pedidos"); len(got) != 2 {
		t.Errorf("em /v1 sob https deveriam valer os dois vivos: %v", got)
	}
	if got := names("https://exemplo.com/outro"); len(got) != 1 || got[0] != "so-https" {
		t.Errorf("fora de /v1 só o de caminho raiz vale: %v", got)
	}
	if got := names("http://exemplo.com/v1"); len(got) != 1 || got[0] != "escopo" {
		t.Errorf("em http o cookie Secure não pode ir: %v", got)
	}
}

func TestDefaultCookiePathIsResourceDirectory(t *testing.T) {
	cases := map[string]string{
		"/v1/pedidos/42": "/v1/pedidos",
		"/pedidos":       "/",
		"/":              "/",
		"":               "/",
	}
	for in, want := range cases {
		if got := defaultCookiePath(in); got != want {
			t.Errorf("defaultCookiePath(%q) = %q, quer %q", in, got, want)
		}
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// O script lê e escreve no mesmo jar por URL (pm.cookies.jar()), e o que ele
// muda entra no delta que volta para o banco.
func TestJarByURLForScripts(t *testing.T) {
	jar := jarWith(storedCookie("api.exemplo.test", "/", "antigo", "1"),
		execution.JarCookie{Domain: "outro.test", Path: "/", Name: "fica", Value: "x"})

	if err := jar.SetCookie("https://api.exemplo.test/v1/login", execution.JarCookie{
		Name: "sessao", Value: "abc", Path: "/v1", Secure: true, SameSite: "lax",
	}); err != nil {
		t.Fatal(err)
	}
	got, err := jar.CookiesFor("https://api.exemplo.test/v1/pedidos")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "sessao" || !got[0].HostOnly || got[0].SameSite != "lax" || got[1].Name != "antigo" {
		t.Errorf("cookies = %+v", got)
	}
	// Mesmas regras do envio: Secure só em https, caminho casado.
	if got, _ := jar.CookiesFor("http://api.exemplo.test/v1/x"); len(got) != 1 {
		t.Errorf("em http o Secure não vai: %+v", got)
	}
	if got, _ := jar.CookiesFor("api.exemplo.test/outro"); len(got) != 1 || got[0].Name != "antigo" {
		t.Errorf("fora de /v1 só o antigo: %+v", got)
	}

	// O servidor de verdade recebe o que o script guardou.
	sent := jar.Cookies(mustURL(t, "https://api.exemplo.test/v1/a"))
	if len(sent) != 2 {
		t.Errorf("Cookies = %v", sent)
	}

	if err := jar.SetCookie("https://api.exemplo.test/", execution.JarCookie{Name: "x", Domain: "vizinho.test"}); err == nil {
		t.Error("cookie para outro domínio deveria ser recusado com erro")
	}
	if _, err := jar.CookiesFor("http://"); err == nil {
		t.Error("URL sem domínio deveria ser erro")
	}

	if err := jar.RemoveCookie("https://api.exemplo.test/qualquer", "sessao"); err != nil {
		t.Fatal(err)
	}
	if err := jar.ClearCookies("api.exemplo.test"); err != nil {
		t.Fatal(err)
	}
	if got, _ := jar.CookiesFor("https://api.exemplo.test/v1/x"); len(got) != 0 {
		t.Errorf("depois do clear não sobra nada do domínio: %+v", got)
	}
	if got, _ := jar.CookiesFor("https://outro.test/"); len(got) != 1 {
		t.Errorf("clear não mexe em outro domínio: %+v", got)
	}

	upsert, remove := jar.Changes()
	if len(upsert) != 0 {
		t.Errorf("o cookie gravado e depois apagado não fica a gravar: %+v", upsert)
	}
	names := map[string]bool{}
	for _, c := range remove {
		names[c.Name] = true
	}
	if !names["sessao"] || !names["antigo"] || names["fica"] {
		t.Errorf("a apagar = %+v", remove)
	}
}

func TestJarSetExpiredCookieDeletes(t *testing.T) {
	jar := jarWith(storedCookie("h.test", "/", "s", "1"))
	err := jar.SetCookie("http://h.test/", execution.JarCookie{Name: "s", Path: "/",
		Expires: shared.NewTimestamp(time.Now().Add(-time.Hour))})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := jar.CookiesFor("http://h.test/"); len(got) != 0 {
		t.Errorf("cookie vencido deveria apagar o guardado: %+v", got)
	}
	if _, remove := jar.Changes(); len(remove) != 1 {
		t.Errorf("a apagar = %+v", remove)
	}
}
