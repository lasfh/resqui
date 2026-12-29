package mockgen

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
)

// A saída do modelo é tratada como entrada não confiável: gera apenas um
// rascunho (nada é gravado) e o código só roda no sandbox após revisão.

// SyntaxChecker confere a sintaxe do código gerado sem rodá-lo. Quem
// implementa é o supervisor do sandbox (mockjs.Supervisor, pela interface de
// execução da API): o parser não roda no processo principal. O resultado vem
// na ordem de codes, nil onde não há erro.
type SyntaxChecker interface {
	CheckSyntax(ctx context.Context, codes []string) ([]*ai.MockSyntaxError, error)
}

const (
	// maxOutput é o maior texto de saída que se tenta ler. Com
	// DefaultMaxTokens a saída não chega perto; o teto vale para quem chamar
	// Validate com outra coisa. Ele vale ANTES das tolerâncias: um texto
	// acima dele não é varrido atrás de cerca, raciocínio ou objeto.
	maxOutput = 4 << 20
	// maxNotes é o tamanho das notas do modelo.
	maxNotes = 8 << 10
	// maxUnknownTargets é quantos alvos inventados viram um aviso cada;
	// o resto vira um aviso só, com a conta.
	maxUnknownTargets = 3
	// maxTrailingBraces é quantos '{' do texto depois do JSON são tentados
	// como começo de outro objeto. Cada tentativa pode ler a sobra inteira;
	// com o teto, uma sobra hostil cheia de chaves custa no máximo esse
	// tanto de leituras, e passar dele é tratado como ambíguo (recusa).
	maxTrailingBraces = 16
)

// modelOutput é o formato de OutputSchema.
type modelOutput struct {
	Mocks []struct {
		Target string `json:"target"`
		Name   string `json:"name"`
		Code   string `json:"code"`
	} `json:"mocks"`
	// State fica cru porque o modelo sem gramática escreve o estado como
	// objeto, e não como o texto que o esquema pede: com string aqui, a
	// saída inteira cairia por um campo (proposedState decide).
	State json.RawMessage `json:"state"`
	Notes string          `json:"notes"`
}

// errInvalidOutput é a saída que não é o JSON do esquema.
var errInvalidOutput = i18n.New("a resposta do modelo não é o JSON esperado")

// Validate valida a saída JSON do modelo para targets e devolve um rascunho
// (com avisos no idioma de ctx e Output limpo para o próximo turno). checker
// pode ser nil. Descarta entradas inválidas sem derrubar o restante; só retorna
// erro quando não há JSON válido.
func Validate(ctx context.Context, output string, targets []ai.MockGenerationTarget, checker SyntaxChecker) (ai.MockGenerationResult, error) {
	return validate(ctx, output, targets, nil, checker)
}

// Validate é o Validate do pacote para os alvos deste contexto, com o que
// ele sabe deles: o alvo de WebSocket (a linha transport: websocket) cujo
// código não chama ctx.websocket ganha um aviso — o cliente de WebSocket
// receberia uma resposta HTTP no lugar do aperto de mão. Nada é recusado a
// mais; é aviso, para a pessoa olhar antes de aceitar.
//
// No destino serviço a saída é a de serviceOutputSchema e a leitura é a de
// validateService; checker não é usado (não há conferência de sintaxe nos
// arquivos de um serviço: o erro de verdade aparece no console dele).
func (c Context) Validate(ctx context.Context, output string, checker SyntaxChecker) (ai.MockGenerationResult, error) {
	if c.service != nil {
		return validateService(ctx, output, c.service)
	}
	return validate(ctx, output, c.Targets, c.transports, checker)
}

// validate é Validate com o transporte de cada alvo de fluxo (id do alvo →
// transporte); nil quando não se sabe.
func validate(ctx context.Context, output string, targets []ai.MockGenerationTarget, transports map[string]string, checker SyntaxChecker) (ai.MockGenerationResult, error) {
	l := i18n.FromContext(ctx)
	if len(output) > maxOutput {
		return ai.MockGenerationResult{}, errInvalidOutput
	}
	w := &warnings{locale: l, list: []string{}}
	cleaned, ok := cleanOutput(output, w)
	if !ok {
		return ai.MockGenerationResult{}, errInvalidOutput
	}
	var parsed modelOutput
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return ai.MockGenerationResult{}, errInvalidOutput
	}
	res := ai.MockGenerationResult{Mocks: []ai.GeneratedMock{}, Output: cleaned}

	byID := map[string]ai.MockGenerationTarget{}
	// byCase acha o alvo escrito com outra caixa (t1 por T1): o enum do
	// esquema não garante a caixa nem na Anthropic, e um modelo local sem
	// gramática não tem enum nenhum. Os ids são T e dígitos, então não há
	// dois alvos que só a caixa separa.
	byCase := map[string]ai.MockGenerationTarget{}
	for _, t := range targets {
		byID[t.ID] = t
		byCase[strings.ToUpper(t.ID)] = t
	}
	done := map[string]bool{}
	// missingHandle são os alvos cujo código foi recusado por não definir
	// handle: já têm aviso próprio, e o "não escreveu" do fim seria repetido.
	missingHandle := map[string]bool{}
	unknown := 0
	for _, mk := range parsed.Mocks {
		tgt, known := byID[mk.Target]
		if !known {
			if a, ok := byCase[strings.ToUpper(mk.Target)]; ok {
				w.add("o modelo escreveu o alvo de %s %s como %s, com outra caixa, e ele foi lido assim mesmo", a.Method, a.Path, shortLine(mk.Target, 20))
				tgt, known = a, true
			}
		}
		switch {
		case !known:
			// Cada alvo inventado é um aviso, até um teto: uma saída com
			// centenas deles não pode virar uma tela de avisos.
			if unknown++; unknown <= maxUnknownTargets {
				w.add("o modelo devolveu um mock para um alvo que não existe (%s), e ele ficou de fora", shortLine(mk.Target, 20))
			}
			continue
		case done[tgt.ID]:
			w.add("o modelo devolveu mais de um mock para %s %s; ficou só o primeiro", tgt.Method, tgt.Path)
			continue
		case strings.TrimSpace(mk.Code) == "":
			// Código vazio é mock não escrito: no rascunho ele passaria na
			// conferência de sintaxe (programa vazio compila) e só falharia
			// ao rodar. Fica sem "feito", e o aviso do fim nomeia o alvo; um
			// mock de verdade para o mesmo alvo, mais adiante, ainda entra.
			continue
		case len(mk.Code) > mock.MaxMockCodeBytes:
			w.add("o código que o modelo escreveu para %s %s passa do limite de %d KiB e ficou de fora", tgt.Method, tgt.Path, mock.MaxMockCodeBytes>>10)
			continue
		case !utf8.ValidString(mk.Code):
			w.add("o código que o modelo escreveu para %s %s não é texto válido e ficou de fora", tgt.Method, tgt.Path)
			continue
		case lacksHandle(mk.Code):
			w.add("o código que o modelo escreveu para %s %s não define a função handle(req, ctx) e ficou de fora", tgt.Method, tgt.Path)
			missingHandle[tgt.ID] = true
			continue
		}
		done[tgt.ID] = true
		name := shortLine(mk.Name, ai.MaxGeneratedMockNameRunes)
		if name == "" {
			name = tgt.Method + " " + tgt.Path
		}
		if strings.ContainsFunc(mk.Code, isBidiControl) {
			// O código vai para a revisão da pessoa: um caractere que inverte
			// a direção do texto faz o editor mostrar uma coisa e o sandbox
			// rodar outra. Ele fica no código (pode estar numa string de
			// propósito), mas a pessoa é avisada.
			w.add("o código que o modelo escreveu para %s %s tem caracteres que invertem a direção do texto e podem esconder o que ele faz: confira com cuidado", tgt.Method, tgt.Path)
		}
		if transports[tgt.ID] == transportWebSocket && !callsWebSocket.MatchString(mk.Code) {
			w.add("o código que o modelo escreveu para %s %s não chama ctx.websocket(...): a rota é de WebSocket, e o cliente vai receber outra resposta", tgt.Method, tgt.Path)
		}
		warnMissingAPIs(w, tgt, mk.Code)
		res.Mocks = append(res.Mocks, ai.GeneratedMock{
			Target: tgt.ID, Method: tgt.Method, Path: tgt.Path, Name: name, Code: mk.Code, Replaces: tgt.MockID,
		})
	}
	// Na ordem dos alvos, que é a da tela.
	order := map[string]int{}
	for i, t := range targets {
		order[t.ID] = i
	}
	slices.SortStableFunc(res.Mocks, func(a, b ai.GeneratedMock) int { return order[a.Target] - order[b.Target] })
	if unknown > maxUnknownTargets {
		w.add("o modelo devolveu mais %d mocks para alvos que não existem, e eles ficaram de fora", unknown-maxUnknownTargets)
	}
	for _, t := range targets {
		if !done[t.ID] && !missingHandle[t.ID] {
			w.add("o modelo não escreveu o mock de %s %s", t.Method, t.Path)
		}
	}

	res.State = proposedState(parsed.State, w)
	res.Notes = cleanNotes(parsed.Notes)

	checkSyntax(ctx, &res, checker, w)
	res.Warnings = w.list
	return res, nil
}

// cleanOutput acha o JSON na saída do modelo e devolve o texto dele. Modelos
// sem saída estruturada (os locais, ou qualquer um sem esquema) embrulham o
// JSON: uma marca de ordem de bytes, o raciocínio entre <think> e </think>,
// uma cerca de Markdown, uma frase depois. Cada embrulho tirado vira um
// aviso, e a saída continua tão não confiável quanto antes: o que sai daqui
// passa pela mesma leitura, pelos mesmos tetos e pela mesma conferência.
//
// Só se tira o que é inequívoco, na ordem em que os modelos escrevem: o
// raciocínio só no COMEÇO, a cerca só quando ela envolve o texto inteiro, e
// o texto só DEPOIS do objeto — texto antes dele continua sendo recusa, e
// também a sobra que traz outro objeto (qual dos dois é a resposta?).
// Espaço nas pontas não tem aviso: o JSON já o admite.
func cleanOutput(text string, w *warnings) (string, bool) {
	text = strings.TrimSpace(text)
	if without, ok := strings.CutPrefix(text, "\uFEFF"); ok {
		// O encoding/json não aceita a marca, e ela não diz nada do conteúdo.
		w.add("a resposta do modelo começava com uma marca de ordem de bytes (BOM), que foi tirada")
		text = strings.TrimSpace(without)
	}
	if strings.HasPrefix(text, "<think>") {
		_, after, ok := strings.Cut(text, "</think>")
		if !ok {
			return "", false
		}
		w.add("a resposta do modelo começava com o raciocínio dele (<think>…</think>), que foi ignorado")
		text = strings.TrimSpace(after)
	}
	if strings.HasPrefix(text, "```") {
		inner, ok := insideFence(text)
		if !ok {
			return "", false
		}
		w.add("a resposta do modelo veio dentro de uma cerca de código (```), que foi tirada")
		text = strings.TrimSpace(inner)
	}
	if !strings.HasPrefix(text, "{") {
		return "", false
	}
	// O Decoder para no fim do primeiro valor (o molde é readShape), e
	// InputOffset diz onde: o que vem depois é a sobra.
	dec := json.NewDecoder(strings.NewReader(text))
	var obj json.RawMessage
	if err := dec.Decode(&obj); err != nil {
		return "", false
	}
	end := int(dec.InputOffset())
	if trailing := strings.TrimSpace(text[end:]); trailing != "" {
		if hasAnotherObject(trailing) {
			return "", false
		}
		w.add("a resposta do modelo tinha texto fora do JSON, que foi ignorado")
	}
	return text[:end], true
}

// insideFence devolve o miolo de um texto que é UMA cerca de Markdown: a
// primeira linha é ``` ou ```json, a última é ``` sozinha, e nenhuma linha
// do meio abre outra cerca. Duas cercas são duas respostas, ou uma resposta
// com um exemplo: não há como escolher, e o texto é recusado. Dentro de uma
// string JSON não cabe quebra de linha crua, então uma linha que começa com
// ``` no miolo nunca é parte do código de um mock.
func insideFence(text string) (string, bool) {
	first, rest, ok := strings.Cut(text, "\n")
	if !ok {
		return "", false
	}
	if lang := strings.TrimSpace(strings.TrimPrefix(first, "```")); lang != "" && !strings.EqualFold(lang, "json") {
		return "", false
	}
	inner, ok := strings.CutSuffix(rest, "```")
	if !ok {
		return "", false
	}
	inner = strings.TrimRight(inner, " \t\r")
	if inner != "" && !strings.HasSuffix(inner, "\n") {
		// A cerca de fechamento não está numa linha sozinha.
		return "", false
	}
	for line := range strings.Lines(inner) {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			return "", false
		}
	}
	return inner, true
}

// hasAnotherObject diz se a sobra depois do JSON pode ser outro objeto JSON.
// Tenta ler um objeto a partir de cada '{', até maxTrailingBraces deles; na
// dúvida (mais chaves que isso), diz que sim — recusar é o lado seguro.
func hasAnotherObject(trailing string) bool {
	for attempt := 0; ; attempt++ {
		i := strings.IndexByte(trailing, '{')
		if i < 0 {
			return false
		}
		if attempt == maxTrailingBraces {
			return true
		}
		var v json.RawMessage
		if json.NewDecoder(strings.NewReader(trailing[i:])).Decode(&v) == nil {
			return true
		}
		trailing = trailing[i+1:]
	}
}

// proposedState aceita o estado como texto JSON ou objeto literal (com aviso),
// validando ambos com mock.ValidateMockSeed.
func proposedState(raw json.RawMessage, w *warnings) string {
	var state string
	switch {
	case len(raw) == 0 || string(raw) == "null":
		return ""
	case raw[0] == '"':
		if json.Unmarshal(raw, &state) != nil {
			return ""
		}
		state = strings.TrimSpace(state)
		if state == "" {
			return ""
		}
	case raw[0] == '{':
		w.add("o modelo escreveu o estado inicial como objeto, e não como texto; ele foi lido assim mesmo")
		state = string(raw)
	}
	if state == "" || mock.ValidateMockSeed(state) != nil {
		w.add("o estado inicial que o modelo propôs não é o JSON de um objeto de até %d MiB e ficou de fora", mock.MaxMockSeedBytes>>20)
		return ""
	}
	return state
}

// lacksHandle diz, sem rodar nada, se o código com CERTEZA não define a
// função handle. O executor embrulha o código numa função e devolve
// `typeof handle` (mockjs, sufixoDoMock): para haver handle, o código
// declara o nome — escrito, ou com um escape \u no identificador — ou cria
// uma propriedade global com o nome montado em tempo de execução, o que
// pede uma chave calculada ('['), uma chamada ('(') ou um template com tag
// ('`'). Sem a palavra e sem nenhum desses caracteres, não há como; com
// qualquer um deles há dúvida, e o código segue para a conferência de
// sintaxe e para o "Testar", que dizem o resto. Assim nenhum código válido
// é recusado aqui, e o que cai é o que o modelo deixa no lugar do mock:
// "// TODO", "...", um objeto solto.
func lacksHandle(code string) bool {
	return !strings.Contains(code, "handle") && !strings.ContainsAny(code, "\\([`")
}

// Os grupos das formas que não existem no mock, pela forma certa que o aviso
// ensina.
const (
	apiGroupMessage = iota
	apiGroupClose
	apiGroupSend
	apiGroupSleep
)

// missingAPIs detecta APIs de outras bibliotecas em mocks de fluxo;
// apenas avisa (é leitura textual e pode casar comentários).
var missingAPIs = []struct {
	pattern *regexp.Regexp
	name    string
	group   int
}{
	{regexp.MustCompile(`\bws\s*\.\s*on\s*\(`), "ws.on", apiGroupMessage},
	{regexp.MustCompile(`\.\s*addEventListener\s*\(`), "addEventListener", apiGroupMessage},
	{regexp.MustCompile(`\.\s*onmessage\b`), "onmessage", apiGroupMessage},
	{regexp.MustCompile(`\.\s*onclose\b`), "onclose", apiGroupClose},
	{regexp.MustCompile(`\bstream\s*\.\s*write\s*\(`), "stream.write", apiGroupSend},
	{regexp.MustCompile(`\bstream\s*\.\s*writeSSE\s*\(`), "stream.writeSSE", apiGroupSend},
	{regexp.MustCompile(`\bres\s*\.\s*write\s*\(`), "res.write", apiGroupSend},
	{regexp.MustCompile(`\bstream\s*\.\s*sleep\s*\(`), "stream.sleep", apiGroupSleep},
}

// warnMissingAPIs avisa cada forma de missingAPIs que o código usa, com a
// forma certa.
func warnMissingAPIs(w *warnings, tgt ai.MockGenerationTarget, code string) {
	for _, f := range missingAPIs {
		if !f.pattern.MatchString(code) {
			continue
		}
		switch f.group {
		case apiGroupMessage:
			w.add("o código que o modelo escreveu para %s %s usa %s, que não existe no mock: a mensagem chega direto em ws.onMessage(fn), e não num evento", tgt.Method, tgt.Path, f.name)
		case apiGroupClose:
			w.add("o código que o modelo escreveu para %s %s usa %s, que não existe no mock: o fechamento chega por ws.onClose(fn)", tgt.Method, tgt.Path, f.name)
		case apiGroupSend:
			w.add("o código que o modelo escreveu para %s %s usa %s, que não existe no mock: os eventos saem por stream.send({ event, data })", tgt.Method, tgt.Path, f.name)
		case apiGroupSleep:
			w.add("o código que o modelo escreveu para %s %s usa %s, que não existe no mock: para esperar, use await new Promise((r) => setTimeout(r, ms))", tgt.Method, tgt.Path, f.name)
		}
	}
}

// checkSyntax manda os códigos ao trabalhador do sandbox, que só os
// compila. Falhar aqui não derruba o rascunho: o erro de cada mock vai nele,
// e a falha do trabalhador vira aviso.
func checkSyntax(ctx context.Context, res *ai.MockGenerationResult, checker SyntaxChecker, w *warnings) {
	if len(res.Mocks) == 0 {
		return
	}
	if checker == nil {
		w.add("a sintaxe do código não foi conferida: o executor de mocks com código não está disponível")
		return
	}
	codes := make([]string, len(res.Mocks))
	for i, m := range res.Mocks {
		codes[i] = m.Code
	}
	errs, err := checker.CheckSyntax(ctx, codes)
	if err != nil || len(errs) != len(codes) {
		w.add("a sintaxe do código não pôde ser conferida: o executor de mocks com código não respondeu")
		return
	}
	for i, e := range errs {
		if e != nil {
			copied := *e
			res.Mocks[i].Error = &copied
		}
	}
}

// warnings junta os avisos de uma validação, no idioma do pedido, sem
// repetir: uma saída com o mesmo alvo quinhentas vezes dá um aviso, e não
// quinhentos.
type warnings struct {
	locale i18n.Locale
	list   []string
	seen   map[string]bool
}

func (a *warnings) add(format string, args ...any) {
	msg := i18n.T(a.locale, format, args...)
	if a.seen == nil {
		a.seen = map[string]bool{}
	}
	if !a.seen[msg] {
		a.seen[msg] = true
		a.list = append(a.list, msg)
	}
}

// isBidiControl diz se r é um dos caracteres invisíveis que mudam a
// direção do texto (marcas, embutidos, sobreposições e isolados do Unicode
// bidirecional). Num nome ou nas notas, eles fazem a tela mostrar o texto em
// outra ordem; num código, o que a pessoa lê deixa de ser o que roda.
func isBidiControl(r rune) bool {
	switch {
	case r == '؜', r == '‎', r == '‏':
		return true
	case r >= '‪' && r <= '‮', r >= '⁦' && r <= '⁩':
		return true
	}
	return false
}

// shortLine deixa um texto do modelo numa linha só, sem caractere de
// controle (nem os de direção do texto) nem espaço nas pontas, com até
// limit runas.
func shortLine(s string, limit int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError || isBidiControl(r) {
			return ' '
		}
		return r
	}, s))
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > limit {
		s = strings.TrimSpace(string(r[:limit]))
	}
	return s
}

// cleanNotes tira das notas os caracteres de controle (menos quebra de linha
// e tabulação) e os de direção do texto, e as corta no teto.
func cleanNotes(s string) string {
	s = strings.Map(func(r rune) rune {
		if (unicode.IsControl(r) && r != '\n' && r != '\t') || r == utf8.RuneError || isBidiControl(r) {
			return -1
		}
		return r
	}, strings.ReplaceAll(s, "\r\n", "\n"))
	s = strings.TrimSpace(s)
	if len(s) > maxNotes {
		s = truncateUTF8(s, maxNotes) + "…"
	}
	return s
}
