// Package postman lê e escreve formatos do Postman: coleção (v2.0/v2.1 na
// leitura, v2.1 na escrita), ambiente e variáveis globais, convertendo para a
// árvore portátil (internal/adapter/outbound/format/portable). A leitura é
// tolerante a campos polimórficos e itens inválidos viram portable.Warning.
package postman

import (
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Schemas de coleção que o Postman grava em info.schema. A exportação escreve
// sempre SchemaV21, com o host antigo: é a string que as ferramentas comparam
// inteira para reconhecer o formato.
const (
	SchemaV21 = "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"
	SchemaV20 = "https://schema.getpostman.com/json/collection/v2.0.0/collection.json"
)

// Limites da leitura. O arquivo vem de fora; sem eles, um documento pequeno de
// tanto aninhamento ou um com milhões de itens vazios custaria mais do que
// qualquer coleção real.
const (
	// MaxItems é quantos itens — pastas e requisições somadas — um arquivo
	// pode ter. Coleções reais grandes ficam na casa dos milhares.
	MaxItems = 100_000
	// MaxWarnings é quantos avisos uma leitura devolve. Passou disso, o resto
	// vira um aviso só com a contagem: mil frases não ajudam ninguém a
	// decidir nada, e cada uma custa memória.
	MaxWarnings = 500
)

// Códigos dos avisos da leitura. São estáveis: a interface, o MCP e os testes
// contam com eles; o texto da frase pode mudar.
const (
	// CodeItemInvalid: um item (pasta ou requisição) não pôde ser lido e foi
	// pulado; o resto do arquivo segue.
	CodeItemInvalid = "item.invalid"
	// CodeItemEmpty: um item sem "item" e sem "request" — nem pasta nem
	// requisição — foi pulado.
	CodeItemEmpty = "item.empty"
	// CodeItemRequestIgnored: um item com "item" e "request" ao mesmo tempo
	// virou pasta, como no Postman; o "request" dele foi ignorado.
	CodeItemRequestIgnored = "item.request-ignored"
	// CodeVariableInvalid: uma variável da coleção não pôde ser lida.
	CodeVariableInvalid = "variable.invalid"
	// CodeVariableDropped: variáveis de pasta ou de requisição, que existem
	// no schema mas o Postman não usa, não foram importadas.
	CodeVariableDropped = "variable.dropped"
	// CodeScriptsDropped: um script não foi importado — estava desligado,
	// vinha de um endereço (script.src) ou era de um evento desconhecido.
	CodeScriptsDropped = "script.dropped"
	// CodeScriptPackages: o script usa pacotes da biblioteca do Postman
	// (pm.require), que não existem fora dele.
	CodeScriptPackages = "script.packages"
	// CodeFileMissing: campo ou corpo de arquivo chegou sem o arquivo, que o
	// export do Postman não carrega.
	CodeFileMissing = "body.file-missing"
	// CodeBodyDisabled: o corpo estava desligado no Postman; o Resqui não tem
	// essa marca e vai enviá-lo.
	CodeBodyDisabled = "body.disabled"
	// CodeBodyPruned: requisição GET (ou HEAD, COPY, PURGE, UNLOCK) com corpo,
	// que o Postman descarta no envio e o Resqui envia.
	CodeBodyPruned = "body.pruned"
	// CodeBodyModeUnknown: modo de corpo que o Postman não define.
	CodeBodyModeUnknown = "body.mode-unknown"
	// CodeAuthUnsupported: tipo de autenticação desconhecido virou "sem
	// autenticação".
	CodeAuthUnsupported = "auth.unsupported"
	// CodeAuthParamDropped: parâmetro de autenticação que é estado interno do
	// Postman (o andamento do NTLM) e não credencial.
	CodeAuthParamDropped = "auth.param-dropped"
	// CodeBehaviorUnsupported: chave de protocolProfileBehavior sem
	// equivalente no Resqui.
	CodeBehaviorUnsupported = "behavior.unsupported"
	// CodeURLRawIgnored: o url.raw dizia uma coisa e os componentes outra;
	// valem os componentes, como no Postman.
	CodeURLRawIgnored = "url.raw-ignored"
	// CodeRequestUnsupported: proxy ou certificado declarados na requisição,
	// que no Resqui são configuração da máquina e não da coleção.
	CodeRequestUnsupported = "request.unsupported"
	// CodeExampleInvalid: um exemplo de resposta não pôde ser lido.
	CodeExampleInvalid = "example.invalid"
	// CodeExampleHeadersDropped: headers de enquadramento (Content-Length,
	// Content-Encoding...) saíram dos exemplos, porque descrevem o transporte
	// da resposta gravada e mentiriam sobre um corpo servido de novo.
	CodeExampleHeadersDropped = "example.headers-dropped"
	// CodeExampleCookiesDropped: os cookies de um exemplo não foram
	// importados.
	CodeExampleCookiesDropped = "example.cookies-dropped"
	// CodeRowUnnamed: linhas com valor e sem nome — header, campo de
	// formulário, variável — foram ignoradas: sem nome não há como enviá-las
	// nem referenciá-las.
	CodeRowUnnamed = "row.unnamed"
	// CodeDescriptionDropped: o item trazia descrição própria e outra em
	// request.description; ficou a da requisição.
	CodeDescriptionDropped = "description.dropped"
	// CodeWarningsTruncated: a leitura passou de MaxWarnings avisos.
	CodeWarningsTruncated = "warning.truncated"
)

// Códigos dos avisos da escrita: o que o formato do Postman não representa e
// por isso muda de forma ou fica de fora.
const (
	// CodeExportHeadersInherited: headers da coleção e das pastas foram
	// copiados para cada requisição, porque o Postman não tem headers
	// herdados.
	CodeExportHeadersInherited = "export.headers-inherited"
	// CodeExportCookies: os cookies da requisição viraram um header Cookie;
	// os desligados ficaram de fora.
	CodeExportCookies = "export.cookies"
	// CodeExportTimeout: o tempo limite não tem equivalente no arquivo.
	CodeExportTimeout = "export.timeout"
	// CodeExportHTTPVersion: o Postman só conhece o HTTP/1.x e o HTTP/2; o
	// HTTP/3 foi exportado como automática.
	CodeExportHTTPVersion = "export.http-version"
	// CodeExportFileContent: o conteúdo dos arquivos não viaja no arquivo.
	CodeExportFileContent = "export.file-content"
	// CodeExportEnvironments, CodeExportMocks, CodeExportServices e
	// CodeExportFlows: o que vive ao lado da coleção no Resqui e não cabe numa
	// coleção do Postman.
	CodeExportEnvironments = "export.environments"
	CodeExportMocks        = "export.mocks"
	// CodeExportServices: os serviços em contêiner (o servidor da pessoa atrás
	// da porta do mock); o Postman não tem onde guardar nem como rodar.
	CodeExportServices = "export.services"
	CodeExportFlows    = "export.flows"
)

// warnings junta os avisos de uma leitura ou escrita, com o teto de
// MaxWarnings. Nunca devolve lista nula: o JSON da resposta traz [] e não null.
//
// A frase de cada aviso nasce como erro do i18n (portable.NewWarning), com o
// formato e os argumentos: é o que deixa a API e a linha de comando a
// mostrarem no idioma de quem importou sem que a leitura receba o idioma.
type warnings struct {
	list     []portable.Warning
	overflow int
	// root é como a frase chama o nível de cima quando o aviso não tem
	// caminho: "Na coleção" numa leitura de coleção, "Na requisição" quando o
	// que se lê é uma requisição só. É um erro do i18n pelo mesmo motivo da
	// frase: entra nela como argumento e é traduzido junto.
	root error
}

// add acrescenta um aviso com a frase format. O formato é a chave do
// catálogo: chega aqui sempre literal.
func (w *warnings) add(code, path, format string, args ...any) {
	if len(w.list) >= MaxWarnings {
		w.overflow++
		return
	}
	w.addMsg(code, path, i18n.Errorf(format, args...))
}

// addMsg acrescenta um aviso com a frase já montada: é o caminho do singular
// e do plural, em que a escolha entre duas frases inteiras vem antes.
func (w *warnings) addMsg(code, path string, msg error) {
	if len(w.list) >= MaxWarnings {
		w.overflow++
		return
	}
	w.list = append(w.list, portable.NewWarning(code, path, msg))
}

func (w *warnings) result() []portable.Warning {
	out := w.list
	if out == nil {
		out = []portable.Warning{}
	}
	if w.overflow > 0 {
		out = append(out, portable.NewWarning(CodeWarningsTruncated, "",
			i18n.Errorf("Mais %d avisos foram omitidos.", w.overflow)))
	}
	return out
}

// where descreve o item de um aviso para a frase: o caminho entre aspas, ou o
// nível de cima ("Na coleção") quando o aviso não tem caminho. Volta como
// erro do i18n, que entra na frase pelo %s com o texto de sempre e é
// traduzido junto com ela; um adjunto de lugar no começo da frase cabe igual
// em inglês e em espanhol ("In %q, ...", "En %q, ...").
func (w *warnings) where(path string) error {
	if path != "" {
		return i18n.Errorf("Em %q", path)
	}
	if w.root != nil {
		return w.root
	}
	return i18n.New("Na coleção")
}
