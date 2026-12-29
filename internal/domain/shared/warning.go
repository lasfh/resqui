package shared

import (
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Warning é um aviso de importação: algo do arquivo que não coube, ou que
// precisa da mão de quem importou antes de funcionar. A regra é que nada some
// em silêncio, e a frase sozinha não basta para isso: Code deixa agrupar e
// testar sem depender do texto, e Path diz onde, que é a primeira pergunta de
// quem lê "2 scripts não foram importados".
type Warning struct {
	// Code é estável entre versões: interface, MCP e testes podem contar com
	// ele. Tem a forma "assunto.o-que-houve".
	Code string `json:"code"`
	// Path é o caminho do item afetado na árvore, com os nomes unidos por "/"
	// ("Usuários/V2/Buscar por id"). Vazio quando o aviso é do arquivo inteiro
	// ou resume vários itens.
	Path string `json:"path,omitempty"`
	// Message é a frase para quem importou, em português. A versão no idioma
	// de quem pediu sai de Localized, a partir de msg.
	Message string `json:"message"`

	// msg é a mesma frase guardada como erro do i18n (formato e
	// argumentos), e não como texto: é o que deixa remontá-la em outra língua
	// depois da leitura, sem que cada conversor precise receber o idioma.
	// Vazia no aviso montado à mão, que sai sempre com o Message que tem.
	msg error
}

// NewWarning monta um aviso cuja frase se deixa traduzir: msg é um erro de
// i18n.Errorf ou i18n.New, com o texto em português que vai em Message. É o
// construtor que os conversores usam; um Warning literal continua valendo,
// só que fica em português em qualquer idioma.
func NewWarning(code, path string, msg error) Warning {
	return Warning{Code: code, Path: path, Message: msg.Error(), msg: msg}
}

// Localized devolve o aviso com Message no idioma l. Code e Path não mudam:
// são o que a interface e os testes comparam.
func (w Warning) Localized(l i18n.Locale) Warning {
	if w.msg != nil {
		w.Message = i18n.Localize(w.msg, l)
	}
	return w
}

// Localize devolve uma cópia dos avisos com as frases no idioma l, para a
// API, o MCP e a linha de comando responderem na língua de quem importou.
// Preserva a lista nula e a vazia como vieram: a resposta distingue [] de
// null.
func Localize(warnings []Warning, l i18n.Locale) []Warning {
	if warnings == nil {
		return nil
	}
	out := make([]Warning, len(warnings))
	for i, w := range warnings {
		out[i] = w.Localized(l)
	}
	return out
}

// Códigos dos avisos que nascem do próprio formato portátil. Cada conversor
// declara os seus no pacote dele.
const (
	// CodeFlowStepMissing: um passo de fluxo aponta para um caminho que não
	// existe na árvore importada, e foi descartado.
	CodeFlowStepMissing = "flow.step-missing"
	// CodeExamplesTruncated: a requisição trazia mais exemplos, ou exemplos
	// maiores, do que o Resqui guarda; o excesso foi cortado.
	CodeExamplesTruncated = "example.truncated"
	// CodeServiceNeedsApproval: o serviço em contêiner do arquivo chegou
	// desligado e não aprovado (e, se for o caso, com variáveis secretas sem
	// valor); não sobe até a pessoa o aprovar.
	CodeServiceNeedsApproval = "service.needs-approval"
)

// Messages devolve só as frases, na ordem dos avisos. A resposta da importação
// continua trazendo a lista de frases, que é o que a interface e o MCP já
// mostram. Nunca devolve nil, para o JSON trazer [] em vez de null.
func Messages(warnings []Warning) []string {
	out := make([]string, 0, len(warnings))
	for _, w := range warnings {
		out = append(out, w.Message)
	}
	return out
}

// JoinPath monta o caminho de um item a partir dos nomes, da raiz para dentro.
// É a mesma forma que os passos de fluxo usam para apontar requisições.
func JoinPath(names ...string) string {
	return strings.Join(names, "/")
}
