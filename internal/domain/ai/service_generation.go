package ai

// Tipos para geração assistida de serviços em contêiner no modo preset.
// O modelo devolve apenas arquivos; imagem, comando, porta, prefixo, memória e
// rede vêm da predefinição (serviço novo) ou do serviço salvo (revisão).

// MaxServiceGenerationConsoleBytes é o teto das linhas do console que a tela
// manda numa revisão: 32 KiB. Passando, fica o fim — a falha mora nas
// últimas linhas.
const MaxServiceGenerationConsoleBytes = 32 << 10

// ServiceGeneration, presente no pedido, faz a geração devolver um servidor
// (os arquivos de um serviço em contêiner no modo preset) em vez de mocks com
// código.
type ServiceGeneration struct {
	// ServiceID é o serviço desta coleção a rever; vazio é um serviço novo.
	ServiceID string `json:"serviceId,omitempty"`
	// Preset é a linguagem escolhida para um serviço novo; vazio deixa o
	// modelo escolher entre as cinco. Na revisão vale a do serviço, e este
	// campo é ignorado.
	Preset string `json:"preset,omitempty"`
	// Console são as últimas linhas do console do serviço, como a tela as
	// mostra ("[stderr] texto"), só na revisão. Até
	// MaxServiceGenerationConsoleBytes; passando, fica o fim.
	Console string `json:"console,omitempty"`
}

// GeneratedService é o servidor do rascunho: só os arquivos que o modelo
// escreveu ou mandou remover. O resto do serviço vem da predefinição, na
// tela.
type GeneratedService struct {
	// ServiceID é o serviço revisto; vazio é um serviço novo.
	ServiceID string `json:"serviceId"`
	// Preset é a linguagem do servidor (a escolhida, a inferida ou a do
	// serviço revisto).
	Preset string `json:"preset"`
	// Name é o nome que o modelo propôs, já normalizado para a regra do nome
	// de serviço; vazio na revisão. A tela ainda o torna livre na coleção.
	Name  string                 `json:"name"`
	Files []GeneratedServiceFile `json:"files"`
	// Remove são os caminhos de arquivos atuais a apagar: só os que existem
	// hoje, e só na revisão.
	Remove []string `json:"remove"`
}

// GeneratedServiceFile é um arquivo do rascunho (caminho relativo e conteúdo).
// Não há conferência de sintaxe: erros reais aparecem no console do serviço.
type GeneratedServiceFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}
