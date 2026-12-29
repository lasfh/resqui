package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/redact"
)

const (
	// maxStreamItems é quantos eventos ou mensagens LastStreams devolve por
	// requisição: o contexto leva até cinco, e ler o resto da lista (o
	// histórico guarda até 256 KiB por execução) seria cópia jogada fora.
	maxStreamItems = 5
	// maxStreamCandidates é quantas execuções de cada requisição, das mais
	// recentes, LastStreams abre à procura da sessão em fluxo. A escolha delas
	// usa só as colunas; só estas têm o JSON aberto. Uma sessão de WebSocket que
	// caiu antes da primeira mensagem não tira a amostra da anterior, e o custo
	// continua limitado com o histórico cheio.
	maxStreamCandidates = 5
)

// LastStreams devolve, para cada requisição em targets (id → método atual), a
// sessão em fluxo mais recente: WebSocket com ao menos uma mensagem ou SSE com
// ao menos um evento não comentário. SSE só vale se for a execução HTTP mais
// recente do método atual. Os itens são filtrados no SQL com json_each e
// json_valid para limitar custo e isolar linhas corrompidas.
func (s *Repository) LastStreams(ctx context.Context, targets map[string]string) (map[string]execution.ReceivedStream, error) {
	out := map[string]execution.ReceivedStream{}
	if len(targets) == 0 {
		return out, nil
	}
	values := make([]string, 0, len(targets))
	args := make([]any, 0, 2*len(targets)+3)
	for _, id := range slices.Sorted(maps.Keys(targets)) {
		values = append(values, "(?, ?)")
		args = append(args, id, strings.ToUpper(strings.TrimSpace(targets[id])))
	}
	// Na ordem em que aparecem na consulta: o teto das candidatas, o dos
	// eventos e o das mensagens.
	args = append(args, maxStreamCandidates, maxStreamItems, maxStreamItems)
	// O json_valid vem antes de abrir o documento, e o json_type da lista e de
	// cada item antes de olhar dentro dele, pelo motivo de LastResponses: um
	// JSON quebrado ou de outra forma (um banco mexido à mão) é erro da
	// consulta inteira e apagaria a amostra de todos os alvos.
	rows, err := s.db.QueryContext(ctx, `
		WITH alvos(request_id, method) AS (VALUES `+strings.Join(values, ", ")+`),
		candidatas AS (
			SELECT h.rowid AS linha, h.request_id,
				row_number() OVER (PARTITION BY h.request_id ORDER BY h.created_at DESC, h.rowid DESC) AS ordem
			FROM history h JOIN alvos a ON a.request_id = h.request_id
			WHERE h.method = 'WS' OR (upper(h.method) = a.method AND h.status > 0)
		),
		documentos AS (
			SELECT c.request_id, c.ordem, h.method,
				CASE WHEN json_valid(h.response) THEN h.response END AS doc
			FROM candidatas c JOIN history h ON h.rowid = c.linha
			WHERE c.ordem <= ?
		)
		SELECT d.request_id, d.method, d.doc IS NOT NULL,
			CASE WHEN d.doc IS NOT NULL THEN json_extract(d.doc, '$.webSocket', '$.stream', '$.contentType',
				'$.request.url', '$.request.headers', '$.cookies') END,
			CASE WHEN json_type(d.doc, '$.events') = 'array' THEN (
				SELECT json_group_array(json(e.value)) FROM (
					SELECT value FROM json_each(d.doc, '$.events')
					WHERE type = 'object' AND json_type(value, '$.comment') IS NULL
					ORDER BY key LIMIT ?) e) END,
			CASE WHEN json_type(d.doc, '$.messages') = 'array' THEN (
				SELECT json_group_array(json(m.value)) FROM (
					SELECT value FROM json_each(d.doc, '$.messages')
					WHERE type = 'object'
					ORDER BY key LIMIT ?) m) END
		FROM documentos d
		ORDER BY d.request_id, d.ordem`, args...)
	if err != nil {
		return nil, i18n.Errorf("ler as últimas sessões em fluxo do histórico: %w", err)
	}
	defer rows.Close()
	// seenHTTP diz, por requisição, que a execução HTTP mais recente já
	// passou: as respostas em fluxo mais antigas que ela não valem mais.
	seenHTTP := map[string]bool{}
	for rows.Next() {
		var id, method string
		var valid bool
		var fields, events, messages sql.NullString
		if err := rows.Scan(&id, &method, &valid, &fields, &events, &messages); err != nil {
			return nil, i18n.Errorf("ler as últimas sessões em fluxo do histórico: %w", err)
		}
		if _, found := out[id]; found || !valid {
			continue
		}
		var flags struct {
			socket, stream   *bool
			contentType, url *string
			sentHeaders      map[string][]string
			cookies          []execution.ResponseCookie
		}
		// Um campo com outro tipo não derruba a leitura: o que não se entende
		// fica zerado, como em LastResponses.
		var list []json.RawMessage
		_ = json.Unmarshal([]byte(fields.String), &list)
		for i, dst := range []any{&flags.socket, &flags.stream, &flags.contentType, &flags.url, &flags.sentHeaders, &flags.cookies} {
			if i < len(list) {
				_ = json.Unmarshal(list[i], dst)
			}
		}
		r := execution.ReceivedStream{Method: method, WebSocket: method == "WS" || valueOr(flags.socket)}
		if r.WebSocket {
			_ = json.Unmarshal([]byte(messages.String), &r.Messages)
			if len(r.Messages) == 0 {
				continue
			}
		} else {
			if seenHTTP[id] {
				continue
			}
			seenHTTP[id] = true
			if !valueOr(flags.stream) && !isEventStream(valueOr(flags.contentType)) {
				continue
			}
			_ = json.Unmarshal([]byte(events.String), &r.Events)
			if len(r.Events) == 0 {
				continue
			}
		}
		r.Secrets = redact.ResponseSecrets(&execution.Response{
			Request: execution.ExecutedRequest{URL: valueOr(flags.url), Headers: flags.sentHeaders},
			Cookies: flags.cookies,
		})
		out[id] = r
	}
	if err := rows.Err(); err != nil {
		return nil, i18n.Errorf("ler as últimas sessões em fluxo do histórico: %w", err)
	}
	return out, nil
}
