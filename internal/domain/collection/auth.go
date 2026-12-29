package collection

import (
	"maps"
	"slices"
	"strings"
	"unicode"
)

const (
	AuthNone    = "none"
	AuthBearer  = "bearer"
	AuthBasic   = "basic"
	AuthAPIKey  = "apikey"
	AuthInherit = "inherit"
)

// Nomes seguem o formato de coleção do Postman para importar/exportar sem
// tradução; parâmetros são lidos via Auth.Param.
const (
	AuthDigest   = "digest"
	AuthOAuth1   = "oauth1"
	AuthOAuth2   = "oauth2"
	AuthAWSv4    = "awsv4"
	AuthHawk     = "hawk"
	AuthNTLM     = "ntlm"
	AuthJWT      = "jwt"
	AuthEdgeGrid = "edgegrid"
	AuthASAP     = "asap"
)

// Auth descreve a autenticação de uma requisição, de uma pasta ou de uma
// coleção.
type Auth struct {
	Type     string `json:"type"`
	Token    string `json:"token,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Key      string `json:"key,omitempty"`
	APIValue string `json:"apiValue,omitempty"`
	// In indica onde enviar a api key: header | query.
	In string `json:"in,omitempty"`
	// Params guarda os parâmetros dos tipos além de bearer/basic/apikey com as
	// chaves do Postman (valores não-texto viram JSON compacto). Use Param e
	// SetParam: copiar Auth por valor compartilha o mapa subjacente.
	Params map[string]string `json:"params,omitempty"`
}

// MaxAuthParams limita as chaves em Params para que as cópias em SetParam
// continuem baratas mesmo em arquivos importados anômalos.
const MaxAuthParams = 256

// legacyKeys lista em ordem alfabética os parâmetros armazenados nos campos
// legados de Auth (deve espelhar legacyField).
var legacyKeys = [...]string{"in", "key", "password", "token", "username", "value"}

// legacyField devolve o campo que atende pelo nome de parâmetro, ou nil quando
// o parâmetro mora em Params.
func (a *Auth) legacyField(key string) *string {
	switch key {
	case "token":
		return &a.Token
	case "username":
		return &a.Username
	case "password":
		return &a.Password
	case "key":
		return &a.Key
	case "value":
		return &a.APIValue
	case "in":
		return &a.In
	}
	return nil
}

// Param lê um parâmetro pelo nome do Postman. Para os seis nomes em
// legacyKeys, lê apenas o campo legado e ignora eventuais cópias perdidas
// em Params para não enviar credenciais invisíveis na UI.
func (a Auth) Param(key string) string {
	if field := a.legacyField(key); field != nil {
		return *field
	}
	if key == "" {
		return ""
	}
	return a.Params[key]
}

// ParamOr é Param com um padrão para quando o parâmetro está vazio.
func (a Auth) ParamOr(key, fallback string) string {
	if val := a.Param(key); val != "" {
		return val
	}
	return fallback
}

// SetParam grava um parâmetro (valor vazio apaga de Params) usando cópia do
// mapa para não mutar Auth salvo quando a cópia em execução é resolvida.
// Chaves novas além de MaxAuthParams são ignoradas.
func (a *Auth) SetParam(key, value string) {
	if field := a.legacyField(key); field != nil {
		*field = value
		// A cópia perdida em Params sai junto, para o que foi apagado aqui não
		// reaparecer quando alguém ler o mapa direto.
		a.deleteParam(key)
		return
	}
	if key == "" {
		return
	}
	if value == "" {
		a.deleteParam(key)
		return
	}
	current, exists := a.Params[key]
	if exists && current == value {
		return
	}
	if !exists && len(a.Params) >= MaxAuthParams {
		return
	}
	params := make(map[string]string, len(a.Params)+1)
	maps.Copy(params, a.Params)
	params[key] = value
	a.Params = params
}

// deleteParam tira a chave de Params, também por cópia, e deixa o mapa nulo
// quando ele esvazia: assim um Auth que voltou a não ter parâmetros fica igual
// a um que nunca teve.
func (a *Auth) deleteParam(key string) {
	if _, exists := a.Params[key]; !exists {
		return
	}
	if len(a.Params) == 1 {
		a.Params = nil
		return
	}
	params := maps.Clone(a.Params)
	delete(params, key)
	a.Params = params
}

// ParamKeys lista, em ordem alfabética, as chaves com valor — as seis antigas
// inclusive. Serve a quem exporta e a quem precisa percorrer tudo.
//
// Não olha para Type: um token que sobrou de quando a requisição era bearer
// aparece também depois de ela virar basic, porque trocar de tipo não apaga o
// que estava preenchido. Quem exporta ou assina escolhe, da lista, o que é do
// tipo em vigor.
func (a Auth) ParamKeys() []string {
	keys := make([]string, 0, len(legacyKeys)+len(a.Params))
	for _, key := range legacyKeys {
		if a.Param(key) != "" {
			keys = append(keys, key)
		}
	}
	for key, val := range a.Params {
		// As seis antigas já foram vistas pelo campo delas; o que estiver em
		// Params com um desses nomes é a cópia perdida que Param não lê.
		if key == "" || val == "" || a.legacyField(key) != nil {
			continue
		}
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// secretParams são os nomes de parâmetro que carregam credencial, na
// forma em que AuthParamSecret compara: só letras e dígitos, em minúsculas.
var secretParams = map[string]bool{
	"password":       true,
	"token":          true,
	"tokensecret":    true,
	"consumersecret": true,
	"clientsecret":   true,
	"accesstoken":    true,
	"refreshtoken":   true,
	"idtoken":        true,
	"secretkey":      true,
	"sessiontoken":   true,
	"authkey":        true,
	"secret":         true,
	"privatekey":     true,
	"value":          true,
	"codeverifier":   true,
	"clienttoken":    true,
	"passphrase":     true,
	// apiValue não é nome de parâmetro: é como o valor da api key se chama no
	// JSON do Auth. Está aqui para quem perguntar pelo nome do campo, em vez de
	// pelo do parâmetro (value), não receber um "pode mostrar" por engano.
	"apivalue": true,
}

// secretSubstrings denunciam uma credencial em qualquer ponto do nome.
var secretSubstrings = [...]string{"secret", "password", "passphrase", "privatekey"}

// AuthParamSecret indica se o parâmetro carrega credencial (mascarado na UI e
// omitido no MCP). Normaliza para letras e dígitos em minúsculas para pegar
// variações como access_token / Access-Token / accessToken.
func AuthParamSecret(key string) bool {
	normalized := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, key)
	if secretParams[normalized] {
		return true
	}
	for _, sub := range secretSubstrings {
		if strings.Contains(normalized, sub) {
			return true
		}
	}
	return false
}
