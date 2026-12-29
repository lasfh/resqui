package httpclient

import (
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/lasfh/resqui/internal/domain/shared"
)

// defaultUserAgent guarda o User-Agent que o runner põe quando a pessoa não
// escreveu um. Atômico porque é definido na subida e lido por toda execução,
// e um teste que o troque não pode criar corrida com as que estão no ar.
var defaultUserAgent atomic.Pointer[string]

// SetUserAgent define o User-Agent padrão das requisições. Quem sabe a versão
// é o binário (cmd/resqui, via -ldflags): ele chama isto na subida para que o
// servidor e o indicador mostrem a mesma versão. Vazio volta ao padrão.
func SetUserAgent(value string) {
	if strings.TrimSpace(value) == "" {
		defaultUserAgent.Store(nil)
		return
	}
	defaultUserAgent.Store(&value)
}

// UserAgent devolve o User-Agent padrão das requisições: o que SetUserAgent
// definiu ou, sem isso, "resqui" sem versão — a de um binário montado sem o
// Makefile não é conhecida, e inventar uma seria mentir.
func UserAgent() string {
	if v := defaultUserAgent.Load(); v != nil {
		return *v
	}
	return "resqui"
}

// Header é uma linha de header como vai para a rede. Uma lista delas, e não um
// http.Header, porque a lista guarda a ordem e as linhas repetidas — duas
// coisas que um mapa perde e que o código gerado a partir do retrato precisa
// repetir.
type Header struct {
	Name  string
	Value string
}

// headerList é a lista ordenada dos headers de uma execução. Os nomes são
// comparados sem diferenciar maiúsculas, como no HTTP.
type headerList []Header

// get devolve o valor da primeira linha com o nome.
func (l headerList) get(name string) (string, bool) {
	for _, h := range l {
		if strings.EqualFold(h.Name, name) {
			return h.Value, true
		}
	}
	return "", false
}

// values devolve o valor de todas as linhas com o nome, na ordem.
func (l headerList) values(name string) []string {
	var out []string
	for _, h := range l {
		if strings.EqualFold(h.Name, name) {
			out = append(out, h.Value)
		}
	}
	return out
}

// del tira todas as linhas com o nome.
func (l *headerList) del(name string) {
	out := (*l)[:0]
	for _, h := range *l {
		if !strings.EqualFold(h.Name, name) {
			out = append(out, h)
		}
	}
	*l = out
}

// set deixa uma linha só com o nome, no lugar da primeira que existia (ou no
// fim): é a troca de um valor, e não uma linha nova que mudaria a ordem.
func (l *headerList) set(name, value string) {
	out := (*l)[:0]
	placed := false
	for _, h := range *l {
		if !strings.EqualFold(h.Name, name) {
			out = append(out, h)
			continue
		}
		if !placed {
			out = append(out, Header{Name: h.Name, Value: value})
			placed = true
		}
	}
	if !placed {
		out = append(out, Header{Name: name, Value: value})
	}
	*l = out
}

// toHTTP converte a lista no http.Header da requisição, com todas as linhas
// repetidas. Host fica de fora: o net/http não lê esse header do mapa, e quem
// monta a requisição o leva para req.Host.
func (l headerList) toHTTP() http.Header {
	h := make(http.Header, len(l))
	for _, line := range l {
		if strings.EqualFold(line.Name, "Host") {
			continue
		}
		h.Add(line.Name, line.Value)
	}
	return h
}

// clone devolve uma cópia que pode ser alterada sem mexer na original.
func (l headerList) clone() []Header {
	return append([]Header(nil), l...)
}

// headersFromSpec monta os headers: heranças primeiro, os da própria
// requisição por cima, depois o Content-Type do corpo, cookies e o que faltar
// de padrão. A autenticação não entra aqui: quem a aplica é o transporte (ver
// auth.go).
//
// Dentro de um mesmo nível todas as linhas vão, inclusive as repetidas — duas
// linhas `X-Dup` escritas na requisição são duas linhas na rede, como no
// Postman. Entre níveis vence o mais interno: um nome escrito na requisição
// tira as linhas daquele nome herdadas da pasta e da coleção.
func headersFromSpec(spec Spec, e expander, contentType string) headerList {
	out, _ := completeHeaders(writtenHeaders(spec, e), spec, e, contentType)
	return out
}

// completeHeaders acrescenta aos headers escritos (já resolvidos) o que o
// runner põe: Content-Type do corpo, cookies e User-Agent. Fica separado de
// writtenHeaders para que quem já resolveu os escritos — o build, que
// precisa deles antes do corpo — não os resolva de novo.
//
// posAuth é onde os headers novos da autenticação entram no retrato: depois
// dos cookies e antes do User-Agent, o lugar em que a autenticação sempre
// esteve na ordem dos headers.
func completeHeaders(out headerList, spec Spec, e expander, contentType string) (_ headerList, posAuth int) {
	if contentType != "" {
		out.setDefault("Content-Type", contentType)
	}
	applyCookies(&out, e.expandKV(spec.Cookies))
	posAuth = len(out)
	out.setDefault("User-Agent", UserAgent())
	return out, posAuth
}

// setDefault põe o valor padrão de um header que a pessoa não escreveu. Uma linha
// escrita em branco — o caso comum é uma {{variável}} que resolveu para vazio
// — conta como não escrita e recebe o padrão no lugar dela: mandar um
// Content-Type vazio faria o servidor recusar o corpo, e um User-Agent vazio
// some da rede (o net/http não escreve o header vazio). Era o que o
// http.Header de antes fazia, ao tratar "" como ausente.
func (l *headerList) setDefault(name, value string) {
	for _, v := range l.values(name) {
		if strings.TrimSpace(v) != "" {
			return
		}
	}
	l.set(name, value)
}

// written diz se há uma linha com o nome e valor que não está em branco. É o
// critério de setDefault, para quem precisa saber o que a pessoa escreveu.
func (l headerList) written(name string) (string, bool) {
	for _, v := range l.values(name) {
		if strings.TrimSpace(v) != "" {
			return v, true
		}
	}
	return "", false
}

// writtenHeaders são os headers que a pessoa escreveu, já resolvidos e
// com a regra dos níveis aplicada — o que decide se o corpo raw JSON perde os
// comentários, antes de o Content-Type padrão do corpo entrar.
func writtenHeaders(spec Spec, e expander) headerList {
	levels := spec.InheritedHeaderLevels
	if levels == nil {
		// Na lista plana não há como saber onde um nível termina, e cada linha
		// vale como um nível: a de dentro troca a de fora, como sempre foi.
		for _, kv := range spec.InheritedHeaders {
			levels = append(levels, []shared.KeyValue{kv})
		}
	}
	levels = append(levels[:len(levels):len(levels)], spec.Headers)

	var out headerList
	for _, level := range levels {
		lines := e.expandKV(level)
		for _, kv := range lines {
			out.del(strings.TrimSpace(kv.Key))
		}
		for _, kv := range lines {
			out = append(out, Header{Name: strings.TrimSpace(kv.Key), Value: kv.Value})
		}
	}
	return out
}

// supportedEncodings são as que o runner sabe desfazer numa resposta.
// br e zstd ficam de fora porque não há decodificador deles na biblioteca
// padrão; anunciá-los seria pedir uma resposta que a tela mostraria como lixo.
const supportedEncodings = "gzip, deflate"

// filterAcceptEncoding tira de um Accept-Encoding escrito à mão o que o
// runner não sabe descomprimir. Coleções copiadas do navegador trazem
// `gzip, deflate, br`: com o br anunciado, um servidor que o prefira responde
// em brotli, e a resposta chegaria ilegível. Sem ele, o mesmo servidor cai
// para o gzip, que é decodificado.
func filterAcceptEncoding(value string) string {
	var keep []string
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		name, _, _ := strings.Cut(item, ";")
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "", "br", "zstd":
			continue
		}
		keep = append(keep, item)
	}
	return strings.Join(keep, ", ")
}
