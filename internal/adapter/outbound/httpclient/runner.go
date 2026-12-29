package httpclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"golang.org/x/net/http2"

	"github.com/lasfh/resqui/internal/adapter/outbound/auth"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	domgrpc "github.com/lasfh/resqui/internal/domain/grpc"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/variable"
)

// maxBodyBytes limita a resposta lida na memória (10 MiB).
const maxBodyBytes = 10 << 20

// HTTPVersion escolhe o protocolo usado no transporte.
type HTTPVersion string

const (
	// HTTPAuto negocia por ALPN: HTTP/2 quando o servidor oferece, HTTP/1.1 caso
	// contrário. Não escolhe o HTTP/3, que vai por UDP e não entra no ALPN do TCP.
	HTTPAuto HTTPVersion = "auto"
	HTTP11   HTTPVersion = "http1.1"
	HTTP2    HTTPVersion = "http2"
	// HTTP3 fala HTTP/3 sobre QUIC, só com https e sem cair para outra versão.
	HTTP3 HTTPVersion = "http3"
)

// normalize trata valor vazio ou desconhecido como HTTPAuto, para que uma
// requisição antiga (ou de um cliente mais novo) continue executando.
func (v HTTPVersion) normalize() HTTPVersion {
	switch v {
	case HTTP11, HTTP2, HTTP3:
		return v
	default:
		return HTTPAuto
	}
}

// Options controla o comportamento de uma execução.
type Options struct {
	// TimeoutSeconds é o prazo da execução inteira. Zero ou negativo desativa
	// o limite; o padrão de 30 s vem de execution.DefaultRunOptions.
	TimeoutSeconds  int
	FollowRedirects bool
	SkipTLSVerify   bool
	// HTTPVersion vazia equivale a HTTPAuto.
	HTTPVersion  HTTPVersion
	ProxyURL     string
	DisableProxy bool
	ExtraCAFile  string
	ClientCerts  []ClientCertRule
}

// Spec descreve tudo que é preciso para executar uma requisição, já reunido
// a partir da requisição salva e de suas heranças (coleção e pastas).
type Spec struct {
	Method string
	URL    string
	// InheritedHeaders vêm da coleção e das pastas, da mais externa para a mais
	// interna. Numa lista plana não se sabe onde um nível termina, então cada
	// linha conta como um nível: a de dentro troca a de fora de mesmo nome.
	InheritedHeaders []shared.KeyValue
	// InheritedHeaderLevels, quando preenchido, vale no lugar de
	// InheritedHeaders: um item por nível, da coleção para a pasta mais
	// interna. Dentro de um nível todas as linhas vão, inclusive as de mesmo
	// nome; entre níveis vence o mais interno.
	InheritedHeaderLevels [][]shared.KeyValue
	// Headers são os da própria requisição: todas as linhas vão, e um nome
	// escrito aqui tira as linhas herdadas daquele nome.
	Headers []shared.KeyValue
	// Query são os parâmetros da lista, textos crus como os da URL. Substituem
	// os homônimos escritos na URL, no lugar deles; o resto vai para o fim.
	Query []shared.KeyValue
	// PathVariables dão valor aos segmentos `:nome` do caminho. Só linhas
	// ligadas; sem linha (ou com valor vazio) o segmento segue literal.
	PathVariables []shared.KeyValue
	// Cookies são enviados juntos, num único header Cookie.
	Cookies []shared.KeyValue
	Body    collection.Body
	// Auth é a autenticação da requisição, com as variáveis ainda por
	// resolver: todos os parâmetros dela, os de Params inclusive, passam pela
	// mesma expansão da URL. Quem aplica é internal/adapter/outbound/auth, dentro do
	// transporte (ver auth.go).
	Auth collection.Auth
	// CollectionAuth vale quando Auth é `inherit` (ou vazia). Quem monta a
	// Spec põe aqui a autenticação herdada que está em vigor — a da pasta mais
	// próxima que não herda, senão a da coleção —, e não necessariamente a da
	// coleção: o nome ficou de quando só a coleção tinha autenticação.
	CollectionAuth collection.Auth
	// AuthOptions injeta relógio e gerador de nonce nos esquemas que assinam;
	// o valor zero é o de produção. Existe para retratos reprodutíveis: duas
	// montagens da mesma Spec com OAuth 1, Hawk ou EdgeGrid só saem iguais com
	// o nonce e a hora fixos.
	AuthOptions auth.Options
	Vars        Vars
	// Lookup, quando não nulo, vale no lugar de Vars. Existe para quem monta
	// os escopos (o engine) expressar o que um mapa não expressa: um null num
	// dado de iteração deixa o marcador sem descer para os escopos de baixo.
	Lookup variable.Lookup
	// Dynamic gera as variáveis dinâmicas ({{$guid}}, {{$randomInt}}...);
	// nulo usa o gerador padrão. Um só por execução: cada ocorrência sorteia
	// de novo, mas a URL, os headers e o corpo saem da mesma fonte.
	Dynamic *variable.Generator
	Options Options
	// Stream, quando presente, recebe ao vivo uma resposta em
	// text/event-stream. Sem ela, um fluxo é lido como qualquer outro corpo —
	// até o servidor fechar ou o tempo limite estourar.
	Stream Stream
	// Jar guarda e reenvia os cookies das respostas. Nulo desliga o guarda-
	// cookies: nada é guardado, e só vai o que está escrito na requisição.
	Jar *Jar
	// Files traz, por id, os arquivos que o corpo referencia. Quem monta a Spec
	// já os resolveu: o runner não conhece disco nem banco.
	Files map[string]File
}

// File é um arquivo já resolvido, pronto para entrar no corpo.
type File struct {
	Name        string
	ContentType string
	Content     []byte
}

// Runner executa requisições HTTP. Pode ser usado por várias goroutines.
type Runner struct {
	// transports guarda um transporte pronto por combinação do que muda a
	// conexão, para reaproveitar conexões entre execuções.
	transports transportCache
	// guard recusa conexões para a própria API (ver listener.go). Todos os
	// transportes de TCP discam por ela, e o do HTTP/3 não: ele vai por UDP,
	// onde a API não escuta. Desligada até ProtectListener.
	guard listenerGuard
	// transportProvider fornece proxy, CA extra e mTLS globais em tempo real.
	transportProvider atomic.Pointer[func() TransportConfig]
	// grpcInvoker despacha chamadas gRPC mantendo a mesma trava anti-SSRF e TLS.
	grpcInvoker atomic.Pointer[GRPCInvoker]
}

// New cria um Runner. Os transportes nascem sob demanda, na primeira
// execução que os pede, e ficam guardados para as seguintes.
func New() *Runner {
	return &Runner{}
}

// transport devolve o transporte guardado para as opções da execução.
func (r *Runner) transport(o Options) http.RoundTripper {
	res, err := r.resolveTransport(o, "")
	if err != nil {
		return newTransport(o.HTTPVersion.normalize(), o.SkipTLSVerify, &r.guard)
	}
	return r.transports.get(res, &r.guard)
}

// newH2Transport força HTTP/2 sem deixar o servidor cair para HTTP/1.1. São
// dois transportes porque http2.Transport decide TLS ou texto claro no dial, e
// não pelo esquema da URL: um fala h2 sobre TLS, o outro h2c com prior
// knowledge. Diferente do transporte padrão, nenhum dos dois usa proxy.
//
// Os dois recebem discador próprio: sem ele, o de TLS discaria por um
// net.Dialer do http2, por fora da trava de autoconexão.
func newH2Transport(skipVerify bool, rootCAs *x509.CertPool, clientCert *tls.Certificate, guard *listenerGuard) http.RoundTripper {
	tlsCfg := &tls.Config{InsecureSkipVerify: skipVerify, RootCAs: rootCAs}
	if clientCert != nil {
		tlsCfg.Certificates = []tls.Certificate{*clientCert}
	}
	return h2Transport{
		tls: &http2.Transport{
			// Deliberado, pelo mesmo motivo de newTransport.
			TLSClientConfig: tlsCfg,
			DialTLSContext:  guard.dialTLS,
		},
		cleartext: &http2.Transport{
			AllowHTTP: true,
			DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
				return guard.dial(ctx, network, addr)
			},
		},
	}
}

// h2Transport despacha pelo esquema da URL.
type h2Transport struct {
	tls       http.RoundTripper
	cleartext http.RoundTripper
}

// CloseIdleConnections repassa aos dois transportes, para que o cache possa
// fechar as conexões paradas de um h2Transport que ele descarta.
func (t h2Transport) CloseIdleConnections() {
	closeIdleConnections(t.tls)
	closeIdleConnections(t.cleartext)
}

func (t h2Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme == "http" {
		return t.cleartext.RoundTrip(req)
	}
	return t.tls.RoundTrip(req)
}

// Preview monta a requisição sem enviá-la e devolve o retrato do que iria
// pela rede. É o mesmo build do Run — mesmas variáveis, mesma URL, mesmos
// headers e mesmo corpo —, para que quem exporta a requisição para fora do
// resqui receba exatamente o que o resqui mandaria.
//
// A autenticação vai assinada quando o esquema é de uma ida só. Digest sem
// realm e nonce pré-preenchidos e NTLM dependem do desafio do servidor: o
// retrato sai sem a credencial (o aviso está em Resolve).
func (r *Runner) Preview(ctx context.Context, spec Spec) (execution.ExecutedRequest, error) {
	if isGRPCSpec(spec) {
		prep, err := r.PrepareGRPC(ctx, spec)
		return prep.Sent, err
	}
	m, err := r.build(ctx, spec, true)
	return m.sent, err
}

// Run monta e envia a requisição, devolvendo a resposta completa.
// Erros de rede não são devolvidos como error: viram um Response com Error
// preenchido, porque o frontend precisa exibi-los como resultado da execução.
// Error e Warnings saem no idioma do contexto (i18n.FromContext): são texto
// para a tela, e quem os lê é quem pediu.
func (r *Runner) Run(ctx context.Context, spec Spec) *execution.Response {
	started := time.Now()
	locale := i18n.FromContext(ctx)

	if isGRPCSpec(spec) {
		if inv := r.grpcInvoker.Load(); inv != nil && *inv != nil {
			return (*inv).Invoke(ctx, spec)
		}
		return &execution.Response{
			Error:   i18n.T(locale, "suporte a gRPC não está disponível neste cliente"),
			Request: execution.ExecutedRequest{Method: "gRPC", URL: spec.URL},
		}
	}

	// O tempo limite é nosso, e não do http.Client, porque num fluxo ele vale
	// só até a resposta começar: um SSE fica aberto de propósito, e cortá-lo
	// aos 30 segundos seria cortar justamente o que se quer ver.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var timedOut atomic.Bool
	stopTimer := func() bool { return false }
	if limit, ok := requestTimeout(spec.Options); ok {
		timer := time.AfterFunc(limit, func() {
			timedOut.Store(true)
			cancel()
		})
		stopTimer = timer.Stop
		defer timer.Stop()
	}

	conn := &connInfo{}
	m, err := r.build(httptrace.WithClientTrace(ctx, conn.trace()), spec, false)
	if err != nil {
		return &execution.Response{
			Error:      i18n.Localize(err, locale),
			Request:    m.sent,
			DurationMS: millis(time.Since(started)),
		}
	}
	req := m.req
	resTr, err := r.resolveTransport(spec.Options, req.URL.Hostname())
	if err != nil {
		return &execution.Response{
			Error:      i18n.Localize(err, locale),
			Request:    m.sent,
			DurationMS: millis(time.Since(started)),
		}
	}

	client, tracker := r.clientFor(spec.Options, clientJar(spec.Jar, req.Header, req.URL.Host), m.signer, r.transports.get(resTr, &r.guard))
	resp, err := client.Do(req)
	// O retrato é o que de fato saiu: com a credencial que o esquema pôs no
	// transporte e os cookies que o jar acrescentou. Sem ida nenhuma (o
	// esquema falhou antes), fica o da montagem.
	if outReq := tracker.snapshot(); outReq != nil {
		m.sent = outReq.toExecuted(m.body, m.acceptEncodingWritten, m.hostWritten, locale)
	}
	if err != nil {
		return &execution.Response{
			Error:      networkError(err, timedOut.Load(), locale),
			Request:    m.sent,
			Network:    conn.network(nil),
			DurationMS: millis(time.Since(started)),
		}
	}
	defer resp.Body.Close()

	out := &execution.Response{
		Status:      resp.StatusCode,
		StatusText:  strings.TrimSpace(strings.TrimPrefix(resp.Status, fmt.Sprint(resp.StatusCode))),
		Headers:     resp.Header,
		DurationMS:  millis(time.Since(started)),
		ContentType: resp.Header.Get("Content-Type"),
		Cookies:     parseResponseCookies(resp.Header),
		Network:     conn.network(resp),
		Request:     m.sent,
	}
	encodings := responseEncodings(resp.Header)

	if spec.Stream != nil && isEventStream(out.ContentType) {
		// Daqui em diante o relógio não corre mais: o fluxo termina quando o
		// servidor fechar ou quem pediu desistir.
		stopTimer()
		out.Timings = conn.timings(time.Time{})
		var body io.Reader = resp.Body
		if len(encodings) > 0 {
			if canDecompress(encodings) {
				body = decompressedStream(resp.Body, encodings)
			} else {
				addWarning(out, encodingWarning(encodings, locale))
			}
		}
		return r.streamResponse(ctx, spec.Stream, body, out, started, &timedOut)
	}

	// Um byte além do limite é o que distingue a resposta que coube da que foi
	// cortada: sem ele, as duas chegam aqui com o mesmo tamanho.
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	out.Timings = conn.timings(time.Now())
	raw, truncatedOnDecompress, warning := decompress(raw, encodings, maxBodyBytes, len(raw) > maxBodyBytes, locale)
	if warning != "" {
		addWarning(out, warning)
	}
	if len(raw) > maxBodyBytes {
		raw = trimIncompleteRune(raw[:maxBodyBytes])
		out.BodyTruncated = true
	}
	out.BodyTruncated = out.BodyTruncated || truncatedOnDecompress
	out.Size = int64(len(raw))
	out.DurationMS = millis(time.Since(started))
	if readErr != nil {
		out.Error = i18n.T(locale, "falha ao ler o corpo da resposta: %v", readErr)
	}
	body := decodeBody(raw, out.ContentType)
	out.Body, out.BodyBase64, out.BodyCharset = body.Text, body.Base64, body.Charset
	return out
}

// addWarning pendura na resposta um aviso que não é erro — a execução deu certo,
// mas a tela precisa contar algo sobre ela. Vai em Response.Warnings, que é
// do transporte: o relato dos scripts é de quem os roda, e um aviso de
// codificação não tem nada a ver com eles.
func addWarning(out *execution.Response, warning string) {
	out.Warnings = append(out.Warnings, warning)
}

// trimIncompleteRune tira do fim um caractere UTF-8 que o corte deixou pela
// metade. Sem isso o texto deixaria de ser UTF-8 válido por causa dos últimos
// bytes, e a resposta inteira seria tratada como binária ou reinterpretada em
// outra codificação.
func trimIncompleteRune(raw []byte) []byte {
	for i := len(raw) - 1; i >= 0 && i >= len(raw)-utf8.UTFMax; i-- {
		if utf8.RuneStart(raw[i]) {
			if !utf8.FullRune(raw[i:]) {
				return raw[:i]
			}
			break
		}
	}
	return raw
}

// streamResponse entrega o fluxo evento a evento e devolve o retrato do que
// passou por ele.
func (r *Runner) streamResponse(ctx context.Context, dst Stream, body io.Reader,
	out *execution.Response, started time.Time, timedOut *atomic.Bool) *execution.Response {
	out.Stream = true
	locale := i18n.FromContext(ctx)
	if err := dst.Started(out); err != nil {
		out.Error = i18n.Localize(err, locale)
		return out
	}

	events, total, readBytes, err := readSSEEvents(body, dst, started)
	out.Events, out.EventCount, out.Size = events, total, readBytes
	out.DurationMS = millis(time.Since(started))
	// Fluxo cortado de propósito — quem pediu desistiu, ou fechou a aba — é o
	// fim normal de um SSE, e não uma falha a mostrar em vermelho.
	if err != nil && ctx.Err() == nil {
		out.Error = networkError(err, timedOut.Load(), locale)
	}
	return out
}

// requestTimeout é o prazo da execução; ok falso quer dizer sem limite.
func requestTimeout(o Options) (time.Duration, bool) {
	if o.TimeoutSeconds <= 0 {
		return 0, false
	}
	return time.Duration(o.TimeoutSeconds) * time.Second, true
}

// clientFor monta o cliente de UMA execução: o transporte guardado,
// embrulhado pelo esquema de autenticação (que fixa a origem da primeira
// requisição e só para ela manda a credencial), e por fora o requestTracker, que conta
// os saltos e guarda o retrato do que saiu. O jar vai também para o esquema:
// o Set-Cookie de um 401 de desafio é consumido dentro do transporte e nunca
// chegaria ao jar do cliente.
func (r *Runner) clientFor(o Options, jar http.CookieJar, signer *auth.Signer, tr http.RoundTripper) (*http.Client, *requestTracker) {
	tracker := &requestTracker{}
	tracker.base = signer.Wrap(tr, auth.WrapOptions{Jar: jar, OnRequest: tracker.onRequest})
	c := &http.Client{Transport: tracker, Jar: jar}
	if !o.FollowRedirects {
		c.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return c, tracker
}

// builtRequest é a requisição pronta junto dos dois retratos dela: o da tela
// (ExecutedRequest) e o estruturado (Resolved), e do esquema de autenticação
// que o transporte vai aplicar.
type builtRequest struct {
	req      *http.Request
	sent     execution.ExecutedRequest
	resolved Resolved
	signer   *auth.Signer
	// body é o corpo montado, para o retrato do que saiu ser tirado dele.
	body payload
	// acceptEncodingWritten diz se a pessoa escreveu um Accept-Encoding; sem ele, o do
	// transporte não entra nos retratos.
	acceptEncodingWritten bool
	// hostWritten diz se a pessoa escreveu o header Host.
	hostWritten bool
}

// build resolve variáveis, monta URL, headers e corpo e prepara o esquema de
// autenticação. É o único lugar onde uma requisição HTTP é montada — Run,
// Preview e Resolve passam por aqui — e cada texto da Spec é expandido uma vez
// só. Em erro, o retrato da tela volta preenchido até onde deu, para a
// execução mostrar o que foi tentado.
//
// sign aplica a autenticação na própria requisição montada, para os
// retratos (Preview e Resolve). No Run não: lá quem assina é o transporte, a
// cada ida, e o retrato vem do que de fato saiu — assinar aqui também
// sortearia um nonce que ninguém mandou.
func (r *Runner) build(ctx context.Context, spec Spec, sign bool) (builtRequest, error) {
	e := specExpander(spec)
	var m builtRequest
	method := strings.ToUpper(strings.TrimSpace(e.expand(spec.Method)))
	if method == "" {
		method = http.MethodGet
	}
	m.sent.Method, m.resolved.Method = method, method

	u, expanded, authCfg, err := resolveSpecURL(spec, e, "http")
	m.sent.URL, m.resolved.URL = expanded, expanded
	if err != nil {
		return m, err
	}
	m.sent.URL, m.resolved.URL = u.String(), u.String()

	written := writtenHeaders(spec, e)
	writtenCT, _ := written.written("Content-Type")
	body, err := buildBody(spec.Body, e, spec.Files, writtenCT)
	if err != nil {
		return m, err
	}
	m.resolved.Body = body.resolved
	m.body = body.payload

	// O Accept-Encoding escrito à mão perde o que o runner não sabe
	// descomprimir antes de o resto entrar, para que a posição em que a
	// autenticação entra (posAuth) não mude depois.
	if ae, ok := written.get("Accept-Encoding"); ok {
		if filtered := filterAcceptEncoding(ae); filtered != "" {
			written.set("Accept-Encoding", filtered)
		} else {
			written.del("Accept-Encoding")
		}
	}
	_, m.acceptEncodingWritten = written.get("Accept-Encoding")

	lines, posAuth := completeHeaders(written, spec, e, body.contentType)
	// O Postman manda Accept: */* quando ninguém escreveu outro, e há
	// servidores que respondem 406 a uma requisição sem Accept.
	lines.setDefault("Accept", "*/*")

	req, err := http.NewRequestWithContext(ctx, method, u.String(), body.reader())
	if err != nil {
		return m, i18n.Errorf("montar requisição: %w", err)
	}
	// A URL montada aqui, e não a que o NewRequest leu de volta do texto: é
	// ela que carrega o caminho e a query exatamente como codificados.
	req.URL = u
	req.ContentLength = int64(len(body.bytes))
	req.Header = lines.toHTTP()
	// Um Host escrito à mão é pedido de virtual host — falar com um IP como se
	// fosse outro nome. O net/http ignora o header no mapa; o que vale é
	// req.Host, e é dele que os esquemas que assinam o host o leem.
	if writtenHost, _ := lines.get("Host"); strings.TrimSpace(writtenHost) != "" {
		req.Host = strings.TrimSpace(writtenHost)
		m.hostWritten = true
	}

	m.signer, err = newAuthSigner(authCfg, spec.AuthOptions)
	if err == nil && sign {
		m.resolved.Warnings, err = applyAuth(m.signer, req, &lines, posAuth)
	}
	m.sent = (&outgoingRequest{
		method: req.Method, url: req.URL.String(), host: req.Host, urlHost: req.URL.Host,
		header: req.Header.Clone(), contentLength: req.ContentLength, getBody: req.GetBody,
	}).toExecuted(m.body, true, m.hostWritten, i18n.FromContext(ctx))
	m.resolved.URL = m.sent.URL
	m.resolved.Headers = lines.clone()
	if next, ok := signedBody(req, body.bytes); ok {
		m.resolved.Body = replacedBody(m.resolved.Body, next)
	}
	if err != nil {
		return m, err
	}

	// O Accept-Encoding padrão é do transporte, como o Content-Length: não
	// entra nos retratos. É escrito aqui, e não deixado ao net/http, para que a
	// resposta seja descomprimida sempre pelo mesmo caminho (ver compression.go).
	if _, ok := req.Header["Accept-Encoding"]; !ok {
		req.Header.Set("Accept-Encoding", supportedEncodings)
	}
	m.req = req
	return m, nil
}

// isGRPCSpec informa se a execução deve seguir pelo transporte gRPC.
func isGRPCSpec(spec Spec) bool {
	return spec.Body.Mode == collection.BodyGRPC || domgrpc.IsGRPCURL(spec.URL)
}

// millis converte uma duração para milissegundos com casas decimais,
// para que chamadas locais não apareçam como "0 ms".
func millis(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000
}

// networkError deixa erros de transporte legíveis para quem está testando a API,
// no idioma l. O prazo é nosso, então quem sabe que ele estourou é quem o
// marcou: para o http o pedido só foi cancelado.
//
// O que vem do sistema e da biblioteca padrão (connection refused, o timeout
// do Go) fica como está; o que é do Resqui — a recusa da trava, o erro de um
// esquema de autenticação dentro do transporte — sai traduzido.
func networkError(err error, timedOut bool, l i18n.Locale) string {
	// A recusa da trava vem embrulhada no erro do discador ("dial tcp ...:");
	// a tela mostra só a explicação, que já diz o endereço.
	if se, ok := errors.AsType[*selfConnectionError](err); ok {
		return i18n.Localize(se, l)
	}
	cause := err
	if ue, ok := err.(*url.Error); ok {
		cause = ue.Err
		if ue.Timeout() {
			return i18n.T(l, "tempo limite excedido: %v", cause)
		}
	}
	if timedOut {
		return i18n.T(l, "tempo limite excedido")
	}
	return i18n.Localize(cause, l)
}
