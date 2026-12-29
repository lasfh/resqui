package transfer

import (
	"path"
	"slices"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/transfer"
)

// Funções compartilhadas entre a importação comum (portable.go) e a
// sincronização (internal/application/sync).

// BuildImportTree converte a árvore portátil para a forma gravada pelo
// repositório. Tipos inválidos viram nó vazio para abortar a importação.
func BuildImportTree(items []portable.Node, names []string) []transfer.ImportNode {
	out := make([]transfer.ImportNode, 0, len(items))
	for _, item := range items {
		pathParts := append(slices.Clip(names), item.Name)
		switch item.Type {
		case portable.TypeFolder:
			f := item.ToFolder()
			out = append(out, transfer.ImportNode{Folder: &f, Children: BuildImportTree(item.Children, pathParts)})
		case portable.TypeRequest:
			// O arquivo não carrega ids internos; o repositório dá um a cada exemplo.
			req := item.ToRequest()
			out = append(out, transfer.ImportNode{Request: &req, Ref: portable.JoinPath(pathParts...)})
		default:
			out = append(out, transfer.ImportNode{})
		}
	}
	return out
}

// BaseFilename reduz o nome de arquivo informado na query ao nome base: o
// caminho na máquina de quem importou não interessa ao servidor, e não deve
// parar em mensagem nenhuma.
func BaseFilename(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	if name == "" {
		return ""
	}
	base := path.Base(name)
	if base == "." || base == ".." || base == "/" {
		return ""
	}
	return base
}
