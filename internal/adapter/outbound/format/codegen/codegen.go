// Package codegen gera código para repetir uma requisição já resolvida fora do
// Resqui (cURL, HTTP cru e oito linguagens/bibliotecas). Cada alvo usa seu
// próprio escritor de literais (literals.go, shell.go) para evitar falhas de
// sintaxe ou injeção de comando em valores vindos de coleções de terceiros.
package codegen

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Header é um header da requisição. A lista é ordenada e aceita nomes
// repetidos, como na rede: um mapa perderia as duas coisas.
type Header struct {
	Name  string
	Value string
}

// Tipos de corpo que os geradores entendem.
const (
	BodyNone = "none"
	// BodyRaw é texto enviado como está; o tipo vem do header Content-Type ou,
	// na falta dele, de Body.ContentType.
	BodyRaw = "raw"
	// BodyURLEncoded são campos de application/x-www-form-urlencoded.
	BodyURLEncoded = "urlencoded"
	// BodyMultipart são campos de multipart/form-data, de texto e de arquivo.
	BodyMultipart = "multipart"
	// BodyBinary é um arquivo enviado cru como corpo.
	BodyBinary = "binary"
	// BodyGraphQL é uma operação GraphQL: Body.Raw traz o JSON já montado
	// (`{"query": ..., "variables": ...}`), exatamente como vai na rede. Para os
	// geradores é um corpo cru cujo tipo, se ninguém disser outro, é
	// application/json; o tipo existe à parte para quem chama não precisar
	// repetir essa regra.
	BodyGraphQL = "graphql"
)

// Field é um campo de formulário.
type Field struct {
	Name string
	// Value é o texto do campo. Ignorado quando IsFile.
	Value string
	// IsFile marca o campo que envia um arquivo (só em multipart).
	IsFile bool
	// FilePath é o caminho do arquivo na máquina de quem vai rodar o código.
	// O Resqui guarda os arquivos num depósito próprio; quem chama costuma ter
	// só o nome, e é o nome que entra aqui — o código sai com uma lacuna
	// visível, a ser trocada pelo caminho de verdade.
	FilePath string
	// FileName é o nome com que o arquivo é enviado. Vazio usa o último
	// segmento de FilePath.
	FileName string
	// ContentType é o tipo da parte, em multipart. Vazio deixa a biblioteca
	// escolher.
	ContentType string
}

// Body é o corpo da requisição.
type Body struct {
	// Kind é um dos Body*; vazio equivale a BodyNone.
	Kind string
	// Raw é o texto do corpo em BodyRaw e BodyGraphQL. Vazio é corpo nenhum,
	// como no executor do Resqui; o Content-Type que o executor ainda manda
	// nesse caso vem nos Headers.
	Raw string
	// ContentType é o tipo do corpo quando Headers não traz Content-Type.
	// Havendo o header, é ele que vale.
	ContentType string
	// Fields são os campos de BodyURLEncoded e BodyMultipart, na ordem.
	Fields []Field
	// BinaryPath é o caminho do arquivo de BodyBinary (ver Field.FilePath).
	BinaryPath string
}

// Request é a requisição resolvida, pronta para virar código.
type Request struct {
	// Method vazio equivale a GET.
	Method string
	// URL completa, com a query já dentro.
	URL     string
	Headers []Header
	Body    Body
}

// Shells para os quais os alvos de terminal (curl e httpie) sabem escrever.
const (
	// ShellBash escreve para sh, bash e zsh: aspas simples, e `$'...'` quando o
	// valor tem caractere de controle. É o padrão.
	ShellBash = "bash"
	// ShellCmd escreve para o cmd.exe do Windows: cada argumento entre `^"`,
	// com `^` antes de todo caractere especial e emenda de linha com `^`.
	ShellCmd = "cmd"
	// ShellPowerShell escreve para o PowerShell 7.3 ou mais novo. No Windows
	// PowerShell 5.1 (e até o 7.2) uma aspa dupla dentro do argumento se perde
	// no caminho até o programa; quem usa essas versões deve preferir ShellCmd.
	ShellPowerShell = "powershell"
)

// Versões do HTTP que Options.HTTPVersion aceita. São os mesmos textos das
// opções de execução do Resqui, para quem chama repassar o valor sem traduzir.
const (
	HTTPVersion11 = "http1.1"
	HTTPVersion2  = "http2"
	HTTPVersion3  = "http3"
)

// Options são as escolhas de quem pede o código. O valor zero é válido: bash,
// sem tempo limite, sem seguir redirecionamentos e verificando o certificado.
//
// Os quatro últimos campos espelham as opções de execução do Resqui. Cada
// biblioteca tem os seus padrões — o curl não segue redirecionamentos, o
// requests do Python segue; o Go não tem tempo limite, o HttpClient do .NET
// tem —, e o gerador escreve o que for preciso para o código se comportar como
// as opções mandam. Onde a biblioteca não permite a escolha, o campo é
// ignorado (ou, quando isso muda o resultado, vira um comentário no código).
type Options struct {
	// Shell vale para os alvos curl e httpie. Vazio é ShellBash.
	Shell string
	// TimeoutSeconds é o tempo limite da requisição inteira; zero não limita.
	TimeoutSeconds int
	// FollowRedirects diz se o código segue redirecionamentos.
	FollowRedirects bool
	// SkipTLSVerify desliga a verificação do certificado do servidor.
	SkipTLSVerify bool
	// HTTPVersion força a versão do protocolo; vazio (ou "auto") negocia.
	// HTTPVersion3 só vale com https: numa URL http:// Generate devolve erro.
	// Numa URL ws:// ou wss:// a versão é ignorada, como no envio.
	HTTPVersion string
	// Locale é o idioma do que o gerador escreve para a pessoa dentro do
	// código: os comentários e o marcador do arquivo que não veio. O código
	// em si não muda. Vazio é pt-BR.
	Locale i18n.Locale
}

// Target é um alvo de geração.
type Target struct {
	// ID é o que Generate recebe.
	ID string
	// Label é o nome para mostrar a quem escolhe.
	Label string
	// Language é a linguagem para o realce de sintaxe, nos nomes que os
	// realçadores costumam usar: shell, http, javascript, python, go, java,
	// csharp, php.
	Language string
}

// targetDef junta a descrição de um alvo à função que o gera.
type targetDef struct {
	Target
	generate func(*preparedRequest) (string, error)
}

// targets é a lista na ordem em que aparece para quem escolhe: primeiro o que é
// colado num terminal, depois as linguagens.
var targets = []targetDef{
	{Target{"curl", "cURL", "shell"}, generateCurl},
	{Target{"http", "HTTP", "http"}, generateHTTP},
	{Target{"javascript-fetch", "JavaScript — Fetch", "javascript"}, generateFetch},
	{Target{"nodejs-axios", "Node.js — Axios", "javascript"}, generateAxios},
	{Target{"python-requests", "Python — Requests", "python"}, generatePython},
	{Target{"go", "Go — net/http", "go"}, generateGo},
	{Target{"java-okhttp", "Java — OkHttp", "java"}, generateJava},
	{Target{"csharp-httpclient", "C# — HttpClient", "csharp"}, generateCSharp},
	{Target{"php-curl", "PHP — cURL", "php"}, generatePHP},
	{Target{"httpie", "HTTPie", "shell"}, generateHTTPie},
}

// Targets lista os alvos disponíveis, na ordem em que devem ser oferecidos.
// Devolve uma cópia: quem chama pode ordenar ou filtrar à vontade.
func Targets() []Target {
	out := make([]Target, len(targets))
	for i, tgt := range targets {
		out[i] = tgt.Target
	}
	return out
}

// ErrUnknownTarget é devolvido por Generate quando o alvo pedido não existe.
var ErrUnknownTarget = i18n.New("gerar código: alvo desconhecido")

// ErrUnsupported é devolvido quando a requisição é válida mas o alvo não tem
// como escrevê-la — um nome de campo de multipart com `=` no cURL, dois campos
// de mesmo nome no array do PHP, GET com corpo no OkHttp, um caractere de
// controle no cmd. É raro, e a mensagem diz o que impediu; calar e gerar um
// código que manda outra coisa seria pior.
var ErrUnsupported = i18n.New("gerar código: o alvo não consegue escrever esta requisição")

// Generate escreve o código da requisição para o alvo pedido (um ID de
// Targets). Todo erro é de entrada — alvo que não existe, requisição que não
// se sustenta como HTTP, algo que o alvo não sabe escrever — e nenhuma
// mensagem de erro repete valor de header ou de corpo.
func Generate(target string, req Request, opts Options) (string, error) {
	i := slices.IndexFunc(targets, func(tgt targetDef) bool { return tgt.ID == target })
	if i < 0 {
		return "", i18n.Errorf("%w: %q", ErrUnknownTarget, truncate(target, 40))
	}
	p, err := prepare(req, opts)
	if err != nil {
		return "", err
	}
	return targets[i].generate(p)
}

// preparedRequest é a requisição depois de conferida e posta numa forma única, que é o
// que os geradores recebem. Fazer isso num lugar só garante que os dez alvos
// concordem sobre o que é um header válido e sobre qual é o Content-Type.
type preparedRequest struct {
	method string
	url    string
	// headers já vem sem Content-Length, que toda biblioteca calcula, e — no
	// multipart — sem Content-Type, que depende de um boundary escolhido por
	// quem monta o corpo.
	headers []Header
	body    Body
	// contentType é o Content-Type em vigor: o do header ou, sem ele, o de
	// Body.ContentType ou o padrão do tipo de corpo. Vazio se não há nenhum.
	contentType string
	// contentTypeInHeader diz se contentType está em headers. Quando não está, o gerador que
	// precisar dele (porque a biblioteca não o deduz) tem de escrevê-lo.
	contentTypeInHeader bool
	// multipartContentType guarda o Content-Type que veio com um corpo multipart, só
	// para a mensagem HTTP crua poder reaproveitar o boundary.
	multipartContentType string
	opts                 Options
	shell                shell
}

// hasBody diz se há algo a enviar no corpo.
func (p *preparedRequest) hasBody() bool { return p.body.Kind != BodyNone }

// translate escreve, no idioma de Options.Locale, um texto que o gerador põe
// no código para a pessoa ler — um comentário, um marcador. O formato é a
// chave do catálogo; a sintaxe do comentário fica de fora dele, com quem
// chama, porque é da linguagem e não da frase.
func (p *preparedRequest) translate(format string, args ...any) string {
	l := p.opts.Locale
	if l == "" {
		l = i18n.PtBR
	}
	return i18n.T(l, format, args...)
}

// prepare confere a requisição e a normaliza.
func prepare(req Request, opts Options) (*preparedRequest, error) {
	p := &preparedRequest{opts: opts}

	p.method = strings.ToUpper(strings.TrimSpace(req.Method))
	if p.method == "" {
		p.method = "GET"
	}
	if !isToken(p.method) {
		return nil, i18n.New("gerar código: o método não é um método HTTP válido")
	}

	p.url = strings.TrimSpace(req.URL)
	if p.url == "" {
		return nil, i18n.New("gerar código: a URL está em branco")
	}
	if strings.ContainsFunc(p.url, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return nil, i18n.New("gerar código: a URL tem quebra de linha ou outro caractere de controle")
	}

	sh, err := selectShell(opts.Shell)
	if err != nil {
		return nil, err
	}
	p.shell = sh

	// O Resqui sempre abre o WebSocket em HTTP/1.1, seja qual for a versão
	// escolhida, e o código não pode pedir outra coisa: um curl sem HTTP/3 nem
	// roda um comando com --http3-only.
	lowerURL := strings.ToLower(p.url)
	if strings.HasPrefix(lowerURL, "ws://") || strings.HasPrefix(lowerURL, "wss://") {
		p.opts.HTTPVersion = ""
	}
	switch p.opts.HTTPVersion {
	case HTTPVersion11, HTTPVersion2:
	case HTTPVersion3:
		// O HTTP/3 corre sobre QUIC, que é sempre cifrado: o Resqui recusa
		// esta requisição no envio, e código para ela só falharia ao rodar.
		if strings.HasPrefix(lowerURL, "http://") {
			return nil, i18n.New("gerar código: o HTTP/3 só funciona com https")
		}
	default:
		p.opts.HTTPVersion = "" // "auto" e o que não se conhece: negociar
	}
	p.opts.TimeoutSeconds = max(0, opts.TimeoutSeconds)

	if !isValidUTF8(req) {
		// Byte solto não tem como ir para um literal de Java, de JavaScript
		// ou de Python sem virar outro caractere; o Resqui só guarda UTF-8, e
		// o que não é veio de outro lugar.
		return nil, i18n.New("gerar código: a requisição tem texto que não é UTF-8 válido")
	}
	if err := p.prepareBody(req.Body); err != nil {
		return nil, err
	}
	return p, p.prepareHeaders(req.Headers)
}

func (p *preparedRequest) prepareBody(b Body) error {
	switch b.Kind {
	case "", BodyNone:
		p.body = Body{Kind: BodyNone}

	case BodyRaw, BodyGraphQL:
		p.body = Body{Kind: b.Kind, Raw: b.Raw, ContentType: b.ContentType}

	case BodyURLEncoded:
		p.body = Body{Kind: b.Kind, ContentType: b.ContentType}
		for _, f := range b.Fields {
			// Um formulário urlencoded não tem como carregar arquivo.
			if !f.IsFile {
				p.body.Fields = append(p.body.Fields, Field{Name: f.Name, Value: f.Value})
			}
		}

	case BodyMultipart:
		p.body = Body{Kind: b.Kind}
		for _, f := range b.Fields {
			if f.IsFile {
				// Sem caminho, vale o nome; sem nome, um marcador. Melhor um
				// código com lacuna visível do que código nenhum.
				f.Value = ""
				f.FilePath = firstNonEmpty(f.FilePath, f.FileName, p.translate("arquivo"))
				f.FileName = firstNonEmpty(f.FileName, baseName(f.FilePath))
			} else {
				f.FilePath, f.FileName = "", ""
			}
			if strings.ContainsAny(f.ContentType, "\r\n\x00") {
				return i18n.Errorf("gerar código: o tipo do campo %q tem quebra de linha", truncate(f.Name, 40))
			}
			p.body.Fields = append(p.body.Fields, f)
		}

	case BodyBinary:
		p.body = Body{Kind: b.Kind, ContentType: b.ContentType, BinaryPath: firstNonEmpty(b.BinaryPath, p.translate("arquivo"))}

	default:
		return i18n.Errorf("gerar código: tipo de corpo desconhecido: %q", truncate(b.Kind, 40))
	}
	// Formulário sem campo e texto vazio são corpo nenhum, como no executor
	// do Resqui, que não manda corpo de zero bytes. Sem esta regra, o curl
	// receberia um POST sem dados e, sem `--request`, mandaria GET; e o
	// OkHttp e o fetch recusariam um GET comum, salvo com o modo raw vazio.
	empty := ((p.body.Kind == BodyURLEncoded || p.body.Kind == BodyMultipart) && len(p.body.Fields) == 0) ||
		((p.body.Kind == BodyRaw || p.body.Kind == BodyGraphQL) && p.body.Raw == "")
	if empty {
		p.body = Body{Kind: BodyNone}
	}
	return nil
}

func (p *preparedRequest) prepareHeaders(headers []Header) error {
	for _, h := range headers {
		name := strings.TrimSpace(h.Name)
		if !isToken(name) {
			return i18n.New("gerar código: há um header com nome inválido")
		}
		// Quebra de linha no valor é como se injeta um header (ou, na
		// mensagem HTTP crua, um corpo), e os outros controles o net/http
		// do Resqui recusa no envio (RFC 9110, 5.5). Nenhum cliente os
		// enviaria; o erro aqui evita gerar código que só falha na hora de
		// rodar.
		if strings.ContainsFunc(h.Value, func(r rune) bool { return (r < 0x20 && r != '\t') || r == 0x7f }) {
			return i18n.Errorf("gerar código: o header %s tem quebra de linha ou outro caractere de controle no valor", name)
		}
		if strings.EqualFold(name, "Content-Length") {
			continue
		}
		if strings.EqualFold(name, "Content-Type") {
			if p.body.Kind == BodyMultipart {
				if p.multipartContentType == "" {
					p.multipartContentType = h.Value
				}
				continue
			}
			if p.contentType == "" {
				p.contentType, p.contentTypeInHeader = h.Value, true
			}
		}
		p.headers = append(p.headers, Header{Name: name, Value: h.Value})
	}

	if p.contentType == "" {
		switch p.body.Kind {
		case BodyRaw, BodyBinary:
			p.contentType = p.body.ContentType
		case BodyGraphQL:
			p.contentType = firstNonEmpty(p.body.ContentType, "application/json")
		case BodyURLEncoded:
			p.contentType = firstNonEmpty(p.body.ContentType, formContentType)
		}
		if strings.ContainsAny(p.contentType, "\r\n\x00") {
			return i18n.New("gerar código: o tipo do corpo tem quebra de linha")
		}
	}
	return nil
}

// formContentType é o Content-Type de um corpo urlencoded.
const formContentType = "application/x-www-form-urlencoded"

// withContentType devolve os headers com o Content-Type em vigor incluído, para os
// geradores cuja biblioteca não o deduz do corpo.
func (p *preparedRequest) withContentType() []Header {
	if p.contentType == "" || p.contentTypeInHeader {
		return p.headers
	}
	return append(slices.Clone(p.headers), Header{Name: "Content-Type", Value: p.contentType})
}

// withoutContentType devolve os headers sem o Content-Type, para os geradores que o
// entregam à biblioteca junto com o corpo.
func (p *preparedRequest) withoutContentType() []Header {
	return slices.DeleteFunc(slices.Clone(p.headers), func(h Header) bool {
		return strings.EqualFold(h.Name, "Content-Type")
	})
}

// withoutDefaultContentType tira o Content-Type quando ele é exatamente o que a biblioteca
// já manda sozinha para um formulário: repetir o padrão só deixa o código mais
// longo. Qualquer variação (um charset, por exemplo) fica.
func (p *preparedRequest) withoutDefaultContentType() []Header {
	if p.body.Kind == BodyURLEncoded && p.contentType == formContentType {
		return p.withoutContentType()
	}
	return p.withContentType()
}

// headerValue devolve o primeiro valor de um header, sem distinguir maiúsculas.
func headerValue(headers []Header, name string) (string, bool) {
	for _, h := range headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value, true
		}
	}
	return "", false
}

// mergeDuplicateHeaders junta os headers de mesmo nome num só, com os valores
// separados por vírgula, na posição do primeiro. É para as bibliotecas que
// guardam headers num dicionário: para o HTTP, várias linhas de mesmo nome e
// uma linha com a lista são a mesma coisa (RFC 9110, 5.3).
func mergeDuplicateHeaders(headers []Header) []Header {
	out := make([]Header, 0, len(headers))
	for _, h := range headers {
		i := slices.IndexFunc(out, func(o Header) bool { return strings.EqualFold(o.Name, h.Name) })
		if i < 0 {
			out = append(out, h)
			continue
		}
		out[i].Value += ", " + h.Value
	}
	return out
}

// hasDuplicateNames diz se dois campos têm o mesmo nome — o que um dicionário não
// consegue guardar.
func hasDuplicateNames(fields []Field) bool {
	seen := make(map[string]bool, len(fields))
	for _, f := range fields {
		if seen[f.Name] {
			return true
		}
		seen[f.Name] = true
	}
	return false
}

// isToken diz se s é um token do HTTP (RFC 9110, 5.6.2): o formato de um
// método e de um nome de header.
func isToken(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		c := s[i]
		alnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !alnum && strings.IndexByte("!#$%&'*+-.^_`|~", c) < 0 {
			return false
		}
	}
	return true
}

// isValidUTF8 diz se todo texto da requisição é UTF-8 válido.
func isValidUTF8(req Request) bool {
	texts := []string{req.Method, req.URL, req.Body.Raw, req.Body.ContentType, req.Body.BinaryPath}
	for _, h := range req.Headers {
		texts = append(texts, h.Name, h.Value)
	}
	for _, f := range req.Body.Fields {
		texts = append(texts, f.Name, f.Value, f.FilePath, f.FileName, f.ContentType)
	}
	for _, t := range texts {
		if !utf8.ValidString(t) {
			return false
		}
	}
	return true
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// baseName devolve o último segmento de um caminho, aceitando as duas barras:
// o caminho é da máquina de quem vai rodar o código, que pode ser Windows.
func baseName(path string) string {
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		return path[i+1:]
	}
	return path
}

// truncate corta um texto que vai entrar numa mensagem de erro.
func truncate(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}

// codeBuilder monta o texto de saída linha a linha.
type codeBuilder struct {
	b strings.Builder
}

// line escreve uma linha; com argumentos, o primeiro é um formato.
func (c *codeBuilder) line(format string, args ...any) {
	if len(args) > 0 {
		fmt.Fprintf(&c.b, format, args...)
	} else {
		c.b.WriteString(format)
	}
	c.b.WriteByte('\n')
}

// blank escreve uma linha em branco.
func (c *codeBuilder) blank() { c.b.WriteByte('\n') }

func (c *codeBuilder) String() string { return c.b.String() }
