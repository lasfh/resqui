package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/redact"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/variable"
)

// A ocultação por valor.
//
// Depois de uma execução, o texto que volta — nome de teste, mensagem de
// asserção, erro de script, erro de rede, URL enviada — foi montado com as
// variáveis já resolvidas, e às vezes por um script: `pm.test("token=" +
// pm.environment.get("token"))`. Ali não sobra {{referência}} nem nome de
// campo que denuncie o segredo. O que o MCP pode fazer, e faz, é conhecer os
// segredos antes — ele recebe tudo pela API — e procurá-los no texto.
//
// O conjunto é montado de quatro fontes: as variáveis marcadas como secretas
// ou de nome sensível (coleção, ambiente e globais); os parâmetros de
// credencial de toda auth da cadeia (coleção, pastas, requisição), já
// resolvidos; os headers, cookies e parâmetros de nome sensível dessa mesma
// cadeia, resolvidos; e o que a própria execução trouxe — os headers de
// credencial que foram enviados, os parâmetros sensíveis da URL enviada, os
// cookies que a resposta mandou guardar e os valores capturados por um fluxo.

// minSecret é o menor valor usado como padrão de busca (redact.MinSecret):
// abaixo disso, quem protege é a ocultação por nome.
const minSecret = redact.MinSecret

// cutMark e minCutPrefix são os da ocultação de um segredo cortado ao meio
// por uma reticência (ver redact.Redactor.Text).
const (
	cutMark      = redact.CutMark
	minCutPrefix = redact.MinCutPrefix
)

// redactor troca por ••• toda ocorrência dos valores que conhece: o
// redact.Redactor com a marca do MCP e o idioma do aviso de corte. O ponteiro
// nulo não conhece nenhum e devolve o texto como veio.
type redactor struct {
	// locale é o do servidor, para o aviso de corte de cleanSummary. Vazio
	// vale pt-BR.
	locale i18n.Locale
	r      *redact.Redactor
}

func newRedactor() *redactor { return &redactor{r: redact.New(redactedMark)} }

// add registra segredos e as formas em que eles costumam reaparecer
// (redact.Redactor.Add).
func (r *redactor) add(values ...string) { r.r.Add(values...) }

// jsonString é v como aparece dentro das aspas de uma string JSON, com
// ou sem o escape de <, > e & que o encoding/json do Go faz por padrão.
func jsonString(v string, escapeHTML bool) string { return redact.JSONString(v, escapeHTML) }

// redact aplica a troca.
func (r *redactor) redact(text string) string {
	if r == nil {
		return text
	}
	return r.r.Text(text)
}

// redactCut é redact para um texto que outro cortou no fim — o corpo
// que a execução leu só até o teto.
func (r *redactor) redactCut(text string) string {
	if r == nil {
		return text
	}
	return r.r.TextCut(text)
}

// cleanText é a passada completa sobre um texto livre que vai ao agente: os
// segredos conhecidos, as URLs que ele cita, os JWT e as credenciais depois de
// `Bearer` ou `Basic` (redact.Redactor.Clean).
func cleanText(text string, r *redactor) string {
	if r == nil {
		r = newRedactor()
	}
	return r.r.Clean(text)
}

// cleanError passa a mensagem de um erro da API pela mesma limpeza: a recusa
// de uma execução pode citar o que já foi resolvido — uma URL montada, o
// trecho de um corpo GraphQL depois da expansão —, e o erro da tool chega ao
// agente tanto quanto o resultado. O status da API continua legível por
// statusOf.
//
// A mensagem é traduzida para o idioma l ANTES da limpeza: a ocultação vale
// sobre o texto que de fato sai, e não pode depender do idioma — uma
// tradução que reordenasse a frase não pode trazer de volta o que a limpeza
// do português tiraria.
func cleanError(l i18n.Locale, err error, r *redactor) error {
	if err == nil {
		return nil
	}
	msg := cleanText(i18n.Localize(err, l), r)
	if st := statusOf(err); st != 0 {
		return &apiError{Status: st, Message: msg}
	}
	return errors.New(msg)
}

// cleanURL é a passada sobre uma URL inteira, já resolvida: os segredos
// conhecidos primeiro — o token no caminho só se reconhece pelo valor — e
// depois a regra de redactURL. Direto, e não pela busca de URLs de
// cleanText, porque uma URL com espaço ou aspas não casaria inteira.
func cleanURL(u string, r *redactor) string {
	return redactURL(r.redact(u))
}

// cleanSummary limpa e corta: nome de teste e mensagem de asserção são texto
// escrito por script, e um script pode escrever um megabyte num nome.
func cleanSummary(text string, r *redactor, limit int) string {
	text, _ = truncateIn(r.locale, cleanText(text, r), limit)
	return text
}

// varScopes são as variáveis em vigor, da menor precedência para a maior:
// globais, coleção, ambiente. Servem para resolver a credencial escrita como
// {{referência}} e saber o valor que de fato foi enviado.
type varScopes struct {
	globals, collection, environment []shared.KeyValue
}

// lookup resolve um nome como a execução resolve: o escopo mais estreito
// vence, só as linhas ligadas contam.
func (s varScopes) lookup() variable.Lookup {
	return func(name string) (string, bool) {
		for _, list := range [][]shared.KeyValue{s.environment, s.collection, s.globals} {
			for i := len(list) - 1; i >= 0; i-- {
				if kv := list[i]; kv.Enabled && kv.Key == name {
					return kv.Value, true
				}
			}
		}
		return "", false
	}
}

// secretCollector monta o redator a partir das entidades. Cada método recebe o que já
// foi lido; quem busca na API é executionSecrets. O que de cada entidade é
// segredo é a política de internal/domain/redact; daqui vem só a resolução das
// {{referências}} pelos escopos da execução.
type secretCollector struct {
	red    *redactor
	expand func(string) string
}

// newCollector começa uma coleta com as variáveis dos escopos já registradas.
// red nulo começa um redator novo; um existente acumula, para quem junta
// várias combinações de escopos num conjunto só.
func newCollector(s varScopes, red *redactor) *secretCollector {
	if red == nil {
		red = newRedactor()
	}
	lk := s.lookup()
	c := &secretCollector{red: red, expand: func(val string) string { return variable.Expand(val, lk) }}
	for _, list := range [][]shared.KeyValue{s.globals, s.collection, s.environment} {
		c.variables(list)
	}
	return c
}

// variables registra o valor das variáveis secretas ou de nome sensível.
func (c *secretCollector) variables(kvs []shared.KeyValue) { c.red.r.AddVariables(kvs, c.expand) }

// auth registra as credenciais de uma autenticação, como escritas e
// resolvidas.
func (c *secretCollector) auth(a collection.Auth) { c.red.r.AddAuth(a, c.expand) }

// lines registra os headers, cookies e parâmetros de nome sensível.
func (c *secretCollector) lines(kvs []shared.KeyValue) { c.red.r.AddLines(kvs, c.expand) }

// script registra o que um script tem de credencial escrita à mão.
func (c *secretCollector) script(s script.Scripts) { c.red.r.AddScripts(s) }

func (c *secretCollector) request(r *collection.Request) { c.red.r.AddRequest(r, c.expand) }

// response registra o que a execução revelou.
func (c *secretCollector) response(r *execution.Response) { c.red.r.AddResponse(r) }

// flowRun registra os valores capturados: o MCP nunca os mostra — só os nomes —,
// e o que um passo capturou de um login é a credencial dos passos seguintes.
func (c *secretCollector) flowRun(r *flow.FlowRun) { c.red.r.AddFlowRun(r) }

// maxSecretEntities limita quantas pastas e requisições uma tool lê para
// montar o conjunto de segredos. Uma coleção do tamanho disso é rara, e o
// que passar fica protegido só pelas outras defesas, em vez de a tool fazer
// milhares de chamadas antes de responder.
const maxSecretEntities = 500

// executionSecrets lê da API o que uma execução usa — coleção, ambiente,
// globais, a cadeia de pastas das requisições — e monta a coleta. É chamado
// ANTES de executar: se não for possível saber o que esconder, a requisição
// não sai, porque o efeito na API sob teste não se desfaz depois.
func (t *tools) executionSecrets(ctx context.Context, collectionID, environmentID string, reqs []*collection.Request) (*secretCollector, error) {
	var col collection.Collection
	if err := t.cli.Get(ctx, "/api/collections/"+seg(collectionID), &col); err != nil {
		return nil, i18n.Errorf("ler a coleção para saber o que ocultar: %w", err)
	}
	var sc varScopes
	sc.collection = col.Variables
	if environmentID != "" {
		var env environment.Environment
		if err := t.cli.Get(ctx, "/api/environments/"+seg(environmentID), &env); err != nil {
			return nil, i18n.Errorf("ler o ambiente: %w", err)
		}
		sc.environment = env.Variables
	}
	globals, err := t.readGlobals(ctx)
	if err != nil {
		return nil, err
	}
	sc.globals = globals

	c := newCollector(sc, nil)
	c.red.locale = t.locale
	t.addAPIToken(c.red)
	c.auth(col.Auth)
	c.lines(col.Headers)
	c.script(col.Scripts)

	folders := map[string]bool{}
	for _, r := range reqs {
		c.request(r)
		id := r.FolderID
		for level := 0; id != nil && *id != "" && !folders[*id] && level < 64 && len(folders) < maxSecretEntities; level++ {
			folders[*id] = true
			var f collection.Folder
			if err := t.cli.Get(ctx, "/api/folders/"+seg(*id), &f); err != nil {
				return nil, i18n.Errorf("ler a pasta para saber o que ocultar: %w", err)
			}
			c.auth(f.Auth)
			c.lines(f.Headers)
			c.script(f.Scripts)
			id = f.ParentID
		}
	}
	return c, nil
}

// addAPIToken registra no redator o token com que o MCP fala com a API. Ele é
// a chave de tudo — quem o tem fala direto com a API, sem a ocultação do MCP
// e sem a marca de cliente que impede confiar numa coleção —, e uma
// requisição do Resqui para o próprio Resqui o traz de volta: escutando em
// loopback, a página da interface o leva embutido. Uma coleção do agente
// apontada para a API o devolveria no corpo da resposta.
func (t *tools) addAPIToken(r *redactor) {
	if t.cli != nil {
		r.add(t.cli.token)
	}
}

// readGlobals busca as variáveis globais. Uma instância anterior às globais não
// tem a rota — responde 404, ou a página da interface no lugar do JSON —, e
// ali não há globais a proteger; qualquer outra falha é falha.
func (t *tools) readGlobals(ctx context.Context) ([]shared.KeyValue, error) {
	var g environment.Globals
	err := t.cli.Get(ctx, "/api/globals", &g)
	var syntaxErr *json.SyntaxError
	switch {
	case err == nil:
		return g.Variables, nil
	case statusOf(err) == http.StatusNotFound, errors.As(err, &syntaxErr):
		return nil, nil
	}
	return nil, i18n.Errorf("ler as variáveis globais: %w", err)
}

// generalSecrets monta o conjunto sem uma execução em vista — para o
// histórico, que mistura coleções: as variáveis e credenciais de todas as
// coleções e dos ambientes delas, e as globais. Pastas e requisições ficam de
// fora pelo custo; o histórico mostra só a URL, e nela a credencial de uma
// requisição costuma estar por nome (`?api_key=`) ou por variável.
func (t *tools) generalSecrets(ctx context.Context) (*redactor, error) {
	var collections []*collection.Collection
	if err := t.cli.Get(ctx, "/api/collections", &collections); err != nil {
		return nil, err
	}
	globals, err := t.readGlobals(ctx)
	if err != nil {
		return nil, err
	}
	red := newRedactor()
	red.locale = t.locale
	t.addAPIToken(red)
	newCollector(varScopes{globals: globals}, red)
	for i, col := range collections {
		if i >= maxSecretEntities {
			break
		}
		var envs []*environment.Environment
		if err := t.cli.Get(ctx, "/api/collections/"+seg(col.ID)+"/environments", &envs); err != nil {
			return nil, err
		}
		// Cada ambiente resolve as referências à sua maneira, então cada um
		// entra com a sua coleta; a da coleção sem ambiente também conta.
		combos := []varScopes{{globals: globals, collection: col.Variables}}
		for _, e := range envs {
			combos = append(combos, varScopes{globals: globals, collection: col.Variables, environment: e.Variables})
		}
		for _, sc := range combos {
			c := newCollector(sc, red)
			c.auth(col.Auth)
			c.lines(col.Headers)
			c.script(col.Scripts)
		}
	}
	return red, nil
}
