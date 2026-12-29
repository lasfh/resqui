package mcp

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// maxImportedFile acompanha o limite da rota de importação: coleções
// exportadas do Postman carregam exemplos de resposta e engordam rápido.
const maxImportedFile = 64 << 20

// tools guarda o que toda tool precisa: com quem falar, quanto texto
// pode devolver e em que idioma escrever.
type tools struct {
	cli   *Client
	limit int
	// locale é o das descrições, dos textos fixos das saídas e dos erros. É
	// do processo, e não de cada chamada: as descrições são lidas pelo
	// agente uma vez, quando a sessão abre.
	locale    i18n.Locale
	instances InstanceSource
}

// seg prepara um id para ocupar um único segmento da rota.
//
// O id vem do agente, e o agente repete o que leu — inclusive o que a resposta
// de uma API sob teste sugeriu. Colado cru, `../history?x=` no lugar de uma
// coleção faria a chamada cair em outra rota, com o token do usuário junto.
// Escapado, ele chega à API como um id que não existe, e a resposta é um 404.
func seg(id string) string {
	// PathEscape não toca em pontos, e um segmento só de pontos sobe um nível.
	if id == "." || id == ".." {
		return strings.ReplaceAll(id, ".", "%2E")
	}
	return url.PathEscape(id)
}

// readOnlyAnnotations marca as tools que não mudam nada, nem aqui nem na API sob
// teste. Clientes usam a anotação para decidir o que pedir confirmação.
func readOnlyAnnotations() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}
}

type noArgs struct{}

type collectionArgs struct {
	CollectionID string `json:"collection_id"`
}

type requestArgs struct {
	RequestID string `json:"request_id"`
}

// registerRead adiciona as tools que só olham.
func (t *tools) registerRead(s *mcp.Server) {
	l := t.locale
	registerTool(s, t.locale, &mcp.Tool{
		Name:        "list_collections",
		Title:       i18n.T(l, "Listar coleções"),
		Description: i18n.T(l, "Lista as coleções guardadas no Resqui, com o tipo de autenticação de cada uma e os nomes (nunca os valores) das suas variáveis."),
		Annotations: readOnlyAnnotations(),
	}, nil, func(ctx context.Context, _ noArgs) (any, error) {
		var collections []*collection.Collection
		if err := t.cli.Get(ctx, "/api/collections", &collections); err != nil {
			return nil, err
		}
		out := make([]collectionView, 0, len(collections))
		for _, c := range collections {
			out = append(out, toCollectionView(c))
		}
		return out, nil
	})

	registerTool(s, t.locale, &mcp.Tool{
		Name:        "collection_tree",
		Title:       i18n.T(l, "Árvore da coleção"),
		Description: i18n.T(l, "Mostra as pastas e requisições de uma coleção, aninhadas. É daqui que saem os ids para get_request e execute_request."),
		Annotations: readOnlyAnnotations(),
	}, paramDescriptions{
		"collection_id": i18n.T(l, "id da coleção, como vem de list_collections"),
	}, func(ctx context.Context, a collectionArgs) (any, error) {
		if a.CollectionID == "" {
			return nil, i18n.New("informe a coleção")
		}
		var tree []*collection.TreeNode
		if err := t.cli.Get(ctx, "/api/collections/"+seg(a.CollectionID)+"/tree", &tree); err != nil {
			return nil, err
		}
		return toTreeView(t.locale, tree), nil
	})

	registerTool(s, t.locale, &mcp.Tool{
		Name:  "get_request",
		Title: i18n.T(l, "Ver uma requisição"),
		Description: i18n.T(l, "Mostra uma requisição salva: descrição, método, URL, headers, query, variáveis de caminho, cookies e corpo, como estão escritos — com as {{variáveis}} por resolver. "+
			"As credenciais voltam ocultas; quem as substitui na hora de executar é o Resqui. "+
			"Dos scripts aparece só que existem e o tamanho, nunca o código; dos exemplos de resposta, só o nome e o status."),
		Annotations: readOnlyAnnotations(),
	}, paramDescriptions{
		"request_id": i18n.T(l, "id da requisição salva, como vem de collection_tree"),
	}, func(ctx context.Context, a requestArgs) (any, error) {
		if a.RequestID == "" {
			return nil, i18n.New("informe a requisição")
		}
		var req collection.Request
		if err := t.cli.Get(ctx, "/api/requests/"+seg(a.RequestID), &req); err != nil {
			return nil, err
		}
		secrets, err := t.requestSecrets(ctx, &req)
		if err != nil {
			return nil, err
		}
		return toRequestView(l, &req, t.limit, secrets), nil
	})

	registerTool(s, t.locale, &mcp.Tool{
		Name:        "list_environments",
		Title:       i18n.T(l, "Listar ambientes"),
		Description: i18n.T(l, "Lista os ambientes de uma coleção, com os nomes das variáveis que cada um sobrepõe. O id de um deles vai em execute_request para escolher contra qual servidor rodar."),
		Annotations: readOnlyAnnotations(),
	}, paramDescriptions{
		"collection_id": i18n.T(l, "id da coleção, como vem de list_collections"),
	}, func(ctx context.Context, a collectionArgs) (any, error) {
		if a.CollectionID == "" {
			return nil, i18n.New("informe a coleção")
		}
		var envs []*environment.Environment
		if err := t.cli.Get(ctx, "/api/collections/"+seg(a.CollectionID)+"/environments", &envs); err != nil {
			return nil, err
		}
		out := make([]environmentView, 0, len(envs))
		for _, e := range envs {
			out = append(out, toEnvironmentView(e))
		}
		return out, nil
	})

	registerTool(s, t.locale, &mcp.Tool{
		Name:        "list_mocks",
		Title:       i18n.T(l, "Listar mocks"),
		Description: i18n.T(l, "Lista os mocks que uma coleção serve no lugar da API de verdade. Um mock com tipo \"code\" responde por um manipulador em JavaScript, com estado: vem sem status, Content-Type e corpo, porque a resposta depende do pedido, e o código não vem."),
		Annotations: readOnlyAnnotations(),
	}, paramDescriptions{
		"collection_id": i18n.T(l, "id da coleção, como vem de list_collections"),
	}, func(ctx context.Context, a collectionArgs) (any, error) {
		if a.CollectionID == "" {
			return nil, i18n.New("informe a coleção")
		}
		return t.readMocks(ctx, a.CollectionID)
	})

	registerTool(s, t.locale, &mcp.Tool{
		Name:  "list_flows",
		Title: i18n.T(l, "Listar fluxos"),
		Description: i18n.T(l, "Lista os fluxos de uma coleção: sequências de requisições salvas executadas em ordem, em que o que uma responde vira variável para as seguintes. "+
			"O id devolvido vai em execute_flow."),
		Annotations: readOnlyAnnotations(),
	}, paramDescriptions{
		"collection_id": i18n.T(l, "id da coleção, como vem de list_collections"),
	}, func(ctx context.Context, a collectionArgs) (any, error) {
		if a.CollectionID == "" {
			return nil, i18n.New("informe a coleção")
		}
		var flows []*flow.Flow
		if err := t.cli.Get(ctx, "/api/collections/"+seg(a.CollectionID)+"/flows", &flows); err != nil {
			return nil, err
		}
		out := make([]flowView, 0, len(flows))
		for _, fl := range flows {
			out = append(out, toFlowView(fl))
		}
		return out, nil
	})

	registerTool(s, t.locale, &mcp.Tool{
		Name:        "history",
		Title:       i18n.T(l, "Histórico de execuções"),
		Description: i18n.T(l, "Lista as últimas execuções, da mais recente para a mais antiga, com status e duração. Serve para responder o que aconteceu na chamada anterior sem repeti-la."),
		Annotations: readOnlyAnnotations(),
	}, paramDescriptions{
		"limit": i18n.T(l, "quantas execuções trazer; o padrão são 20"),
	}, func(ctx context.Context, a struct {
		Limit int `json:"limit,omitempty"`
	},
	) (any, error) {
		if a.Limit <= 0 {
			a.Limit = 20
		}
		var entries []struct {
			ID         string  `json:"id"`
			Name       string  `json:"name"`
			Method     string  `json:"method"`
			URL        string  `json:"url"`
			Status     int     `json:"status"`
			DurationMS float64 `json:"durationMs"`
			CreatedAt  string  `json:"createdAt"`
		}
		if err := t.cli.Get(ctx, "/api/history?limit="+strconv.Itoa(a.Limit), &entries); err != nil {
			return nil, err
		}
		// A URL guardada está resolvida: um token no caminho só se reconhece
		// pelo valor.
		red, err := t.generalSecrets(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]historyView, 0, len(entries))
		for _, e := range entries {
			out = append(out, historyView{
				ID: e.ID, Name: e.Name, Method: e.Method, URL: cleanURL(e.URL, red),
				Status: e.Status, DurationMS: e.DurationMS, CreatedAt: e.CreatedAt,
			})
		}
		return out, nil
	})

	registerTool(s, t.locale, &mcp.Tool{
		Name:  "list_globals",
		Title: i18n.T(l, "Listar variáveis globais"),
		Description: i18n.T(l, "Lista os nomes (nunca os valores) das variáveis globais, que valem em todas as coleções com a menor precedência: a coleção e o ambiente sobrepõem uma global de mesmo nome. "+
			"Numa coleção importada por um agente as globais não são resolvidas até a pessoa confiar nela pela interface."),
		Annotations: readOnlyAnnotations(),
	}, nil, func(ctx context.Context, _ noArgs) (any, error) {
		globals, err := t.readGlobals(ctx)
		if err != nil {
			return nil, err
		}
		return struct {
			Variables []string `json:"variables"`
		}{Variables: keyNames(globals)}, nil
	})
}

// registerWrite adiciona as tools que executam ou mudam alguma coisa.
func (t *tools) registerWrite(s *mcp.Server) {
	l := t.locale
	// Ponteiros porque o padrão da anotação não é o zero do Go: um mock criado
	// é aditivo, uma requisição executada é destrutiva e fala com o mundo.
	additive, destructive := false, true

	registerTool(s, t.locale, &mcp.Tool{
		Name:  "execute_request",
		Title: i18n.T(l, "Executar uma requisição salva"),
		Description: i18n.T(l, "Executa uma requisição salva e devolve status, headers, corpo da resposta, as fases de tempo e os testes dos scripts (nome, resultado e mensagem). "+
			"O Resqui resolve as {{variáveis}}, a autenticação herdada e os cookies antes de enviar, então não é preciso — nem possível — passar credenciais por aqui. "+
			"Valores de credencial voltam como •••, também dentro de nomes de teste e mensagens; o console dos scripts não volta (só quantas linhas foram escritas), e das variáveis que um script mudou vêm só escopo e nome. "+
			"Escolha o ambiente pelo id de list_environments. Atenção: a requisição vai mesmo para a rede, e pode ser um POST ou um DELETE numa API de verdade."),
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive, OpenWorldHint: &destructive},
	}, paramDescriptions{
		"request_id":     i18n.T(l, "id da requisição salva, como vem de collection_tree"),
		"environment_id": i18n.T(l, "id do ambiente a aplicar; sem ele valem só as variáveis da coleção"),
	}, func(ctx context.Context, a struct {
		RequestID     string `json:"request_id"`
		EnvironmentID string `json:"environment_id,omitempty"`
	},
	) (any, error) {
		if a.RequestID == "" {
			return nil, i18n.New("informe a requisição")
		}
		// O que esconder é decidido antes de executar: se não der para saber,
		// a requisição não sai — o efeito dela na API sob teste não se desfaz.
		var req collection.Request
		if err := t.cli.Get(ctx, "/api/requests/"+seg(a.RequestID), &req); err != nil {
			return nil, err
		}
		secrets, err := t.executionSecrets(ctx, req.CollectionID, a.EnvironmentID, []*collection.Request{&req})
		if err != nil {
			return nil, err
		}
		body := map[string]string{}
		if a.EnvironmentID != "" {
			body["environmentId"] = a.EnvironmentID
		}
		var resp executionResponse
		if err := t.cli.Execute(ctx, "/api/requests/"+seg(a.RequestID)+"/run", body, &resp); err != nil {
			return nil, cleanError(l, err, secrets.red)
		}
		secrets.response(&resp.Response)
		return toExecutionView(l, &resp, t.limit, secrets.red), nil
	})

	registerTool(s, t.locale, &mcp.Tool{
		Name:  "execute_flow",
		Title: i18n.T(l, "Executar um fluxo"),
		Description: i18n.T(l, "Executa em ordem as requisições de um fluxo, carregando de um passo para o outro o que foi capturado das respostas — o token de um login, o id de um recurso recém-criado. "+
			"Devolve o relato passo a passo, com os testes de cada passo, e os nomes (nunca os valores) das variáveis capturadas. "+
			"Atenção: são várias requisições de verdade, na ordem em que o fluxo as descreve, e o fluxo para no primeiro passo que falha."),
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive, OpenWorldHint: &destructive},
	}, paramDescriptions{
		"flow_id":        i18n.T(l, "id do fluxo, como vem de list_flows"),
		"environment_id": i18n.T(l, "id do ambiente a aplicar; sem ele valem só as variáveis da coleção"),
		"variables":      i18n.T(l, "valores iniciais do fluxo, no formato nome: valor; valem como se tivessem sido capturados antes do primeiro passo"),
	}, func(ctx context.Context, a struct {
		FlowID        string            `json:"flow_id"`
		EnvironmentID string            `json:"environment_id,omitempty"`
		Variables     map[string]string `json:"variables,omitempty"`
	},
	) (any, error) {
		if a.FlowID == "" {
			return nil, i18n.New("informe o fluxo")
		}
		secrets, err := t.flowSecrets(ctx, a.FlowID, a.EnvironmentID)
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		if a.EnvironmentID != "" {
			body["environmentId"] = a.EnvironmentID
		}
		if len(a.Variables) > 0 {
			body["variables"] = toKeyValues(a.Variables)
		}
		var run flowRunResponse
		if err := t.cli.Execute(ctx, "/api/flows/"+seg(a.FlowID)+"/run", body, &run); err != nil {
			return nil, cleanError(l, err, secrets.red)
		}
		secrets.flowRun(run.asFlowRun())
		return toFlowRunView(&run, t.limit, secrets.red), nil
	})

	t.registerRun(s)

	registerTool(s, t.locale, &mcp.Tool{
		Name:  "import_collection",
		Title: i18n.T(l, "Importar uma coleção"),
		Description: i18n.T(l, "Cria uma coleção a partir de um arquivo no disco: um OpenAPI 3.x, um Swagger 2.0, uma coleção do Postman v2.x ou uma exportada do próprio Resqui, em JSON ou YAML. "+
			"O formato é reconhecido sozinho. Devolve o que foi importado e os avisos do que ficou pelo caminho, com o código e o item de cada um. "+
			"A coleção nasce marcada como criada por um agente: nela os scripts (pré-requisição e testes) não rodam e as variáveis globais não são resolvidas, "+
			"até a pessoa confiar na coleção pela interface do Resqui. As requisições podem ser executadas normalmente, só sem isso."),
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &additive},
	}, paramDescriptions{
		"file": i18n.T(l, "caminho do arquivo no disco, por exemplo ./swagger.json"),
	}, func(ctx context.Context, a struct {
		File string `json:"file"`
	},
	) (any, error) {
		if a.File == "" {
			return nil, i18n.New("informe o arquivo a importar")
		}
		info, err := os.Stat(a.File)
		if err != nil {
			return nil, err
		}
		if info.Size() > maxImportedFile {
			return nil, i18n.Errorf("o arquivo tem %d bytes, acima do limite de %d", info.Size(), maxImportedFile)
		}
		data, err := os.ReadFile(a.File)
		if err != nil {
			return nil, err
		}
		var resp importResponse
		if err := t.cli.SendFile(ctx, importPath(a.File), data, &resp); err != nil {
			return nil, err
		}
		if err := t.checkOrigin(ctx, resp.Collection); err != nil {
			return nil, err
		}
		return struct {
			Collection collectionView `json:"collection"`
			Source     string         `json:"source"`
			Folders    int            `json:"folders"`
			Requests   int            `json:"requests"`
			Warnings   []warningView  `json:"warnings,omitempty"`
		}{
			Collection: toCollectionView(resp.Collection), Source: resp.Source,
			Folders: resp.Folders, Requests: resp.Requests, Warnings: resp.warnings(),
		}, nil
	})

	registerTool(s, t.locale, &mcp.Tool{
		Name:  "create_mock",
		Title: i18n.T(l, "Criar um mock"),
		Description: i18n.T(l, "Grava uma resposta pronta na coleção. O caminho vai sem host, e um segmento escrito como {{id}} casa com qualquer valor: /pedidos/{{id}} atende /pedidos/42. "+
			"O servidor relê a coleção a cada chamada, então o mock vale assim que é criado — use configure_mock para pôr o servidor no ar. "+
			"O mock criado aqui é de resposta fixa: o mock com código (tipo \"code\" em list_mocks) só se escreve na interface do Resqui."),
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &additive},
	}, paramDescriptions{
		"collection_id": i18n.T(l, "coleção onde o mock será servido"),
		"name":          i18n.T(l, "nome do mock; é ele que vai no header X-Resqui-Mock para pedir esta alternativa"),
		"method":        i18n.T(l, "método HTTP atendido, por exemplo GET"),
		"path":          i18n.T(l, "caminho atendido, sem host, começando com barra"),
		"status":        i18n.T(l, "status devolvido; o padrão é 200"),
		"body":          i18n.T(l, "corpo devolvido"),
		"content_type":  i18n.T(l, "Content-Type da resposta; o padrão é application/json"),
		"delay_ms":      i18n.T(l, "atraso antes de responder, para exercitar telas de carregamento"),
	}, func(ctx context.Context, a struct {
		CollectionID string `json:"collection_id"`
		Name         string `json:"name"`
		Method       string `json:"method"`
		Path         string `json:"path"`
		Status       int    `json:"status,omitempty"`
		Body         string `json:"body,omitempty"`
		ContentType  string `json:"content_type,omitempty"`
		DelayMS      int    `json:"delay_ms,omitempty"`
	},
	) (any, error) {
		if a.CollectionID == "" || a.Name == "" || a.Path == "" {
			return nil, i18n.New("informe a coleção, o nome e o caminho do mock")
		}
		body := map[string]any{
			"name": a.Name, "method": a.Method, "path": a.Path, "enabled": true,
		}
		if a.Status > 0 {
			body["status"] = a.Status
		}
		if a.Body != "" {
			body["body"] = a.Body
		}
		if a.ContentType != "" {
			body["contentType"] = a.ContentType
		}
		if a.DelayMS > 0 {
			body["delayMs"] = a.DelayMS
		}
		var created mock.Mock
		if err := t.cli.Send(ctx, http.MethodPost, "/api/collections/"+seg(a.CollectionID)+"/mocks", body, &created); err != nil {
			return nil, err
		}
		return toMockView(t.locale, &created, t.limit), nil
	})

	registerTool(s, t.locale, &mcp.Tool{
		Name:  "configure_mock",
		Title: i18n.T(l, "Ligar ou desligar o servidor mock"),
		Description: i18n.T(l, "Liga o servidor de mocks de uma coleção numa porta, ou o desliga. Devolve a URL base para apontar o app ou o front que está sendo construído, e as rotas que ela atende. "+
			"Cada coleção tem o seu servidor, na sua porta, e ligar um não desliga os outros."),
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &additive},
	}, paramDescriptions{
		"collection_id": i18n.T(l, "coleção cujo servidor mock será ligado ou desligado"),
		"enabled":       i18n.T(l, "true põe o servidor no ar, false o desliga"),
		"port":          i18n.T(l, "porta de escuta; sem ela vale a que a coleção já usa, ou a primeira livre a partir de 8081"),
	}, func(ctx context.Context, a struct {
		CollectionID string `json:"collection_id"`
		Enabled      bool   `json:"enabled"`
		Port         int    `json:"port,omitempty"`
	},
	) (any, error) {
		if a.CollectionID == "" {
			return nil, i18n.New("informe a coleção cujo mock será ligado ou desligado")
		}
		body := map[string]any{"enabled": a.Enabled}
		if a.Port > 0 {
			body["port"] = a.Port
		}
		return t.configureMock(ctx, "/api/collections/"+seg(a.CollectionID)+"/mock", body)
	})

	registerTool(s, t.locale, &mcp.Tool{
		Name:  "set_variables",
		Title: i18n.T(l, "Definir variáveis"),
		Description: i18n.T(l, "Cria, muda ou apaga variáveis da coleção — ou de um ambiente dela, quando environment_id é informado, ou das globais, com global: true. "+
			"É assim que se preenche o {{baseUrl}} que uma importação deixa em branco. "+
			"Mexe só nas chaves nomeadas: as outras ficam como estavam. O relatório diz o que foi criado, preenchido, sobrescrito ou apagado, sem repetir os valores."),
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive},
	}, paramDescriptions{
		"variables":      i18n.T(l, "as variáveis a definir, no formato nome: valor"),
		"remove":         i18n.T(l, "nomes das variáveis a apagar"),
		"collection_id":  i18n.T(l, "coleção cujas variáveis mudam; use sem environment_id"),
		"environment_id": i18n.T(l, "ambiente a mudar, no lugar da coleção"),
		"global":         i18n.T(l, "true muda as variáveis globais, que valem em todas as coleções, no lugar da coleção ou do ambiente"),
	}, func(ctx context.Context, a struct {
		Variables     map[string]string `json:"variables,omitempty"`
		Remove        []string          `json:"remove,omitempty"`
		CollectionID  string            `json:"collection_id,omitempty"`
		EnvironmentID string            `json:"environment_id,omitempty"`
		Global        bool              `json:"global,omitempty"`
	},
	) (any, error) {
		if len(a.Variables) == 0 && len(a.Remove) == 0 {
			return nil, i18n.New("informe ao menos uma variável a definir ou a apagar")
		}
		targets := 0
		for _, provided := range []bool{a.Global, a.EnvironmentID != "", a.CollectionID != ""} {
			if provided {
				targets++
			}
		}
		if a.Global && targets > 1 {
			return nil, i18n.New("global não se combina com coleção ou ambiente: escolha um destino")
		}
		patches := toPatches(a.Variables, a.Remove)
		switch {
		case a.Global:
			return t.setVariables(ctx, "/api/globals", scopeGlobals, patches)
		case a.EnvironmentID != "":
			return t.setVariables(ctx, "/api/environments/"+seg(a.EnvironmentID), scopeEnvironment, patches)
		case a.CollectionID != "":
			return t.setVariables(ctx, "/api/collections/"+seg(a.CollectionID), scopeCollection, patches)
		}
		return nil, i18n.New("informe a coleção ou o ambiente a mudar, ou global: true")
	})

	registerTool(s, t.locale, &mcp.Tool{
		Name:  "create_environment",
		Title: i18n.T(l, "Criar um ambiente"),
		Description: i18n.T(l, "Cria um ambiente na coleção, opcionalmente já com variáveis. O ambiente sobrepõe as variáveis da coleção na hora de executar, "+
			"e é o que separa staging de produção sem duplicar as requisições. O id devolvido vai em execute_request."),
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &additive},
	}, paramDescriptions{
		"collection_id": i18n.T(l, "coleção à qual o ambiente pertence"),
		"name":          i18n.T(l, "nome do ambiente, por exemplo staging"),
		"variables":     i18n.T(l, "variáveis iniciais, no formato nome: valor"),
	}, func(ctx context.Context, a struct {
		CollectionID string            `json:"collection_id"`
		Name         string            `json:"name"`
		Variables    map[string]string `json:"variables,omitempty"`
	},
	) (any, error) {
		if a.CollectionID == "" || a.Name == "" {
			return nil, i18n.New("informe a coleção e o nome do ambiente")
		}
		body := map[string]any{"name": a.Name, "variables": toKeyValues(a.Variables)}
		var created environment.Environment
		if err := t.cli.Send(ctx, http.MethodPost, "/api/collections/"+seg(a.CollectionID)+"/environments", body, &created); err != nil {
			return nil, err
		}
		return toEnvironmentView(&created), nil
	})
}

// requestSecrets monta o conjunto para mostrar uma requisição salva:
// o de uma execução dela (coleção, globais, cadeia de pastas) e as variáveis
// de todos os ambientes da coleção, porque a visão não escolhe ambiente e um
// valor literal pode repetir o de qualquer um deles.
func (t *tools) requestSecrets(ctx context.Context, req *collection.Request) (*redactor, error) {
	c, err := t.executionSecrets(ctx, req.CollectionID, "", []*collection.Request{req})
	if err != nil {
		return nil, err
	}
	var envs []*environment.Environment
	if err := t.cli.Get(ctx, "/api/collections/"+seg(req.CollectionID)+"/environments", &envs); err != nil {
		return nil, i18n.Errorf("ler os ambientes para saber o que ocultar: %w", err)
	}
	for _, e := range envs {
		c.variables(e.Variables)
	}
	return c.red, nil
}

// flowSecrets monta a coleta de um fluxo: a coleção dele e as requisições
// dos passos, lidas uma vez cada.
func (t *tools) flowSecrets(ctx context.Context, flowID, environmentID string) (*secretCollector, error) {
	var fl flow.Flow
	if err := t.cli.Get(ctx, "/api/flows/"+seg(flowID), &fl); err != nil {
		return nil, err
	}
	var reqs []*collection.Request
	read := map[string]bool{}
	for _, p := range fl.Steps {
		if p.RequestID == "" || read[p.RequestID] || len(read) >= maxSecretEntities {
			continue
		}
		read[p.RequestID] = true
		var r collection.Request
		if err := t.cli.Get(ctx, "/api/requests/"+seg(p.RequestID), &r); err != nil {
			// Um passo que aponta para uma requisição apagada falha na execução,
			// com a mensagem da API; não é motivo para recusar o fluxo aqui.
			if statusOf(err) == http.StatusNotFound {
				continue
			}
			return nil, err
		}
		reqs = append(reqs, &r)
	}
	return t.executionSecrets(ctx, fl.CollectionID, environmentID, reqs)
}

// setVariables manda as chaves a definir para a rota de mesclagem, que lê,
// mescla e grava em transação. Get aqui para mandar a lista inteira de volta
// abriria uma janela entre as duas viagens, e duas chamadas ao mesmo tempo
// perderiam uma das escritas.
//
// As globais seguem a mesma política das outras: o relato traz nomes, nunca
// valores — nem os que o próprio agente acabou de mandar.
func (t *tools) setVariables(ctx context.Context, path string, scope scopeKind, patches []shared.VariablePatch) (any, error) {
	var resp struct {
		Name      string            `json:"name"`
		Variables []shared.KeyValue `json:"variables"`
		shared.MergeReport
	}
	body := map[string]any{"variables": patches}
	if err := t.cli.Send(ctx, http.MethodPatch, path+"/variables", body, &resp); err != nil {
		return nil, err
	}
	return variablesView{
		Scope:       scopeLabel(ctx, scope, resp.Name),
		Created:     resp.Created,
		Filled:      resp.Filled,
		Overwritten: resp.Overwritten,
		Unchanged:   resp.Unchanged,
		Removed:     resp.Removed,
		Variables:   keyNames(resp.Variables),
	}, nil
}

// scopeKind diz onde set_variables mexeu.
type scopeKind int

const (
	scopeGlobals scopeKind = iota
	scopeEnvironment
	scopeCollection
)

// scopeLabel é o "onde" do relato de set_variables, com o nome da
// coleção ou do ambiente quando a API o devolve. Cada combinação é uma frase
// inteira no catálogo: a ordem entre o tipo e o nome muda de uma língua para
// outra.
func scopeLabel(ctx context.Context, scope scopeKind, name string) string {
	switch {
	case scope == scopeEnvironment && name != "":
		return i18n.Tc(ctx, "ambiente %s", name)
	case scope == scopeEnvironment:
		return i18n.Tc(ctx, "ambiente")
	case scope == scopeCollection && name != "":
		return i18n.Tc(ctx, "coleção %s", name)
	case scope == scopeCollection:
		return i18n.Tc(ctx, "coleção")
	case name != "":
		return i18n.Tc(ctx, "globais %s", name)
	}
	return i18n.Tc(ctx, "globais")
}

// toPatches traduz o que o agente manda para o corpo do PATCH. Cada chave
// leva só nome e valor: o agente define o que a variável vale, e não se ela
// está ligada nem o que ela documenta. As remoções vêm depois das definições,
// para que pedir as duas coisas para o mesmo nome termine sem a variável.
func toPatches(vars map[string]string, remove []string) []shared.VariablePatch {
	out := make([]shared.VariablePatch, 0, len(vars)+len(remove))
	for _, key := range sortedKeys(vars) {
		out = append(out, shared.VariablePatch{Key: key, Value: vars[key]})
	}
	for _, key := range remove {
		if key != "" {
			out = append(out, shared.VariablePatch{Key: key, Remove: true})
		}
	}
	return out
}

// toKeyValues traduz o mapa para a lista do domínio, usada ao criar um
// ambiente já com variáveis.
func toKeyValues(vars map[string]string) []shared.KeyValue {
	out := make([]shared.KeyValue, 0, len(vars))
	for _, key := range sortedKeys(vars) {
		out = append(out, shared.KeyValue{Key: key, Value: vars[key], Enabled: true})
	}
	return out
}

// sortedKeys dá ordem à iteração de um mapa, que em Go não tem nenhuma,
// para duas chamadas iguais produzirem o mesmo corpo e o mesmo relato.
func sortedKeys(vars map[string]string) []string {
	keys := make([]string, 0, len(vars))
	for key := range vars {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func keyNames(kvs []shared.KeyValue) []string {
	out := make([]string, 0, len(kvs))
	for _, kv := range kvs {
		out = append(out, kv.Key)
	}
	return out
}

func (t *tools) readMocks(ctx context.Context, collectionID string) (any, error) {
	var mocks []*mock.Mock
	if err := t.cli.Get(ctx, "/api/collections/"+seg(collectionID)+"/mocks", &mocks); err != nil {
		return nil, err
	}
	out := make([]mockView, 0, len(mocks))
	for _, m := range mocks {
		out = append(out, toMockView(t.locale, m, t.limit))
	}
	return out, nil
}

// routeView é uma rota servida pelo mock, com os mocks que a atendem na ordem
// em que respondem.
type routeView struct {
	Method string   `json:"method"`
	Path   string   `json:"path"`
	Names  []string `json:"names,omitempty"`
}

func (t *tools) configureMock(ctx context.Context, path string, body map[string]any) (any, error) {
	var resp struct {
		Enabled      bool   `json:"enabled"`
		CollectionID string `json:"collectionId"`
		Port         int    `json:"port"`
		Running      bool   `json:"running"`
		URL          string `json:"url"`
		Routes       []struct {
			Method string   `json:"method"`
			Path   string   `json:"path"`
			Names  []string `json:"names"`
		} `json:"routes"`
	}
	if err := t.cli.Send(ctx, http.MethodPut, path, body, &resp); err != nil {
		return nil, err
	}
	routes := make([]routeView, 0, len(resp.Routes))
	for _, r := range resp.Routes {
		routes = append(routes, routeView{Method: r.Method, Path: r.Path, Names: r.Names})
	}
	return struct {
		Enabled      bool        `json:"enabled"`
		Running      bool        `json:"running"`
		CollectionID string      `json:"collectionId,omitempty"`
		Port         int         `json:"port"`
		URL          string      `json:"url,omitempty"`
		Routes       []routeView `json:"routes,omitempty"`
	}{
		Enabled: resp.Enabled, Running: resp.Running, CollectionID: resp.CollectionID,
		Port: resp.Port, URL: resp.URL, Routes: routes,
	}, nil
}
