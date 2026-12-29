package i18n

// O teste de cobertura é do pacote i18n_test: só de fora ele pode importar o
// catálogo, que importa este pacote. Estes nomes existem apenas nos testes.

// Rejection é uma entrada que Register não aceitou.
type Rejection = rejection

// Rejections devolve as recusas do catálogo do programa.
func Rejections() []Rejection { return defaultCatalog.rejected() }

// Translation busca uma entrada no catálogo do programa.
func Translation(l Locale, key string) (string, bool) { return defaultCatalog.lookup(l, key) }

// CheckTranslation é a conferência de verbos de Register.
func CheckTranslation(original, translation string) error {
	return checkTranslation(original, translation)
}
