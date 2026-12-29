package transfer

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

func TestSingleWriterCountsStatusAndExposesUnwrap(t *testing.T) {
	rec := httptest.NewRecorder()
	w := &singleWriter{ResponseWriter: rec}
	serveFile(w, "a.json", []byte("{}"))
	if w.writes != 1 || rec.Code != http.StatusOK || rec.Body.String() != "{}" {
		t.Errorf("o arquivo: status escrito %d vez(es), %d %q; quer 1, 200 e o corpo", w.writes, rec.Code, rec.Body.String())
	}
	w.WriteHeader(http.StatusInternalServerError)
	if w.writes != 2 {
		t.Errorf("WriteHeader depois do corpo: %d, quer 2", w.writes)
	}

	rec = httptest.NewRecorder()
	w = &singleWriter{ResponseWriter: rec}
	if _, err := w.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if w.writes != 1 || w.Unwrap() != http.ResponseWriter(rec) {
		t.Errorf("só o corpo: status escrito %d vez(es); o gravador por baixo é %v", w.writes, w.Unwrap())
	}
}

const (
	sampleCollection = `{"info":{"name":"Loja API"},"item":[]}`
	sampleYAML       = "openapi: 3.0.0\ninfo: {title: Pets}\n"
	sampleEnv        = `{"name":"Produção","values":[]}`
	sampleCurl       = `{"command":"curl https://api.exemplo.com"}`
)

func TestRoutes(t *testing.T) {
	// genericErr é a falha do servidor como o serviço a devolve quando
	// responde só a frase: a causa vem por fora, para o log.
	genericErr := func(msg, cause string) error {
		return fmt.Errorf("%w: %w", apperr.Fail(apperr.Internal, errors.New(msg)), errors.New(cause))
	}
	const (
		envAttachment     = `attachment; filename="Produ__o.postman_environment.json"; filename*=UTF-8''Produ%C3%A7%C3%A3o.postman_environment.json`
		globalsAttachment = `attachment; filename="globais.postman_globals.json"; filename*=UTF-8''globais.postman_globals.json`
		emptyAttachment   = `attachment; filename=""; filename*=UTF-8''`
		curlCall          = `ImportCurl "curl https://api.exemplo.com"`
	)
	runCases(t, []testCase{
		// O caminho feliz de cada rota.
		{
			name: "detectar", serve: (*Handler).DetectImport, method: http.MethodPost, body: sampleCollection,
			status: http.StatusOK, wantBody: detectionJSON, wantCalls: []string{`DetectImport "{\"info\":{\"name\":\"Loja API\"},\"item\":[]}"`},
		},
		{
			// O corpo é o arquivo como veio, e não um JSON da API: o que não é
			// JSON chega ao serviço igual.
			name: "detectar um arquivo que não é JSON", serve: (*Handler).DetectImport, method: http.MethodPost, body: sampleYAML,
			status: http.StatusOK, wantBody: detectionJSON, wantCalls: []string{`DetectImport "openapi: 3.0.0\ninfo: {title: Pets}\n"`},
		},
		{
			// O arquivo não é aparado: os espaços em volta só contam para
			// dizer que ele veio vazio.
			name: "detectar um arquivo com espaços em volta", serve: (*Handler).DetectImport, method: http.MethodPost, body: " \n curl https://x \n",
			status: http.StatusOK, wantBody: detectionJSON, wantCalls: []string{`DetectImport " \n curl https://x \n"`},
		},
		{
			name: "detectar, com o serviço sem nada a dizer", serve: (*Handler).DetectImport, method: http.MethodPost, body: sampleCollection, empty: true,
			status: http.StatusOK, wantBody: emptyDetectionJSON, wantCalls: []string{`DetectImport "{\"info\":{\"name\":\"Loja API\"},\"item\":[]}"`},
		},
		{
			name: "ler um comando cURL", serve: (*Handler).ImportCurl, method: http.MethodPost, body: sampleCurl,
			status: http.StatusOK, wantBody: draftJSON, wantCalls: []string{curlCall},
		},
		{
			name: "ler um comando cURL, com avisos", serve: (*Handler).ImportCurl, method: http.MethodPost, body: sampleCurl, warnings: twoWarnings,
			status: http.StatusOK, wantBody: strings.Replace(draftJSON, `"warnings":[]`, `"warnings":["o ambiente não coube","sem caminho"]`, 1),
			wantCalls: []string{curlCall},
		},
		{
			name: "ler um comando cURL, com o serviço sem nada a dizer", serve: (*Handler).ImportCurl, method: http.MethodPost, body: sampleCurl, empty: true,
			status: http.StatusOK, wantBody: emptyDraftJSON, wantCalls: []string{curlCall},
		},
		{
			// O comando que falta é regra, e quem recusa é o serviço: o handler
			// só entrega o que veio.
			name: "ler um comando cURL, com o corpo vazio", serve: (*Handler).ImportCurl, method: http.MethodPost, body: `{}`,
			status: http.StatusOK, wantBody: draftJSON, wantCalls: []string{`ImportCurl ""`},
		},
		{
			// O comando vai como veio, com os espaços dele.
			name: "ler um comando cURL com espaços em volta", serve: (*Handler).ImportCurl, method: http.MethodPost, body: `{"command":"  curl https://x \n"}`,
			status: http.StatusOK, wantBody: draftJSON, wantCalls: []string{`ImportCurl "  curl https://x \n"`},
		},
		{
			// A caixa do comando é dele: o método, o endereço e os cabeçalhos
			// descem como foram escritos.
			name: "ler um comando cURL com maiúsculas", serve: (*Handler).ImportCurl, method: http.MethodPost,
			body:   `{"command":"CURL -X POST 'https://API.exemplo.com/Itens' -H 'X-Um: A'"}`,
			status: http.StatusOK, wantBody: draftJSON, wantCalls: []string{`ImportCurl "CURL -X POST 'https://API.exemplo.com/Itens' -H 'X-Um: A'"`},
		},
		{
			// Como toda rota que decodifica direto do corpo, a do comando
			// aceita o que vier depois do JSON.
			name: "ler um comando cURL, com lixo depois do JSON", serve: (*Handler).ImportCurl, method: http.MethodPost, body: sampleCurl + ` lixo`,
			status: http.StatusOK, wantBody: draftJSON, wantCalls: []string{curlCall},
		},
		{
			// A coleção é buscada antes de o arquivo ser lido, e a importação
			// recebe a coleção buscada e o arquivo como veio.
			name: "importar um ambiente", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "c1", body: sampleEnv,
			status: http.StatusCreated, wantBody: envJSON,
			wantCalls: []string{"GetCollection c1", `ImportEnvironment (a que o GetCollection devolveu) "{\"name\":\"Produção\",\"values\":[]}"`},
		},
		{
			// Os avisos da importação vão no corpo, e não no header.
			name: "importar um ambiente, com avisos", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "c1", body: sampleEnv, warnings: twoWarnings,
			status: http.StatusCreated, wantBody: strings.Replace(envJSON, `"warnings":[],"warningDetails":[]`, twoWarningsBody, 1),
			wantCalls: []string{"GetCollection c1", `ImportEnvironment (a que o GetCollection devolveu) "{\"name\":\"Produção\",\"values\":[]}"`},
		},
		{
			name: "importar um ambiente, com o serviço sem nada a dizer", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "c1", body: sampleEnv, empty: true,
			status: http.StatusCreated, wantBody: emptyEnvJSON,
			wantCalls: []string{"GetCollection c1", `ImportEnvironment (a que o GetCollection devolveu) "{\"name\":\"Produção\",\"values\":[]}"`},
		},
		{
			// Preserva caixa e espaços do id para o repositório comparar literalmente.
			name: "importar um ambiente, com o id do caminho como veio", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "Col 1\t", body: sampleEnv,
			status: http.StatusCreated, wantBody: envJSON,
			wantCalls: []string{"GetCollection Col 1\t", `ImportEnvironment (a que o GetCollection devolveu) "{\"name\":\"Produção\",\"values\":[]}"`},
		},
		{
			// O arquivo sai como o serviço o devolveu, byte a byte, com o nome
			// dele no Content-Disposition e sem cache. O pedido não tem corpo
			// que interesse.
			name: "exportar um ambiente", serve: (*Handler).ExportEnvironment, method: http.MethodGet, id: "e1", body: `{"name":`,
			status: http.StatusOK, wantBody: postmanEnvironment, raw: true, attachment: envAttachment, skipRead: true,
			wantCalls: []string{"ExportEnvironment e1"},
		},
		{
			name: "exportar um ambiente, com o serviço sem nada a dizer", serve: (*Handler).ExportEnvironment, method: http.MethodGet, id: "e1", empty: true,
			status: http.StatusOK, wantBody: "", raw: true, attachment: emptyAttachment, wantCalls: []string{"ExportEnvironment e1"},
		},
		{
			name: "exportar um ambiente, com o id do caminho como veio", serve: (*Handler).ExportEnvironment, method: http.MethodGet, id: "Env 1\t",
			status: http.StatusOK, wantBody: postmanEnvironment, raw: true, attachment: envAttachment, wantCalls: []string{"ExportEnvironment Env 1\t"},
		},
		{
			name: "importar as globais", serve: (*Handler).ImportGlobals, method: http.MethodPost, body: sampleEnv,
			status: http.StatusOK, wantBody: globalsJSON, wantCalls: []string{`ImportGlobals "{\"name\":\"Produção\",\"values\":[]}"`},
		},
		{
			name: "importar as globais, com avisos", serve: (*Handler).ImportGlobals, method: http.MethodPost, body: sampleEnv, warnings: twoWarnings,
			status: http.StatusOK, wantBody: strings.Replace(globalsJSON, `"warnings":[],"warningDetails":[]`, twoWarningsBody, 1),
			wantCalls: []string{`ImportGlobals "{\"name\":\"Produção\",\"values\":[]}"`},
		},
		{
			name: "importar as globais, com o serviço sem nada a dizer", serve: (*Handler).ImportGlobals, method: http.MethodPost, body: sampleEnv, empty: true,
			status: http.StatusOK, wantBody: emptyGlobalsJSON, wantCalls: []string{`ImportGlobals "{\"name\":\"Produção\",\"values\":[]}"`},
		},
		{
			name: "exportar as globais", serve: (*Handler).ExportGlobals, method: http.MethodGet, body: `{"name":`,
			status: http.StatusOK, wantBody: postmanGlobals, raw: true, attachment: globalsAttachment, skipRead: true,
			wantCalls: []string{"ExportGlobals"},
		},
		{
			name: "exportar as globais, com o serviço sem nada a dizer", serve: (*Handler).ExportGlobals, method: http.MethodGet, empty: true,
			status: http.StatusOK, wantBody: "", raw: true, attachment: emptyAttachment, wantCalls: []string{"ExportGlobals"},
		},

		// Estas seis rotas ignoram a origem MCP.
		{
			name: "detectar, pelo MCP", serve: (*Handler).DetectImport, method: http.MethodPost, body: sampleCollection, client: handler.ClientMCP,
			status: http.StatusOK, wantBody: detectionJSON, wantCalls: []string{`DetectImport "{\"info\":{\"name\":\"Loja API\"},\"item\":[]}"`},
		},
		{
			name: "ler um comando cURL, pelo MCP", serve: (*Handler).ImportCurl, method: http.MethodPost, body: sampleCurl, client: handler.ClientMCP,
			status: http.StatusOK, wantBody: draftJSON, wantCalls: []string{curlCall},
		},
		{
			name: "importar um ambiente, pelo MCP", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "c1", body: sampleEnv, client: handler.ClientMCP,
			status: http.StatusCreated, wantBody: envJSON,
			wantCalls: []string{"GetCollection c1", `ImportEnvironment (a que o GetCollection devolveu) "{\"name\":\"Produção\",\"values\":[]}"`},
		},
		{
			name: "exportar um ambiente, pelo MCP", serve: (*Handler).ExportEnvironment, method: http.MethodGet, id: "e1", client: handler.ClientMCP,
			status: http.StatusOK, wantBody: postmanEnvironment, raw: true, attachment: envAttachment, wantCalls: []string{"ExportEnvironment e1"},
		},
		{
			name: "importar as globais, pelo MCP", serve: (*Handler).ImportGlobals, method: http.MethodPost, body: sampleEnv, client: handler.ClientMCP,
			status: http.StatusOK, wantBody: globalsJSON, wantCalls: []string{`ImportGlobals "{\"name\":\"Produção\",\"values\":[]}"`},
		},
		{
			name: "exportar as globais, pelo MCP", serve: (*Handler).ExportGlobals, method: http.MethodGet, client: handler.ClientMCP,
			status: http.StatusOK, wantBody: postmanGlobals, raw: true, attachment: globalsAttachment, wantCalls: []string{"ExportGlobals"},
		},

		// As falhas do serviço: o status é o do tipo, a mensagem é a da causa,
		// e a resposta de erro não leva nome de arquivo nem proibição de cache.
		{
			name: "detectar com um erro que ninguém classificou", serve: (*Handler).DetectImport, method: http.MethodPost, body: sampleCollection,
			errs:   map[string]error{"DetectImport": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{`DetectImport "{\"info\":{\"name\":\"Loja API\"},\"item\":[]}"`},
		},
		{
			name: "ler um comando cURL em branco", serve: (*Handler).ImportCurl, method: http.MethodPost, body: `{"command":"  "}`,
			errs:   map[string]error{"ImportCurl": appErr(apperr.InvalidInput, "informe o comando cURL")},
			status: http.StatusBadRequest, wantBody: `{"error":"informe o comando cURL"}`, wantCalls: []string{`ImportCurl "  "`},
		},
		{
			// O comando que passa do teto do leitor é 413 — o do serviço, e não
			// o do corpo, que tinha espaço para ele.
			name: "ler um comando cURL grande demais", serve: (*Handler).ImportCurl, method: http.MethodPost, body: sampleCurl,
			errs:   map[string]error{"ImportCurl": appErr(apperr.TooLarge, "importar cURL: o comando passa de 1 MiB")},
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"importar cURL: o comando passa de 1 MiB"}`, wantCalls: []string{curlCall},
		},
		{
			name: "ler um comando cURL com um erro que ninguém classificou", serve: (*Handler).ImportCurl, method: http.MethodPost, body: sampleCurl,
			errs:   map[string]error{"ImportCurl": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{curlCall},
		},
		{
			// A recusa sai no idioma do pedido: a frase que o serviço criou
			// pelo i18n é traduzida aqui.
			name: "ler um comando cURL em branco, em inglês", serve: (*Handler).ImportCurl, method: http.MethodPost, body: `{}`, locale: i18n.En,
			errs:   map[string]error{"ImportCurl": apperr.Fail(apperr.InvalidInput, i18n.New("informe o comando cURL"))},
			status: http.StatusBadRequest, wantBody: `{"error":"provide the cURL command"}`, wantCalls: []string{`ImportCurl ""`},
		},
		{
			// O 404 da importação de ambiente vem antes do arquivo: o que não
			// se lê nem chega a ser tocado, e a importação não é chamada.
			name: "importar um ambiente na coleção que não existe, sem arquivo", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "nada",
			errs:   map[string]error{"GetCollection": appErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`, skipRead: true, wantCalls: []string{"GetCollection nada"},
		},
		{
			name: "importar um ambiente na coleção que não existe, com o arquivo que não se lê", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "nada",
			readErr: errors.New("a conexão caiu"),
			errs:    map[string]error{"GetCollection": appErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status:  http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`, skipRead: true, wantCalls: []string{"GetCollection nada"},
		},
		{
			name: "importar um ambiente com falha na busca da coleção", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "c1", body: sampleEnv,
			errs:   map[string]error{"GetCollection": appErr(apperr.Internal, "buscar coleção: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, skipRead: true, wantCalls: []string{"GetCollection c1"},
		},
		{
			name: "importar um arquivo que não é de ambiente", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "c1", body: sampleEnv,
			errs:   map[string]error{"ImportEnvironment": appErr(apperr.InvalidInput, "este arquivo é de variáveis globais do Postman, não de ambiente")},
			status: http.StatusBadRequest, wantBody: `{"error":"este arquivo é de variáveis globais do Postman, não de ambiente"}`,
			wantCalls: []string{"GetCollection c1", `ImportEnvironment (a que o GetCollection devolveu) "{\"name\":\"Produção\",\"values\":[]}"`},
		},
		{
			// A coleção apagada enquanto o arquivo chegava é o não encontrado
			// da gravação, e não o da busca.
			name: "importar um ambiente na coleção que sumiu", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "c1", body: sampleEnv,
			errs:   map[string]error{"ImportEnvironment": appErr(apperr.NotFound, "criar ambiente: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"criar ambiente: não encontrado"}`,
			wantCalls: []string{"GetCollection c1", `ImportEnvironment (a que o GetCollection devolveu) "{\"name\":\"Produção\",\"values\":[]}"`},
		},
		{
			name: "importar um ambiente com um erro que ninguém classificou", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "c1", body: sampleEnv,
			errs:   map[string]error{"ImportEnvironment": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"GetCollection c1", `ImportEnvironment (a que o GetCollection devolveu) "{\"name\":\"Produção\",\"values\":[]}"`},
		},
		{
			name: "exportar o ambiente que não existe", serve: (*Handler).ExportEnvironment, method: http.MethodGet, id: "nada",
			errs:   map[string]error{"ExportEnvironment": appErr(apperr.NotFound, "buscar ambiente: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar ambiente: não encontrado"}`, wantCalls: []string{"ExportEnvironment nada"},
		},
		{
			// A falha de frase genérica: a resposta leva só a frase, e a
			// causa, que o serviço juntou por fora, vai para o log.
			name: "exportar o ambiente que o escritor não escreve", serve: (*Handler).ExportEnvironment, method: http.MethodGet, id: "e1",
			errs:   map[string]error{"ExportEnvironment": genericErr("falha interna ao exportar o ambiente", "o ambiente não tem nome")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"ExportEnvironment e1"}, inLog: "falha interna ao exportar o ambiente: o ambiente não tem nome",
		},
		{
			name: "exportar um ambiente com um erro que ninguém classificou", serve: (*Handler).ExportEnvironment, method: http.MethodGet, id: "e1",
			errs:   map[string]error{"ExportEnvironment": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"ExportEnvironment e1"},
		},
		{
			name: "importar um arquivo que não é de globais", serve: (*Handler).ImportGlobals, method: http.MethodPost, body: sampleEnv,
			errs:   map[string]error{"ImportGlobals": appErr(apperr.InvalidInput, "este arquivo é de ambiente do Postman, não de variáveis globais")},
			status: http.StatusBadRequest, wantBody: `{"error":"este arquivo é de ambiente do Postman, não de variáveis globais"}`,
			wantCalls: []string{`ImportGlobals "{\"name\":\"Produção\",\"values\":[]}"`},
		},
		{
			name: "importar as globais com falha do banco", serve: (*Handler).ImportGlobals, method: http.MethodPost, body: sampleEnv,
			errs:   map[string]error{"ImportGlobals": appErr(apperr.Internal, "importar globais: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{`ImportGlobals "{\"name\":\"Produção\",\"values\":[]}"`},
		},
		{
			name: "importar as globais com um erro que ninguém classificou", serve: (*Handler).ImportGlobals, method: http.MethodPost, body: sampleEnv,
			errs:   map[string]error{"ImportGlobals": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{`ImportGlobals "{\"name\":\"Produção\",\"values\":[]}"`},
		},
		{
			name: "exportar as globais que o escritor não escreve", serve: (*Handler).ExportGlobals, method: http.MethodGet,
			errs:   map[string]error{"ExportGlobals": genericErr("falha interna ao exportar as globais", "json: tipo que não se escreve")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"ExportGlobals"}, inLog: "falha interna ao exportar as globais: json: tipo que não se escreve",
		},
		{
			name: "exportar as globais com falha do banco, em espanhol", serve: (*Handler).ExportGlobals, method: http.MethodGet, locale: i18n.Es,
			errs:   map[string]error{"ExportGlobals": apperr.Fail(apperr.Internal, i18n.Errorf("%v: %w", i18n.New("buscar globais"), errors.New("disco cheio")))},
			status: http.StatusInternalServerError, wantBody: `{"error":"error interno del servidor"}`, wantCalls: []string{"ExportGlobals"},
		},
		{
			name: "exportar as globais com um erro que ninguém classificou", serve: (*Handler).ExportGlobals, method: http.MethodGet,
			errs:   map[string]error{"ExportGlobals": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"ExportGlobals"},
		},

		// O arquivo que não se lê é recusado aqui, e o serviço não é chamado —
		// menos a busca da coleção do ambiente, que vem antes do arquivo.
		{
			name: "detectar sem arquivo", serve: (*Handler).DetectImport, method: http.MethodPost,
			status: http.StatusBadRequest, wantBody: errEmptyFile,
		},
		{
			// Só espaços e quebras de linha é o arquivo vazio.
			name: "detectar um arquivo só de espaços", serve: (*Handler).DetectImport, method: http.MethodPost, body: " \t\r\n ",
			status: http.StatusBadRequest, wantBody: errEmptyFile,
		},
		{
			name: "detectar sem arquivo, em inglês", serve: (*Handler).DetectImport, method: http.MethodPost, locale: i18n.En,
			status: http.StatusBadRequest, wantBody: `{"error":"the uploaded file is empty"}`,
		},
		{
			name: "detectar sem arquivo, em espanhol", serve: (*Handler).DetectImport, method: http.MethodPost, locale: i18n.Es,
			status: http.StatusBadRequest, wantBody: `{"error":"el archivo enviado está vacío"}`,
		},
		{
			// A leitura que falha por outro motivo que não o tamanho é 400,
			// com o motivo.
			name: "detectar o arquivo que não chega inteiro", serve: (*Handler).DetectImport, method: http.MethodPost, readErr: io.ErrUnexpectedEOF,
			status: http.StatusBadRequest, wantBody: `{"error":"não foi possível ler o arquivo: unexpected EOF"}`,
		},
		{
			name: "detectar o arquivo que não chega inteiro, em inglês", serve: (*Handler).DetectImport, method: http.MethodPost, readErr: io.ErrUnexpectedEOF, locale: i18n.En,
			status: http.StatusBadRequest, wantBody: `{"error":"could not read the file: unexpected EOF"}`,
		},
		{
			name: "detectar o arquivo que não chega inteiro, em espanhol", serve: (*Handler).DetectImport, method: http.MethodPost, readErr: io.ErrUnexpectedEOF, locale: i18n.Es,
			status: http.StatusBadRequest, wantBody: `{"error":"no se pudo leer el archivo: unexpected EOF"}`,
		},
		{
			name: "importar um ambiente sem arquivo", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "c1",
			status: http.StatusBadRequest, wantBody: errEmptyFile, wantCalls: []string{"GetCollection c1"},
		},
		{
			name: "importar um ambiente com o arquivo que não chega inteiro", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "c1", readErr: io.ErrUnexpectedEOF,
			status: http.StatusBadRequest, wantBody: `{"error":"não foi possível ler o arquivo: unexpected EOF"}`, wantCalls: []string{"GetCollection c1"},
		},
		{
			name: "importar as globais sem arquivo", serve: (*Handler).ImportGlobals, method: http.MethodPost,
			status: http.StatusBadRequest, wantBody: errEmptyFile,
		},
		{
			name: "importar as globais com o arquivo que não chega inteiro", serve: (*Handler).ImportGlobals, method: http.MethodPost, readErr: io.ErrUnexpectedEOF,
			status: http.StatusBadRequest, wantBody: `{"error":"não foi possível ler o arquivo: unexpected EOF"}`,
		},
		{
			// O comando cURL vem num JSON da API, e não como arquivo: sem
			// corpo não há o que decodificar.
			name: "ler um comando cURL sem corpo", serve: (*Handler).ImportCurl, method: http.MethodPost,
			status: http.StatusBadRequest, wantBody: errEmptyBody,
		},
		{
			name: "ler um comando cURL com corpo malformado", serve: (*Handler).ImportCurl, method: http.MethodPost, body: `{"command":`,
			status: http.StatusBadRequest, wantBody: errEOF,
		},
		{
			name: "ler um comando cURL com campo desconhecido", serve: (*Handler).ImportCurl, method: http.MethodPost, body: `{"command":"curl https://x","outro":1}`,
			status: http.StatusBadRequest, wantBody: `{"error":"corpo inválido: json: unknown field \"outro\""}`,
		},
		{
			// O corpo é um objeto sem nome de tipo: é o que a mensagem do
			// encoding/json cita, e ela vai na resposta.
			name: "ler um comando cURL de tipo errado", serve: (*Handler).ImportCurl, method: http.MethodPost, body: `{"command":7}`,
			status:   http.StatusBadRequest,
			wantBody: `{"error":"corpo inválido: json: cannot unmarshal number into Go struct field .command of type string"}`,
		},
		{
			name: "ler um comando cURL com uma lista no lugar do corpo", serve: (*Handler).ImportCurl, method: http.MethodPost, body: `[1]`,
			status:   http.StatusBadRequest,
			wantBody: `{"error":"corpo inválido: json: cannot unmarshal array into Go value of type struct { Command string \"json:\\\"command\\\"\" }"}`,
		},
		{
			name: "ler um comando cURL com corpo malformado, em espanhol", serve: (*Handler).ImportCurl, method: http.MethodPost, body: `{"command":`, locale: i18n.Es,
			status: http.StatusBadRequest, wantBody: `{"error":"cuerpo no válido: unexpected EOF"}`,
		},
	})
}

func TestBodyLimitBoundaries(t *testing.T) {
	atLimit := strings.Repeat("a", handler.MaxImportBody)
	overLimit := atLimit + "a"
	fileDesc := fmt.Sprintf(`"aaa"…(%d bytes)`, handler.MaxImportBody)
	withCommand := func(n int) string { return `{"command":"` + strings.Repeat("a", n-len(`{"command":""}`)) + `"}` }
	cmdDesc := fmt.Sprintf(`"aaa"…(%d bytes)`, handler.MaxRequestBody-len(`{"command":""}`))
	if got := len(withCommand(handler.MaxRequestBody)); got != handler.MaxRequestBody {
		t.Fatalf("o corpo do teste tem %d bytes, quer %d", got, handler.MaxRequestBody)
	}
	runCases(t, []testCase{
		{
			name: "detectar com o arquivo no teto", serve: (*Handler).DetectImport, method: http.MethodPost, body: atLimit,
			status: http.StatusOK, wantBody: detectionJSON, wantCalls: []string{"DetectImport " + fileDesc},
		},
		{
			name: "detectar com um byte além do teto", serve: (*Handler).DetectImport, method: http.MethodPost, body: overLimit,
			status: http.StatusRequestEntityTooLarge, wantBody: errFileTooLarge,
		},
		{
			name: "importar um ambiente com o arquivo no teto", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "c1", body: atLimit,
			status: http.StatusCreated, wantBody: envJSON,
			wantCalls: []string{"GetCollection c1", "ImportEnvironment (a que o GetCollection devolveu) " + fileDesc},
		},
		{
			name: "importar um ambiente com um byte além do teto", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "c1", body: overLimit,
			status: http.StatusRequestEntityTooLarge, wantBody: errFileTooLarge, wantCalls: []string{"GetCollection c1"},
		},
		{
			name: "importar as globais com o arquivo no teto", serve: (*Handler).ImportGlobals, method: http.MethodPost, body: atLimit,
			status: http.StatusOK, wantBody: globalsJSON, wantCalls: []string{"ImportGlobals " + fileDesc},
		},
		{
			name: "importar as globais com um byte além do teto", serve: (*Handler).ImportGlobals, method: http.MethodPost, body: overLimit,
			status: http.StatusRequestEntityTooLarge, wantBody: errFileTooLarge,
		},
		{
			name: "importar as globais com um byte além do teto, em inglês", serve: (*Handler).ImportGlobals, method: http.MethodPost, body: overLimit, locale: i18n.En,
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"the file exceeds the 64 MiB limit"}`,
		},
		{
			name: "importar as globais com um byte além do teto, em espanhol", serve: (*Handler).ImportGlobals, method: http.MethodPost, body: overLimit, locale: i18n.Es,
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"el archivo supera el límite de 64 MiB"}`,
		},
		{
			name: "ler um comando cURL com o corpo no teto", serve: (*Handler).ImportCurl, method: http.MethodPost, body: withCommand(handler.MaxRequestBody),
			status: http.StatusOK, wantBody: draftJSON, wantCalls: []string{"ImportCurl " + cmdDesc},
		},
		{
			name: "ler um comando cURL com um byte além do teto", serve: (*Handler).ImportCurl, method: http.MethodPost, body: withCommand(handler.MaxRequestBody + 1),
			status: http.StatusRequestEntityTooLarge, wantBody: errTooLarge,
		},
	})
}

// Rotas de arquivo leem tudo antes de validar; ImportCurl usa json.Decoder
// em streaming e ignora bytes após o objeto.
func TestTrailingBytesOnlyCountForFiles(t *testing.T) {
	padded := func(body string, limit int) string { return body + strings.Repeat(" ", limit) }
	paddedFile := padded(sampleEnv, handler.MaxImportBody)
	runCases(t, []testCase{
		{
			name: "detectar o arquivo que vale, com espaços além do teto", serve: (*Handler).DetectImport, method: http.MethodPost, body: paddedFile,
			status: http.StatusRequestEntityTooLarge, wantBody: errFileTooLarge,
		},
		{
			name: "importar o ambiente que vale, com espaços além do teto", serve: (*Handler).ImportEnvironment, method: http.MethodPost, id: "c1", body: paddedFile,
			status: http.StatusRequestEntityTooLarge, wantBody: errFileTooLarge, wantCalls: []string{"GetCollection c1"},
		},
		{
			name: "importar as globais que valem, com espaços além do teto", serve: (*Handler).ImportGlobals, method: http.MethodPost, body: paddedFile,
			status: http.StatusRequestEntityTooLarge, wantBody: errFileTooLarge,
		},
		{
			name: "ler o comando cURL que vale, com espaços além do teto", serve: (*Handler).ImportCurl, method: http.MethodPost, body: padded(sampleCurl, handler.MaxRequestBody),
			status: http.StatusOK, wantBody: draftJSON, wantCalls: []string{`ImportCurl "curl https://api.exemplo.com"`},
		},
		{
			name: "ler um comando cURL com erro de sintaxe no começo de um corpo além do teto", serve: (*Handler).ImportCurl, method: http.MethodPost,
			body:   `{"command":]` + strings.Repeat("a", handler.MaxRequestBody),
			status: http.StatusBadRequest, wantBody: `{"error":"corpo inválido: invalid character ']' looking for beginning of value"}`,
		},
	})
}

func TestAttachmentDispositionASCIIAndUTF8(t *testing.T) {
	got := AttachmentDisposition("Coleção 1;x.json")
	want := `attachment; filename="Cole__o 1;x.json"; filename*=UTF-8''Cole%C3%A7%C3%A3o%201%3Bx.json`
	if got != want {
		t.Errorf("anexo = %q\n quer %q", got, want)
	}
}

func TestAttachmentDispositionEdgeCases(t *testing.T) {
	cases := []struct{ name, input, ascii, extended string }{
		{"vazio", "", "", ""},
		{"só ASCII simples", "colecao.resqui.json", "colecao.resqui.json", "colecao.resqui.json"},
		{"espaço", "a b", "a b", "a%20b"},
		{"aspas e contrabarra", `a"b\c`, "a_b_c", "a%22b%5Cc"},
		{"um caractere de dois bytes é um sublinhado só", "ção", "__o", "%C3%A7%C3%A3o"},
		{"um caractere de quatro bytes também", "a🚀b", "a_b", "a%F0%9F%9A%80b"},
		{"controle e DEL", "a\nb\x7fc\x1f", "a_b_c_", "a%0Ab%7Fc%1F"},
		{"o último ASCII imprimível fica", "a~b", "a~b", "a~b"},
		{"o que o RFC deixa passar", "!#$&+-.^_`|~", "!#$&+-.^_`|~", "!#$&+-.^_`|~"},
		{"o que ele não deixa", `%'()*,/:;<=>?@[]{}`, `%'()*,/:;<=>?@[]{}`, "%25%27%28%29%2A%2C%2F%3A%3B%3C%3D%3E%3F%40%5B%5D%7B%7D"},
		{"letras e dígitos, nas duas caixas", "azAZ09", "azAZ09", "azAZ09"},
		{"byte que não é UTF-8", "a\xffb", "a_b", "a%FFb"},
		{"quebra de linha não parte o cabeçalho", "a\r\nb", "a__b", "a%0D%0Ab"},
	}
	for _, c := range cases {
		want := `attachment; filename="` + c.ascii + `"; filename*=UTF-8''` + c.extended
		if got := AttachmentDisposition(c.input); got != want {
			t.Errorf("%s: Anexo(%q) =\n     %q\nquer %q", c.name, c.input, got, want)
		}
	}
}

func TestServeFile(t *testing.T) {
	rec := httptest.NewRecorder()
	serveFile(rec, "Produção.json", []byte("{\n\t\"a\": \"<&>\"\n}"))
	resp := rec.Result()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d", resp.StatusCode)
	}
	want := http.Header{
		"Content-Type":        {"application/json; charset=utf-8"},
		"Content-Disposition": {`attachment; filename="Produ__o.json"; filename*=UTF-8''Produ%C3%A7%C3%A3o.json`},
		"Cache-Control":       {"no-store"},
	}
	for name, values := range want {
		if got := resp.Header.Values(name); len(got) != 1 || got[0] != values[0] {
			t.Errorf("%s = %q, quer %q", name, got, values)
		}
	}
	if len(resp.Header) != len(want) {
		t.Errorf("cabeçalhos = %v; quer só os três do arquivo", resp.Header)
	}
	if got := rec.Body.String(); got != "{\n\t\"a\": \"<&>\"\n}" {
		t.Errorf("corpo = %q", got)
	}

	// Sem conteúdo, o arquivo vazio: 200 e os mesmos cabeçalhos.
	rec = httptest.NewRecorder()
	serveFile(rec, "vazio.json", nil)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 || rec.Result().Header.Get("Cache-Control") != "no-store" {
		t.Errorf("o arquivo vazio = %d %q %v", rec.Code, rec.Body.String(), rec.Result().Header)
	}
}
