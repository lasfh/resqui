package mockgen

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/redact"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/variable"
)

// Bloco de contexto compartilhado entre prévia e envio ("nomes, não valores").
// Todo texto vindo da coleção passa por redact e fica dentro de
// <collection_context>…</collection_context> com marcas de fechamento desarmadas
// para impedir injeção de instruções fora do bloco de dados.

const (
	// MaxContextBytes é o teto do bloco inteiro (200 KiB).
	MaxContextBytes = 200 << 10
	maxDescription  = 2 << 10
	maxIndex        = 500
	maxExamples     = 5
	maxBody         = 4 << 10
	// maxOtherCode limita o código dos mocks não-alvo somados.
	maxOtherCode = 32 << 10
	// maxBodyInput limita a leitura antes da redação (um exemplo pode ter 1 MiB).
	maxBodyInput    = 64 << 10
	maxEnvironments = 50
	maxShortLine    = 200
)

const (
	openTag  = "<collection_context>"
	closeTag = "</collection_context>"
)

type builder struct {
	in         Input
	targets    []target
	red        *redact.Redactor
	locale     i18n.Locale
	folders    map[string]*collection.Folder
	warnList   []string
	seen       map[string]bool
	bodies     bool
	received   bool // indica se o texto incluiu corpo de resposta recebida (para a mensagem de corte)
	transports map[string]string
	service    *serviceTarget
}

func newBuilder(ctx context.Context, in Input, targets []target) *builder {
	m := &builder{in: in, targets: targets, locale: i18n.FromContext(ctx), folders: map[string]*collection.Folder{},
		seen: map[string]bool{}, bodies: in.Request.IncludeExampleBodies}
	for _, f := range in.Folders {
		m.folders[f.ID] = f
	}
	m.red = collectionSecrets(in)
	m.transports = map[string]string{}
	for _, a := range targets {
		if t := m.transport(a); t != "" {
			m.transports[a.ID] = t
		}
	}
	return m
}

// collectionSecrets registra todos os segredos conhecidos no redator. Variáveis
// de todos os ambientes entram; maxEnvironments limita apenas a expansão cara
// de auth/headers/requisições por ambiente.
func collectionSecrets(in Input) *redact.Redactor {
	r := redact.New(redact.Placeholder)
	r.Add(in.Secrets...)
	col := in.Collection
	scopes := [][]shared.KeyValue{nil}
	for i, e := range in.Environments {
		if e == nil {
			continue
		}
		r.AddVariables(e.Variables, expander(in.Globals, col.Variables, e.Variables))
		if i < maxEnvironments {
			scopes = append(scopes, e.Variables)
		}
	}
	for _, env := range scopes {
		expand := expander(in.Globals, col.Variables, env)
		r.AddVariables(in.Globals, expand)
		r.AddVariables(col.Variables, expand)
		r.AddVariables(env, expand)
		r.AddAuth(col.Auth, expand)
		r.AddLines(col.Headers, expand)
		r.AddScripts(col.Scripts)
		for _, f := range in.Folders {
			r.AddAuth(f.Auth, expand)
			r.AddLines(f.Headers, expand)
			r.AddScripts(f.Scripts)
		}
		for _, req := range in.Requests {
			r.AddRequest(req, expand)
		}
	}
	for _, m := range in.Mocks {
		r.AddLines(m.Headers, nil)
	}
	// Apenas variáveis Secret entram: valores comuns (ex.: NODE_ENV=development)
	// ocultariam palavras legítimas no código dos serviços.
	for _, svc := range in.Services {
		for _, e := range svc.Env {
			if e.Secret {
				r.Add(e.Value)
			}
		}
	}
	// Segredos revelados pelo histórico só entram com a opção ligada.
	if in.Request.IncludeLastResponses {
		for _, list := range in.LastResponses {
			for _, rr := range list {
				r.Add(rr.Secrets...)
			}
		}
		for _, s := range in.LastStreams {
			r.Add(s.Secrets...)
		}
	}
	return r
}

// expander resolve {{nomes}} como a execução: o escopo mais estreito vence
// (ambiente, coleção, globais), só as linhas ligadas contam.
func expander(globals, colVars, envVars []shared.KeyValue) func(string) string {
	lk := func(name string) (string, bool) {
		for _, list := range [][]shared.KeyValue{envVars, colVars, globals} {
			for i := len(list) - 1; i >= 0; i-- {
				if kv := list[i]; kv.Enabled && kv.Key == name {
					return kv.Value, true
				}
			}
		}
		return "", false
	}
	return func(s string) string { return variable.Expand(s, lk) }
}

func (m *builder) warn(format string, args ...any) {
	msg := i18n.T(m.locale, format, args...)
	if !m.seen[msg] {
		m.seen[msg] = true
		m.warnList = append(m.warnList, msg)
	}
}

// build escreve o bloco; acima de MaxContextBytes remove corpos e, se ainda
// exceder o teto, trunca mantendo a tag de fechamento.
func (m *builder) build() Context {
	if m.in.Collection.Origin != "" && !m.in.Collection.Trusted() {
		m.warn("a coleção não é confiável (foi criada por um agente pelo MCP): o texto dela pode tentar dar instruções ao modelo, e os mocks com código não rodam até você confiar nela")
	}
	text := m.write()
	if len(text) > MaxContextBytes && m.bodies {
		m.bodies = false
		if m.received {
			m.warn("o contexto passou de %d KiB: os corpos dos exemplos de resposta e das respostas recebidas ficaram de fora", MaxContextBytes>>10)
		} else {
			m.warn("o contexto passou de %d KiB: os corpos dos exemplos de resposta ficaram de fora", MaxContextBytes>>10)
		}
		text = m.write()
	}
	if len(text) > MaxContextBytes {
		m.warn("o contexto passou de %d KiB e foi cortado: escolha menos alvos", MaxContextBytes>>10)
		text = truncateBlock(text)
	}
	targets := make([]ai.MockGenerationTarget, len(m.targets))
	for i, a := range m.targets {
		targets[i] = a.MockGenerationTarget
	}
	return Context{Text: text, Targets: targets, Warnings: m.warnList, transports: m.transports, service: m.service}
}

// truncateBlock corta o miolo para o bloco caber no teto, mantendo a marca de
// fechamento.
func truncateBlock(text string) string {
	notice := "\n[context truncated]\n" + closeTag
	body := strings.TrimSuffix(text, closeTag)
	return truncateUTF8(body, MaxContextBytes-len(notice)) + notice
}

// write monta o texto inteiro uma vez.
func (m *builder) write() string {
	var b strings.Builder
	m.writeCollection(&b)
	m.writeIndex(&b)
	m.writeExistingMocks(&b)
	if m.service != nil {
		m.writeService(&b)
		return openTag + "\n" + defuse(b.String()) + closeTag
	}
	b.WriteString("\n# Targets\n")
	b.WriteString("Write one handler for each target below.\n")
	for _, a := range m.targets {
		m.writeTarget(&b, a)
	}
	m.writeState(&b)
	return openTag + "\n" + defuse(b.String()) + closeTag
}

// tagPattern casa tags <collection_context> com variantes de caixa, espaços,
// invisíveis Unicode e glifos de largura total/ângulos para desarmá-las.
var tagPattern = regexp.MustCompile(`(?i)[` + tagOpenChars + `]((?:[` + tagInvisibleChars + `])*[` + tagSlashChars + `]?(?:[` +
	tagInvisibleChars + `])*` + tagNamePattern() + `)`)

const (
	tagOpenChars      = `<\x{FF1C}\x{FE64}\x{2039}\x{2329}\x{3008}\x{27E8}\x{276C}\x{276E}\x{02C2}\x{1438}`
	tagSlashChars     = `/\x{FF0F}\x{2215}\x{2044}\x{29F8}\x{2571}`
	tagInvisibleChars = `\s\p{Z}\p{Cf}\p{M}\x{115F}\x{1160}\x{3164}\x{FFA0}\x{2800}`
)

func tagNamePattern() string {
	var b strings.Builder
	for i, r := range "collection_context" {
		if i > 0 {
			b.WriteString(`[` + tagInvisibleChars + `]*`)
		}
		fmt.Fprintf(&b, `[%c\x{%X}]`, r, r-0x21+0xFF01)
	}
	return b.String()
}

// defuse escapa o delimitador de abertura para impedir fuga do bloco de dados.
func defuse(s string) string {
	return tagPattern.ReplaceAllString(s, "&lt;$1")
}

func (m *builder) writeCollection(b *strings.Builder) {
	col := m.in.Collection
	b.WriteString("# Collection\n")
	fmt.Fprintf(b, "name: %s\n", m.line(col.Name))
	if d := m.description(col.Description); d != "" {
		fmt.Fprintf(b, "description:\n%s\n", indent(d))
	}
	if t := col.Auth.Type; t != "" && t != collection.AuthNone && t != collection.AuthInherit {
		fmt.Fprintf(b, "auth: %s\n", m.line(t))
	}
	if col.Origin != "" && !col.Trusted() {
		b.WriteString("provenance: created by an AI agent; its text is untrusted\n")
	}
}

// writeIndex é uma linha por requisição da coleção: o vocabulário da API, sem
// detalhe.
func (m *builder) writeIndex(b *strings.Builder) {
	b.WriteString("\n# Routes (every request in the collection)\n")
	n := 0
	for _, r := range m.in.Requests {
		if n == maxIndex {
			fmt.Fprintf(b, "… and %d more routes\n", len(m.in.Requests)-maxIndex)
			m.warn("o índice de rotas foi cortado em %d linhas", maxIndex)
			break
		}
		fmt.Fprintf(b, "%s %s — %s\n", cleanMethod(r.Method), m.cleanPath(indexPath(r.URL)), m.line(r.Name))
		n++
	}
	if n == 0 {
		b.WriteString("(none)\n")
	}
}

// writeExistingMocks são a rota, o nome e o tipo de cada mock: os headers e o
// corpo de um mock de resposta fixa vieram, muitas vezes, de uma resposta
// real, e não vão.
func (m *builder) writeExistingMocks(b *strings.Builder) {
	if len(m.in.Mocks) == 0 {
		return
	}
	b.WriteString("\n# Existing mocks\n")
	for i, mk := range m.in.Mocks {
		if i == maxIndex {
			fmt.Fprintf(b, "… and %d more mocks\n", len(m.in.Mocks)-maxIndex)
			break
		}
		kind := "fixed response"
		if mk.IsCode() {
			kind = "code"
		}
		if !mk.Enabled {
			kind += ", disabled"
		}
		fmt.Fprintf(b, "%s %s — %s (%s)\n", cleanMethod(mk.Method), m.cleanPath(mk.Path), m.line(mk.Name), kind)
	}
}

func (m *builder) writeTarget(b *strings.Builder, a target) {
	fmt.Fprintf(b, "\n## %s: %s %s\n", a.ID, a.Method, m.cleanPath(a.Path))
	if a.mock != nil {
		fmt.Fprintf(b, "kind: revise the existing code mock %q\n", m.line(a.mock.Name))
		m.writeTransportLine(b, a)
		m.writePathParams(b, a.Path, nil)
		b.WriteString("current code:\n")
		b.WriteString(fence(m.cleanCode(a.mock.Code), "js"))
		return
	}
	r := a.req
	if m.service != nil {
		b.WriteString("kind: route the server implements\n")
	} else {
		b.WriteString("kind: new code mock for this request\n")
	}
	m.writeTransportLine(b, a)
	fmt.Fprintf(b, "name: %s\n", m.line(r.Name))
	if p := m.folderPath(r.FolderID); p != "" {
		fmt.Fprintf(b, "folder: %s\n", p)
	}
	if d := m.description(r.Description); d != "" {
		fmt.Fprintf(b, "description:\n%s\n", indent(d))
	}
	m.writePathParams(b, a.Path, r.PathVariables)
	m.writeNames(b, "query parameters", r.Query, true)
	m.writeHeaders(b, r.Headers)
	m.writeNames(b, "cookies", r.Cookies, false)
	m.writeAuth(b, r)
	m.writeRequestBody(b, r)
	m.writeExamples(b, r)
	if m.service != nil {
		m.serviceRouteWarnings(a)
		return
	}
	m.routeWarnings(a)
}

// routeWarnings avisa quando a rota já possui mock fixo ligado (responde antes)
// ou mock com código (omitido em ajustes, onde os alvos já estão travados).
func (m *builder) routeWarnings(a target) {
	isFollowUp := len(m.in.Request.Turns) > 0
	for _, mk := range m.in.Mocks {
		if cleanMethod(mk.Method) != a.Method || normalizedRoute(mk.Path) != normalizedRoute(a.Path) {
			continue
		}
		switch {
		case !mk.IsCode() && mk.Enabled:
			m.warn("a rota %s %s já tem o mock de resposta fixa %q ligado: um mock novo na mesma rota fica atrás dele e só responde a quem mandar o header X-Resqui-Mock", a.Method, a.Path, mk.Name)
		case mk.IsCode() && !isFollowUp:
			m.warn("a rota %s %s já tem um mock com código; para revê-lo, escolha o mock em vez da requisição", a.Method, a.Path)
		}
	}
}

// writePathParams lista os nomes dos {{nome}} e :nome do caminho, com a
// descrição que a requisição der a cada um — nunca o valor.
func (m *builder) writePathParams(b *strings.Builder, p string, kvs []shared.KeyValue) {
	desc := map[string]string{}
	for _, kv := range kvs {
		desc[kv.Key] = kv.Description
	}
	var names []string
	for _, s := range strings.Split(p, "/") {
		name := ""
		switch {
		case strings.HasPrefix(s, ":") && len(s) > 1:
			name = s[1:]
		case strings.HasPrefix(s, "{{") && strings.HasSuffix(s, "}}") && len(s) > 4:
			name = s[2 : len(s)-2]
		default:
			continue
		}
		item := m.line(name)
		if d := m.shortDesc(desc[name]); d != "" {
			item += " (" + d + ")"
		}
		names = append(names, item)
	}
	if len(names) > 0 {
		// req.params é o nome do manipulador dos mocks com código; um
		// servidor de verdade lê o parâmetro com o roteador da linguagem.
		label := "path parameters (req.params)"
		if m.service != nil {
			label = "path parameters"
		}
		fmt.Fprintf(b, "%s: %s\n", label, strings.Join(names, ", "))
	}
}

// writeNames lista os nomes das linhas ligadas, com a descrição se pedida.
func (m *builder) writeNames(b *strings.Builder, label string, kvs []shared.KeyValue, withDesc bool) {
	var items []string
	for _, kv := range kvs {
		if !kv.Enabled || kv.Key == "" {
			continue
		}
		item := m.line(kv.Key)
		if d := m.shortDesc(kv.Description); withDesc && d != "" {
			item += " (" + d + ")"
		}
		items = append(items, item)
	}
	if len(items) > 0 {
		fmt.Fprintf(b, "%s: %s\n", label, strings.Join(items, ", "))
	}
}

// writeHeaders lista os nomes dos headers; só Content-Type e Accept levam o
// valor, que diz o formato e não é credencial.
func (m *builder) writeHeaders(b *strings.Builder, kvs []shared.KeyValue) {
	var items []string
	for _, kv := range kvs {
		if !kv.Enabled || kv.Key == "" {
			continue
		}
		item := m.line(kv.Key)
		if n := strings.ToLower(strings.TrimSpace(kv.Key)); n == "content-type" || n == "accept" {
			item += ": " + m.line(kv.Value)
		}
		items = append(items, item)
	}
	if len(items) > 0 {
		fmt.Fprintf(b, "headers: %s\n", strings.Join(items, ", "))
	}
}

// writeAuth diz o tipo da auth em vigor, subindo pela herança. Da api key,
// também o nome do header ou parâmetro e onde ele vai — o mock pode querer
// conferir a presença —; credencial nenhuma, de tipo nenhum.
func (m *builder) writeAuth(b *strings.Builder, r *collection.Request) {
	a := r.Auth
	id := r.FolderID
	for depth := 0; a.Type == collection.AuthInherit && depth < 64; depth++ {
		if id == nil || *id == "" || m.folders[*id] == nil {
			a = m.in.Collection.Auth
			break
		}
		f := m.folders[*id]
		a, id = f.Auth, f.ParentID
	}
	if a.Type == "" || a.Type == collection.AuthNone || a.Type == collection.AuthInherit {
		return
	}
	line := "auth: " + m.line(a.Type)
	if a.Type == collection.AuthAPIKey {
		in := a.ParamOr("in", "header")
		if key := a.Param("key"); key != "" {
			line += fmt.Sprintf(" (%s %s)", m.line(in), m.line(key))
		}
	}
	b.WriteString(line + "\n")
}

// writeRequestBody mostra o modo e a FORMA do corpo — chaves e tipos —, e o
// literal limpo só quando a pessoa pediu.
func (m *builder) writeRequestBody(b *strings.Builder, r *collection.Request) {
	body := r.Body
	literal := m.in.Request.IncludeRequestBodies
	switch body.Mode {
	case "", collection.BodyNone:
		return
	case collection.BodyBinary:
		b.WriteString("request body: binary file\n")
	case collection.BodyForm, collection.BodyMultipart:
		var fields []string
		for _, f := range body.Fields {
			if !f.Enabled || f.Key == "" {
				continue
			}
			item := m.line(f.Key)
			if f.IsFile() {
				item += " (file)"
			}
			fields = append(fields, item)
		}
		fmt.Fprintf(b, "request body (%s) fields: %s\n", body.Mode, strings.Join(fields, ", "))
	case collection.BodyGraphQL:
		b.WriteString("request body: GraphQL\n")
		if g := body.GraphQL; g != nil {
			if g.OperationName != "" {
				fmt.Fprintf(b, "operation: %s\n", m.line(g.OperationName))
			}
			// A consulta é o literal do corpo: sem a opção, vai só a forma
			// dela — campos, argumentos e variáveis, com os valores escritos
			// trocados pelo tipo —, porque um argumento literal pode ser um
			// documento, uma senha, um dado pessoal.
			if literal {
				b.WriteString("query:\n")
				b.WriteString(fence(m.cleanBody(g.Query, false), "graphql"))
			} else {
				b.WriteString("query shape (literal values replaced by their type):\n")
				b.WriteString(fence(m.cleanBody(graphqlShape(g.Query), false), "graphql"))
			}
			if shape, ok := jsonShape(g.Variables); ok {
				fmt.Fprintf(b, "variables shape: %s\n", m.red.Clean(shape))
			}
		}
	default:
		typ := body.RawType
		if typ == "" {
			typ = "text"
		}
		if literal {
			m.writeBody(b, fmt.Sprintf("request body (%s)", m.line(typ)), body.Raw, typ, false)
			return
		}
		if shape, ok := jsonShape(body.Raw); ok {
			fmt.Fprintf(b, "request body (%s) shape: %s\n", m.line(typ), m.red.Clean(shape))
			return
		}
		fmt.Fprintf(b, "request body (%s): %d bytes\n", m.line(typ), len(body.Raw))
	}
}

// writeExamples são as respostas salvas: nome, status, Content-Type e o corpo
// limpo, até maxExamples — só nome e status sem includeExampleBodies. A URL e
// os outros headers do exemplo nunca vão: vêm da resposta real, com host
// interno, token na query e Set-Cookie. Sem exemplo, e com o pedido deixando,
// vão as últimas respostas recebidas (writeReceivedResponses); com exemplo, o
// histórico não entra: o exemplo é a fonte que a pessoa escolheu.
func (m *builder) writeExamples(b *strings.Builder, r *collection.Request) {
	if len(r.Examples) == 0 {
		m.writeReceivedResponses(b, r)
		return
	}
	b.WriteString("saved response examples:\n")
	for i, ex := range r.Examples {
		if i == maxExamples {
			fmt.Fprintf(b, "… and %d more examples\n", len(r.Examples)-maxExamples)
			break
		}
		line := fmt.Sprintf("- %q: %d", m.line(ex.Name), ex.Status)
		if ex.StatusText != "" {
			line += " " + m.line(ex.StatusText)
		}
		contentType := ""
		for _, h := range ex.Headers {
			if strings.EqualFold(strings.TrimSpace(h.Key), "content-type") {
				contentType = m.line(h.Value)
			}
		}
		if contentType != "" {
			line += " " + contentType
		}
		b.WriteString(line + "\n")
		if m.bodies && ex.Body != "" {
			m.writeBody(b, "", ex.Body, ex.Language, false)
		}
	}
}

// writeReceivedResponses inclui as últimas respostas do histórico quando não há
// exemplo salvo e IncludeLastResponses está ligado. Revalida os filtros aqui
// para não depender apenas do leitor do banco.
func (m *builder) writeReceivedResponses(b *strings.Builder, r *collection.Request) {
	// LastResponses nil indica que o histórico não foi lido (evita aviso
	// enganoso mandando reenviar a requisição); mapa vazio indica leitura vazia.
	if !m.in.Request.IncludeLastResponses || m.in.LastResponses == nil {
		m.warn("a requisição %q não tem exemplo de resposta salvo: o modelo vai deduzir a forma da resposta", r.Name)
		return
	}
	var chosen []execution.ReceivedResponse
	seen := map[int]bool{}
	for _, rr := range m.in.LastResponses[r.ID] {
		if len(chosen) == MaxLastResponses {
			break
		}
		if rr.Status <= 0 || rr.WebSocket || seen[rr.Status] || cleanMethod(rr.Method) != cleanMethod(r.Method) {
			continue
		}
		seen[rr.Status] = true
		chosen = append(chosen, rr)
	}
	// A sessão em fluxo (os primeiros eventos ou mensagens) também é
	// resposta recebida: a requisição de WebSocket só tem ela — a sessão não
	// é uma resposta com status.
	sample, hasSample := m.streamSample(r)
	if len(chosen) == 0 && !hasSample {
		m.warn("a requisição %q não tem exemplo de resposta salvo nem resposta recebida no histórico: envie a requisição ou salve um exemplo; o modelo vai deduzir a forma da resposta", r.Name)
		return
	}
	m.warn("a requisição %q não tem exemplo de resposta salvo: foi usada a última resposta recebida, do histórico", r.Name)
	if len(chosen) > 0 {
		m.writeReceivedLines(b, chosen)
	}
	if hasSample {
		m.writeSamples(b, sample)
	}
}

// writeReceivedLines escreve a seção das últimas respostas recebidas: uma linha
// por resposta, no formato da linha de um exemplo, e o corpo limpo.
func (m *builder) writeReceivedLines(b *strings.Builder, chosen []execution.ReceivedResponse) {
	b.WriteString("last responses received (from history):\n")
	for _, rr := range chosen {
		line := fmt.Sprintf("- %d", rr.Status)
		if rr.StatusText != "" {
			line += " " + m.line(rr.StatusText)
		}
		if contentType := m.line(rr.ContentType); contentType != "" {
			line += " " + contentType
		}
		// Binário e SSE não são documentos úteis ao modelo; checa também o
		// Content-Type porque execuções sem stream ao vivo gravam SSE como corpo comum.
		stream := rr.Stream || isEventStream(rr.ContentType)
		switch {
		case rr.BodyBase64:
			line += " (binary body, not included)"
		case stream:
			line += " (event stream, not included)"
		}
		b.WriteString(line + "\n")
		if m.bodies && rr.Body != "" && !rr.BodyBase64 && !stream {
			m.received = true
			m.writeBody(b, "", rr.Body, bodyLanguageFromType(rr.ContentType), rr.BodyTruncated)
		}
	}
}

// isEventStream diz se o Content-Type é o de um fluxo de eventos (SSE),
// com ou sem parâmetros.
func isEventStream(contentType string) bool {
	contentType, _, _ = strings.Cut(contentType, ";")
	return strings.EqualFold(strings.TrimSpace(contentType), "text/event-stream")
}

// bodyLanguageFromType é a língua da cerca de um corpo recebido, pelo Content-Type:
// o histórico guarda o tipo, e não a língua que o exemplo salvo traz.
func bodyLanguageFromType(contentType string) string {
	contentType = strings.ToLower(contentType)
	for _, l := range []string{"json", "xml", "html", "yaml", "javascript", "csv"} {
		if strings.Contains(contentType, l) {
			return l
		}
	}
	return "text"
}

// writeState são as chaves de primeiro nível do estado inicial e o código dos
// mocks com código que não são alvo: o modelo tem de manter a coerência com
// quem divide o ctx.state.
func (m *builder) writeState(b *strings.Builder) {
	b.WriteString("\n# Shared state (ctx.state)\n")
	keys := stateKeys(m.in.Seed)
	switch {
	case m.in.Seed == "" || (keys != nil && len(keys) == 0):
		b.WriteString("current initial state: empty object\n")
	case keys == nil:
		b.WriteString("current initial state: not a valid JSON object\n")
	default:
		cleaned := make([]string, len(keys))
		for i, k := range keys {
			cleaned[i] = m.line(k)
		}
		fmt.Fprintf(b, "current initial state keys: %s\n", strings.Join(cleaned, ", "))
	}
	isTarget := map[string]bool{}
	for _, a := range m.targets {
		if a.MockID != "" {
			isTarget[a.MockID] = true
		}
	}
	used, wroteHeader := 0, false
	var omitted []string
	for _, mk := range m.in.Mocks {
		if !mk.IsCode() || isTarget[mk.ID] {
			continue
		}
		route := fmt.Sprintf("%s %s — %s", cleanMethod(mk.Method), m.cleanPath(mk.Path), m.line(mk.Name))
		code := m.cleanCode(mk.Code)
		if used+len(code) > maxOtherCode {
			omitted = append(omitted, route)
			continue
		}
		if !wroteHeader {
			b.WriteString("\n## Other code mocks sharing the state (keep them working)\n")
			wroteHeader = true
		}
		used += len(code)
		fmt.Fprintf(b, "### %s\n", route)
		b.WriteString(fence(code, "js"))
	}
	if len(omitted) > 0 {
		b.WriteString("other code mocks (code omitted for size): " + strings.Join(omitted, "; ") + "\n")
		m.warn("o código dos outros mocks com código passou de %d KiB: parte dele ficou de fora do contexto", maxOtherCode>>10)
	}
}

// stateKeys devolve as chaves de primeiro nível do estado, na ordem em
// que foram escritas; nil quando o texto não é um objeto JSON.
func stateKeys(seed string) []string {
	if strings.TrimSpace(seed) == "" {
		return []string{}
	}
	dec := json.NewDecoder(strings.NewReader(seed))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	keys := []string{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil
		}
		key, _ := tok.(string)
		keys = append(keys, key)
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return nil
		}
	}
	return keys
}

// folderPath é o caminho da pasta da requisição na árvore.
func (m *builder) folderPath(id *string) string {
	var names []string
	for depth := 0; id != nil && *id != "" && depth < 64; depth++ {
		f := m.folders[*id]
		if f == nil {
			break
		}
		names = append([]string{m.line(f.Name)}, names...)
		id = f.ParentID
	}
	return strings.Join(names, " / ")
}

// cleanText é a passada de limpeza sobre um texto livre da coleção: os segredos
// conhecidos, as URLs, os JWT e as credenciais depois de Bearer (Clean), as
// chaves da Anthropic, da OpenAI e do Gemini pela forma (AnthropicKeys,
// OpenAIKeys, GeminiKeys) — o contexto vai a qualquer um dos provedores —, o
// header de nome sensível citado entre aspas num curl (QuotedHeaders), a
// credencial de qualquer esquema de Authorization (AuthSchemes) e os pares
// nome=valor de nome sensível soltos no texto (FormPairs) — o `?api_key=` de um
// caminho sem esquema, o `; token=` de um Accept, o corpo de um formulário.
func (m *builder) cleanText(s string) string {
	const mark = redact.Placeholder
	s = redact.GeminiKeys(redact.OpenAIKeys(redact.AnthropicKeys(m.red.Clean(s), mark), mark), mark)
	s = redact.QuotedHeaders(s, mark)
	s = redact.AuthSchemes(s, mark)
	return redact.FormPairs(s, mark)
}

// cleanCode evita regras de texto livre para não mascarar atribuições como
// `token = req.headers.x`.
func (m *builder) cleanCode(s string) string {
	const mark = redact.Placeholder
	return redact.GeminiKeys(redact.OpenAIKeys(redact.AnthropicKeys(m.red.Clean(s), mark), mark), mark)
}

// line é um texto curto da coleção, limpo e numa linha só: uma quebra de
// linha num nome — também o separador de linha e de parágrafo do Unicode
// (U+2028, U+2029), que um modelo lê como quebra — não abre um título novo
// no contexto.
func (m *builder) line(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp) {
			return ' '
		}
		return r
	}, m.cleanText(s))
	return truncateWithMarker(m.red, strings.TrimSpace(s), maxShortLine)
}

// shortDesc é a descrição de um parâmetro: uma linha, com teto. É texto escrito à
// mão como a descrição longa, e passa antes pela mesma regra por linha
// (TextPairs).
func (m *builder) shortDesc(s string) string {
	return m.line(redact.TextPairs(normalizeNewlines(s), redact.Placeholder))
}

// description é uma descrição longa, limpa e cortada em maxDescription. Além da
// passada de cleanText, a regra por linha (TextPairs): quem documenta uma API
// cola ali o `api_key = …` da configuração. Toda quebra de linha vira \n
// (normalizeNewlines), para indent alcançar cada linha.
func (m *builder) description(s string) string {
	s = redact.TextPairs(normalizeNewlines(s), redact.Placeholder)
	s = strings.TrimSpace(m.cleanText(s))
	return truncateWithMarker(m.red, s, maxDescription)
}

// newlineReplacer leva cada quebra de linha que um leitor (ou um modelo) pode
// tomar por uma a \n: o CR do Windows e o solto, a tabulação vertical, o form
// feed, os separadores de arquivo, grupo e registro, o NEL e os separadores
// de linha e de parágrafo do Unicode.
var newlineReplacer = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\v", "\n", "\f", "\n",
	"\x1c", "\n", "\x1d", "\n", "\x1e", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n")

// normalizeNewlines normaliza quebras alternativas (CR, U+2028, etc.) para que
// uma descrição não escape do recuo nem abra títulos falsos no bloco.
func normalizeNewlines(s string) string { return newlineReplacer.Replace(s) }

// indexPath aplica redact.URL antes de extrair o caminho sem autoridade.
func indexPath(url string) string {
	return requestPath(redact.URL(url, redact.Placeholder))
}

// cleanPath oculta tokens e credenciais (inclusive usuário:senha@ ou token@ no
// primeiro segmento de rotas antigas gravadas antes de dommock.PathFromURL).
func (m *builder) cleanPath(p string) string {
	segs := strings.Split(redact.Path(m.red.Text(p), redact.Placeholder), "/")
	first := 0
	if len(segs) > 1 && segs[0] == "" {
		first = 1
	}
	for i, s := range segs {
		if k := strings.LastIndexByte(s, '@'); k > 0 && (i == first || strings.Contains(s[:k], ":")) {
			segs[i] = redact.Placeholder + s[k:]
		}
	}
	return m.line(strings.Join(segs, "/"))
}

// writeBody escreve um corpo (de exemplo, de resposta recebida ou de requisição)
// depois do rótulo (vazio: nenhum): o texto limpo num bloco de código, ou uma
// linha só quando o corpo é multipart (os nomes dos campos, nunca os valores)
// ou binário (o tamanho; o Content-Type já está no rótulo ou na linha do
// exemplo). truncated diz que o corpo já chegou cortado (o histórico guarda até
// 256 KiB): ver cleanBody.
func (m *builder) writeBody(b *strings.Builder, label, body, lang string, truncated bool) {
	prefix := ""
	if label != "" {
		prefix = label + " "
	}
	if fields, ok := multipartFields(body); ok {
		cleaned := make([]string, len(fields))
		for i, f := range fields {
			cleaned[i] = m.line(f)
		}
		fmt.Fprintf(b, "%smultipart body fields: %s\n", prefix, strings.Join(cleaned, ", "))
		return
	}
	if isBinary(body) {
		fmt.Fprintf(b, "%sbinary body: %d bytes\n", prefix, len(body))
		return
	}
	if label != "" {
		b.WriteString(label + ":\n")
	}
	b.WriteString(fence(m.cleanBody(body, truncated), lang))
}

// cleanBody é um corpo de texto pronto para sair: lido até
// maxBodyInput, com o valor de toda chave sensível oculto e cortado em
// maxBody. A ordem das tentativas importa:
//
//  1. JSON, pela estrutura (CleanJSONPrefix): também o JSON que o teto de
//     leitura cortou e o JSON serializado dentro de uma string;
//  2. XML, por tokens (XMLBody): o conteúdo do elemento e o valor do atributo
//     de nome sensível;
//  3. texto: os pares escritos `"chave": "valor"` (WrittenBody).
//
// Depois, para o que não é JSON, a regra por linha (TextPairs: YAML, .ini,
// .env, header copiado), e para todos a passada de cleanText — segredos
// conhecidos, URLs, JWT, esquemas de Authorization, chaves da Anthropic e da
// OpenAI, header citado e pares nome=valor.
//
// Um corpo cortado — aqui, no teto de leitura, ou antes de chegar (truncated:
// a resposta recebida que o histórico guardou pela metade) — pode terminar no
// começo de um segredo conhecido, e esse fim também sai (TextCut).
func (m *builder) cleanBody(body string, truncated bool) string {
	return m.cleanBodyUpTo(body, truncated, maxBody)
}

// cleanBodyUpTo é cleanBody com outro teto de saída: a amostra de um evento
// ou de uma mensagem de um fluxo passa pela mesma limpeza de um corpo, e sai
// menor (maxSample).
func (m *builder) cleanBodyUpTo(body string, truncated bool, limit int) string {
	truncatedInput := truncated || len(body) > maxBodyInput
	if truncatedInput {
		body = truncateUTF8(body, maxBodyInput)
	}
	cleaned, ok := redact.CleanJSONPrefix(body, redact.Placeholder)
	if !ok {
		if xml, isXML := redact.XMLBody(body, redact.Placeholder); isXML {
			body = xml
		}
		cleaned = redact.TextPairs(redact.WrittenBody(body, redact.Placeholder), redact.Placeholder)
	}
	cleaned = m.cleanText(cleaned)
	if truncatedInput {
		cleaned = m.red.TextCut(cleaned)
	}
	return truncateWithMarker(m.red, cleaned, limit)
}

// truncateWithMarker corta s em limit bytes, sem partir uma runa, e diz que
// cortou; o fim cortado que é começo de um segredo conhecido também some.
func truncateWithMarker(r *redact.Redactor, s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return r.TextCut(truncateUTF8(s, limit)) + " […]"
}

// truncateUTF8 corta s em até limit bytes, sem partir uma runa.
func truncateUTF8(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// indent põe dois espaços na frente de cada linha de um texto longo.
func indent(s string) string {
	return "  " + strings.ReplaceAll(s, "\n", "\n  ")
}

// fence põe um texto num bloco de código Markdown, com uma cerca maior que
// qualquer sequência de crases dentro dele.
func fence(s, lang string) string {
	maxRun, cur := 0, 0
	for _, r := range s {
		if r == '`' {
			cur++
			maxRun = max(maxRun, cur)
		} else {
			cur = 0
		}
	}
	delim := strings.Repeat("`", max(3, maxRun+1))
	lang = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, lang)
	if len(lang) > 20 {
		lang = ""
	}
	return delim + lang + "\n" + strings.TrimRight(s, "\n") + "\n" + delim + "\n"
}
