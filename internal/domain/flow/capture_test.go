package flow

import (
	"github.com/lasfh/resqui/internal/domain/execution"
	"testing"
)

func TestExtractFromBody(t *testing.T) {
	body := `{
		"dados": {"token": "abc", "id": 42, "ativo": true, "nulo": null, "taxa": 1.5},
		"itens": [{"id": "primeiro"}, {"id": "segundo"}],
		"com.ponto": "escapado"
	}`
	resp := &execution.Response{Status: 200, Body: body}

	cases := []struct {
		path string
		want string
	}{
		{"dados.token", "abc"},
		{"$.dados.token", "abc"},
		{"dados.id", "42"},
		{"dados.taxa", "1.5"},
		{"dados.ativo", "true"},
		{"dados.nulo", ""},
		{"itens[1].id", "segundo"},
		{`["com.ponto"]`, "escapado"},
		{"itens[0]", `{"id":"primeiro"}`},
	}
	for _, c := range cases {
		got, err := Extract(FlowCapture{Var: "v", From: CaptureBody, Path: c.path}, resp)
		if err != nil {
			t.Errorf("%s: %v", c.path, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s = %q, quer %q", c.path, got, c.want)
		}
	}
}

func TestExtractWholeBodyWithoutPath(t *testing.T) {
	resp := &execution.Response{Body: "só um texto"}
	got, err := Extract(FlowCapture{Var: "v", From: CaptureBody}, resp)
	if err != nil {
		t.Fatalf("erro: %v", err)
	}
	if got != "só um texto" {
		t.Errorf("valor = %q", got)
	}
}

func TestExtractMissingPath(t *testing.T) {
	resp := &execution.Response{Body: `{"dados":{"itens":[1,2]}}`}
	cases := []string{"dados.token", "dados.itens[9]", "dados.itens.id", "dados[0]", "dados.itens[0].id"}
	for _, path := range cases {
		if _, err := Extract(FlowCapture{Var: "v", Path: path}, resp); err == nil {
			t.Errorf("%s: esperava erro", path)
		}
	}
}

func TestExtractNonJSONBody(t *testing.T) {
	resp := &execution.Response{Body: "<html></html>"}
	if _, err := Extract(FlowCapture{Var: "v", Path: "a"}, resp); err == nil {
		t.Error("esperava erro para corpo não-JSON")
	}
}

func TestExtractBinaryBody(t *testing.T) {
	resp := &execution.Response{Body: "AAAA", BodyBase64: true}
	if _, err := Extract(FlowCapture{Var: "v", Path: "a"}, resp); err == nil {
		t.Error("esperava erro para corpo binário")
	}
}

func TestExtractHeaderCookieAndStatus(t *testing.T) {
	resp := &execution.Response{
		Status:  201,
		Headers: map[string][]string{"Location": {"/pedidos/7"}},
		Cookies: []execution.ResponseCookie{{Name: "sessao", Value: "s1"}},
	}

	got, err := Extract(FlowCapture{Var: "v", From: CaptureHeader, Path: "location"}, resp)
	if err != nil || got != "/pedidos/7" {
		t.Errorf("header = %q, err = %v", got, err)
	}
	got, err = Extract(FlowCapture{Var: "v", From: CaptureCookie, Path: "sessao"}, resp)
	if err != nil || got != "s1" {
		t.Errorf("cookie = %q, err = %v", got, err)
	}
	got, err = Extract(FlowCapture{Var: "v", From: CaptureStatus}, resp)
	if err != nil || got != "201" {
		t.Errorf("status = %q, err = %v", got, err)
	}

	if _, err := Extract(FlowCapture{Var: "v", From: CaptureHeader, Path: "X-Nao-Veio"}, resp); err == nil {
		t.Error("header ausente deveria falhar")
	}
	if _, err := Extract(FlowCapture{Var: "v", From: CaptureCookie, Path: "outro"}, resp); err == nil {
		t.Error("cookie ausente deveria falhar")
	}
}

func TestInvalidCapturePath(t *testing.T) {
	resp := &execution.Response{Body: `{"a":1}`}
	for _, path := range []string{"a[", "a[x]", "a..b", "a[-1]"} {
		if _, err := Extract(FlowCapture{Var: "v", Path: path}, resp); err == nil {
			t.Errorf("%q: esperava erro", path)
		}
	}
}

func TestExtractQueryParamFromCapturedURL(t *testing.T) {
	resp := &execution.Response{
		Status:  302,
		Body:    `{"redirect":"https://app.exemplo/callback?code=abc-123&state=xyz"}`,
		Headers: map[string][]string{"Location": {"/entrar?code=do-header"}},
	}

	got, err := Extract(FlowCapture{
		Var: "code", From: CaptureBody, Path: "redirect", QueryParam: "code",
	}, resp)
	if err != nil || got != "abc-123" {
		t.Errorf("do corpo = %q, err = %v", got, err)
	}

	// Vale para qualquer origem: o header Location é o outro lugar de onde um
	// redirecionamento chega.
	got, err = Extract(FlowCapture{
		Var: "code", From: CaptureHeader, Path: "Location", QueryParam: "code",
	}, resp)
	if err != nil || got != "do-header" {
		t.Errorf("do header = %q, err = %v", got, err)
	}

	// Sem o parâmetro, a captura falha e o passo para: seguir com vazio faria a
	// falha aparecer longe daqui.
	if _, err := Extract(FlowCapture{
		Var: "code", From: CaptureBody, Path: "redirect", QueryParam: "token",
	}, resp); err == nil {
		t.Error("parâmetro ausente deveria falhar")
	}
}

func TestExtractQueryParamFromFragment(t *testing.T) {
	resp := &execution.Response{Body: `{"redirect":"https://app/pronto#access_token=tk&expires_in=3600"}`}
	got, err := Extract(FlowCapture{
		Var: "token", Path: "redirect", QueryParam: "access_token",
	}, resp)
	if err != nil || got != "tk" {
		t.Errorf("do fragmento = %q, err = %v", got, err)
	}
}

func TestWithoutQueryParamKeepsFullURL(t *testing.T) {
	resp := &execution.Response{Body: `{"redirect":"https://app/callback?code=abc"}`}
	got, err := Extract(FlowCapture{Var: "url", Path: "redirect"}, resp)
	if err != nil || got != "https://app/callback?code=abc" {
		t.Errorf("valor = %q, err = %v", got, err)
	}
}
