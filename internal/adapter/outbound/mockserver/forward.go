package mockserver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	neturl "net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Encaminhamento de pedidos ao serviço em contêiner.
//
// A porta do mock atua como proxy reverso sem teto de corpo nem de tempo (para
// suportar long polling e SSE). Garantias:
//   - CORS: no modo "o Resqui cuida", é escrito uma vez só no ModifyResponse
//     após remover o do serviço (evitando dois Access-Control-Allow-Origin); no
//     modo "meu servidor cuida", não mexe;
//   - ciclo de vida: o contexto do pedido cai quando o Shutdown começa e entra
//     na contagem de fluxos (inclusive na troca de porta). Pedidos ainda sem
//     resposta recebem 503 em vez de 200 vazio; clientes que desistiram ficam
//     sem resposta;
//   - erros saem no idioma do pedido, em vez do 502 vazio do ReverseProxy.

// serviceTarget é o destino lógico do pedido de saída; o Transport de cada
// serviço conecta diretamente à porta publicada do contêiner em 127.0.0.1.
var serviceTarget = &neturl.URL{Scheme: "http", Host: "servico"}

// resquiPrefix é o vocabulário do Resqui nos headers: sai do pedido antes
// de chegar ao serviço, que não tem nada a fazer com ele.
const resquiPrefix = "X-Resqui-"

// Códigos de status gRPC (RFC/especificação gRPC sobre HTTP/2) usados ao
// traduzir erros do proxy e rotas inexistentes sem depender de google.golang.org/grpc.
const (
	grpcCodeInvalidArgument    = 3
	grpcCodeDeadlineExceeded   = 4
	grpcCodePermissionDenied   = 7
	grpcCodeFailedPrecondition = 9
	grpcCodeUnimplemented      = 12
	grpcCodeInternal           = 13
	grpcCodeUnavailable        = 14
	grpcCodeUnauthenticated    = 16
)

// isGRPCContentType identifica requisições gRPC nativas (application/grpc,
// application/grpc+proto ou com parâmetros). Não casa application/grpc-web,
// que trafega sobre HTTP/1.1.
func isGRPCContentType(contentType string) bool {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	return ct == "application/grpc" ||
		strings.HasPrefix(ct, "application/grpc+") ||
		strings.HasPrefix(ct, "application/grpc;")
}

// grpcCodeFromHTTPStatus converte um status HTTP de erro da porta/serviço no
// código gRPC equivalente conforme o mapeamento padrão do protocolo.
func grpcCodeFromHTTPStatus(httpStatus int) int {
	switch httpStatus {
	case http.StatusBadRequest:
		return grpcCodeInvalidArgument
	case http.StatusUnauthorized:
		return grpcCodeUnauthenticated
	case http.StatusForbidden:
		return grpcCodePermissionDenied
	case http.StatusNotFound:
		return grpcCodeUnimplemented
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return grpcCodeDeadlineExceeded
	case http.StatusConflict:
		return grpcCodeFailedPrecondition
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable:
		return grpcCodeUnavailable
	default:
		return grpcCodeInternal
	}
}

// encodeGRPCMessage aplica percent-encoding exigido pelo cabeçalho
// grpc-message para preservar caracteres fora do ASCII imprimível (ex.: acentos).
func encodeGRPCMessage(msg string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(msg))
	for i := 0; i < len(msg); i++ {
		c := msg[i]
		if c >= 0x20 && c <= 0x7E && c != '%' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&0x0F])
	}
	return b.String()
}

// writeGRPCError envia uma resposta gRPC trailers-only para erros gerados
// pela própria porta do mock antes de obter resposta válida do serviço.
func writeGRPCError(w http.ResponseWriter, code int, message, serviceName string) {
	h := w.Header()
	h.Set("Content-Type", "application/grpc")
	h.Set("Grpc-Status", strconv.Itoa(code))
	h.Set("Grpc-Message", encodeGRPCMessage(message))
	if serviceName != "" {
		h.Set(MockHeader, serviceName)
	}
	w.WriteHeader(http.StatusOK)
}

// writeCORS põe em h o CORS liberado dos mocks: qualquer origem, os
// métodos de sempre, qualquer header e o preflight guardado por 10 minutos.
// O mock existe para um front em desenvolvimento consumi-lo.
func writeCORS(h http.Header) {
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "*")
	h.Set("Access-Control-Max-Age", "600")
}

// deleteCORS tira de h todo Access-Control-*.
func deleteCORS(h http.Header) {
	for name := range h {
		if strings.HasPrefix(http.CanonicalHeaderKey(name), "Access-Control-") {
			delete(h, name)
		}
	}
}

// resquiHandlesCORS diz se é o Resqui que responde o preflight e escreve o
// CORS do serviço: o padrão, e qualquer valor que não seja "meu servidor
// cuida" — um valor desconhecido cai no lado que funciona de primeira.
func resquiHandlesCORS(svc PortService) bool {
	return svc.CORS != service.MockServiceCORSService
}

// forward serve o pedido pelo serviço svc. s é o servidor da porta que o
// recebeu (nil num teste com gravador): é ele que conta o pedido e avisa
// quando a porta desliga.
func (m *Manager) forward(w http.ResponseWriter, r *http.Request, svc PortService, locale i18n.Locale, s *server) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if s != nil {
		s.streams.enter()
		defer s.streams.leave()
		// A porta que desliga cancela o pedido: o contexto de base sozinho não
		// basta na troca de porta, em que ele continua (ver server). E
		// encerra a leitura do corpo: com o cliente ainda mandando um upload,
		// o transporte só devolve o pedido cancelado depois de a cópia do
		// corpo para o serviço acabar — e ela fica presa na leitura do
		// cliente, que o cancelamento não interrompe (medido: o 503 chegava
		// só no fim do envio, 5,9 s depois, e o desligar esperava 5 s). O
		// prazo de leitura no passado faz essa leitura falhar na hora.
		stop := context.AfterFunc(s.portLife, func() {
			cancel()
			_ = http.NewResponseController(w).SetReadDeadline(time.Unix(1, 0))
		})
		defer stop()
	}
	r = r.WithContext(ctx)

	// A duração da linha do console conta desde aqui: a espera pelo serviço
	// que sobe no primeiro pedido é tempo que o cliente esperou.
	start := time.Now()
	isGRPC := isGRPCContentType(r.Header.Get("Content-Type"))
	conn, err := m.services.Connect(ctx, svc.ID)
	if err == nil && (conn == nil || conn.Transport == nil) {
		// Um gerente que diz "conectado" sem transporte se contradiz; vale
		// como serviço que não está pronto, e não como pânico na porta.
		if conn != nil && conn.Release != nil {
			conn.Release()
		}
		err = &ServiceError{Status: http.StatusServiceUnavailable}
	}
	if err != nil {
		if e := portDownError(s); e != nil {
			// A porta desligou ou trocou enquanto o serviço subia: o cliente
			// continua ali (o Shutdown espera o pedido), e voltar sem escrever
			// viraria um 200 vazio, como se o serviço tivesse respondido.
			err = e
			releaseRequest(w, r)
		} else if r.Context().Err() != nil {
			// O cliente saiu enquanto o serviço subia: não há a quem responder.
			return
		}
		m.writeServiceError(w, svc, err, locale, isGRPC)
		return
	}
	if conn.Release != nil {
		defer conn.Release()
	}

	cw := &responseCounter{ResponseWriter: w, ctx: ctx, halfClose: m.timeouts.halfClose}
	// status é o que o serviço respondeu (ModifyResponse), ou o do erro que
	// a porta deu em nome dele (também o 503 da porta que desligou antes da
	// resposta); zero quando não houve resposta (o cliente desistiu).
	var status atomic.Int64
	if conn.Record != nil {
		path, method := r.URL.Path, r.Method
		// Num defer: uma resposta em fluxo que a porta corta termina num
		// panic(http.ErrAbortHandler) do ReverseProxy, e a linha do console
		// tem de sair assim mesmo.
		defer func() {
			conn.Record(method, path, int(status.Load()), time.Since(start), cw.bytes.Load())
		}()
	}

	var flushInterval time.Duration
	if isGRPC {
		// Garante descarga imediata quadro a quadro em streams gRPC e bidi.
		flushInterval = -1
	}

	proxy := &httputil.ReverseProxy{
		FlushInterval: flushInterval,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(serviceTarget)
			// O servidor vê o Host da porta do mock, como se fosse ele a
			// atender: um Location ou um link absoluto montado com o Host
			// funciona para o cliente.
			pr.Out.Host = pr.In.Host
			pr.SetXForwarded()
			for name := range pr.Out.Header {
				if strings.HasPrefix(http.CanonicalHeaderKey(name), resquiPrefix) {
					delete(pr.Out.Header, name)
				}
			}
			if svc.StripPrefix {
				stripURLPrefix(pr.Out.URL, cleanPrefix(svc.Prefix))
			}
		},
		Transport: conn.Transport,
		ModifyResponse: func(resp *http.Response) error {
			status.Store(int64(resp.StatusCode))
			// Em respostas gRPC Trailers-Only (ex.: erro imediato), grpc-status
			// já chega nos headers iniciais e não há corpo nem trailers finais.
			if isGRPC && resp.Header.Get("Grpc-Status") != "" && len(resp.Trailer) == 0 {
				cw.trailersOnly.Store(true)
			}
			// Também no 101 do WebSocket: o ReverseProxy chama o
			// ModifyResponse antes de sequestrar a conexão.
			resp.Header.Set(MockHeader, svc.Name)
			if !isGRPC && resquiHandlesCORS(svc) {
				deleteCORS(resp.Header)
				writeCORS(resp.Header)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, req *http.Request, err error) {
			if cw.hijacked.Load() {
				// O ReverseProxy já levou a conexão do cliente (o 101 de um
				// WebSocket) e a escrita do 101 falhou: o net/http não aceita
				// mais nada pelo ResponseWriter, e não há resposta a dar.
				return
			}
			var e *ServiceError
			if p := portDownError(s); p != nil {
				// A porta desligou ou trocou antes de o serviço responder (um
				// long polling, uma resposta lenta, um upload em curso): o
				// cliente continua esperando e precisa saber que não foi o
				// serviço que respondeu vazio.
				e = p
				releaseRequest(w, req)
			} else if req.Context().Err() != nil || errors.Is(err, context.Canceled) {
				// O cliente saiu: não há a quem responder.
				return
			} else if !errors.As(err, &e) {
				e = noResponseError(svc.Name, err)
			}
			status.Store(int64(errorStatus(e)))
			m.writeServiceError(w, svc, e, locale, isGRPC)
		},
		ErrorLog: m.proxyLogger(),
	}
	proxy.ServeHTTP(cw, r)
}

// portDownError é a resposta ao pedido encaminhado que ainda não tinha
// resposta do serviço quando a porta s saiu do ar; nil enquanto ela está no
// ar (s nil é o teste com gravador, que não tem porta). O contexto do pedido
// cai pelos dois lados — o cliente que desiste e a porta que desliga ou
// troca —, e só no segundo há alguém esperando: o Shutdown espera o pedido
// ativo, e o manipulador que voltasse sem escrever sairia como um 200 de
// corpo vazio. O desligar (e o fechar do Resqui) cancela o contexto de base
// antes do Shutdown, e a troca de porta só encerra a vida da porta antiga
// (ver server); por isso a base é olhada primeiro.
func portDownError(s *server) *ServiceError {
	switch {
	case s == nil:
		return nil
	case s.base.Err() != nil:
		return &ServiceError{Status: http.StatusServiceUnavailable, State: service.ServiceStateStopped,
			Message: func(locale i18n.Locale) string {
				return i18n.T(locale, "o mock desta coleção foi desligado enquanto o pedido esperava")
			}}
	case s.portLife.Err() != nil:
		// Sem Retry-After: repetir no mesmo endereço não adianta, o mock
		// atende agora em outra porta.
		return &ServiceError{Status: http.StatusServiceUnavailable,
			Message: func(locale i18n.Locale) string {
				return i18n.T(locale, "a porta do mock desta coleção mudou enquanto o pedido esperava")
			}}
	}
	return nil
}

// releaseRequest faz o pedido que a porta que caiu responde terminar logo
// depois da resposta, mesmo com o cliente ainda mandando o corpo: depois do
// manipulador, o net/http lê e descarta o resto do corpo (até 256 KiB) para
// reaproveitar a conexão, e um upload lento seguraria o pedido — e o
// Shutdown da porta, que o espera. Em HTTP/1.x, "Connection: close" evita o
// reaproveitamento; em HTTP/2 o cabeçalho é proibido pela RFC 9113. O prazo
// de leitura no passado faz o descarte acabar na hora em ambos.
func releaseRequest(w http.ResponseWriter, r *http.Request) {
	if r == nil || r.ProtoMajor < 2 {
		w.Header().Set("Connection", "close")
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Unix(1, 0))
}

// stripURLPrefix tira o prefixo p do caminho do pedido de saída, quando o
// caminho está dentro dele (se o caminho não casar, mantém como veio por
// segurança, embora SelectService já restrinja o serviço ao seu prefixo). O
// caminho cru (RawPath) segue junto quando também começa com o prefixo; senão
// é descartado e o net/url escapa o caminho de novo.
func stripURLPrefix(u *neturl.URL, p string) {
	next, ok := stripPrefix(u.Path, p)
	if !ok {
		return
	}
	u.Path = next
	if u.RawPath != "" {
		if raw, ok := stripPrefix(u.RawPath, p); ok {
			u.RawPath = raw
		} else {
			u.RawPath = ""
		}
	}
}

// noResponseError é o 502 de um erro que o transporte não traduziu: o
// serviço fechou a conexão sem responder, mandou uma resposta que não é
// HTTP. Só a primeira linha do erro vai ao cliente.
func noResponseError(name string, err error) *ServiceError {
	cause := firstLine(err.Error())
	return &ServiceError{Status: http.StatusBadGateway, Message: func(locale i18n.Locale) string {
		return i18n.T(locale, "o serviço %s não respondeu: %s", name, cause)
	}}
}

func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// errorStatus é o status com que a porta responde e; um erro sem status
// (que o gerente não deveria mandar) vira 503, o de "o serviço não está
// pronto".
func errorStatus(e *ServiceError) int {
	if e.Status < 400 || e.Status > 599 {
		return http.StatusServiceUnavailable
	}
	return e.Status
}

// writeServiceError escreve a resposta que a porta dá em nome do
// serviço: o status e o Retry-After que o erro pede, o texto no idioma do
// pedido e o estado do serviço, para o cliente (e a pessoa olhando o
// DevTools) saber se é só esperar. No modo "o Resqui cuida", com o CORS dos
// mocks: a resposta é do Resqui, e o front precisa conseguir lê-la.
func (m *Manager) writeServiceError(w http.ResponseWriter, svc PortService, err error, locale i18n.Locale, isGRPC bool) {
	var e *ServiceError
	if !errors.As(err, &e) {
		e = noResponseError(svc.Name, err)
	}
	text := http.StatusText(errorStatus(e))
	if e.Message != nil {
		text = e.Message(locale)
	}
	if isGRPC {
		writeGRPCError(w, grpcCodeFromHTTPStatus(errorStatus(e)), text, svc.Name)
		return
	}
	h := w.Header()
	if resquiHandlesCORS(svc) {
		writeCORS(h)
	}
	if e.RetryAfter > 0 {
		h.Set("Retry-After", strconv.Itoa(int((e.RetryAfter+time.Second-1)/time.Second)))
	}
	h.Set(MockHeader, svc.Name)
	h.Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(errorStatus(e))
	body := map[string]any{
		"error":   text,
		"service": svc.Name,
		"origem":  "resqui/mock",
	}
	if e.State != "" {
		body["estado"] = e.State
	}
	_ = json.NewEncoder(w).Encode(body)
}

// proxyLogger é o log.Logger que o ReverseProxy usa para o que ele mesmo
// nota (a cópia do corpo que falhou no meio): vai ao slog do Manager em
// Debug — é o cliente que saiu ou a porta que desligou, nada que a pessoa
// precise ver —, e nunca à saída de erro do processo.
func (m *Manager) proxyLogger() *log.Logger {
	if m.log == nil {
		return log.New(io.Discard, "", 0)
	}
	return slog.NewLogLogger(m.log.Handler(), slog.LevelDebug)
}

// responseCounter conta os bytes que o serviço mandou ao cliente, para a
// linha do console. Unwrap deixa o ResponseController do ReverseProxy achar
// o Flush (o SSE sai evento a evento) e os prazos do original; Hijack é dele
// para contar também os bytes de um WebSocket, que depois do sequestro não
// passam mais pelo Write.
//
// ctx é o do pedido encaminhado, que cai com a porta (desligar, trocar,
// fechar o Resqui): a conexão sequestrada fecha junto. O ReverseProxy só
// fecha o lado do serviço quando o contexto cai; quando o serviço é que caiu
// antes (salvar o reinicia), ele passa o fim ao cliente com CloseWrite e
// espera o cliente fechar o lado dele — um cliente que não fecha seguraria a
// vaga da conexão e os 2 s da espera dos fluxos ao desligar. Fora do
// desligar, quem o solta é o prazo halfClose (ver countedConn).
//
// Nada disso toca num pedido comum: só a conexão sequestrada (o upgrade)
// ganha o fechamento pelo contexto e o prazo; a resposta que o serviço ainda
// escreve num pedido comum segue pelo ResponseWriter, que o net/http fecha
// quando o manipulador volta.
//
// Em respostas gRPC Trailers-Only (grpc-status já nos headers iniciais),
// Flush suprime descargas prematuras enquanto nenhum byte de corpo foi
// escrito: o ReverseProxy arma um AfterFunc com FlushInterval=-1 e, se ele
// disparar antes do EOF, o net/http fecha os headers com END_STREAM=false e
// envia um DATA vazio final sem frame de trailers — quebrando o cliente gRPC.
type responseCounter struct {
	http.ResponseWriter
	ctx       context.Context
	halfClose time.Duration
	bytes     atomic.Int64
	// trailersOnly indica resposta gRPC com grpc-status nos headers iniciais.
	trailersOnly atomic.Bool
	// hijacked diz que a conexão do cliente já é do ReverseProxy (o 101):
	// o ErrorHandler não pode mais escrever pelo ResponseWriter.
	hijacked atomic.Bool
}

func (c *responseCounter) Write(b []byte) (int, error) {
	n, err := c.ResponseWriter.Write(b)
	c.bytes.Add(int64(n))
	return n, err
}

func (c *responseCounter) Flush() {
	if c.trailersOnly.Load() && c.bytes.Load() == 0 {
		return
	}
	_ = http.NewResponseController(c.ResponseWriter).Flush()
}

func (c *responseCounter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (c *responseCounter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, brw, err := http.NewResponseController(c.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, err
	}
	c.hijacked.Store(true)
	if c.ctx != nil {
		// Sem o stop: o contexto cai de qualquer jeito no fim do forward
		// (o defer cancel), e fechar de novo a conexão que o ReverseProxy
		// já fechou não faz nada.
		context.AfterFunc(c.ctx, func() { _ = conn.Close() })
	}
	return &countedConn{Conn: conn, bytes: &c.bytes, halfClose: c.halfClose}, brw, nil
}

// countedConn é a conexão sequestrada de um WebSocket encaminhado, que
// conta o que vai ao cliente. CloseWrite segue para a original: é por ele
// que o ReverseProxy passa adiante o fim do lado do serviço.
//
// Depois do CloseWrite, a conexão fica meio-fechada por halfClose e
// então fecha inteira: o ReverseProxy só volta quando os dois lados acabam,
// e um cliente que não fecha o dele ao ver o fim (um cliente de linha de
// comando; o navegador fecha na hora) seguraria a vaga do serviço e a
// goroutine até a porta desligar. O prazo deixa o cliente terminar de mandar
// o que já estava a caminho. Só o fim do lado do serviço dispara o prazo: um
// WebSocket saudável, em que os dois lados seguem falando, nunca chega aqui.
type countedConn struct {
	net.Conn
	bytes     *atomic.Int64
	halfClose time.Duration
	timer     atomic.Pointer[time.Timer]
}

func (c *countedConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.bytes.Add(int64(n))
	return n, err
}

func (c *countedConn) CloseWrite() error {
	cw, ok := c.Conn.(interface{ CloseWrite() error })
	if !ok {
		return c.Conn.Close()
	}
	err := cw.CloseWrite()
	if c.halfClose > 0 {
		c.timer.Store(time.AfterFunc(c.halfClose, func() { _ = c.Conn.Close() }))
	}
	return err
}

// Close fecha a conexão e desarma o prazo do meio-fechamento: o
// ReverseProxy fecha a conexão quando os dois lados acabam, e o relógio não
// tem mais o que fazer.
func (c *countedConn) Close() error {
	if t := c.timer.Load(); t != nil {
		t.Stop()
	}
	return c.Conn.Close()
}
