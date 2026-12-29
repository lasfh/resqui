package openapi

import (
	"slices"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// readSecuritySchemes junta as definições das duas versões e escolhe qual
// delas vira a autenticação da coleção.
func (c *conversion) readSecuritySchemes(paths *orderedObject) {
	c.schemes = map[string]*orderedObject{}
	for _, src := range []*orderedObject{c.root.obj("securityDefinitions"), c.root.obj("components").obj("securitySchemes")} {
		for _, name := range src.keys() {
			if s := c.follow(src.get(name)); s != nil {
				c.schemes[name] = s
			}
		}
	}
	if len(c.schemes) == 0 {
		return
	}

	if global, ok := c.root.get("security").([]any); ok {
		name, _, total := firstScheme(global)
		if total > 1 {
			c.warn(CodeSecurityPartial, "",
				"O documento exige %d esquemas de segurança juntos: só %s virou a autenticação da coleção.", total, name)
		}
		if name != "" {
			c.primaryScheme = name
			return
		}
	}
	// Sem exigência global, vale a que mais aparece nas operações: é ela que a
	// coleção passa a herdar, e as exceções ficam na própria requisição. No
	// empate, a que aparece primeiro no documento.
	counts := map[string]int{}
	var order []string
	for _, path := range paths.keys() {
		item := c.follow(paths.get(path))
		for _, key := range item.keys() {
			if !slices.Contains(httpMethods, strings.ToLower(key)) {
				continue
			}
			reqs, ok := asObject(item.get(key)).get("security").([]any)
			if !ok {
				continue
			}
			if name, _, _ := firstScheme(reqs); name != "" {
				if counts[name] == 0 {
					order = append(order, name)
				}
				counts[name]++
			}
		}
	}
	for _, name := range order {
		if counts[name] > counts[c.primaryScheme] {
			c.primaryScheme = name
		}
	}
}

// firstScheme devolve o primeiro esquema exigido por uma lista de
// requisitos (que são alternativas), os escopos pedidos e quantos esquemas
// aquele requisito exige juntos.
func firstScheme(reqs []any) (string, []string, int) {
	for _, raw := range reqs {
		req := asObject(raw)
		if req.size() == 0 {
			continue
		}
		name := req.keysList[0]
		return name, asStrings(req.get(name)), req.size()
	}
	return "", nil, 0
}

func (c *conversion) globalScopes() []string {
	global, _ := c.root.get("security").([]any)
	name, scopes, _ := firstScheme(global)
	if name != c.primaryScheme {
		return nil
	}
	return scopes
}

func (c *conversion) collectionAuth() collection.Auth {
	if c.primaryScheme == "" {
		return collection.Auth{Type: collection.AuthNone}
	}
	auth, _ := c.schemeAuth(c.primaryScheme, c.globalScopes())
	return auth
}

// operationAuth decide a autenticação de uma requisição: herdar da coleção,
// não ter nenhuma, ou trazer a sua própria quando o endpoint foge do padrão.
func (c *conversion) operationAuth(o *operation) (collection.Auth, *shared.KeyValue) {
	reqs, hasGlobal := c.root.get("security").([]any)
	if o.op.has("security") {
		reqs, hasGlobal = o.op.get("security").([]any)
	}
	if !hasGlobal {
		// Sem nada declarado, segue a coleção — é o caso da maioria dos
		// documentos, que declaram a segurança uma vez só.
		if c.primaryScheme == "" {
			return collection.Auth{Type: collection.AuthNone}, nil
		}
		return c.inheritPrimary()
	}
	name, scopes, total := firstScheme(reqs)
	if total > 1 && o.op.has("security") {
		c.warn(CodeSecurityPartial, o.where,
			"%s exige %d esquemas de segurança juntos: só %s foi configurado na requisição.", o.label, total, name)
	}
	switch {
	case name == "":
		// `security: []` é a forma de dizer que este endpoint é aberto.
		return collection.Auth{Type: collection.AuthNone}, nil
	case name == c.primaryScheme:
		return c.inheritPrimary()
	default:
		return c.schemeAuth(name, scopes)
	}
}

// inheritPrimary é a autenticação de uma requisição que segue o esquema da
// coleção. Uma api key em cookie não cabe na autenticação — a da coleção fica
// none —, e herdar não levaria nada: o cookie vai na própria requisição, senão
// a credencial que o documento exige sumiria de todas elas.
func (c *conversion) inheritPrimary() (collection.Auth, *shared.KeyValue) {
	if s := c.schemes[c.primaryScheme]; strings.EqualFold(s.text("type"), "apiKey") && strings.EqualFold(s.text("in"), "cookie") {
		_, cookie := c.schemeAuth(c.primaryScheme, nil)
		return collection.Auth{Type: collection.AuthInherit}, cookie
	}
	return collection.Auth{Type: collection.AuthInherit}, nil
}

// schemeAuth traduz um esquema de segurança para a autenticação do resqui.
// O segundo retorno é o cookie a acrescentar quando a credencial vai por ali,
// já que o resqui manda cookies pela requisição, e não pela autenticação.
func (c *conversion) schemeAuth(name string, scopes []string) (collection.Auth, *shared.KeyValue) {
	scheme, ok := c.schemes[name]
	if !ok {
		return collection.Auth{Type: collection.AuthNone}, nil
	}

	switch typ := strings.ToLower(scheme.text("type")); typ {
	case "basic": // Swagger 2.0
		return c.userCredential(name, collection.AuthBasic), nil

	case "http": // OpenAPI 3.x
		switch httpScheme := strings.ToLower(scheme.text("scheme")); httpScheme {
		case "basic":
			return c.userCredential(name, collection.AuthBasic), nil
		case "digest":
			return c.userCredential(name, collection.AuthDigest), nil
		case "bearer", "":
			return collection.Auth{Type: collection.AuthBearer, Token: c.schemeVar(name, "token")}, nil
		default:
			c.unsupportedScheme(CodeOAuthUnsupported, name,
				"O esquema %s usa a autenticação HTTP %q, que o Resqui não implementa: as requisições que o exigem ficaram sem autenticação.",
				name, httpScheme)
			return collection.Auth{Type: collection.AuthNone}, nil
		}

	case "apikey":
		variable := c.schemeVar(name, "apiKey")
		if strings.EqualFold(scheme.text("in"), "cookie") {
			return collection.Auth{Type: collection.AuthNone}, &shared.KeyValue{
				Key: scheme.text("name"), Value: variable, Enabled: true,
			}
		}
		target := "header"
		if strings.EqualFold(scheme.text("in"), "query") {
			target = "query"
		}
		return collection.Auth{
			Type: collection.AuthAPIKey, Key: scheme.text("name"), APIValue: variable, In: target,
		}, nil

	case "oauth2":
		return c.oauth2(name, scheme, scopes), nil

	case "openidconnect":
		// A descoberta (o documento em openIdConnectUrl) não é buscada: buscar
		// um endereço citado por um arquivo importado é decisão de quem importa.
		auth := collection.Auth{Type: collection.AuthOAuth2}
		auth.SetParam("grant_type", "authorization_code")
		auth.SetParam("tokenName", name)
		auth.SetParam("clientId", c.schemeVar(name, "clientId"))
		auth.SetParam("clientSecret", c.schemeVar(name, "clientSecret"))
		auth.SetParam("scope", strings.Join(scopes, " "))
		auth.SetParam("addTokenTo", "header")
		c.unsupportedScheme(CodeOAuthUnsupported, name,
			"O esquema %s usa OpenID Connect, e a descoberta (%s) não é feita na importação: preencha as URLs de autorização e de token na autenticação OAuth 2.0.",
			name, scheme.text("openIdConnectUrl"))
		return auth, nil

	case "mutualtls":
		c.unsupportedScheme(CodeOAuthUnsupported, name,
			"O esquema %s exige certificado de cliente (mutualTLS), que a importação não configura.", name)
		return collection.Auth{Type: collection.AuthNone}, nil

	default:
		c.unsupportedScheme(CodeOAuthUnsupported, name,
			"O esquema %s tem o tipo %q, que o Resqui não conhece: as requisições que o exigem ficaram sem autenticação.",
			name, typ)
		return collection.Auth{Type: collection.AuthNone}, nil
	}
}

// oauth2Flows são os fluxos do OpenAPI 3 na ordem de preferência, com o nome
// que o Postman dá a cada um em grant_type. O código de autorização vem
// primeiro porque é o que um usuário humano usa; client credentials, o de
// máquina; password e implicit são os desaconselhados.
var oauth2Flows = []struct{ openapi, postman string }{
	{"authorizationCode", "authorization_code"},
	{"clientCredentials", "client_credentials"},
	{"password", "password_credentials"},
	{"implicit", "implicit"},
}

// swaggerFlows traduz o "flow" do Swagger 2.0 para o grant_type do Postman.
var swaggerFlows = map[string]string{
	"accessCode":  "authorization_code",
	"application": "client_credentials",
	"password":    "password_credentials",
	"implicit":    "implicit",
}

// oauth2 monta a autenticação OAuth 2.0 com as URLs do documento, nas chaves
// que o Postman usa em Auth.Params. O token não vem: ele é obtido pelo fluxo,
// e as credenciais do cliente entram como variáveis vazias.
func (c *conversion) oauth2(name string, scheme *orderedObject, scopes []string) collection.Auth {
	var (
		flow   *orderedObject
		grant  string
		used   []string
		chosen string
	)
	if c.swagger {
		flow, grant = scheme, swaggerFlows[scheme.text("flow")]
	} else {
		flows := scheme.obj("flows")
		for _, f := range oauth2Flows {
			if !flows.has(f.openapi) {
				continue
			}
			used = append(used, f.openapi)
			if flow == nil {
				flow, grant, chosen = flows.obj(f.openapi), f.postman, f.openapi
			}
		}
	}
	if len(used) > 1 {
		c.unsupportedScheme(CodeOAuthFlows, name,
			"O esquema %s declara %d fluxos OAuth 2.0 (%s): foi configurado %s; troque o fluxo na autenticação se precisar de outro.",
			name, len(used), strings.Join(used, ", "), chosen)
	}
	if grant == "" {
		grant = "authorization_code"
	}

	auth := collection.Auth{Type: collection.AuthOAuth2}
	auth.SetParam("grant_type", grant)
	auth.SetParam("tokenName", name)
	auth.SetParam("authUrl", flow.text("authorizationUrl"))
	auth.SetParam("accessTokenUrl", flow.text("tokenUrl"))
	auth.SetParam("refreshTokenUrl", flow.text("refreshUrl"))
	auth.SetParam("scope", strings.Join(scopes, " "))
	auth.SetParam("addTokenTo", "header")
	auth.SetParam("clientId", c.schemeVar(name, "clientId"))
	if grant != "implicit" {
		auth.SetParam("clientSecret", c.schemeVar(name, "clientSecret"))
	}
	if grant == "password_credentials" {
		auth.SetParam("username", c.schemeVar(name, "usuario"))
		auth.SetParam("password", c.schemeVar(name, "senha"))
	}
	return auth
}

// userCredential monta basic ou digest, que guardam usuário e senha nos
// mesmos campos.
func (c *conversion) userCredential(scheme, authType string) collection.Auth {
	return collection.Auth{
		Type:     authType,
		Username: c.schemeVar(scheme, "usuario"),
		Password: c.schemeVar(scheme, "senha"),
	}
}

// schemeVar cria a variável que guarda uma credencial e devolve o marcador
// dela. Com um esquema só, o nome é o simples; com vários, cada um leva o seu
// prefixo para não se sobreporem na mesma coleção.
func (c *conversion) schemeVar(scheme, base string) string {
	name := base
	if len(c.schemes) > 1 {
		name = sanitizeName(scheme) + "_" + base
	}
	if !c.usedNames[name] {
		c.credentials++
	}
	c.setVar(name, "")
	return "{{" + name + "}}"
}

// unsupportedScheme registra, uma vez por esquema, o aviso do que dele não coube.
func (c *conversion) unsupportedScheme(code, scheme, format string, args ...any) {
	key := code + "\x00" + scheme
	if _, seen := c.unsupported[key]; !seen {
		c.unsupported[key] = portable.NewWarning(code, "", i18n.Errorf(format, args...))
	}
}

func sanitizeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + 32)
		default:
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "_")
}

// isAuthHeader diz se um header já é mandado pela autenticação, para
// não entrar duas vezes na mesma requisição.
func (c *conversion) isAuthHeader(name string) bool {
	for _, scheme := range c.schemes {
		if strings.EqualFold(scheme.text("type"), "apiKey") && strings.EqualFold(scheme.text("in"), "header") &&
			strings.EqualFold(scheme.text("name"), name) {
			return true
		}
	}
	return strings.EqualFold(name, "Authorization") && c.primaryScheme != ""
}
