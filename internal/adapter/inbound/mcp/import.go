package mcp

import (
	"context"
	"net/url"
	"path/filepath"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// A importação pelo agente.
//
// Uma coleção que o agente importa foi escrita por ele. Se ela pudesse rodar
// scripts e resolver as variáveis globais da pessoa, bastaria um arquivo com
// `pm.globals.toObject()` num teste — ou um {{token_global}} numa requisição
// para um servidor que ecoa o que recebe — para o agente ler o que nenhuma
// tool lhe mostra. Por isso a importação daqui pede à API que marque a
// coleção como criada pelo MCP (Collection.Origin = "mcp"), e a API desliga
// nela os scripts e as globais até a pessoa confiar nela pela interface.

// importPath monta a rota da importação com os dois sinais que o
// MCP manda: origem=mcp, para a API marcar a coleção, e o nome do arquivo —
// só o nome, sem a pasta —, para um OpenAPI sem título ganhar um nome e um
// erro de sintaxe dizer de qual arquivo é.
func importPath(file string) string {
	q := url.Values{}
	q.Set("origem", collection.OriginMCP)
	if name := filepath.Base(file); name != "." && name != string(filepath.Separator) {
		q.Set("arquivo", name)
	}
	return "/api/collections/import?" + q.Encode()
}

// importResponse é o corpo da resposta de POST /api/collections/import.
type importResponse struct {
	Collection *collection.Collection `json:"collection"`
	Source     string                 `json:"source"`
	Folders    int                    `json:"folders"`
	Requests   int                    `json:"requests"`
	Warnings   []string               `json:"warnings"`
	// WarningDetails são os mesmos avisos, com código e caminho do item; uma
	// instância anterior não os manda, e aí valem as frases.
	WarningDetails []struct {
		Code    string `json:"code"`
		Path    string `json:"path,omitempty"`
		Message string `json:"message"`
	} `json:"warningDetails"`
}

// warningView é um aviso da importação. O código é estável entre versões
// (`example.truncated`, `row.unnamed`) e serve para o agente agrupar; o
// caminho diz em que item da árvore aconteceu.
type warningView struct {
	Code    string `json:"code,omitempty"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}

func (r importResponse) warnings() []warningView {
	if len(r.WarningDetails) > 0 {
		out := make([]warningView, 0, len(r.WarningDetails))
		for _, w := range r.WarningDetails {
			out = append(out, warningView{Code: w.Code, Path: w.Path, Message: w.Message})
		}
		return out
	}
	out := make([]warningView, 0, len(r.Warnings))
	for _, w := range r.Warnings {
		out = append(out, warningView{Message: w})
	}
	return out
}

// errMissingOrigin explica por que a importação foi desfeita.
var errMissingOrigin = i18n.New("esta instância do Resqui não marcou a coleção como criada por um agente, " +
	"e nela scripts e variáveis globais rodariam sem a confirmação da pessoa; a importação foi desfeita. " +
	"Atualize o Resqui, ou importe o arquivo pela interface")

// checkOrigin garante que a coleção importada saiu marcada. Uma instância
// que ainda não conhece o parâmetro origem ignora-o e cria a coleção como se
// fosse da pessoa — confiável. Seguir em frente seria entregar ao agente o que
// a marca existe para impedir, então a coleção recém-criada é apagada: é a
// única coisa que esta tool apaga, e é o que ela mesma acabou de criar.
func (t *tools) checkOrigin(ctx context.Context, c *collection.Collection) error {
	if c == nil || c.ID == "" {
		return i18n.New("a API não devolveu a coleção importada")
	}
	if c.Origin == collection.OriginMCP {
		return nil
	}
	if err := t.cli.Delete(ctx, "/api/collections/"+seg(c.ID)); err != nil {
		return i18n.Errorf("%w (e não foi possível apagar a coleção %q: %w; apague-a pela interface)", errMissingOrigin, c.Name, err)
	}
	return errMissingOrigin
}
