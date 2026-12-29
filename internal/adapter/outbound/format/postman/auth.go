package postman

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Autenticação: no Postman é {"type": T, T: atributos} (lista na v2.1, objeto
// na v2.0); no Resqui é collection.Auth com os nomes do Postman. Valores não
// textuais são guardados como JSON compacto e restaurados ao tipo original na
// escrita (um "false" em texto viraria true em JavaScript).

// attrKind é o tipo JSON do valor de um atributo no arquivo do Postman.
type attrKind uint8

const (
	attrString attrKind = iota
	attrBool
	attrNumber
	// attrAny é lista ou objeto (os parâmetros extras do OAuth 2.0), ou texto.
	attrAny
)

// attrSpec é um atributo conhecido de um tipo de auth.
type attrSpec struct {
	key  string
	kind attrKind
}

// authAttrs define os atributos e tipos JSON de cada tipo de autenticação, na
// ordem de escrita. Inclui atributos legados (saveHelperData, autoAddParam...)
// para preservá-los com o tipo correto.
var authAttrs = map[string][]attrSpec{
	collection.AuthAPIKey: {{"key", attrString}, {"value", attrString}, {"in", attrString}},
	collection.AuthBasic: {{"username", attrString}, {"password", attrString},
		{"saveHelperData", attrBool}, {"showPassword", attrBool}},
	collection.AuthBearer: {{"token", attrString}},
	collection.AuthDigest: {{"username", attrString}, {"password", attrString}, {"realm", attrString},
		{"nonce", attrString}, {"algorithm", attrString}, {"qop", attrString}, {"nonceCount", attrString},
		{"clientNonce", attrString}, {"opaque", attrString}, {"disableRetryRequest", attrBool}},
	collection.AuthOAuth1: {{"consumerKey", attrString}, {"consumerSecret", attrString}, {"token", attrString},
		{"tokenSecret", attrString}, {"signatureMethod", attrString}, {"privateKey", attrString},
		{"timestamp", attrString}, {"nonce", attrString}, {"version", attrString}, {"realm", attrString},
		{"callback", attrString}, {"verifier", attrString}, {"addParamsToHeader", attrBool},
		{"addEmptyParamsToSign", attrBool}, {"includeBodyHash", attrBool}, {"disableHeaderEncoding", attrBool},
		{"autoAddParam", attrBool}, {"encodeOAuthSign", attrBool}},
	collection.AuthOAuth2: {{"accessToken", attrString}, {"addTokenTo", attrString}, {"headerPrefix", attrString},
		{"tokenType", attrString}, {"tokenName", attrString}, {"grant_type", attrString}, {"authUrl", attrString},
		{"accessTokenUrl", attrString}, {"refreshTokenUrl", attrString}, {"clientId", attrString},
		{"clientSecret", attrString}, {"scope", attrString}, {"state", attrString}, {"redirect_uri", attrString},
		{"useBrowser", attrBool}, {"client_authentication", attrString}, {"challengeAlgorithm", attrString},
		{"code_verifier", attrString}, {"username", attrString}, {"password", attrString},
		{"authRequestParams", attrAny}, {"tokenRequestParams", attrAny}, {"refreshRequestParams", attrAny},
		{"audience", attrAny}, {"resource", attrAny}},
	collection.AuthAWSv4: {{"accessKey", attrString}, {"secretKey", attrString}, {"region", attrString},
		{"service", attrString}, {"sessionToken", attrString}, {"addAuthDataToQuery", attrBool}},
	collection.AuthHawk: {{"authId", attrString}, {"authKey", attrString}, {"algorithm", attrString},
		{"user", attrString}, {"nonce", attrString}, {"extraData", attrString}, {"app", attrString},
		{"delegation", attrString}, {"timestamp", attrString}, {"includePayloadHash", attrBool}},
	collection.AuthNTLM: {{"username", attrString}, {"password", attrString}, {"domain", attrString},
		{"workstation", attrString}, {"disableRetryRequest", attrBool}},
	collection.AuthEdgeGrid: {{"accessToken", attrString}, {"clientToken", attrString}, {"clientSecret", attrString},
		{"baseURL", attrString}, {"nonce", attrString}, {"timestamp", attrString}, {"headersToSign", attrAny},
		{"maxBodySize", attrNumber}},
	collection.AuthJWT: {{"algorithm", attrString}, {"secret", attrString}, {"isSecretBase64Encoded", attrBool},
		{"privateKey", attrString}, {"payload", attrString}, {"header", attrString}, {"addTokenTo", attrString},
		{"headerPrefix", attrString}, {"queryParamKey", attrString}},
	collection.AuthASAP: {{"alg", attrString}, {"kid", attrString}, {"iss", attrString}, {"aud", attrString},
		{"sub", attrString}, {"exp", attrString}, {"privateKey", attrString}, {"claims", attrString}},
}

// postmanNoAuth é como o Postman escreve "sem autenticação". Diferente de
// não ter bloco, que é herdar: noauth corta a herança.
const postmanNoAuth = "noauth"

// authAliases são nomes antigos de atributo que o Postman ainda lê.
var authAliases = map[string]map[string]string{
	collection.AuthHawk: {"appId": "app"},
}

// authState são atributos que o Postman grava no próprio bloco durante a
// execução — o andamento da negociação NTLM — e que não são credencial nem
// configuração: não entram e não saem.
var authState = map[string]map[string]bool{
	collection.AuthNTLM: {"state": true, "ntlmHeader": true},
}

// emptyPrefix é o valor guardado no lugar de um headerPrefix vazio. No
// Postman, headerPrefix ausente é "Bearer" e presente e vazio é "token puro,
// sem prefixo" (oauth2 e jwt); no Resqui, SetParam apaga a chave de valor
// vazio, e as duas coisas virariam uma só. Um espaço sobrevive à gravação, e o
// pacote auth já lê prefixo só de espaços como vazio; na escrita ele volta a
// ser "".
const emptyPrefix = " "

// preserveEmptyPrefix diz se, no tipo, headerPrefix vazio quer dizer outra
// coisa que headerPrefix ausente.
func preserveEmptyPrefix(authType, key string) bool {
	return key == "headerPrefix" && (authType == collection.AuthOAuth2 || authType == collection.AuthJWT)
}

// knownByOtherType diz que a chave pertence a algum tipo, mas não a
// este. É o que separa, na escrita, uma sobra de quando a requisição tinha
// outro tipo de auth (um token esquecido depois de virar basic) de um
// atributo que esta versão não conhece e só carrega de volta.
func knownByOtherType(authType, key string) bool {
	if slices.ContainsFunc(authAttrs[authType], func(a attrSpec) bool { return a.key == key }) {
		return false
	}
	for other, attrs := range authAttrs {
		if other == authType {
			continue
		}
		if slices.ContainsFunc(attrs, func(a attrSpec) bool { return a.key == key }) {
			return true
		}
	}
	return false
}

// isAuthType diz se o tipo é um dos treze do Postman (noauth incluído).
func isAuthType(authType string) bool {
	_, ok := authAttrs[authType]
	return ok || authType == postmanNoAuth
}

// authFromPostman traduz um bloco de auth. fallback é o tipo quando não há
// bloco: inherit para pasta e requisição, none para a coleção.
func authFromPostman(a *pmAuth, fallback, path string, w *warnings) collection.Auth {
	if a == nil || a.Type == "" {
		return collection.Auth{Type: fallback}
	}
	authType := strings.ToLower(a.Type)
	if authType == postmanNoAuth {
		return collection.Auth{Type: collection.AuthNone}
	}
	if !isAuthType(authType) {
		w.add(CodeAuthUnsupported, path,
			"%s, a autenticação do tipo %q não existe no Postman nem no Resqui e ficou como \"sem autenticação\".",
			w.where(path), a.Type)
		return collection.Auth{Type: collection.AuthNone}
	}
	out := collection.Auth{Type: authType}
	var dropped, overflow []string
	for _, attr := range a.Attrs {
		key := attr.Key
		if key == "" {
			continue
		}
		if alias, ok := authAliases[authType][key]; ok {
			key = alias
		}
		if authState[authType][key] {
			dropped = append(dropped, key)
			continue
		}
		val := rawText(attr.Value)
		if val == "" && preserveEmptyPrefix(authType, key) && isJSONString(attr.Value) {
			val = emptyPrefix
		}
		out.SetParam(key, val)
		// SetParam ignora chave nova além de collection.MaxAuthParams; avisa o excedente.
		if val != "" && out.Param(key) != val {
			overflow = append(overflow, key)
		}
	}
	if authType == collection.AuthAPIKey {
		// Como no runtime do Postman: só "query" vai na query; o resto é header.
		if strings.EqualFold(out.In, "query") {
			out.In = "query"
		} else {
			out.In = "header"
		}
	}
	if len(dropped) > 0 {
		slices.Sort(dropped)
		w.add(CodeAuthParamDropped, path,
			"%s, o estado interno da autenticação %s (%s) não foi importado: é refeito a cada envio.",
			w.where(path), authType, strings.Join(slices.Compact(dropped), ", "))
	}
	if len(overflow) > 0 {
		where := w.where(path)
		w.addMsg(CodeAuthParamDropped, path, plural(len(overflow),
			i18n.Errorf("%s, 1 parâmetro não foi importado da autenticação %s: o bloco passa de %d parâmetros.",
				where, authType, collection.MaxAuthParams),
			i18n.Errorf("%s, %d parâmetros não foram importados da autenticação %s: o bloco passa de %d parâmetros.",
				where, len(overflow), authType, collection.MaxAuthParams)))
	}
	return out
}

// isJSONString diz se o valor JSON cru é um texto — e não null nem ausente,
// que no Postman querem dizer "use o padrão".
func isJSONString(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && raw[0] == '"'
}

// pmAuthOut é o bloco de auth na forma v2.1, como o aplicativo do Postman
// escreve.
type pmAuthOut struct {
	Type  string
	Attrs []pmAttrOut
}

// pmAttrOut é um atributo escrito: chave, valor no tipo certo e a anotação de
// tipo, que no Postman é derivada do valor.
type pmAttrOut struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
	Type  string          `json:"type"`
}

// MarshalJSON escreve {"type": T, T: [...]}; noauth vai sem lista.
func (a pmAuthOut) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	authType, err := json.Marshal(a.Type)
	if err != nil {
		return nil, err
	}
	b.WriteString(`{"type":`)
	b.Write(authType)
	if a.Type != postmanNoAuth {
		attrs := a.Attrs
		if attrs == nil {
			attrs = []pmAttrOut{}
		}
		list, err := marshalNoEscape(attrs)
		if err != nil {
			return nil, err
		}
		b.WriteString(",")
		b.Write(authType)
		b.WriteString(":")
		b.Write(list)
	}
	b.WriteString("}")
	return b.Bytes(), nil
}

// authToPostman traduz a auth para o bloco do Postman. Devolve nil para
// inherit — no Postman, herdar é não ter bloco — e, se skipNone, também para
// none: a coleção não tem de quem herdar, e não ter bloco já é não ter auth.
func authToPostman(a collection.Auth, skipNone bool) *pmAuthOut {
	switch a.Type {
	case "", collection.AuthInherit:
		return nil
	case collection.AuthNone:
		if skipNone {
			return nil
		}
		return &pmAuthOut{Type: postmanNoAuth}
	}
	out := &pmAuthOut{Type: a.Type}
	seen := map[string]bool{}
	for _, spec := range authAttrs[a.Type] {
		seen[spec.key] = true
		val := a.Param(spec.key)
		if val == "" {
			continue
		}
		if preserveEmptyPrefix(a.Type, spec.key) && strings.TrimSpace(val) == "" {
			// O prefixo só de espaços é o "sem prefixo" guardado na leitura.
			val = ""
		}
		out.Attrs = append(out.Attrs, attrOut(spec.key, val, spec.kind))
	}
	// O resto: atributos que esta versão não conhece e só carrega de um lado
	// para o outro. Sobras de outro tipo de auth ficam de fora.
	for _, key := range a.ParamKeys() {
		if seen[key] || knownByOtherType(a.Type, key) || authState[a.Type][key] {
			continue
		}
		kind := attrString
		if val := a.Param(key); val == "true" || val == "false" {
			kind = attrBool
		}
		out.Attrs = append(out.Attrs, attrOut(key, a.Param(key), kind))
	}
	return out
}

// attrOut monta um atributo com o valor no tipo que o Postman espera.
func attrOut(key, val string, kind attrKind) pmAttrOut {
	switch kind {
	case attrBool:
		if val == "true" || val == "false" {
			return pmAttrOut{Key: key, Value: json.RawMessage(val), Type: "boolean"}
		}
	case attrNumber:
		if _, err := strconv.ParseFloat(val, 64); err == nil && json.Valid([]byte(val)) {
			return pmAttrOut{Key: key, Value: json.RawMessage(val), Type: "number"}
		}
	case attrAny:
		if t := strings.TrimSpace(val); (strings.HasPrefix(t, "[") || strings.HasPrefix(t, "{")) && json.Valid([]byte(t)) {
			return pmAttrOut{Key: key, Value: json.RawMessage(compactJSON([]byte(t))), Type: "any"}
		}
	}
	text, _ := marshalNoEscape(val)
	return pmAttrOut{Key: key, Value: text, Type: "string"}
}

// AuthToJSON escreve a autenticação no formato do Postman v2.1 — o de
// pm.request.auth e de um bloco auth de coleção. Inherit vira null, que é como
// o Postman diz "herde": quem recebe não tem bloco nenhum.
func AuthToJSON(a collection.Auth) ([]byte, error) {
	out := authToPostman(a, false)
	if out == nil {
		return []byte("null"), nil
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, i18n.Errorf("escrever a autenticação: %w", err)
	}
	return b, nil
}

// AuthFromJSON lê um bloco de autenticação do Postman, nas formas v2.0 e v2.1.
// null, vazio e bloco sem type são inherit. O erro é só para o que não é JSON
// ou não é objeto; tipo desconhecido vira none com aviso.
func AuthFromJSON(raw []byte) (collection.Auth, []portable.Warning, error) {
	w := warnings{root: i18n.New("Na requisição")}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return collection.Auth{Type: collection.AuthInherit}, w.result(), nil
	}
	if err := checkShape(raw); err != nil {
		return collection.Auth{}, nil, i18n.Errorf("ler a autenticação: %w", err)
	}
	var a pmAuth
	if err := a.UnmarshalJSON(raw); err != nil {
		return collection.Auth{}, nil, i18n.Errorf("ler a autenticação: %w", err)
	}
	return authFromPostman(&a, collection.AuthInherit, "", &w), w.result(), nil
}

// marshalNoEscape escreve JSON sem trocar <, > e & por < e afins:
// scripts e corpos estão cheios deles, e o arquivo é lido por gente.
func marshalNoEscape(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}
