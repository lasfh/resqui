package mockgen

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/redact"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Validação da saída no destino serviço: normaliza caminhos, descarta travas
// inventadas, garante go.mod e submete o resultado a MockService.Validate.

// maxGeneratedName fica abaixo de service.MaxServiceNameBytes para caber o sufixo "-1".
const maxGeneratedName = 40

// serviceOutput é o formato de serviceOutputSchema.
type serviceOutput struct {
	Runtime string `json:"runtime"`
	Name    string `json:"name"`
	Files   []struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	} `json:"files"`
	Remove []string `json:"remove"`
	Notes  string   `json:"notes"`
}

// errServiceNoFiles é o serviço novo em que nenhum arquivo sobrou depois
// dos descartes: não há o que criar.
var errServiceNoFiles = i18n.New("o modelo não escreveu nenhum arquivo aproveitável para o serviço")

// lockFiles são os arquivos de trava que o modelo não escreve: o
// Resqui os resolve na construção, e uma trava inventada (somas e versões
// que não existem) quebra a instalação.
var lockFiles = []string{"package-lock.json", "bun.lock", "go.sum"}

// validateService lê a saída do modelo no destino serviço e devolve o
// rascunho: o serviço (só os arquivos escritos e os removidos), as notas, os
// avisos no idioma de ctx e a saída limpa (para o próximo turno). Erro só
// quando não se acha o JSON, quando um serviço novo fica sem arquivo nenhum
// e quando o serviço montado não passa em MockService.Validate.
func validateService(ctx context.Context, output string, d *serviceTarget) (ai.MockGenerationResult, error) {
	l := i18n.FromContext(ctx)
	if len(output) > maxOutput {
		return ai.MockGenerationResult{}, errInvalidOutput
	}
	w := &warnings{locale: l, list: []string{}}
	cleaned, ok := cleanOutput(output, w)
	if !ok {
		return ai.MockGenerationResult{}, errInvalidOutput
	}
	var parsed serviceOutput
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return ai.MockGenerationResult{}, errInvalidOutput
	}

	// current são os arquivos do serviço revisto, pelo caminho sem caixa.
	workdir := ""
	current := map[string]string{}
	if d.revised != nil {
		workdir = d.revised.Workdir
		for _, f := range d.revised.Files {
			current[strings.ToLower(f.Path)] = f.Path
		}
	}
	files := []ai.GeneratedServiceFile{}
	positions := map[string]int{}
	for _, f := range parsed.Files {
		p := normalizedPath(f.Path, workdir)
		// O conteúdo já é UTF-8: o encoding/json troca o byte inválido por
		// U+FFFD ao ler, e não há o que conferir aqui.
		switch {
		case !service.ValidServiceFilePath(p):
			w.add("o modelo escreveu um arquivo com caminho inválido (%s), e ele ficou de fora", shortLine(f.Path, 80))
			continue
		case len(f.Content) > service.MaxServiceFileBytes:
			w.add("o arquivo %s que o modelo escreveu passa do limite de %d MiB e ficou de fora", p, service.MaxServiceFileBytes>>20)
			continue
		case slices.Contains(lockFiles, strings.ToLower(p)):
			w.add("o modelo escreveu %s, que ficou de fora: o Resqui gera a trava de versões na construção, e uma trava inventada quebra a instalação", p)
			continue
		}
		// Dois caminhos que só a caixa separa são o mesmo arquivo para
		// MockService.Validate (e num disco que não distingue caixa).
		key := strings.ToLower(p)
		if existing, exists := current[key]; exists {
			// Na revisão, "Server.js" reescreve o server.js de hoje, e vai com
			// o caminho de hoje: a tela mescla pelo caminho exato, e dois
			// caminhos que só a caixa separa fariam o salvar falhar.
			p = existing
		}
		if i, dup := positions[key]; dup {
			w.add("o modelo escreveu o arquivo %s mais de uma vez; ficou o último", p)
			files[i] = ai.GeneratedServiceFile{Path: p, Content: f.Content}
			continue
		}
		positions[key] = len(files)
		files = append(files, ai.GeneratedServiceFile{Path: p, Content: f.Content})
	}

	runtime := pickRuntime(parsed.Runtime, files, d, w)

	// A remoção só vale na revisão e só para o que existe hoje (pelo
	// caminho de hoje); o arquivo que o modelo também escreveu fica.
	remove := []string{}
	if d.revised != nil {
		seen := map[string]bool{}
		for _, r := range parsed.Remove {
			key := strings.ToLower(normalizedPath(r, workdir))
			existing, exists := current[key]
			if _, written := positions[key]; !exists || written || seen[key] {
				continue
			}
			seen[key] = true
			remove = append(remove, existing)
		}
	}

	final := finalFiles(d, files, remove)
	if runtime == service.ServicePresetGo && !hasPath(final, "go.mod") {
		// Sem go.mod, o comando do Go roda o go run puro, que falha ("go.mod
		// file not found"): o do exemplo da predefinição resolve, e o aviso
		// diz que ele foi acrescentado.
		for _, f := range d.presetByID(service.ServicePresetGo).Files {
			if f.Path == "go.mod" {
				files = append(files, ai.GeneratedServiceFile{Path: f.Path, Content: f.Content})
				remove = slices.DeleteFunc(remove, func(p string) bool { return p == "go.mod" })
				w.add("faltava o go.mod, que o Go precisa para rodar: foi acrescentado o do exemplo")
				break
			}
		}
		final = finalFiles(d, files, remove)
	}
	if entry := ServiceEntryFile(runtime); entry != "" && !hasPath(final, entry) {
		w.add("falta %s, o arquivo que a predefinição %s roda", entry, runtimeName(d.presetByID(runtime)))
	}
	for _, f := range files {
		if strings.Contains(f.Content, redact.Placeholder) {
			w.add("o arquivo %s tem o marcador %s: o modelo copiou um valor escondido do contexto; troque-o pelo valor certo", f.Path, redact.Placeholder)
		}
	}
	switch {
	case d.revised == nil && len(files) == 0:
		return ai.MockGenerationResult{}, errServiceNoFiles
	case d.revised != nil && len(files) == 0 && len(remove) == 0:
		w.add("o modelo não mudou nenhum arquivo do serviço; as notas dizem por quê")
	}

	generated := &ai.GeneratedService{Preset: runtime, Files: files, Remove: remove}
	svc := assembledService(d, runtime, parsed.Name, final)
	if d.revised != nil {
		generated.ServiceID = d.revised.ID
	} else {
		generated.Name = svc.Name
	}
	if err := svc.Sanitized().Validate(); err != nil {
		return ai.MockGenerationResult{}, i18n.Errorf("o serviço montado com os arquivos do modelo foi recusado: %w", err)
	}
	return ai.MockGenerationResult{
		Mocks:    []ai.GeneratedMock{},
		Notes:    cleanNotes(parsed.Notes),
		Warnings: w.list,
		Output:   cleaned,
		Service:  generated,
	}, nil
}

// normalizedPath leva o caminho que o modelo escreveu à forma do
// serviço: barras normais, sem "./", sem a pasta de trabalho na frente
// (/app/server.js é server.js) e sem a barra inicial. O que continuar
// inválido (um "..", um controle, longo demais) é descartado por quem
// chama, com aviso.
func normalizedPath(raw, workdir string) string {
	p := strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
	prefixes := []string{service.DefaultServiceWorkdir + "/"}
	if workdir != "" && workdir != service.DefaultServiceWorkdir {
		prefixes = append(prefixes, strings.TrimSuffix(workdir, "/")+"/")
	}
	for {
		before := p
		p = strings.TrimPrefix(p, "./")
		for _, pre := range prefixes {
			p = strings.TrimPrefix(p, pre)
		}
		p = strings.TrimPrefix(p, "/")
		if p == before {
			return p
		}
	}
}

// pickRuntime decide a linguagem do serviço: a que o modelo escreveu,
// se ela casa (sem caixa, pelo id ou pelo nome por extenso) com uma das
// permitidas; senão a do arquivo de entrada presente entre os escritos;
// senão a primeira permitida. Na revisão a permitida é uma só, a do serviço.
func pickRuntime(written string, files []ai.GeneratedServiceFile, d *serviceTarget, w *warnings) string {
	requested := matchRuntime(written)
	if slices.Contains(d.runtimes, requested) {
		return requested
	}
	runtime := ""
	for _, id := range d.runtimes {
		if hasPath(files, ServiceEntryFile(id)) {
			runtime = id
			break
		}
	}
	if runtime == "" {
		runtime = d.runtimes[0]
	}
	name := runtimeName(d.presetByID(runtime))
	switch {
	case strings.TrimSpace(written) == "":
		if d.revised == nil {
			w.add("o modelo não disse a linguagem do servidor; foi usada %s", name)
		}
	case d.revised != nil:
		w.add("o modelo pediu a linguagem %q; o serviço continua em %s", shortLine(written, 40), name)
	default:
		w.add("o modelo pediu a linguagem %q, que não está entre as permitidas; foi usada %s", shortLine(written, 40), name)
	}
	return runtime
}

// matchRuntime acha a predefinição de um runtime escrito pelo modelo: o id
// ("node") ou o nome por extenso ("Node.js", "nodejs"), sem caixa. "" quando
// não casa.
func matchRuntime(written string) string {
	s := strings.ToLower(strings.TrimSpace(written))
	if s == "" {
		return ""
	}
	noDot := strings.ReplaceAll(s, ".", "")
	for _, id := range service.ServicePresetIDs() {
		name := strings.ToLower(serviceRuntimes[id].name)
		if s == id || s == name || noDot == strings.ReplaceAll(name, ".", "") {
			return id
		}
	}
	return ""
}

// generatedName leva o nome que o modelo propôs à regra do nome de serviço:
// minúsculas, cada sequência fora de [a-z0-9] vira um hífen, sem hífen nas
// pontas, até maxGeneratedName. Vazio quando nada sobra.
func generatedName(s string) string {
	var b strings.Builder
	hyphen := false
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			hyphen = false
			continue
		}
		if !hyphen {
			b.WriteByte('-')
			hyphen = true
		}
	}
	n := strings.Trim(b.String(), "-")
	if len(n) > maxGeneratedName {
		n = strings.TrimRight(n[:maxGeneratedName], "-")
	}
	return n
}

// finalFiles são os arquivos do serviço depois de aplicado o rascunho:
// num serviço novo, os escritos; na revisão, os atuais sem os removidos, com
// os escritos por cima (pelo caminho, sem caixa) e os novos no fim — a
// mesma mescla que a tela faz ao atualizar.
func finalFiles(d *serviceTarget, written []ai.GeneratedServiceFile, remove []string) []ai.GeneratedServiceFile {
	if d.revised == nil {
		return slices.Clone(written)
	}
	byPath := map[string]ai.GeneratedServiceFile{}
	for _, f := range written {
		byPath[strings.ToLower(f.Path)] = f
	}
	removed := map[string]bool{}
	for _, p := range remove {
		removed[strings.ToLower(p)] = true
	}
	out := []ai.GeneratedServiceFile{}
	used := map[string]bool{}
	for _, f := range d.revised.Files {
		key := strings.ToLower(f.Path)
		if removed[key] {
			continue
		}
		if next, ok := byPath[key]; ok {
			out = append(out, next)
			used[key] = true
			continue
		}
		out = append(out, ai.GeneratedServiceFile{Path: f.Path, Content: f.Content})
	}
	for _, f := range written {
		if !used[strings.ToLower(f.Path)] {
			out = append(out, f)
		}
	}
	return out
}

// hasPath diz se o caminho p está entre os arquivos.
func hasPath(files []ai.GeneratedServiceFile, p string) bool {
	return p != "" && slices.ContainsFunc(files, func(f ai.GeneratedServiceFile) bool { return f.Path == p })
}

// assembledService é o serviço que o rascunho cria ou deixa: num serviço novo,
// a predefinição com o nome e os arquivos gerados (como a tela o monta); na
// revisão, o serviço salvo com os arquivos mesclados. É sobre ele que
// MockService.Validate roda — o portão real: 500 arquivos, 8 MiB, UTF-8,
// arquivo e pasta com o mesmo nome.
func assembledService(d *serviceTarget, runtime, name string, files []ai.GeneratedServiceFile) service.MockService {
	var svc service.MockService
	if d.revised != nil {
		svc = *d.revised
	} else {
		p := d.presetByID(runtime)
		svc = service.MockService{Mode: service.MockServiceModePreset, Preset: runtime, Image: p.Image, Port: p.Port,
			Env: slices.Clone(p.Env), MemoryMiB: p.MemoryMiB, ReadyTimeoutSec: p.ReadyTimeoutSec}
		// Sem a predefinição do gerente, a imagem e a porta só servem à
		// regra; quem cria o serviço é a tela, com a predefinição de verdade.
		if svc.Image == "" {
			svc.Image = runtime
		}
		if svc.Port == 0 {
			svc.Port = 8080
		}
	}
	if d.revised == nil {
		svc.Name = generatedName(name)
		if svc.Name == "" {
			svc.Name = runtime
		}
	}
	svc.Files = make([]service.ServiceFile, len(files))
	for i, f := range files {
		svc.Files[i] = service.ServiceFile{Path: f.Path, Content: f.Content}
	}
	return svc
}
