package collection

import (
	"encoding/json"
	"fmt"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func encode(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("codificar: %v", err)
	}
	return string(b)
}

// decodeStrict falha em campos desconhecidos, como a API.
func decodeStrict(t *testing.T, raw string, dst any) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		t.Fatalf("decodificar %s: %v", raw, err)
	}
}

func roundTrip[T any](t *testing.T, val T, want string) {
	t.Helper()
	if got := encode(t, val); got != want {
		t.Errorf("JSON = %s\nqueria %s", got, want)
	}
	var got T
	decodeStrict(t, want, &got)
	if !reflect.DeepEqual(got, val) {
		t.Errorf("voltou %+v\nqueria %+v", got, val)
	}
}

// TestTimestampAcceptsDraft cobre o caso que quebrava a interface: uma
// requisição ainda não salva devolve os timestamps em branco ao servidor.
func TestTimestampAcceptsDraft(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"string vazia", `{"createdAt":"","updatedAt":""}`},
		{"nulo", `{"createdAt":null,"updatedAt":null}`},
		{"campos ausentes", `{}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var req Request
			if err := json.Unmarshal([]byte(c.raw), &req); err != nil {
				t.Fatalf("deveria aceitar %s: %v", c.name, err)
			}
			if !req.CreatedAt.IsZero() || !req.UpdatedAt.IsZero() {
				t.Errorf("timestamps deveriam ficar zerados: %v %v", req.CreatedAt, req.UpdatedAt)
			}
		})
	}
}

func TestTimestampRoundTrip(t *testing.T) {
	ts := time.Date(2026, 8, 26, 17, 30, 45, 0, time.UTC)
	original := Request{Name: "r", CreatedAt: shared.NewTimestamp(ts)}

	b, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	var got Request
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if !got.CreatedAt.Equal(ts) {
		t.Errorf("createdAt = %v, quer %v", got.CreatedAt, ts)
	}

	// Um instante zerado vira "" e sobrevive a uma nova ida e volta,
	// que é exatamente o ciclo que o frontend faz com um rascunho.
	zeroed, err := json.Marshal(Request{Name: "r"})
	if err != nil {
		t.Fatal(err)
	}
	var again Request
	if err := json.Unmarshal(zeroed, &again); err != nil {
		t.Fatalf("o que o servidor emite precisa ser aceito de volta: %v", err)
	}
}

func TestTimestampRejectsInvalidValue(t *testing.T) {
	var req Request
	err := json.Unmarshal([]byte(`{"createdAt":"ontem à tarde"}`), &req)
	if err == nil {
		t.Error("uma data sem sentido deveria ser recusada")
	}
}

func requireComparable[T comparable]() {}

// Opções e KeyValue são comparadas com == para detectar sobrescrita.
func TestOptionsRemainComparable(t *testing.T) {
	requireComparable[RunOptions]()
	requireComparable[RequestOptions]()
	// KeyValue também: listas de variáveis são comparadas linha a linha.
	requireComparable[shared.KeyValue]()
}

func fullRequest() Request {
	folderID := "f1"
	timeout := 5
	return Request{
		ID: "r1", CollectionID: "c1", FolderID: &folderID, Name: "Buscar pedido", Description: "Devolve um pedido.",
		Method: "post", URL: "{{baseUrl}}/pedidos/:id",
		Headers:       []shared.KeyValue{{Key: "X-Trace", Value: "1", Enabled: true}},
		Query:         []shared.KeyValue{{Key: "origem", Value: "app", Enabled: true}},
		PathVariables: []shared.KeyValue{{Key: "id", Value: "42", Enabled: true}},
		Cookies:       []shared.KeyValue{{Key: "sessao", Value: "x", Enabled: false}},
		Body: Body{
			Mode: BodyGraphQL, Raw: "guardado de quando era raw", RawType: "json",
			GraphQL: &GraphQLBody{Query: "{ ping }", Variables: "{}", OperationName: "Ping"},
		},
		Auth:    Auth{Type: AuthHawk, Params: map[string]string{"authId": "id", "algorithm": "sha256"}},
		Options: RequestOptions{TimeoutSeconds: &timeout},
		Scripts: script.Scripts{PreRequest: "antes()", Test: "depois()"},
		Examples: []Example{
			{ID: "e1", Name: "Achou", Status: 200, Headers: []shared.KeyValue{{Key: "Content-Type", Value: "application/json", Enabled: true}}, Body: `{"id":42}`},
			{ID: "e2", Name: "Não achou", Status: 404, Headers: []shared.KeyValue{}},
		},
		Position: 7,
	}
}

func TestRequestNormalize(t *testing.T) {
	t.Run("requisição em branco ganha a forma que a interface espera", func(t *testing.T) {
		var r Request
		r.Normalize()

		if r.Headers == nil || r.Query == nil || r.PathVariables == nil || r.Cookies == nil || r.Examples == nil {
			t.Errorf("nenhuma lista devia ficar nula: %+v", r)
		}
		if r.Body.Mode != BodyNone || r.Auth.Type != AuthInherit {
			t.Errorf("corpo %q e auth %q, queria none e inherit", r.Body.Mode, r.Auth.Type)
		}
		if r.Body.GraphQL != nil {
			t.Error("só o modo graphql ganha um corpo GraphQL")
		}
		// É no JSON que a lista nula machuca: `null` onde a interface espera `[]`.
		got := encode(t, r)
		for _, want := range []string{`"headers":[]`, `"query":[]`, `"pathVariables":[]`, `"cookies":[]`, `"examples":[]`} {
			if !strings.Contains(got, want) {
				t.Errorf("o JSON devia trazer %s: %s", want, got)
			}
		}
	})

	t.Run("o que já estava preenchido fica como está", func(t *testing.T) {
		r := fullRequest()
		r.Normalize()
		if want := fullRequest(); !reflect.DeepEqual(r, want) {
			t.Errorf("Normalize mexeu numa requisição que já estava em forma:\n got %+v\nquer %+v", r, want)
		}
	})

	t.Run("corpo graphql", func(t *testing.T) {
		filled := &GraphQLBody{Query: "{ ping }"}
		cases := []struct {
			name string
			body Body
			want *GraphQLBody
		}{
			{"modo graphql sem corpo ganha um vazio", Body{Mode: BodyGraphQL}, &GraphQLBody{}},
			{"modo graphql com corpo fica com o seu", Body{Mode: BodyGraphQL, GraphQL: filled}, filled},
			{"outro modo não ganha corpo graphql", Body{Mode: BodyRaw, Raw: "{}"}, nil},
			// Trocar de modo não joga fora a consulta: voltar para graphql a
			// encontra onde estava, como acontece com o raw.
			{"outro modo guarda a consulta que já tinha", Body{Mode: BodyRaw, GraphQL: filled}, filled},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				r := Request{Body: c.body}
				r.Normalize()
				if !reflect.DeepEqual(r.Body.GraphQL, c.want) {
					t.Errorf("GraphQL = %+v, queria %+v", r.Body.GraphQL, c.want)
				}
			})
		}
	})

	t.Run("no máximo MaxExamples exemplos, os primeiros", func(t *testing.T) {
		if MaxExamples != 50 {
			t.Fatalf("MaxExamples = %d; o combinado são 50", MaxExamples)
		}
		var r Request
		for i := range MaxExamples + 7 {
			r.Examples = append(r.Examples, Example{ID: fmt.Sprintf("e%d", i), Name: fmt.Sprintf("Exemplo %d", i)})
		}
		r.Normalize()
		if len(r.Examples) != MaxExamples {
			t.Fatalf("ficaram %d exemplos, o teto é %d", len(r.Examples), MaxExamples)
		}
		if r.Examples[0].ID != "e0" || r.Examples[MaxExamples-1].ID != fmt.Sprintf("e%d", MaxExamples-1) {
			t.Errorf("deviam ficar os primeiros, na ordem: de %q a %q", r.Examples[0].ID, r.Examples[MaxExamples-1].ID)
		}
	})

	t.Run("corpo de exemplo cortado em 1 MiB, sem partir caractere", func(t *testing.T) {
		if MaxExampleBodyBytes != 1<<20 {
			t.Fatalf("MaxExampleBodyBytes = %d; o combinado é 1 MiB", MaxExampleBodyBytes)
		}
		atLimit := strings.Repeat("a", MaxExampleBodyBytes)
		// O "é" ocupa dois bytes e fica a cavalo do limite: cortar no byte
		// certo deixaria meio caractere no fim.
		straddling := strings.Repeat("a", MaxExampleBodyBytes-1) + "é" + strings.Repeat("b", 100)
		r := Request{Examples: []Example{
			{ID: "pequeno", Body: `{"id":1}`},
			{ID: "no limite", Body: atLimit},
			{ID: "grande", Body: atLimit + "sobra"},
			{ID: "a cavalo", Body: straddling},
		}}
		r.Normalize()

		want := map[string]int{
			"pequeno": len(`{"id":1}`), "no limite": MaxExampleBodyBytes, "grande": MaxExampleBodyBytes,
			"a cavalo": MaxExampleBodyBytes - 1,
		}
		for _, e := range r.Examples {
			if len(e.Body) != want[e.ID] {
				t.Errorf("%s: o corpo ficou com %d bytes, queria %d", e.ID, len(e.Body), want[e.ID])
			}
			if !utf8.ValidString(e.Body) {
				t.Errorf("%s: o corte deixou UTF-8 inválido", e.ID)
			}
		}
	})

	t.Run("headers de exemplo nunca nulos", func(t *testing.T) {
		r := Request{Examples: []Example{{ID: "e1"}}}
		r.Normalize()
		if r.Examples[0].Headers == nil {
			t.Error("a lista de headers do exemplo devia sair vazia, e não nula")
		}
	})

	t.Run("chamar duas vezes dá no mesmo", func(t *testing.T) {
		r := Request{Body: Body{Mode: BodyGraphQL}, Examples: []Example{{ID: "e1", Body: strings.Repeat("a", MaxExampleBodyBytes+1)}}}
		r.Normalize()
		first := encode(t, r)
		r.Normalize()
		if second := encode(t, r); second != first {
			t.Error("a segunda chamada mudou o que a primeira tinha deixado pronto")
		}
	})

	t.Run("não corta os exemplos de uma cópia feita antes", func(t *testing.T) {
		// Copiar a requisição copia a fatia, não os exemplos: se Normalize
		// cortasse no lugar, a cópia perderia o corpo junto.
		large := strings.Repeat("a", MaxExampleBodyBytes+10)
		r := Request{Examples: []Example{{ID: "e1", Body: large}}}
		copied := r
		r.Normalize()
		if len(copied.Examples[0].Body) != len(large) || copied.Examples[0].Headers != nil {
			t.Error("Normalize alterou os exemplos da cópia")
		}
	})
}

func TestFolderNormalize(t *testing.T) {
	headers := []shared.KeyValue{{Key: "X-Area", Value: "pedidos", Enabled: true}}
	cases := []struct {
		name   string
		folder Folder
		want   Folder
	}{
		{
			// É o caso de toda pasta gravada antes de existir o campo: ela
			// herdava, e tem de continuar herdando.
			"pasta sem auth herda",
			Folder{Name: "Pedidos"},
			Folder{Name: "Pedidos", Headers: []shared.KeyValue{}, Auth: Auth{Type: AuthInherit}},
		},
		{
			"auth escolhida fica",
			Folder{Name: "Pedidos", Headers: headers, Auth: Auth{Type: AuthBearer, Token: "{{token}}"}},
			Folder{Name: "Pedidos", Headers: headers, Auth: Auth{Type: AuthBearer, Token: "{{token}}"}},
		},
		{
			// Sem autenticação é uma escolha, e corta a herança: não pode ser
			// confundida com "ninguém disse nada".
			"none não vira inherit",
			Folder{Headers: headers, Auth: Auth{Type: AuthNone}, Scripts: script.Scripts{Test: "depois()"}},
			Folder{Headers: headers, Auth: Auth{Type: AuthNone}, Scripts: script.Scripts{Test: "depois()"}},
		},
		{
			"tipo vazio com parâmetros preenchidos herda sem perdê-los",
			Folder{Auth: Auth{Username: "ana", Params: map[string]string{"realm": "api"}}},
			Folder{Headers: []shared.KeyValue{}, Auth: Auth{Type: AuthInherit, Username: "ana", Params: map[string]string{"realm": "api"}}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.folder.Normalize()
			if !reflect.DeepEqual(c.folder, c.want) {
				t.Errorf("got %+v\nquer %+v", c.folder, c.want)
			}
			c.folder.Normalize()
			if !reflect.DeepEqual(c.folder, c.want) {
				t.Errorf("a segunda chamada mudou o resultado: %+v", c.folder)
			}
		})
	}
}

func TestTruncateText(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		limit int
		want  string
	}{
		{"cabe", "abc", 3, "abc"},
		{"vazio", "", 0, ""},
		{"só ASCII", "abcdef", 4, "abcd"},
		{"limite zero", "abc", 0, ""},
		{"dois bytes a cavalo do limite", "abcé", 4, "abc"},
		{"dois bytes terminando no limite", "abé!", 4, "abé"},
		{"três bytes, limite no segundo", "a€b", 2, "a"},
		{"três bytes, limite no terceiro", "a€b", 3, "a"},
		{"três bytes, cabe inteiro", "a€b", 4, "a€"},
		{"quatro bytes, limite no último", "a😀b", 4, "a"},
		{"quatro bytes, cabe inteiro", "a😀b", 5, "a😀"},
		// Sem começo de caractere por perto, o recuo para em três bytes: o
		// corte tem de ficar junto do limite, e não correr até o início.
		{"não é UTF-8", strings.Repeat("\x80", 8), 6, strings.Repeat("\x80", 3)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := truncateText(c.text, c.limit)
			if got != c.want {
				t.Errorf("truncateText(%q, %d) = %q, queria %q", c.text, c.limit, got, c.want)
			}
			if len(got) > c.limit {
				t.Errorf("o resultado tem %d bytes, mais que o limite de %d", len(got), c.limit)
			}
		})
	}
}

// FileIDs alimenta a coleta de arquivos órfãos.
func TestBodyFileIDsWithNewFields(t *testing.T) {
	body := Body{
		Mode:   BodyGraphQL,
		FileID: "binario",
		Fields: []BodyField{
			{Key: "foto", Type: FieldFile, FileID: "foto", ContentType: "image/png", Enabled: true},
			{Key: "outra", Type: FieldFile, FileID: "foto", Enabled: false},
			{Key: "texto", Value: "oi", FileID: "ignorado", ContentType: "text/plain", Enabled: true},
		},
		GraphQL: &GraphQLBody{Query: "{ ping }", Variables: `{"fileId": "nao-e-arquivo"}`},
	}
	if got, want := body.FileIDs(), []string{"binario", "foto"}; !slices.Equal(got, want) {
		t.Errorf("FileIDs() = %v, queria %v", got, want)
	}
	if got := (Body{Mode: BodyGraphQL, GraphQL: &GraphQLBody{Query: "{ ping }"}}).FileIDs(); len(got) != 0 {
		t.Errorf("um corpo GraphQL não referencia arquivo: %v", got)
	}
	grpcBody := Body{
		Mode: BodyGRPC,
		GRPC: &GRPCBody{Service: "pkg.Svc", Method: "Call", ProtoFileIDs: []string{"proto-1", "proto-1", "", "proto-2"}},
	}
	if got, want := grpcBody.FileIDs(), []string{"proto-1", "proto-2"}; !slices.Equal(got, want) {
		t.Errorf("gRPC FileIDs() = %v, queria %v", got, want)
	}
	reqGRPC := Request{Body: Body{Mode: BodyGRPC}}
	reqGRPC.Normalize()
	if reqGRPC.Body.GRPC == nil {
		t.Error("Normalize deveria inicializar Body.GRPC quando Mode == BodyGRPC")
	}
}

func FuzzTruncateText(f *testing.F) {
	for _, s := range []string{"", "abc", "abcé", "a€b", "a😀b", "é", "€€€€", strings.Repeat("\x80", 8), "a\xffb\xfe"} {
		for _, limit := range []int{-1, 0, 1, 2, 3, 4, 5, 9} {
			f.Add(s, limit)
		}
	}
	f.Fuzz(func(t *testing.T, s string, limit int) {
		got := truncateText(s, limit)
		if !strings.HasPrefix(s, got) {
			t.Fatalf("truncateText(%q, %d) = %q, que não é um começo do original", s, limit, got)
		}
		if len(s) <= limit && got != s {
			t.Fatalf("truncateText(%q, %d) = %q: o que cabe não devia ser cortado", s, limit, got)
		}
		if len(got) > max(limit, 0) {
			t.Fatalf("truncateText(%q, %d) = %q, maior que o limite", s, limit, got)
		}
		if len(s) > limit && len(got) < limit-(utf8.UTFMax-1) {
			t.Fatalf("truncateText(%q, %d) = %q: recuou mais do que um caractere pede", s, limit, got)
		}
		if utf8.ValidString(s) && !utf8.ValidString(got) {
			t.Fatalf("truncateText(%q, %d) = %q: o corte partiu um caractere", s, limit, got)
		}
	})
}

func TestSanitizedKnowsHTTPVersions(t *testing.T) {
	cases := map[string]string{
		HTTPVersionAuto: HTTPVersionAuto,
		HTTPVersion11:   HTTPVersion11,
		HTTPVersion2:    HTTPVersion2,
		HTTPVersion3:    HTTPVersion3,
		"":              HTTPVersionAuto,
		"http9":         HTTPVersionAuto,
	}
	for version, want := range cases {
		if got := (RunOptions{HTTPVersion: version}).Sanitized().HTTPVersion; got != want {
			t.Errorf("Sanitized com %q = %q, quer %q", version, got, want)
		}
	}
}

func TestCollectionTrusted(t *testing.T) {
	cases := []struct {
		origin string
		want   bool
	}{
		{"", true},
		{OriginMCP, false},
		{"desconhecida", false},
		{" ", false},
	}
	for _, c := range cases {
		if got := (Collection{Origin: c.origin}).Trusted(); got != c.want {
			t.Errorf("Collection{Origin: %q}.Trusted() = %v, quer %v", c.origin, got, c.want)
		}
	}
}

func TestCollectionOriginInJSON(t *testing.T) {
	marked := Collection{
		ID: "c1", Name: "Do agente", Auth: Auth{Type: AuthNone},
		Headers: []shared.KeyValue{}, Variables: []shared.KeyValue{}, Options: DefaultRunOptions(),
		Origin: OriginMCP,
	}
	roundTrip(t, marked,
		`{"id":"c1","name":"Do agente","auth":{"type":"none"},"headers":[],"variables":[],`+
			`"options":{"timeoutSeconds":30,"followRedirects":true,"skipTlsVerify":false,"httpVersion":"auto","cookieJar":false},`+
			`"scripts":{},"origin":"mcp","createdAt":"","updatedAt":""}`)

	if got := encode(t, Collection{Name: "Minha"}); strings.Contains(got, "origin") {
		t.Errorf("coleção confiável não deveria levar origin no JSON: %s", got)
	}
}
