// Package importer carrega uma coleção de um arquivo, seja ele do Resqui, do
// Postman ou um OpenAPI: detecta o formato, chama o conversor certo e confere
// a árvore. É a porta que a API e a linha de comando usam para "abrir uma
// coleção", e por isso não grava nada — gravar é de quem chama.
package importer

import (
	"bytes"
	"encoding/json"
	"errors"
	"path"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/openapi"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/postman"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Origens de uma coleção importada, como a resposta da API as informa desde
// antes de existir portable.Kind. Ficam assim porque a interface e o MCP já as
// mostram.
const (
	SourceResqui  = "resqui"
	SourcePostman = "postman"
	SourceOpenAPI = "openapi"
)

// Limites do que a importação aceita. O arquivo vem de fora, e cada conversor
// o percorre inteiro, às vezes mais de uma vez: sem teto, um arquivo pequeno e
// bem construído ocuparia a memória ou a pilha de quem importa.
const (
	// MaxSize é o tamanho máximo do arquivo: 64 MiB, o mesmo que a rota de
	// importação lê.
	MaxSize = 64 << 20
	// MaxNesting é o aninhamento máximo de objetos e listas num arquivo JSON,
	// conferido antes de qualquer leitura. Coleção e documento de API reais
	// ficam em poucas dezenas de níveis.
	MaxNesting = openapi.MaxNesting
)

// Result é uma coleção lida de um arquivo, pronta para ser gravada.
type Result struct {
	Collection portable.Collection
	// Kind é o que a detecção reconheceu; Source, o nome da origem na resposta
	// da API (resqui, postman ou openapi).
	Kind   portable.Kind
	Source string
	// Warnings nunca é nil: o que o conversor deixou de fora e o que a
	// gravação vai ajustar.
	Warnings []portable.Warning
}

// ContentError é um erro do conteúdo do arquivo: formato ilegível, versão que
// esta versão não lê, árvore inválida, limite passado. Quem chama responde
// como entrada inválida (400), e não como falha do servidor. A mensagem é a do
// erro embrulhado, já escrita para quem importou.
type ContentError struct {
	Err error
}

// Error devolve a frase do erro embrulhado, sem prefixo: ela já diz o que há
// de errado no arquivo, e é o que a interface mostra.
func (e *ContentError) Error() string { return e.Err.Error() }

// Unwrap expõe a causa, para errors.Is com portable.ErrNotStructured.
func (e *ContentError) Unwrap() error { return e.Err }

// NotCollectionError é a recusa de um arquivo que o Resqui reconhece mas que
// não é uma coleção — um ambiente do Postman, um comando cURL. É um tipo, e
// não só uma frase, para quem chama poder oferecer o caminho certo pelo Kind.
// Também é erro de conteúdo (ver IsContentError).
type NotCollectionError struct {
	Kind portable.Kind
	// msg é a frase como erro do i18n, e não como texto, para a resposta
	// poder sair no idioma de quem importou (ver Unwrap).
	msg error
}

// Error diz o que o arquivo é e por onde ele entra no Resqui.
func (e *NotCollectionError) Error() string { return e.msg.Error() }

// Unwrap expõe a frase, que é um erro do i18n: é por ela que i18n.Localize
// traduz a recusa inteira, já que o texto de Error é o dela.
func (e *NotCollectionError) Unwrap() error { return e.msg }

// IsContentError diz se o erro é do arquivo (ContentError ou
// NotCollectionError). O que não é — um defeito do conversor — é falha
// interna: quem chama registra e responde como erro do servidor.
func IsContentError(err error) bool {
	var contentErr *ContentError
	var refusalErr *NotCollectionError
	return errors.As(err, &contentErr) || errors.As(err, &refusalErr)
}

// Os conversores ficam em variáveis para o teste poder simular um defeito.
// São os de pt-BR, com a assinatura de sempre; convertPostman e
// convertOpenAPI os usam no idioma de origem, e as versões com idioma nos
// outros — em pt-BR as duas dão o mesmo resultado.
var (
	importPostman = postman.Import
	importOpenAPI = openapi.Import
)

// convertPostman converte uma coleção do Postman com os nomes inventados
// para o que veio sem nome no idioma l.
func convertPostman(raw []byte, l i18n.Locale) (portable.Collection, []portable.Warning, error) {
	if l == i18n.PtBR {
		return importPostman(raw)
	}
	return postman.ImportLocalized(raw, l)
}

// convertOpenAPI converte um documento OpenAPI com o que a conversão
// inventa (nome sem título, valores de exemplo) no idioma l.
func convertOpenAPI(raw []byte, l i18n.Locale) (portable.Collection, []portable.Warning, error) {
	if l == i18n.PtBR {
		return importOpenAPI(raw)
	}
	return openapi.ImportLocalized(raw, l)
}

// Load lê o conteúdo de um arquivo como coleção. É LoadNamed sem o nome do
// arquivo.
func Load(raw []byte) (Result, error) {
	return LoadNamed(raw, "")
}

// LoadNamed lê uma coleção em JSON ou YAML. fileName é opcional: nomeia
// OpenAPI sem título e, em ".json", informa linha e coluna do erro de sintaxe.
// Erros do arquivo voltam como *ContentError ou *NotCollectionError; os nomes
// gerados para itens sem título saem em pt-BR (ver LoadNamedLocalized).
func LoadNamed(raw []byte, fileName string) (Result, error) {
	return LoadNamedLocalized(raw, fileName, i18n.PtBR)
}

// LoadNamedLocalized é LoadNamed com os nomes que a conversão inventa — a
// requisição, a pasta e o exemplo sem nome, a API sem título, o servidor sem
// descrição — no idioma l, o de quem importa: eles ficam gravados e aparecem
// na árvore. Os avisos e os erros continuam saindo em português no Message e
// no Error(), e se traduzem com portable.Localize e i18n.Localize.
func LoadNamedLocalized(raw []byte, fileName string, l i18n.Locale) (res Result, err error) {
	defer func() {
		// Um pânico num conversor é defeito do Resqui, não do arquivo: vira erro
		// interno, sem derrubar o processo que importava.
		if r := recover(); r != nil {
			res, err = Result{}, i18n.Errorf("importar o arquivo: falha interna do conversor: %v", r)
		}
	}()

	if len(raw) > MaxSize {
		return Result{}, contentError(i18n.Errorf("o arquivo passa de %d MiB, o limite da importação", MaxSize>>20))
	}
	withoutBOM := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	if len(bytes.TrimSpace(withoutBOM)) == 0 {
		return Result{}, contentError(i18n.New("o arquivo está vazio"))
	}
	if err := checkNesting(withoutBOM); err != nil {
		return Result{}, contentError(err)
	}
	if strings.EqualFold(path.Ext(fileName), ".json") {
		if err := checkJSON(withoutBOM); err != nil {
			return Result{}, contentError(err)
		}
	}

	d, err := portable.Detect(raw)
	if err != nil {
		return Result{}, contentError(err)
	}
	if !d.Kind.IsCollection() {
		return Result{}, &NotCollectionError{Kind: d.Kind, msg: refusal(d)}
	}

	var (
		doc      portable.Collection
		warnings []portable.Warning
		source   string
	)
	switch d.Kind {
	case portable.KindPostmanCollection:
		source = SourcePostman
		doc, warnings, err = convertPostman(d.Document, l)
	case portable.KindOpenAPI:
		source = SourceOpenAPI
		// O YAML vai como foi escrito: a conversão de Detect passa por um map e
		// perde a ordem dos caminhos e o texto dos escalares, que o leitor de
		// OpenAPI preserva. O JSON vai pelo Document, que já tirou o envelope.
		document := d.Document
		if !json.Valid(withoutBOM) {
			document = withoutBOM
		}
		doc, warnings, err = convertOpenAPI(document, l)
		if err == nil && d.Name == "" && doc.Name == openapi.DefaultNameIn(l) {
			if name := stem(fileName); name != "" {
				doc.Name = name
			}
		}
	default:
		source = SourceResqui
		doc, err = portable.Decode(d.Document)
	}
	if err != nil {
		return Result{}, contentError(err)
	}

	adjustments, err := portable.Validate(doc)
	if err != nil {
		return Result{}, contentError(err)
	}
	all := make([]portable.Warning, 0, len(warnings)+len(adjustments))
	all = append(append(all, warnings...), adjustments...)
	return Result{Collection: doc, Kind: d.Kind, Source: source, Warnings: all}, nil
}

func contentError(err error) error { return &ContentError{Err: err} }

// checkNesting confere o aninhamento de um JSON sem decodificá-lo: conta as
// aberturas fora de texto. Só olha o que começa como JSON; o YAML tem o
// aninhamento conferido pelo leitor de cada formato.
func checkNesting(raw []byte) error {
	start := bytes.TrimLeft(raw, " \t\r\n")
	if len(start) == 0 || (start[0] != '{' && start[0] != '[') {
		return nil
	}
	depth, inString, escaped := 0, false, false
	for _, b := range start {
		switch {
		case escaped:
			escaped = false
		case inString:
			switch b {
			case '\\':
				escaped = true
			case '"':
				inString = false
			}
		case b == '"':
			inString = true
		case b == '{' || b == '[':
			depth++
			if depth > MaxNesting {
				return i18n.Errorf("o arquivo passa de %d níveis de aninhamento", MaxNesting)
			}
		case b == '}' || b == ']':
			depth--
		}
	}
	return nil
}

// checkJSON diz onde está o erro de um arquivo que se declara JSON. Sem isso,
// ele cairia na tentativa de YAML, e a mensagem seria a genérica.
func checkJSON(raw []byte) error {
	if json.Valid(raw) {
		return nil
	}
	var v any
	err := json.Unmarshal(raw, &v)
	var syntaxErr *json.SyntaxError
	if !errors.As(err, &syntaxErr) {
		return i18n.Errorf("o arquivo não é um JSON válido: %w", err)
	}
	// Offset conta os bytes lidos até o erro, inclusive o que errou.
	line, col := 1, 1
	for _, b := range raw[:max(0, min(int(syntaxErr.Offset)-1, len(raw)))] {
		if b == '\n' {
			line, col = line+1, 1
			continue
		}
		col++
	}
	return i18n.Errorf("o arquivo não é um JSON válido (linha %d, coluna %d): %w", line, col, err)
}

// stem é o nome do arquivo sem diretório e sem extensão: "pets.openapi.yaml"
// vira "pets.openapi".
func stem(fileName string) string {
	base := path.Base(strings.ReplaceAll(fileName, "\\", "/"))
	if base == "." || base == "/" {
		return ""
	}
	return strings.TrimSpace(strings.TrimSuffix(base, path.Ext(base)))
}

// refusal explica o que o arquivo é e por onde ele entra no Resqui. Uma frase
// inteira com o nome e outra sem: o nome no meio da frase cai em lugar
// diferente em cada língua.
func refusal(d portable.Detection) error {
	switch d.Kind {
	case portable.KindPostmanEnvironment:
		if d.Name != "" {
			return i18n.Errorf("este arquivo é um ambiente do Postman (%q), não uma coleção: "+
				"importe-o dentro de uma coleção, na lista de ambientes dela", d.Name)
		}
		return i18n.New("este arquivo é um ambiente do Postman, não uma coleção: " +
			"importe-o dentro de uma coleção, na lista de ambientes dela")
	case portable.KindPostmanGlobals:
		return i18n.New("este arquivo traz as variáveis globais do Postman, não uma coleção: " +
			"importe-o nas variáveis globais")
	case portable.KindPostmanCollectionV1:
		if d.Name != "" {
			return i18n.Errorf("esta é uma coleção no formato antigo (v1) do Postman (%q), que o Resqui não lê: "+
				"no Postman, exporte-a novamente escolhendo Collection v2.1", d.Name)
		}
		return i18n.New("esta é uma coleção no formato antigo (v1) do Postman, que o Resqui não lê: " +
			"no Postman, exporte-a novamente escolhendo Collection v2.1")
	case portable.KindCurl:
		return i18n.New("isto é um comando cURL, não uma coleção: " +
			"use a importação de cURL, que cria uma requisição a partir dele")
	}
	return i18n.New("arquivo não reconhecido: esperava uma coleção do Resqui, um export do Postman (Collection v2.1) " +
		"ou um documento OpenAPI/Swagger")
}
