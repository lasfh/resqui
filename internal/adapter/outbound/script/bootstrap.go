package script

import (
	"embed"
	"io/fs"
	"slices"
	"strings"
	"sync"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// O bootstrap — o lado JavaScript do sandbox — está dividido em arquivos por
// assunto, mas é UM programa: os arquivos são trechos de uma mesma função,
// concatenados na ordem dos nomes. Assim as classes de um arquivo enxergam as
// do anterior sem cerimônia de módulos, e o rastro de um erro interno aponta
// uma linha só.
//
//go:embed js/*.js
var bootstrapFS embed.FS

// compile transforma fonte em programa SEM mapas de fonte.
//
// O padrão do goja é perigoso para código que não é nosso: ao encontrar
// `//# sourceMappingURL=<caminho>` na última linha, o parser faz os.ReadFile
// desse caminho no host. Um script importado poderia apontar para /dev/zero e
// travar o processo, ou sondar que arquivos existem. goja.Compile não aceita
// opções de parser, então o caminho é Parse + CompileAST — e este é o ÚNICO
// lugar do pacote em que fonte vira programa.
func compile(name, source string) (*goja.Program, error) {
	ast, err := goja.Parse(name, source, parser.WithDisableSourceMaps)
	if err != nil {
		return nil, err
	}
	return goja.CompileAST(ast, false)
}

// bootstrapName aparece no rastro de pilha quando o erro passa por código
// nosso. Sem dois-pontos: a posição no script do usuário é lida do rastro pelo
// formato nome:linha:coluna.
const bootstrapName = "resqui-bootstrap"

// bootstrapSource junta os trechos de js/ na ordem dos nomes.
func bootstrapSource() (string, error) {
	entries, err := fs.ReadDir(bootstrapFS, "js")
	if err != nil {
		return "", i18n.Errorf("listar o bootstrap: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".js") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	var b strings.Builder
	for _, name := range names {
		src, err := bootstrapFS.ReadFile("js/" + name)
		if err != nil {
			return "", i18n.Errorf("ler o bootstrap %s: %w", name, err)
		}
		b.Write(src)
		// Um arquivo que não termina em quebra de linha colaria a sua última
		// linha na primeira do seguinte — e um comentário `//` engoliria código.
		if len(src) > 0 && src[len(src)-1] != '\n' {
			b.WriteByte('\n')
		}
	}
	return b.String(), nil
}

// bootstrapProgram compila o bootstrap uma vez por processo. Ele é nosso,
// mas passa pelo mesmo compile() dos scripts: um caminho só para virar
// programa.
var bootstrapProgram = sync.OnceValues(func() (*goja.Program, error) {
	source, err := bootstrapSource()
	if err != nil {
		return nil, err
	}
	prog, err := compile(bootstrapName, source)
	if err != nil {
		return nil, i18n.Errorf("compilar o bootstrap: %w", err)
	}
	return prog, nil
})
