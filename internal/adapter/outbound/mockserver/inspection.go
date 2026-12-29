package mockserver

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
)

const (
	// inspectionCapacity limita quantas entradas recentes ficam em memória por coleção.
	inspectionCapacity = 200
	// maxInspectionBodyBytes limita a captura de corpo de requisição/resposta no inspetor.
	maxInspectionBodyBytes = 64 << 10
	// inspectionSubscriberBuffer é a folga de cada assinante SSE antes de descartar eventos.
	inspectionSubscriberBuffer = 64
)

type inspectionRing struct {
	entries []dommock.MockTrafficEntry
	// lastSeq é o maior seq já gravado nesta coleção (0 antes da primeira entrada).
	lastSeq uint64
	// dropped acumula quantas entradas saíram do anel por lotação.
	dropped     uint64
	subscribers map[*inspectionSubscriber]struct{}
}

type inspectionSubscriber struct {
	ch chan dommock.MockTrafficEvent
}

// inspectionRegistry guarda o ring buffer e os assinantes ao vivo por coleção.
type inspectionRegistry struct {
	mu      sync.Mutex
	byCol   map[string]*inspectionRing
	nextSeq uint64
}

func newInspectionRegistry() *inspectionRegistry {
	return &inspectionRegistry{byCol: make(map[string]*inspectionRing)}
}

func (r *inspectionRegistry) record(collectionID string, entry dommock.MockTrafficEntry) {
	if r == nil || collectionID == "" {
		return
	}
	r.mu.Lock()
	ring := r.byCol[collectionID]
	if ring == nil {
		ring = &inspectionRing{subscribers: make(map[*inspectionSubscriber]struct{})}
		r.byCol[collectionID] = ring
	}
	r.nextSeq++
	entry.Seq = r.nextSeq
	if entry.Timestamp.IsZero() {
		entry.Timestamp = shared.NewTimestamp(time.Now().UTC())
	}
	ring.lastSeq = entry.Seq
	if len(ring.entries) >= inspectionCapacity {
		copy(ring.entries, ring.entries[1:])
		ring.entries[len(ring.entries)-1] = entry
		ring.dropped++
	} else {
		ring.entries = append(ring.entries, entry)
	}
	copied := entry
	event := dommock.MockTrafficEvent{Entry: &copied}
	for sub := range ring.subscribers {
		select {
		case sub.ch <- event:
		default:
		}
	}
	r.mu.Unlock()
}

func (r *inspectionRegistry) clear(collectionID string) {
	if r == nil || collectionID == "" {
		return
	}
	r.mu.Lock()
	ring := r.byCol[collectionID]
	if ring == nil {
		r.mu.Unlock()
		return
	}
	ring.entries = nil
	ring.dropped = 0
	event := dommock.MockTrafficEvent{Cleared: true}
	for sub := range ring.subscribers {
		select {
		case sub.ch <- event:
		default:
		}
	}
	r.mu.Unlock()
}

func (r *inspectionRegistry) subscribe(collectionID string, after uint64) (backlog []dommock.MockTrafficEntry, dropped uint64, reset bool, ch <-chan dommock.MockTrafficEvent, cancel func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ring := r.byCol[collectionID]
	if ring == nil {
		ring = &inspectionRing{subscribers: make(map[*inspectionSubscriber]struct{})}
		r.byCol[collectionID] = ring
	}
	// Se o cliente veio de uma sessão anterior do processo, o after é maior que
	// o último seq emitido agora: sinaliza reset para ele esvaziar a tela.
	if after > r.nextSeq {
		reset = true
		after = 0
	}
	if len(ring.entries) > 0 {
		first := ring.entries[0].Seq
		if after > 0 && after+1 < first {
			dropped = first - (after + 1)
		}
		for _, e := range ring.entries {
			if e.Seq > after {
				backlog = append(backlog, e)
			}
		}
	}
	sub := &inspectionSubscriber{ch: make(chan dommock.MockTrafficEvent, inspectionSubscriberBuffer)}
	ring.subscribers[sub] = struct{}{}
	var once sync.Once
	cancel = func() {
		once.Do(func() {
			r.mu.Lock()
			if ring := r.byCol[collectionID]; ring != nil {
				delete(ring.subscribers, sub)
			}
			close(sub.ch)
			r.mu.Unlock()
		})
	}
	return backlog, dropped, reset, sub.ch, cancel
}

// removeCollection descarta o histórico em memória quando uma coleção deixa de existir.
func (r *inspectionRegistry) removeCollection(collectionID string) {
	if r == nil || collectionID == "" {
		return
	}
	r.mu.Lock()
	ring := r.byCol[collectionID]
	delete(r.byCol, collectionID)
	r.mu.Unlock()
	if ring == nil {
		return
	}
	// Não fecha os canais aqui porque o cancelador do assinante é quem fecha;
	// o encerramento da conexão SSE remove naturalmente.
}

// responseCapturer envolve http.ResponseWriter para inspecionar status,
// headers e até maxInspectionBodyBytes do corpo sem interferir em SSE ou WS.
type responseCapturer struct {
	http.ResponseWriter
	status        int
	statusWritten bool
	buf           bytes.Buffer
	truncated     bool
	hijacked      atomic.Bool
	// ignoreBody evita bufferizar corpos de serviços em contêiner/WS.
	ignoreBody bool
}

func (c *responseCapturer) WriteHeader(code int) {
	if !c.statusWritten {
		c.status = code
		c.statusWritten = true
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *responseCapturer) Write(b []byte) (int, error) {
	if !c.statusWritten {
		c.status = http.StatusOK
		c.statusWritten = true
	}
	if !c.ignoreBody && !c.hijacked.Load() && len(b) > 0 {
		remaining := maxInspectionBodyBytes - c.buf.Len()
		if remaining > 0 {
			if len(b) > remaining {
				c.buf.Write(b[:remaining])
				c.truncated = true
			} else {
				c.buf.Write(b)
			}
		} else {
			c.truncated = true
		}
	}
	return c.ResponseWriter.Write(b)
}

func (c *responseCapturer) Flush() {
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (c *responseCapturer) Unwrap() http.ResponseWriter {
	return c.ResponseWriter
}

func (c *responseCapturer) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, brw, err := http.NewResponseController(c.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, err
	}
	c.hijacked.Store(true)
	if !c.statusWritten {
		c.status = http.StatusSwitchingProtocols
		c.statusWritten = true
	}
	return conn, brw, nil
}

// contentEncodings extrai os tokens de Content-Encoding na ordem em que
// foram aplicados, ignorando valores vazios e "identity".
func contentEncodings(h http.Header) []string {
	var out []string
	for _, line := range h.Values("Content-Encoding") {
		for _, item := range strings.Split(line, ",") {
			item = strings.ToLower(strings.TrimSpace(item))
			if item != "" && item != "identity" {
				out = append(out, item)
			}
		}
	}
	return out
}

func supportedInspectionEncodings(encodings []string) bool {
	for _, c := range encodings {
		switch c {
		case "gzip", "x-gzip", "deflate":
		default:
			return false
		}
	}
	return true
}

// decodeContent abre o leitor correspondente à codificação HTTP. Em
// "deflate", aceita tanto zlib (RFC 9110) quanto deflate cru enviado por
// alguns servidores.
func decodeContent(r io.Reader, encoding string) (io.ReadCloser, error) {
	switch encoding {
	case "gzip", "x-gzip":
		return gzip.NewReader(r)
	case "deflate":
		var header [2]byte
		n, err := io.ReadFull(r, header[:])
		r = io.MultiReader(bytes.NewReader(header[:n]), r)
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if n == 2 && (uint16(header[0])<<8|uint16(header[1]))%31 == 0 && header[0]&0x0f == 8 {
			return zlib.NewReader(r)
		}
		return flate.NewReader(r), nil
	default:
		return nil, errors.New("unsupported content encoding") //i18n:keep erro interno nunca exposto; o inspetor volta para os bytes brutos
	}
}

// decompressInspectionBody desfaz gzip/deflate apenas para exibição e captura
// no inspetor ao vivo, sem alterar os bytes entregues ao cliente. O limite
// impede que um payload comprimido pequeno expanda sem controle em memória.
func decompressInspectionBody(raw []byte, h http.Header, limit int, inputTruncated bool) (text string, truncated bool) {
	if len(raw) == 0 {
		return "", inputTruncated
	}
	encodings := contentEncodings(h)
	if len(encodings) == 0 || !supportedInspectionEncodings(encodings) {
		return string(raw), inputTruncated
	}

	var (
		r       io.Reader = bytes.NewReader(raw)
		closers []io.Closer
	)
	defer func() {
		for i := len(closers) - 1; i >= 0; i-- {
			_ = closers[i].Close()
		}
	}()
	// A descompressão ocorre na ordem inversa em que o Content-Encoding foi aplicado.
	for i := len(encodings) - 1; i >= 0; i-- {
		dec, err := decodeContent(r, encodings[i])
		if err != nil {
			return string(raw), inputTruncated
		}
		closers = append(closers, dec)
		r = dec
	}

	out, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if len(out) > limit {
		return string(out[:limit]), true
	}
	if err != nil {
		if inputTruncated && len(out) > 0 {
			return string(out), true
		}
		return string(raw), inputTruncated
	}
	return string(out), inputTruncated
}

// readBodyPrefix lê até limit bytes do corpo da requisição preservando o
// restante intacto para os handlers seguintes (mock com código ou proxy).
func readBodyPrefix(r *http.Request, limit int) (text string, truncated bool) {
	if r == nil || r.Body == nil || r.Method == http.MethodGet || r.Method == http.MethodHead {
		return "", false
	}
	orig := r.Body
	prefix, err := io.ReadAll(io.LimitReader(orig, int64(limit)+1))
	r.Body = &prefixedBody{Reader: io.MultiReader(bytes.NewReader(prefix), orig), closer: orig}
	if err != nil || len(prefix) == 0 {
		return "", false
	}
	raw := prefix
	if len(prefix) > limit {
		truncated = true
		raw = prefix[:limit]
	}
	return decompressInspectionBody(raw, r.Header, limit, truncated)
}

type prefixedBody struct {
	io.Reader
	closer io.Closer
}

func (c *prefixedBody) Close() error {
	return c.closer.Close()
}

func cloneHeaders(h http.Header) map[string][]string {
	if len(h) == 0 {
		return nil
	}
	out := make(map[string][]string, len(h))
	for k, vals := range h {
		copied := make([]string, len(vals))
		copy(copied, vals)
		out[k] = copied
	}
	return out
}
