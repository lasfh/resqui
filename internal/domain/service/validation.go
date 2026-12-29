package service

import (
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

func (s MockService) Sanitized() MockService {
	s.Name = strings.TrimSpace(s.Name)
	s.Mode = strings.TrimSpace(s.Mode)
	s.Preset = strings.TrimSpace(s.Preset)
	s.Image = strings.TrimSpace(s.Image)
	s.Dockerfile = strings.TrimSpace(s.Dockerfile)
	s.PathPrefix = strings.TrimSpace(s.PathPrefix)
	s.CORS = strings.TrimSpace(s.CORS)
	s.Workdir = strings.TrimSpace(s.Workdir)
	s.BuildNetwork = strings.TrimSpace(s.BuildNetwork)
	s.User = strings.TrimSpace(s.User)

	if s.Mode == "" {
		s.Mode = MockServiceModePreset
	}
	if s.CORS == "" {
		s.CORS = MockServiceCORSResqui
	}
	if s.Workdir == "" {
		s.Workdir = DefaultServiceWorkdir
	} else if strings.HasPrefix(s.Workdir, "/") {
		// "/app/" e "/app" são a mesma pasta; a forma limpa é a que vira o
		// prefixo do tar e o --workdir.
		s.Workdir = path.Clean(s.Workdir)
	}
	if s.MemoryMiB == 0 {
		s.MemoryMiB = DefaultServiceMemoryMiB
	}
	if s.CPUs == 0 {
		s.CPUs = DefaultServiceCPUs
	}
	if s.ReadyTimeoutSec == 0 {
		s.ReadyTimeoutSec = DefaultServiceReadyTimeoutSec
	}
	if s.Mode == MockServiceModeDockerfile && s.Dockerfile == "" {
		s.Dockerfile = DefaultServiceDockerfile
	}
	if s.PathPrefix == "" {
		s.PathPrefix = DefaultServicePathPrefix
	}
	if s.BuildNetwork == "" {
		s.BuildNetwork = MockServiceBuildNetworkAuto
	}
	if len(s.Env) > 0 {
		env := make([]ServiceEnv, len(s.Env))
		for i, e := range s.Env {
			e.Name = strings.TrimSpace(e.Name)
			env[i] = e
		}
		s.Env = env
	}
	s.AITargets = cleanTargets(s.AITargets)
	return s
}

// cleanTargets apara cada id dos alvos da geração e tira os vazios e os
// repetidos, ficando a primeira ocorrência, na ordem dada. O nil continua nil
// e a lista que esvazia continua lista: no PUT, nil mantém o que está gravado
// e a lista vazia limpa, e o saneamento não pode trocar uma coisa pela outra.
// A lista é nova, para não mexer na de quem chamou.
func cleanTargets(ids []string) []string {
	if ids == nil {
		return nil
	}
	// Um mapa, e não slices.Contains: o saneamento vem antes do teto de
	// Validate, e a lista do corpo ainda pode ser longa.
	clean := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" && !seen[id] {
			seen[id] = true
			clean = append(clean, id)
		}
	}
	return clean
}

// Validate recusa o serviço que o Resqui não saberia rodar com segurança: um
// campo fora dos valores, um nome que não serve ao X-Resqui-Mock, uma imagem
// que viraria flag no CLI, uma variável que o Resqui define, um usuário que
// não é uid nem uid:gid, recursos fora da faixa, alvos da geração acima do
// teto e arquivos acima dos tetos ou com caminho que sai da pasta de
// trabalho. Os tetos da coleção (4 serviços; nome e prefixo únicos) são de
// quem enxerga os outros serviços: o repositório e a importação.
//
// Espera o serviço já saneado (Sanitized): os padrões contam como valor.
func (s MockService) Validate() error {
	if len(s.Name) < 1 || len(s.Name) > MaxServiceNameBytes || !serviceNamePattern.MatchString(s.Name) {
		return i18n.Errorf("o nome do serviço tem de ter de 1 a %d caracteres, só letras minúsculas, números e hífen, começando por letra ou número", MaxServiceNameBytes)
	}
	switch s.Mode {
	case MockServiceModePreset:
		if !isKnownPreset(s.Preset) {
			return i18n.Errorf("predefinição desconhecida: %q (use node, python, bun, php ou go)", truncate(s.Preset))
		}
	case MockServiceModeImage, MockServiceModeDockerfile:
		if s.Preset != "" {
			return i18n.New("a predefinição só vale no modo preset")
		}
	default:
		return i18n.Errorf("modo de serviço desconhecido: %q (use preset, image ou dockerfile)", truncate(s.Mode))
	}
	if s.Image != "" || s.Mode != MockServiceModeDockerfile {
		if err := ValidateServiceImageRef(s.Image); err != nil {
			return err
		}
	}
	if s.Mode == MockServiceModeDockerfile && !s.hasFile(s.Dockerfile) {
		return i18n.Errorf("o Dockerfile %q não está entre os arquivos do serviço", truncate(s.Dockerfile))
	}
	if err := validateCommand(s.Command); err != nil {
		return err
	}
	if err := validateInstall(s.Install); err != nil {
		return err
	}
	if s.OverrideEntrypoint && (len(s.Command) == 0 || s.Command[0] == "") {
		return i18n.New("trocar o entrypoint exige um comando, com o programa no primeiro item")
	}
	if s.Port < 1 || s.Port > 65535 {
		return i18n.New("a porta do serviço tem de ficar entre 1 e 65535")
	}
	if !isValidPrefix(s.PathPrefix) {
		return i18n.Errorf("prefixo inválido: %q (use / ou /segmento/segmento, com letras, números, ponto, til, hífen e sublinhado, até %d caracteres)", truncate(s.PathPrefix), MaxServicePrefixBytes)
	}
	if s.CORS != MockServiceCORSResqui && s.CORS != MockServiceCORSService {
		return i18n.Errorf("CORS desconhecido: %q (use resqui ou service)", truncate(s.CORS))
	}
	if s.BuildNetwork != MockServiceBuildNetworkAuto && !isValidNetwork(s.BuildNetwork) {
		return i18n.Errorf("rede da construção desconhecida: %q (use auto, none ou internet)", truncate(s.BuildNetwork))
	}
	if !isValidWorkdir(s.Workdir) {
		return i18n.Errorf("pasta de trabalho inválida: %q (caminho absoluto, sem .., diferente de / e com até %d caracteres)", truncate(s.Workdir), MaxServiceWorkdirBytes)
	}
	if mounted := mountedAtStart(s.Workdir); mounted != "" {
		return i18n.Errorf("a pasta de trabalho não pode ficar em %s: o contêiner monta essa pasta de novo na partida, por cima do código copiado", mounted)
	}
	if err := validateEnv(s.Env); err != nil {
		return err
	}
	if err := validateUser(s.User); err != nil {
		return err
	}
	if s.MemoryMiB < MinServiceMemoryMiB || s.MemoryMiB > MaxServiceMemoryMiB {
		return i18n.Errorf("a memória do serviço tem de ficar entre %d e %d MiB", MinServiceMemoryMiB, MaxServiceMemoryMiB)
	}
	// Passos de 0,25: o --cpus aceita qualquer fração, mas a tela oferece
	// esses, e um 0,3333… vindo de arquivo seria só ruído na conta do
	// orçamento.
	if math.IsNaN(s.CPUs) || s.CPUs < MinServiceCPUs || s.CPUs > MaxServiceCPUs || s.CPUs*4 != math.Trunc(s.CPUs*4) {
		return i18n.New("as CPUs do serviço têm de ficar entre 0,25 e 4, em passos de 0,25")
	}
	if s.ReadyTimeoutSec < MinServiceReadyTimeoutSec || s.ReadyTimeoutSec > MaxServiceReadyTimeoutSec {
		return i18n.Errorf("o prazo para o serviço ficar pronto tem de ficar entre %d e %d s", MinServiceReadyTimeoutSec, MaxServiceReadyTimeoutSec)
	}
	if err := validateTargets(s.AITargets); err != nil {
		return err
	}
	return validateFiles(s.Files)
}

// validateTargets confere os alvos da geração (AITargets): no máximo os de uma
// geração e cada id do tamanho de um id. Não confere se as requisições existem
// na coleção: uma apagada depois deixaria o serviço impossível de salvar, e a
// tela já ignora o id que sumiu.
func validateTargets(ids []string) error {
	if len(ids) > MaxServiceAITargets {
		return i18n.Errorf("o serviço pode guardar até %d alvos da geração com IA", MaxServiceAITargets)
	}
	for _, id := range ids {
		if len(id) > MaxServiceAITargetBytes || strings.ContainsFunc(id, unicode.IsSpace) || hasControl(id) {
			return i18n.Errorf("alvo da geração inválido: %q (id de requisição sem espaços, com até %d bytes)", truncate(id), MaxServiceAITargetBytes)
		}
	}
	return nil
}

// ValidateServiceImageRef confere uma referência de imagem: a do serviço e a
// que chega sozinha, sem um serviço em volta (o "Verificar" da tela e o
// download). As duas vão do mesmo jeito ao CLI do motor, e por isso passam
// pela mesma regra.
func ValidateServiceImageRef(ref string) error {
	if ref == "" {
		return i18n.New("informe a imagem do serviço")
	}
	if len(ref) > MaxServiceImageBytes {
		return i18n.Errorf("a imagem passa do limite de %d caracteres", MaxServiceImageBytes)
	}
	// Começar por letra ou número corta a injeção de flag: a referência vai
	// como argumento do CLI do motor, e "--privileged" seria lida como opção.
	if !serviceImagePattern.MatchString(ref) {
		return i18n.Errorf("imagem inválida: %q (use nome[:etiqueta] ou nome@sha256:…, sem espaços)", truncate(ref))
	}
	return nil
}

// isKnownPreset diz se a predefinição está na lista do servidor.
func isKnownPreset(preset string) bool { return slices.Contains(ServicePresetIDs(), preset) }

// hasFile diz se o caminho está entre os arquivos do serviço.
func (s MockService) hasFile(filePath string) bool {
	for _, f := range s.Files {
		if f.Path == filePath {
			return true
		}
	}
	return false
}

// validateCommand confere o comando do servidor. As duas listas têm a mesma
// regra e frases próprias: a mensagem diz qual delas passou.
func validateCommand(args []string) error {
	switch checkArgs(args) {
	case argsTooMany:
		return i18n.Errorf("o comando pode ter até %d itens", MaxServiceArgs)
	case argsTooLarge:
		return i18n.Errorf("o comando passa do limite de %d KiB", MaxServiceArgsBytes>>10)
	case argsWithNUL:
		return i18n.New("o comando não pode ter o caractere NUL")
	}
	return nil
}

// validateInstall confere o comando de instalação das dependências.
func validateInstall(args []string) error {
	switch checkArgs(args) {
	case argsTooMany:
		return i18n.Errorf("o comando de instalação pode ter até %d itens", MaxServiceArgs)
	case argsTooLarge:
		return i18n.Errorf("o comando de instalação passa do limite de %d KiB", MaxServiceArgsBytes>>10)
	case argsWithNUL:
		return i18n.New("o comando de instalação não pode ter o caractere NUL")
	}
	return nil
}

// Problemas de uma lista de argumentos (checkArgs).
const (
	// argsOK é a lista que passa.
	argsOK = iota
	// argsTooMany é a lista com mais de MaxServiceArgs argumentos.
	argsTooMany
	// argsTooLarge é a lista cujo total passa de MaxServiceArgsBytes.
	argsTooLarge
	// argsWithNUL é a lista com um argumento que tem o caractere NUL.
	argsWithNUL
)

// checkArgs aplica os tetos de uma lista de argumentos. O NUL é recusado
// porque o argv do sistema termina nele: o que viesse depois sumiria em
// silêncio entre o que a pessoa vê e o que roda.
func checkArgs(args []string) int {
	if len(args) > MaxServiceArgs {
		return argsTooMany
	}
	total := 0
	for _, a := range args {
		total += len(a)
		if strings.IndexByte(a, 0) >= 0 {
			return argsWithNUL
		}
	}
	if total > MaxServiceArgsBytes {
		return argsTooLarge
	}
	return argsOK
}

// isValidPrefix aceita "/" ou "/seg[/seg]…", sem barra no fim nem segmento
// vazio. Os segmentos "." e ".." são recusados além do alfabeto: um cliente
// HTTP os resolve antes de mandar, e o prefixo nunca casaria.
func isValidPrefix(p string) bool {
	if p == "/" {
		return true
	}
	if len(p) > MaxServicePrefixBytes || !strings.HasPrefix(p, "/") {
		return false
	}
	for seg := range strings.SplitSeq(p[1:], "/") {
		if seg == "." || seg == ".." || !prefixSegmentPattern.MatchString(seg) {
			return false
		}
	}
	return true
}

// isValidNetwork diz se a rede é uma das duas.
func isValidNetwork(r string) bool {
	return r == MockServiceNetworkNone || r == MockServiceNetworkInternet
}

// isValidWorkdir aceita um caminho absoluto, limpo (Sanitized o
// limpa), sem "..", sem caractere de controle e que não seja a raiz: o código
// copiado por cima de "/" misturaria os arquivos da pessoa com os do sistema
// da imagem.
func isValidWorkdir(w string) bool {
	if w == "" || w == "/" || len(w) > MaxServiceWorkdirBytes || !strings.HasPrefix(w, "/") || path.Clean(w) != w {
		return false
	}
	if hasControl(w) {
		return false
	}
	for seg := range strings.SplitSeq(w[1:], "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

// mountedAtStart devolve a pasta montada pelo motor ao iniciar o
// contêiner que contém w ("/tmp", "/proc", "/sys" ou "/dev"), ou "" quando w
// está fora delas. O código entra por docker cp no contêiner criado e ainda
// parado, na camada gravável; o start monta o tmpfs de 256 MiB em /tmp (e o
// motor, os sistemas de arquivos dele nas outras três) por cima, e o
// servidor nasceria numa pasta vazia — medido: "Cannot find module
// /tmp/app/server.js" com /tmp/app, e o mesmo código rodando em /app. Uma
// recusa no Salvar, com o porquê, no lugar de uma falha longe dele.
func mountedAtStart(w string) string {
	for _, mounted := range []string{"/tmp", "/proc", "/sys", "/dev"} {
		if w == mounted || strings.HasPrefix(w, mounted+"/") {
			return mounted
		}
	}
	return ""
}

// validateEnv confere as variáveis do serviço. PORT e HOME são do Resqui
// (a porta configurada e o /tmp gravável), e RESQUI_* fica reservado para o
// que o Resqui vier a dizer ao servidor. O valor vai por --env-file, uma
// variável por linha: uma quebra de linha num valor criaria outra variável.
func validateEnv(env []ServiceEnv) error {
	if len(env) > MaxServiceEnv {
		return i18n.Errorf("o serviço pode ter até %d variáveis", MaxServiceEnv)
	}
	seen := make(map[string]bool, len(env))
	for _, e := range env {
		if !envVarNamePattern.MatchString(e.Name) {
			return i18n.Errorf("nome de variável inválido: %q (letras, números e sublinhado, sem começar por número, até %d caracteres)", truncate(e.Name), MaxServiceEnvNameBytes)
		}
		if e.Name == "PORT" || e.Name == "HOME" || strings.HasPrefix(e.Name, "RESQUI_") {
			return i18n.Errorf("o Resqui define a variável %s", e.Name)
		}
		if seen[e.Name] {
			return i18n.Errorf("a variável %s aparece mais de uma vez", e.Name)
		}
		seen[e.Name] = true
		if len(e.Value) > MaxServiceEnvValueBytes {
			return i18n.Errorf("o valor da variável %s passa do limite de %d KiB", e.Name, MaxServiceEnvValueBytes>>10)
		}
		if strings.ContainsAny(e.Value, "\x00\r\n") {
			return i18n.Errorf("o valor da variável %s não pode ter quebra de linha nem o caractere NUL", e.Name)
		}
	}
	return nil
}

// validateUser aceita o vazio (o da imagem) e "uid" ou "uid:gid" em
// números.
func validateUser(u string) error {
	if u == "" {
		return nil
	}
	if !serviceUserPattern.MatchString(u) {
		return i18n.Errorf("usuário inválido: %q (use uid ou uid:gid, em números)", truncate(u))
	}
	uidText, gidText, _ := strings.Cut(u, ":")
	if _, err := strconv.ParseUint(uidText, 10, 32); err != nil {
		return i18n.Errorf("usuário inválido: %q (use uid ou uid:gid, em números)", truncate(u))
	}
	if gidText != "" {
		if _, err := strconv.ParseUint(gidText, 10, 32); err != nil {
			return i18n.Errorf("usuário inválido: %q (use uid ou uid:gid, em números)", truncate(u))
		}
	}
	return nil
}

// validateFiles aplica os tetos dos arquivos e confere cada caminho: ele
// vira uma entrada do tar copiado para dentro do contêiner, e um "..", um
// caminho absoluto ou uma barra invertida sairiam da pasta de trabalho. Dois
// caminhos que diferem só na caixa são recusados porque viram o mesmo arquivo
// num disco que não distingue caixa (o checkout da pessoa no macOS e no
// Windows), e a exportação não voltaria igual.
func validateFiles(files []ServiceFile) error {
	if len(files) > MaxServiceFiles {
		return i18n.Errorf("o serviço pode ter até %d arquivos", MaxServiceFiles)
	}
	total := 0
	seen := make(map[string]bool, len(files))
	for _, f := range files {
		if !isValidFilePath(f.Path) {
			return i18n.Errorf("caminho de arquivo inválido: %q (relativo, com /, sem . nem .., sem \\ e com até %d bytes)", truncate(f.Path), MaxServiceFilePathBytes)
		}
		key := strings.ToLower(f.Path)
		if seen[key] {
			return i18n.Errorf("o arquivo %q aparece mais de uma vez", f.Path)
		}
		seen[key] = true
		if len(f.Content) > MaxServiceFileBytes {
			return i18n.Errorf("o arquivo %q passa do limite de %d MiB", f.Path, MaxServiceFileBytes>>20)
		}
		total += len(f.Content)
		if total > MaxServiceBytes {
			return i18n.Errorf("os arquivos do serviço passam do limite de %d MiB", MaxServiceBytes>>20)
		}
		if !utf8.ValidString(f.Content) {
			return i18n.Errorf("o arquivo %q não é texto UTF-8", f.Path)
		}
	}
	return checkFileAndDirConflicts(files)
}

// checkFileAndDirConflicts recusa o caminho que é arquivo de um e pasta de
// outro ("lib" e "lib/util.js"): a lista é plana, e nada impede a tela de
// criar os dois, mas o tar do contêiner e a pasta da construção não têm como
// guardar um nome que é as duas coisas — o serviço salvava com 200 e só
// falhava ao subir, longe do Salvar. A comparação ignora a caixa, pela mesma
// razão da repetição: "Lib" e "lib/util.js" se encontram num disco que não
// distingue caixa.
func checkFileAndDirConflicts(files []ServiceFile) error {
	byPath := make(map[string]string, len(files))
	for _, f := range files {
		byPath[strings.ToLower(f.Path)] = f.Path
	}
	for _, f := range files {
		key := strings.ToLower(f.Path)
		for i := strings.IndexByte(key, '/'); i >= 0; {
			if file, ok := byPath[key[:i]]; ok {
				return i18n.Errorf("o caminho %q é arquivo e também a pasta de %q: renomeie um dos dois", file, f.Path)
			}
			next := strings.IndexByte(key[i+1:], '/')
			if next < 0 {
				break
			}
			i += 1 + next
		}
	}
	return nil
}

// isValidFilePath aceita um caminho relativo com /, de segmentos não
// vazios, sem "." nem "..", sem \ e sem caractere de controle (que viraria
// uma linha a mais no console e na listagem).
func isValidFilePath(p string) bool {
	if p == "" || len(p) > MaxServiceFilePathBytes || strings.HasPrefix(p, "/") || strings.ContainsRune(p, '\\') || !utf8.ValidString(p) || hasControl(p) {
		return false
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// hasControl diz se o texto tem caractere de controle (o NUL inclusive).
func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// truncate corta o valor que volta numa mensagem de erro: ele veio de fora (um
// arquivo importado pode trazer um nome de megabytes) e a mensagem vai para a
// tela e para o log.
func truncate(s string) string {
	const limit = 64
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit]) + "…"
}

// ValidServiceFilePath informa se p é um caminho relativo válido para um
// arquivo de serviço em contêiner, reaproveitando as regras de validação de arquivos.
func ValidServiceFilePath(p string) bool { return isValidFilePath(p) }
