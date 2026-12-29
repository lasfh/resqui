package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
)

// A rodada de coleção pelo agente.
//
// A API transmite a rodada como text/event-stream, evento a evento, para a
// tela acompanhar ao vivo. O agente não acompanha nada ao vivo: ele quer saber
// como terminou. A tool lê o fluxo inteiro e devolve o resumo — contadores,
// uma linha por requisição e as falhas —, sem corpo nenhum e sem console, com
// os nomes e mensagens de teste pela ocultação por valor.

// Tetos do relato de uma rodada. Mil iterações de vinte requisições não cabem
// na janela de contexto do agente, e ele não decide nada melhor por ler todas:
// o resumo conta tudo, e as listas mostram o começo.
const (
	maxRunRows     = 200
	maxRunFailures = 100
	// maxDataFile acompanha o que a interface aceita para um arquivo de
	// dados: acima disso, o corpo do pedido passaria do limite da API.
	maxDataFile = 5 << 20
)

// runEvent é um evento do fluxo, com os campos de todos os tipos; o tipo
// diz quais valem.
type runEvent struct {
	Type       string `json:"type"`
	Collection struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"collection"`
	Iterations int `json:"iterations"`
	Iteration  int `json:"iteration"`
	Item       struct {
		ID     string   `json:"id"`
		Name   string   `json:"name"`
		Method string   `json:"method"`
		Path   []string `json:"path"`
	} `json:"item"`
	Response struct {
		Status     int     `json:"status"`
		StatusText string  `json:"statusText"`
		DurationMS float64 `json:"durationMs"`
		Size       int64   `json:"size"`
		Error      string  `json:"error"`
		Method     string  `json:"method"`
		URL        string  `json:"url"`
	} `json:"response"`
	Tests   []script.TestResult   `json:"tests"`
	Console []script.ConsoleEntry `json:"console"`
	Script  *scriptReport         `json:"script"`
	Skipped bool                  `json:"skipped"`
	Summary *runSummary           `json:"summary"`
	Aborted bool                  `json:"aborted"`
	Error   string                `json:"error"`
}

// runSummary é o Summary do evento done.
type runSummary struct {
	Iterations        counter `json:"iterations"`
	Requests          counter `json:"requests"`
	PrerequestScripts counter `json:"prerequestScripts"`
	TestScripts       counter `json:"testScripts"`
	Assertions        struct {
		Total   int `json:"total"`
		Failed  int `json:"failed"`
		Skipped int `json:"skipped"`
	} `json:"assertions"`
	DurationMS        float64 `json:"durationMs"`
	ResponseAverageMS float64 `json:"responseAverageMs"`
	ResponseMinMS     float64 `json:"responseMinMs"`
	ResponseMaxMS     float64 `json:"responseMaxMs"`
	BytesReceived     int64   `json:"bytesReceived"`
	Failures          []struct {
		Iteration int `json:"iteration"`
		Item      struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"item"`
		Source  string `json:"source"`
		Test    string `json:"test"`
		Message string `json:"message"`
	} `json:"failures"`
}

type counter struct {
	Total  int `json:"total"`
	Failed int `json:"failed"`
}

func (c counter) view() counterView { return counterView{Total: c.Total, Failed: c.Failed} }

// counterView é um par total/falhas do resumo.
type counterView struct {
	Total  int `json:"total"`
	Failed int `json:"failed"`
}

// runSummaryView é a tabela do fim da rodada, no molde do Newman.
type runSummaryView struct {
	Iterations        int         `json:"iterations"`
	Requests          counterView `json:"requests"`
	PreRequestScripts counterView `json:"preRequestScripts"`
	TestScripts       counterView `json:"testScripts"`
	Assertions        struct {
		Total   int `json:"total"`
		Failed  int `json:"failed"`
		Skipped int `json:"skipped"`
	} `json:"assertions"`
	DurationMS        float64 `json:"durationMs"`
	ResponseAverageMS float64 `json:"responseAverageMs"`
	ResponseMinMS     float64 `json:"responseMinMs"`
	ResponseMaxMS     float64 `json:"responseMaxMs"`
	BytesReceived     int64   `json:"bytesReceived"`
}

// runRowView é uma requisição executada na rodada: sem corpo, sem
// headers, só o que diz se ela foi bem.
type runRowView struct {
	Iteration   int     `json:"iteration"`
	Name        string  `json:"name"`
	Method      string  `json:"method,omitempty"`
	URL         string  `json:"url,omitempty"`
	Status      int     `json:"status,omitempty"`
	DurationMS  float64 `json:"durationMs,omitempty"`
	Error       string  `json:"error,omitempty"`
	PassedTests int     `json:"passedTests,omitempty"`
	FailedTests int     `json:"failedTests,omitempty"`
	Skipped     bool    `json:"skipped,omitempty"`
}

// failureView é uma falha da rodada: asserção reprovada, erro de script ou erro
// de rede, com o nome do teste e a mensagem pela ocultação por valor.
type failureView struct {
	Iteration int    `json:"iteration"`
	Request   string `json:"request"`
	// Source é assertion, script ou request.
	Source  string `json:"source"`
	Test    string `json:"test,omitempty"`
	Message string `json:"message"`
}

// runView é o relato que run_collection devolve.
type runView struct {
	Collection string `json:"collection"`
	// Aborted marca a rodada que parou antes do fim — por stop_on_error,
	// stop_on_failure, pelo teto de execuções ou porque o fluxo caiu.
	Aborted         bool           `json:"aborted,omitempty"`
	Error           string         `json:"error,omitempty"`
	Summary         runSummaryView `json:"summary"`
	Requests        []runRowView   `json:"requests"`
	OmittedRequests int            `json:"omittedRequests,omitempty"`
	Failures        []failureView  `json:"failures"`
	OmittedFailures int            `json:"omittedFailures,omitempty"`
	// ChangedVariables são as que os scripts definiram ou apagaram, por
	// escopo e nome.
	ChangedVariables []changedVariableView `json:"changedVariables,omitempty"`
	// ConsoleLines conta o console de todas as requisições; o texto não
	// volta.
	ConsoleLines int `json:"consoleLines,omitempty"`
}

// runArgs são os argumentos de run_collection.
type runArgs struct {
	CollectionID  string   `json:"collection_id"`
	FolderID      string   `json:"folder_id,omitempty"`
	Requests      []string `json:"requests,omitempty"`
	EnvironmentID string   `json:"environment_id,omitempty"`
	Iterations    int      `json:"iterations,omitempty"`
	DelayMS       int      `json:"delay_ms,omitempty"`
	StopOnError   bool     `json:"stop_on_error,omitempty"`
	StopOnFailure bool     `json:"stop_on_failure,omitempty"`
	DataFile      string   `json:"data_file,omitempty"`
}

// registerRun adiciona run_collection. Fica entre as que executam: são
// requisições de verdade, e -read-only a deixa de fora.
func (t *tools) registerRun(s *mcp.Server) {
	l := t.locale
	destructive := true
	registerTool(s, t.locale, &mcp.Tool{
		Name:  "run_collection",
		Title: i18n.T(l, "Rodar uma coleção"),
		Description: i18n.T(l, "Roda as requisições de uma coleção (ou de uma pasta, ou só das escolhidas) em ordem, com os scripts e testes de cada uma, como o Collection Runner do Postman e o Newman. "+
			"Devolve o resumo: contadores de requisições, scripts e asserções, tempos, uma linha por requisição (status, duração, testes aprovados e reprovados) e as falhas com o nome do teste e a mensagem. "+
			"Nenhum corpo de resposta volta, nem o console dos scripts; credenciais nos nomes e mensagens aparecem como •••. "+
			"Atenção: cada requisição vai mesmo para a rede, quantas vezes as iterações pedirem."),
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive, OpenWorldHint: &destructive},
	}, paramDescriptions{
		"collection_id":   i18n.T(l, "id da coleção, como vem de list_collections"),
		"folder_id":       i18n.T(l, "roda só esta pasta (id de collection_tree); sem ela, a coleção inteira"),
		"requests":        i18n.T(l, "ids das requisições a rodar, na ordem desejada; sem a lista, todas na ordem da árvore"),
		"environment_id":  i18n.T(l, "id do ambiente a aplicar; sem ele valem só as variáveis da coleção"),
		"iterations":      i18n.T(l, "quantas vezes repetir a rodada; o padrão é 1, ou uma por linha do arquivo de dados"),
		"delay_ms":        i18n.T(l, "espera entre uma requisição e a seguinte, em milissegundos"),
		"stop_on_error":   i18n.T(l, "para a rodada no primeiro erro de rede ou de script"),
		"stop_on_failure": i18n.T(l, "para a rodada no primeiro teste reprovado, como o --bail do Newman"),
		"data_file":       i18n.T(l, "caminho de um arquivo .csv ou .json com uma linha de variáveis por iteração"),
	}, func(ctx context.Context, a runArgs) (any, error) {
		return t.runCollection(ctx, a)
	})
}

func (t *tools) runCollection(ctx context.Context, a runArgs) (any, error) {
	if a.CollectionID == "" {
		return nil, i18n.New("informe a coleção")
	}
	if a.Iterations < 0 || a.DelayMS < 0 {
		return nil, i18n.New("iterações e atraso não podem ser negativos")
	}
	body := map[string]any{}
	if a.FolderID != "" {
		body["folderId"] = a.FolderID
	}
	if len(a.Requests) > 0 {
		body["requestIds"] = a.Requests
	}
	if a.EnvironmentID != "" {
		body["environmentId"] = a.EnvironmentID
	}
	if a.Iterations > 0 {
		body["iterations"] = a.Iterations
	}
	if a.DelayMS > 0 {
		body["delayMs"] = a.DelayMS
	}
	if a.StopOnError {
		body["stopOnError"] = true
	}
	if a.StopOnFailure {
		body["stopOnFailure"] = true
	}
	if a.DataFile != "" {
		data, err := readDataFile(a.DataFile)
		if err != nil {
			return nil, err
		}
		body["data"] = data
	}

	// Como em execute_request, o que esconder se decide antes de rodar.
	reqs, err := t.collectionRequests(ctx, a.CollectionID)
	if err != nil {
		return nil, err
	}
	secrets, err := t.executionSecrets(ctx, a.CollectionID, a.EnvironmentID, reqs)
	if err != nil {
		return nil, err
	}

	acc := newRunAccumulator(secrets)
	acc.locale = t.locale
	err = t.cli.Stream(ctx, "/api/collections/"+seg(a.CollectionID)+"/run", body, func(kind string, data []byte) error {
		var e runEvent
		if err := json.Unmarshal(data, &e); err != nil {
			return i18n.Errorf("ler o evento %q da rodada: %w", kind, err)
		}
		if e.Type == "" {
			e.Type = kind
		}
		acc.event(&e)
		return nil
	})
	if err != nil && acc.done == nil && acc.empty() {
		return nil, cleanError(t.locale, err, secrets.red)
	}
	// Os eventos não trazem os headers enviados (a rodada do agente não pede
	// as respostas inteiras), e um deles carrega o que nenhuma leitura de
	// antes revela: o token de OAuth 2.0 que o servidor obteve sozinho e que
	// a API nunca devolve. Um script da pessoa que o escrevesse cru num nome
	// de teste o entregaria ao agente. As execuções da rodada já estão no
	// histórico, com o retrato do envio: as mais recentes ensinam esses
	// valores ao redator antes de o relato ser montado.
	t.historySecrets(ctx, acc.seen, secrets)
	return acc.view(err), nil
}

// maxHistorySecrets limita quantas execuções do histórico a rodada lê para
// aprender os headers enviados. Cada entrada guarda até centenas de KiB de
// corpo, e as requisições de uma mesma configuração de OAuth 2.0 levam o mesmo
// token: as mais recentes bastam no caso comum. O limite honesto: numa rodada
// com mais execuções do que isto, um token usado só nas primeiras não é
// aprendido.
const maxHistorySecrets = 50

// historySecrets registra no redator os headers de credencial, os
// parâmetros sensíveis da URL e os cookies das últimas execuções gravadas.
// É melhor esforço: sem o histórico, ficam as outras defesas.
func (t *tools) historySecrets(ctx context.Context, count int, c *secretCollector) {
	count = min(count, maxHistorySecrets)
	if count <= 0 {
		return
	}
	var entries []struct {
		Response *struct {
			Request execution.ExecutedRequest  `json:"request"`
			Cookies []execution.ResponseCookie `json:"cookies"`
		} `json:"response"`
	}
	if err := t.cli.Get(ctx, "/api/history?limit="+strconv.Itoa(count), &entries); err != nil {
		return
	}
	for _, e := range entries {
		if e.Response != nil {
			c.response(&execution.Response{Request: e.Response.Request, Cookies: e.Response.Cookies})
		}
	}
}

// runAccumulator junta o relato evento a evento, guardando só o que vai
// para a visão. Uma rodada chega a dez mil execuções, cada evento com testes
// e console; guardar os eventos inteiros até o fim faria a memória do MCP
// crescer com o que o agente nunca vai ver.
//
// Os textos são guardados crus e limpos só no fim, em view: a URL enviada de
// uma requisição revela segredos (parâmetros de nome sensível) que valem para
// esconder o que veio antes dela também.
type runAccumulator struct {
	secrets    *secretCollector
	collection string
	// iterations é o total que o start anunciou.
	iterations int
	rows       []runRowView
	omitted    int
	// seen conta as requisições, para saber se o fluxo trouxe algo.
	seen    int
	console int
	// changes são as variáveis alteradas, sem repetição e com o mesmo teto
	// das falhas: um script que cria uma variável por iteração não pode
	// fazer a lista crescer com a rodada.
	changes []script.VariableRef
	done    *runEvent
	// locale é o dos textos que o relato escreve por conta própria; vazio
	// vale pt-BR.
	locale i18n.Locale
}

func newRunAccumulator(secrets *secretCollector) *runAccumulator {
	return &runAccumulator{secrets: secrets}
}

func (a *runAccumulator) empty() bool { return a.seen == 0 && a.collection == "" }

// event consome um evento do fluxo.
func (a *runAccumulator) event(e *runEvent) {
	switch e.Type {
	case "start":
		a.collection, a.iterations = e.Collection.Name, e.Iterations
	case "done":
		// Os campos do done que a visão usa; o resto do evento não é guardado.
		a.done = &runEvent{Type: e.Type, Summary: e.Summary, Aborted: e.Aborted, Error: e.Error}
	case "request":
		a.seen++
		a.secrets.response(&execution.Response{Request: execution.ExecutedRequest{URL: e.Response.URL}})
		a.console += len(e.Console)
		if e.Script != nil && len(a.changes) < maxRunFailures {
			for _, m := range e.Script.Changes {
				if !slices.Contains(a.changes, m) && len(a.changes) < maxRunFailures {
					a.changes = append(a.changes, m)
				}
			}
		}
		if len(a.rows) >= maxRunRows {
			a.omitted++
			return
		}
		row := runRowView{
			Iteration: e.Iteration, Name: e.Item.Name, Method: e.Response.Method, URL: e.Response.URL,
			Status: e.Response.Status, DurationMS: e.Response.DurationMS, Error: e.Response.Error, Skipped: e.Skipped,
		}
		if row.Method == "" {
			row.Method = e.Item.Method
		}
		for _, t := range e.Tests {
			switch {
			case t.Skipped:
			case t.Passed:
				row.PassedTests++
			default:
				row.FailedTests++
			}
		}
		a.rows = append(a.rows, row)
	}
}

// view monta o relato depois do fim, quando o redator já conhece também os
// segredos que as URLs enviadas revelaram.
func (a *runAccumulator) view(streamErr error) runView {
	red := a.secrets.red
	v := runView{
		Collection:       cleanSummary(a.collection, red, maxShortText),
		Requests:         make([]runRowView, 0, len(a.rows)),
		OmittedRequests:  a.omitted,
		Failures:         []failureView{},
		ChangedVariables: toChangedVariables(a.changes, red),
		ConsoleLines:     a.console,
	}
	v.Summary.Iterations = a.iterations
	for _, row := range a.rows {
		row.Name = cleanSummary(row.Name, red, maxShortText)
		row.URL = cleanURL(row.URL, red)
		row.Error = cleanSummary(row.Error, red, maxShortText)
		v.Requests = append(v.Requests, row)
	}

	switch done := a.done; {
	case done == nil:
		// Sem o done, o resumo é o que deu para contar daqui: a rodada caiu
		// no meio, e dizer isso é mais útil do que fingir que acabou.
		v.Aborted = true
		v.Error = i18n.T(a.locale, "a rodada terminou sem o resumo final")
		if streamErr != nil {
			// A causa é traduzida antes da limpeza: a ocultação vale sobre o
			// texto que de fato sai, em qualquer idioma.
			cause := cleanSummary(i18n.Localize(streamErr, a.locale), red, maxShortText)
			v.Error = i18n.T(a.locale, "a rodada terminou sem o resumo final: %s", cause)
		}
	default:
		v.Aborted = done.Aborted
		v.Error = cleanSummary(done.Error, red, maxShortText)
		if r := done.Summary; r != nil {
			v.Summary = toRunSummaryView(r, v.Summary.Iterations)
			for _, f := range r.Failures {
				if len(v.Failures) >= maxRunFailures {
					v.OmittedFailures++
					continue
				}
				v.Failures = append(v.Failures, failureView{
					Iteration: f.Iteration,
					Request:   cleanSummary(f.Item.Name, red, maxShortText),
					Source:    failureSource(f.Source),
					Test:      cleanSummary(f.Test, red, maxShortText),
					Message:   cleanSummary(f.Message, red, maxShortText),
				})
			}
		}
	}
	return v
}

// toRunView monta o relato de uma sequência de eventos já lida.
func toRunView(events []runEvent, done *runEvent, streamErr error, secrets *secretCollector) runView {
	acc := newRunAccumulator(secrets)
	for i := range events {
		acc.event(&events[i])
	}
	if done != nil {
		acc.event(done)
	}
	return acc.view(streamErr)
}

func toRunSummaryView(r *runSummary, iterations int) runSummaryView {
	v := runSummaryView{
		Iterations:        iterations,
		Requests:          r.Requests.view(),
		PreRequestScripts: r.PrerequestScripts.view(),
		TestScripts:       r.TestScripts.view(),
		DurationMS:        r.DurationMS,
		ResponseAverageMS: r.ResponseAverageMS,
		ResponseMinMS:     r.ResponseMinMS,
		ResponseMaxMS:     r.ResponseMaxMS,
		BytesReceived:     r.BytesReceived,
	}
	if r.Iterations.Total > 0 {
		v.Iterations = r.Iterations.Total
	}
	v.Assertions.Total, v.Assertions.Failed, v.Assertions.Skipped = r.Assertions.Total, r.Assertions.Failed, r.Assertions.Skipped
	return v
}

// failureSource traduz a fonte da falha da API para o vocabulário das visões.
func failureSource(source string) string {
	switch source {
	case "assertion", "script", "request":
		return source
	}
	return source
}

// readDataFile lê o arquivo de iterações do disco e diz o formato pela
// extensão, como o Newman. O conteúdo vai inteiro para a API, que é quem o
// interpreta e recusa o que não for lista de linhas.
func readDataFile(path string) (map[string]string, error) {
	format := ""
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv":
		format = "csv"
	case ".json":
		format = "json"
	default:
		return nil, i18n.New("o arquivo de dados precisa ser .csv ou .json")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxDataFile {
		return nil, i18n.Errorf("o arquivo de dados tem %d bytes, acima do limite de %d", info.Size(), maxDataFile)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return map[string]string{"format": format, "content": string(content)}, nil
}

// collectionRequests lê as requisições da coleção pela árvore, para a
// coleta de segredos. Lê todas, e não só as da pasta ou da seleção: a rodada
// pode chegar a outra por setNextRequest, e ler a mais só esconde a mais.
func (t *tools) collectionRequests(ctx context.Context, collectionID string) ([]*collection.Request, error) {
	var tree []*collection.TreeNode
	if err := t.cli.Get(ctx, "/api/collections/"+seg(collectionID)+"/tree", &tree); err != nil {
		return nil, err
	}
	var ids []string
	var walk func(nodes []*collection.TreeNode, level int)
	walk = func(nodes []*collection.TreeNode, level int) {
		for _, n := range nodes {
			if n == nil || len(ids) >= maxSecretEntities || level > 64 {
				return
			}
			if n.Type == "request" {
				ids = append(ids, n.ID)
			}
			walk(n.Children, level+1)
		}
	}
	walk(tree, 0)
	reqs := make([]*collection.Request, 0, len(ids))
	for _, id := range ids {
		var r collection.Request
		if err := t.cli.Get(ctx, "/api/requests/"+seg(id), &r); err != nil {
			if statusOf(err) == http.StatusNotFound {
				continue
			}
			return nil, err
		}
		reqs = append(reqs, &r)
	}
	return reqs, nil
}
