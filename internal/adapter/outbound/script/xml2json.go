package script

import (
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// maxXMLDepth limita o aninhamento de um documento XML. A árvore é
// percorrida de novo em JavaScript para tomar a forma do xml2js, e lá cada
// nível é uma chamada: um documento mais fundo que o limite de pilha do
// runtime terminaria num RangeError sem explicação. Documento de verdade não
// passa de algumas dezenas de níveis.
const maxXMLDepth = 500

// xmlToTree lê um documento XML e o devolve como uma árvore neutra, em
// texto JSON, para o bootstrap dar a ela a forma que o script espera.
//
// No Postman, `xml2Json` e `require('xml2js')` são a biblioteca xml2js. Em vez
// de embutir mais uma lib JavaScript (e o parser SAX que ela arrasta), o
// sandbox lê o XML com encoding/xml e reproduz as convenções de saída do
// xml2js no bootstrap, onde as opções dela (`explicitArray`, `mergeAttrs`,
// `trim`...) são poucas linhas cada. O que sai daqui não tem opção nenhuma:
//
//	nó = [nome, [atributo, valor, atributo, valor...], texto, [nós filhos]]
//
// Arrays, e não objetos, porque a ORDEM importa — a dos atributos e a dos
// filhos é a do documento, e o script pode iterar sobre ela.
func xmlToTree(text string) (string, error) {
	dec := xml.NewDecoder(strings.NewReader(text))
	// O texto já chegou decodificado como string de JavaScript: a codificação
	// declarada no prólogo (`encoding="ISO-8859-1"`) não vale mais.
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }

	var stack []*xmlNode
	var root *xmlNode
	for {
		// RawToken, e não Token: o Token troca o prefixo pelo URI do namespace,
		// e o xml2js mantém o nome como está escrito (`soap:Envelope`).
		tok, err := dec.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", i18n.Errorf("ler xml: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if len(stack) >= maxXMLDepth {
				return "", i18n.Errorf("ler xml: aninhamento passa de %d níveis", maxXMLDepth)
			}
			node := &xmlNode{name: xmlName(t.Name)}
			for _, a := range t.Attr {
				node.attrs = append(node.attrs, xmlName(a.Name), a.Value)
			}
			switch {
			case len(stack) > 0:
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, node)
			case root == nil:
				root = node
			default:
				return "", i18n.New("ler xml: mais de um elemento na raiz")
			}
			stack = append(stack, node)
		case xml.EndElement:
			// RawToken não confere o fechamento; sem isto `<a></b>` passaria.
			if len(stack) == 0 || stack[len(stack)-1].name != xmlName(t.Name) {
				return "", i18n.New("ler xml: tag de fechamento sem a de abertura correspondente")
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text.Write(t)
			}
		}
	}
	if root == nil || len(stack) != 0 {
		return "", i18n.New("ler xml: documento vazio ou incompleto")
	}
	var b strings.Builder
	root.write(&b)
	return b.String(), nil
}

func xmlName(n xml.Name) string {
	if n.Space != "" {
		return n.Space + ":" + n.Local
	}
	return n.Local
}

type xmlNode struct {
	name     string
	attrs    []string // nome, valor, nome, valor...
	text     strings.Builder
	children []*xmlNode
}

func (n *xmlNode) write(b *strings.Builder) {
	b.WriteByte('[')
	writeJSONString(b, n.name)
	b.WriteString(",[")
	for i, a := range n.attrs {
		if i > 0 {
			b.WriteByte(',')
		}
		writeJSONString(b, a)
	}
	b.WriteString("],")
	writeJSONString(b, n.text.String())
	b.WriteString(",[")
	for i, f := range n.children {
		if i > 0 {
			b.WriteByte(',')
		}
		f.write(b)
	}
	b.WriteString("]]")
}

func writeJSONString(b *strings.Builder, s string) {
	j, _ := json.Marshal(s) // uma string sempre serializa
	b.Write(j)
}

// csvOptions são as opções de csv-parse que dependem do leitor; as demais
// (colunas, recorte, conversão de tipos) o bootstrap aplica sobre as linhas.
type csvOptions struct {
	Delimiter        string `json:"delimiter"`
	Comment          string `json:"comment"`
	Relax            bool   `json:"relax"`
	RelaxColumnCount bool   `json:"relaxColumnCount"`
	LTrim            bool   `json:"ltrim"`
}

// csvToJSON lê um texto CSV e devolve as linhas como JSON: um array de
// arrays de strings. É o que sustenta `require('csv-parse/lib/sync')`.
//
// Duas diferenças do csv-parse, ambas do encoding/csv: linhas em branco são
// sempre puladas, e a aspa é sempre `"`.
func csvToJSON(text string, o csvOptions) (string, error) {
	r := csv.NewReader(strings.NewReader(text))
	r.ReuseRecord = false
	if o.Delimiter != "" {
		runes := []rune(o.Delimiter)
		if len(runes) != 1 {
			return "", i18n.New("ler csv: o delimitador deve ter um caractere")
		}
		r.Comma = runes[0]
	}
	if o.Comment != "" {
		runes := []rune(o.Comment)
		if len(runes) != 1 {
			return "", i18n.New("ler csv: o marcador de comentário deve ter um caractere")
		}
		r.Comment = runes[0]
	}
	r.LazyQuotes = o.Relax
	r.TrimLeadingSpace = o.LTrim
	if o.RelaxColumnCount {
		r.FieldsPerRecord = -1
	}
	rows, err := r.ReadAll()
	if err != nil {
		return "", i18n.Errorf("ler csv: %w", err)
	}
	if rows == nil {
		rows = [][]string{}
	}
	b, err := json.Marshal(rows)
	if err != nil {
		return "", i18n.Errorf("ler csv: %w", err)
	}
	return string(b), nil
}
