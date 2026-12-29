package auth

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

// signASAP assina uma requisição e devolve cabeçalho e claims já
// decodificados, depois de conferir a assinatura com a chave pública.
func signASAP(t *testing.T, p Params, o Options, alg string, publicKey any) (header map[string]any, claims map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("GET", "https://outro.example.com/", nil)
	if err := newScheme(t, KindASAP, p, o).Sign(req); err != nil {
		t.Fatal(err)
	}
	tok, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	if !ok {
		t.Fatal("o ASAP vai sempre em Authorization: Bearer")
	}
	h, c, input, sig := jwtParts(t, tok)
	if err := jwtVerify(alg, input, sig, publicKey); err != nil {
		t.Fatalf("a assinatura não verifica: %v", err)
	}
	if json.Unmarshal([]byte(h), &header) != nil || json.Unmarshal([]byte(c), &claims) != nil {
		t.Fatalf("token ilegível: %s / %s", h, c)
	}
	return header, claims
}

// TestASAPViaAPI: a especificação do ASAP não traz token de exemplo, então o
// que se confere é a forma — cabeçalho só com alg e kid, as claims
// obrigatórias, a validade — e a assinatura, que usa o mesmo caminho do JWT
// (coberto pelos vetores da RFC 7515).
func TestASAPViaAPI(t *testing.T) {
	k := testKeys(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	opts := Options{Now: func() time.Time { return now }, NewNonce: func() string { return "jti-fixo" }}
	base := Params{"kid": "meu-servico/chave-1", "iss": "meu-servico", "aud": "outro-servico", "privateKey": pkcs8(t, k.rsa)}

	header, claims := signASAP(t, base, opts, "RS256", &k.rsa.PublicKey)
	if !reflect.DeepEqual(header, map[string]any{"alg": "RS256", "kid": "meu-servico/chave-1"}) {
		t.Errorf("header = %v", header)
	}
	// Sem sub, o Postman escreve o emissor; exp é iat mais 3600 s.
	want := map[string]any{"iss": "meu-servico", "sub": "meu-servico", "aud": "outro-servico", "jti": "jti-fixo",
		"iat": float64(now.Unix()), "exp": float64(now.Add(time.Hour).Unix())}
	if !reflect.DeepEqual(claims, want) {
		t.Errorf("claims = %v\nquer   %v", claims, want)
	}

	// As claims extras vencem os campos soltos, como no Postman — é por elas
	// que se escreve uma audiência em lista. O kid do JSON vai para o
	// cabeçalho, e não fica entre as claims.
	p := withParams(base, "sub", "do-campo", "exp", "120", "alg", "es384", "privateKey", sec1(t, k.p384),
		"claims", `{"aud":["a","b"],"sub":"do-json","extra":true,"n":12345678901234567890,"kid":"meu-servico/chave-2"}`)
	header, claims = signASAP(t, p, opts, "ES384", &k.p384.PublicKey)
	if header["alg"] != "ES384" || header["kid"] != "meu-servico/chave-2" {
		t.Errorf("header = %v", header)
	}
	if !reflect.DeepEqual(claims["aud"], []any{"a", "b"}) || claims["sub"] != "do-json" || claims["extra"] != true ||
		claims["exp"] != float64(now.Add(2*time.Minute).Unix()) || claims["kid"] != nil {
		t.Errorf("claims = %v", claims)
	}

	// aud aceita lista JSON no próprio campo; jti gerado é um UUID v4.
	header, claims = signASAP(t, withParams(base, "aud", `["x","y"]`), Options{}, "RS256", &k.rsa.PublicKey)
	uuidV4 := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	if jti, _ := claims["jti"].(string); !reflect.DeepEqual(claims["aud"], []any{"x", "y"}) || !uuidV4.MatchString(jti) {
		t.Errorf("claims = %v", claims)
	}
	if exp, iat := claims["exp"].(float64), claims["iat"].(float64); exp-iat != 3600 {
		t.Errorf("validade = %v s, quer 3600", exp-iat)
	}
	_ = header
}

// TestASAPKeyFromDataURI: as chaves do ASAP costumam ser distribuídas como
// `data:application/pkcs8;kid=<kid>;base64,<DER>`, e o Postman as aceita.
func TestASAPKeyFromDataURI(t *testing.T) {
	k := testKeys(t)
	der, err := x509.MarshalPKCS8PrivateKey(k.rsa)
	if err != nil {
		t.Fatal(err)
	}
	uri := "data:application/pkcs8;kid=meu-servico%2Fchave-1;base64," + base64.StdEncoding.EncodeToString(der)
	base := Params{"iss": "meu-servico", "aud": "outro", "privateKey": uri}

	// O kid da URI serve quando o campo está vazio, e tem de bater quando não.
	header, _ := signASAP(t, base, Options{}, "RS256", &k.rsa.PublicKey)
	if header["kid"] != "meu-servico/chave-1" {
		t.Errorf("kid = %v", header["kid"])
	}
	header, _ = signASAP(t, withParams(base, "kid", "meu-servico/chave-1"), Options{}, "RS256", &k.rsa.PublicKey)
	if header["kid"] != "meu-servico/chave-1" {
		t.Errorf("kid = %v", header["kid"])
	}
	if _, err := New(KindASAP, withParams(base, "kid", "meu-servico/outra"), Options{}); err == nil || !strings.Contains(err.Error(), "kid diferente") {
		t.Errorf("kid que não bate: %v", err)
	}
	for name, bad := range map[string]string{
		"sem vírgula":   "data:application/pkcs8;base64",
		"outro tipo":    "data:text/plain;base64," + base64.StdEncoding.EncodeToString(der),
		"sem base64":    "data:application/pkcs8," + base64.StdEncoding.EncodeToString(der),
		"base64 ruim":   "data:application/pkcs8;base64,@@@",
		"DER que não é": "data:application/pkcs8;base64," + base64.StdEncoding.EncodeToString([]byte("MATERIAL-SECRETO")),
	} {
		_, err := New(KindASAP, withParams(base, "kid", "k", "privateKey", bad), Options{})
		var ce *ConfigError
		if !errors.As(err, &ce) || len(ce.Fields) != 1 || ce.Fields[0].Field != "privateKey" {
			t.Errorf("%s: erro = %v", name, err)
		} else if strings.Contains(err.Error(), "MATERIAL") || strings.Contains(err.Error(), "TUFURVJJQUw") {
			t.Errorf("%s: o erro repetiu o valor", name)
		}
	}
}

func TestASAPInvalidConfig(t *testing.T) {
	k := testKeys(t)
	key := pkcs8(t, k.rsa)
	complete := Params{"kid": "a/b", "iss": "a", "aud": "b", "privateKey": key}

	// O que falta é dito de uma vez, campo por campo.
	_, err := New(KindASAP, Params{}, Options{})
	var ce *ConfigError
	if !errors.As(err, &ce) || !errors.Is(err, ErrIncomplete) {
		t.Fatalf("erro = %v", err)
	}
	var fields []string
	for _, f := range ce.Fields {
		fields = append(fields, f.Field)
	}
	if strings.Join(fields, ",") != "iss,aud,privateKey,kid" {
		t.Errorf("campos = %v", fields)
	}

	for name, tc := range map[string]struct {
		p     Params
		field string
	}{
		// A especificação proíbe algoritmo simétrico.
		"HS256":                 {withParams(complete, "alg", "HS256"), "alg"},
		"chave EC com RS256":    {withParams(complete, "privateKey", sec1(t, k.p256)), "privateKey"},
		"exp que não é número":  {withParams(complete, "exp", "1h"), "exp"},
		"exp negativo":          {withParams(complete, "exp", "-5"), "exp"},
		"claims que não é JSON": {withParams(complete, "claims", `{"a":`), "claims"},
		"claims que é lista":    {withParams(complete, "claims", `[1]`), "claims"},
		"claims null":           {withParams(complete, "claims", `null`), "claims"},
		"claims com sobra":      {withParams(complete, "claims", `{"a":1} {"b":2}`), "claims"},
	} {
		_, err := New(KindASAP, tc.p, Options{})
		if !errors.As(err, &ce) || len(ce.Fields) != 1 || ce.Fields[0].Field != tc.field || errors.Is(err, ErrIncomplete) {
			t.Errorf("%s: erro = %v, quer só o campo %s", name, err, tc.field)
		}
	}

	// iss e aud podem vir só das claims.
	if _, err := New(KindASAP, Params{"kid": "a/b", "privateKey": key, "claims": `{"iss":"a","aud":["b","c"]}`}, Options{}); err != nil {
		t.Errorf("iss e aud nas claims: %v", err)
	}
}
