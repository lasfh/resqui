// Package mcp expõe o Resqui a agentes de IA pelo Model Context Protocol.
//
// O servidor MCP não abre o banco: ele conversa com a instância do Resqui que
// já está no ar, pela mesma API HTTP que a interface usa. São três motivos. O
// SQLite aceita um escritor só, e um segundo processo gravando por baixo
// brigaria com a janela aberta. A instância viva é quem tem o servidor de mocks
// e o indicador na barra de menu, então ligar um mock por aqui precisa chegar
// até ela. E, passando pela API, as travas de token e de host que já existem
// valem também para o agente, em vez de virar uma segunda porta de entrada.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

const (
	// shortTimeout vale para as chamadas que só mexem no banco local.
	shortTimeout = 30 * time.Second
	// longTimeout vale para executar uma requisição: quem responde é a API sob
	// teste, e o limite de verdade é o timeout da coleção, que chega a 600s.
	longTimeout = 11 * time.Minute
	// runTimeout vale para uma rodada de coleção: são muitas requisições, com
	// atraso entre elas, e quem decide parar antes é o agente ao cancelar.
	runTimeout = 2 * time.Hour
	// maxErrorBody limita o corpo lido de uma resposta de erro.
	maxErrorBody = 8 << 10
)

// tokenHeader é o mesmo header que a interface usa.
const tokenHeader = "X-Resqui-Token"

// clientHeader e clientMCP dizem à API que a chamada vem do servidor MCP
// (handler.ClientHeader e handler.ClientMCP; o teste contra a API real
// confere que são os mesmos). É por eles que a API recusa ao agente o que só
// a pessoa decide — confiar numa coleção que um agente escreveu, tirar a
// marca de origem num PUT. Não é credencial: é o código das tools, e não o
// agente, que decide o que vai aqui, e por isso ele segue em toda chamada.
const (
	clientHeader = "X-Resqui-Client"
	clientMCP    = "mcp"
)

// Client fala com a API de uma instância do Resqui.
type Client struct {
	mu    sync.RWMutex
	base  string
	token string
	http  *http.Client
	// locale vai em Accept-Language em toda chamada: as mensagens da API
	// (erros, avisos de importação, relatos de execução) chegam ao agente na
	// mesma língua das descrições das tools. Vazio não manda o header, e a
	// API responde em pt-BR, como antes.
	locale i18n.Locale
}

// Redirect aponta este cliente para outra instância do Resqui em tempo de
// execução (usado por select_workspace).
func (c *Client) Redirect(addr, token string) {
	c.mu.Lock()
	c.base = "http://" + reachableAddr(addr)
	c.token = token
	c.mu.Unlock()
}

// CurrentAddress devolve a URL base ativa do cliente.
func (c *Client) CurrentAddress() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.base
}

func (c *Client) currentTarget() (base, token string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.base, c.token
}

// NewClient aponta para o Resqui que escuta em addr.
func NewClient(addr, token string) *Client {
	// Sem Timeout no cliente: cada chamada traz o seu, porque executar uma
	// requisição e listar coleções não têm a mesma paciência.
	return &Client{base: "http://" + reachableAddr(addr), token: token, http: &http.Client{}}
}

// reachableAddr troca o host curinga por localhost: `:7378` é como se
// escreve "escute em tudo", mas não é um endereço para onde se disca.
func reachableAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// ErrNoInstance diz que não há Resqui atendendo no endereço.
var ErrNoInstance = i18n.New("nenhuma instância do Resqui respondeu")

// SetLocale faz o cliente pedir as respostas da API no idioma l.
func (c *Client) SetLocale(l i18n.Locale) { c.locale = l }

// Ping confirma que quem atende no endereço é mesmo um Resqui. A porta
// ocupada não basta: pode ser outro programa, e aí todo o resto falharia com
// mensagens que não explicam nada.
func (c *Client) Ping(ctx context.Context) error {
	base, _ := c.currentTarget()
	var health struct {
		Service string `json:"service"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/health", nil, "", &health, shortTimeout); err != nil {
		return i18n.Errorf("%w em %s: %w", ErrNoInstance, base, err)
	}
	if health.Service != "resqui" {
		return i18n.Errorf("%w: %s responde, mas não é o Resqui", ErrNoInstance, base)
	}
	return nil
}

// Get busca um recurso e decodifica em dst.
func (c *Client) Get(ctx context.Context, path string, dst any) error {
	return c.do(ctx, http.MethodGet, path, nil, "", dst, shortTimeout)
}

// Send manda um corpo JSON e decodifica a resposta em dst, que pode ser nil.
func (c *Client) Send(ctx context.Context, method, path string, body, dst any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return i18n.Errorf("montar o corpo: %w", err)
	}
	return c.do(ctx, method, path, bytes.NewReader(b), "application/json", dst, shortTimeout)
}

// SendFile manda bytes crus, como faz a importação de uma coleção.
func (c *Client) SendFile(ctx context.Context, path string, data []byte, dst any) error {
	return c.do(ctx, http.MethodPost, path, bytes.NewReader(data), "application/octet-stream", dst, shortTimeout)
}

// Execute dispara uma requisição salva, com a paciência de quem espera a rede.
func (c *Client) Execute(ctx context.Context, path string, body, dst any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return i18n.Errorf("montar o corpo: %w", err)
	}
	return c.do(ctx, http.MethodPost, path, bytes.NewReader(b), "application/json", dst, longTimeout)
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader,
	contentType string, dst any, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	base, token := c.currentTarget()
	req, err := http.NewRequestWithContext(ctx, method, base+path, body)
	if err != nil {
		return err
	}
	c.identify(req, token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= http.StatusBadRequest {
		return parseAPIError(resp, c.locale)
	}
	if dst == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

// identify põe em toda chamada o token, a identificação do MCP e o idioma.
func (c *Client) identify(req *http.Request, token string) {
	if token != "" {
		req.Header.Set(tokenHeader, token)
	}
	req.Header.Set(clientHeader, clientMCP)
	if c.locale != "" {
		req.Header.Set("Accept-Language", string(c.locale))
	}
}

// Delete remove um recurso. Só serve para desfazer o que uma tool acabou de
// criar — nenhuma tool apaga o que a pessoa fez.
func (c *Client) Delete(ctx context.Context, path string) error {
	return c.do(ctx, http.MethodDelete, path, nil, "", nil, shortTimeout)
}

// maxEventLine limita uma linha do fluxo de eventos. Um evento de requisição
// traz testes e console, e um script descuidado escreve megabytes no console;
// passado o limite, a leitura falha em vez de crescer sem fim.
const maxEventLine = 16 << 20

// Stream faz um POST cuja resposta é text/event-stream e entrega cada
// evento, na ordem, a onEvent; para quando o servidor fecha o fluxo, quando
// onEvent devolve erro ou quando ctx é cancelado — e cancelar fecha a
// conexão, que é como a API sabe que deve parar a rodada. Erro descoberto antes
// de o fluxo abrir chega como resposta JSON comum, e vira erro aqui.
func (c *Client) Stream(ctx context.Context, path string, body any, onEvent func(kind string, data []byte) error) error {
	b, err := json.Marshal(body)
	if err != nil {
		return i18n.Errorf("montar o corpo: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()

	base, token := c.currentTarget()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	c.identify(req, token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return parseAPIError(resp, c.locale)
	}
	return readEvents(resp.Body, onEvent)
}

// readEvents separa o text/event-stream nos eventos do envelope que a API usa:
// uma linha `event:` com o tipo, linhas `data:` com o JSON, e uma linha em
// branco fechando o evento. Comentários e campos que a API não manda são
// ignorados, como manda a especificação do formato.
func readEvents(r io.Reader, onEvent func(kind string, data []byte) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), maxEventLine)
	var kind string
	var data []byte
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if kind != "" || len(data) > 0 {
				if err := onEvent(kind, data); err != nil {
					return err
				}
			}
			kind, data = "", nil
		case strings.HasPrefix(line, "event:"):
			kind = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			if len(data) > 0 {
				data = append(data, '\n')
			}
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " ")...)
		}
	}
	if err := sc.Err(); err != nil {
		return i18n.Errorf("ler o fluxo de eventos: %w", err)
	}
	// Um último evento sem a linha em branco final ainda vale: o servidor pode
	// ter fechado logo depois de escrevê-lo.
	if kind != "" || len(data) > 0 {
		return onEvent(kind, data)
	}
	return nil
}

// apiError é a resposta de erro do Resqui, com o status para quem precisa
// distinguir um 404 de uma falha — a leitura das globais, por exemplo, trata a
// rota ausente de uma instância antiga como "não há globais".
type apiError struct {
	Status  int
	Message string
}

func (e *apiError) Error() string { return e.Message }

// parseAPIError traduz a resposta de erro do Resqui, que vem como {"error": "..."}
// e já no idioma pedido. Sem a mensagem, a frase de reserva sai no idioma l
// do cliente.
func parseAPIError(resp *http.Response, l i18n.Locale) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	var failure struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(b, &failure); err == nil && failure.Error != "" {
		return &apiError{Status: resp.StatusCode, Message: failure.Error}
	}
	return &apiError{Status: resp.StatusCode, Message: i18n.T(l, "a API respondeu %s", resp.Status)}
}

// statusOf devolve o status HTTP de um erro da API, ou zero quando o erro é de
// outra natureza (rede, JSON).
func statusOf(err error) int {
	if e, ok := errors.AsType[*apiError](err); ok {
		return e.Status
	}
	return 0
}
