package mockgen

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Destino serviço: gera/revisa arquivos de um serviço em contêiner no modo
// preset usando o mesmo bloco de contexto (troca # Shared state por # Service).

// maxCurrentFiles é o teto dos arquivos atuais de um serviço revisto no
// contexto, somados: 128 KiB. Os que passam entram só com o nome e o
// tamanho, com aviso — o modelo sabe que existem, e a revisão devolve só o
// que muda.
const maxCurrentFiles = 128 << 10

// maxStatusDetail é o teto do detalhe do estado (o passo da construção
// que falhou, a mensagem do motor): uma linha, mais longa que um nome.
const maxStatusDetail = 2 << 10

// serviceTarget é o que o contexto, o prompt, o esquema e a validação
// precisam saber do serviço: o revisto (nil num serviço novo), a linguagem
// (vazia: o modelo escolhe), as linguagens que o esquema permite e as
// predefinições do gerente, por id.
type serviceTarget struct {
	revised  *service.MockService
	preset   string
	runtimes []string
	presets  map[string]service.ServicePreset
	// existing são os serviços da coleção, para a contagem e para a seção
	// dos outros serviços.
	existing []service.MockService
}

// resolveServiceTarget confere o campo service do pedido contra a coleção e monta o
// destino. As recusas são erro de entrada (400): mocks entre os alvos, um
// serviço que não é desta coleção ou não é de predefinição, uma predefinição
// desconhecida e um serviço novo numa coleção já no teto.
func resolveServiceTarget(in Input) (*serviceTarget, error) {
	reqSvc := in.Request.Service
	if len(in.Request.MockIDs) > 0 {
		return nil, i18n.New("num serviço os alvos são requisições: tire os mocks da lista de alvos")
	}
	d := &serviceTarget{presets: map[string]service.ServicePreset{}, existing: in.Services}
	for _, p := range in.Presets {
		d.presets[p.ID] = p
	}
	if id := strings.TrimSpace(reqSvc.ServiceID); id != "" {
		var svc *service.MockService
		for i := range in.Services {
			if in.Services[i].ID == id {
				svc = &in.Services[i]
				break
			}
		}
		if svc == nil || svc.CollectionID != in.Collection.ID {
			return nil, i18n.Errorf("o serviço %q não é desta coleção", shortLine(id, 64))
		}
		if svc.Mode != service.MockServiceModePreset || !slices.Contains(service.ServicePresetIDs(), svc.Preset) {
			return nil, i18n.Errorf("o serviço %q não é de predefinição: a IA só escreve e revê serviços de predefinição (Node.js, Python, Bun, PHP ou Go)", svc.Name)
		}
		d.revised, d.preset, d.runtimes = svc, svc.Preset, []string{svc.Preset}
		return d, nil
	}
	if len(in.Services) >= service.MaxServicesPerCollection {
		return nil, i18n.Errorf("a coleção já tem %d serviços, o máximo: reveja um deles ou apague um antes de gerar outro", service.MaxServicesPerCollection)
	}
	if p := strings.TrimSpace(reqSvc.Preset); p != "" {
		if !slices.Contains(service.ServicePresetIDs(), p) {
			// A mesma frase do Validate do serviço: é a mesma recusa.
			return nil, i18n.Errorf("predefinição desconhecida: %q (use node, python, bun, php ou go)", shortLine(p, 40))
		}
		d.preset, d.runtimes = p, []string{p}
		return d, nil
	}
	d.runtimes = service.ServicePresetIDs()
	return d, nil
}

// presetByID é a predefinição id como o gerente a deu; sem ela (um gerente
// que não a conhece), só o id, e o resto fica de fora do contexto.
func (d *serviceTarget) presetByID(id string) service.ServicePreset {
	if p, ok := d.presets[id]; ok {
		return p
	}
	return service.ServicePreset{ID: id}
}

// writeService escreve o resto do bloco no destino serviço: a seção
// # Service e os alvos. A seção do serviço vem ANTES dos alvos: passando do
// teto, o corte é no fim do bloco, e os arquivos atuais e o console são o
// que uma revisão menos pode perder.
func (m *builder) writeService(b *strings.Builder) {
	m.serviceSection(b)
	b.WriteString("\n# Targets\n")
	if len(m.targets) == 0 {
		b.WriteString("No targets were chosen: the request is about the current files of the service.\n")
	} else {
		b.WriteString("The server must implement each target below.\n")
	}
	for _, a := range m.targets {
		m.writeTarget(b, a)
	}
}

// serviceSection é a seção # Service: o tipo (novo ou revisão), a linguagem,
// o prefixo, o CORS, os nomes das variáveis, os outros serviços e, num
// serviço novo com linguagem escolhida, o exemplo da predefinição como
// molde; na revisão, os arquivos atuais, o estado da última subida e o
// console que a pessoa escolheu mandar.
func (m *builder) serviceSection(b *strings.Builder) {
	d := m.service
	b.WriteString("\n# Service\n")
	if d.revised != nil {
		fmt.Fprintf(b, "kind: revise the existing service %q\n", m.line(d.revised.Name))
	} else {
		b.WriteString("kind: new service\n")
	}
	if d.preset == "" {
		fmt.Fprintf(b, "runtime: your choice among %s (the developer did not choose one)\n", strings.Join(d.runtimes, ", "))
	} else {
		fmt.Fprintf(b, "runtime: %s (%s)\n", d.preset, runtimeName(d.presetByID(d.preset)))
	}
	m.servicePrefix(b)
	if d.revised != nil && d.revised.CORS == service.MockServiceCORSService {
		b.WriteString("CORS: the server handles it: answer preflight requests and set the Access-Control-* headers\n")
	} else {
		b.WriteString("CORS: Resqui answers preflight requests and sets the Access-Control-* headers; do not set them\n")
	}
	// Variáveis: só os nomes, nunca os valores.
	env := d.presetByID(d.preset).Env
	if d.revised != nil {
		env = d.revised.Env
	}
	var names []string
	for _, e := range env {
		if e.Name != "" {
			names = append(names, m.line(e.Name))
		}
	}
	if len(names) > 0 {
		fmt.Fprintf(b, "environment variable names: %s\n", strings.Join(names, ", "))
	}
	var others []string
	for _, s := range d.existing {
		if d.revised != nil && s.ID == d.revised.ID {
			continue
		}
		others = append(others, fmt.Sprintf("%s (prefix %s)", m.line(s.Name), m.line(prefixOrRoot(s.PathPrefix))))
	}
	if len(others) > 0 {
		fmt.Fprintf(b, "other services in this collection: %s\n", strings.Join(others, "; "))
	}
	// O que a pessoa mudou na configuração e o prompt de sistema, que é
	// fixo, descreve pelo padrão: a pasta de trabalho.
	if d.revised != nil {
		if w := d.revised.Workdir; w != "" && w != service.DefaultServiceWorkdir {
			fmt.Fprintf(b, "working directory: %s (the files are copied there, not to %s)\n", m.line(w), service.DefaultServiceWorkdir)
		}
	}
	if d.revised == nil {
		m.presetTemplate(b)
		return
	}
	m.currentFiles(b)
	m.serviceStatus(b)
	m.serviceConsole(b)
}

// servicePrefix escreve o prefixo e como o servidor recebe o caminho. Num
// serviço novo, a regra é a da tela (prefixoLivre): "/" se nenhum serviço o
// usa, senão um prefixo com o nome do serviço, tirado antes de encaminhar.
func (m *builder) servicePrefix(b *strings.Builder) {
	d := m.service
	if d.revised == nil {
		rootTaken := false
		for _, s := range d.existing {
			if prefixOrRoot(s.PathPrefix) == "/" {
				rootTaken = true
			}
		}
		if rootTaken {
			b.WriteString("path prefix: /<the service name>, removed before forwarding (requests reach the server with the collection's paths, without the prefix)\n")
			return
		}
		b.WriteString("path prefix: / (requests reach the server with the collection's paths unchanged)\n")
		return
	}
	p := m.line(prefixOrRoot(d.revised.PathPrefix))
	switch {
	case p == "/":
		b.WriteString("path prefix: / (requests reach the server with the collection's paths unchanged)\n")
	case d.revised.StripPrefix:
		fmt.Fprintf(b, "path prefix: %s, removed before forwarding (a request to %s/items reaches the server as /items)\n", p, p)
	default:
		fmt.Fprintf(b, "path prefix: %s, kept (a request to %s/items reaches the server as %s/items)\n", p, p, p)
	}
}

// prefixOrRoot é o prefixo como o Sanitized do serviço o deixa: vazio é a
// raiz.
func prefixOrRoot(p string) string {
	if p = strings.TrimSpace(p); p == "" {
		return service.DefaultServicePathPrefix
	}
	return p
}

// presetTemplate escreve, num serviço novo com a linguagem escolhida, o
// exemplo que o Resqui traz para ela: o modelo parte de um servidor que já
// sobe (porta, 0.0.0.0, o arquivo de entrada certo).
func (m *builder) presetTemplate(b *strings.Builder) {
	d := m.service
	if d.preset == "" {
		return
	}
	files := d.presetByID(d.preset).Files
	if len(files) == 0 {
		return
	}
	b.WriteString("starting point (the example Resqui ships for this runtime; adapt it or start over):\n")
	for _, f := range files {
		fmt.Fprintf(b, "### %s\n", m.line(f.Path))
		b.WriteString(fence(m.cleanCode(f.Content), fileLanguage(f.Path)))
	}
}

// currentFiles escreve os arquivos do serviço revisto, até
// maxCurrentFiles somados. O código passa pela limpeza do código dos
// mocks (m.cleanCode): segredos conhecidos — o valor de uma variável Secret
// colado num arquivo inclusive —, URLs, JWT, Bearer e chaves de provedores
// saem; as regras por texto não, porque num código `token = x` é atribuição.
func (m *builder) currentFiles(b *strings.Builder) {
	files := m.service.revised.Files
	if len(files) == 0 {
		b.WriteString("current files: none\n")
		return
	}
	b.WriteString("current files:\n")
	used := 0
	var omitted []string
	for _, f := range files {
		code := m.cleanCode(f.Content)
		if used+len(code) > maxCurrentFiles {
			omitted = append(omitted, fmt.Sprintf("%s (%d bytes)", m.line(f.Path), len(f.Content)))
			continue
		}
		used += len(code)
		fmt.Fprintf(b, "### %s\n", m.line(f.Path))
		b.WriteString(fence(code, fileLanguage(f.Path)))
	}
	if len(omitted) > 0 {
		b.WriteString("other current files (content omitted for size): " + strings.Join(omitted, ", ") + "\n")
		m.warn("os arquivos atuais do serviço passaram de %d KiB: parte deles foi só com o nome e o tamanho", maxCurrentFiles>>10)
	}
}

// serviceStatus escreve o estado da última subida, lido do gerente na
// hora: o estado, o motivo, o código de saída e o detalhe (o passo da
// construção que falhou), todos pela limpeza dos textos da coleção.
func (m *builder) serviceStatus(b *strings.Builder) {
	st := m.in.ServiceStatus
	if st == nil || st.State == "" || (st.ServiceID != "" && st.ServiceID != m.service.revised.ID) {
		return
	}
	line := "status of the last run: " + m.line(st.State)
	if st.Reason != "" {
		line += " (reason: " + m.line(st.Reason) + ")"
	}
	b.WriteString(line + "\n")
	if st.ExitCode != nil {
		fmt.Fprintf(b, "exit code: %d\n", *st.ExitCode)
	}
	if d := m.longLine(st.Detail, maxStatusDetail); d != "" {
		fmt.Fprintf(b, "detail: %s\n", d)
	}
}

// serviceConsole inclui o final do console até
// ai.MaxServiceGenerationConsoleBytes, começando em uma linha inteira.
func (m *builder) serviceConsole(b *strings.Builder) {
	console := normalizeNewlines(m.in.Request.Service.Console)
	if strings.TrimSpace(console) == "" {
		return
	}
	truncated := false
	if len(console) > ai.MaxServiceGenerationConsoleBytes {
		truncated = true
		console = console[len(console)-ai.MaxServiceGenerationConsoleBytes:]
		if i := strings.IndexByte(console, '\n'); i >= 0 {
			console = console[i+1:]
		} else {
			console = ""
		}
	}
	console = strings.Trim(m.cleanText(console), "\n")
	if truncated {
		b.WriteString("console (last lines, oldest first; earlier lines omitted):\n")
	} else {
		b.WriteString("console (last lines, oldest first):\n")
	}
	b.WriteString(fence(console, "text"))
}

// longLine é um texto de fora numa linha só, limpo, com um teto maior que
// o de line (a mensagem de um passo de construção passa de 200 bytes).
func (m *builder) longLine(s string, limit int) string {
	s = strings.Join(strings.Fields(normalizeNewlines(m.cleanText(s))), " ")
	return truncateWithMarker(m.red, s, limit)
}

// serviceRouteWarnings avisa, no destino serviço, quando a rota de um alvo
// tem um mock ligado (de resposta fixa ou com código): os mocks respondem
// antes do serviço, e a pessoa testaria o mock achando que é o servidor.
func (m *builder) serviceRouteWarnings(a target) {
	for _, mk := range m.in.Mocks {
		if !mk.Enabled || cleanMethod(mk.Method) != a.Method || normalizedRoute(mk.Path) != normalizedRoute(a.Path) {
			continue
		}
		m.warn("a rota %s %s tem o mock %q ligado: ele responde antes do serviço", a.Method, a.Path, mk.Name)
	}
}

// fileLanguage é a língua da cerca de um arquivo, pela extensão.
func fileLanguage(p string) string {
	switch strings.ToLower(path.Ext(p)) {
	case ".js", ".mjs", ".cjs":
		return "js"
	case ".ts", ".mts":
		return "ts"
	case ".py":
		return "python"
	case ".php":
		return "php"
	case ".go":
		return "go"
	case ".json":
		return "json"
	case ".html":
		return "html"
	case ".yaml", ".yml":
		return "yaml"
	}
	return ""
}
