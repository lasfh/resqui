package auth

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"hash"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// hawkParams é o que entra num Authorization: Hawk.
type hawkParams struct {
	ID        string
	Key       string
	Algorithm string // sha256 (padrão) ou sha1
	Method    string
	URL       *url.URL
	Timestamp int64 // segundos
	Nonce     string
	Ext       string
	App       string
	Dlg       string
	// Hash é o hash do corpo já calculado (hawkPayloadHash); vazio deixa o
	// corpo fora da assinatura.
	Hash string
}

func hawkHash(alg string) (func() hash.Hash, bool) {
	switch strings.ToLower(alg) {
	case "", "sha256":
		return sha256.New, true
	case "sha1":
		return sha1.New, true
	}
	return nil, false
}

// hawkPayloadHash é o hash do corpo: "hawk.1.payload\n" + tipo + "\n" + corpo
// + "\n". O tipo é o Content-Type sem parâmetros e em minúsculas — errar isso
// (deixar o `; charset=utf-8`) é o defeito clássico.
func hawkPayloadHash(alg, contentType string, writeBody func(hash.Hash) error) (string, error) {
	newHash, ok := hawkHash(alg)
	if !ok {
		return "", i18n.Errorf("hawk: algoritmo não suportado")
	}
	mediaType, _, _ := strings.Cut(contentType, ";")
	h := newHash()
	h.Write([]byte("hawk.1.payload\n" + strings.ToLower(strings.TrimSpace(mediaType)) + "\n"))
	if err := writeBody(h); err != nil {
		return "", err
	}
	h.Write([]byte("\n"))
	return base64.StdEncoding.EncodeToString(h.Sum(nil)), nil
}

// hawkPort devolve a porta explícita ou a padrão do esquema. Ela sai da URL
// (ou do Host, se o usuário o sobrescreveu), nunca do socket.
func hawkPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "http" || u.Scheme == "ws" {
		return "80"
	}
	return "443"
}

// hawkNormalized é a string normalizada do tipo "header". Cada linha termina
// em \n, a última inclusive.
func hawkNormalized(p hawkParams) string {
	resource := p.URL.EscapedPath()
	if resource == "" {
		resource = "/"
	}
	if p.URL.RawQuery != "" {
		resource += "?" + p.URL.RawQuery
	}
	var b strings.Builder
	b.WriteString("hawk.1.header\n")
	b.WriteString(strconv.FormatInt(p.Timestamp, 10) + "\n")
	b.WriteString(p.Nonce + "\n")
	b.WriteString(strings.ToUpper(p.Method) + "\n")
	b.WriteString(resource + "\n")
	b.WriteString(strings.ToLower(p.URL.Hostname()) + "\n")
	b.WriteString(hawkPort(p.URL) + "\n")
	b.WriteString(p.Hash + "\n")
	// Na string normalizada o ext escapa \ e quebra de linha (senão um ext com
	// \n forjaria as linhas app/dlg). A biblioteca que o Postman usa escapa só
	// a primeira ocorrência de cada; aqui são todas.
	b.WriteString(strings.NewReplacer(`\`, `\\`, "\n", `\n`).Replace(p.Ext) + "\n")
	if p.App != "" {
		b.WriteString(p.App + "\n" + p.Dlg + "\n")
	}
	return b.String()
}

// hawkMAC é o base64 do HMAC da string normalizada. A chave é o texto de
// authKey em bytes, sem decodificar nada.
func hawkMAC(p hawkParams) (string, error) {
	newHash, ok := hawkHash(p.Algorithm)
	if !ok {
		return "", i18n.Errorf("hawk: algoritmo não suportado")
	}
	m := hmac.New(newHash, []byte(p.Key))
	m.Write([]byte(hawkNormalized(p)))
	return base64.StdEncoding.EncodeToString(m.Sum(nil)), nil
}

// hawkAuthorization monta o header, na ordem fixa id, ts, nonce, [hash],
// [ext], mac, [app, [dlg]].
func hawkAuthorization(p hawkParams) (string, error) {
	mac, err := hawkMAC(p)
	if err != nil {
		return "", err
	}
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	h := fmt.Sprintf(`Hawk id="%s", ts="%d", nonce="%s"`, esc.Replace(p.ID), p.Timestamp, esc.Replace(p.Nonce))
	if p.Hash != "" {
		h += `, hash="` + p.Hash + `"`
	}
	if p.Ext != "" {
		h += `, ext="` + esc.Replace(p.Ext) + `"`
	}
	h += `, mac="` + mac + `"`
	if p.App != "" {
		h += `, app="` + esc.Replace(p.App) + `"`
		if p.Dlg != "" {
			h += `, dlg="` + esc.Replace(p.Dlg) + `"`
		}
	}
	return h, nil
}

// hawk é o esquema Hawk.
type hawk struct {
	id        string
	key       Secret
	algorithm string
	ext       string
	app       string
	dlg       string
	// timestamp e nonce fixos são raros (reproduzir uma requisição); vazios,
	// saem do relógio e do gerador.
	timestamp int64
	nonce     string
	// withPayload assina o corpo (campo hash).
	withPayload bool
	opts        Options
}

func newHawk(r *reader, opts Options) *hawk {
	h := &hawk{
		id: r.require("authId"), key: r.requireSecret("authKey"),
		algorithm: r.oneOf("algorithm", "sha256", "sha256", "sha1"),
		ext:       r.raw("extraData"), app: r.text("app"), dlg: r.text("delegation"),
		timestamp: r.integer("timestamp", 0), nonce: r.text("nonce"),
		withPayload: r.boolean("includePayloadHash"), opts: opts,
	}
	// A descrição do schema v2.0 do Postman chama o atributo de appId.
	if h.app == "" {
		h.app = r.text("appId")
	}
	// Um ext com quebra de linha até teria como entrar na string normalizada,
	// mas não cabe num header.
	r.headerSafe("authId", "extraData", "app", "appId", "delegation", "nonce")
	return h
}

func (h *hawk) sign(req *http.Request) error {
	p := hawkParams{
		ID: h.id, Key: h.key.Reveal(), Algorithm: h.algorithm, Method: req.Method, URL: signedURL(req),
		Timestamp: h.timestamp, Nonce: h.nonce, Ext: h.ext, App: h.app, Dlg: h.dlg,
	}
	if p.Timestamp == 0 {
		p.Timestamp = h.opts.now().Unix()
	}
	if p.Nonce == "" {
		// Seis caracteres alfanuméricos, como o Postman gera.
		p.Nonce = h.opts.nonce(func() string { return randomText(6) })
	}
	if h.withPayload {
		var err error
		p.Hash, err = hawkPayloadHash(h.algorithm, req.Header.Get("Content-Type"),
			func(digest hash.Hash) error { return hashBody(req, digest) })
		if err != nil {
			return err
		}
	}
	value, err := hawkAuthorization(p)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", value)
	return nil
}
