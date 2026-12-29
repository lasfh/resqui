package transfer

import (
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/transfer"
)

// requestNode devolve um nó de requisição da árvore portátil.
func requestNode(name, key string) portable.Node {
	return portable.Node{Type: portable.TypeRequest, Name: name, Method: "GET", URL: "http://x/" + name, SourceKey: key}
}

// folderNode devolve um nó de pasta com os filhos dados.
func folderNode(name string, children ...portable.Node) portable.Node {
	return portable.Node{Type: portable.TypeFolder, Name: name, Children: children}
}

// formatTree escreve a árvore convertida numa linha por nó, com o recuo do
// nível: "pasta nome", "requisição nome ref=... chave=..." ou "vazio".
func formatTree(nodes []transfer.ImportNode, indent string) []string {
	var lines []string
	for _, node := range nodes {
		switch {
		case node.Folder != nil && node.Request != nil:
			lines = append(lines, indent+"pasta e requisição no mesmo nó")
		case node.Folder != nil:
			lines = append(lines, indent+"pasta "+node.Folder.Name)
		case node.Request != nil:
			lines = append(lines, indent+"requisição "+node.Request.Name+" ref="+node.Ref+" chave="+node.Request.SourceKey)
		default:
			lines = append(lines, indent+"vazio")
		}
		lines = append(lines, formatTree(node.Children, indent+"  ")...)
	}
	return lines
}

// A árvore portátil vira a que o repositório grava, na mesma ordem: a pasta
// leva os filhos, a requisição leva como Ref o caminho dela desde a raiz — é
// por ele que os passos de fluxo a alcançam — e a chave da operação continua
// na requisição (quem a apaga é a importação comum, e não esta conversão).
func TestBuildImportTree(t *testing.T) {
	items := []portable.Node{
		folderNode("Usuários",
			requestNode("Listar", "GET /usuarios"),
			folderNode("V2", requestNode("Buscar por id", "GET /v2/usuarios/{}")),
			requestNode("Criar", ""),
		),
		requestNode("Saúde", "GET /saude"),
		folderNode("Vazia"),
	}
	want := []string{
		"pasta Usuários",
		"  requisição Listar ref=Usuários/Listar chave=GET /usuarios",
		"  pasta V2",
		"    requisição Buscar por id ref=Usuários/V2/Buscar por id chave=GET /v2/usuarios/{}",
		"  requisição Criar ref=Usuários/Criar chave=",
		"requisição Saúde ref=Saúde chave=GET /saude",
		"pasta Vazia",
	}
	nodes := BuildImportTree(items, nil)
	if got := formatTree(nodes, ""); !slices.Equal(got, want) {
		t.Errorf("árvore =\n  %s\nquer\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	// A pasta sem filhos tem a lista de filhos vazia, e não nula: é a mesma
	// forma em todos os níveis.
	if empty := nodes[2]; empty.Children == nil || len(empty.Children) != 0 {
		t.Errorf("filhos da pasta vazia = %#v, quer a lista vazia", empty.Children)
	}
	// O conteúdo do nó é o da conversão do formato portátil.
	if req := nodes[1].Request; req.Method != "GET" || req.URL != "http://x/Saúde" {
		t.Errorf("requisição convertida = %+v", req)
	}

	// Sem item nenhum a lista vem vazia, e não nula.
	if empty := BuildImportTree(nil, nil); empty == nil || len(empty) != 0 {
		t.Errorf("árvore de nada = %#v, quer a lista vazia", empty)
	}
}

// Os nomes de cima entram no caminho: quem converte um nível de dentro diz
// de onde ele pende.
func TestBuildImportTreeWithParentNames(t *testing.T) {
	nodes := BuildImportTree([]portable.Node{requestNode("Buscar", "")}, []string{"Loja", "Pedidos"})
	if got := nodes[0].Ref; got != "Loja/Pedidos/Buscar" {
		t.Errorf("Ref = %q, quer Loja/Pedidos/Buscar", got)
	}
}

// Um tipo de nó que não é pasta nem requisição vira um nó vazio, no lugar
// dele: é o que faz o repositório recusar a importação inteira, em vez de o
// item sumir em silêncio.
func TestBuildImportTreeWithUnknownNodeType(t *testing.T) {
	nodes := BuildImportTree([]portable.Node{
		requestNode("antes", ""),
		{Type: "coisa-estranha", Name: "quebra", Children: []portable.Node{requestNode("dentro", "")}},
		requestNode("depois", ""),
	}, nil)
	want := []string{"requisição antes ref=antes chave=", "vazio", "requisição depois ref=depois chave="}
	if got := formatTree(nodes, ""); !slices.Equal(got, want) {
		t.Errorf("árvore = %q, quer %q", got, want)
	}
}

// O caminho de cada item é uma lista dele: os irmãos partem dos mesmos nomes
// de cima, e a conversão não escreve na lista de quem chamou — nem na folga
// dela, que é onde um append descuidado poria o nome do item.
func TestBuildImportTreeDoesNotMutateParentSlice(t *testing.T) {
	// Uma lista com folga, como a que sobra de um append anterior.
	names := make([]string, 1, 8)
	names[0] = "Raiz"
	nodes := BuildImportTree([]portable.Node{
		folderNode("A", requestNode("um", ""), requestNode("dois", "")),
		folderNode("B", requestNode("três", "")),
	}, names)
	want := []string{
		"pasta A",
		"  requisição um ref=Raiz/A/um chave=",
		"  requisição dois ref=Raiz/A/dois chave=",
		"pasta B",
		"  requisição três ref=Raiz/B/três chave=",
	}
	if got := formatTree(nodes, ""); !slices.Equal(got, want) {
		t.Errorf("árvore =\n  %s\nquer\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	if spare := names[:cap(names)]; len(names) != 1 || spare[0] != "Raiz" || slices.ContainsFunc(spare[1:], func(s string) bool { return s != "" }) {
		t.Errorf("a conversão escreveu na lista de quem chamou: %q", spare)
	}
}

// Do nome que vem de fora só o nome base conta: nada de caminho da máquina de
// quem importou, em nenhuma das duas barras, e nada que suba de diretório.
func TestBaseFilename(t *testing.T) {
	cases := map[string]string{
		"":                                "",
		"  ":                              "",
		"api.json":                        "api.json",
		"  api.json  ":                    "api.json",
		"colecao.postman_collection.json": "colecao.postman_collection.json",
		"api/pets.json":                   "pets.json",
		"/home/fulano/api/pets.yaml":      "pets.yaml",
		"../../etc/passwd":                "passwd",
		`C:\Users\fulano\api.json`:        "api.json",
		`C:\pastas\secretas/pets.openapi`: "pets.openapi",
		"pasta/":                          "pasta",
		`pasta\`:                          "pasta",
		".":                               "",
		"..":                              "",
		"../..":                           "",
		"/":                               "",
		`\`:                               "",
		"//":                              "",
		"./":                              "",
		".oculto":                         ".oculto",
		"nome com espaço.json":            "nome com espaço.json",
	}
	for input, want := range cases {
		if got := BaseFilename(input); got != want {
			t.Errorf("BaseFilename(%q) = %q, quer %q", input, got, want)
		}
	}
}
