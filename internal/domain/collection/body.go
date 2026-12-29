// Package collection define modelos de domínio para coleções de API, pastas,
// requisições, exemplos, corpos de requisição, esquemas de autenticação e opções de execução.
package collection

const (
	BodyNone      = "none"
	BodyRaw       = "raw"
	BodyForm      = "form"
	BodyMultipart = "multipart"
	BodyBinary    = "binary"
	BodyGraphQL   = "graphql"
	BodyGRPC      = "grpc"
)

// Tipos de campo de um corpo de formulário.
const (
	FieldText = "text"
	FieldFile = "file"
)

// BodyField é um campo de formulário. Type vazio equivale a FieldText, o que
// mantém legíveis os corpos gravados antes de existir campo de arquivo.
type BodyField struct {
	Key    string `json:"key"`
	Type   string `json:"type,omitempty"` // text | file
	Value  string `json:"value,omitempty"`
	FileID string `json:"fileId,omitempty"`
	// ContentType é o tipo de uma parte de multipart; vazio deixa o padrão.
	ContentType string `json:"contentType,omitempty"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
}

// IsFile diz se o campo carrega um arquivo em vez de texto.
func (f BodyField) IsFile() bool { return f.Type == FieldFile }

// Body descreve o corpo de uma requisição.
type Body struct {
	Mode string `json:"mode"` // none | raw | form | multipart | binary | graphql | grpc
	// Raw é o conteúdo literal quando Mode == BodyRaw.
	Raw string `json:"raw,omitempty"`
	// RawType define o Content-Type sugerido para o modo raw: json, text, xml, html, javascript.
	RawType string      `json:"rawType,omitempty"`
	Fields  []BodyField `json:"fields,omitempty"`
	// FileID é o arquivo enviado como corpo quando Mode == BodyBinary.
	FileID string `json:"fileId,omitempty"`
	// GraphQL é o corpo quando Mode == BodyGraphQL.
	GraphQL *GraphQLBody `json:"graphql,omitempty"`
	// GRPC é o corpo quando Mode == BodyGRPC.
	GRPC *GRPCBody `json:"grpc,omitempty"`
}

// GRPCBody descreve uma chamada gRPC. Payload permanece em texto para permitir
// variáveis {{...}} antes do unmarshal protobuf dinâmico.
type GRPCBody struct {
	Service      string   `json:"service,omitempty"`
	Method       string   `json:"method,omitempty"`
	Payload      string   `json:"payload,omitempty"`
	ProtoFileIDs []string `json:"protoFileIds,omitempty"`
}

// GraphQLBody é uma operação GraphQL. Variables fica como texto — o JSON que a
// pessoa digitou — porque as {{variáveis}} são resolvidas dentro dele antes de
// ele ser interpretado, e um objeto já decodificado não teria onde guardá-las.
type GraphQLBody struct {
	Query         string `json:"query"`
	Variables     string `json:"variables,omitempty"`
	OperationName string `json:"operationName,omitempty"`
}

// FileIDs lista os arquivos que este corpo referencia, sem repetir. Só o modo
// binário e os campos de formulário apontam para arquivo: uma operação GraphQL
// é texto do começo ao fim, e nada nela precisa ser procurado aqui.
func (b Body) FileIDs() []string {
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	add(b.FileID)
	for _, f := range b.Fields {
		if f.IsFile() {
			add(f.FileID)
		}
	}
	if b.GRPC != nil {
		for _, id := range b.GRPC.ProtoFileIDs {
			add(id)
		}
	}
	return out
}
