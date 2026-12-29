package suiteengine

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

const (
	// DataCSV usa cabeçalho com nomes e uma linha por iteração.
	DataCSV = "csv"
	// DataJSON é uma lista de objetos (um por iteração) preservando tipos JSON.
	DataJSON = "json"
)

// MaxDataBytes limita o tamanho bruto do arquivo de dados carregado em memória.
const MaxDataBytes = 64 << 20

// MaxDataRows limita o número de iterações oriundas de um arquivo de dados.
const MaxDataRows = 100_000

// MaxDataCells limita o total de valores para evitar explosão de memória após o parse.
const MaxDataCells = 2_000_000

// ErrDataTooLarge indica que o arquivo excede MaxDataRows ou MaxDataCells.
var ErrDataTooLarge = i18n.New("arquivo de dados grande demais")

// ErrDataNotList indica que o JSON de dados não é uma lista de objetos.
var ErrDataNotList = i18n.New("o arquivo de dados precisa ser uma lista de objetos")

// ErrDataSeparator indica CSV com ';' ou tabulação no cabeçalho (não suportado como separador).
var ErrDataSeparator = i18n.New("o arquivo de dados CSV precisa ser separado por vírgula (o cabeçalho tem ';' ou tabulação); exporte de novo com vírgula ou ponha o nome da coluna entre aspas")

var bom = []byte{0xEF, 0xBB, 0xBF}

// ParseData lê dados de rodada em CSV ou JSON (format vazio detecta pelo conteúdo).
func ParseData(content []byte, format string) ([]map[string]any, error) {
	if len(content) > MaxDataBytes {
		return nil, i18n.Errorf("ler arquivo de dados: maior que %d MiB", MaxDataBytes>>20)
	}
	if err := CheckDataSize(content, format); err != nil {
		return nil, err
	}
	switch format {
	case DataJSON:
		return ParseJSON(content)
	case DataCSV:
		return ParseCSV(content)
	case "":
		if json.Valid(bytes.TrimPrefix(content, bom)) {
			return ParseJSON(content)
		}
		return ParseCSV(content)
	default:
		return nil, i18n.Errorf("ler arquivo de dados: formato %q desconhecido (use csv ou json)", format)
	}
}

// CheckDataSize estima linhas e células sem alocar mapas para barrar arquivos
// pequenos em bytes que explodiriam a memória após o parse.
func CheckDataSize(content []byte, format string) error {
	content = bytes.TrimPrefix(content, bom)
	if format == "" {
		format = DataCSV
		if json.Valid(content) {
			format = DataJSON
		}
	}
	var rows, cells int
	if format == DataJSON {
		rows, cells = countJSONData(content)
	} else {
		newlines := max(bytes.Count(content, []byte{'\n'}), bytes.Count(content, []byte{'\r'}))
		// Desconta a primeira linha (cabeçalho).
		physical := newlines
		if len(content) > 0 && !bytes.ContainsAny(content[len(content)-1:], "\r\n") {
			physical++
		}
		rows = physical - 1
		cells = newlines + bytes.Count(content, []byte{','}) + 1
	}
	switch {
	case rows > MaxDataRows:
		return i18n.Errorf("%w: passa de %d linhas, o máximo de iterações de uma rodada", ErrDataTooLarge, MaxDataRows)
	case cells > MaxDataCells:
		return i18n.Errorf("%w: passa de %d valores; divida-o em rodadas menores", ErrDataTooLarge, MaxDataCells)
	}
	return nil
}

func countJSONData(content []byte) (rows, cells int) {
	dec := json.NewDecoder(bytes.NewReader(content))
	depth := 0
	for rows <= MaxDataRows && cells <= MaxDataCells {
		tok, err := dec.Token()
		if err != nil {
			return rows, cells
		}
		cells++
		switch tok {
		case json.Delim('['), json.Delim('{'):
			if depth == 1 {
				rows++
			}
			depth++
		case json.Delim(']'), json.Delim('}'):
			depth--
			cells-- // o fechamento não é um valor a mais
		default:
			if depth == 1 {
				rows++
			}
		}
	}
	return rows, cells
}

// ParseJSON lê uma lista de objetos JSON preservando os tipos originais.
func ParseJSON(content []byte) ([]map[string]any, error) {
	content = bytes.TrimPrefix(content, bom)
	var items []json.RawMessage
	if err := json.Unmarshal(content, &items); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			return nil, ErrDataNotList
		}
		return nil, i18n.Errorf("ler arquivo de dados JSON: %w", err)
	}
	if items == nil { // a raiz era null
		return nil, ErrDataNotList
	}
	rows := make([]map[string]any, 0, len(items))
	for i, item := range items {
		var row map[string]any
		if err := json.Unmarshal(item, &row); err != nil || row == nil {
			return nil, i18n.Errorf("%w: o item %d não é um objeto", ErrDataNotList, i+1)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// ParseCSV lê CSV separado por vírgula. Usa FieldPos para distinguir campos
// entre aspas (sempre texto) de campos sem aspas (convertidos para float64
// quando inteiros ou decimais válidos em JS, excluindo 0x/0b/0o).
func ParseCSV(content []byte) ([]map[string]any, error) {
	text := normalizeQuotes(bytes.TrimPrefix(content, bom))
	r := csv.NewReader(bytes.NewReader(text))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.TrimLeadingSpace = true
	starts := lineStarts(text)

	isQuoted := func(field int) bool {
		line, col := r.FieldPos(field)
		if line < 1 || line > len(starts) {
			return false
		}
		pos := starts[line-1] + col - 1
		for pos < len(text) && (text[pos] == ' ' || text[pos] == '\t') {
			pos++
		}
		return pos < len(text) && text[pos] == '"'
	}

	header, err := r.Read()
	if errors.Is(err, io.EOF) {
		return []map[string]any{}, nil
	}
	if err != nil {
		return nil, i18n.Errorf("ler arquivo de dados CSV: %w", err)
	}
	if len(header) == 1 && !isQuoted(0) && strings.ContainsAny(header[0], ";\t") {
		return nil, ErrDataSeparator
	}
	names := make([]string, len(header))
	for i, name := range header {
		if !isQuoted(i) {
			name = strings.TrimSpace(name)
		}
		names[i] = name
	}

	rows := []map[string]any{}
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, i18n.Errorf("ler arquivo de dados CSV: %w", err)
		}
		row := make(map[string]any, len(names))
		for i, value := range rec {
			if i >= len(names) {
				break // coluna a mais: o Newman descarta
			}
			if names[i] == "" {
				continue
			}
			if isQuoted(i) {
				row[names[i]] = value
				continue
			}
			row[names[i]] = convertField(strings.TrimSpace(value))
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func lineStarts(text []byte) []int {
	starts := []int{0}
	for i, c := range text {
		if c == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// normalizeQuotes remove espaços entre a aspa de fechamento e o separador
// (ex.: `"007" ,z`) para evitar que encoding/csv com LazyQuotes engula linhas.
func normalizeQuotes(s []byte) []byte {
	if !bytes.Contains(s, []byte{'"'}) {
		return s
	}
	out := make([]byte, 0, len(s))
	quoted, fieldStart := false, true
	for i := 0; i < len(s); {
		c := s[i]
		if !quoted {
			if fieldStart && (c == ' ' || c == '\t') {
				out = append(out, c)
				i++
				continue
			}
			if fieldStart && c == '"' {
				quoted, fieldStart = true, false
				out = append(out, c)
				i++
				continue
			}
			fieldStart = c == ',' || c == '\n'
			out = append(out, c)
			i++
			continue
		}
		if c != '"' {
			out = append(out, c)
			i++
			continue
		}
		if i+1 < len(s) && s[i+1] == '"' {
			out = append(out, '"', '"')
			i += 2
			continue
		}
		j := i + 1
		for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
			j++
		}
		if j == len(s) || s[j] == ',' || s[j] == '\n' || s[j] == '\r' {
			out = append(out, '"')
			quoted = false
			i = j
			continue
		}
		out = append(out, c) // aspa solta dentro do campo: literal, como no LazyQuotes
		i++
	}
	return out
}

var (
	csvIntRe = regexp.MustCompile(`^[-+]?[1-9][0-9]*$`)
	// Exclui formas hex/bin/oct e Infinity (diferente de Number() no JS).
	csvFloatRe = regexp.MustCompile(`^[-+]?([0-9]+\.?[0-9]*|\.[0-9]+)([eE][-+]?[0-9]+)?$`)
)

func convertField(v string) any {
	if csvIntRe.MatchString(v) || csvFloatRe.MatchString(v) {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return v
}
