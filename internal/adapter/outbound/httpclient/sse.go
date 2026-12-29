package httpclient

import (
	"bufio"
	"bytes"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Limites do que um fluxo deixa guardado. Ele pode durar horas: o que passa
// daqui continua sendo entregue ao vivo, só não fica na memória para o
// histórico. maxSSELineBytes é o teto de uma linha só, para um servidor que nunca
// manda quebra de linha não crescer o buffer sem fim.
//
// maxSSEEventBytes é o teto dos dados de UM evento, que se acumulam linha a linha
// até a linha em branco: sem ele, um servidor que manda `data:` sem nunca
// fechar o evento — ou um fluxo comprimido pequeno que se expande — cresceria
// a memória sem fim. maxSSEStoredBytes soma os dados dos eventos guardados, que
// sem teto poderiam chegar a 500 vezes o de um evento.
const (
	maxStoredEvents   = 500
	maxSSELineBytes   = 1 << 20
	maxSSEEventBytes  = maxBodyBytes
	maxSSEStoredBytes = maxBodyBytes
)

// errEventTooLarge encerra a leitura de um fluxo cujo evento passou do teto.
var errEventTooLarge = i18n.New("um evento do fluxo passou de 10 MiB sem terminar; a leitura parou")

// isEventStream diz se o content-type anuncia um fluxo de eventos.
func isEventStream(contentType string) bool {
	mediaType, _, _ := strings.Cut(contentType, ";")
	return strings.EqualFold(strings.TrimSpace(mediaType), "text/event-stream")
}

// Stream recebe uma resposta em fluxo: primeiro os metadados, depois cada
// evento assim que ele chega. Devolver erro interrompe a leitura — é assim que
// quem está do outro lado desiste sem esperar o servidor terminar.
type Stream interface {
	// Started é chamado uma vez, com status, headers e conexão já conhecidos.
	Started(resp *execution.Response) error
	Event(e execution.SSEEvent) error
}

// readSSEEvents consome o corpo em text/event-stream, entregando cada evento
// pronto. Devolve os primeiros eventos (para o histórico), quantos chegaram ao
// todo e quantos bytes foram lidos.
func readSSEEvents(body io.Reader, dst Stream, started time.Time) (stored []execution.SSEEvent, total int, readBytes int64, err error) {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 64*1024), maxSSELineBytes)
	sc.Split(scanSSELines)

	var current sseEventBuilder
	storedBytes := 0
	deliver := func(e execution.SSEEvent) error {
		total++
		e.Index = total
		e.ElapsedMS = millis(time.Since(started))
		if len(stored) < maxStoredEvents && storedBytes+len(e.Data) <= maxSSEStoredBytes {
			stored = append(stored, e)
			storedBytes += len(e.Data)
		}
		return dst.Event(e)
	}

	for sc.Scan() {
		line := sc.Text()
		readBytes += int64(len(line)) + 1

		switch {
		case line == "":
			if e, ok := current.flush(); ok {
				if err := deliver(e); err != nil {
					return stored, total, readBytes, err
				}
			}
		case strings.HasPrefix(line, ":"):
			// Comentário: não interrompe o evento que estiver sendo montado.
			text := strings.TrimSpace(line[1:])
			if err := deliver(execution.SSEEvent{Comment: &text}); err != nil {
				return stored, total, readBytes, err
			}
		default:
			if err := current.addField(line); err != nil {
				return stored, total, readBytes, err
			}
		}
	}
	// Um fluxo cortado no meio pode deixar um evento sem a linha em branco que
	// o fecharia; entregá-lo é mais útil do que sumir com ele.
	if e, ok := current.flush(); ok {
		if err := deliver(e); err != nil {
			return stored, total, readBytes, err
		}
	}
	return stored, total, readBytes, sc.Err()
}

// sseEventBuilder acumula as linhas de um evento até a linha em branco que o despacha.
type sseEventBuilder struct {
	name string
	data []string
	// size soma os dados acumulados, contra o teto maxSSEEventBytes.
	size      int
	id        string
	retry     int
	hasFields bool
}

// addField interpreta uma linha `nome: valor` do protocolo. O erro é o do teto
// de um evento.
func (e *sseEventBuilder) addField(line string) error {
	name, value, _ := strings.Cut(line, ":")
	value = strings.TrimPrefix(value, " ")
	e.hasFields = true
	switch name {
	case "event":
		e.name = value
	case "data":
		e.size += len(value) + 1
		if e.size > maxSSEEventBytes {
			return errEventTooLarge
		}
		e.data = append(e.data, value)
	case "id":
		// O protocolo manda ignorar um id com byte nulo dentro.
		if !strings.ContainsRune(value, 0) {
			e.id = value
		}
	case "retry":
		if ms, err := strconv.Atoi(value); err == nil && ms >= 0 {
			e.retry = ms
		}
	}
	return nil
}

// flush despacha o evento acumulado e zera o acumulador. Sem nenhum campo
// reconhecido não há evento: linhas soltas não viram mensagem.
func (e *sseEventBuilder) flush() (execution.SSEEvent, bool) {
	if !e.hasFields {
		return execution.SSEEvent{}, false
	}
	out := execution.SSEEvent{Event: e.name, Data: strings.Join(e.data, "\n"), ID: e.id, Retry: e.retry}
	*e = sseEventBuilder{}
	return out, true
}

// scanSSELines separa linhas por \n, \r\n ou \r, as três quebras que o protocolo
// aceita. O bufio.ScanLines só conhece as duas primeiras.
func scanSSELines(data []byte, atEOF bool) (int, []byte, error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		// Um \r no fim do buffer pode ser a primeira metade de um \r\n que
		// ainda não chegou; esperar evita quebrar a linha em duas.
		if data[i] == '\r' && i == len(data)-1 && !atEOF {
			return 0, nil, nil
		}
		advance := i + 1
		if data[i] == '\r' && i+1 < len(data) && data[i+1] == '\n' {
			advance++
		}
		return advance, data[:i], nil
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}
