package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/redact"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Limites do que o histórico guarda, para que ele não infle o banco
// indefinidamente: é um registro para reler, não uma cópia de tudo que passou.
const (
	// maxHistoryBody vale para o corpo da resposta e para o corpo enviado.
	maxHistoryBody = 256 * 1024
	// maxHistoryStream é quanto conteúdo de eventos (SSE) ou de mensagens
	// (WebSocket) fica guardado por execução. Cada evento pode ter até 1 MiB e
	// cada mensagem até 10 MiB, então contar itens não basta: o limite é em
	// bytes, e ficam os primeiros que couberem.
	maxHistoryStream = 256 * 1024
	// maxHistoryEntries é quantas execuções ficam; as mais antigas saem.
	maxHistoryEntries = 1000
	// maxHistoryTests conta itens, como maxHistoryConsole: um script num laço
	// produz milhares de pm.test ou de console.log, e ListHistory devolve a
	// resposta inteira de até 500 execuções de uma vez.
	maxHistoryTests = 200
	// maxHistoryConsole é quantas entradas do console ficam por execução.
	maxHistoryConsole = 200
	// maxHistoryConsoleBytes soma as mensagens do console: duzentas linhas
	// pequenas cabem, duzentos JSON.stringify de uma resposta grande não.
	maxHistoryConsoleBytes = 64 * 1024
	// maxHistoryScriptItems vale para as mudanças de variável e para os
	// avisos do relato dos scripts: os primeiros contam a história, e o resto
	// costuma ser o mesmo aviso repetido.
	maxHistoryScriptItems = 20
	// maxHistoryScriptText é o tamanho de cada texto avulso do relato dos
	// scripts: nome e erro de teste, aviso, erro da fase, chave de variável.
	// Folgado para uma mensagem de asserção comum; o que passa disso é, quase
	// sempre, uma resposta inteira impressa dentro da mensagem.
	maxHistoryScriptText = 2 * 1024
)

// truncationMark fecha um corpo enviado que não coube inteiro no histórico.
const truncationMark = "\n… (cortado no histórico)"

// truncateText corta s em no máximo limit bytes sem partir um caractere UTF-8
// ao meio.
func truncateText(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// trimResponse devolve a resposta como ela vai para o histórico. A original não é
// alterada: é ela que quem executou ainda vai receber.
func trimResponse(resp *execution.Response) *execution.Response {
	if resp == nil {
		return nil
	}
	out := *resp

	if len(out.Body) > maxHistoryBody {
		if out.BodyBase64 {
			// Base64 só se decodifica em blocos de quatro caracteres.
			out.Body = out.Body[:maxHistoryBody-maxHistoryBody%4]
		} else {
			out.Body = truncateText(out.Body, maxHistoryBody)
		}
		out.BodyTruncated = true
	}
	if len(out.Request.Body) > maxHistoryBody {
		out.Request.Body = truncateText(out.Request.Body, maxHistoryBody) + truncationMark
	}

	// EventCount e MessageCount seguem dizendo o total: quem relê sabe que
	// houve mais do que está guardado.
	remaining := maxHistoryStream
	for i, e := range out.Events {
		if remaining -= len(e.Data); remaining < 0 {
			out.Events = out.Events[:i]
			break
		}
	}
	remaining = maxHistoryStream
	for i, m := range out.Messages {
		if remaining -= len(m.Data); remaining < 0 {
			out.Messages = out.Messages[:i]
			break
		}
	}

	// Reatar a fatia não mexe na original. O que tem texto cortado — testes,
	// console, mudanças e avisos — ganha cópia própria antes do corte, e o
	// relato, que é ponteiro, é copiado sempre.
	if len(out.Tests) > maxHistoryTests {
		out.Tests = out.Tests[:maxHistoryTests]
	}
	out.Tests = trimTests(out.Tests)
	out.Console = trimConsole(out.Console)
	// Os avisos do transporte seguem os mesmos tetos dos avisos dos scripts:
	// o texto pode trazer o que veio do servidor (o nome de uma codificação).
	if len(out.Warnings) > maxHistoryScriptItems {
		out.Warnings = out.Warnings[:maxHistoryScriptItems]
	}
	out.Warnings = trimWarnings(out.Warnings)
	if out.Script != nil {
		report := *out.Script
		if len(report.Changes) > maxHistoryScriptItems {
			report.Changes = report.Changes[:maxHistoryScriptItems]
		}
		if len(report.Warnings) > maxHistoryScriptItems {
			report.Warnings = report.Warnings[:maxHistoryScriptItems]
		}
		report.Changes = trimChanges(report.Changes)
		report.Warnings = trimWarnings(report.Warnings)
		report.PreRequestError = trimScriptText(report.PreRequestError)
		report.TestError = trimScriptText(report.TestError)
		out.Script = &report
	}
	return &out
}

// trimScriptText corta um texto avulso do relato dos scripts — nome de
// teste, mensagem de erro, aviso, chave de variável. Contar itens não basta:
// todos esses textos vêm do script, e um pm.test com o nome montado num laço,
// ou uma asserção que imprime a resposta inteira, faria de duzentos testes
// duzentos megabytes guardados a cada execução.
func trimScriptText(s string) string {
	if len(s) <= maxHistoryScriptText {
		return s
	}
	return truncateText(s, maxHistoryScriptText-len(truncationMark)) + truncationMark
}

// trimTests corta nome e erro de cada teste. Copia a lista só quando há o
// que cortar, para a resposta original — que quem executou ainda vai receber —
// continuar intacta.
func trimTests(tests []script.TestResult) []script.TestResult {
	if !slices.ContainsFunc(tests, func(t script.TestResult) bool {
		return len(t.Name) > maxHistoryScriptText || len(t.Error) > maxHistoryScriptText
	}) {
		return tests
	}
	out := slices.Clone(tests)
	for i := range out {
		out[i].Name = trimScriptText(out[i].Name)
		out[i].Error = trimScriptText(out[i].Error)
	}
	return out
}

// trimChanges corta a chave de cada variável mudada, pelo mesmo motivo e
// com o mesmo cuidado de trimTests.
func trimChanges(changes []script.VariableRef) []script.VariableRef {
	if !slices.ContainsFunc(changes, func(v script.VariableRef) bool {
		return len(v.Key) > maxHistoryScriptText
	}) {
		return changes
	}
	out := slices.Clone(changes)
	for i := range out {
		out[i].Key = trimScriptText(out[i].Key)
	}
	return out
}

// trimWarnings corta cada aviso, pelo mesmo motivo e com o mesmo cuidado de
// trimTests.
func trimWarnings(warnings []string) []string {
	if !slices.ContainsFunc(warnings, func(a string) bool { return len(a) > maxHistoryScriptText }) {
		return warnings
	}
	out := slices.Clone(warnings)
	for i := range out {
		out[i] = trimScriptText(out[i])
	}
	return out
}

// trimConsole guarda as primeiras linhas do console até o teto de linhas e
// de bytes. A linha que atravessa o teto de bytes entra cortada e marcada, e
// não é descartada: quando o problema é uma linha enorme só, é justamente ela
// que se quer reler.
func trimConsole(lines []script.ConsoleEntry) []script.ConsoleEntry {
	if len(lines) > maxHistoryConsole {
		lines = lines[:maxHistoryConsole]
	}
	remaining := maxHistoryConsoleBytes
	for i, l := range lines {
		if len(l.Message) <= remaining {
			remaining -= len(l.Message)
			continue
		}
		out := make([]script.ConsoleEntry, i, i+1)
		copy(out, lines[:i])
		// A marca entra na conta, para a soma nunca passar do teto.
		if remaining > len(truncationMark) {
			l.Message = truncateText(l.Message, remaining-len(truncationMark)) + truncationMark
			out = append(out, l)
		}
		return out
	}
	return lines
}

// AddHistory grava uma execução no histórico.
func (s *Repository) AddHistory(ctx context.Context, h *execution.HistoryEntry) error {
	now := time.Now().UTC()
	h.ID = shared.NewID()
	h.CreatedAt = shared.NewTimestamp(now)

	stored := trimResponse(h.Response)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO history (id, request_id, name, method, url, status, duration_ms, size, response, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		h.ID, nullable(h.RequestID), h.Name, h.Method, h.URL, h.Status,
		h.DurationMS, h.Size, encodeJSON(stored), now.Format(ts))
	if err != nil {
		return i18n.Errorf("gravar histórico: %w", err)
	}
	// O rowid desempata execuções gravadas no mesmo instante.
	if _, err := s.db.ExecContext(ctx, `
		DELETE FROM history WHERE id IN (
			SELECT id FROM history ORDER BY created_at DESC, rowid DESC LIMIT -1 OFFSET ?
		)`, maxHistoryEntries); err != nil {
		return i18n.Errorf("aparar histórico: %w", err)
	}
	return nil
}

// ListHistory devolve as execuções mais recentes primeiro.
func (s *Repository) ListHistory(ctx context.Context, limit int) ([]*execution.HistoryEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, request_id, name, method, url, status, duration_ms, size, response, created_at
		FROM history ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, i18n.Errorf("listar histórico: %w", err)
	}
	defer rows.Close()

	out := []*execution.HistoryEntry{}
	for rows.Next() {
		var h execution.HistoryEntry
		var reqID, resp, created *string
		if err := rows.Scan(&h.ID, &reqID, &h.Name, &h.Method, &h.URL, &h.Status,
			&h.DurationMS, &h.Size, &resp, &created); err != nil {
			return nil, i18n.Errorf("ler histórico: %w", err)
		}
		h.RequestID = reqID
		if resp != nil {
			decodeJSON(*resp, &h.Response)
			localizeTruncationMark(h.Response, i18n.FromContext(ctx))
		}
		if created != nil {
			h.CreatedAt = parseTime(*created)
		}
		out = append(out, &h)
	}
	return out, rows.Err()
}

// maxLastResponseBody é quanto do corpo de uma resposta LastResponses
// devolve, em caracteres: quem a usa (o contexto da geração de mocks) lê até
// 64 KiB antes da limpeza e manda 4 KiB, e devolver os 256 KiB que o
// histórico guarda seria cópia jogada fora.
const maxLastResponseBody = 64 << 10

// LastResponses devolve, por requisição em targets (id → método atual), as
// execuções mais recentes de cada status (até limit), ignorando falhas sem
// status e sessões WebSocket. Os corpos binários e de stream não são retornados;
// da URL, headers e cookies saem apenas os segredos detectados.
//
// A seleção usa só colunas indexáveis e abre o JSON apenas das linhas
// escolhidas, validando com json_valid e agrupando json_extract para evitar
// reparse do documento inteiro.
func (s *Repository) LastResponses(ctx context.Context, targets map[string]string, limit int) (map[string][]execution.ReceivedResponse, error) {
	out := map[string][]execution.ReceivedResponse{}
	if len(targets) == 0 || limit <= 0 {
		return out, nil
	}
	values := make([]string, 0, len(targets))
	args := make([]any, 0, 2*len(targets)+2)
	for _, id := range slices.Sorted(maps.Keys(targets)) {
		values = append(values, "(?, ?)")
		args = append(args, id, strings.ToUpper(strings.TrimSpace(targets[id])))
	}
	// Um caractere além do teto: é por ele que se sabe que o corpo foi
	// cortado aqui.
	args = append(args, maxLastResponseBody+1, limit)
	// As sessões de WebSocket são gravadas com método WS (RecordHistory em
	// internal/application/run); json_valid evita que uma linha corrompida
	// derrube a consulta inteira.
	rows, err := s.db.QueryContext(ctx, `
		WITH alvos(request_id, method) AS (VALUES `+strings.Join(values, ", ")+`),
		por_status AS (
			SELECT h.rowid AS linha, h.request_id, h.created_at,
				row_number() OVER (PARTITION BY h.request_id, h.status ORDER BY h.created_at DESC, h.rowid DESC) AS n
			FROM history h JOIN alvos a ON a.request_id = h.request_id AND upper(h.method) = a.method
			WHERE h.status > 0 AND h.method <> 'WS'
		),
		escolhidas AS (
			SELECT linha, request_id,
				row_number() OVER (PARTITION BY request_id ORDER BY created_at DESC, linha DESC) AS ordem
			FROM por_status WHERE n = 1
		)
		SELECT e.request_id, h.method, h.status, h.created_at,
			CASE WHEN json_valid(h.response) THEN json_extract(h.response, '$.statusText', '$.contentType', '$.bodyBase64',
				'$.stream', '$.webSocket', '$.bodyTruncated', '$.error', '$.request.url', '$.request.headers', '$.cookies') END,
			CASE WHEN json_valid(h.response) THEN substr(coalesce(json_extract(h.response, '$.body'), ''), 1, ?) END
		FROM escolhidas e JOIN history h ON h.rowid = e.linha
		WHERE e.ordem <= ?
		ORDER BY e.request_id, e.ordem`, args...)
	if err != nil {
		return nil, i18n.Errorf("ler as últimas respostas do histórico: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r execution.ReceivedResponse
		var id, created string
		var fields sql.NullString
		var body any
		if err := rows.Scan(&id, &r.Method, &r.Status, &created, &fields, &body); err != nil {
			return nil, i18n.Errorf("ler as últimas respostas do histórico: %w", err)
		}
		if !fields.Valid {
			continue
		}
		var flags struct {
			text, contentType           *string
			base64, stream, socket, cut *bool
			errMsg, url                 *string
			sentHeaders                 map[string][]string
			cookies                     []execution.ResponseCookie
		}
		// O documento é gravado por AddHistory, mas um campo com outro tipo
		// (um banco mexido à mão) não pode derrubar a leitura: o que não se
		// entende fica zerado.
		var list []json.RawMessage
		_ = json.Unmarshal([]byte(fields.String), &list)
		for i, dst := range []any{&flags.text, &flags.contentType, &flags.base64, &flags.stream, &flags.socket, &flags.cut,
			&flags.errMsg, &flags.url, &flags.sentHeaders, &flags.cookies} {
			if i < len(list) {
				_ = json.Unmarshal(list[i], dst)
			}
		}
		if flags.socket != nil && *flags.socket {
			continue
		}
		r.StatusText, r.ContentType = valueOr(flags.text), valueOr(flags.contentType)
		r.BodyBase64, r.Stream, r.BodyTruncated = valueOr(flags.base64), valueOr(flags.stream), valueOr(flags.cut)
		// Com status, o erro é o da leitura que parou no meio do corpo (um
		// prazo, uma conexão que caiu): o corpo é um começo, como o cortado, e
		// o fim dele pode ser o começo de um segredo.
		r.BodyTruncated = r.BodyTruncated || valueOr(flags.errMsg) != ""
		// Um text/event-stream executado sem transmissão ao vivo (o runner de
		// coleção, um fluxo, o MCP) fica gravado como corpo comum, e não como
		// fluxo: pelo tipo, é o mesmo fluxo de eventos.
		r.Stream = r.Stream || isEventStream(r.ContentType)
		// A URL, os headers enviados e os cookies não saem daqui: só os
		// segredos que eles revelam, para a ocultação (ReceivedResponse.Secrets).
		r.Secrets = redact.ResponseSecrets(&execution.Response{
			Request: execution.ExecutedRequest{URL: valueOr(flags.url), Headers: flags.sentHeaders},
			Cookies: flags.cookies,
		})
		// O corpo de um binário é base64, e o de um fluxo não é documento:
		// nenhum dos dois vai adiante.
		if text, ok := body.(string); ok && !r.BodyBase64 && !r.Stream {
			r.Body = text
		}
		if utf8.RuneCountInString(r.Body) > maxLastResponseBody {
			_, size := utf8.DecodeLastRuneInString(r.Body)
			r.Body, r.BodyTruncated = r.Body[:len(r.Body)-size], true
		}
		r.CreatedAt = parseTime(created)
		out[id] = append(out[id], r)
	}
	if err := rows.Err(); err != nil {
		return nil, i18n.Errorf("ler as últimas respostas do histórico: %w", err)
	}
	return out, nil
}

// isEventStream diz se o Content-Type é o de um fluxo de eventos (SSE),
// com ou sem parâmetros.
func isEventStream(contentType string) bool {
	contentType, _, _ = strings.Cut(contentType, ";")
	return strings.EqualFold(strings.TrimSpace(contentType), "text/event-stream")
}

// valueOr é o valor apontado, ou o zero do tipo.
func valueOr[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}

// localizeTruncationMark troca, nos textos de uma resposta lida do histórico, a
// marca de corte gravada (em português) pela do idioma l, o de quem lê. O
// gravado não muda: a marca é texto da tela, e quem relê em outra língua não
// pode ver um pedaço de português no fim do corpo.
func localizeTruncationMark(resp *execution.Response, l i18n.Locale) {
	if resp == nil || l == i18n.PtBR {
		return
	}
	mark := i18n.T(l, truncationMark)
	if mark == truncationMark {
		return
	}
	replace := func(s *string) {
		if base, truncated := strings.CutSuffix(*s, truncationMark); truncated {
			*s = base + mark
		}
	}
	replace(&resp.Request.Body)
	for i := range resp.Tests {
		replace(&resp.Tests[i].Name)
		replace(&resp.Tests[i].Error)
	}
	for i := range resp.Console {
		replace(&resp.Console[i].Message)
	}
	for i := range resp.Warnings {
		replace(&resp.Warnings[i])
	}
	if resp.Script != nil {
		replace(&resp.Script.PreRequestError)
		replace(&resp.Script.TestError)
		for i := range resp.Script.Warnings {
			replace(&resp.Script.Warnings[i])
		}
		for i := range resp.Script.Changes {
			replace(&resp.Script.Changes[i].Key)
		}
	}
}

// ClearHistory apaga todo o histórico.
func (s *Repository) ClearHistory(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM history`)
	if err != nil {
		return i18n.Errorf("limpar histórico: %w", err)
	}
	return nil
}
