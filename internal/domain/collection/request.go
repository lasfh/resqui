package collection

import (
	"strings"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type Request struct {
	ID           string  `json:"id"`
	CollectionID string  `json:"collectionId"`
	FolderID     *string `json:"folderId"`
	Name         string  `json:"name"`
	// Description é o texto livre (Markdown) que documenta a requisição. O
	// Postman tem, a importação o descartava, e a documentação gerada precisa dele.
	Description string            `json:"description,omitempty"`
	Method      string            `json:"method"`
	URL         string            `json:"url"`
	Headers     []shared.KeyValue `json:"headers"`
	Query       []shared.KeyValue `json:"query"`
	// PathVariables dão valor aos segmentos `:nome` do caminho, como no
	// Postman: `/pedidos/:id` com id=42 vira `/pedidos/42`.
	PathVariables []shared.KeyValue `json:"pathVariables"`
	// Cookies viram uma única linha Cookie no envio. Ficam fora de Headers
	// porque o valor é uma lista: editá-los como header obrigaria a montar e
	// desmontar `a=1; b=2` na mão a cada mudança de um só cookie.
	Cookies []shared.KeyValue `json:"cookies"`
	Body    Body              `json:"body"`
	Auth    Auth              `json:"auth"`
	// Options fica vazia quando a requisição segue as configurações de execução.
	Options RequestOptions `json:"options"`
	// Scripts são os da própria requisição: rodam por último, depois dos da
	// coleção e das pastas.
	Scripts script.Scripts `json:"scripts"`
	// Examples são respostas guardadas junto da requisição — os "examples" do
	// Postman. Servem à documentação, à exportação e à criação de mocks.
	Examples []Example `json:"examples"`
	// SourceKey é a identidade da operação do arquivo de onde a requisição
	// veio ("GET /pets/{}"), numa coleção sincronizada; vazia em qualquer
	// outra. É por ela que a sincronização atualiza a requisição no lugar,
	// com o mesmo id, em vez de apagar e criar outra. Só a sincronização a
	// escreve: um PUT ou POST comum a ignora.
	SourceKey string `json:"sourceKey,omitempty"`
	// Contract guarda os schemas de resposta extraídos da especificação
	// OpenAPI/Swagger para validação automática na execução.
	Contract  *ResponseContract `json:"contract,omitempty"`
	Position  int               `json:"position"`
	CreatedAt shared.Timestamp  `json:"createdAt"`
	UpdatedAt shared.Timestamp  `json:"updatedAt"`
}

// Tetos para evitar que exemplos grandes ou numerosos pesem em toda leitura da
// coleção no banco.
const (
	MaxExamples         = 50
	MaxExampleBodyBytes = 1 << 20
)

// Example é uma resposta de exemplo salva com a requisição.
type Example struct {
	// ID some do JSON quando vazio: um exemplo sem identidade é o que chega
	// para ser criado (o POST de exemplos) ou o que sai numa exportação, e nos
	// dois casos um "id": "" só convida quem lê a tratá-lo como um id de verdade.
	ID         string            `json:"id,omitempty"`
	Name       string            `json:"name"`
	Status     int               `json:"status"`
	StatusText string            `json:"statusText,omitempty"`
	Headers    []shared.KeyValue `json:"headers"`
	Body       string            `json:"body,omitempty"`
	// Language é a dica de realce que o Postman grava: json, xml, html ou text.
	Language string `json:"language,omitempty"`
	// Method e URL retratam a requisição que produziu o exemplo.
	Method string `json:"method,omitempty"`
	URL    string `json:"url,omitempty"`
}

// Normalize põe a requisição na forma que o resto do sistema espera, e é para
// quem grava chamar: listas nunca nulas, o modo do corpo e o tipo de
// autenticação com os padrões de sempre, um corpo GraphQL que existe quando o
// modo é esse — para ninguém adiante precisar perguntar pelo ponteiro —, e os
// exemplos dentro dos tetos.
//
// Não recusa nada: o que passa do teto é cortado em silêncio. Avisar é com
// quem grava, que sabe a quem avisar; para isso basta comparar com MaxExamples
// e MaxExampleBodyBytes antes de chamar.
func (r *Request) Normalize() {
	r.Headers = shared.NonNil(r.Headers)
	r.Query = shared.NonNil(r.Query)
	r.PathVariables = shared.NonNil(r.PathVariables)
	r.Cookies = shared.NonNil(r.Cookies)
	if r.Body.Mode == "" {
		r.Body.Mode = BodyNone
	}
	if r.Body.Mode == BodyGraphQL && r.Body.GraphQL == nil {
		r.Body.GraphQL = &GraphQLBody{}
	}
	if r.Body.Mode == BodyGRPC && r.Body.GRPC == nil {
		r.Body.GRPC = &GRPCBody{}
	}
	if r.Auth.Type == "" {
		r.Auth.Type = AuthInherit
	}
	r.Examples = normalizeExamples(r.Examples)
}

// normalizeExamples aplica os tetos e devolve sempre uma lista nova: quem
// chamou pode ter copiado a requisição antes, e cortar um corpo na lista
// antiga mexeria nas duas cópias de uma vez.
func normalizeExamples(examples []Example) []Example {
	if len(examples) > MaxExamples {
		examples = examples[:MaxExamples]
	}
	out := make([]Example, len(examples))
	for i, e := range examples {
		e.Headers = shared.NonNil(e.Headers)
		e.Body = truncateText(e.Body, MaxExampleBodyBytes)
		out[i] = e
	}
	return out
}

// truncateText devolve s com no máximo limit bytes, sem partir um caractere ao
// meio: meio caractere é UTF-8 inválido, e o JSON o trocaria por um sinal de
// erro que a resposta original nunca teve. O recuo para a fronteira é de três
// bytes no máximo — o que falta num caractere de quatro —, para que um texto
// que não é UTF-8 não leve o corte até o começo.
func truncateText(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	if limit <= 0 {
		return ""
	}
	cut := limit
	for step := 0; step < utf8.UTFMax-1 && cut > 0 && !utf8.RuneStart(s[cut]); step++ {
		cut--
	}
	// A cópia solta o texto original: sem ela, o megabyte que ficou seguraria na
	// memória tudo o que foi cortado.
	return strings.Clone(s[:cut])
}
