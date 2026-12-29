package redact

import (
	"regexp"
	"strings"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Os métodos Add* recebem expand para registrar cada valor tanto como escrito
// quanto como resolvido (ex.: `Bearer {{cred}}` vai à rede já expandido).
// Se expand for nil, nada é expandido.

func expandValue(expand func(string) string, v string) string {
	if expand == nil {
		return v
	}
	return expand(v)
}

// AddVariables registra variáveis secretas ou de nome sensível (exclui nomes
// comuns como baseUrl, que aparecem em toda URL e tornariam o texto ilegível).
func (r *Redactor) AddVariables(kvs []shared.KeyValue, expand func(string) string) {
	for _, kv := range kvs {
		if kv.Secret || SensitiveName(kv.Key) {
			r.Add(kv.Value, expandValue(expand, kv.Value))
		}
	}
}

// AddAuth registra as credenciais de uma autenticação (AuthSecrets), como
// escritas e resolvidas.
func (r *Redactor) AddAuth(a collection.Auth, expand func(string) string) {
	for _, v := range AuthSecrets(a) {
		r.Add(v, expandValue(expand, v))
	}
}

// AddLines registra os headers, cookies e parâmetros de nome sensível — um
// `X-Api-Key: {{chave}}` escrito como header, e não como auth.
func (r *Redactor) AddLines(kvs []shared.KeyValue, expand func(string) string) {
	for _, kv := range kvs {
		if SensitiveName(kv.Key) {
			r.Add(kv.Value, expandValue(expand, kv.Value))
		}
	}
}

// jsLiteral é uma string de JavaScript entre aspas duplas, simples ou crases.
const jsLiteral = `"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'|` + "`[^`]*`"

// setLiteralRE acha o valor literal de um `.set("nome", "valor")` — o
// `pm.environment.set("token", "abc")` de quem guardou a credencial no
// próprio script.
var setLiteralRE = regexp.MustCompile(`\.set\(\s*(?:` + jsLiteral + `)\s*,\s*(` + jsLiteral + `)`)

// pairLiteralRE acha `chave: "valor"` num objeto do script, com a chave em
// aspas ou não: `{ password: 'abc' }`, `headers: {"X-Api-Key": "abc"}`.
var pairLiteralRE = regexp.MustCompile(`(` + jsLiteral + `|\b[A-Za-z_$][A-Za-z0-9_$-]*)\s*:\s*(` + jsLiteral + `)`)

// AddScripts registra o que um script tem de credencial escrita à mão: o
// valor literal de um `.set(...)` e o de uma chave sensível num objeto. O
// código não sai, mas um teste pode citar o que ele guardou
// (`pm.test("x" + pm.environment.get("token"))`), e sem isto o valor só seria
// conhecido se também estivesse numa variável. Só literais: o que o script
// calcula ou lê de uma resposta não há como saber.
func (r *Redactor) AddScripts(s script.Scripts) {
	for _, code := range []string{s.PreRequest, s.Test} {
		for _, m := range setLiteralRE.FindAllStringSubmatch(code, -1) {
			r.Add(unquoteJS(m[1]))
		}
		for _, m := range pairLiteralRE.FindAllStringSubmatch(code, -1) {
			if SensitiveName(unquoteJS(m[1])) {
				r.Add(unquoteJS(m[2]))
			}
		}
	}
}

// unquoteJS tira as aspas de um literal de JavaScript e desfaz os escapes
// simples. Um template com ${...} não é literal: o valor só existe ao rodar.
func unquoteJS(lit string) string {
	if len(lit) < 2 || !strings.ContainsRune(`"'`+"`", rune(lit[0])) {
		return lit
	}
	body := lit[1 : len(lit)-1]
	if lit[0] == '`' && strings.Contains(body, "${") {
		return ""
	}
	return strings.NewReplacer(`\"`, `"`, `\'`, `'`, `\\`, `\`, "\\`", "`").Replace(body)
}

// AddRequest registra o que uma requisição tem de segredo: a credencial da
// auth, os literais dos scripts, os headers, query, cookies e variáveis de
// caminho de nome sensível, os campos de formulário de nome sensível e o
// valor dos pares de chave sensível escritos no corpo — a senha digitada no
// corpo de um login (`{"senha": "abc"}`) volta no eco de um servidor que
// devolve o que recebeu, e num teste que cita o corpo enviado.
func (r *Redactor) AddRequest(req *collection.Request, expand func(string) string) {
	r.AddAuth(req.Auth, expand)
	r.AddScripts(req.Scripts)
	r.AddLines(req.Headers, expand)
	r.AddLines(req.Query, expand)
	r.AddLines(req.Cookies, expand)
	r.AddLines(req.PathVariables, expand)
	for _, field := range req.Body.Fields {
		if !field.IsFile() && SensitiveName(field.Key) {
			r.Add(field.Value, expandValue(expand, field.Value))
		}
	}
	bodies := []string{req.Body.Raw}
	if g := req.Body.GraphQL; g != nil {
		bodies = append(bodies, g.Query, g.Variables)
	}
	for _, body := range bodies {
		for _, m := range writtenPairRE.FindAllStringSubmatch(body, -1) {
			if SensitiveName(strings.Trim(m[1], `"`)) {
				val := unquoteJS(m[3])
				r.Add(val, expandValue(expand, val))
			}
		}
	}
}

// AddResponse registra o que uma execução revelou: o valor dos headers de
// credencial enviados (inteiro e sem o nome do esquema, porque `Bearer xyz`
// aparece num teste como `xyz`; do Cookie, também o valor de cada cookie),
// os parâmetros sensíveis da URL enviada e os cookies que a resposta mandou
// guardar.
func (r *Redactor) AddResponse(resp *execution.Response) {
	r.Add(ResponseSecrets(resp)...)
}

// ResponseSecrets extrai os segredos revelados por uma execução (headers de
// credencial inteiros e sem esquema, cada valor do header Cookie, query params
// sensíveis e Set-Cookie da resposta).
func ResponseSecrets(resp *execution.Response) []string {
	if resp == nil {
		return nil
	}
	var out []string
	for name, values := range resp.Request.Headers {
		if !SensitiveName(name) {
			continue
		}
		for _, v := range values {
			out = append(out, v)
			// O header Cookie leva os cookies do jar juntos (`a=1; b=2`), e o
			// que o servidor ecoa é o valor de um deles, sozinho: a sessão.
			if strings.EqualFold(strings.TrimSpace(name), "cookie") {
				for _, pair := range strings.Split(v, ";") {
					if _, val, ok := strings.Cut(pair, "="); ok {
						out = append(out, val)
					}
				}
			}
			if _, rest, ok := strings.Cut(strings.TrimSpace(v), " "); ok {
				out = append(out, rest)
				// Digest, Hawk e OAuth 1.0 mandam `chave="valor", ...`.
				for _, m := range quotedAttrRE.FindAllStringSubmatch(rest, -1) {
					out = append(out, m[1])
				}
			}
		}
	}
	if _, query, ok := strings.Cut(resp.Request.URL, "?"); ok {
		query, _, _ = strings.Cut(query, "#")
		for _, p := range strings.Split(query, "&") {
			if key, val, ok := strings.Cut(p, "="); ok && SensitiveName(unescape(key)) {
				out = append(out, unescape(val), val)
			}
		}
	}
	for _, ck := range resp.Cookies {
		out = append(out, ck.Value)
	}
	return out
}

var quotedAttrRE = regexp.MustCompile(`[A-Za-z_-]+="([^"]*)"`)

// AddFlowRun registra os valores capturados por um fluxo: o que um passo
// capturou de um login é a credencial dos passos seguintes.
func (r *Redactor) AddFlowRun(run *flow.FlowRun) {
	for _, v := range run.Variables {
		r.Add(v)
	}
	for _, step := range run.Steps {
		for _, captured := range step.Captured {
			r.Add(captured.Value)
		}
		r.AddResponse(step.Response)
	}
}
