// Package openapi traduz documentos OpenAPI 3.x e Swagger 2.0 para a árvore
// portátil do Resqui (internal/adapter/outbound/format/portable), sem depender
// de banco nem de HTTP.
package openapi

import (
	"slices"
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// OpenAPI 3.x e Swagger 2.0 compartilham o mesmo conversor, divergindo em URL
// base, corpo, respostas e autenticação. Nada some em silêncio: o que não cabe
// no modelo ou está ilegível gera um aviso com código estável.

// Códigos dos avisos da importação de OpenAPI (ver portable.Warning). São
// estáveis: a interface e os testes contam com eles.
const (
	// CodeServerMissing: o documento não diz onde a API mora; {{baseUrl}} ficou vazia.
	CodeServerMissing = "server.missing"
	// CodeServerRelative: a URL base não tem esquema e host — o basePath sem
	// host do swaggo, um servidor `/api/v3` —, e a requisição não executa
	// enquanto {{baseUrl}} não for completada.
	CodeServerRelative = "server.relative"
	// CodeServersAsEnvironments: vários servidores viraram um ambiente cada.
	CodeServersAsEnvironments = "server.environments"
	// CodeCredentialsEmpty: as credenciais entraram como variáveis vazias.
	CodeCredentialsEmpty = "auth.credentials-empty"
	// CodeOAuthUnsupported: esquema de segurança sem equivalente no Resqui
	// (openIdConnect, mutualTLS, http com esquema desconhecido); a requisição
	// ficou sem essa autenticação, ou com a parte dela que coube.
	CodeOAuthUnsupported = "auth.unsupported"
	// CodeOAuthFlows: o esquema OAuth 2.0 declara vários fluxos, e só um
	// virou a autenticação.
	CodeOAuthFlows = "auth.oauth2-flows"
	// CodeSecurityPartial: a operação exige vários esquemas juntos, e só o
	// primeiro virou a autenticação dela.
	CodeSecurityPartial = "auth.partial"
	// CodeFileMissing: campo de arquivo sem o arquivo.
	CodeFileMissing = "body.file-missing"
	// CodeBodyContentTypes: o corpo aceita vários tipos de mídia, e só um foi
	// importado.
	CodeBodyContentTypes = "body.content-types"
	// CodeBodyExampleTruncated: o corpo gerado a partir do schema passou do
	// orçamento de tamanho e foi cortado.
	CodeBodyExampleTruncated = "body.example-truncated"
	// CodePathVariableEmpty: parâmetro de caminho sem exemplo; o valor ficou
	// para ser preenchido.
	CodePathVariableEmpty = "path-variable.empty"
	// CodeExternalRef: $ref para outro arquivo, que não é seguido.
	CodeExternalRef = "ref.external"
	// CodeCallbacksDropped: callbacks não viram requisição.
	CodeCallbacksDropped = "callback.dropped"
	// CodeWebhooksDropped: webhooks não viram requisição.
	CodeWebhooksDropped = "webhook.dropped"
	// CodeOperationInvalid: uma operação (ou um caminho inteiro) não é um
	// objeto e não pôde virar requisição.
	CodeOperationInvalid = "operation.invalid"
	// CodeOperationFieldInvalid: campos de uma operação com tipo inesperado,
	// ignorados; a requisição foi criada com o resto.
	CodeOperationFieldInvalid = "operation.field-invalid"
)

// DefaultName é o nome da coleção quando o documento não tem info.title. Fica
// exportado para quem chama poder trocá-lo por algo melhor que conheça — o
// nome do arquivo, por exemplo.
const DefaultName = "API sem nome"

// httpMethods são as chaves de um path item que viram requisição.
var httpMethods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

// conversion acumula o resultado e o que não coube no modelo do resqui.
type conversion struct {
	root    *orderedObject
	swagger bool // Swagger 2.0; o resto é OpenAPI 3.x

	variables []shared.KeyValue
	usedNames map[string]bool

	schemes       map[string]*orderedObject // esquemas de segurança já resolvidos
	primaryScheme string                    // esquema que virou a autenticação da coleção

	// credentials conta as variáveis de credencial criadas para só emitir o
	// aviso quando houver alguma.
	credentials int
	// unsupported guarda, por código e esquema, o aviso do que da autenticação
	// não coube: o mesmo esquema é visto em cada operação que o exige, e o
	// aviso sai uma vez só.
	unsupported map[string]portable.Warning
	// collectionPathVars junta os {{nome}} no meio de um segmento que ficaram sem
	// valor; esses são variáveis da coleção, e o aviso é um só.
	collectionPathVars map[string]bool
	externalRefs       map[string]bool
	externalExamples   int
	callbacks          int
	files              int
	budgetLeft         int
	// exhausted diz que o orçamento da importação acabou em algum ponto: o que
	// veio depois ficou vazio, e o aviso do documento diz isso uma vez.
	exhausted bool
	// droppedNoBudget conta os itens que perderam corpo ou exemplos depois
	// que o orçamento esgotou; eles entram no aviso do documento, e não um a um.
	droppedNoBudget  int
	memo             map[string]memoEntry
	contractRefCache map[string]cachedContractRef

	itemWarnings []portable.Warning

	// usedKeys são as chaves de operação já dadas (OperationKey), para
	// a segunda operação com a mesma chave ganhar uma distinta.
	usedKeys map[string]int

	// locale é o de quem importa: o que a conversão inventa e grava como
	// dado — o nome da API sem título, o do servidor sem descrição, a
	// descrição das opções de uma variável, os valores de exemplo — aparece
	// na tela com esse idioma. Os avisos não dependem dele: saem traduzidos
	// depois (portable.Localize). Vazio vale pt-BR.
	locale i18n.Locale
}

// defaultText escreve, no idioma de quem importa, um texto que a conversão
// inventa e grava na coleção.
func (c *conversion) defaultText(format string, args ...any) string {
	l := c.locale
	if l == "" {
		l = i18n.PtBR
	}
	return i18n.T(l, format, args...)
}

// DefaultNameIn é DefaultName no idioma l: o nome que ImportLocalized dá à
// coleção sem título, e o que quem chama compara para trocá-lo por um melhor.
func DefaultNameIn(l i18n.Locale) string {
	return i18n.T(l, DefaultName)
}

// Import traduz OpenAPI 3.x ou Swagger 2.0 (JSON/YAML) para a árvore portátil,
// com textos inventados em pt-BR (ver ImportLocalized). Os avisos nunca são
// nil; erros são sempre de conteúdo do documento.
func Import(raw []byte) (portable.Collection, []portable.Warning, error) {
	return ImportLocalized(raw, i18n.PtBR)
}

// ImportLocalized é Import com o que a conversão inventa e grava na coleção
// no idioma l. Os avisos saem em português no Message, como em Import, e se
// traduzem com portable.Localize.
func ImportLocalized(raw []byte, l i18n.Locale) (portable.Collection, []portable.Warning, error) {
	tree, err := readDocument(raw)
	if err != nil {
		return portable.Collection{}, nil, i18n.Errorf("ler o documento OpenAPI: %w", err)
	}
	root := asObject(tree)
	if root == nil {
		return portable.Collection{}, nil, i18n.New("o documento OpenAPI não é um objeto")
	}
	paths := root.obj("paths")
	if paths.size() == 0 {
		return portable.Collection{}, nil, i18n.New(
			"o documento OpenAPI não descreve nenhum caminho em \"paths\"")
	}

	c := &conversion{
		root:               root,
		swagger:            root.text("swagger") != "",
		usedNames:          map[string]bool{},
		unsupported:        map[string]portable.Warning{},
		collectionPathVars: map[string]bool{},
		externalRefs:       map[string]bool{},
		budgetLeft:         totalBudget,
		memo:               map[string]memoEntry{},
		contractRefCache:   map[string]cachedContractRef{},
		usedKeys:           map[string]int{},
		locale:             l,
	}
	c.readSecuritySchemes(paths)

	// baseUrl é a primeira variável, e as do servidor vêm logo depois: é a
	// ordem em que alguém as procura na lista.
	base, serverVars, environments := c.servers()
	c.setVar("baseUrl", base)
	for _, v := range serverVars {
		c.setVarWithDesc(v.Key, v.Value, v.Description)
	}

	info := root.obj("info")
	col := portable.Collection{
		Format:       portable.Format,
		Name:         fallbackName(info.text("title"), c.defaultText(DefaultName)),
		Description:  info.text("description"),
		Environments: environments,
		Items:        c.convertPaths(paths),
	}
	// O {{x}} no meio de um trecho que nenhuma operação preencheu entra vazio
	// na coleção, para aparecer na lista de variáveis; o aviso continua.
	pending := sortedKeys(c.collectionPathVars)
	for _, name := range pending {
		c.setVar(name, "")
	}
	for _, name := range pending {
		c.collectionPathVars[name] = true
	}
	auth := c.collectionAuth()
	col.Auth = &auth
	col.Variables = c.variables

	warnings := c.documentWarnings(base)
	return col, append(warnings, c.itemWarnings...), nil
}

// warn registra um aviso de um item da árvore. A frase vira erro do i18n
// (portable.NewWarning), para sair depois no idioma de quem importou; o
// formato chega aqui sempre literal, que é a chave do catálogo.
func (c *conversion) warn(code, where, format string, args ...any) {
	c.warnMsg(code, where, i18n.Errorf(format, args...))
}

// warnMsg é o warn de uma frase já escolhida entre singular e plural.
func (c *conversion) warnMsg(code, where string, msg error) {
	c.itemWarnings = append(c.itemWarnings, portable.NewWarning(code, where, msg))
}

// convertPaths percorre os caminhos e as operações na ordem do arquivo e
// agrupa as operações por tag, que é como a própria documentação se organiza.
func (c *conversion) convertPaths(paths *orderedObject) []portable.Node {
	groups := map[string][]portable.Node{}
	order := []string{}
	ungrouped := []portable.Node{}

	for _, path := range paths.keysList {
		item := c.follow(paths.get(path))
		if item == nil {
			c.warn(CodeOperationInvalid, path, "O caminho %s não é um objeto e foi ignorado.", path)
			continue
		}
		for _, key := range item.keysList {
			method := strings.ToLower(key)
			if !slices.Contains(httpMethods, method) {
				continue
			}
			label := strings.ToUpper(method) + " " + path
			op := asObject(item.get(key))
			if op == nil {
				c.warn(CodeOperationInvalid, label, "A operação %s não é um objeto e foi ignorada.", label)
				continue
			}
			tags := asStrings(op.get("tags"))
			tag := ""
			if len(tags) > 0 {
				tag = strings.TrimSpace(tags[0])
			}
			name := operationName(path, method, op)
			where := portable.JoinPath(name)
			if tag != "" {
				where = portable.JoinPath(tag, name)
			}
			o := &operation{path: path, method: method, label: label, item: item, op: op, where: where}
			node := c.convertOperation(o, name)

			if tag == "" {
				// Operação sem tag não ganha pasta: ela fica na raiz, como está no arquivo.
				ungrouped = append(ungrouped, node)
				continue
			}
			if _, seen := groups[tag]; !seen {
				order = append(order, tag)
			}
			groups[tag] = append(groups[tag], node)
		}
	}

	out := make([]portable.Node, 0, len(order)+len(ungrouped))
	for _, tag := range c.tagOrder(order) {
		out = append(out, portable.Node{
			Type:        portable.TypeFolder,
			Name:        tag,
			Description: c.tagDescription(tag),
			Children:    groups[tag],
		})
	}
	return append(out, ungrouped...)
}

// tagOrder põe primeiro as tags declaradas em "tags", na ordem em que o
// documento as declara, e depois as que só aparecem nas operações.
func (c *conversion) tagOrder(seen []string) []string {
	remaining := map[string]bool{}
	for _, tag := range seen {
		remaining[tag] = true
	}
	out := make([]string, 0, len(seen))
	for _, raw := range c.root.list("tags") {
		name := asObject(raw).text("name")
		if remaining[name] {
			out = append(out, name)
			delete(remaining, name)
		}
	}
	for _, tag := range seen {
		if remaining[tag] {
			out = append(out, tag)
			delete(remaining, tag)
		}
	}
	return out
}

func (c *conversion) tagDescription(name string) string {
	for _, raw := range c.root.list("tags") {
		if tag := asObject(raw); tag.text("name") == name {
			return tag.text("description")
		}
	}
	return ""
}

// operation é o contexto de uma operação em conversão.
type operation struct {
	path, method string
	label        string // "GET /casos/{id}", como o documento a identifica
	item, op     *orderedObject
	where        string // caminho do item na árvore, para os avisos
	// invalid são os campos com tipo inesperado, avisados juntos no fim.
	// São erros, e não texto, porque um deles ("parameters do caminho") é
	// frase do Resqui e tem de sair no idioma de quem lê o aviso; os nomes de
	// campo do OpenAPI saem como estão (docField).
	invalid []error
}

// docField é o nome de um campo como o documento o escreve
// ("tags", "parameters[2]"): não se traduz, e por isso não é do i18n.
type docField string

func (f docField) Error() string { return string(f) }

// fieldList junta os campos inválidos com ", " para entrarem no aviso
// como um argumento só. Expõe cada um em Unwrap para i18n.Localize trocar,
// no texto dela, os que são do i18n pela tradução.
type fieldList []error

func (l fieldList) Error() string {
	parts := make([]string, len(l))
	for i, f := range l {
		parts[i] = f.Error()
	}
	return strings.Join(parts, ", ")
}

func (l fieldList) Unwrap() []error { return l }

// fieldRules define o tipo esperado de cada campo da operação. Campos com
// tipo inesperado são ignorados com aviso em vez de descartar a operação.
var fieldRules = []struct{ field, kind string }{
	{"summary", "texto"}, {"description", "texto"}, {"operationId", "texto"},
	{"tags", "lista-ou-texto"}, {"consumes", "lista-ou-texto"}, {"produces", "lista-ou-texto"},
	{"parameters", "lista"}, {"security", "lista"}, {"servers", "lista"},
	{"requestBody", "objeto"}, {"responses", "objeto"}, {"callbacks", "objeto"},
}

func checkFields(op *orderedObject) []error {
	var invalid []error
	for _, rule := range fieldRules {
		v, ok := op.values[rule.field]
		if !ok || v == nil {
			continue
		}
		_, isObj := v.(*orderedObject)
		_, isList := v.([]any)
		valid := true
		switch rule.kind {
		case "texto":
			valid = !isObj && !isList
		case "lista-ou-texto":
			valid = isList || (!isObj && !isList)
		case "lista":
			valid = isList
		case "objeto":
			valid = isObj
		}
		if !valid {
			invalid = append(invalid, docField(rule.field))
		}
	}
	return invalid
}

// convertOperation monta a requisição de um método de um caminho.
func (c *conversion) convertOperation(o *operation, name string) portable.Node {
	o.invalid = checkFields(o.op)
	params := c.operationParams(o)

	reqURL, pathVars := c.operationURL(o, params)
	node := portable.Node{
		Type:          portable.TypeRequest,
		Name:          name,
		Description:   operationDescription(o),
		Method:        strings.ToUpper(o.method),
		URL:           reqURL,
		PathVariables: pathVars,
		SourceKey:     c.uniqueKey(OperationKey(o.method, o.path)),
	}

	for _, p := range params {
		in := strings.ToLower(p.text("in"))
		if in != "query" && in != "header" && in != "cookie" {
			continue
		}
		if in == "header" && c.isAuthHeader(p.text("name")) {
			continue // já entra pela autenticação; mandar duas vezes é erro
		}
		for _, kv := range c.paramRows(p, in) {
			switch in {
			case "query":
				node.Query = append(node.Query, kv)
			case "header":
				node.Headers = append(node.Headers, kv)
			case "cookie":
				node.Cookies = append(node.Cookies, kv)
			}
		}
	}

	body, extras := c.operationBody(o, params)
	node.Body = &body
	node.Headers = append(node.Headers, extras...)
	if accept := c.operationAccept(o.op); accept != "" {
		node.Headers = append(node.Headers, shared.KeyValue{Key: "Accept", Value: accept, Enabled: true})
	}

	auth, cookie := c.operationAuth(o)
	node.Auth = &auth
	if cookie != nil {
		node.Cookies = append(node.Cookies, *cookie)
	}
	node.Examples = c.responseExamples(o, node.Method, reqURL)
	node.Contract = c.operationContract(o, params, node.SourceKey)

	if cb := o.op.obj("callbacks"); cb != nil {
		c.callbacks += cb.size()
	}
	if len(o.invalid) > 0 {
		c.warn(CodeOperationFieldInvalid, o.where,
			"A operação %s tem campos com tipo inesperado (%s), que foram ignorados.",
			o.label, slices.Clone(fieldList(o.invalid)))
	}
	return node
}

// OperationKey identifica uma operação pelo método em maiúsculas e pelo caminho
// sem nomes de parâmetros ("GET /pets/{}"), permitindo sincronizar a mesma
// requisição entre versões do documento (mantendo id, abas, histórico e fluxos).
func OperationKey(method, path string) string {
	var b strings.Builder
	b.Grow(len(method) + 1 + len(path))
	b.WriteString(strings.ToUpper(method))
	b.WriteByte(' ')
	for {
		openIdx := strings.IndexByte(path, '{')
		if openIdx < 0 {
			break
		}
		closeIdx := strings.IndexByte(path[openIdx:], '}')
		if closeIdx < 0 {
			break
		}
		b.WriteString(path[:openIdx+1])
		b.WriteByte('}')
		path = path[openIdx+closeIdx+1:]
	}
	b.WriteString(path)
	return b.String()
}

// UnreadableOperations retorna um filtro para chaves de operação que estavam no
// documento mas falharam na leitura (operação ou caminho não é objeto, ou
// $ref externo). Devolve nil se todas foram lidas.
//
// Usado pela sincronização para recusar o documento em vez de apagar
// requisições durante uma edição incompleta (o sufixo " #n" é ignorado).
func UnreadableOperations(warnings []portable.Warning) func(key string) bool {
	ops, paths := map[string]bool{}, map[string]bool{}
	for _, w := range warnings {
		if w.Code != CodeOperationInvalid {
			continue
		}
		// O aviso da operação tem o rótulo "GET /caminho"; o do caminho
		// inteiro, só o caminho — que pode até ter espaço no meio, por isso
		// o que vem antes do primeiro espaço só conta se for um método.
		if method, path, ok := strings.Cut(w.Path, " "); ok && slices.Contains(httpMethods, strings.ToLower(method)) {
			ops[OperationKey(method, path)] = true
			continue
		}
		paths[keyPath(OperationKey("", w.Path))] = true
	}
	if len(ops) == 0 && len(paths) == 0 {
		return nil
	}
	return func(key string) bool {
		key, _, _ = strings.Cut(key, " #")
		return ops[key] || paths[keyPath(key)]
	}
}

// keyPath é a parte da chave de operação depois do método.
func keyPath(key string) string {
	_, path, _ := strings.Cut(key, " ")
	return path
}

// uniqueKey devolve a chave como veio na primeira vez e, a partir da
// segunda, com " #n". Duas operações só colidem num documento que o próprio
// OpenAPI proíbe (/pets/{id} e /pets/{petId} no mesmo método), mas a
// sincronização precisa de chaves distintas para não fundir as duas numa
// requisição só; a ordem do documento decide qual fica com a chave limpa.
func (c *conversion) uniqueKey(key string) string {
	c.usedKeys[key]++
	if n := c.usedKeys[key]; n > 1 {
		return key + " #" + strconv.Itoa(n)
	}
	return key
}

// operationName prefere o resumo, que é o que a documentação mostra na lista.
func operationName(path, method string, op *orderedObject) string {
	name := ""
	if isScalarText(op.get("summary")) {
		name = strings.TrimSpace(op.text("summary"))
	}
	if name == "" && isScalarText(op.get("operationId")) {
		name = strings.TrimSpace(op.text("operationId"))
	}
	if name == "" {
		name = strings.ToUpper(method) + " " + path
	}
	if asBool(op.get("deprecated")) {
		name += " (obsoleto)"
	}
	return name
}

// operationDescription é o texto que documenta a requisição: o da operação e,
// sem ele, o do caminho, que no OpenAPI 3 vale para todas as operações dele.
func operationDescription(o *operation) string {
	for _, src := range []*orderedObject{o.op, o.item} {
		if v := src.get("description"); isScalarText(v) {
			if d := strings.TrimSpace(textOf(v)); d != "" {
				return d
			}
		}
	}
	return ""
}

// isScalarText diz se o valor serve como texto: um objeto ou uma lista no
// lugar de um resumo não vira nome de requisição.
func isScalarText(v any) bool {
	switch v.(type) {
	case *orderedObject, []any:
		return false
	}
	return true
}

// setVar registra uma variável da coleção. O primeiro valor encontrado
// vence: uma variável que já ganhou valor não é zerada pelo próximo uso dela.
func (c *conversion) setVar(name, val string) {
	c.setVarWithDesc(name, val, "")
}

func (c *conversion) setVarWithDesc(name, val, desc string) {
	if name == "" || c.usedNames[name] {
		return
	}
	c.usedNames[name] = true
	c.variables = append(c.variables, shared.KeyValue{
		Key: name, Value: val, Description: desc, Enabled: true,
	})
	delete(c.collectionPathVars, name)
}

// documentWarnings monta os avisos que valem para o arquivo inteiro. Vêm
// antes dos avisos de item, porque são os que mudam o que fazer primeiro.
func (c *conversion) documentWarnings(base string) []portable.Warning {
	warnings := []portable.Warning{}
	// A frase chega pronta, como erro do i18n: cada chamada tem o texto
	// literal, que é a chave do catálogo.
	addWarning := func(code string, msg error) {
		warnings = append(warnings, portable.NewWarning(code, "", msg))
	}

	switch {
	case strings.TrimSpace(base) == "":
		addWarning(CodeServerMissing, i18n.New(
			"O documento não informa o servidor da API: defina {{baseUrl}} nas variáveis da coleção ou em um ambiente."))
	case !isAbsoluteURL(c.expandVars(base)):
		addWarning(CodeServerRelative, i18n.Errorf(
			"O documento informa só o caminho base (%s), sem o endereço do servidor: complete {{baseUrl}} com o esquema e o host (por exemplo, http://localhost:8080%s) antes de executar.",
			base, strings.TrimSuffix(base, "/")))
	}
	if n := len(c.root.list("servers")); n > 1 {
		addWarning(CodeServersAsEnvironments, i18n.Errorf(
			"O documento traz %d servidores: cada um virou um ambiente, com o seu {{baseUrl}}.", n))
	}
	if c.exhausted {
		// Uma frase inteira para cada caso, em vez do parêntese opcional
		// colado no fim: o fim da frase muda de lugar de uma língua para outra.
		switch c.droppedNoBudget {
		case 0:
			addWarning(CodeBodyExampleTruncated, i18n.Errorf(
				"O documento passou do limite de tamanho que a importação gera ou copia (%d elementos): exemplos e valores longos que vieram depois desse ponto ficaram vazios.",
				totalBudget))
		case 1:
			addWarning(CodeBodyExampleTruncated, i18n.Errorf(
				"O documento passou do limite de tamanho que a importação gera ou copia (%d elementos): exemplos e valores longos que vieram depois desse ponto ficaram vazios (1 requisição foi afetada).",
				totalBudget))
		default:
			addWarning(CodeBodyExampleTruncated, i18n.Errorf(
				"O documento passou do limite de tamanho que a importação gera ou copia (%d elementos): exemplos e valores longos que vieram depois desse ponto ficaram vazios (%d requisições foram afetadas).",
				totalBudget, c.droppedNoBudget))
		}
	}
	if c.credentials > 0 {
		addWarning(CodeCredentialsEmpty, i18n.New(
			"As credenciais entraram como variáveis vazias: preencha-as na coleção ou em um ambiente antes de executar."))
	}
	for _, key := range sortedKeys(c.unsupported) {
		warnings = append(warnings, c.unsupported[key])
	}
	if c.files > 0 {
		addWarning(CodeFileMissing, plural(c.files,
			i18n.New("1 campo de arquivo veio sem o arquivo, que não faz parte do documento: escolha-o antes de enviar."),
			i18n.Errorf("%d campos de arquivo vieram sem o arquivo, que não faz parte do documento: escolha-o antes de enviar.", c.files)))
	}
	if len(c.collectionPathVars) > 0 {
		names := make([]string, 0, len(c.collectionPathVars))
		for _, name := range sortedKeys(c.collectionPathVars) {
			names = append(names, "{{"+name+"}}")
		}
		addWarning(CodePathVariableEmpty, i18n.Errorf(
			"Parâmetros no meio de um trecho do caminho, sem exemplo, viraram %s; defina-os na coleção ou em um ambiente.",
			strings.Join(names, ", ")))
	}
	if names := sortedKeys(c.externalRefs); len(names) > 0 {
		list := strings.Join(names, ", ")
		addWarning(CodeExternalRef, plural(len(names),
			i18n.Errorf("1 referência aponta para outro arquivo (%s), que não é seguida: o que dependia dela ficou em branco.", list),
			i18n.Errorf("%d referências apontam para outro arquivo (%s), que não é seguida: o que dependia dela ficou em branco.", len(names), list)))
	}
	if c.externalExamples > 0 {
		addWarning(CodeExternalRef, plural(c.externalExamples,
			i18n.New("1 exemplo ficou de fora porque o conteúdo está num endereço externo (externalValue), que não é buscado."),
			i18n.Errorf("%d exemplos ficaram de fora porque o conteúdo está num endereço externo (externalValue), que não é buscado.", c.externalExamples)))
	}
	if c.callbacks > 0 {
		addWarning(CodeCallbacksDropped, plural(c.callbacks,
			i18n.New("1 callback não foi importado: são chamadas que a API faz, e não que ela recebe."),
			i18n.Errorf("%d callbacks não foram importados: são chamadas que a API faz, e não que ela recebe.", c.callbacks)))
	}
	if n := c.root.obj("webhooks").size(); n > 0 {
		addWarning(CodeWebhooksDropped, plural(n,
			i18n.New("1 webhook não foi importado: são chamadas que a API faz, e não que ela recebe."),
			i18n.Errorf("%d webhooks não foram importados: são chamadas que a API faz, e não que ela recebe.", n)))
	}
	return warnings
}

// expandVars troca os {{nome}} pelos valores das variáveis da coleção,
// só para conferir se a URL base é absoluta.
func (c *conversion) expandVars(s string) string {
	for _, v := range c.variables {
		s = strings.ReplaceAll(s, "{{"+v.Key+"}}", v.Value)
	}
	return s
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for name := range m {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// plural escolhe entre duas frases inteiras pela contagem: o verbo concorda
// com o sujeito, e cada frase tem a sua entrada no catálogo. A regra de um
// contra muitos vale igual em inglês e em espanhol.
func plural(n int, one, many error) error {
	if n == 1 {
		return one
	}
	return many
}

func fallbackName(name, fallback string) string {
	if strings.TrimSpace(name) == "" {
		return fallback
	}
	return name
}
