package auth

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Dados de teste oficiais do EdgeGrid: testdata.json e testcases.json das
// bibliotecas AkamaiOPEN-edgegrid-* (as credenciais são de mentira, feitas de
// "x").
func edgeGridBase() edgeGridParams {
	return edgeGridParams{
		ClientToken:   "akab-client-token-xxx-xxxxxxxxxxxxxxxx",
		AccessToken:   "akab-access-token-xxx-xxxxxxxxxxxxxxxx",
		ClientSecret:  "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx=",
		HeadersToSign: []string{"X-Test1", "X-Test2", "X-Test3"},
		MaxBody:       2048,
		Timestamp:     "20140321T19:34:21+0000",
		Nonce:         "nonce-xx-xxxx-xxxx-xxxx-xxxxxxxxxxxx",
	}
}

const (
	edgeGridURL    = "https://akaa-baseurl-xxxxxxxxxxx-xxxxxxxxxxxxx.luna.akamaiapis.net"
	edgeGridPrefix = "EG1-HMAC-SHA256 client_token=akab-client-token-xxx-xxxxxxxxxxxxxxxx;access_token=akab-access-token-xxx-xxxxxxxxxxxxxxxx;timestamp=20140321T19:34:21+0000;nonce=nonce-xx-xxxx-xxxx-xxxx-xxxxxxxxxxxx;signature="
)

func TestEdgeGridKey(t *testing.T) {
	p := edgeGridBase()
	if got, want := edgeGridSigningKey(p.ClientSecret, p.Timestamp), "znsRMDBRqTXGJ7Ojip3/h2FGPu3LuoMYWgv9PKEnE/o="; got != want {
		t.Errorf("chave de assinatura = %s, quer %s", got, want)
	}
	if got, want := edgeGridTimestamp(time.Date(2014, 3, 21, 19, 34, 21, 0, time.UTC)), p.Timestamp; got != want {
		t.Errorf("timestamp = %s, quer %s", got, want)
	}
	// O formato é sempre UTC, venha o instante no fuso que vier.
	inTZ := time.Date(2014, 3, 21, 16, 34, 21, 0, time.FixedZone("BRT", -3*3600))
	if got := edgeGridTimestamp(inTZ); got != p.Timestamp {
		t.Errorf("timestamp fora do UTC = %s", got)
	}
}

// TestEdgeGridOfficialCases reproduz os quinze casos do testcases.json. Os
// tamanhos exatos dos corpos "too large" e de PUT/PATCH do arquivo original
// não importam: o primeiro é cortado em 2048, e nos outros dois o corpo não
// entra na assinatura.
func TestEdgeGridOfficialCases(t *testing.T) {
	h := func(pairs ...string) http.Header {
		out := http.Header{}
		for i := 0; i < len(pairs); i += 2 {
			out.Set(pairs[i], pairs[i+1])
		}
		return out
	}
	cases := []struct {
		name, method, path string
		headers            http.Header
		body               string
		sig                string
	}{
		{"simple GET", "GET", "/", nil, "", "tL+y4hxyHxgWVD30X3pWnGKHcPzmrIF+LThiAOhMxYU="},
		{"GET with querystring", "GET", "/testapi/v1/t1?p1=1&p2=2", nil, "", "hKDH1UlnQySSHjvIcZpDMbQHihTQ0XyVAKZaApabdeA="},
		{"POST inside limit", "POST", "/testapi/v1/t3", nil, "datadatadatadatadatadatadatadata", "hXm4iCxtpN22m4cbZb4lVLW5rhX8Ca82vCFqXzSTPe4="},
		{"POST too large", "POST", "/testapi/v1/t3", nil, strings.Repeat("d", 3000), "6Q6PiTipLae6n4GsSIDTCJ54bEbHUBp+4MUXrbQCBoY="},
		{"POST length equals max_body", "POST", "/testapi/v1/t3", nil, strings.Repeat("d", 2048), "6Q6PiTipLae6n4GsSIDTCJ54bEbHUBp+4MUXrbQCBoY="},
		{"POST empty body", "POST", "/testapi/v1/t6", nil, "", "1gEDxeQGD5GovIkJJGcBaKnZ+VaPtrc4qBUHixjsPCQ="},
		{"Simple header signing with GET", "GET", "/testapi/v1/t4", h("X-Test1", "test-simple-header"), "", "8F9AybcRw+PLxnvT+H0JRkjROrrUgsxJTnRXMzqvcwY="},
		// As aspas fazem parte do valor.
		{"Header containing spaces", "GET", "/testapi/v1/t4", h("X-Test1", `"     test-header-with-spaces     "`), "", "ucq2AbjCNtobHfCTuS38fdkl5UDdWHZhQX46fYR8CqI="},
		{"Header with leading and interior spaces", "GET", "/testapi/v1/t4", h("X-Test1", "     first-thing      second-thing"), "", "WtnneL539UadAAOJwnsXvPqT4Kt6z7HMgBEwAFpt3+c="},
		{"Headers out of order", "GET", "/testapi/v1/t4", h("X-Test2", "t2", "X-Test1", "t1", "X-Test3", "t3"), "", "Wus73Nx8jOYM+kkBFF2q8D1EATRIMr0WLWwpLBgkBqY="},
		{"Extra header", "GET", "/testapi/v1/t5", h("X-Test2", "t2", "X-Test1", "t1", "X-Test3", "t3", "X-Extra", "this won't be included"), "", "Knd/jc0A5Ghhizjayr0AUUvl2MZjBpS3FDSzvtq4Ixc="},
		{"PUT test", "PUT", "/testapi/v1/t6", nil, strings.Repeat("P", 100), "GNBWEYSEWOLtu+7dD52da2C39aX/Jchpon3K/AmBqBU="},
		{"PATCH test", "PATCH", "/testapi/v1/t6", nil, strings.Repeat("P", 100), "JIl05ImY1AOnMtmw+9LKgaFA8mnzsEKabbnHmI8LsQ4="},
		{"GET with query params", "GET", "/testapi/v1/configs/111?from=12345&limit=200000", nil, "", "XM+hsuSs6nuy/5eDRty1IjtVCAdr8xPFRAZ/b8RXDm8="},
		{"GET with query params and separator in path", "GET", "/testapi/v1/configs/111;222;333?from=12345&limit=200000", nil, "", "pmQF7Is2+O4r/mMojPR4yeF58BrempNNoBX5/DT0Fxs="},
	}
	p := edgeGridBase()
	// Os mesmos parâmetros, como o Postman os grava.
	params := Params{"clientToken": p.ClientToken, "accessToken": p.AccessToken, "clientSecret": p.ClientSecret,
		"headersToSign": "X-Test1, X-Test2,X-Test3", "maxBodySize": "2048", "timestamp": p.Timestamp, "nonce": p.Nonce}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			headers := c.headers
			if headers == nil {
				headers = http.Header{}
			}
			got := edgeGridAuthorization(p, c.method, mustURL(t, edgeGridURL+c.path), headers, []byte(c.body))
			if got != edgeGridPrefix+c.sig {
				t.Errorf("header =\n%s\nquer\n%s", got, edgeGridPrefix+c.sig)
			}

			// E por uma *http.Request, pela API.
			var body *strings.Reader
			req, _ := http.NewRequest(c.method, edgeGridURL+c.path, nil)
			if c.body != "" {
				body = strings.NewReader(c.body)
				req, _ = http.NewRequest(c.method, edgeGridURL+c.path, body)
			}
			for name, values := range headers {
				req.Header[name] = values
			}
			if err := newScheme(t, KindEdgeGrid, params, Options{}).Sign(req); err != nil {
				t.Fatal(err)
			}
			if got := req.Header.Get("Authorization"); got != edgeGridPrefix+c.sig {
				t.Errorf("pela API:\n%s\nquer\n%s", got, edgeGridPrefix+c.sig)
			}
		})
	}
}

func TestEdgeGridViaAPI(t *testing.T) {
	p := edgeGridBase()
	params := Params{"clientToken": p.ClientToken, "accessToken": p.AccessToken, "clientSecret": p.ClientSecret,
		"timestamp": p.Timestamp, "nonce": p.Nonce}

	// baseURL troca só o host assinado; a requisição continua indo para a URL
	// original. Vale como URL ou como nome de host solto, e headersToSign vale
	// também como lista JSON (é como o modelo guarda um valor que não é texto).
	for _, base := range []string{edgeGridURL, "akaa-baseurl-xxxxxxxxxxx-xxxxxxxxxxxxx.luna.akamaiapis.net"} {
		req, _ := http.NewRequest("GET", "https://outro.example.com/testapi/v1/t4", nil)
		req.Header.Set("X-Test1", "test-simple-header")
		sch := newScheme(t, KindEdgeGrid, withParams(params, "baseURL", base, "headersToSign", `["X-Test1","X-Test2","X-Test3"]`), Options{})
		if err := sch.Sign(req); err != nil {
			t.Fatal(err)
		}
		if got := req.Header.Get("Authorization"); got != edgeGridPrefix+"8F9AybcRw+PLxnvT+H0JRkjROrrUgsxJTnRXMzqvcwY=" {
			t.Errorf("baseURL %q: %s", base, got)
		}
		if req.URL.Host != "outro.example.com" {
			t.Errorf("a URL da requisição mudou: %s", req.URL)
		}
	}

	// Sem timestamp e nonce nos parâmetros: agora, em UTC, e um UUID v4.
	delete(params, "timestamp")
	delete(params, "nonce")
	generated := newScheme(t, KindEdgeGrid, params, Options{Now: func() time.Time { return time.Date(2026, 12, 11, 16, 18, 11, 0, time.UTC) }})
	req, _ := http.NewRequest("GET", edgeGridURL+"/", nil)
	if err := generated.Sign(req); err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`;timestamp=20261211T16:18:11\+0000;nonce=[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12};signature=[A-Za-z0-9+/]{43}=$`)
	if got := req.Header.Get("Authorization"); !pattern.MatchString(got) {
		t.Errorf("header gerado: %s", got)
	}
}
