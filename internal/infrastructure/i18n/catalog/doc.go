// Package catalog guarda as traduções das mensagens do servidor, um arquivo
// por pacote de origem. Não exporta nada: cada arquivo registra as suas no
// init, e quem quer o programa traduzido o importa em branco —
//
//	import _ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
//
// — como cmd/resqui e os testes que conferem uma resposta traduzida. Sem o
// import tudo continua funcionando, em português.
//
// # O arquivo de um pacote
//
// O arquivo de internal/<pacote> (ou cmd/<pacote>) se chama <pacote>.go, com o
// nome do último diretório do caminho: o de internal/adapter/outbound/sqlite é
// sqlite.go. Três camadas agrupam seus subpacotes em um único arquivo para
// evitar colisão de nomes: internal/domain (domain.go), internal/application
// (application.go) e internal/adapter/inbound/http/handler (handler.go).
//
// O arquivo tem exatamente esta forma, lida pelo teste de cobertura via go/ast:
//
//	package catalog
//
//	import "github.com/lasfh/resqui/internal/domain/i18n"
//
//	// Mensagens de internal/adapter/outbound/httpclient.
//	func init() {
//		i18n.Register(i18n.En, map[string]string{
//			"abrir %q: %w":   "open %q: %w",
//			"%[1]s de %[2]s": "%[2]s's %[1]s",
//		})
//		i18n.Register(i18n.Es, map[string]string{
//			"abrir %q: %w":   "abrir %q: %w",
//			"%[1]s de %[2]s": "%[1]s de %[2]s",
//		})
//	}
//
// Regras de uma entrada:
//
//   - chave e valor são literais de texto (ou soma de literais); a chave deve
//     bater com o texto passado a i18n.Errorf, i18n.T, i18n.Tc ou i18n.New
//     (incluindo literais, constantes ou ajudantes não exportados do pacote);
//   - mesmos verbos e argumentos do original (índices explícitos como %[2]s
//     permitem reordenar; %w continua %w);
//   - todo texto i18n precisa de entrada em en e es, e não pode haver sobras;
//   - a mesma chave em dois arquivos precisa ter a mesma tradução;
//   - frase curta, minúscula no início de erros, sem ponto final, inglês
//     americano e espanhol neutro ("tú").
//
// Para um quarto idioma: adicione a constante e o Parse em internal/domain/i18n
// e um bloco Register a mais em cada arquivo.
//
// # A cobrança
//
// A existência do arquivo liga, no teste de cobertura, a verificação de
// fmt.Errorf e errors.New com texto em português. Enquanto a conversão do
// pacote não termina, a diretiva //i18n:parcial sozinha em uma linha troca a
// falha por aviso em go test -v. Textos que não devem ser traduzidos levam
// //i18n:keep na mesma linha ou na linha anterior, com o motivo.
//
// Para conferir só um pacote:
//
//	go test ./internal/domain/i18n -run 'TestCoverage/^httpclient$'
package catalog
