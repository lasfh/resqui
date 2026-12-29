package sync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
)

const (
	collectionJSON = `{"id":"c1","name":"Pets","auth":{"type":""},"headers":null,"variables":null,` +
		`"options":{"timeoutSeconds":0,"followRedirects":false,"skipTlsVerify":false,"httpVersion":"","cookieJar":false},` +
		`"scripts":{},"createdAt":"","updatedAt":""}`
	syncedJSON = `{"id":"c1","name":"Pets","auth":{"type":""},"headers":null,"variables":null,` +
		`"options":{"timeoutSeconds":0,"followRedirects":false,"skipTlsVerify":false,"httpVersion":"","cookieJar":false},` +
		`"scripts":{},"source":{"key":"k","path":"api/pets.json","syncedAt":""},"createdAt":"","updatedAt":""}`
	countsJSON = `"unchanged":false,"requests":{"added":1,"updated":2,"removed":3,"total":4},` +
		`"folders":{"added":5,"removed":6,"total":7},"variablesAdded":["baseUrl"],` +
		`"orphanFlowSteps":[{"flowId":"f1","flowName":"caminho","steps":2}],"warnings":["um aviso"]}`
	createdJSON = `{"collection":` + syncedJSON + `,"created":true,` + countsJSON
	updatedJSON = `{"collection":` + syncedJSON + `,"created":false,` + countsJSON
)

type fakeSyncService struct {
	errs     map[string]error
	calls    []string
	created  bool
	contexts []context.Context
}

func (s *fakeSyncService) record(format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	s.calls = append(s.calls, call)
	method, _, _ := strings.Cut(call, " ")
	return s.errs[method]
}

func (s *fakeSyncService) CheckClient(ctx context.Context, fromMCP bool) error {
	s.contexts = append(s.contexts, ctx)
	return s.record("ConferirCliente peloMCP=%t", fromMCP)
}

func (s *fakeSyncService) Sync(ctx context.Context, req dto.SyncRequest, fromMCP bool) (dto.SyncResponse, error) {
	s.contexts = append(s.contexts, ctx)
	create := "ausente"
	if req.Create != nil {
		create = strconv.FormatBool(*req.Create)
	}
	content := strconv.Quote(req.Content)
	if len(req.Content) > 64 {
		content = fmt.Sprintf("(%d bytes)", len(req.Content))
	}
	if err := s.record("Sync key=%q previousKey=%q path=%q content=%s create=%s peloMCP=%t",
		req.Key, req.PreviousKey, req.Path, content, create, fromMCP); err != nil {
		return dto.SyncResponse{}, err
	}
	return dto.SyncResponse{
		Collection: &collection.Collection{ID: "c1", Name: "Pets", Source: &collection.CollectionSource{Key: "k", Path: "api/pets.json"}},
		Created:    s.created,
		Requests:   dto.RequestCounts{Added: 1, Updated: 2, Removed: 3, Total: 4},
		Folders:    dto.FolderCounts{Added: 5, Removed: 6, Total: 7},

		VariablesAdded:  []string{"baseUrl"},
		OrphanFlowSteps: []dto.OrphanFlowSteps{{FlowID: "f1", FlowName: "caminho", Steps: 2}},
		Warnings:        []string{"um aviso"},
	}, nil
}

func (s *fakeSyncService) Unlink(ctx context.Context, id string) (*collection.Collection, error) {
	s.contexts = append(s.contexts, ctx)
	if err := s.record("Unlink %s", id); err != nil {
		return nil, err
	}
	return &collection.Collection{ID: "c1", Name: "Pets"}, nil
}

// singleWriter garante que WriteHeader seja chamado uma única vez por resposta.
type singleWriter struct {
	http.ResponseWriter
	writes int
}

func (u *singleWriter) WriteHeader(status int) {
	u.writes++
	u.ResponseWriter.WriteHeader(status)
}

func (u *singleWriter) Write(b []byte) (int, error) {
	if u.writes == 0 {
		u.writes++
	}
	return u.ResponseWriter.Write(b)
}

// Unwrap permite que http.ResponseController alcance Flush e prazos de escrita.
func (u *singleWriter) Unwrap() http.ResponseWriter { return u.ResponseWriter }

type watchedBody struct {
	io.Reader
	reads int
}

func (c *watchedBody) Read(p []byte) (int, error) {
	c.reads++
	return c.Reader.Read(p)
}

func TestMaxEnvelopeValue(t *testing.T) {
	if MaxEnvelope != 65*1024*1024 {
		t.Errorf("MaxEnvelope = %d bytes, quer 65 MiB", MaxEnvelope)
	}
}

func TestRoutes(t *testing.T) {
	// appErr é o erro como o serviço o devolve: a causa, com o tipo.
	appErr := func(kind apperr.Kind, text string) error { return apperr.Fail(kind, errors.New(text)) }
	const (
		checked   = "ConferirCliente peloMCP=false"
		reqBody   = `{"key":"k","content":"doc"}`
		syncCall  = `Sync key="k" previousKey="" path="" content="doc" create=ausente peloMCP=false`
		malformed = `{"key":`
	)
	// atLimit é um pedido válido com exatamente o maior corpo aceito; oversized,
	// um JSON que só fecharia um byte depois dele.
	prefix, suffix := `{"key":"k","content":"`, `"}`
	atLimit := prefix + strings.Repeat("a", MaxEnvelope-len(prefix)-len(suffix)) + suffix
	oversized := prefix + strings.Repeat("a", MaxEnvelope-len(prefix)) + suffix

	cases := []struct {
		name    string
		serve   func(*Handler, http.ResponseWriter, *http.Request)
		method  string
		id      string // o {id} do caminho
		body    string
		fromMCP bool             // o pedido leva o header do servidor MCP
		created bool             // o serviço responde que a coleção nasceu agora
		errs    map[string]error // a falha de cada método do serviço

		status    int
		wantBody  string   // o corpo, sem a quebra de linha do fim
		wantCalls []string // o que o serviço recebeu, na ordem
		readBody  bool     // o handler chegou a ler o corpo do pedido
		inLog     string   // o que o registro da falha do servidor tem de trazer
	}{
		// O caminho feliz de cada rota.
		{
			// A coleção que nasce é 201, e o pedido desce inteiro ao serviço.
			name: "sincronizar, e a coleção nasce", serve: (*Handler).Sync, method: http.MethodPost, created: true,
			body:   `{"key":"k","previousKey":"a","path":"api/pets.json","content":"doc","create":false}`,
			status: http.StatusCreated, wantBody: createdJSON, readBody: true,
			wantCalls: []string{checked, `Sync key="k" previousKey="a" path="api/pets.json" content="doc" create=false peloMCP=false`},
		},
		{
			// A que já existia é 200, com o mesmo corpo.
			name: "sincronizar, e a coleção já existia", serve: (*Handler).Sync, method: http.MethodPost, body: reqBody,
			status: http.StatusOK, wantBody: updatedJSON, readBody: true, wantCalls: []string{checked, syncCall},
		},
		{
			// Quem chama é lido do header e desce ao serviço, nas duas
			// chamadas: a regra é dele.
			name: "sincronizar pelo MCP, se o serviço deixasse", serve: (*Handler).Sync, method: http.MethodPost, body: reqBody, fromMCP: true,
			status: http.StatusOK, wantBody: updatedJSON, readBody: true,
			wantCalls: []string{"ConferirCliente peloMCP=true", `Sync key="k" previousKey="" path="" content="doc" create=ausente peloMCP=true`},
		},
		{
			name: "desvincular", serve: (*Handler).Unlink, method: http.MethodDelete, id: "c1",
			status: http.StatusOK, wantBody: collectionJSON, wantCalls: []string{"Unlink c1"},
		},
		{
			// A rota não tem corpo: o que vier nem é lido.
			name: "desvincular com um corpo que não se lê", serve: (*Handler).Unlink, method: http.MethodDelete, id: "c1", body: malformed,
			status: http.StatusOK, wantBody: collectionJSON, wantCalls: []string{"Unlink c1"},
		},

		// As falhas do serviço: o status é o do tipo, a mensagem é a da causa.
		{
			// A recusa ao servidor MCP vem antes do corpo: o que não se lê nem
			// chega a ser lido, e o Sync não é chamado.
			name: "sincronizar pelo MCP, com corpo malformado", serve: (*Handler).Sync, method: http.MethodPost, body: malformed, fromMCP: true,
			errs:   map[string]error{"ConferirCliente": appErr(apperr.Forbidden, "sincronizar uma coleção com um arquivo é da extensão do editor, não de um agente")},
			status: http.StatusForbidden, wantBody: `{"error":"sincronizar uma coleção com um arquivo é da extensão do editor, não de um agente"}`,
			wantCalls: []string{"ConferirCliente peloMCP=true"},
		},
		{
			name: "sincronizar sem chave", serve: (*Handler).Sync, method: http.MethodPost, body: `{}`,
			errs:   map[string]error{"Sync": appErr(apperr.InvalidInput, "informe a chave do arquivo em key")},
			status: http.StatusBadRequest, wantBody: `{"error":"informe a chave do arquivo em key"}`, readBody: true,
			wantCalls: []string{checked, `Sync key="" previousKey="" path="" content="" create=ausente peloMCP=false`},
		},
		{
			name: "sincronizar um documento grande demais", serve: (*Handler).Sync, method: http.MethodPost, body: reqBody,
			errs:   map[string]error{"Sync": appErr(apperr.TooLarge, "o documento passa do limite de 32 MiB")},
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"o documento passa do limite de 32 MiB"}`, readBody: true,
			wantCalls: []string{checked, syncCall},
		},
		{
			name: "sincronizar o que não é de uma API", serve: (*Handler).Sync, method: http.MethodPost, body: reqBody,
			errs:   map[string]error{"Sync": appErr(apperr.Unprocessable, "a sincronização aceita só documentos OpenAPI 3.x ou Swagger 2.0")},
			status: http.StatusUnprocessableEntity, wantBody: `{"error":"a sincronização aceita só documentos OpenAPI 3.x ou Swagger 2.0"}`, readBody: true,
			wantCalls: []string{checked, syncCall},
		},
		{
			name: "sincronizar com duas coleções nas duas chaves", serve: (*Handler).Sync, method: http.MethodPost, body: reqBody,
			errs:   map[string]error{"Sync": appErr(apperr.Conflict, "o arquivo e o nome anterior dele estão sincronizados com duas coleções diferentes")},
			status: http.StatusConflict, wantBody: `{"error":"o arquivo e o nome anterior dele estão sincronizados com duas coleções diferentes"}`, readBody: true,
			wantCalls: []string{checked, syncCall},
		},
		{
			name: "sincronizar sem coleção e sem poder criar", serve: (*Handler).Sync, method: http.MethodPost, body: `{"key":"k","content":"doc","create":false}`,
			errs:   map[string]error{"Sync": appErr(apperr.NotFound, "nenhuma coleção está sincronizada com este arquivo")},
			status: http.StatusNotFound, wantBody: `{"error":"nenhuma coleção está sincronizada com este arquivo"}`, readBody: true,
			wantCalls: []string{checked, `Sync key="k" previousKey="" path="" content="doc" create=false peloMCP=false`},
		},
		{
			name: "sincronizar com falha do banco", serve: (*Handler).Sync, method: http.MethodPost, body: reqBody,
			errs:   map[string]error{"Sync": appErr(apperr.Internal, "sincronizar coleção: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, readBody: true,
			wantCalls: []string{checked, syncCall}, inLog: "sincronizar coleção: disco cheio",
		},
		{
			// O defeito do conversor: a resposta leva só a frase, e a causa vai
			// para o log.
			name: "sincronizar com defeito do conversor", serve: (*Handler).Sync, method: http.MethodPost, body: reqBody,
			errs:   map[string]error{"Sync": fmt.Errorf("%w: %w", appErr(apperr.Internal, "falha interna ao importar o arquivo"), errors.New("índice fora da lista"))},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, readBody: true,
			wantCalls: []string{checked, syncCall}, inLog: "falha interna ao importar o arquivo: índice fora da lista",
		},
		{
			name: "sincronizar com falha sem tipo", serve: (*Handler).Sync, method: http.MethodPost, body: reqBody,
			errs:   map[string]error{"Sync": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, readBody: true,
			wantCalls: []string{checked, syncCall}, inLog: "erro que ninguém classificou",
		},
		{
			// A conferência de quem chama que falhasse por outro motivo também
			// responde antes do corpo.
			name: "falha sem tipo ao conferir quem chama", serve: (*Handler).Sync, method: http.MethodPost, body: reqBody,
			errs:   map[string]error{"ConferirCliente": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{checked}, inLog: "erro que ninguém classificou",
		},
		{
			name: "desvincular o que não existe", serve: (*Handler).Unlink, method: http.MethodDelete, id: "nada",
			errs:   map[string]error{"Unlink": appErr(apperr.NotFound, "desvincular coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"desvincular coleção: não encontrado"}`, wantCalls: []string{"Unlink nada"},
		},
		{
			name: "desvincular com falha do banco", serve: (*Handler).Unlink, method: http.MethodDelete, id: "c1",
			errs:   map[string]error{"Unlink": appErr(apperr.Internal, "desvincular coleção: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"Unlink c1"}, inLog: "desvincular coleção: disco cheio",
		},

		// O corpo que não se lê é recusado aqui, e o Sync não é chamado — só a
		// conferência de quem chama, que vem antes do corpo.
		{
			name: "sincronizar sem corpo", serve: (*Handler).Sync, method: http.MethodPost,
			status: http.StatusBadRequest, wantBody: `{"error":"corpo inválido: EOF"}`, readBody: true, wantCalls: []string{checked},
		},
		{
			name: "sincronizar com corpo malformado", serve: (*Handler).Sync, method: http.MethodPost, body: malformed,
			status: http.StatusBadRequest, wantBody: `{"error":"corpo inválido: unexpected EOF"}`, readBody: true, wantCalls: []string{checked},
		},
		{
			name: "sincronizar com campo desconhecido", serve: (*Handler).Sync, method: http.MethodPost, body: `{"key":"k","content":"doc","url":"x"}`,
			status: http.StatusBadRequest, wantBody: `{"error":"corpo inválido: json: unknown field \"url\""}`, readBody: true, wantCalls: []string{checked},
		},
		{
			// O teto é o da rota, e não o do JSON comum: um byte além dele é
			// recusado, com a frase que diz o número.
			name: "sincronizar com corpo grande demais", serve: (*Handler).Sync, method: http.MethodPost, body: oversized,
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"o corpo passa do limite de 65 MiB"}`, readBody: true, wantCalls: []string{checked},
		},
		{
			// E o que cabe nele, até o último byte, passa: quem mede o documento
			// é o serviço.
			name: "sincronizar com o maior corpo que cabe", serve: (*Handler).Sync, method: http.MethodPost, body: atLimit,
			status: http.StatusOK, wantBody: updatedJSON, readBody: true,
			wantCalls: []string{checked, fmt.Sprintf(`Sync key="k" previousKey="" path="" content=(%d bytes) create=ausente peloMCP=false`, MaxEnvelope-len(prefix)-len(suffix))},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeSyncService{errs: c.errs, created: c.created}
			var log bytes.Buffer
			h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

			body := &watchedBody{Reader: strings.NewReader(c.body)}
			r := httptest.NewRequest(c.method, "/", body)
			r.SetPathValue("id", c.id)
			if c.fromMCP {
				r.Header.Set(handler.ClientHeader, handler.ClientMCP)
			}
			rec := httptest.NewRecorder()
			w := &singleWriter{ResponseWriter: rec}
			c.serve(h, w, r)

			if rec.Code != c.status {
				t.Errorf("status = %d, quer %d", rec.Code, c.status)
			}
			if w.writes != 1 {
				t.Errorf("o status foi escrito %d vezes, quer 1", w.writes)
			}
			if got := strings.TrimSuffix(rec.Body.String(), "\n"); got != c.wantBody {
				t.Errorf("corpo = %s\nquer   %s", got, c.wantBody)
			}
			// Toda resposta destas rotas tem corpo, e ele é JSON.
			if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q", got)
			}
			if !slices.Equal(svc.calls, c.wantCalls) {
				t.Errorf("o serviço recebeu %q, quer %q", svc.calls, c.wantCalls)
			}
			// O que é recusado antes do corpo não toca nele.
			if didRead := body.reads > 0; didRead != c.readBody {
				t.Errorf("o corpo foi lido %d vez(es); lido, quer %v", body.reads, c.readBody)
			}
			// Só a falha do servidor vai para o log, e uma vez, com a causa.
			want := 0
			if c.status == http.StatusInternalServerError {
				want = 1
			}
			if got := strings.Count(log.String(), "\n"); got != want {
				t.Errorf("%d registros no log, quer %d:\n%s", got, want, log.String())
			}
			if !strings.Contains(log.String(), c.inLog) {
				t.Errorf("o log não traz %q:\n%s", c.inLog, log.String())
			}
		})
	}
}
