package auth

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"maps"
	"strconv"
	"strings"
	"uuid"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Params são os parâmetros de um esquema, com os nomes de atributo que o
// Postman usa (accessKey, consumerSecret, addTokenTo...) e valores em texto,
// já com as variáveis resolvidas. Um mapa, e não um struct por tipo, porque é
// assim que o modelo os guarda e porque importar e exportar não podem perder a
// chave que esta versão ainda não entende.
//
// Em dois atributos — headerPrefix do oauth2 e do jwt — a chave AUSENTE e a
// chave presente com valor VAZIO dizem coisas diferentes, como no Postman:
// ausente usa o prefixo Bearer; vazia manda o token sem prefixo.
type Params map[string]string

// WithToken devolve uma cópia dos parâmetros com o token obtido pelo
// TokenManager no lugar em que o esquema oauth2 o lê. O original não muda: ele
// costuma ser o que está salvo, e o token não tem o que fazer lá.
func (p Params) WithToken(t Token) Params {
	copy := maps.Clone(p)
	if copy == nil {
		copy = Params{}
	}
	copy["accessToken"] = t.AccessToken.Reveal()
	if t.TokenType != "" {
		copy["tokenType"] = t.TokenType
	}
	return copy
}

// reader lê os parâmetros de um esquema e junta os problemas encontrados, para
// que New devolva todos de uma vez em vez de parar no primeiro.
type reader struct {
	kind   string
	p      Params
	fields []FieldError
}

// text devolve o valor sem espaços nas pontas. É para nomes, opções e
// identificadores; credencial se lê com raw ou secret, que não mexem em nada.
func (r *reader) text(key string) string { return strings.TrimSpace(r.p[key]) }

// raw devolve o valor como veio: numa senha, o espaço faz parte.
func (r *reader) raw(key string) string { return r.p[key] }

func (r *reader) secret(key string) Secret { return NewSecret(r.p[key]) }

func (r *reader) missing(key string) {
	r.fields = append(r.fields, missingField(key))
}

// invalid registra o campo com valor que não serve. reason é o formato da
// frase, em português, que o i18n traduz: completa "campo <key> ...", e por
// isso começa pelo verbo ("não é", "tem de ser"). Os argumentos são nomes de
// opção e de algoritmo, nunca o valor que a pessoa escreveu.
func (r *reader) invalid(key, reason string, args ...any) {
	r.reject(key, i18n.Errorf(reason, args...))
}

// reject é invalid para o motivo que já chega como erro do i18n: o que
// parsePrivateKey e checkKey devolvem.
func (r *reader) reject(key string, reason error) {
	r.fields = append(r.fields, invalidField(key, reason))
}

// require é text para um campo sem o qual não há o que assinar.
func (r *reader) require(key string) string {
	v := r.text(key)
	if v == "" {
		r.missing(key)
	}
	return v
}

// requireSecret é secret para um campo obrigatório.
func (r *reader) requireSecret(key string) Secret {
	if r.p[key] == "" {
		r.missing(key)
	}
	return r.secret(key)
}

// boolean lê "true" e "false" (e as outras grafias de strconv.ParseBool).
// Vazio é falso, que é o padrão de todos os booleanos do Postman.
func (r *reader) boolean(key string) bool {
	v := r.text(key)
	if v == "" {
		return false
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		r.invalid(key, "não é true nem false")
	}
	return b
}

// integer lê um número em base 10; vazio devolve o padrão. O erro do strconv
// não é repassado porque ele cita o texto que não conseguiu ler.
func (r *reader) integer(key string, fallback int64) int64 {
	v := r.text(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		r.invalid(key, "não é um número inteiro")
		return fallback
	}
	return n
}

// oneOf lê uma opção de lista fechada, sem diferenciar maiúsculas, e devolve a
// grafia canônica. Vazio devolve o padrão.
func (r *reader) oneOf(key, fallback string, options ...string) string {
	v := r.text(key)
	if v == "" {
		return fallback
	}
	for _, op := range options {
		if strings.EqualFold(v, op) {
			return op
		}
	}
	r.invalid(key, "não reconhecido; use um de: %s", strings.Join(options, ", "))
	return fallback
}

// headerSafe confere os campos cujo valor vai, como está, para dentro de um
// header. Quebra de linha ali é o clássico do token colado com um Enter no
// fim; o net/http recusaria o envio de qualquer jeito, mas com uma mensagem
// que não diz qual campo corrigir.
func (r *reader) headerSafe(keys ...string) {
	for _, key := range keys {
		if hasControl(r.p[key]) {
			r.invalid(key, "contém quebra de linha ou caractere de controle")
		}
	}
}

func (r *reader) err() error {
	if len(r.fields) == 0 {
		return nil
	}
	return &ConfigError{Kind: r.kind, Fields: r.fields}
}

// hasControl diz se s tem byte que não pode viajar num valor de header: os de
// controle (menos a tabulação) e o DEL.
func hasControl(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < 0x20 && c != '\t') || c == 0x7f {
			return true
		}
	}
	return false
}

// stringList lê um atributo que o Postman grava ora como texto separado por
// vírgula, ora como lista JSON (que chega aqui como o JSON compacto dela).
func stringList(v string) ([]string, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, true
	}
	var items []string
	if strings.HasPrefix(v, "[") {
		if err := json.Unmarshal([]byte(v), &items); err != nil {
			return nil, false
		}
	} else {
		items = strings.Split(v, ",")
	}
	out := items[:0]
	for _, it := range items {
		if it = strings.TrimSpace(it); it != "" {
			out = append(out, it)
		}
	}
	return out, true
}

const alphanumeric = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// randomText devolve n caracteres alfanuméricos tirados de crypto/rand,
// que é o formato de nonce do Postman para OAuth 1 e Hawk. Bytes acima de 247
// são descartados para não favorecer os primeiros caracteres do alfabeto.
func randomText(n int) string {
	out := make([]byte, 0, n)
	var batch [32]byte
	for len(out) < n {
		rand.Read(batch[:]) // crypto/rand.Read não devolve erro
		for _, b := range batch {
			if b < 248 && len(out) < n {
				out = append(out, alphanumeric[int(b)%len(alphanumeric)])
			}
		}
	}
	return string(out)
}

// randomHex devolve n bytes aleatórios em hexadecimal.
func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// newUUID é o nonce do EdgeGrid e o jti do ASAP.
func newUUID() string { return uuid.NewV4().String() }
