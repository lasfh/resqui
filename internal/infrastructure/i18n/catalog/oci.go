package catalog

import "github.com/lasfh/resqui/internal/domain/i18n"

// Mensagens de internal/adapter/outbound/oci (motor Docker/Podman dos serviços
// em contêiner).
func init() {
	i18n.Register(i18n.En, map[string]string{
		"escrever as variáveis do serviço: %w":                                                              "write the service variables: %w",
		"escrever as variáveis do serviço: o nome %q é inválido":                                            "write the service variables: the name %q is invalid",
		"escrever as variáveis do serviço: o valor de %s tem quebra de linha ou NUL":                        "write the service variables: the value of %s has a line break or NUL",
		"ler a porta publicada do serviço %s: saída inesperada (%s)":                                        "read the published port for service %s: unexpected output (%s)",
		"ler as imagens dos serviços: saída inesperada (%s)":                                                "read the service images: unexpected output (%s)",
		"ler o image inspect: saída inesperada (%s)":                                                        "read the image inspect: unexpected output (%s)",
		"montar os arquivos do serviço: %w":                                                                 "build the service files: %w",
		"montar os arquivos do serviço: a pasta de trabalho %q tem de ser absoluta, limpa e diferente de /": "build the service files: the working directory %q must be absolute, clean and other than /",
		"montar os arquivos do serviço: o caminho %q aparece mais de uma vez":                               "build the service files: the path %q appears more than once",
		"montar os arquivos do serviço: o caminho %q é arquivo e pasta ao mesmo tempo":                      "build the service files: the path %q is both a file and a folder",
		"montar os arquivos do serviço: o caminho %q é inválido":                                            "build the service files: the path %q is invalid",
		"o %s aponta para outra máquina (%s)":                                                               "%s points to another machine (%s)",
		"o %s está no modo de contêineres Windows":                                                          "%s is in Windows containers mode",
		"o %s não está rodando":                                                                             "%s is not running",
		"o %s não respondeu a tempo":                                                                        "%s did not respond in time",
		"o %s recusou o contêiner (%s)":                                                                     "%s refused the container (%s)",
		"o Docker e o Podman não foram encontrados neste computador":                                        "Docker and Podman were not found on this computer",
		"o seu usuário não tem permissão para usar o %s":                                                    "your user does not have permission to use %s",
		"preparar o buildx: %w":                                                                             "prepare buildx: %w",
	})
	i18n.Register(i18n.Es, map[string]string{
		"escrever as variáveis do serviço: %w":                                                              "escribir las variables del servicio: %w",
		"escrever as variáveis do serviço: o nome %q é inválido":                                            "escribir las variables del servicio: el nombre %q no es válido",
		"escrever as variáveis do serviço: o valor de %s tem quebra de linha ou NUL":                        "escribir las variables del servicio: el valor de %s tiene un salto de línea o NUL",
		"ler a porta publicada do serviço %s: saída inesperada (%s)":                                        "leer el puerto publicado del servicio %s: salida inesperada (%s)",
		"ler as imagens dos serviços: saída inesperada (%s)":                                                "leer las imágenes de los servicios: salida inesperada (%s)",
		"ler o image inspect: saída inesperada (%s)":                                                        "leer el image inspect: salida inesperada (%s)",
		"montar os arquivos do serviço: %w":                                                                 "armar los archivos del servicio: %w",
		"montar os arquivos do serviço: a pasta de trabalho %q tem de ser absoluta, limpa e diferente de /": "armar los archivos del servicio: la carpeta de trabajo %q tiene que ser absoluta, limpia y distinta de /",
		"montar os arquivos do serviço: o caminho %q aparece mais de uma vez":                               "armar los archivos del servicio: la ruta %q aparece más de una vez",
		"montar os arquivos do serviço: o caminho %q é arquivo e pasta ao mesmo tempo":                      "armar los archivos del servicio: la ruta %q es archivo y carpeta a la vez",
		"montar os arquivos do serviço: o caminho %q é inválido":                                            "armar los archivos del servicio: la ruta %q no es válida",
		"o %s aponta para outra máquina (%s)":                                                               "%s apunta a otra máquina (%s)",
		"o %s está no modo de contêineres Windows":                                                          "%s está en el modo de contenedores Windows",
		"o %s não está rodando":                                                                             "%s no está en ejecución",
		"o %s não respondeu a tempo":                                                                        "%s no respondió a tiempo",
		"o %s recusou o contêiner (%s)":                                                                     "%s rechazó el contenedor (%s)",
		"o Docker e o Podman não foram encontrados neste computador":                                        "no se encontraron Docker ni Podman en este equipo",
		"o seu usuário não tem permissão para usar o %s":                                                    "tu usuario no tiene permiso para usar %s",
		"preparar o buildx: %w":                                                                             "preparar buildx: %w",
	})
}
