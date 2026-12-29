package postman

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// utf8BOM é a marca que editores do Windows põem no começo do arquivo e que o
// decodificador de JSON não aceita.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// converter acumula o que a leitura de um arquivo produz além da árvore: os
// avisos e a contagem de itens, que é o teto contra arquivos patológicos.
type converter struct {
	w         warnings
	itemCount int
	// resquiFiles liga a leitura de src com FileSrcPrefix, que só existe
	// na requisição que o próprio Resqui escreveu para um script. Num arquivo
	// importado ela fica desligada: um src vindo de fora não pode apontar para
	// um arquivo guardado aqui.
	resquiFiles bool
	// inferLanguage liga a dedução do tipo de um corpo raw sem
	// options.raw.language pelo conteúdo. Vale para arquivo importado — o
	// importador antigo já fazia assim, e a tela fica com o tipo certo —, não
	// para a requisição que volta de um script: lá o Postman envia text/plain
	// e o Resqui tem de enviar o mesmo.
	inferLanguage bool
	// unnamed conta as linhas com valor e sem nome (header, campo, variável)
	// do item em leitura; flushUnnamed transforma a conta num aviso só.
	unnamed int
	// locale é o de quem importa: os nomes que a conversão inventa para o
	// que veio sem nome viram nome na árvore e ficam gravados nele. Os
	// avisos não dependem dele — saem traduzidos depois (portable.Localize).
	// Vazio vale pt-BR.
	locale i18n.Locale
}

// defaultName é o nome dado ao que veio sem nome, no idioma de quem importa.
func (c *converter) defaultName(format string, args ...any) string {
	l := c.locale
	if l == "" {
		l = i18n.PtBR
	}
	return i18n.T(l, format, args...)
}

// errTooManyItems interrompe a leitura de um arquivo com itens demais.
var errTooManyItems = i18n.Errorf("a coleção do Postman passa de %d itens", MaxItems)

// Import traduz uma coleção Postman v2.0/v2.1 (também em envelope
// {"collection": ...}) para a árvore portátil, com nomes inventados em pt-BR
// (ver ImportLocalized). Só falha se a coleção inteira for ilegível; o resto
// vira aviso (slice nunca nil).
func Import(raw []byte) (portable.Collection, []portable.Warning, error) {
	return ImportLocalized(raw, i18n.PtBR)
}

// ImportLocalized é Import com os nomes inventados para o que veio sem nome
// ("requisição sem nome", "Exemplo 2") no idioma l: eles ficam gravados na
// coleção e aparecem na árvore. Os avisos saem em português no Message, como
// em Import, e se traduzem com portable.Localize.
func ImportLocalized(raw []byte, l i18n.Locale) (portable.Collection, []portable.Warning, error) {
	if err := checkShape(bytes.TrimPrefix(bytes.TrimSpace(raw), utf8BOM)); err != nil {
		return portable.Collection{}, nil, i18n.Errorf("ler a coleção do Postman: %w", err)
	}
	top, err := topLevel(raw, "collection")
	if err != nil {
		return portable.Collection{}, nil, i18n.Errorf("ler a coleção do Postman: %w", err)
	}

	// A v1 vem antes do nome: o arquivo v1 real não tem info, e a frase certa
	// para ele é a que diz o que fazer, não "não tem nome".
	var items []json.RawMessage
	if rawItems := bytes.TrimSpace(top["item"]); len(rawItems) == 0 || string(rawItems) == "null" {
		if len(bytes.TrimSpace(top["requests"])) > 0 {
			return portable.Collection{}, nil, i18n.New(
				"esta é uma coleção no formato antigo (v1) do Postman; exporte novamente escolhendo Collection v2.1")
		}
	} else if err := json.Unmarshal(rawItems, &items); err != nil {
		return portable.Collection{}, nil, i18n.New("a lista item da coleção do Postman não é uma lista")
	}

	var info struct {
		Name        pmText `json:"name"`
		Description pmText `json:"description"`
	}
	_ = json.Unmarshal(top["info"], &info)
	name := strings.TrimSpace(string(info.Name))
	if name == "" {
		return portable.Collection{}, nil, i18n.New("a coleção do Postman não tem nome")
	}

	c := &converter{inferLanguage: true, locale: l}
	authBlock, ok := readAuth(top["auth"])
	if !ok {
		c.warnUnreadableAuth("")
	}
	auth := authFromPostman(authBlock, collection.AuthNone, "", &c.w)

	behavior, invalid := readBehavior(top["protocolProfileBehavior"])
	if invalid {
		c.warnUnreadableBehavior("")
	}
	inherited := c.behavior(behavior, nil, "")
	opts := runOptions(inherited)

	events, unreadable := readEvents(top["event"])

	doc := portable.Collection{
		Format:      portable.Format,
		Name:        name,
		Description: string(info.Description),
		Auth:        &auth,
		Variables:   c.variables(top["variable"]),
		Options:     &opts,
		Scripts:     c.scripts(events, unreadable, ""),
	}
	// Na coleção, só o que tem efeito em cada requisição desce: as opções de
	// execução já ficaram nas da coleção.
	doc.Items, err = c.items(items, nil, behaviorOnlyPruning(inherited))
	if err != nil {
		return portable.Collection{}, nil, err
	}
	return doc, c.w.result(), nil
}

// topLevel lê o objeto do topo, sem a marca de BOM e sem o envelope da API do
// Postman ({"collection": ...}, {"environment": ...}).
func topLevel(raw []byte, envelope string) (map[string]json.RawMessage, error) {
	raw = bytes.TrimPrefix(bytes.TrimSpace(raw), utf8BOM)
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, err
	}
	if top == nil {
		return nil, i18n.New("o documento não é um objeto")
	}
	if inner := bytes.TrimSpace(top[envelope]); len(inner) > 0 && inner[0] == '{' && len(top) <= 2 {
		var innerMap map[string]json.RawMessage
		if json.Unmarshal(inner, &innerMap) == nil && innerMap != nil {
			return innerMap, nil
		}
	}
	return top, nil
}

// variables lê as variáveis da coleção. Valor que não é texto (número,
// booleano, objeto) guarda a forma JSON dele; o tipo secret vira a marca de
// segredo.
func (c *converter) variables(raw json.RawMessage) []shared.KeyValue {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		c.w.add(CodeVariableInvalid, "", "As variáveis da coleção não vieram numa lista e foram ignoradas.")
		return nil
	}
	out := make([]shared.KeyValue, 0, len(list))
	defer c.flushUnnamed("")
	for i, item := range list {
		var p pmParam
		if err := p.UnmarshalJSON(item); err != nil {
			c.w.add(CodeVariableInvalid, "", "A variável %d da coleção não pôde ser lida e foi ignorada.", i+1)
			continue
		}
		if strings.TrimSpace(p.Key) == "" {
			c.countUnnamed(p.Value)
			continue
		}
		out = append(out, shared.KeyValue{
			Key: p.Key, Value: p.Value, Description: p.Description,
			Enabled: !p.Disabled, Secret: p.Type == "secret",
		})
	}
	return out
}

// items percorre um nível de item[], na ordem do arquivo. parents são os nomes
// do caminho até aqui; inherited, o protocolProfileBehavior que desce das
// pastas de cima.
func (c *converter) items(raws []json.RawMessage, parents []string, inherited map[string]json.RawMessage) ([]portable.Node, error) {
	if len(parents) >= portable.MaxDepth {
		return nil, i18n.Errorf("a árvore da coleção do Postman passa de %d níveis de pastas", portable.MaxDepth)
	}
	out := make([]portable.Node, 0, len(raws))
	for i, raw := range raws {
		c.itemCount++
		if c.itemCount > MaxItems {
			return nil, errTooManyItems
		}
		var item pmItem
		if err := item.UnmarshalJSON(raw); err != nil {
			path := portable.JoinPath(append(slices.Clip(parents), guessName(raw, i))...)
			c.w.add(CodeItemInvalid, path, "%s, o item não pôde ser lido e foi ignorado.", c.w.where(path))
			continue
		}
		if item.IsFolder {
			node, err := c.folder(item, parents, inherited)
			if err != nil {
				return nil, err
			}
			out = append(out, node)
			continue
		}
		name := fallbackName(item.Name, c.defaultName("requisição sem nome"))
		path := portable.JoinPath(append(slices.Clip(parents), name)...)
		rawReq := bytes.TrimSpace(item.Request)
		if len(rawReq) == 0 || string(rawReq) == "null" {
			c.w.add(CodeItemEmpty, path, "%s, o item não é pasta nem requisição e foi ignorado.", c.w.where(path))
			continue
		}
		var req pmRequest
		if err := req.UnmarshalJSON(rawReq); err != nil {
			c.w.add(CodeItemInvalid, path, "%s, a requisição não pôde ser lida e foi ignorada.", c.w.where(path))
			continue
		}
		out = append(out, c.request(item, req, name, path, inherited))
	}
	return out, nil
}

// folder converte uma pasta e, por recursão, o que está dentro dela.
func (c *converter) folder(item pmItem, parents []string, inherited map[string]json.RawMessage) (portable.Node, error) {
	name := fallbackName(item.Name, c.defaultName("pasta sem nome"))
	names := append(slices.Clip(parents), name)
	path := portable.JoinPath(names...)
	if len(bytes.TrimSpace(item.Request)) > 0 && string(bytes.TrimSpace(item.Request)) != "null" {
		c.w.add(CodeItemRequestIgnored, path,
			"%s, o item tinha subitens e uma requisição; virou pasta, como no Postman, e a requisição foi ignorada.", c.w.where(path))
	}
	if item.AuthInvalid {
		c.warnUnreadableAuth(path)
	}
	if item.HasVariable {
		c.warnVariablesDropped(path)
	}
	auth := authFromPostman(item.Auth, collection.AuthInherit, path, &c.w)
	if item.BehaviorInvalid {
		c.warnUnreadableBehavior(path)
	}
	children, err := c.items(item.Children, names, c.behavior(item.Behavior, inherited, path))
	if err != nil {
		return portable.Node{}, err
	}
	return portable.Node{
		Type:        portable.TypeFolder,
		Name:        name,
		Description: item.Description,
		Auth:        &auth,
		Scripts:     c.scripts(item.Events, item.EventsDropped, path),
		Children:    children,
	}, nil
}

// request converte uma requisição.
func (c *converter) request(item pmItem, req pmRequest, name, path string, inherited map[string]json.RawMessage) portable.Node {
	r := c.requestFields(req, path)
	if item.HasVariable {
		c.warnVariablesDropped(path)
	}
	// O aplicativo guarda a descrição em request.description; item.description
	// é de outras ferramentas. Valem as duas formas, e a da requisição vence.
	description := r.Description
	switch {
	case description == "":
		description = item.Description
	case item.Description != "" && item.Description != description:
		c.w.add(CodeDescriptionDropped, path,
			"%s, o item tinha duas descrições; ficou a da requisição, e a do item foi ignorada.", c.w.where(path))
	}
	if item.BehaviorInvalid {
		c.warnUnreadableBehavior(path)
	}
	behavior := c.behavior(item.Behavior, inherited, path)
	c.checkPruning(r, behavior, path)
	node := portable.Node{
		Type:          portable.TypeRequest,
		Name:          name,
		Description:   description,
		Method:        r.Method,
		URL:           r.URL,
		Headers:       r.Headers,
		Query:         r.Query,
		PathVariables: r.PathVariables,
		Body:          &r.Body,
		Auth:          &r.Auth,
		Scripts:       c.scripts(item.Events, item.EventsDropped, path),
		Examples:      c.examples(item.Responses, item.ResponsesInvalid, path),
	}
	if opts := requestOptions(behavior); opts != (collection.RequestOptions{}) {
		node.Options = &opts
	}
	return node
}

// requestFields traduz o que é da requisição em si — o mesmo que
// pm.request.toJSON() carrega —, sem nome, scripts nem exemplos. É a parte
// comum à leitura de coleção e a RequestFromJSON.
func (c *converter) requestFields(req pmRequest, path string) collection.Request {
	url, query, pathVars := c.url(req.URL, path)
	if req.AuthInvalid {
		c.warnUnreadableAuth(path)
	}
	if len(req.Unsupported) > 0 {
		// São no máximo duas chaves (proxy e certificate): uma frase para
		// cada caso, porque a conjunção muda de uma língua para outra.
		if len(req.Unsupported) == 1 {
			c.w.add(CodeRequestUnsupported, path,
				"%s, %s da requisição não foi importado: no Resqui isso é configuração da máquina, não da coleção.",
				c.w.where(path), req.Unsupported[0])
		} else {
			c.w.add(CodeRequestUnsupported, path,
				"%s, %s e %s da requisição não foi importado: no Resqui isso é configuração da máquina, não da coleção.",
				c.w.where(path), strings.Join(req.Unsupported[:len(req.Unsupported)-1], " e "), req.Unsupported[len(req.Unsupported)-1])
		}
	}
	r := collection.Request{
		Description:   req.Description,
		Method:        req.Method,
		URL:           url,
		Headers:       c.keyValues(req.Header),
		Query:         query,
		PathVariables: pathVars,
		Body:          c.body(req.Body, path),
		Auth:          authFromPostman(req.Auth, collection.AuthInherit, path, &c.w),
	}
	c.flushUnnamed(path)
	return r
}

func (c *converter) warnUnreadableAuth(path string) {
	c.w.add(CodeAuthUnsupported, path,
		"%s, o bloco de autenticação não pôde ser lido e foi tratado como ausente (herdar).", c.w.where(path))
}

// countUnnamed conta uma linha sem nome que trazia valor. A linha toda em
// branco não conta: é o que sobra de uma tabela editada, não um dado.
func (c *converter) countUnnamed(val string) {
	if val != "" {
		c.unnamed++
	}
}

// flushUnnamed avisa, uma vez por item, das linhas sem nome descartadas.
func (c *converter) flushUnnamed(path string) {
	if c.unnamed == 0 {
		return
	}
	where := c.w.where(path)
	c.w.addMsg(CodeRowUnnamed, path, plural(c.unnamed,
		i18n.Errorf("%s, 1 linha sem nome (header, campo ou variável) foi ignorada.", where),
		i18n.Errorf("%s, %d linhas sem nome (headers, campos ou variáveis) foram ignoradas.", where, c.unnamed)))
	c.unnamed = 0
}

func (c *converter) warnVariablesDropped(path string) {
	c.w.add(CodeVariableDropped, path,
		"%s, as variáveis declaradas no item não foram importadas: o Postman também não as usa; só as da coleção valem.",
		c.w.where(path))
}

// url traduz a URL: o texto sem a query, a lista de parâmetros e as variáveis
// de caminho. Com o url em objeto, valem os componentes, como no Postman; o raw
// só é lido quando eles faltam.
func (c *converter) url(u pmURL, path string) (string, []shared.KeyValue, []shared.KeyValue) {
	var (
		base  string
		query []shared.KeyValue
	)
	if u.hasComponents() {
		parts := partsFromPostman(u)
		base = parts.base()
		query = queryRows(u.Query)
		raw := strings.TrimSpace(u.Raw)
		enabled := enabledPairs(u.Query)
		rebuilt := parts.String(enabled)
		// O raw pode trazer as variáveis de caminho já trocadas — é o que o
		// url.toString() do Postman produz, e o que volta de um script —, e
		// isso não é divergência.
		applied := applyPathVariables(parts, u.Variable).String(enabled)
		if raw != "" && raw != rebuilt && raw != applied {
			c.w.add(CodeURLRawIgnored, path,
				"%s, o texto da URL (%q) não bate com as partes dela; valeu %q, que é o que o Postman envia.",
				c.w.where(path), raw, rebuilt)
		}
	} else {
		var pairs []queryPair
		// Só os espaços da esquerda saem, como no parser do SDK: aparar a
		// direita faria a URL mudar a cada ida e volta (splitURL não apara).
		base, pairs = cutQuery(strings.TrimLeft(u.Raw, " \t\r\n"))
		if len(u.Query) > 0 {
			query = queryRows(u.Query)
		} else {
			for _, p := range pairs {
				if p.key == "" && p.value == "" {
					continue
				}
				query = append(query, shared.KeyValue{Key: p.key, Value: p.value, Enabled: true})
			}
		}
	}
	var vars []shared.KeyValue
	for _, v := range u.Variable {
		if strings.TrimSpace(v.Key) == "" {
			c.countUnnamed(v.Value)
			continue
		}
		vars = append(vars, shared.KeyValue{Key: v.Key, Value: v.Value, Description: v.Description, Enabled: !v.Disabled})
	}
	return base, query, completePathVariables(base, vars)
}

// queryRows traduz os parâmetros de query. Linha sem chave e sem valor (o
// pedaço vazio de "&&") não é parâmetro.
func queryRows(params pmParams) []shared.KeyValue {
	var out []shared.KeyValue
	for _, p := range params {
		if p.Key == "" && p.Value == "" {
			continue
		}
		out = append(out, shared.KeyValue{Key: p.Key, Value: p.Value, Description: p.Description, Enabled: !p.Disabled})
	}
	return out
}

// enabledPairs são os parâmetros que o Postman põe no raw: só os ligados, e
// "chave" sem "=" quando o valor é null.
func enabledPairs(params pmParams) []queryPair {
	var out []queryPair
	for _, p := range params {
		// A linha toda vazia não é parâmetro (ver queryRows) e não entra no
		// texto: sem isto, um "&" sobrando faria o raw parecer divergente.
		if p.Disabled || (p.Key == "" && p.Value == "") {
			continue
		}
		isNull := len(bytes.TrimSpace(p.ValueRaw)) == 0 || string(bytes.TrimSpace(p.ValueRaw)) == "null"
		out = append(out, queryPair{key: p.Key, value: p.Value, null: isNull})
	}
	return out
}

// keyValues traduz headers. Linha sem nome não é header: some, e é contada
// para o aviso.
func (c *converter) keyValues(params []pmParam) []shared.KeyValue {
	out := make([]shared.KeyValue, 0, len(params))
	for _, p := range params {
		if strings.TrimSpace(p.Key) == "" {
			c.countUnnamed(p.Value)
			continue
		}
		out = append(out, shared.KeyValue{Key: p.Key, Value: p.Value, Description: p.Description, Enabled: !p.Disabled})
	}
	return out
}

// body traduz o corpo.
func (c *converter) body(b *pmBody, path string) collection.Body {
	if b == nil {
		return collection.Body{Mode: collection.BodyNone}
	}
	var out collection.Body
	missingFiles := 0
	switch mode := strings.ToLower(strings.TrimSpace(string(b.Mode))); mode {
	case "":
		// Sem modo o Postman ignora o corpo inteiro.
		return collection.Body{Mode: collection.BodyNone}
	case "raw":
		out = collection.Body{Mode: collection.BodyRaw, Raw: string(b.Raw), RawType: c.rawLanguage(b.language(), string(b.Raw))}
	case "urlencoded":
		out = collection.Body{Mode: collection.BodyForm, Fields: c.formFields(b.URLEncoded, &missingFiles)}
	case "formdata":
		out = collection.Body{Mode: collection.BodyMultipart, Fields: c.formFields(b.FormData, &missingFiles)}
	case "file":
		// O modo existe aqui, mas o conteúdo não vem no export: fica esperando
		// que se escolha o arquivo.
		out = collection.Body{Mode: collection.BodyBinary}
		if c.resquiFiles {
			out.FileID = fileIDFromSrc(fileSrc(b.File))
		}
	case "graphql":
		var g pmGraphQL
		_ = json.Unmarshal(b.GraphQL, &g)
		out = collection.Body{Mode: collection.BodyGraphQL, GraphQL: &collection.GraphQLBody{
			Query:         string(g.Query),
			Variables:     graphqlVariables(g.Variables),
			OperationName: string(g.OperationName),
		}}
	default:
		if b.Raw == "" {
			c.w.add(CodeBodyModeUnknown, path, "%s, o corpo de modo %q não foi importado.", c.w.where(path), mode)
			return collection.Body{Mode: collection.BodyNone}
		}
		// O Postman trata modo desconhecido como raw; aqui também.
		c.w.add(CodeBodyModeUnknown, path, "%s, o corpo de modo %q foi importado como texto.", c.w.where(path), mode)
		out = collection.Body{Mode: collection.BodyRaw, Raw: string(b.Raw), RawType: c.rawLanguage(b.language(), string(b.Raw))}
	}
	switch {
	case out.Mode == collection.BodyBinary && out.FileID == "":
		c.w.add(CodeFileMissing, path,
			"%s, o corpo de arquivo veio sem o arquivo, que não faz parte do export: escolha-o antes de enviar.",
			c.w.where(path))
	case missingFiles > 0:
		where := c.w.where(path)
		c.w.addMsg(CodeFileMissing, path, plural(missingFiles,
			i18n.Errorf("%s, 1 campo de arquivo veio sem o arquivo, que não faz parte do export: escolha-o antes de enviar.", where),
			i18n.Errorf("%s, %d campos de arquivo vieram sem o arquivo, que não faz parte do export: escolha-o antes de enviar.", where, missingFiles)))
	}
	if b.Disabled {
		c.w.add(CodeBodyDisabled, path,
			"%s, o corpo estava desligado no Postman; o Resqui não tem essa marca e vai enviá-lo.", c.w.where(path))
	}
	return out
}

// formFields traduz os campos de um formulário. Um campo de arquivo chega sem
// arquivo — o export do Postman carrega o caminho na máquina de quem exportou,
// não o conteúdo —, mas o campo em si é preservado para bastar escolher o
// arquivo depois. O src não é aproveitado: um caminho de outra máquina não
// aponta para nada aqui.
func (c *converter) formFields(params pmParams, missingFiles *int) []collection.BodyField {
	out := make([]collection.BodyField, 0, len(params))
	for _, p := range params {
		if strings.TrimSpace(p.Key) == "" {
			c.countUnnamed(p.Value)
			continue
		}
		field := collection.BodyField{
			Key: p.Key, Value: p.Value, ContentType: p.ContentType,
			Description: p.Description, Enabled: !p.Disabled,
		}
		if p.Type == collection.FieldFile {
			field.Type, field.Value = collection.FieldFile, ""
			if c.resquiFiles {
				field.FileID = fileIDFromSrc(p.Src)
			}
			if field.FileID == "" {
				*missingFiles++
			}
		}
		out = append(out, field)
	}
	return out
}

// fileSrc tira o src do corpo de arquivo, que vem como {src} ou, no SDK,
// como o texto direto.
func fileSrc(raw json.RawMessage) json.RawMessage {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return raw
	}
	var f struct {
		Src json.RawMessage `json:"src"`
	}
	_ = json.Unmarshal(raw, &f)
	return f.Src
}

// rawLanguage traduz a linguagem declarada no Postman para o tipo do Resqui.
// Sem linguagem (ou com uma desconhecida), o Postman envia text/plain; na
// importação de arquivo o tipo é deduzido do conteúdo (ver inferLanguage), e
// na requisição de um script fica vazio, que o Resqui também envia como
// text/plain.
func (c *converter) rawLanguage(language, raw string) string {
	switch language {
	case "json", "xml", "html", "javascript", "text":
		return language
	case "graphql":
		return "json"
	}
	if !c.inferLanguage {
		return ""
	}
	trimmed := strings.TrimSpace(raw)
	if (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Valid([]byte(trimmed)) {
		return "json"
	}
	return "text"
}

// graphqlVariables devolve as variáveis de um corpo GraphQL como texto. O
// Postman grava texto — e ali dentro pode haver {{variável}} sem aspas, que
// não é JSON válido até o envio —, mas há quem grave o objeto: este vira o
// JSON dele, indentado, que é como a pessoa o escreveria.
func graphqlVariables(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] == '"' || string(raw) == "null" {
		return rawText(raw)
	}
	var b bytes.Buffer
	if json.Indent(&b, raw, "", "  ") != nil {
		return rawText(raw)
	}
	return b.String()
}

// scripts junta os eventos de um nível nas duas fases. Vários eventos da mesma
// fase rodam todos no Postman, na ordem do array: aqui viram um texto só, na
// mesma ordem. Script só com espaços — o exec [""] que todo export traz — não
// é script e não gera aviso.
func (c *converter) scripts(events pmEvents, unreadable int, path string) script.Scripts {
	if unreadable > 0 {
		where := c.w.where(path)
		c.w.addMsg(CodeScriptsDropped, path, plural(unreadable,
			i18n.Errorf("%s, 1 evento (script) não pôde ser lido e foi ignorado.", where),
			i18n.Errorf("%s, %d eventos (scripts) não puderam ser lidos e foram ignorados.", where, unreadable)))
	}
	var pre, test []string
	for _, e := range events {
		code := string(e.Script.Exec)
		empty := strings.TrimSpace(code) == ""
		listen := strings.ToLower(strings.TrimSpace(string(e.Listen)))
		switch {
		case e.Script.HasSrc:
			c.w.add(CodeScriptsDropped, path,
				"%s, o script de %s vem de um endereço externo (src), que o Resqui não busca, e não foi importado.",
				c.w.where(path), readablePhase(listen))
			continue
		case empty:
			continue
		case bool(e.Disabled):
			c.w.add(CodeScriptsDropped, path,
				"%s, o script de %s estava desligado no Postman e não foi importado.", c.w.where(path), readablePhase(listen))
			continue
		}
		switch listen {
		case script.PhasePreRequest:
			pre = append(pre, code)
		case script.PhaseTest:
			test = append(test, code)
		default:
			c.w.add(CodeScriptsDropped, path,
				"%s, o script do evento %q não foi importado: o Resqui só executa os de pré-requisição e de teste.",
				c.w.where(path), listen)
			continue
		}
		if e.Script.Packages > 0 {
			c.w.add(CodeScriptPackages, path,
				"%s, o script de %s usa pacotes da biblioteca do Postman (pm.require), que não existem fora dele.",
				c.w.where(path), readablePhase(listen))
		}
	}
	return script.Scripts{PreRequest: strings.Join(pre, "\n"), Test: strings.Join(test, "\n")}
}

// readablePhase dá nome à fase de um script na frase do aviso.
func readablePhase(listen string) error {
	switch listen {
	case script.PhasePreRequest:
		return i18n.New("pré-requisição")
	case script.PhaseTest:
		return i18n.New("teste")
	}
	// O nome do evento entre aspas, como veio: não há o que traduzir.
	return errors.New(strconv.Quote(listen))
}

// Chaves de protocolProfileBehavior que o Resqui entende. As quatro primeiras
// têm equivalente nas opções de execução; disableBodyPruning só decide um
// aviso, porque o Resqui envia o corpo sempre.
var behaviorKeys = []string{"followRedirects", "strictSSL", "protocolVersion", "disableCookies", "disableBodyPruning"}

// behavior funde o protocolProfileBehavior de um nível com o que vem de cima
// (o mais interno vence, chave por chave, como no Postman) e avisa uma vez, no
// nível em que aparecem, as chaves sem equivalente e os valores inválidos.
func (c *converter) behavior(own, inherited map[string]json.RawMessage, path string) map[string]json.RawMessage {
	if len(own) == 0 {
		return inherited
	}
	out := make(map[string]json.RawMessage, len(inherited)+len(own))
	for k, v := range inherited {
		out[k] = v
	}
	var ignored []string
	for key, val := range own {
		if !slices.Contains(behaviorKeys, key) || !validBehavior(key, val) {
			ignored = append(ignored, key)
			continue
		}
		out[key] = bytes.TrimSpace(val)
	}
	if len(ignored) > 0 {
		slices.Sort(ignored)
		c.w.add(CodeBehaviorUnsupported, path,
			"%s, as opções de protocolo %s não têm equivalente no Resqui (ou têm valor inválido) e não foram importadas.",
			c.w.where(path), strings.Join(ignored, ", "))
	}
	return out
}

func (c *converter) warnUnreadableBehavior(path string) {
	c.w.add(CodeBehaviorUnsupported, path,
		"%s, as opções de protocolo (protocolProfileBehavior) não vieram num objeto e foram ignoradas.", c.w.where(path))
}

// validBehavior confere o tipo do valor de uma chave conhecida.
func validBehavior(key string, val json.RawMessage) bool {
	v := string(bytes.TrimSpace(val))
	if key == "protocolVersion" {
		_, ok := httpVersionFromPostman(rawText(val))
		return ok
	}
	return v == "true" || v == "false"
}

// behaviorOnlyPruning é o que, do comportamento da coleção, desce para as
// requisições: as opções de execução já estão nas da coleção.
func behaviorOnlyPruning(b map[string]json.RawMessage) map[string]json.RawMessage {
	if v, ok := b["disableBodyPruning"]; ok {
		return map[string]json.RawMessage{"disableBodyPruning": v}
	}
	return nil
}

// httpVersionFromPostman traduz protocolVersion.
func httpVersionFromPostman(v string) (string, bool) {
	switch v {
	case "http1":
		return collection.HTTPVersion11, true
	case "http2":
		return collection.HTTPVersion2, true
	case "http3":
		// O Postman ainda não o escreve; num arquivo feito à mão, o pedido é
		// claro.
		return collection.HTTPVersion3, true
	case "auto":
		return collection.HTTPVersionAuto, true
	}
	return "", false
}

// runOptions aplica o comportamento da coleção sobre as opções padrão.
func runOptions(b map[string]json.RawMessage) collection.RunOptions {
	o := collection.DefaultRunOptions()
	r := requestOptions(b)
	return o.Merge(r)
}

// requestOptions traduz as quatro chaves com equivalente. strictSSL e
// disableCookies são o inverso de skipTlsVerify e cookieJar.
func requestOptions(b map[string]json.RawMessage) collection.RequestOptions {
	var o collection.RequestOptions
	boolOpt := func(key string) (bool, bool) {
		v, ok := b[key]
		if !ok {
			return false, false
		}
		return string(v) == "true", true
	}
	if v, ok := boolOpt("followRedirects"); ok {
		o.FollowRedirects = &v
	}
	if v, ok := boolOpt("strictSSL"); ok {
		inv := !v
		o.SkipTLSVerify = &inv
	}
	if v, ok := boolOpt("disableCookies"); ok {
		inv := !v
		o.CookieJar = &inv
	}
	if raw, ok := b["protocolVersion"]; ok {
		if v, ok := httpVersionFromPostman(rawText(raw)); ok {
			o.HTTPVersion = &v
		}
	}
	return o
}

// bodylessMethods são os métodos cujo corpo o Postman descarta no envio, a
// menos de disableBodyPruning.
var bodylessMethods = []string{"GET", "COPY", "HEAD", "PURGE", "UNLOCK"}

// checkPruning avisa da requisição que o Postman enviaria sem corpo e o
// Resqui envia com ele.
func (c *converter) checkPruning(r collection.Request, behavior map[string]json.RawMessage, path string) {
	if !slices.Contains(bodylessMethods, r.Method) || !hasBody(r.Body) {
		return
	}
	if string(behavior["disableBodyPruning"]) == "true" {
		return
	}
	c.w.add(CodeBodyPruned, path,
		"%s, a requisição %s tem corpo, que o Postman descarta no envio; o Resqui vai enviá-lo.", c.w.where(path), r.Method)
}

// hasBody diz se há corpo a enviar.
func hasBody(b collection.Body) bool {
	switch b.Mode {
	case collection.BodyRaw:
		return b.Raw != ""
	case collection.BodyForm, collection.BodyMultipart:
		return len(b.Fields) > 0
	case collection.BodyBinary:
		return true
	case collection.BodyGraphQL:
		return b.GraphQL != nil && b.GraphQL.Query != ""
	}
	return false
}

// framingHeaders descrevem o transporte de uma resposta gravada, não a
// resposta: o corpo do exemplo já está descomprimido e com outro tamanho, e
// servi-lo de novo com estes headers faria o cliente tentar descomprimir texto
// ou esperar bytes que não vêm.
var framingHeaders = []string{"content-length", "content-encoding", "transfer-encoding", "connection", "keep-alive"}

// examples traduz os exemplos salvos (response[]).
func (c *converter) examples(raws []json.RawMessage, invalid bool, path string) []collection.Example {
	if invalid {
		c.w.add(CodeExampleInvalid, path, "%s, os exemplos (response) não vieram numa lista e foram ignorados.", c.w.where(path))
	}
	if len(raws) == 0 {
		return nil
	}
	// O modelo guarda collection.MaxExamples por requisição; avisar evita
	// alocar e descartar o excedente em Normalize.
	if len(raws) > collection.MaxExamples {
		c.w.add(portable.CodeExamplesTruncated, path, "%s, só os primeiros %d de %d exemplos foram lidos.",
			c.w.where(path), collection.MaxExamples, len(raws))
		raws = raws[:collection.MaxExamples]
	}
	out := make([]collection.Example, 0, len(raws))
	var dropped []string
	cookies := 0
	for i, raw := range raws {
		var r pmResponse
		if err := json.Unmarshal(raw, &r); err != nil {
			c.w.add(CodeExampleInvalid, path, "%s, o exemplo %d não pôde ser lido e foi ignorado.", c.w.where(path), i+1)
			continue
		}
		e := collection.Example{
			Name:     fallbackName(string(r.Name), c.defaultName("Exemplo %d", i+1)),
			Status:   int(r.Code),
			Body:     string(r.Body),
			Language: string(r.Language),
			Headers:  []shared.KeyValue{},
		}
		e.Status, e.StatusText = exampleStatus(int(r.Code), string(r.Status))
		for _, h := range c.keyValues(r.Header) {
			if slices.Contains(framingHeaders, strings.ToLower(h.Key)) {
				dropped = append(dropped, h.Key)
				continue
			}
			e.Headers = append(e.Headers, h)
		}
		var list []json.RawMessage
		if json.Unmarshal(r.Cookie, &list) == nil && len(list) > 0 {
			cookies += len(list)
		}
		e.Method, e.URL = exampleRequest(r.OriginalRequest)
		out = append(out, e)
	}
	if len(dropped) > 0 {
		slices.Sort(dropped)
		c.w.add(CodeExampleHeadersDropped, path,
			"%s, os headers de transporte %s saíram dos exemplos: descrevem a resposta gravada, não a que seria servida.",
			c.w.where(path), strings.Join(slices.Compact(dropped), ", "))
	}
	c.flushUnnamed(path)
	if cookies > 0 {
		where := c.w.where(path)
		c.w.addMsg(CodeExampleCookiesDropped, path, plural(cookies,
			i18n.Errorf("%s, 1 cookie dos exemplos não foi importado.", where),
			i18n.Errorf("%s, %d cookies dos exemplos não foram importados.", where, cookies)))
	}
	return out
}

// exampleStatus separa código e frase. O Postman grava a frase sem o código
// ("Created"), mas há quem grave "201 Created"; sem código nenhum, 200.
func exampleStatus(code int, status string) (int, string) {
	status = strings.TrimSpace(status)
	num, rest, _ := strings.Cut(status, " ")
	if n, ok := statusCode(num); ok {
		if code == 0 {
			code = n
		}
		status = strings.TrimSpace(rest)
	}
	if code < 100 || code > 999 {
		code = 200
	}
	return code, status
}

func statusCode(s string) (int, bool) {
	if len(s) != 3 {
		return 0, false
	}
	n := 0
	for _, d := range s {
		if d < '0' || d > '9' {
			return 0, false
		}
		n = n*10 + int(d-'0')
	}
	return n, true
}

// exampleRequest tira método e URL da fotografia da requisição guardada com o
// exemplo. A URL vai inteira, com a query: é um retrato, não algo a editar.
func exampleRequest(raw json.RawMessage) (string, string) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return "", ""
	}
	if raw[0] == '"' {
		return "", rawText(raw)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return "", ""
	}
	var u pmURL
	_ = u.UnmarshalJSON(fields["url"])
	return strings.ToUpper(strings.TrimSpace(rawText(fields["method"]))), fullURL(u)
}

// fullURL é a URL inteira de um url do arquivo, como o Postman a enviaria.
func fullURL(u pmURL) string {
	if u.hasComponents() {
		return partsFromPostman(u).String(enabledPairs(u.Query))
	}
	return strings.TrimSpace(u.Raw)
}

// guessName tenta achar o nome de um item que não pôde ser lido, para o aviso
// dizer qual foi.
func guessName(raw json.RawMessage, i int) string {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) == nil {
		if name := strings.TrimSpace(rawText(fields["name"])); name != "" {
			return name
		}
	}
	return fmt.Sprintf("item %d", i+1)
}

// plural escolhe entre duas frases inteiras pela contagem, e não entre
// sujeitos: o verbo concorda com eles. As duas chegam prontas, como erros do
// i18n, para cada uma ter a sua entrada no catálogo; a regra de um contra
// muitos vale igual em inglês e em espanhol.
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
