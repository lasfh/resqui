package transfer

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
)

func TestCollectionRoutes(t *testing.T) {
	const (
		resquiAttachment  = `attachment; filename="Loja.resqui.json"; filename*=UTF-8''Loja.resqui.json`
		postmanAttachment = `attachment; filename="Loja.postman_collection.json"; filename*=UTF-8''Loja.postman_collection.json`
		emptyAttachment   = `attachment; filename=""; filename*=UTF-8''`
		importCall        = `ImportCollection "{\"info\":{\"name\":\"Loja API\"},\"item\":[]}"`
	)
	// O aviso de um conversor guarda a frase como erro do i18n: é ela que o
	// header leva no idioma de quem pediu.
	converterWarning := []portable.Warning{portable.NewWarning("export.environments", "",
		i18n.New("O ambiente da coleção não cabe numa coleção do Postman: exporte-o como arquivo de ambiente."))}
	runCases(t, []testCase{
		// O caminho feliz de cada rota.
		{
			// Formato Resqui retorna JSON compacto sem header de avisos.
			name: "exportar a coleção", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1", body: `{"name":`,
			status: http.StatusOK, wantBody: documentJSON, attachment: resquiAttachment, skipRead: true,
			wantCalls: []string{`ExportCollection c1 formato="" peloMCP=false`},
		},
		{
			// O formato da consulta desce como veio: quem diz o que ele vale,
			// e qual é o padrão, é o serviço.
			name: "exportar a coleção no formato do Resqui, pedido por extenso", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1", query: "format=resqui",
			status: http.StatusOK, wantBody: documentJSON, attachment: resquiAttachment,
			wantCalls: []string{`ExportCollection c1 formato="resqui" peloMCP=false`},
		},
		{
			// O documento que viesse com avisos sairia sem eles: o header é da
			// exportação para o Postman.
			name: "exportar a coleção no formato do Resqui, com avisos que o formato não leva", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1", warnings: twoWarnings,
			status: http.StatusOK, wantBody: documentJSON, attachment: resquiAttachment,
			wantCalls: []string{`ExportCollection c1 formato="" peloMCP=false`},
		},
		{
			// Para o Postman o arquivo sai como o serviço o devolveu, byte a
			// byte — sem o escape do JSON da API —, e o header de avisos vai
			// sempre, mesmo sem nada a avisar.
			name: "exportar a coleção para o Postman", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1", query: "format=postman", toPostman: true,
			status: http.StatusOK, wantBody: postmanCollection, raw: true, attachment: postmanAttachment, wantHeader: new("[]"),
			wantCalls: []string{`ExportCollection c1 formato="postman" peloMCP=false`},
		},
		{
			name: "exportar a coleção para o Postman, com avisos", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1", query: "format=postman",
			toPostman: true, warnings: twoWarnings,
			status: http.StatusOK, wantBody: postmanCollection, raw: true, attachment: postmanAttachment, wantHeader: new(twoWarningsHeader),
			wantCalls: []string{`ExportCollection c1 formato="postman" peloMCP=false`},
		},
		{
			name: "exportar a coleção para o Postman, com a lista de avisos vazia", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1", query: "format=postman",
			toPostman: true, warnings: []portable.Warning{},
			status: http.StatusOK, wantBody: postmanCollection, raw: true, attachment: postmanAttachment, wantHeader: new("[]"),
			wantCalls: []string{`ExportCollection c1 formato="postman" peloMCP=false`},
		},
		{
			// As frases dos avisos saem no idioma do pedido; o código não muda.
			name: "exportar a coleção para o Postman, com avisos, em inglês", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1", query: "format=postman",
			toPostman: true, warnings: converterWarning, locale: i18n.En,
			status: http.StatusOK, wantBody: postmanCollection, raw: true, attachment: postmanAttachment,
			wantHeader: new(`[{"code":"export.environments","message":"The collection environment does not fit in a Postman collection: export it as an environment file."}]`),
			wantCalls:  []string{`ExportCollection c1 formato="postman" peloMCP=false`},
		},
		{
			name: "exportar a coleção para o Postman, com avisos, em espanhol", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1", query: "format=postman",
			toPostman: true, warnings: converterWarning, locale: i18n.Es,
			status: http.StatusOK, wantBody: postmanCollection, raw: true, attachment: postmanAttachment,
			wantHeader: new(`[{"code":"export.environments","message":"El entorno de la colecci\u00f3n no cabe en una colecci\u00f3n de Postman: exp\u00f3rtalo como archivo de entorno."}]`),
			wantCalls:  []string{`ExportCollection c1 formato="postman" peloMCP=false`},
		},
		{
			// Quem chama é lido do header e desce ao serviço: a regra é dele.
			name: "exportar a coleção pelo MCP", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1", client: handler.ClientMCP,
			status: http.StatusOK, wantBody: documentJSON, attachment: resquiAttachment,
			wantCalls: []string{`ExportCollection c1 formato="" peloMCP=true`},
		},
		{
			name: "exportar a coleção pelo MCP, com o header em outra caixa e com espaços", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1",
			query: "format=postman", client: " MCP ", toPostman: true,
			status: http.StatusOK, wantBody: postmanCollection, raw: true, attachment: postmanAttachment, wantHeader: new("[]"),
			wantCalls: []string{`ExportCollection c1 formato="postman" peloMCP=true`},
		},
		{
			name: "exportar a coleção por outro cliente", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1", client: "vscode",
			status: http.StatusOK, wantBody: documentJSON, attachment: resquiAttachment,
			wantCalls: []string{`ExportCollection c1 formato="" peloMCP=false`},
		},
		{
			// O formato repetido na consulta vale pelo primeiro, e os outros
			// parâmetros não contam.
			name: "exportar a coleção com o formato repetido na consulta", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1",
			query: "x=1&format=postman&format=resqui&origem=mcp", toPostman: true,
			status: http.StatusOK, wantBody: postmanCollection, raw: true, attachment: postmanAttachment, wantHeader: new("[]"),
			wantCalls: []string{`ExportCollection c1 formato="postman" peloMCP=false`},
		},
		{
			// O id do caminho e o formato da consulta descem como vieram, com
			// a caixa e os espaços deles: aparar ou trocar a caixa já é dizer
			// o que vale, e isso é do serviço (o formato) e do banco (o id).
			name: "exportar a coleção, com o id e o formato como vieram", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "Col 1\t",
			query:  "format=%20Postman%20",
			status: http.StatusOK, wantBody: documentJSON, attachment: resquiAttachment,
			wantCalls: []string{"ExportCollection Col 1\t formato=\" Postman \" peloMCP=false"},
		},
		{
			// Sem documento, o que o serviço devolveu é o arquivo escrito:
			// vazio, com o header de avisos de sempre.
			name: "exportar a coleção, com o serviço sem nada a dizer", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1", empty: true,
			status: http.StatusOK, wantBody: "", raw: true, attachment: emptyAttachment, wantHeader: new("[]"),
			wantCalls: []string{`ExportCollection c1 formato="" peloMCP=false`},
		},
		{
			name: "importar a coleção", serve: (*Handler).ImportCollection, method: http.MethodPost, body: sampleCollection,
			status: http.StatusCreated, wantBody: importedJSON, wantCalls: []string{importCall + ` arquivo="" origem="" peloMCP=false`},
		},
		{
			// O nome do arquivo e a origem vêm da consulta e descem como
			// vieram: reduzir o nome ao nome base e conferir a origem é regra.
			name: "importar a coleção com o nome do arquivo e a origem", serve: (*Handler).ImportCollection, method: http.MethodPost, body: sampleCollection,
			query:  "arquivo=C%3A%5Cpastas%5Csecretas%2Fpets.openapi.json&origem=mcp",
			status: http.StatusCreated, wantBody: importedJSON,
			wantCalls: []string{importCall + ` arquivo="C:\\pastas\\secretas/pets.openapi.json" origem="mcp" peloMCP=false`},
		},
		{
			name: "importar a coleção com a origem em outra caixa", serve: (*Handler).ImportCollection, method: http.MethodPost, body: sampleCollection, query: "origem=MCP",
			status: http.StatusCreated, wantBody: importedJSON, wantCalls: []string{importCall + ` arquivo="" origem="MCP" peloMCP=false`},
		},
		{
			name: "importar a coleção com espaços em volta da origem", serve: (*Handler).ImportCollection, method: http.MethodPost, body: sampleCollection, query: "origem=%20mcp%20",
			status: http.StatusCreated, wantBody: importedJSON, wantCalls: []string{importCall + ` arquivo="" origem=" mcp " peloMCP=false`},
		},
		{
			// A origem e o nome do arquivo repetidos na consulta valem pelo
			// primeiro, como o formato da exportação: o segundo "origem=mcp"
			// não marca a coleção de quem mandou outra origem antes.
			name: "importar a coleção com a origem e o nome do arquivo repetidos na consulta", serve: (*Handler).ImportCollection, method: http.MethodPost, body: sampleCollection,
			query:  "origem=x&arquivo=primeiro.json&origem=mcp&arquivo=segundo.yaml",
			status: http.StatusCreated, wantBody: importedJSON,
			wantCalls: []string{importCall + ` arquivo="primeiro.json" origem="x" peloMCP=false`},
		},
		{
			// O header do cliente MCP desce ao lado da origem: basta um.
			name: "importar a coleção pelo MCP", serve: (*Handler).ImportCollection, method: http.MethodPost, body: sampleCollection, client: handler.ClientMCP,
			status: http.StatusCreated, wantBody: importedJSON, wantCalls: []string{importCall + ` arquivo="" origem="" peloMCP=true`},
		},
		{
			name: "importar a coleção pelo MCP, com a origem", serve: (*Handler).ImportCollection, method: http.MethodPost, body: sampleCollection,
			query: "origem=mcp&arquivo=a.json", client: "Mcp",
			status: http.StatusCreated, wantBody: importedJSON, wantCalls: []string{importCall + ` arquivo="a.json" origem="mcp" peloMCP=true`},
		},
		{
			// O arquivo que não é JSON chega ao serviço como veio.
			name: "importar um arquivo que não é JSON", serve: (*Handler).ImportCollection, method: http.MethodPost, body: sampleYAML,
			status: http.StatusCreated, wantBody: importedJSON,
			wantCalls: []string{`ImportCollection "openapi: 3.0.0\ninfo: {title: Pets}\n" arquivo="" origem="" peloMCP=false`},
		},
		{
			// Os avisos da importação vão no corpo, e não no header.
			name: "importar a coleção, com avisos", serve: (*Handler).ImportCollection, method: http.MethodPost, body: sampleCollection, warnings: twoWarnings,
			status: http.StatusCreated, wantBody: strings.Replace(importedJSON, `"warnings":[],"warningDetails":[]`, twoWarningsBody, 1),
			wantCalls: []string{importCall + ` arquivo="" origem="" peloMCP=false`},
		},
		{
			name: "importar a coleção, com o serviço sem nada a dizer", serve: (*Handler).ImportCollection, method: http.MethodPost, body: sampleCollection, empty: true,
			status: http.StatusCreated, wantBody: emptyImportedJSON, wantCalls: []string{importCall + ` arquivo="" origem="" peloMCP=false`},
		},

		// As falhas do serviço: o status é o do tipo, a mensagem é a da causa,
		// e a resposta de erro não leva nome de arquivo, proibição de cache
		// nem header de avisos.
		{
			name: "exportar a coleção num formato que não existe", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1", query: "format=insomnia",
			errs:   map[string]error{"ExportCollection": appErr(apperr.InvalidInput, `formato de exportação desconhecido: use "resqui" ou "postman"`)},
			status: http.StatusBadRequest, wantBody: `{"error":"formato de exportação desconhecido: use \"resqui\" ou \"postman\""}`,
			wantCalls: []string{`ExportCollection c1 formato="insomnia" peloMCP=false`},
		},
		{
			name: "exportar a coleção que não existe", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "nada", query: "format=postman", toPostman: true,
			errs:   map[string]error{"ExportCollection": appErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`,
			wantCalls: []string{`ExportCollection nada formato="postman" peloMCP=false`},
		},
		{
			name: "exportar a coleção com falha do banco", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1",
			errs:   map[string]error{"ExportCollection": appErr(apperr.Internal, "listar pastas: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{`ExportCollection c1 formato="" peloMCP=false`},
		},
		{
			// A falha de frase genérica: a resposta leva só a frase, e a
			// causa, que o serviço juntou por fora, vai para o log.
			name: "exportar a coleção que o escritor do Postman não escreve", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1", query: "format=postman",
			errs: map[string]error{"ExportCollection": fmt.Errorf("%w: %w",
				appErr(apperr.Internal, "falha interna ao exportar a coleção"), errors.New("json: tipo que não se escreve"))},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{`ExportCollection c1 formato="postman" peloMCP=false`},
			inLog:     "falha interna ao exportar a coleção: json: tipo que não se escreve",
		},
		{
			name: "exportar a coleção com um erro que ninguém classificou", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1",
			errs:   map[string]error{"ExportCollection": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{`ExportCollection c1 formato="" peloMCP=false`},
		},
		{
			name: "exportar a coleção num formato que não existe, em espanhol", serve: (*Handler).ExportCollection, method: http.MethodGet, id: "c1", query: "format=x", locale: i18n.Es,
			errs:   map[string]error{"ExportCollection": apperr.Fail(apperr.InvalidInput, i18n.Errorf("formato de exportação desconhecido: use %q ou %q", "resqui", "postman"))},
			status: http.StatusBadRequest, wantBody: `{"error":"formato de exportación desconocido: usa \"resqui\" o \"postman\""}`,
			wantCalls: []string{`ExportCollection c1 formato="x" peloMCP=false`},
		},
		{
			// O erro do conteúdo do arquivo é do pedido: 400, com a frase.
			name: "importar um arquivo que não é coleção", serve: (*Handler).ImportCollection, method: http.MethodPost, body: sampleCollection,
			errs:   map[string]error{"ImportCollection": appErr(apperr.InvalidInput, "o arquivo não é um JSON nem um YAML válido")},
			status: http.StatusBadRequest, wantBody: `{"error":"o arquivo não é um JSON nem um YAML válido"}`,
			wantCalls: []string{importCall + ` arquivo="" origem="" peloMCP=false`},
		},
		{
			// O teto e os conflitos de serviço da coleção são 409, com a frase
			// do repositório.
			name: "importar uma coleção com serviços em conflito", serve: (*Handler).ImportCollection, method: http.MethodPost, body: sampleCollection,
			errs:   map[string]error{"ImportCollection": apperr.Fail(apperr.Conflict, domsvc.ErrServiceLimit)},
			status: http.StatusConflict, wantBody: `{"error":"` + domsvc.ErrServiceLimit.Error() + `"}`,
			wantCalls: []string{importCall + ` arquivo="" origem="" peloMCP=false`},
		},
		{
			name: "importar a coleção com defeito do conversor", serve: (*Handler).ImportCollection, method: http.MethodPost, body: sampleCollection,
			errs: map[string]error{"ImportCollection": fmt.Errorf("%w: %w",
				appErr(apperr.Internal, "falha interna ao importar o arquivo"), errors.New("índice fora da lista"))},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{importCall + ` arquivo="" origem="" peloMCP=false`},
			inLog:     "falha interna ao importar o arquivo: índice fora da lista",
		},
		{
			name: "importar a coleção com falha do banco", serve: (*Handler).ImportCollection, method: http.MethodPost, body: sampleCollection,
			errs:   map[string]error{"ImportCollection": appErr(apperr.Internal, "importar coleção: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{importCall + ` arquivo="" origem="" peloMCP=false`},
		},
		{
			name: "importar a coleção com um erro que ninguém classificou", serve: (*Handler).ImportCollection, method: http.MethodPost, body: sampleCollection,
			errs:   map[string]error{"ImportCollection": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{importCall + ` arquivo="" origem="" peloMCP=false`},
		},

		// O arquivo que não se lê é recusado aqui, e o serviço não é chamado.
		{
			name: "importar a coleção sem arquivo", serve: (*Handler).ImportCollection, method: http.MethodPost, query: "origem=mcp",
			status: http.StatusBadRequest, wantBody: errEmptyFile,
		},
		{
			name: "importar a coleção com o arquivo só de espaços", serve: (*Handler).ImportCollection, method: http.MethodPost, body: "\n\n  \t",
			status: http.StatusBadRequest, wantBody: errEmptyFile,
		},
		{
			name: "importar a coleção com o arquivo que não chega inteiro", serve: (*Handler).ImportCollection, method: http.MethodPost, readErr: io.ErrUnexpectedEOF,
			status: http.StatusBadRequest, wantBody: `{"error":"não foi possível ler o arquivo: unexpected EOF"}`,
		},
		{
			name: "importar a coleção sem arquivo, pelo MCP, em inglês", serve: (*Handler).ImportCollection, method: http.MethodPost, client: handler.ClientMCP, locale: i18n.En,
			status: http.StatusBadRequest, wantBody: `{"error":"the uploaded file is empty"}`,
		},
	})
}

func TestCollectionFileLimit(t *testing.T) {
	atLimit := strings.Repeat("a", handler.MaxImportBody)
	runCases(t, []testCase{
		{
			name: "importar a coleção com o arquivo no teto", serve: (*Handler).ImportCollection, method: http.MethodPost, body: atLimit,
			status: http.StatusCreated, wantBody: importedJSON,
			wantCalls: []string{fmt.Sprintf(`ImportCollection "aaa"…(%d bytes) arquivo="" origem="" peloMCP=false`, handler.MaxImportBody)},
		},
		{
			name: "importar a coleção com um byte além do teto", serve: (*Handler).ImportCollection, method: http.MethodPost, body: atLimit + "a",
			status: http.StatusRequestEntityTooLarge, wantBody: errFileTooLarge,
		},
		{
			name: "importar a coleção que vale, com espaços além do teto", serve: (*Handler).ImportCollection, method: http.MethodPost,
			body:   sampleCollection + strings.Repeat(" ", handler.MaxImportBody),
			status: http.StatusRequestEntityTooLarge, wantBody: errFileTooLarge,
		},
		{
			name: "importar a coleção com um byte além do teto, em espanhol", serve: (*Handler).ImportCollection, method: http.MethodPost, body: atLimit + "a", locale: i18n.Es,
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"el archivo supera el límite de 64 MiB"}`,
		},
	})
}
