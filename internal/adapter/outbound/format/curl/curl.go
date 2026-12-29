// Package curl converte comandos cURL em requisições do Resqui. O texto é
// tratado como entrada não confiável: nunca é executado nem lê arquivos do
// disco (`-d @arq` e `-F f=@arq` viram campos de arquivo vazios com aviso).
// Conhece a aridade de todas as opções do curl e mapeia `-L`, `-k` e `-m`.
package curl

import (
	"strings"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// MaxCommandBytes é o maior comando que Parse aceita: 1 MiB. Um comando de
// verdade com um corpo grande embutido cabe com folga; acima disso é engano
// (um arquivo colado no lugar errado) ou abuso, e nenhum dos dois merece que o
// texto inteiro seja percorrido.
const MaxCommandBytes = 1 << 20

// Erros que quem chama pode querer distinguir. Todos são falha de quem
// escreveu o comando, e nunca do servidor: numa API, respondem 400.
var (
	// ErrTooLarge é devolvido quando o comando passa de MaxCommandBytes.
	ErrTooLarge = i18n.New("importar cURL: o comando passa de 1 MiB")
	// ErrNotCurl é devolvido quando o texto não começa com `curl`. A mensagem
	// que o acompanha diz o que o texto parece ser, quando dá para saber.
	ErrNotCurl = i18n.New("importar cURL: o texto não é um comando cURL")
	// ErrNoURL é devolvido quando o comando não traz endereço nenhum.
	ErrNoURL = i18n.New("importar cURL: não encontrei a URL no comando")
)

// Parse lê um comando cURL e devolve o rascunho da requisição equivalente,
// mais os avisos do que não pôde ser trazido como estava.
//
// O rascunho não tem id nem coleção: quem chama decide onde ele mora, e Parse
// não grava nada. Os avisos são frases prontas para mostrar a quem importou, e
// nunca citam valor de header, senha, token ou corpo — só nomes de opção, de
// campo e de arquivo. Saem em português; ParseLocalized os escreve em outro
// idioma.
func Parse(command string) (collection.Request, []string, error) {
	return ParseLocalized(command, i18n.PtBR)
}

// ParseLocalized é Parse com os avisos no idioma l, o de quem importa. Os
// erros não dependem do idioma: são do i18n, e quem os mostra os traduz com
// i18n.Localize.
func ParseLocalized(command string, l i18n.Locale) (collection.Request, []string, error) {
	if len(command) > MaxCommandBytes {
		return collection.Request{}, nil, ErrTooLarge
	}
	// Texto que não é UTF-8 não tem como virar JSON adiante; melhor trocar já
	// os bytes soltos pelo sinal de substituição do que deixá-los se espalhar.
	if !utf8.ValidString(command) {
		command = strings.ToValidUTF8(command, "\uFFFD")
	}

	text, ok := stripPrompt(command)
	if !ok {
		return collection.Request{}, nil, notCurlError(command)
	}

	split, err := splitCommand(text)
	if err != nil {
		return collection.Request{}, nil, i18n.Errorf("importar cURL: %w", err)
	}
	sanitizeWords(split.words)

	warn := warnings{locale: l}
	parsed := parseOptions(split, &warn)
	req, err := parsed.toRequest(split, &warn)
	if err != nil {
		return collection.Request{}, nil, err
	}
	warnFromSplitter(split, &warn)

	req.Normalize()
	return req, warn.list, nil
}

// IsCommand diz se o texto tem cara de comando cURL — se começa com `curl` ou
// `curl.exe`, com ou sem o `$` do prompt na frente. É a pergunta que a
// interface faz antes de tratar um texto colado como importação, e a que a
// importação de coleções faz para responder "isto é um comando, não um
// arquivo". Não garante que Parse aceite o texto: só que vale a pena tentar.
func IsCommand(text string) bool {
	_, ok := stripPrompt(text)
	return ok
}

// stripPrompt devolve o texto a partir da palavra `curl`, sem o que o terminal
// escreve antes dela, e diz se a palavra estava lá.
func stripPrompt(text string) (string, bool) {
	t := strings.TrimLeft(text, "\uFEFF \t\r\n")

	// O prompt entra junto quando o comando é copiado de um terminal ou de uma
	// documentação: `$ curl`, `# curl`, `PS C:\Users\ana> curl.exe`.
	for {
		unmarked := t
		if len(t) > 1 && strings.IndexByte("$#%>", t[0]) >= 0 && (t[1] == ' ' || t[1] == '\t') {
			unmarked = strings.TrimLeft(t[1:], " \t")
		} else if end := windowsPromptEnd(t); end > 0 {
			unmarked = strings.TrimLeft(t[end:], " \t")
		}
		if startsWithCurl(unmarked) || !strings.HasPrefix(t, "#") {
			t = unmarked
			break
		}
		// Uma linha de comentário antes do comando, como nas documentações:
		// pula a linha e olha a seguinte.
		eol := strings.IndexAny(t, "\r\n")
		if eol < 0 {
			return "", false
		}
		t = strings.TrimLeft(t[eol:], " \t\r\n")
	}
	return t, startsWithCurl(t)
}

// startsWithCurl diz se a primeira palavra do texto chama o curl.
func startsWithCurl(t string) bool {
	// O caminho do programa pode vir entre aspas, por causa dos espaços:
	// "C:\Program Files\curl\bin\curl.exe".
	if strings.HasPrefix(t, `"`) {
		closeIdx := strings.IndexByte(t[1:], '"')
		return closeIdx >= 0 && isCurlBinary(t[1:1+closeIdx])
	}
	n := 0
	for n < len(t) && !isSpace(t[n]) {
		n++
	}
	return isCurlBinary(t[:n])
}

// windowsPromptEnd reconhece `PS C:\pasta>` e `C:\pasta>` no começo da linha
// e devolve onde o prompt termina, ou zero.
func windowsPromptEnd(t string) int {
	line := t
	if i := strings.IndexAny(line, "\r\n"); i >= 0 {
		line = line[:i]
	}
	rest := strings.TrimPrefix(line, "PS ")
	if len(rest) < 3 || rest[1] != ':' || rest[2] != '\\' {
		return 0
	}
	closeIdx := strings.IndexByte(line, '>')
	if closeIdx < 0 {
		return 0
	}
	return closeIdx + 1
}

// isCurlBinary diz se a palavra chama o curl: `curl`, `curl.exe`, ou um caminho que
// termina num deles. Sem distinguir maiúsculas, porque o Windows não distingue.
func isCurlBinary(w string) bool {
	w = strings.Trim(w, `"'`)
	if strings.Contains(w, "://") {
		return false // uma URL que termina em /curl não é o programa
	}
	if i := strings.LastIndexAny(w, `/\`); i >= 0 {
		w = w[i+1:]
	}
	return strings.EqualFold(w, "curl") || strings.EqualFold(w, "curl.exe")
}

// notCurlError monta o erro para um texto que não é cURL, dizendo o que ele parece
// ser. "Comando inválido" não ajuda quem acabou de usar o "Copiar como
// PowerShell" do navegador achando que era a mesma coisa.
func notCurlError(text string) error {
	t := strings.ToLower(strings.TrimLeft(text, "\uFEFF \t\r\n"))
	hasPrefix := func(prefixes ...string) bool {
		for _, p := range prefixes {
			if strings.HasPrefix(t, p) {
				return true
			}
		}
		return false
	}

	switch {
	case t == "":
		return i18n.Errorf("%w: o texto está vazio", ErrNotCurl)
	case hasPrefix("invoke-webrequest", "invoke-restmethod", "iwr ", "irm ", "$session"):
		return i18n.Errorf("%w: parece um comando do PowerShell (Invoke-WebRequest); "+
			`no navegador, escolha "Copiar como cURL"`, ErrNotCurl)
	case hasPrefix("fetch(", "await fetch(", "const ", "let ", "var "):
		return i18n.Errorf("%w: parece código JavaScript (fetch); "+
			`no navegador, escolha "Copiar como cURL"`, ErrNotCurl)
	case hasPrefix("http ", "https "):
		return i18n.Errorf("%w: parece um comando do HTTPie", ErrNotCurl)
	case hasPrefix("wget "):
		return i18n.Errorf("%w: parece um comando do wget", ErrNotCurl)
	case hasPrefix("{", "["):
		return i18n.Errorf("%w: parece um arquivo JSON; se for uma coleção, use a importação de coleções", ErrNotCurl)
	}
	return i18n.Errorf("%w: ele precisa começar com `curl`", ErrNotCurl)
}

// sanitizeWords tira das palavras o que não pode seguir adiante: o byte nulo, que
// nenhum shell consegue passar a um programa, e bytes que não formam UTF-8 —
// um `$'\xff'` produz um, e o JSON do rascunho não teria como carregá-lo.
func sanitizeWords(words []word) {
	for i := range words {
		t := words[i].text
		if strings.IndexByte(t, 0) >= 0 {
			t = strings.ReplaceAll(t, "\x00", "")
		}
		if !utf8.ValidString(t) {
			t = strings.ToValidUTF8(t, "\uFFFD")
		}
		words[i].text = t
	}
	// A entrada padrão é limpa onde é usada (ver stdinText).
}

// warnings junta as frases para quem importou, sem repetir e sem deixar que um
// comando feito para isso produza uma lista sem fim.
type warnings struct {
	list []string
	// locale é o de quem importa: as frases já entram traduzidas, porque a
	// lista de Parse é de texto.
	locale i18n.Locale
}

// maxWarnings é quantos avisos um comando pode gerar. Passou disso, o que
// importa já foi dito, e o resto seria só rolagem.
const maxWarnings = 40

// add acrescenta a frase format, no idioma dos avisos. O formato é a chave
// do catálogo: chega aqui sempre literal.
func (a *warnings) add(format string, args ...any) {
	msg := i18n.T(a.locale, format, args...)
	for _, existing := range a.list {
		if existing == msg {
			return
		}
	}
	switch {
	case len(a.list) < maxWarnings:
		a.list = append(a.list, msg)
	case len(a.list) == maxWarnings:
		a.list = append(a.list, i18n.T(a.locale, "Há mais avisos além destes; os demais foram omitidos."))
	}
}

// warnFromSplitter traduz em avisos o que o divisor de palavras notou.
func warnFromSplitter(split splitResult, warn *warnings) {
	switch split.dialect {
	case dialectCmd:
		warn.add("O comando está no estilo do cmd do Windows: a conversão das aspas e das barras invertidas é aproximada, confira o corpo e os headers.")
	case dialectPowerShell:
		warn.add("O comando está no estilo do PowerShell: a conversão das aspas é aproximada, confira o corpo e os headers.")
	}
	if split.quotesRewritten {
		warn.add(`As aspas escritas como \" dentro de um argumento entre aspas foram lidas como aspas, como faz o PowerShell do Windows.`)
	}
	if len(split.vars) > 0 {
		warn.add("Variáveis do shell viraram variáveis do Resqui e precisam ser definidas: %s.",
			strings.Join(wrapBraces(split.vars), ", "))
	}
	if split.hasCmdSubst {
		warn.add("O comando usa $(...) ou crases, que o shell executaria para montar o valor: o texto ficou como estava.")
	}
	if split.hasBareAmpersand {
		warn.add("Havia um & fora de aspas no meio de um argumento: foi lido como parte dele (a query de uma URL), e não como o fim do comando.")
	}
	if firstWordIsCurl(split.rest) {
		warn.add("Só o primeiro comando foi importado; importe os outros um de cada vez.")
	}
}

func wrapBraces(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = "{{" + n + "}}"
	}
	return out
}

// firstWordIsCurl diz se o texto que sobrou depois de um `;`, `&&` ou `|`
// começa outro comando curl.
func firstWordIsCurl(rest string) bool {
	rest = strings.TrimLeft(rest, ";&| \t\r\n")
	n := 0
	for n < len(rest) && !isSpace(rest[n]) {
		n++
	}
	return isCurlBinary(rest[:n])
}
