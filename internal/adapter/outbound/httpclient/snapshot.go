package httpclient

import (
	"context"
	"net/url"
	"strings"

	"github.com/lasfh/resqui/internal/domain/collection"
)

// Resolved é o retrato da requisição pronta para sair: variáveis resolvidas,
// heranças aplicadas, autenticação virada header ou query, corpo montado. É o
// que a geração de código consome, para que o código gerado mande o que o
// Resqui mandaria sem resolver nada de novo — uma segunda resolução sortearia
// outro {{$guid}} e mostraria uma requisição que nunca existiu.
//
// Diferente do execution.ExecutedRequest, que é o retrato para a tela, aqui os
// headers vêm em ordem e com as linhas repetidas, e o corpo vem estruturado:
// campos de formulário um a um, arquivos por id e nome, a operação GraphQL já
// em JSON.
type Resolved struct {
	Method string
	// URL completa, com a query codificada como vai na linha de requisição e
	// o fragmento, se houver.
	URL string
	// Headers são as linhas na ordem em que foram escritas, com Host quando a
	// pessoa o escreveu. Ficam de fora só os que o transporte escreve sozinho:
	// Content-Length e o Accept-Encoding padrão.
	Headers []Header
	Body    ResolvedBody
	// Warnings dizem o que o retrato não conseguiu mostrar como iria na rede.
	// Hoje é um caso só: Digest sem realm e nonce pré-preenchidos e NTLM
	// precisam do desafio do servidor, e o retrato sai sem a credencial.
	Warnings []string
}

// ResolvedBody é o corpo de um Resolved.
type ResolvedBody struct {
	// Mode é um dos collection.Body*: none, raw, form, multipart, binary, graphql.
	Mode string
	// Raw é o texto que vai na rede nos modos raw (já sem os comentários que o
	// envio tira de um JSON) e graphql (o JSON da operação).
	Raw string
	// ContentType é o tipo que o corpo pede; o header que de fato foi está em
	// Headers, e um Content-Type escrito à mão vence este.
	ContentType string
	// Fields são os campos de form e multipart, na ordem, já sem os
	// desligados.
	Fields []ResolvedField
	// FileID e FileName descrevem o arquivo do modo binary.
	FileID   string
	FileName string
}

// ResolvedField é um campo de formulário resolvido.
type ResolvedField struct {
	Name  string
	Value string
	// IsFile marca o campo de arquivo (só em multipart); FileID e FileName
	// dizem qual, e Value fica vazio.
	IsFile   bool
	FileID   string
	FileName string
	// ContentType é o tipo da parte em multipart: o escrito na linha ou, num
	// arquivo sem tipo escrito, o do arquivo guardado.
	ContentType string
}

// Resolve monta a requisição sem enviá-la e devolve o retrato estruturado. É
// o mesmo build do Run e do Preview, então o resultado é o que iria pela rede.
//
// A autenticação vai aplicada — headers, query e, no OAuth 1 com os
// parâmetros no corpo, os campos oauth_* do formulário —, com os headers
// novos do esquema na posição em que a autenticação sempre entrou.
func (r *Runner) Resolve(ctx context.Context, spec Spec) (Resolved, error) {
	m, err := r.build(ctx, spec, true)
	return m.resolved, err
}

// replacedBody ajusta o retrato estruturado ao corpo que a assinatura deixou.
// Só o OAuth 1 troca o corpo, e só o de um formulário urlencoded: os campos
// são lidos de novo do texto, que já leva os oauth_* no fim.
func replacedBody(b ResolvedBody, next []byte) ResolvedBody {
	if b.Mode != collection.BodyForm {
		b.Raw = string(next)
		return b
	}
	b.Fields = nil
	for pair := range strings.SplitSeq(string(next), "&") {
		if pair == "" {
			continue
		}
		name, value, _ := strings.Cut(pair, "=")
		b.Fields = append(b.Fields, ResolvedField{Name: decodeFormField(name), Value: decodeFormField(value)})
	}
	return b
}

// decodeFormField desfaz o percent-encode de um campo de formulário. Os dois
// lados que escrevem esse corpo (o runner e o esquema) codificam o espaço como
// %20 e o `+` como %2B, então não há `+` a ler como espaço; um escape
// inválido fica como está.
func decodeFormField(s string) string {
	if d, err := url.PathUnescape(s); err == nil {
		return d
	}
	return s
}
