package script

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/dop251/goja/file"
	"github.com/dop251/goja/parser"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// O script do usuário roda embrulhado numa função assíncrona, que é o que dá a
// ele `await` e `return` no nível do topo — exatamente o embrulho do Postman.
// O prefixo NÃO tem quebra de linha: assim a linha 1 do usuário continua sendo
// a linha 1 do programa, e só a coluna da primeira linha precisa de correção.
const (
	scriptPrefix = "(async () => {"
	scriptSuffix = "\n})()"
)

// stackNameReplacer prepara o nome do script para servir de nome de arquivo no
// rastro de pilha. A posição de um erro é lida de volta do texto do rastro, no
// formato `nome:linha:coluna(pc)`, então o nome não pode trazer os mesmos
// sinais que separam os campos — nem quebras de linha.
var stackNameReplacer = strings.NewReplacer(":", "·", "(", "[", ")", "]", "\n", " ", "\r", " ")

// internalName é o nome com que o script é compilado. Além de trocar os
// sinais do rastro, não pode coincidir com o nome do bootstrap: a posição do
// erro é a do primeiro quadro com o nome do script, e um script chamado
// "resqui-bootstrap" apontaria uma linha nossa.
func internalName(name string) string {
	name = strings.TrimSpace(stackNameReplacer.Replace(name))
	if name == "" {
		return "script"
	}
	if name == bootstrapName {
		return "script · " + name
	}
	return name
}

// userPosition desfaz o deslocamento que o embrulho causou.
func userPosition(p file.Position) (line, col int) {
	if p.Line == 1 {
		return 1, max(p.Column-len(scriptPrefix), 1)
	}
	return p.Line, p.Column
}

// compileScript embrulha e compila o código do usuário. É o que Run e Check
// têm em comum: um script que Check aceita é um script que Run consegue
// começar a executar. locale é o da mensagem do limite de tamanho; a do
// parser é do goja, em inglês, como a do V8 no Postman.
func compileScript(name, code string, locale i18n.Locale) (*goja.Program, *ScriptError) {
	if len(code) > MaxCodeSize {
		return nil, &ScriptError{Kind: ErrSyntax, Name: "SyntaxError",
			Message: i18n.T(locale, "o script tem %d bytes; o limite é %d", len(code), MaxCodeSize)}
	}
	prog, err := compile(name, scriptPrefix+code+scriptSuffix)
	if err != nil {
		return nil, compileError(err)
	}
	return prog, nil
}

// compileError traduz a falha do parser ou do compilador.
func compileError(err error) *ScriptError {
	out := &ScriptError{Kind: ErrSyntax, Name: "SyntaxError", Message: err.Error()}
	var list parser.ErrorList
	var syntaxErr *goja.CompilerSyntaxError
	switch {
	case errors.As(err, &list) && len(list) > 0:
		// O parser devolve todos os erros que achou; o primeiro é a causa, os
		// outros costumam ser consequência dele.
		out.Message = list[0].Message
		if list[0].File != nil {
			out.Line, out.Column = userPosition(list[0].File.Position(list[0].Offset))
		}
	case errors.As(err, &syntaxErr):
		out.Message = syntaxErr.Message
		if syntaxErr.File != nil {
			out.Line, out.Column = userPosition(syntaxErr.File.Position(syntaxErr.Offset))
		}
	}
	return out
}

// runtimeError traduz o que o goja devolve quando o script é interrompido
// por uma exceção. name é o nome do script, para achar no rastro o primeiro
// quadro que é código do usuário — os de cima podem ser de biblioteca.
// locale é o das mensagens que o próprio sandbox escreve; a do erro lançado é
// do script, e fica como ele a escreveu.
func runtimeError(err error, name string, locale i18n.Locale) *ScriptError {
	var overflow *goja.StackOverflowError
	if errors.As(err, &overflow) {
		// Mesmo nome e mensagem do V8, que é o que o usuário já conhece.
		out := &ScriptError{Kind: ErrRuntime, Name: "RangeError", Message: "Maximum call stack size exceeded"}
		out.Line, out.Column = userFrame(overflow.Stack(), name)
		return out
	}
	var ex *goja.Exception
	if errors.As(err, &ex) {
		out := describeValue(ex.Value(), locale)
		out.Stack = fixStack(ex.String(), name)
		if line, col := userFrame(ex.Stack(), name); line > 0 {
			out.Line, out.Column = line, col
		}
		return out
	}
	return &ScriptError{Kind: ErrInternal, Name: "Error", Message: i18n.T(locale, "falha interna do sandbox")}
}

func userFrame(stack []goja.StackFrame, name string) (line, col int) {
	for i := range stack {
		if stack[i].SrcName() == name {
			return userPosition(stack[i].Position())
		}
	}
	return 0, 0
}

// stackPosPattern lê "nome:linha:coluna" do texto de Error.stack. É o único
// jeito de achar a posição quando o erro chegou como motivo de rejeição de uma
// promise: ali existe o objeto Error, mas não a exceção com os quadros.
var stackPosPattern = regexp.MustCompile(`^:(\d+):(\d+)\(\d+\)`)

// describeValue monta o erro a partir do valor JavaScript lançado, que pode
// ser um Error ou qualquer outra coisa (`throw 'texto'` é válido).
//
// As leituras passam por readProperty porque o valor é do script: um getter
// `message` que lança, ou um Proxy, não pode derrubar quem só quer descrever o
// erro.
func describeValue(v goja.Value, locale i18n.Locale) *ScriptError {
	out := &ScriptError{Kind: ErrRuntime, Name: "Error"}
	obj, isObj := v.(*goja.Object)
	if !isObj {
		if v != nil {
			out.Message = v.String()
		}
		return out
	}
	if n := readProperty(obj, "name"); n != nil && !goja.IsUndefined(n) && !goja.IsNull(n) {
		out.Name = safeString(n, locale)
	}
	if m := readProperty(obj, "message"); m != nil && !goja.IsUndefined(m) {
		out.Message = safeString(m, locale)
	} else {
		out.Message = safeString(obj, locale)
	}
	if s := readProperty(obj, "stack"); s != nil && goja.IsString(s) {
		out.Stack = s.String()
	}
	return out
}

// readProperty lê uma propriedade sem deixar escapar o que um getter do
// script lançar.
func readProperty(obj *goja.Object, name string) (v goja.Value) {
	defer func() {
		if recover() != nil {
			v = nil
		}
	}()
	return obj.Get(name)
}

// safeString converte para texto sem deixar escapar o que um toString do
// script lançar.
func safeString(v goja.Value, locale i18n.Locale) (s string) {
	defer func() {
		if recover() != nil {
			s = i18n.T(locale, "[valor que não pôde ser convertido em texto]")
		}
	}()
	return v.String()
}

// rejectionError traduz o motivo com que a função principal do script foi
// rejeitada — o caminho de todo `throw` não capturado, já que o corpo do
// script é uma função assíncrona.
func rejectionError(v goja.Value, name string, locale i18n.Locale) *ScriptError {
	out := describeValue(v, locale)
	defer func() { out.Stack = fixStack(out.Stack, name) }()
	marker := name + ":"
	for line := range strings.SplitSeq(out.Stack, "\n") {
		// O nome pode aparecer mais de uma vez na linha (uma função do script
		// com o mesmo texto no nome); vale a ocorrência seguida de posição.
		for rest := line; ; {
			i := strings.Index(rest, marker)
			if i < 0 {
				break
			}
			rest = rest[i+len(name):]
			if m := stackPosPattern.FindStringSubmatch(rest); m != nil {
				l, _ := strconv.Atoi(m[1])
				c, _ := strconv.Atoi(m[2])
				out.Line, out.Column = userPosition(file.Position{Line: l, Column: c})
				return out
			}
		}
	}
	return out
}

// fixStack desfaz, no texto do rastro de pilha, o deslocamento que o
// embrulho causa na coluna da linha 1 do script. Sem isso a posição que o
// usuário lê no rastro discordaria de Line e Column do mesmo erro.
func fixStack(stack, name string) string {
	marker := name + ":1:"
	if !strings.Contains(stack, marker) {
		return stack
	}
	var b strings.Builder
	for {
		i := strings.Index(stack, marker)
		if i < 0 {
			b.WriteString(stack)
			return b.String()
		}
		b.WriteString(stack[:i+len(marker)])
		stack = stack[i+len(marker):]
		end := 0
		for end < len(stack) && stack[end] >= '0' && stack[end] <= '9' {
			end++
		}
		if c, err := strconv.Atoi(stack[:end]); err == nil && end < len(stack) && stack[end] == '(' {
			_, c = userPosition(file.Position{Line: 1, Column: c})
			b.WriteString(strconv.Itoa(c))
			stack = stack[end:]
		}
	}
}
