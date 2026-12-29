package server

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Compatibilidade com o Postman de ponta a ponta: a coleção de
// testdata/e2e_postman_collection.json junta scripts nos três níveis, os cinco
// escopos, variáveis aninhadas e dinâmicas, variável de caminho, GraphQL, JSON
// com comentário, auth herdada (basic, bearer, apikey, digest e OAuth 2.0) e
// exemplos. Ela entra pela rota de importação da API de verdade — repositório
// em arquivo, engine, sandbox de scripts e runner reais — e o que se confere é
// o que sai pela rede, byte a byte, mais o que volta para a tela.

// e2eSetup é a coleção importada, com os ids de cada nó pelo nome.
type e2eSetup struct {
	api      *apiE2E
	alvo     *e2eTarget
	digest   *digestE2E
	provedor *e2eProvider
	colecao  string
	ambiente string
	ids      map[string]string // nome do nó → id
	pastas   map[string]string // nome da pasta → authType vindo na árvore
}

// e2eGlobals são as globais da pessoa: o endereço dos servidores de teste e
// as variáveis de menor precedência.
func e2eGlobals(targetURL, digestURL, tokenURL string) []shared.KeyValue {
	return []shared.KeyValue{
		{Key: "escopo", Value: "global", Enabled: true},
		{Key: "cg", Value: "global", Enabled: true},
		{Key: "soGlobal", Value: "global", Enabled: true},
		{Key: "hostAlvo", Value: strings.TrimPrefix(targetURL, "http://"), Enabled: true},
		{Key: "digestUrl", Value: digestURL, Enabled: true},
		{Key: "urlToken", Value: tokenURL + "/token", Enabled: true},
		{Key: "segredoCliente", Value: e2eSegredoCliente, Enabled: true, Secret: true},
	}
}

// montarE2E sobe a API e os três servidores de mentira, grava as globais,
// importa a coleção e o ambiente do Postman pelas rotas e guarda o id de cada
// nó pelo nome. De passagem confere a importação: sem avisos, confiável, e com
// a árvore trazendo só o tipo da auth de cada pasta.
func montarE2E(t *testing.T) *e2eSetup {
	t.Helper()
	m := &e2eSetup{
		api: newE2EAPI(t), alvo: newE2ETarget(t), digest: newE2EDigestServer(t, "dig-e2e", e2eSenhaDigest),
		provedor: newE2EProvider(t), ids: map[string]string{}, pastas: map[string]string{},
	}
	a := m.api
	a.pedirJSON(http.MethodPut, "/api/globals", map[string]any{
		"variables": e2eGlobals(m.alvo.URL, m.digest.URL, m.provedor.URL),
	}, http.StatusOK, nil)

	fileBytes, err := os.ReadFile(e2eColecaoPostman)
	if err != nil {
		t.Fatal(err)
	}
	status, raw, _ := a.chamar(http.MethodPost, "/api/collections/import?arquivo=e2e.postman_collection.json", fileBytes, nil)
	if status != http.StatusCreated {
		t.Fatalf("importar = %d: %s", status, raw)
	}
	var imp dto.ImportResult
	if err := json.Unmarshal(raw, &imp); err != nil {
		t.Fatal(err)
	}
	if imp.Source != "postman" || imp.Requests != 14 || imp.Folders != 7 {
		t.Fatalf("importação = %s, %d pastas, %d requisições (avisos %v)", imp.Source, imp.Folders, imp.Requests, imp.Warnings)
	}
	if len(imp.Warnings) != 0 {
		t.Errorf("a coleção usa só o que o Resqui suporta, e veio com avisos: %v", imp.Warnings)
	}
	if !imp.Collection.Trusted() {
		t.Fatalf("a coleção importada pela pessoa nasce confiável: origin %q", imp.Collection.Origin)
	}
	m.colecao = imp.Collection.ID

	status, raw, _ = a.chamar(http.MethodPost, "/api/collections/"+m.colecao+"/environments/import", []byte(e2eAmbientePostman), nil)
	if status != http.StatusCreated {
		t.Fatalf("importar ambiente = %d: %s", status, raw)
	}
	var envImp dto.EnvironmentImport
	if err := json.Unmarshal(raw, &envImp); err != nil {
		t.Fatal(err)
	}
	m.ambiente = envImp.Environment.ID

	var tree []*collection.TreeNode
	rawTree := a.pedirJSON(http.MethodGet, "/api/collections/"+m.colecao+"/tree", nil, http.StatusOK, &tree)
	var walk func([]*collection.TreeNode)
	walk = func(nodes []*collection.TreeNode) {
		for _, n := range nodes {
			m.ids[n.Name] = n.ID
			if n.Type == "folder" {
				m.pastas[n.Name] = n.AuthType
			}
			walk(n.Children)
		}
	}
	walk(tree)
	// A árvore traz o tipo de auth de cada pasta, e só o tipo.
	want := map[string]string{
		"Basicos": "inherit", "Exemplos": "inherit", "Autenticacao": "inherit",
		"Basic": "basic", "ApiKey": "apikey", "Digest": "digest", "OAuth2": "oauth2",
	}
	for name, authType := range want {
		if m.pastas[name] != authType {
			t.Errorf("árvore: pasta %q com authType %q, quer %q", name, m.pastas[name], authType)
		}
	}
	for _, s := range []string{e2eSenhaBasic, e2eSenhaDigest, "cliente-e2e", "{{chaveApi}}", "{{segredoCliente}}"} {
		if strings.Contains(string(rawTree), s) {
			t.Errorf("a árvore carrega parâmetro de auth: %q", s)
		}
	}
	return m
}

// executar roda uma requisição salva pelo Enviar, com o ambiente.
func (m *e2eSetup) executar(t *testing.T, name string) *execution.Response {
	t.Helper()
	id := m.ids[name]
	if id == "" {
		t.Fatalf("requisição %q não está na árvore", name)
	}
	var resp execution.Response
	m.api.pedirJSON(http.MethodPost, "/api/requests/"+id+"/run", map[string]any{"environmentId": m.ambiente}, http.StatusOK, &resp)
	return &resp
}

// allTestsPassed exige que os testes nomeados estejam no relato, aprovados, e
// que nenhum outro tenha reprovado.
func allTestsPassed(t *testing.T, name string, resp *execution.Response, names ...string) {
	t.Helper()
	if resp.Script != nil && (resp.Script.PreRequestError != "" || resp.Script.TestError != "") {
		t.Errorf("%s: erro de script: pré %q, teste %q", name, resp.Script.PreRequestError, resp.Script.TestError)
	}
	seen := map[string]bool{}
	for _, r := range resp.Tests {
		seen[r.Name] = true
		if !r.Passed && !r.Skipped {
			t.Errorf("%s: teste %q reprovado: %s", name, r.Name, r.Error)
		}
	}
	for _, n := range names {
		if !seen[n] {
			t.Errorf("%s: o teste %q não está no relato (%d testes)", name, n, len(resp.Tests))
		}
	}
}

// padraoUUID é a forma de um UUID, que é o que a variável dinâmica $guid gera.
var padraoUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// TestE2EPostmanRunEachRequest: cada requisição da coleção pelo Enviar,
// conferindo o que o servidor de destino recebeu, os testes, as variáveis
// gravadas e o histórico.
func TestE2EPostmanRunEachRequest(t *testing.T) {
	m := montarE2E(t)
	a := m.api

	// OAuth 2.0 pelas rotas da tela: sem token, obter, e o token fica
	// guardado sem voltar em resposta nenhuma.
	var folder collection.Folder
	a.pedirJSON(http.MethodGet, "/api/folders/"+m.ids["OAuth2"], nil, http.StatusOK, &folder)
	tokenBody := map[string]any{"auth": folder.Auth, "collectionId": m.colecao, "environmentId": m.ambiente}
	var state dto.TokenState
	a.pedirJSON(http.MethodPost, "/api/oauth2/token/status", tokenBody, http.StatusOK, &state)
	if state.Cached || state.Interactive || state.Grant != "client_credentials" {
		t.Fatalf("estado antes de obter = %+v", state)
	}
	rawToken := a.pedirJSON(http.MethodPost, "/api/oauth2/token", tokenBody, http.StatusOK, nil)
	a.pedirJSON(http.MethodPost, "/api/oauth2/token/status", tokenBody, http.StatusOK, &state)
	if !state.Cached || state.Token == nil || state.Token.Scope != "leitura" {
		t.Fatalf("estado depois de obter = %+v", state)
	}
	if strings.Contains(string(rawToken), e2eTokenOAuth) {
		t.Fatalf("POST /api/oauth2/token devolveu o valor do token: %s", rawToken)
	}
	if n := m.provedor.pedidos.Load(); n != 1 {
		t.Fatalf("o provedor recebeu %d pedidos de token, quer 1", n)
	}

	// Escopos: precedência ambiente > coleção > globais, aninhada resolvida
	// no escopo mais estreito, local da pasta, dinâmicas, header desligado.
	resp := m.executar(t, "Escopos")
	allTestsPassed(t, "Escopos", resp, "escopos: o enviado é o que o script vê", "escopos: dinâmicas geram valor",
		"coleção: sem erro de servidor", "pasta: legado Escopos")
	reqRec := m.alvo.ultimo(t, "/v1/escopos")
	if reqRec.RawQuery != "escopo=ambiente&g=global&cg=colecao&c=c&a=a&aninhada=n-ambiente&p=sim" {
		t.Errorf("query enviada = %q", reqRec.RawQuery)
	}
	if got := reqRec.Headers["Authorization"]; !slices.Equal(got, []string{"Bearer " + e2eTokenColecao}) {
		t.Errorf("Authorization herdado da coleção = %q", got)
	}
	if got := reqRec.Headers["X-Pre-Colecao"]; !slices.Equal(got, []string{"c"}) {
		t.Errorf("header do pré-script da coleção = %q", got)
	}
	if g := reqRec.Headers["X-Guid"]; len(g) != 1 || !padraoUUID.MatchString(g[0]) {
		t.Errorf("$guid = %q", g)
	}
	if _, ok := reqRec.Headers["X-Desligado"]; ok {
		t.Error("header desligado foi enviado")
	}
	if got := reqRec.Headers["Accept"]; !slices.Equal(got, []string{"*/*"}) {
		t.Errorf("Accept padrão = %q", got)
	}
	if ua := reqRec.Headers["User-Agent"]; len(ua) != 1 || !strings.HasPrefix(ua[0], "resqui") {
		t.Errorf("User-Agent = %q", ua)
	}

	resp = m.executar(t, "Local vence")
	allTestsPassed(t, "Local vence", resp, "local vence os outros escopos")
	if q := m.alvo.ultimo(t, "/local").RawQuery; q != "escopo=local&aninhada=n-local" {
		t.Errorf("local: query = %q", q)
	}

	// Variável de caminho e GraphQL: o corpo é o JSON {query, variables}
	// com as variáveis da operação interpretadas depois da expansão.
	resp = m.executar(t, "Caminho e GraphQL")
	allTestsPassed(t, "Caminho e GraphQL", resp, "graphql: variáveis interpretadas", "caminho: variável trocada")
	reqRec = m.alvo.ultimo(t, "/users/a-42/gql")
	var gql map[string]any
	if err := json.Unmarshal([]byte(reqRec.Body), &gql); err != nil {
		t.Fatalf("corpo GraphQL não é JSON: %q", reqRec.Body)
	}
	if gql["query"] != "query Usuario($id: Int) { usuario(id: $id) { nome } }" || fmt.Sprint(gql["variables"]) != "map[id:7]" {
		t.Errorf("corpo GraphQL = %s", reqRec.Body)
	}
	if ct := reqRec.Headers["Content-Type"]; len(ct) != 1 || !strings.HasPrefix(ct[0], "application/json") {
		t.Errorf("Content-Type do GraphQL = %q", ct)
	}

	// JSON com comentário: os comentários saem, a "//" dentro da string fica.
	resp = m.executar(t, "JSON com comentario")
	allTestsPassed(t, "JSON com comentario", resp, "json: comentários removidos")
	reqRec = m.alvo.ultimo(t, "/json")
	if strings.Contains(reqRec.Body, "comentário") || strings.Contains(reqRec.Body, "/*") || !strings.Contains(reqRec.Body, `"http://exemplo//caminho"`) {
		t.Errorf("corpo JSON enviado = %q", reqRec.Body)
	}
	if ct := reqRec.Headers["Content-Type"]; len(ct) != 1 || !strings.HasPrefix(ct[0], "application/json") {
		t.Errorf("Content-Type do raw json = %q", ct)
	}

	// pm.sendRequest no pré-script e pm.cookies no teste.
	auxBefore := m.alvo.quantos("/aux")
	resp = m.executar(t, "sendRequest e cookies")
	allTestsPassed(t, "sendRequest e cookies", resp, "sendRequest: valor chegou ao envio", "cookies: o servidor mandou sid")
	if m.alvo.quantos("/aux") != auxBefore+1 {
		t.Error("o pm.sendRequest não chegou ao alvo")
	}
	if aux := m.alvo.ultimo(t, "/aux").Headers["Authorization"]; len(aux) != 0 {
		t.Errorf("pm.sendRequest levou a auth herdada: %q", aux)
	}

	// skipRequest: nada sai pela rede, e a resposta diz que foi pulada.
	resp = m.executar(t, "Pulada")
	if resp.Script == nil || !resp.Script.Skipped || m.alvo.quantos("/nunca") != 0 {
		t.Errorf("Pulada: script %+v, chegou %d vez(es)", resp.Script, m.alvo.quantos("/nunca"))
	}

	resp = m.executar(t, "Com exemplos")
	allTestsPassed(t, "Com exemplos", resp, "exemplos: status 200")

	// Auth herdada de cada pasta, e da coleção pela pasta sem auth própria.
	m.executar(t, "basic herdado")
	if got := m.alvo.ultimo(t, "/auth/basic").Headers["Authorization"]; !slices.Equal(got,
		[]string{"Basic " + base64.StdEncoding.EncodeToString([]byte("ana:"+e2eSenhaBasic))}) {
		t.Errorf("basic herdado = %q", got)
	}
	m.executar(t, "apikey herdado")
	reqRec = m.alvo.ultimo(t, "/auth/apikey")
	if !slices.Equal(reqRec.Headers["X-Api-Key"], []string{e2eChaveAPI}) || len(reqRec.Headers["Authorization"]) != 0 {
		t.Errorf("apikey herdado: X-Api-Key %q, Authorization %q", reqRec.Headers["X-Api-Key"], reqRec.Headers["Authorization"])
	}
	m.executar(t, "apikey query propria")
	if q := m.alvo.ultimo(t, "/auth/apikey-query").RawQuery; q != "x=1&api_key="+e2eChaveAPI {
		t.Errorf("apikey na query = %q", q)
	}
	resp = m.executar(t, "digest herdado")
	if resp.Status != http.StatusOK || resp.Body != "digest aceito" || m.digest.aceitos.Load() != 1 || m.digest.desafios.Load() != 1 {
		t.Errorf("digest: status %d corpo %q, aceitos %d, desafios %d", resp.Status, resp.Body, m.digest.aceitos.Load(), m.digest.desafios.Load())
	}
	m.executar(t, "oauth2 herdado")
	if got := m.alvo.ultimo(t, "/auth/oauth2").Headers["Authorization"]; !slices.Equal(got, []string{"Bearer " + e2eTokenOAuth}) {
		t.Errorf("oauth2 herdado = %q", got)
	}
	if n := m.provedor.pedidos.Load(); n != 1 {
		t.Errorf("o envio devia reaproveitar o token obtido pela tela; o provedor recebeu %d pedidos", n)
	}
	m.executar(t, "colecao herdada")
	if got := m.alvo.ultimo(t, "/auth/bearer").Headers["Authorization"]; !slices.Equal(got, []string{"Bearer " + e2eTokenColecao}) {
		t.Errorf("bearer da coleção = %q", got)
	}
	m.executar(t, "sem auth")
	if got := m.alvo.ultimo(t, "/auth/nenhuma").Headers["Authorization"]; len(got) != 0 {
		t.Errorf("noauth mandou Authorization %q", got)
	}

	// O que os scripts de Escopos gravaram, cada um no seu escopo.
	var env environment.Environment
	a.pedirJSON(http.MethodGet, "/api/environments/"+m.ambiente, nil, http.StatusOK, &env)
	var globals environment.Globals
	a.pedirJSON(http.MethodGet, "/api/globals", nil, http.StatusOK, &globals)
	var col collection.Collection
	a.pedirJSON(http.MethodGet, "/api/collections/"+m.colecao, nil, http.StatusOK, &col)
	if v := valuesOf(env.Variables)["salvoAmbiente"]; v != "/v1/escopos" {
		t.Errorf("pm.environment.set gravou %q", v)
	}
	if v := valuesOf(globals.Variables)["salvoGlobal"]; v != "g-ambiente" {
		t.Errorf("pm.globals.set gravou %q", v)
	}
	if v := valuesOf(col.Variables)["salvoColecao"]; v != "c-ambiente" {
		t.Errorf("pm.collectionVariables.set gravou %q", v)
	}
	// A marca de segredo do ambiente importado e da coleção sobrevive.
	for _, kv := range env.Variables {
		if kv.Key == "chaveApi" && !kv.Secret {
			t.Error("a marca de segredo do ambiente importado se perdeu")
		}
	}
	for _, kv := range col.Variables {
		if kv.Key == "segredoColecao" && !kv.Secret {
			t.Error("a variável secret da coleção do Postman não ficou marcada")
		}
	}
	for _, kv := range globals.Variables {
		if kv.Key == "segredoCliente" && !kv.Secret {
			t.Error("a gravação de variável por script tirou a marca de segredo de outra global")
		}
	}

	// Histórico: as treze execuções que saíram (a pulada não sai), com o
	// pm.sendRequest de fora, como execução própria do script.
	var history []*execution.HistoryEntry
	a.pedirJSON(http.MethodGet, "/api/history?limit=100", nil, http.StatusOK, &history)
	counts := map[string]int{}
	for _, h := range history {
		counts[h.Name]++
	}
	for _, n := range []string{"Escopos", "Local vence", "Caminho e GraphQL", "JSON com comentario", "sendRequest e cookies",
		"Com exemplos", "basic herdado", "apikey herdado", "apikey query propria", "digest herdado", "oauth2 herdado",
		"colecao herdada", "sem auth"} {
		if counts[n] != 1 {
			t.Errorf("histórico: %q aparece %d vez(es)", n, counts[n])
		}
	}

	// O token OAuth 2.0 obtido não aparece em GET nenhum da coleção nem nas
	// exportações; e nenhum segredo chegou ao log.
	for _, route := range []string{
		"/api/collections/" + m.colecao, "/api/collections/" + m.colecao + "/tree",
		"/api/folders/" + m.ids["OAuth2"], "/api/requests/" + m.ids["oauth2 herdado"],
		"/api/collections/" + m.colecao + "/environments", "/api/globals",
		"/api/collections/" + m.colecao + "/export", "/api/collections/" + m.colecao + "/export?format=postman",
		"/api/environments/" + m.ambiente + "/export", "/api/globals/export",
	} {
		status, raw, hdr := a.chamar(http.MethodGet, route, nil, nil)
		if status != http.StatusOK {
			t.Errorf("GET %s = %d", route, status)
		}
		if strings.Contains(string(raw), e2eTokenOAuth) || strings.Contains(fmt.Sprint(hdr), e2eTokenOAuth) {
			t.Errorf("GET %s trouxe o token OAuth 2.0", route)
		}
	}
	a.semSegredoNoLog(e2eSegredos...)
}

// TestE2EPostmanGeneratedCodeMatchesRun gera o código curl de duas
// requisições (uma com OAuth 2.0 guardado) e roda o comando de verdade contra
// o alvo: o que chega tem de ser o que o Enviar mandou.
func TestE2EPostmanGeneratedCodeMatchesRun(t *testing.T) {
	shell, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash não está disponível")
	}
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl não está disponível")
	}
	m := montarE2E(t)
	a := m.api
	var folder collection.Folder
	a.pedirJSON(http.MethodGet, "/api/folders/"+m.ids["OAuth2"], nil, http.StatusOK, &folder)
	a.pedirJSON(http.MethodPost, "/api/oauth2/token", map[string]any{"auth": folder.Auth, "collectionId": m.colecao, "environmentId": m.ambiente}, http.StatusOK, nil)

	cases := []struct{ name, path string }{
		{"JSON com comentario", "/json"},
		{"Caminho e GraphQL", "/users/a-42/gql"},
		{"apikey query propria", "/auth/apikey-query"},
		{"oauth2 herdado", "/auth/oauth2"},
		{"basic herdado", "/auth/basic"},
	}
	for _, tc := range cases {
		m.executar(t, tc.name)
		sent := m.alvo.ultimo(t, tc.path)

		var generated dto.CodegenResult
		a.pedirJSON(http.MethodPost, "/api/codegen", map[string]any{
			"target": "curl", "requestId": m.ids[tc.name], "environmentId": m.ambiente,
		}, http.StatusOK, &generated)
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		cmd := exec.CommandContext(ctx, shell, "-c", generated.Code)
		// Sem proxy nem configuração do usuário: só o curl e o alvo local.
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "NO_PROXY=*"}
		output, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			t.Errorf("%s: o código gerado não rodou: %v\n%s\n%s", tc.name, err, generated.Code, output)
			continue
		}
		fromCurl := m.alvo.ultimo(t, tc.path)
		if fromCurl.Method != sent.Method || fromCurl.RawQuery != sent.RawQuery || fromCurl.Body != sent.Body {
			t.Errorf("%s: curl mandou %s ?%s %q; o Enviar, %s ?%s %q", tc.name,
				fromCurl.Method, fromCurl.RawQuery, fromCurl.Body, sent.Method, sent.RawQuery, sent.Body)
		}
		for _, hdr := range []string{"Authorization", "Content-Type", "X-Api-Key"} {
			if !slices.Equal(fromCurl.Headers[hdr], sent.Headers[hdr]) {
				t.Errorf("%s: %s pelo curl %q, pelo Enviar %q", tc.name, hdr, fromCurl.Headers[hdr], sent.Headers[hdr])
			}
		}
	}
	a.semSegredoNoLog(e2eSegredos...)
}

// e2eSnapshot é o retrato comparável de uma coleção, lido pela API e sem ids:
// uma linha para a coleção e uma para cada pasta e cada requisição, na ordem
// da árvore.
func e2eSnapshot(t *testing.T, a *apiE2E, colID string) []string {
	t.Helper()
	var col collection.Collection
	a.pedirJSON(http.MethodGet, "/api/collections/"+colID, nil, http.StatusOK, &col)
	vars := []string{}
	for _, v := range col.Variables {
		vars = append(vars, fmt.Sprintf("%s=%s secret=%v on=%v", v.Key, v.Value, v.Secret, v.Enabled))
	}
	lines := []string{fmt.Sprintf("coleção %q auth=%s %v scripts=%q vars=%v", col.Name, col.Auth.Type, e2eAuthParams(col.Auth), col.Scripts, vars)}
	var tree []*collection.TreeNode
	a.pedirJSON(http.MethodGet, "/api/collections/"+colID+"/tree", nil, http.StatusOK, &tree)
	var walk func(prefix string, nodes []*collection.TreeNode)
	walk = func(prefix string, nodes []*collection.TreeNode) {
		for _, n := range nodes {
			path := prefix + "/" + n.Name
			if n.Type == "folder" {
				var f collection.Folder
				a.pedirJSON(http.MethodGet, "/api/folders/"+n.ID, nil, http.StatusOK, &f)
				lines = append(lines, fmt.Sprintf("pasta %s auth=%s %v scripts=%q headers=%v", path, f.Auth.Type, e2eAuthParams(f.Auth), f.Scripts, f.Headers))
				walk(path, n.Children)
				continue
			}
			var r collection.Request
			a.pedirJSON(http.MethodGet, "/api/requests/"+n.ID, nil, http.StatusOK, &r)
			examples := []string{}
			for _, e := range r.Examples {
				examples = append(examples, fmt.Sprintf("%s:%d:%q", e.Name, e.Status, e.Body))
			}
			headers := []string{}
			for _, h := range r.Headers {
				headers = append(headers, fmt.Sprintf("%s:%s:%v", h.Key, h.Value, h.Enabled))
			}
			pvars := []string{}
			for _, v := range r.PathVariables {
				pvars = append(pvars, v.Key+"="+v.Value)
			}
			lines = append(lines, fmt.Sprintf("req %s %s %s auth=%s %v body=%s|%q|%q|%q headers=%v path=%v scripts=%q exemplos=%v",
				path, r.Method, r.URL, r.Auth.Type, e2eAuthParams(r.Auth), r.Body.Mode, r.Body.Raw, r.Body.RawType,
				fmt.Sprint(r.Body.GraphQL), headers, pvars, r.Scripts, examples))
		}
	}
	walk("", tree)
	return lines
}

// e2eAuthParams lista os parâmetros de uma auth numa ordem estável.
func e2eAuthParams(au collection.Auth) []string {
	out := []string{}
	if au.Token != "" {
		out = append(out, "token="+au.Token)
	}
	if au.Username != "" || au.Password != "" {
		out = append(out, "user="+au.Username, "pass="+au.Password)
	}
	if au.Key != "" || au.APIValue != "" {
		out = append(out, "key="+au.Key, "value="+au.APIValue, "in="+au.In)
	}
	for k, v := range au.Params {
		out = append(out, k+"="+v)
	}
	slices.Sort(out)
	return out
}

// TestE2EPostmanExportAndReimport: a coleção sai no formato do Postman e
// volta igual — mesma árvore, mesmas auths, scripts, corpos, variáveis de
// caminho e exemplos. A única perda documentada que esta coleção exercita é o
// ambiente, que não viaja na Collection v2.1.
func TestE2EPostmanExportAndReimport(t *testing.T) {
	m := montarE2E(t)
	a := m.api
	before := e2eSnapshot(t, a, m.colecao)

	status, fileBytes, hdr := a.chamar(http.MethodGet, "/api/collections/"+m.colecao+"/export?format=postman", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("exportar = %d", status)
	}
	if !strings.HasPrefix(hdr.Get("Content-Disposition"), `attachment; filename="Auditoria de ponta a ponta.postman_collection.json"`) {
		t.Errorf("Content-Disposition = %q", hdr.Get("Content-Disposition"))
	}
	var warnings []map[string]any
	if err := json.Unmarshal([]byte(hdr.Get(handler.WarningsHeader)), &warnings); err != nil {
		t.Fatalf("header de avisos ilegível: %v", err)
	}
	status, raw, _ := a.chamar(http.MethodPost, "/api/collections/import", fileBytes, nil)
	if status != http.StatusCreated {
		t.Fatalf("reimportar = %d: %s", status, raw)
	}
	var imp dto.ImportResult
	if err := json.Unmarshal(raw, &imp); err != nil {
		t.Fatal(err)
	}
	after := e2eSnapshot(t, a, imp.Collection.ID)
	if len(before) != len(after) {
		t.Fatalf("a árvore mudou de tamanho: %d → %d linhas\nantes:\n%s\ndepois:\n%s", len(before), len(after),
			strings.Join(before, "\n"), strings.Join(after, "\n"))
	}
	for i := range before {
		if before[i] != after[i] {
			t.Errorf("diferença na ida e volta:\n antes: %s\ndepois: %s", before[i], after[i])
		}
	}
	if len(warnings) != 0 || len(imp.Warnings) != 0 {
		t.Logf("avisos da exportação %v; da reimportação %v", warnings, imp.Warnings)
	}
}

// e2eEvent é um evento da rodada lido do SSE.
type e2eEvent struct {
	Nome  string
	Cru   string
	Dados map[string]any
}

// runE2E chama a rodada e lê os eventos até o fim, ou até stop(e) dizer
// que basta — aí cancela a conexão, como o Parar da tela.
func runE2E(t *testing.T, a *apiE2E, colID string, body any, stop func(e2eEvent) bool) []e2eEvent {
	t.Helper()
	b, _ := json.Marshal(body)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, a.srv.URL+"/api/collections/"+colID+"/run", strings.NewReader(string(b)))
	req.Header.Set(middleware.TokenHeader, a.token)
	resp, err := a.srv.Client().Do(req)
	if err != nil {
		t.Fatalf("rodar: %v", err)
	}
	defer resp.Body.Close()
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("a rodada não abriu o fluxo: %d", resp.StatusCode)
	}
	var events []e2eEvent
	reader := bufio.NewReader(resp.Body)
	var current e2eEvent
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		line = strings.TrimRight(line, "\n")
		field, val, _ := strings.Cut(line, ": ")
		switch field {
		case "event":
			current.Nome = val
		case "data":
			current.Cru = val
			if err := json.Unmarshal([]byte(val), &current.Dados); err != nil {
				t.Fatalf("evento ilegível: %v", err)
			}
		case "":
			events = append(events, current)
			if stop != nil && stop(current) {
				cancel()
				return events
			}
			current = e2eEvent{}
		}
	}
	return events
}

// keysOf devolve as chaves de um objeto JSON, ordenadas.
func keysOf(v any) []string {
	m, _ := v.(map[string]any)
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// TestE2EPostmanSSERun roda a coleção com CSV (setNextRequest(null) na
// segunda iteração), confere os eventos SSE e o resumo, e testa cancelamento.
func TestE2EPostmanSSERun(t *testing.T) {
	m := montarE2E(t)
	a := m.api
	events := runE2E(t, a, m.colecao, map[string]any{
		"environmentId": m.ambiente,
		"data":          map[string]string{"format": "csv", "content": "escopo,fim\ndados,nao\ndados,sim\n"},
	}, nil)
	if len(events) == 0 || events[0].Nome != "start" || events[len(events)-1].Nome != "done" {
		t.Fatalf("a rodada devia começar em start e acabar em done: %d eventos", len(events))
	}
	shapes := map[string][]string{
		"start":     {"collection", "iterations", "plan", "type"},
		"iteration": {"iteration", "iterations", "type"},
		"progress":  {"item", "iteration", "position", "type"},
	}
	byIteration := map[float64][]string{}
	for _, e := range events {
		if e.Dados["type"] != e.Nome {
			t.Fatalf("o type do JSON (%v) difere do nome do evento %q", e.Dados["type"], e.Nome)
		}
		if want, ok := shapes[e.Nome]; ok && !slices.Equal(keysOf(e.Dados), want) {
			t.Errorf("evento %s com campos %v, quer %v", e.Nome, keysOf(e.Dados), want)
		}
		switch e.Nome {
		case "start":
			if !slices.Equal(keysOf(e.Dados["collection"]), []string{"id", "name"}) || e.Dados["iterations"] != float64(2) {
				t.Errorf("start = %s", e.Cru)
			}
			plan, _ := e.Dados["plan"].([]any)
			if len(plan) != 14 || !slices.Equal(keysOf(plan[0]), []string{"id", "method", "name", "path"}) {
				t.Errorf("plano com %d itens: %s", len(plan), e.Cru)
			}
		case "request":
			resp := e.Dados["response"].(map[string]any)
			for _, k := range []string{"status", "statusText", "durationMs", "size", "method", "url"} {
				if _, ok := resp[k]; !ok {
					t.Errorf("request sem response.%s: %s", k, e.Cru)
				}
			}
			if _, ok := e.Dados["full"]; ok {
				t.Error("full veio sem saveResponses")
			}
			item := e.Dados["item"].(map[string]any)
			byIteration[e.Dados["iteration"].(float64)] = append(byIteration[e.Dados["iteration"].(float64)], item["name"].(string))
			// A linha de dados vence o ambiente na precedência. Só na
			// primeira iteração: o local que "Local vence" definiu atravessa
			// as iterações, como no Newman, e na segunda é ele que vale.
			if item["name"] == "Escopos" && e.Dados["iteration"] == float64(0) && !strings.Contains(resp["url"].(string), "escopo=dados&") {
				t.Errorf("Escopos na rodada: url %v", resp["url"])
			}
			for _, r := range e.Dados["tests"].([]any) {
				testRes := r.(map[string]any)
				if testRes["passed"] != true {
					t.Errorf("rodada: %s/%s reprovado: %v", item["name"], testRes["name"], testRes["error"])
				}
			}
		}
	}
	if len(byIteration[0]) != 14 || len(byIteration[1]) != 7 || byIteration[1][6] != "Com exemplos" {
		t.Errorf("itens por iteração: %v", byIteration)
	}

	done := events[len(events)-1].Dados
	summary := done["summary"].(map[string]any)
	counts := func(key string) (float64, float64) {
		c := summary[key].(map[string]any)
		return c["total"].(float64), c["failed"].(float64)
	}
	if it, _ := counts("iterations"); it != 2 {
		t.Errorf("iterations.total = %v", it)
	}
	// 21 itens, dois pulados (Pulada, em cada iteração), mais os dois
	// pm.sendRequest de "sendRequest e cookies": 21 requisições.
	if tot, fail := counts("requests"); tot != 21 || fail != 0 {
		t.Errorf("requests = %v/%v falhas", tot, fail)
	}
	if tot, fail := counts("assertions"); fail != 0 || tot == 0 {
		t.Errorf("assertions = %v/%v falhas", tot, fail)
	}
	if f, _ := summary["failures"].([]any); len(f) != 0 {
		t.Errorf("falhas: %v", f)
	}
	if done["aborted"] == true {
		t.Errorf("a rodada não devia ter abortado: %v", done)
	}
	// Sem persistVariables, nada do que os scripts mudaram foi gravado.
	var env environment.Environment
	a.pedirJSON(http.MethodGet, "/api/environments/"+m.ambiente, nil, http.StatusOK, &env)
	if _, ok := valuesOf(env.Variables)["salvoAmbiente"]; ok {
		t.Error("a rodada sem persistVariables gravou variável do ambiente")
	}
	// Cada requisição que saiu está no histórico.
	var history []*execution.HistoryEntry
	a.pedirJSON(http.MethodGet, "/api/history?limit=500", nil, http.StatusOK, &history)
	if len(history) != 19 {
		t.Errorf("histórico com %d entradas, quer 19 (21 itens menos as 2 puladas)", len(history))
	}

	// Cancelamento: uma rodada longa contra um endpoint lento, cortada com o
	// pedido a /lento em voo. Depois de cortada, nada mais chega ao alvo.
	col := a.pedirJSON(http.MethodPost, "/api/collections", map[string]any{"name": "Longa"}, http.StatusCreated, nil)
	var c struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(col, &c)
	a.pedirJSON(http.MethodPost, "/api/collections/"+c.ID+"/requests", map[string]any{
		"name": "rapida", "method": "GET", "url": m.alvo.URL + "/rapida",
	}, http.StatusCreated, nil)
	a.pedirJSON(http.MethodPost, "/api/collections/"+c.ID+"/requests", map[string]any{
		"name": "lenta", "method": "GET", "url": m.alvo.URL + "/lento",
		"scripts": map[string]any{"test": "pm.test('nunca', () => {})"},
	}, http.StatusCreated, nil)
	seen := 0
	start := time.Now()
	runE2E(t, a, c.ID, map[string]any{"iterations": 1000}, func(e e2eEvent) bool {
		if e.Nome == "progress" {
			seen++
		}
		if seen < 2 {
			return false
		}
		// A "lenta" vai sair: espera ela chegar ao alvo e ficar presa.
		for m.alvo.lentos.Load() == 0 && time.Since(start) < 5*time.Second {
			time.Sleep(10 * time.Millisecond)
		}
		return true
	})
	if m.alvo.lentos.Load() != 1 {
		t.Fatalf("o pedido a /lento devia estar em voo ao cancelar")
	}
	canceledAt := time.Now()
	// O pedido em voo é cancelado junto: a conexão com o alvo fecha logo,
	// e não no fim do prazo de 30 s da requisição.
	deadline := time.Now().Add(3 * time.Second)
	for m.alvo.lentos.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	t.Logf("o pedido em voo fechou %v depois do cancelamento", time.Since(canceledAt).Round(time.Millisecond))
	if n := m.alvo.lentos.Load(); n != 0 {
		t.Errorf("depois de cancelar a rodada, %d pedido(s) a /lento continuam abertos", n)
	}
	time.Sleep(300 * time.Millisecond)
	stopped := m.alvo.chegadas.Load()
	time.Sleep(700 * time.Millisecond)
	if after := m.alvo.chegadas.Load(); after != stopped {
		t.Errorf("depois de cancelada, a rodada continuou mandando pedidos: %d → %d", stopped, after)
	}
	// E a vaga da rodada volta: a quinta rodada seguida não seria recusada.
	if n := len(a.servidor.rodadas); n != 0 {
		t.Errorf("a rodada cancelada ainda ocupa %d vaga(s)", n)
	}
	a.semSegredoNoLog(e2eSegredos...)
}
