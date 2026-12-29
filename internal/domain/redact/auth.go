package redact

import (
	"maps"
	"slices"

	"github.com/lasfh/resqui/internal/domain/collection"
)

// visibleAuthParams lista, por tipo de autenticação, os parâmetros não secretos
// (mesmos nomes do Postman usados por Auth.Param). Tipos ou parâmetros fora
// das listas são tratados como segredo por padrão.
// nonce, state, payload JWT e listas extras de OAuth 2.0 ficam de fora por prudência.
var visibleAuthParams = map[string][]string{
	collection.AuthBasic:  {"username"},
	collection.AuthBearer: nil,
	collection.AuthAPIKey: {"key", "in"},
	collection.AuthDigest: {"username", "realm", "algorithm", "qop", "opaque", "disableRetryRequest"},
	collection.AuthOAuth1: {"consumerKey", "signatureMethod", "callback", "version", "realm",
		"addParamsToHeader", "includeBodyHash", "addEmptyParamsToSign", "disableHeaderEncoding"},
	collection.AuthOAuth2: {"grant_type", "authUrl", "accessTokenUrl", "refreshTokenUrl", "clientId",
		"scope", "redirect_uri", "client_authentication", "username", "challengeAlgorithm",
		"tokenName", "addTokenTo", "headerPrefix", "tokenType", "useBrowser", "audience", "resource"},
	collection.AuthAWSv4:    {"accessKey", "service", "region", "addAuthDataToQuery"},
	collection.AuthHawk:     {"authId", "algorithm", "user", "app", "delegation", "includePayloadHash"},
	collection.AuthNTLM:     {"username", "domain", "workstation", "disableRetryRequest"},
	collection.AuthJWT:      {"algorithm", "addTokenTo", "headerPrefix", "queryParamKey"},
	collection.AuthEdgeGrid: {"baseURL", "headersToSign", "maxBodySize"},
	collection.AuthASAP:     {"alg", "kid", "iss", "aud", "sub", "exp"},
}

// secretAuthParams lista os parâmetros de credencial por tipo. No EdgeGrid, os
// dois tokens entram por prudência.
var secretAuthParams = map[string][]string{
	collection.AuthBasic:    {"password"},
	collection.AuthBearer:   {"token"},
	collection.AuthAPIKey:   {"value"},
	collection.AuthDigest:   {"password"},
	collection.AuthOAuth1:   {"consumerSecret", "token", "tokenSecret", "privateKey"},
	collection.AuthOAuth2:   {"clientSecret", "password", "accessToken", "refreshToken", "code_verifier"},
	collection.AuthAWSv4:    {"secretKey", "sessionToken"},
	collection.AuthHawk:     {"authKey"},
	collection.AuthNTLM:     {"password"},
	collection.AuthJWT:      {"secret", "privateKey"},
	collection.AuthEdgeGrid: {"clientSecret", "clientToken", "accessToken"},
	collection.AuthASAP:     {"privateKey"},
}

// AuthVisibleParams devolve cópia dos parâmetros não secretos por tipo.
// Tipo ausente do mapa é desconhecido e nada dele é exposto.
func AuthVisibleParams() map[string][]string { return cloneMap(visibleAuthParams) }

// AuthSecretParams devolve cópia dos parâmetros de credencial por tipo.
func AuthSecretParams() map[string][]string { return cloneMap(secretAuthParams) }

func cloneMap(m map[string][]string) map[string][]string {
	out := maps.Clone(m)
	for k, v := range out {
		out[k] = slices.Clone(v)
	}
	return out
}

// AuthSecrets devolve os valores secretos de a, incluindo parâmetros sobrados
// de outro tipo (collection.AuthParamSecret). Para tipo desconhecido, inclui tudo.
func AuthSecrets(a collection.Auth) []string {
	var out []string
	_, known := visibleAuthParams[a.Type]
	for _, key := range a.ParamKeys() {
		if !known || collection.AuthParamSecret(key) {
			out = append(out, a.Param(key))
		}
	}
	for _, key := range secretAuthParams[a.Type] {
		out = append(out, a.Param(key))
	}
	return out
}
