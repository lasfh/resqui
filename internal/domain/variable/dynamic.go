package variable

import (
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"
)

// Generator produz as variáveis dinâmicas. O valor zero está pronto para uso;
// Rand e Now existem para os testes fixarem o resultado.
//
// Com Rand nulo, o mesmo Generator serve a várias goroutines ao mesmo tempo: a
// fonte global de math/rand/v2 aguenta isso. Com um Rand próprio, não — um
// *rand.Rand é de uma goroutine por vez.
type Generator struct {
	Rand *rand.Rand       // math/rand/v2; nil usa a fonte global
	Now  func() time.Time // nil usa time.Now
}

// Generate devolve o valor de uma variável dinâmica. Aceita o nome com ou sem "$".
//
// Cada chamada sorteia de novo — é daqui que sai o "um valor por ocorrência" do
// Postman. O nome diferencia maiúsculas ($randomIP existe, $randomIp não) e não
// é aparado; nome desconhecido devolve ok falso, e o marcador fica literal.
//
// O valor entra cru no texto, sem escape nenhum. Por isso tudo aqui evita o que
// quebraria um corpo JSON — aspas, barra invertida, quebra de linha —, com duas
// exceções em que a quebra de linha é a própria forma do valor:
// $randomLoremLines e $randomLoremParagraphs.
func (g *Generator) Generate(name string) (string, bool) {
	gen, ok := dynamicVars[strings.TrimPrefix(name, "$")]
	if !ok {
		return "", false
	}
	return gen(g), true
}

// DynamicNames lista as dinâmicas suportadas, com "$", em ordem alfabética.
//
// São as 118 do Postman. A ordem é a de slices.Sort — por byte, com maiúscula
// antes de minúscula —, e a lista é uma cópia: quem a recebe pode alterá-la.
func DynamicNames() []string {
	return slices.Clone(dynamicNames())
}

// dynamicNames monta e ordena a lista uma só vez; DynamicNames entrega
// cópias dela.
var dynamicNames = sync.OnceValue(func() []string {
	names := make([]string, 0, len(dynamicVars))
	for name := range dynamicVars {
		names = append(names, "$"+name)
	}
	slices.Sort(names)
	return names
})

// generatorFunc produz o valor de uma dinâmica com o acaso e o relógio do Generator.
type generatorFunc func(g *Generator) string

// dynamicVars é o registro das variáveis dinâmicas, pelo nome sem o "$" e nas 17
// categorias da documentação do Postman. Um teste confere as 118 chaves contra
// a lista de lá: variável nova entra aqui e na lista do teste.
var dynamicVars = map[string]generatorFunc{
	// Comuns (4)
	"guid":         (*Generator).guid,
	"timestamp":    (*Generator).timestamp,
	"isoTimestamp": (*Generator).isoTimestamp,
	"randomUUID":   (*Generator).guid,

	// Texto, números e cores (6)
	"randomAlphaNumeric": (*Generator).alphaNumeric,
	"randomBoolean":      pickFrom([]string{"true", "false"}),
	"randomInt":          (*Generator).randomInt,
	"randomColor":        pickFrom(colors),
	"randomHexColor":     (*Generator).hexColor,
	"randomAbbreviation": pickFrom(abbreviations),

	// Internet e endereços IP (8)
	"randomIP":         (*Generator).ipv4,
	"randomIPV6":       (*Generator).ipv6,
	"randomMACAddress": (*Generator).mac,
	"randomPassword":   (*Generator).password,
	"randomLocale":     pickFrom(locales),
	"randomUserAgent":  (*Generator).userAgent,
	"randomProtocol":   pickFrom(protocols),
	"randomSemver":     (*Generator).semver,

	// Nomes (5)
	"randomFirstName":  pickFrom(firstNames),
	"randomLastName":   pickFrom(lastNames),
	"randomFullName":   (*Generator).fullName,
	"randomNamePrefix": pickFrom(namePrefixes),
	"randomNameSuffix": pickFrom(nameSuffixes),

	// Profissão (4)
	"randomJobDescriptor": pickFrom(jobDescriptors),
	"randomJobArea":       pickFrom(jobAreas),
	"randomJobType":       pickFrom(jobTypes),
	"randomJobTitle":      joinPick(jobDescriptors, jobAreas, jobTypes),

	// Telefone, endereço e localização (9)
	"randomPhoneNumber":    (*Generator).phoneNumber,
	"randomPhoneNumberExt": (*Generator).phoneNumberExt,
	"randomCity":           (*Generator).city,
	"randomStreetName":     (*Generator).streetName,
	"randomStreetAddress":  (*Generator).streetAddress,
	"randomCountry":        pickFrom(countryNames),
	"randomCountryCode":    pickFrom(countryCodes),
	"randomLatitude":       (*Generator).latitude,
	"randomLongitude":      (*Generator).longitude,

	// Imagens (15)
	"randomAvatarImage":    (*Generator).avatar,
	"randomImageUrl":       fixed(imageBaseURL),
	"randomAbstractImage":  fixed(imageBaseURL + "/abstract"),
	"randomAnimalsImage":   fixed(imageBaseURL + "/animals"),
	"randomBusinessImage":  fixed(imageBaseURL + "/business"),
	"randomCatsImage":      fixed(imageBaseURL + "/cats"),
	"randomCityImage":      fixed(imageBaseURL + "/city"),
	"randomFoodImage":      fixed(imageBaseURL + "/food"),
	"randomNightlifeImage": fixed(imageBaseURL + "/nightlife"),
	"randomFashionImage":   fixed(imageBaseURL + "/fashion"),
	"randomPeopleImage":    fixed(imageBaseURL + "/people"),
	"randomNatureImage":    fixed(imageBaseURL + "/nature"),
	"randomSportsImage":    fixed(imageBaseURL + "/sports"),
	"randomTransportImage": fixed(imageBaseURL + "/transport"),
	"randomImageDataUri":   fixed(imageDataURI),

	// Finanças (10)
	"randomBankAccount":     (*Generator).bankAccount,
	"randomBankAccountName": (*Generator).bankAccountName,
	"randomCreditCardMask":  (*Generator).creditCardMask,
	"randomBankAccountBic":  (*Generator).bic,
	"randomBankAccountIban": (*Generator).iban,
	"randomTransactionType": pickFrom(transactionTypes),
	"randomCurrencyCode":    pickFrom(currencyCodes),
	"randomCurrencyName":    pickFrom(currencyNames),
	"randomCurrencySymbol":  pickFrom(currencySymbols),
	"randomBitcoin":         (*Generator).bitcoin,

	// Negócios (6)
	"randomCompanyName":   (*Generator).companyName,
	"randomCompanySuffix": pickFrom(companySuffixes),
	"randomBs":            joinPick(bsVerbs, bsAdjectives, bsNouns),
	"randomBsBuzz":        pickFrom(bsVerbs),
	"randomBsAdjective":   pickFrom(bsAdjectives),
	"randomBsNoun":        pickFrom(bsNouns),

	// Slogans (4)
	"randomCatchPhrase":           joinPick(catchPhraseAdjectives, catchPhraseDescriptors, catchPhraseNouns),
	"randomCatchPhraseAdjective":  pickFrom(catchPhraseAdjectives),
	"randomCatchPhraseDescriptor": pickFrom(catchPhraseDescriptors),
	"randomCatchPhraseNoun":       pickFrom(catchPhraseNouns),

	// Bancos de dados (4)
	"randomDatabaseColumn":    pickFrom(dbColumns),
	"randomDatabaseType":      pickFrom(dbTypes),
	"randomDatabaseCollation": pickFrom(dbCollations),
	"randomDatabaseEngine":    pickFrom(dbEngines),

	// Datas (5)
	"randomDateFuture": (*Generator).dateFuture,
	"randomDatePast":   (*Generator).datePast,
	"randomDateRecent": (*Generator).dateRecent,
	"randomWeekday":    pickFrom(weekdays),
	"randomMonth":      pickFrom(months),

	// Domínios, e-mails e nomes de usuário (7)
	"randomDomainSuffix": pickFrom(domainSuffixes),
	"randomDomainWord":   (*Generator).domainWord,
	"randomDomainName":   (*Generator).domainName,
	"randomUrl":          (*Generator).url,
	"randomUserName":     (*Generator).userName,
	"randomEmail":        (*Generator).email,
	"randomExampleEmail": (*Generator).exampleEmail,

	// Arquivos e diretórios (9)
	"randomFileExt":        pickFrom(mimeExts),
	"randomFileType":       pickFrom(mimeCategories),
	"randomMimeType":       pickFrom(mimeNames),
	"randomCommonFileType": pickFrom(commonCategories),
	"randomCommonFileExt":  (*Generator).commonFileExt,
	"randomFileName":       (*Generator).fileName,
	"randomCommonFileName": (*Generator).commonFileName,
	"randomDirectoryPath":  pickFrom(directories),
	"randomFilePath":       (*Generator).filePath,

	// Lojas (6)
	"randomPrice":            (*Generator).price,
	"randomProduct":          pickFrom(products),
	"randomProductAdjective": pickFrom(productAdjectives),
	"randomProductMaterial":  pickFrom(productMaterials),
	"randomProductName":      joinPick(productAdjectives, productMaterials, products),
	"randomDepartment":       pickFrom(departments),

	// Gramática (7)
	"randomNoun":      pickFrom(techNouns),
	"randomVerb":      pickFrom(techVerbs),
	"randomIngverb":   pickFrom(ingVerbs),
	"randomAdjective": pickFrom(techAdjectives),
	"randomWord":      (*Generator).word,
	"randomWords":     (*Generator).words,
	"randomPhrase":    (*Generator).phrase,

	// Lorem ipsum (9)
	"randomLoremWord":       pickFrom(lorem),
	"randomLoremWords":      (*Generator).loremWords,
	"randomLoremSlug":       (*Generator).loremSlug,
	"randomLoremSentence":   (*Generator).loremSentence,
	"randomLoremSentences":  (*Generator).loremSentences,
	"randomLoremParagraph":  (*Generator).loremParagraph,
	"randomLoremParagraphs": (*Generator).loremParagraphs,
	"randomLoremLines":      (*Generator).loremLines,
	"randomLoremText":       (*Generator).loremText,
}

// pickFrom faz o gerador que sorteia uma entrada de uma lista.
func pickFrom(list []string) generatorFunc {
	return func(g *Generator) string { return g.pick(list) }
}

// fixed faz o gerador que devolve sempre o mesmo texto.
func fixed(value string) generatorFunc {
	return func(*Generator) string { return value }
}

// joinPick faz o gerador que sorteia uma entrada de cada lista, na ordem, e as
// une com espaço: descritor, área e cargo viram "Senior Accounts Engineer".
func joinPick(lists ...[]string) generatorFunc {
	return func(g *Generator) string {
		parts := make([]string, len(lists))
		for i, list := range lists {
			parts[i] = g.pick(list)
		}
		return strings.Join(parts, " ")
	}
}

// ---- O acaso e o relógio ----
//
// Todo sorteio passa por estas funções, e nenhuma lê Rand ou Now sem conferir:
// é o que deixa o valor zero do Generator — e até um ponteiro nulo — pronto
// para uso.

func (g *Generator) intN(n int) int {
	if g != nil && g.Rand != nil {
		return g.Rand.IntN(n)
	}
	return rand.IntN(n)
}

func (g *Generator) int64N(n int64) int64 {
	if g != nil && g.Rand != nil {
		return g.Rand.Int64N(n)
	}
	return rand.Int64N(n)
}

func (g *Generator) now() time.Time {
	if g != nil && g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

// between sorteia um inteiro de low a high, os dois incluídos. É assim que o
// gerador original conta: "de 0 a 1000" são 1001 valores.
func (g *Generator) between(low, high int) int {
	return low + g.intN(high-low+1)
}

// pick sorteia uma entrada da lista.
func (g *Generator) pick(list []string) string {
	return list[g.intN(len(list))]
}

// char sorteia um byte do alfabeto.
func (g *Generator) char(alphabet string) byte {
	return alphabet[g.intN(len(alphabet))]
}

// sequence sorteia n caracteres do alfabeto.
func (g *Generator) sequence(alphabet string, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = g.char(alphabet)
	}
	return string(b)
}

// mask troca cada "#" do modelo por um dígito e cada "!" por um dígito de 2
// a 9; o resto fica como está. É a notação dos formatos de telefone do gerador
// original.
func (g *Generator) mask(pattern string) string {
	b := []byte(pattern)
	for i, c := range b {
		switch c {
		case '#':
			b[i] = g.char(digits)
		case '!':
			b[i] = g.char("23456789")
		}
	}
	return string(b)
}
