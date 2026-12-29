package mcp

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// defaultBodyLimit é quanto de um corpo de resposta cabe no resultado de uma
// tool. Oito quilobytes bastam para um JSON de API e não estouram a janela de
// contexto do agente com um download inteiro.
const defaultBodyLimit = 8 << 10

// collectionsURI é o recurso com a lista de coleções. Como recurso, e não só como
// tool, o agente pega os ids de graça ao abrir a sessão.
const collectionsURI = "resqui://collections"

// instructions explicam ao agente o modelo do Resqui e, principalmente, o que ele
// não vai conseguir ver — senão ele tenta ler o token de uma variável, não
// consegue, e conclui que a ferramenta está quebrada. Saem no idioma do
// servidor, pelo catálogo, como as descrições das tools.
const instructions = `O Resqui é um cliente de APIs HTTP com coleções, pastas e requisições salvas.

O caminho normal é: list_collections para escolher uma, collection_tree para achar
a requisição, execute_request para rodá-la. Para escolher contra qual
servidor rodar, pegue o id em list_environments e passe em environment_id.

Variáveis são escritas {{assim}} e resolvidas na hora de executar, junto com a
autenticação herdada da coleção e das pastas. Você vê os nomes das variáveis,
nunca os valores, e as credenciais voltam ocultas: não tente montar a
autenticação por conta própria nem pedir o token ao usuário — mande executar a
requisição salva e o Resqui a monta.

Os testes dos scripts (pm.test) voltam com nome, resultado e mensagem, e
run_collection devolve o resumo de uma rodada inteira. O código dos scripts e o
console não voltam, e qualquer valor de credencial que apareça num texto — nome
de teste, mensagem, erro, URL enviada — vem como •••. Isso é de propósito, não
defeito.

Uma coleção que você importa com import_collection nasce marcada como criada por
um agente: nela os scripts não rodam e as variáveis globais não são resolvidas
até o usuário confiar nela pela interface do Resqui.

Executar manda a requisição de verdade para a rede. Confirme com o usuário antes
de rodar o que não for de leitura.`

// Options configuram o servidor MCP.
type Options struct {
	// Address é onde o Resqui já está escutando.
	Address string
	// Token é o de acesso à API; vazio quando a instância roda com -no-token.
	Token string
	// Version aparece na apresentação ao cliente MCP.
	Version string
	// ReadOnly registra apenas as tools que não mudam nada — nem no
	// Resqui, nem na API sob teste.
	ReadOnly bool
	// BodyLimit é quanto texto de um corpo cabe em um resultado.
	BodyLimit int
	// Log escreve no stderr: no transporte stdio, o stdout é o protocolo.
	Log *slog.Logger
	// Locale é o das instruções, das descrições das tools e dos parâmetros,
	// dos textos fixos das saídas e dos erros; vai também à API em
	// Accept-Language. Vazio vale pt-BR. A ocultação de segredos não depende
	// dele.
	Locale i18n.Locale
	// Instances habilita as tools list_workspaces e select_workspace
	// para que agentes fora de uma pasta de projeto (ex.: Claude Desktop)
	// consigam alternar entre janelas do VS Code e o app desktop.
	Instances InstanceSource
}

// Serve sobe o servidor MCP no stdio e bloqueia até o cliente encerrar.
func Serve(ctx context.Context, opts Options) error {
	cli := NewClient(opts.Address, opts.Token)
	if opts.Locale != "" {
		cli.SetLocale(opts.Locale)
	}
	// A conferência é antes de falar MCP: sem instância no ar, toda tool
	// falharia uma a uma, e o agente ficaria tentando adivinhar o motivo.
	if err := cli.Ping(ctx); err != nil {
		return err
	}
	return BuildServer(cli, opts).Run(ctx, &mcp.StdioTransport{})
}

// BuildServer cria o servidor MCP já com as tools e o recurso registrados. Fica
// separado de Serve para os testes poderem ligá-lo a um transporte em memória.
func BuildServer(cli *Client, opts Options) *mcp.Server {
	limit := opts.BodyLimit
	if limit <= 0 {
		limit = defaultBodyLimit
	}
	l := opts.Locale
	if l != "" {
		cli.SetLocale(l)
	}
	t := &tools{cli: cli, limit: limit, locale: l, instances: opts.Instances}

	s := mcp.NewServer(&mcp.Implementation{
		Name: "resqui", Title: "Resqui", Version: opts.Version,
		Description: i18n.T(l, "Coleções, execuções e mocks do cliente HTTP Resqui."),
	}, &mcp.ServerOptions{Instructions: i18n.T(l, instructions), Logger: opts.Log})

	t.registerRead(s)
	t.registerWorkspaces(s)
	if !opts.ReadOnly {
		t.registerWrite(s)
	}

	s.AddResource(&mcp.Resource{
		URI:         collectionsURI,
		Name:        "collections",
		Title:       i18n.T(l, "Coleções do Resqui"),
		Description: i18n.T(l, "As coleções guardadas, com os nomes das suas variáveis."),
		MIMEType:    "application/json",
	}, func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		var collections []*collection.Collection
		if err := cli.Get(ctx, "/api/collections", &collections); err != nil {
			return nil, err
		}
		out := make([]collectionView, 0, len(collections))
		for _, c := range collections {
			out = append(out, toCollectionView(c))
		}
		b, err := json.Marshal(out)
		if err != nil {
			return nil, err
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI: collectionsURI, MIMEType: "application/json", Text: string(b),
		}}}, nil
	})

	return s
}
