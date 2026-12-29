package auth

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"net/url"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// As mensagens de erro deste arquivo são texto fixo, e os erros da biblioteca
// padrão não são repassados: a entrada é uma chave privada, e nada dela pode
// acabar numa mensagem.

var errEncryptedKey = i18n.New("está cifrada, o que não é suportado; decifre com `openssl pkey`")

// parsePrivateKey lê a primeira chave privada de um PEM: PKCS#1 ("RSA PRIVATE
// KEY"), SEC1 ("EC PRIVATE KEY") ou PKCS#8 ("PRIVATE KEY") — um superconjunto
// do que o Postman aceita, que é só PKCS#8. Blocos que não são chave (o EC
// PARAMETERS que o `openssl ecparam -genkey` escreve antes dela, um
// CERTIFICATE) são pulados. Chave cifrada é recusada dizendo o que fazer: a
// biblioteca padrão não decifra PKCS#8, e o que ela tem para PEM antigo está
// obsoleto.
func parsePrivateKey(pemBytes []byte) (crypto.Signer, error) {
	rest := pemBytes
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			return nil, i18n.New("não tem um bloco PEM de chave privada")
		}
		switch block.Type {
		case "RSA PRIVATE KEY":
			if block.Headers["Proc-Type"] != "" {
				return nil, errEncryptedKey
			}
			k, err := x509.ParsePKCS1PrivateKey(block.Bytes)
			if err != nil {
				return nil, i18n.New("não é uma chave PKCS#1 válida")
			}
			return k, nil
		case "EC PRIVATE KEY":
			if block.Headers["Proc-Type"] != "" {
				return nil, errEncryptedKey
			}
			k, err := x509.ParseECPrivateKey(block.Bytes)
			if err != nil {
				return nil, i18n.New("não é uma chave SEC1 válida")
			}
			return k, nil
		case "PRIVATE KEY":
			return parsePKCS8(block.Bytes)
		case "ENCRYPTED PRIVATE KEY":
			return nil, errEncryptedKey
		}
	}
}

// parsePKCS8 lê uma chave PKCS#8 e só devolve RSA ou EC. O parser da
// biblioteca padrão também entrega Ed25519, ML-DSA e X25519, que nenhum
// algoritmo daqui usa — e a Ed25519 nem ponteiro é: guardada num campo, sairia
// inteira num %v.
func parsePKCS8(der []byte) (crypto.Signer, error) {
	k, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, i18n.New("não é uma chave PKCS#8 válida")
	}
	switch key := k.(type) {
	case *rsa.PrivateKey:
		return key, nil
	case *ecdsa.PrivateKey:
		return key, nil
	}
	return nil, i18n.New("é de um tipo que não serve para assinar aqui; use RSA ou EC")
}

// parseKeyOrDataURI aceita, além do PEM, a forma em que as chaves do ASAP
// costumam ser distribuídas: `data:application/pkcs8;kid=<kid>;base64,<DER>`.
// kid volta vazio quando a entrada é PEM ou a URI não o traz.
func parseKeyOrDataURI(v string) (key crypto.Signer, kid string, err error) {
	v = strings.TrimSpace(v)
	rest, isURI := strings.CutPrefix(v, "data:")
	if !isURI {
		key, err = parsePrivateKey([]byte(v))
		return key, "", err
	}
	meta, data, ok := strings.Cut(rest, ",")
	if !ok {
		return nil, "", i18n.New("não é uma data URI válida")
	}
	parts := strings.Split(meta, ";")
	if !strings.EqualFold(parts[0], "application/pkcs8") || !strings.EqualFold(parts[len(parts)-1], "base64") {
		return nil, "", i18n.New("tem de ser uma data URI application/pkcs8 em base64")
	}
	for _, p := range parts[1:] {
		if name, value, has := strings.Cut(p, "="); has && strings.EqualFold(name, "kid") {
			if kid, err = url.PathUnescape(value); err != nil {
				return nil, "", i18n.New("traz um kid mal codificado")
			}
		}
	}
	der, ok := fromBase64(data)
	if !ok {
		return nil, "", i18n.New("não é base64 válido")
	}
	key, err = parsePKCS8(der)
	return key, kid, err
}

// fromBase64 aceita os dois alfabetos (comum e url-safe), com ou sem padding e
// com quebras de linha no meio.
func fromBase64(s string) ([]byte, bool) {
	s = strings.Join(strings.Fields(s), "")
	s = strings.TrimRight(s, "=")
	s = strings.NewReplacer("-", "+", "_", "/").Replace(s)
	b, err := base64.RawStdEncoding.DecodeString(s)
	return b, err == nil
}

// checkKey diz, com texto fixo, por que a chave não serve ao algoritmo;
// nil quando serve. É conferido ao configurar para que a curva errada
// apareça ali, e não como uma falha obscura ao assinar.
func checkKey(a jwtAlg, alg string, key crypto.Signer) error {
	switch a.family {
	case "RS", "PS":
		k, ok := key.(*rsa.PrivateKey)
		if !ok {
			return i18n.Errorf("tem de ser RSA para o algoritmo %s", alg)
		}
		// O Go recusa assinar com RSA de menos de 1024 bits.
		if k.N.BitLen() < 1024 {
			return i18n.New("é uma chave RSA de menos de 1024 bits, fraca demais para assinar")
		}
	case "ES":
		k, ok := key.(*ecdsa.PrivateKey)
		if !ok {
			return i18n.Errorf("tem de ser EC para o algoritmo %s", alg)
		}
		if k.Curve != a.curve {
			return i18n.Errorf("tem de ser da curva %s para o algoritmo %s", a.curve.Params().Name, alg)
		}
	}
	return nil
}
