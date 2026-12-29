package mcp

import (
	"strings"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/redact"
)

// A autenticação na visão do agente.
//
// Cada tipo tem duas listas fechadas: o que identifica sem autenticar — o
// usuário, a região, o algoritmo, as URLs do provedor — e volta em claro, e o
// que é segredo, que volta só como a {{referência}} de onde vem, ou como •••
// quando foi escrito à mão. O que não está em lista nenhuma não sai: um tipo
// novo, ou um parâmetro que esta versão não conhece, aparece só pelo tipo até
// alguém decidir o que dele pode ser visto. Params nunca é copiado em bloco.

// authVisibleParams são, por tipo, os parâmetros que podem voltar em claro, e
// authSecretParams, os de credencial: as listas de internal/domain/redact, as mesmas da
// ocultação por valor. Deles o agente sabe só que estão preenchidos e, quando
// é o caso, de qual variável vêm.
var (
	authVisibleParams = redact.AuthVisibleParams()
	authSecretParams  = redact.AuthSecretParams()
)

// authView é a autenticação sem a credencial: o tipo, e o suficiente para o
// agente saber o que está em vigor.
type authView struct {
	Type string `json:"type"`
	// Username aparece nos tipos que autenticam por usuário e senha (basic,
	// digest, ntlm): identifica sem abrir a porta, e é o que distingue duas
	// requisições que autenticam com contas diferentes.
	Username string `json:"username,omitempty"`
	// Key é o nome do header ou parâmetro de uma api key, nunca o valor; In
	// diz onde ele vai.
	Key string `json:"key,omitempty"`
	In  string `json:"in,omitempty"`
	// Credential mostra a referência quando ela é uma {{variável}}, e •••
	// quando o valor foi escrito literalmente. Só nos três tipos de sempre
	// (bearer, basic, apikey); nos outros, os segredos vão em Secrets.
	Credential string `json:"credential,omitempty"`
	// Params são os identificadores do tipo que estão preenchidos.
	Params map[string]string `json:"params,omitempty"`
	// Secrets são os parâmetros de credencial preenchidos, com a referência
	// ou •••, como Credential.
	Secrets map[string]string `json:"secrets,omitempty"`
}

// redactAuth monta a visão pela lista fechada do tipo. Tipo desconhecido,
// none e inherit saem só com o tipo: nada de Username ou Key em claro só
// porque o campo existe na estrutura.
func redactAuth(a collection.Auth) authView {
	v := authView{Type: a.Type}
	visible, known := authVisibleParams[a.Type]
	if !known {
		return v
	}
	for _, key := range visible {
		val := a.Param(key)
		// A dupla conferência é de propósito: se alguém um dia puser na lista
		// de visíveis um nome que collection.AuthParamSecret considera segredo, ele
		// continua oculto.
		if val == "" || collection.AuthParamSecret(key) {
			continue
		}
		if strings.HasSuffix(strings.ToLower(key), "url") || strings.HasSuffix(key, "_uri") {
			val = redactURL(val)
		}
		switch {
		case key == "username" && (a.Type == collection.AuthBasic || a.Type == collection.AuthDigest || a.Type == collection.AuthNTLM):
			v.Username = val
		case key == "key" && a.Type == collection.AuthAPIKey:
			v.Key = val
		case key == "in" && a.Type == collection.AuthAPIKey:
			v.In = val
		default:
			if v.Params == nil {
				v.Params = map[string]string{}
			}
			v.Params[key] = val
		}
	}
	for _, key := range authSecretParams[a.Type] {
		val := a.Param(key)
		if val == "" {
			continue
		}
		switch a.Type {
		case collection.AuthBearer, collection.AuthBasic, collection.AuthAPIKey:
			v.Credential = redactValue(val)
		default:
			if v.Secrets == nil {
				v.Secrets = map[string]string{}
			}
			v.Secrets[key] = redactValue(val)
		}
	}
	return v
}

// authSecrets devolve os valores de credencial de uma autenticação, de
// qualquer tipo, para a ocultação por valor (redact.AuthSecrets).
func authSecrets(a collection.Auth) []string { return redact.AuthSecrets(a) }
