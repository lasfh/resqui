package postman

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
)

// paramsOf lê todos os parâmetros de uma auth pelo nome do Postman.
func paramsOf(a collection.Auth) map[string]string {
	out := map[string]string{}
	for _, k := range a.ParamKeys() {
		out[k] = a.Param(k)
	}
	return out
}

// TestAuthAllTypes: cada um dos treze tipos, nas duas formas do arquivo
// (lista da v2.1 e objeto da v2.0), chega com os parâmetros pelos nomes do
// Postman; valor que não é texto vira o JSON compacto dele.
func TestAuthAllTypes(t *testing.T) {
	cases := []struct {
		typ   string
		attrs string // atributos na forma de objeto (v2.0)
		want  map[string]string
		model string
	}{
		{"noauth", `{}`, map[string]string{}, collection.AuthNone},
		{"apikey", `{"key":"X-K","value":"{{v}}","in":"QUERY"}`, map[string]string{"key": "X-K", "value": "{{v}}", "in": "query"}, collection.AuthAPIKey},
		{"basic", `{"username":"ana","password":"{{s}}"}`, map[string]string{"username": "ana", "password": "{{s}}"}, collection.AuthBasic},
		{"bearer", `{"token":"{{t}}"}`, map[string]string{"token": "{{t}}"}, collection.AuthBearer},
		{"digest", `{"username":"u","password":"p","algorithm":"MD5-sess","disableRetryRequest":true}`,
			map[string]string{"username": "u", "password": "p", "algorithm": "MD5-sess", "disableRetryRequest": "true"}, collection.AuthDigest},
		{"oauth1", `{"consumerKey":"ck","consumerSecret":"cs","token":"t","signatureMethod":"HMAC-SHA256","addParamsToHeader":true}`,
			map[string]string{"consumerKey": "ck", "consumerSecret": "cs", "token": "t", "signatureMethod": "HMAC-SHA256", "addParamsToHeader": "true"}, collection.AuthOAuth1},
		{"oauth2", `{"accessToken":"{{at}}","headerPrefix":"Token","tokenRequestParams":[{"key":"audience","value":"x"}]}`,
			map[string]string{"accessToken": "{{at}}", "headerPrefix": "Token", "tokenRequestParams": `[{"key":"audience","value":"x"}]`}, collection.AuthOAuth2},
		{"awsv4", `{"accessKey":"a","secretKey":"s","region":"sa-east-1","service":"s3","addAuthDataToQuery":false}`,
			map[string]string{"accessKey": "a", "secretKey": "s", "region": "sa-east-1", "service": "s3", "addAuthDataToQuery": "false"}, collection.AuthAWSv4},
		{"hawk", `{"authId":"i","authKey":"k","algorithm":"sha256","appId":"app1"}`,
			map[string]string{"authId": "i", "authKey": "k", "algorithm": "sha256", "app": "app1"}, collection.AuthHawk},
		{"ntlm", `{"username":"DOM\\u","password":"p","domain":"","workstation":"w"}`,
			map[string]string{"username": `DOM\u`, "password": "p", "workstation": "w"}, collection.AuthNTLM},
		{"edgegrid", `{"accessToken":"a","clientToken":"c","clientSecret":"s","maxBodySize":131072,"headersToSign":["x-a"]}`,
			map[string]string{"accessToken": "a", "clientToken": "c", "clientSecret": "s", "maxBodySize": "131072", "headersToSign": `["x-a"]`}, collection.AuthEdgeGrid},
		{"jwt", `{"algorithm":"HS256","secret":"{{s}}","payload":{"iat":1},"isSecretBase64Encoded":false}`,
			map[string]string{"algorithm": "HS256", "secret": "{{s}}", "payload": `{"iat":1}`, "isSecretBase64Encoded": "false"}, collection.AuthJWT},
		{"asap", `{"alg":"RS256","kid":"k","iss":"i","aud":"a","exp":3600,"claims":{"x":1}}`,
			map[string]string{"alg": "RS256", "kid": "k", "iss": "i", "aud": "a", "exp": "3600", "claims": `{"x":1}`}, collection.AuthASAP},
	}
	for _, c := range cases {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(c.attrs), &obj); err != nil {
			t.Fatalf("%s: caso mal escrito: %v", c.typ, err)
		}
		var list []map[string]json.RawMessage
		for k, v := range obj {
			key, _ := json.Marshal(k)
			list = append(list, map[string]json.RawMessage{"key": key, "value": v})
		}
		listBlock, _ := json.Marshal(list)
		forms := map[string]string{
			"v2.0": `{"type":"` + c.typ + `","` + c.typ + `":` + c.attrs + `}`,
			"v2.1": `{"type":"` + c.typ + `","` + c.typ + `":` + string(listBlock) + `}`,
		}
		for form, block := range forms {
			t.Run(c.typ+"/"+form, func(t *testing.T) {
				a, ws, err := AuthFromJSON([]byte(block))
				if err != nil {
					t.Fatal(err)
				}
				if a.Type != c.model {
					t.Errorf("tipo = %q, quer %q", a.Type, c.model)
				}
				if got := paramsOf(a); !reflect.DeepEqual(got, c.want) {
					t.Errorf("parâmetros = %v, quer %v", got, c.want)
				}
				if len(ws) != 0 {
					t.Errorf("avisos inesperados: %+v", ws)
				}

				// Ida e volta: o que sai lê de volta igual.
				b, err := AuthToJSON(a)
				if err != nil {
					t.Fatal(err)
				}
				roundTrip, _, err := AuthFromJSON(b)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(roundTrip, a) {
					t.Errorf("ida e volta:\nfoi    %+v\nvoltou %+v\njson %s", a, roundTrip, b)
				}
			})
		}
	}
}

// TestAuthToJSONValueTypes: booleano, número e lista saem no tipo que
// o Postman lê — um "false" em texto viraria verdadeiro do outro lado.
func TestAuthToJSONValueTypes(t *testing.T) {
	a := collection.Auth{Type: collection.AuthOAuth1}
	a.SetParam("consumerKey", "ck")
	a.SetParam("addParamsToHeader", "false")
	a.SetParam("includeBodyHash", "talvez") // valor estranho num booleano fica texto
	b, err := AuthToJSON(a)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		OAuth1 []struct {
			Key   string          `json:"key"`
			Value json.RawMessage `json:"value"`
			Type  string          `json:"type"`
		} `json:"oauth1"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	types := map[string]string{}
	values := map[string]string{}
	for _, attr := range doc.OAuth1 {
		types[attr.Key], values[attr.Key] = attr.Type, string(attr.Value)
	}
	if types["addParamsToHeader"] != "boolean" || values["addParamsToHeader"] != "false" {
		t.Errorf("addParamsToHeader = %s (%s)", values["addParamsToHeader"], types["addParamsToHeader"])
	}
	if types["includeBodyHash"] != "string" || values["includeBodyHash"] != `"talvez"` {
		t.Errorf("includeBodyHash = %s (%s)", values["includeBodyHash"], types["includeBodyHash"])
	}
}

// TestAuthToJSONDropsOtherTypeLeftovers: trocar de tipo não apaga o que estava
// preenchido; a exportação leva só o que é do tipo em vigor, mais o que esta
// versão não conhece.
func TestAuthToJSONDropsOtherTypeLeftovers(t *testing.T) {
	a := collection.Auth{Type: collection.AuthBasic, Username: "ana", Password: "x", Token: "sobra-do-bearer"}
	a.SetParam("realm", "sobra-do-digest")
	a.SetParam("chaveNova", "fica")
	b, err := AuthToJSON(a)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, "sobra-do") {
		t.Errorf("sobras de outro tipo saíram: %s", s)
	}
	if !strings.Contains(s, `"chaveNova"`) || !strings.Contains(s, `"ana"`) {
		t.Errorf("faltou o que é do tipo ou desconhecido: %s", s)
	}
}

func TestAuthFromJSONEdgeCases(t *testing.T) {
	cases := []struct {
		name, raw, typ, wantWarn string
	}{
		{"null é herdar", `null`, collection.AuthInherit, ""},
		{"vazio é herdar", ``, collection.AuthInherit, ""},
		{"sem type é herdar", `{"bearer":[{"key":"token","value":"x"}]}`, collection.AuthInherit, ""},
		{"tipo desconhecido", `{"type":"kerberos"}`, collection.AuthNone, CodeAuthUnsupported},
		{"estado do ntlm", `{"type":"ntlm","ntlm":[{"key":"username","value":"u"},{"key":"state","value":"x"}]}`, collection.AuthNTLM, CodeAuthParamDropped},
		{"tipo sem bloco", `{"type":"digest"}`, collection.AuthDigest, ""},
		{"bloco estranho", `{"type":"bearer","bearer":42}`, collection.AuthBearer, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, ws, err := AuthFromJSON([]byte(c.raw))
			if err != nil {
				t.Fatal(err)
			}
			if a.Type != c.typ {
				t.Errorf("tipo = %q, quer %q", a.Type, c.typ)
			}
			if c.wantWarn == "" && len(ws) != 0 {
				t.Errorf("avisos inesperados: %+v", ws)
			}
			if c.wantWarn != "" && (len(ws) != 1 || ws[0].Code != c.wantWarn) {
				t.Errorf("avisos = %+v, quer %s", ws, c.wantWarn)
			}
			if a.Param("state") != "" {
				t.Error("o estado do NTLM não pode entrar")
			}
		})
	}
	if _, _, err := AuthFromJSON([]byte(`[1]`)); err == nil {
		t.Error("lista não é bloco de auth")
	}
}

func TestAuthToJSONInheritAndNone(t *testing.T) {
	for typ, want := range map[string]string{
		collection.AuthInherit: `null`,
		"":                     `null`,
		collection.AuthNone:    `{"type":"noauth"}`,
	} {
		b, err := AuthToJSON(collection.Auth{Type: typ})
		if err != nil || string(b) != want {
			t.Errorf("AuthToJSON(%q) = %s, %v; quer %s", typ, b, err, want)
		}
	}
}

// TestConvertPostmanFolderAuth: a pasta tem auth própria; a requisição sem
// bloco herda (inherit), e a com noauth corta a herança.
func TestConvertPostmanFolderAuth(t *testing.T) {
	raw := []byte(`{"info":{"name":"A"},
		"auth":{"type":"bearer","bearer":[{"key":"token","value":"A"}]},
		"item":[{"name":"Admin","auth":{"type":"basic","basic":[{"key":"username","value":"B"}]},"item":[
			{"name":"herda","request":{"url":"http://x"}},
			{"name":"corta","request":{"url":"http://x","auth":{"type":"noauth"}}},
			{"name":"nula","request":{"url":"http://x","auth":null}}
		]},
		{"name":"Livre","item":[]}]}`)
	doc, _ := importCollection(t, raw)
	admin := find(t, doc.Items, "Admin")
	if admin.Auth.Type != collection.AuthBasic || admin.Auth.Username != "B" {
		t.Errorf("auth da pasta = %+v", admin.Auth)
	}
	if livre := find(t, doc.Items, "Livre"); livre.Auth.Type != collection.AuthInherit {
		t.Errorf("pasta sem auth = %+v", livre.Auth)
	}
	for name, typ := range map[string]string{"herda": collection.AuthInherit, "corta": collection.AuthNone, "nula": collection.AuthInherit} {
		if r := find(t, doc.Items, "Admin", name); r.Auth.Type != typ {
			t.Errorf("%s: auth = %q, quer %q", name, r.Auth.Type, typ)
		}
	}
}

// TestConvertPostmanUnknownAuthWarns: tipo inventado vira none, com o
// caminho no aviso.
func TestConvertPostmanUnknownAuthWarns(t *testing.T) {
	raw := []byte(`{"info":{"name":"A"},"item":[{"name":"P","item":[{"name":"R","request":{"url":"http://x","auth":{"type":"inventada"}}}]}]}`)
	doc, ws := importCollection(t, raw)
	if r := find(t, doc.Items, "P", "R"); r.Auth.Type != collection.AuthNone {
		t.Errorf("auth = %+v", r.Auth)
	}
	if _, ok := warningAt(ws, CodeAuthUnsupported, "P/R"); !ok {
		t.Errorf("faltou o aviso com o caminho: %+v", ws)
	}
}
