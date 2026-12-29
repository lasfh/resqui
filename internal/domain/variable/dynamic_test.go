package variable

import (
	"encoding/json"
	"math/big"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
	"uuid"
)

// fixedNow é o relógio dos testes. Cai na segunda metade de um segundo de
// propósito: é onde $timestamp, que arredonda, difere de um que truncasse.
var fixedNow = time.Date(2026, 12, 11, 16, 18, 11, 521_000_000, time.UTC)

// fixedGenerator devolve um Generator com acaso e relógio determinados.
func fixedGenerator(seed uint64) *Generator {
	return &Generator{
		Rand: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)),
		Now:  func() time.Time { return fixedNow },
	}
}

// mustGenerate é Generate para um nome que tem de existir.
func mustGenerate(t *testing.T, g *Generator, name string) string {
	t.Helper()
	v, ok := g.Generate(name)
	if !ok {
		t.Fatalf("%s devia existir", name)
	}
	return v
}

// iterations é quantas vezes cada dinâmica é sorteada nos testes de forma:
// basta para todo ramo de todo gerador aparecer.
const iterations = 400

// postmanDynamicVars é a lista de postman-collection 5.3.1
// (lib/superstring/dynamic-variables.js), nas 17 categorias em que a
// documentação do Postman a apresenta ("Dynamic variables"). É a régua: o
// registro do pacote tem de ter exatamente estes nomes.
var postmanDynamicVars = []struct {
	category string
	names    []string
}{
	{"Comuns", []string{"$guid", "$timestamp", "$isoTimestamp", "$randomUUID"}},
	{"Texto, números e cores", []string{
		"$randomAlphaNumeric", "$randomBoolean", "$randomInt", "$randomColor",
		"$randomHexColor", "$randomAbbreviation",
	}},
	{"Internet e endereços IP", []string{
		"$randomIP", "$randomIPV6", "$randomMACAddress", "$randomPassword",
		"$randomLocale", "$randomUserAgent", "$randomProtocol", "$randomSemver",
	}},
	{"Nomes", []string{
		"$randomFirstName", "$randomLastName", "$randomFullName",
		"$randomNamePrefix", "$randomNameSuffix",
	}},
	{"Profissão", []string{
		"$randomJobDescriptor", "$randomJobArea", "$randomJobType", "$randomJobTitle",
	}},
	{"Telefone, endereço e localização", []string{
		"$randomPhoneNumber", "$randomPhoneNumberExt", "$randomCity", "$randomStreetName",
		"$randomStreetAddress", "$randomCountry", "$randomCountryCode",
		"$randomLatitude", "$randomLongitude",
	}},
	{"Imagens", []string{
		"$randomAvatarImage", "$randomImageUrl", "$randomAbstractImage", "$randomAnimalsImage",
		"$randomBusinessImage", "$randomCatsImage", "$randomCityImage", "$randomFoodImage",
		"$randomNightlifeImage", "$randomFashionImage", "$randomPeopleImage",
		"$randomNatureImage", "$randomSportsImage", "$randomTransportImage",
		"$randomImageDataUri",
	}},
	{"Finanças", []string{
		"$randomBankAccount", "$randomBankAccountName", "$randomCreditCardMask",
		"$randomBankAccountBic", "$randomBankAccountIban", "$randomTransactionType",
		"$randomCurrencyCode", "$randomCurrencyName", "$randomCurrencySymbol", "$randomBitcoin",
	}},
	{"Negócios", []string{
		"$randomCompanyName", "$randomCompanySuffix", "$randomBs", "$randomBsBuzz",
		"$randomBsAdjective", "$randomBsNoun",
	}},
	{"Slogans", []string{
		"$randomCatchPhrase", "$randomCatchPhraseAdjective",
		"$randomCatchPhraseDescriptor", "$randomCatchPhraseNoun",
	}},
	{"Bancos de dados", []string{
		"$randomDatabaseColumn", "$randomDatabaseType",
		"$randomDatabaseCollation", "$randomDatabaseEngine",
	}},
	{"Datas", []string{
		"$randomDateFuture", "$randomDatePast", "$randomDateRecent",
		"$randomWeekday", "$randomMonth",
	}},
	{"Domínios, e-mails e nomes de usuário", []string{
		"$randomDomainSuffix", "$randomDomainWord", "$randomDomainName", "$randomUrl",
		"$randomUserName", "$randomEmail", "$randomExampleEmail",
	}},
	{"Arquivos e diretórios", []string{
		"$randomFileExt", "$randomFileType", "$randomMimeType", "$randomCommonFileType",
		"$randomCommonFileExt", "$randomFileName", "$randomCommonFileName",
		"$randomDirectoryPath", "$randomFilePath",
	}},
	{"Lojas", []string{
		"$randomPrice", "$randomProduct", "$randomProductAdjective",
		"$randomProductMaterial", "$randomProductName", "$randomDepartment",
	}},
	{"Gramática", []string{
		"$randomNoun", "$randomVerb", "$randomIngverb", "$randomAdjective",
		"$randomWord", "$randomWords", "$randomPhrase",
	}},
	{"Lorem ipsum", []string{
		"$randomLoremWord", "$randomLoremWords", "$randomLoremSlug", "$randomLoremSentence",
		"$randomLoremSentences", "$randomLoremParagraph", "$randomLoremParagraphs",
		"$randomLoremLines", "$randomLoremText",
	}},
}

// postmanDynamicNames achata a lista acima.
func postmanDynamicNames() []string {
	var names []string
	for _, c := range postmanDynamicVars {
		names = append(names, c.names...)
	}
	return names
}

func TestDynamicNamesMatchesPostman118(t *testing.T) {
	want := postmanDynamicNames()
	if len(want) != 118 {
		t.Fatalf("a lista do teste tem %d nomes; a do Postman tem 118", len(want))
	}
	if len(postmanDynamicVars) != 17 {
		t.Fatalf("a lista do teste tem %d categorias; a do Postman tem 17", len(postmanDynamicVars))
	}
	// Quantas a documentação lista em cada categoria, na ordem de lá.
	totals := []int{4, 6, 8, 5, 4, 9, 15, 10, 6, 4, 4, 5, 7, 9, 6, 7, 9}
	for i, c := range postmanDynamicVars {
		if len(c.names) != totals[i] {
			t.Errorf("a categoria %q tem %d nomes no teste; na documentação são %d", c.category, len(c.names), totals[i])
		}
	}
	slices.Sort(want)
	if dups := len(want) - len(slices.Compact(slices.Clone(want))); dups != 0 {
		t.Fatalf("a lista do teste repete %d nomes", dups)
	}

	got := DynamicNames()
	if len(got) != 118 {
		t.Errorf("DynamicNames tem %d nomes, quer 118", len(got))
	}
	for _, name := range want {
		if !slices.Contains(got, name) {
			t.Errorf("falta %s", name)
		}
	}
	for _, name := range got {
		if !slices.Contains(want, name) {
			t.Errorf("%s não é uma dinâmica do Postman", name)
		}
		if !strings.HasPrefix(name, "$") {
			t.Errorf("%s devia começar com $", name)
		}
	}
	if !slices.IsSorted(got) {
		t.Error("DynamicNames devia vir em ordem alfabética")
	}
}

func TestDynamicNamesReturnsCopy(t *testing.T) {
	first := DynamicNames()
	first[0] = "estragado"
	if DynamicNames()[0] == "estragado" {
		t.Error("alterar a lista devolvida mudou a do pacote")
	}
}

func TestGenerateAcceptsNameWithAndWithoutDollar(t *testing.T) {
	g := fixedGenerator(1)
	for _, name := range DynamicNames() {
		if _, ok := g.Generate(name); !ok {
			t.Errorf("Generate(%q) não achou", name)
		}
		if _, ok := g.Generate(strings.TrimPrefix(name, "$")); !ok {
			t.Errorf("Generate(%q) não achou", strings.TrimPrefix(name, "$"))
		}
	}
}

func TestGenerateRejectsUnknownName(t *testing.T) {
	g := fixedGenerator(1)
	for _, name := range []string{
		"", "$", "$$guid", "$randomIp", "$GUID", "$Guid", " $guid", "$guid ",
		"$random", "$randomInt2", "host", "{{$guid}}", "$randomIPv6",
	} {
		if v, ok := g.Generate(name); ok || v != "" {
			t.Errorf("Generate(%q) = %q, %v; quer vazio e falso", name, v, ok)
		}
	}
}

func TestZeroAndNilGeneratorReady(t *testing.T) {
	var nilGen *Generator
	for _, g := range []*Generator{{}, nilGen} {
		for _, name := range DynamicNames() {
			v, ok := g.Generate(name)
			if !ok {
				t.Errorf("%s não foi gerada", name)
			}
			if v == "" {
				t.Errorf("%s saiu vazia", name)
			}
		}
	}
	// Sem relógio fixado, vale o da máquina.
	before := time.Now().Unix()
	ts, err := strconv.ParseInt(mustGenerate(t, &Generator{}, "$timestamp"), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	if ts < before || ts > time.Now().Unix()+1 {
		t.Errorf("$timestamp = %d, fora do relógio da máquina (%d)", ts, before)
	}
	// Sem fonte fixada, o UUID vem do pacote uuid e tem de ser um v4 de verdade.
	if !uuidV4.MatchString(mustGenerate(t, nilGen, "$guid")) {
		t.Error("$guid sem fonte própria não é um UUID v4")
	}
}

func TestGeneratorSameSeedRepeatsValues(t *testing.T) {
	sequence := func(seed uint64) []string {
		g := fixedGenerator(seed)
		var out []string
		for range 3 {
			for _, name := range DynamicNames() {
				v, _ := g.Generate(name)
				out = append(out, v)
			}
		}
		return out
	}
	a, b := sequence(42), sequence(42)
	if !slices.Equal(a, b) {
		t.Error("a mesma semente devia dar a mesma sequência")
	}
	if slices.Equal(a, sequence(43)) {
		t.Error("sementes diferentes deram a mesma sequência")
	}
}

func TestGeneratorGlobalRandConcurrentUse(t *testing.T) {
	// O que este teste prova, ele prova com -race: nenhum estado compartilhado
	// é escrito durante a geração.
	g := &Generator{}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				for _, name := range DynamicNames() {
					if _, ok := g.Generate(name); !ok {
						t.Errorf("%s não foi gerada", name)
						return
					}
				}
			}
		}()
	}
	wg.Wait()
}

// ---- A forma de cada uma ----

const (
	// loremSentenceRe é uma frase de lorem: de três a dez palavras, inicial
	// maiúscula e ponto final.
	loremSentenceRe = `[A-Z][a-z]*( [a-z]+){2,9}\.`
	// loremParagraphRe são de três a seis frases separadas por espaço.
	loremParagraphRe  = loremSentenceRe + `( ` + loremSentenceRe + `){2,5}`
	nameWordRe        = `[A-Z][a-z]+`
	userNameRe        = nameWordRe + `(\d{1,2}|[._]` + nameWordRe + `\d{0,2})`
	fileNameRe        = `[a-z0-9_]+\.[a-z0-9]+`
	directoryRe       = `(/[A-Za-z0-9+]+)+`
	dateRe            = `(Sun|Mon|Tue|Wed|Thu|Fri|Sat) (Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec) \d{2} \d{4} \d{2}:\d{2}:\d{2} GMT\+0000 \(Coordinated Universal Time\)`
	namePrefixRe      = `(Mr\.|Mrs\.|Ms\.|Miss|Dr\.)`
	nameSuffixRe      = `(Jr\.|Sr\.|I|II|III|IV|V|MD|DDS|PhD|DVM)`
	companySuffixRe   = `(Inc|and Sons|LLC|Group)`
	tldRe             = `(com|biz|info|name|net|org)`
	catchPhraseAdjRe  = `[A-Z][a-z]+(-[a-z]+)?`
	catchPhraseDescRe = `(24/7|[a-z]+([ -][a-z]+)?)`
	oneOrTwoWordsRe   = `[a-z]+( [a-z]+)?`
	bsRe              = `[a-z]+(-[a-z]+)*`
)

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// dynamicPatterns descreve, por expressão regular, o valor de cada dinâmica: o que a
// documentação do Postman promete e o gerador original entrega. Toda dinâmica
// tem de estar aqui.
var dynamicPatterns = map[string]string{
	// Comuns
	"$guid":         uuidV4.String(),
	"$timestamp":    `^\d{10}$`,
	"$isoTimestamp": `^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`,
	"$randomUUID":   uuidV4.String(),

	// Texto, números e cores
	"$randomAlphaNumeric": `^[0-9a-z]$`,
	"$randomBoolean":      `^(true|false)$`,
	"$randomInt":          `^(0|[1-9]\d{0,2}|1000)$`,
	"$randomColor":        `^` + oneOrTwoWordsRe + `$`,
	"$randomHexColor":     `^#[0-9a-f]{6}$`,
	"$randomAbbreviation": `^[A-Z]{2,4}$`,

	// Internet e endereços IP
	"$randomIP":         `^\d{1,3}(\.\d{1,3}){3}$`,
	"$randomIPV6":       `^[0-9a-f]{4}(:[0-9a-f]{4}){7}$`,
	"$randomMACAddress": `^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`,
	"$randomPassword":   `^[A-Za-z0-9_]{15}$`,
	"$randomLocale":     `^[a-z]{2,3}$`,
	"$randomUserAgent":  `^(Mozilla/5\.0|Opera/9\.\d{2}) \([^()]+\)( [^"\\]+)?$`,
	"$randomProtocol":   `^https?$`,
	"$randomSemver":     `^\d\.\d\.\d$`,

	// Nomes
	"$randomFirstName":  `^` + nameWordRe + `$`,
	"$randomLastName":   `^` + nameWordRe + `$`,
	"$randomFullName":   `^(` + namePrefixRe + ` )?` + nameWordRe + ` ` + nameWordRe + `( ` + nameSuffixRe + `)?$`,
	"$randomNamePrefix": `^` + namePrefixRe + `$`,
	"$randomNameSuffix": `^` + nameSuffixRe + `$`,

	// Profissão
	"$randomJobDescriptor": `^` + nameWordRe + `$`,
	"$randomJobArea":       `^` + nameWordRe + `$`,
	"$randomJobType":       `^` + nameWordRe + `$`,
	"$randomJobTitle":      `^` + nameWordRe + ` ` + nameWordRe + ` ` + nameWordRe + `$`,

	// Telefone, endereço e localização
	"$randomPhoneNumber":    `^[2-9]\d{2}-[2-9]\d{2}-\d{4}$`,
	"$randomPhoneNumberExt": `^[1-9]\d?-[2-9]\d{2}-[2-9]\d{2}-\d{4}$`,
	"$randomCity":           `^((North|East|West|South|New|Lake|Port) )?` + nameWordRe + `$`,
	"$randomStreetName":     `^` + nameWordRe + ` ` + nameWordRe + `$`,
	"$randomStreetAddress":  `^\d{3,5} ` + nameWordRe + ` ` + nameWordRe + `$`,
	"$randomCountry":        `^[A-Z][a-z]+( [A-Za-z]+)*$`,
	"$randomCountryCode":    `^[A-Z]{2}$`,
	"$randomLatitude":       `^-?\d{1,2}\.\d{4}$`,
	"$randomLongitude":      `^-?\d{1,3}\.\d{4}$`,

	// Imagens
	"$randomAvatarImage":    `^https://(cloudflare-ipfs\.com/ipfs/Qmd3W5DuhgHirLHGVixi6V76LhCkZUz6pnFt5AJBiyvHye/avatar/\d{1,4}\.jpg|avatars\.githubusercontent\.com/u/\d{1,9})$`,
	"$randomImageUrl":       `^http://placeimg\.com/640/480$`,
	"$randomAbstractImage":  `^http://placeimg\.com/640/480/abstract$`,
	"$randomAnimalsImage":   `^http://placeimg\.com/640/480/animals$`,
	"$randomBusinessImage":  `^http://placeimg\.com/640/480/business$`,
	"$randomCatsImage":      `^http://placeimg\.com/640/480/cats$`,
	"$randomCityImage":      `^http://placeimg\.com/640/480/city$`,
	"$randomFoodImage":      `^http://placeimg\.com/640/480/food$`,
	"$randomNightlifeImage": `^http://placeimg\.com/640/480/nightlife$`,
	"$randomFashionImage":   `^http://placeimg\.com/640/480/fashion$`,
	"$randomPeopleImage":    `^http://placeimg\.com/640/480/people$`,
	"$randomNatureImage":    `^http://placeimg\.com/640/480/nature$`,
	"$randomSportsImage":    `^http://placeimg\.com/640/480/sports$`,
	"$randomTransportImage": `^http://placeimg\.com/640/480/transport$`,
	"$randomImageDataUri":   `^data:image/svg\+xml;charset=UTF-8,%3Csvg%20[A-Za-z0-9%._-]+%3C%2Fsvg%3E$`,

	// Finanças
	"$randomBankAccount":     `^[1-9]\d{7}$`,
	"$randomBankAccountName": `^` + nameWordRe + `( ` + nameWordRe + `)? Account$`,
	"$randomCreditCardMask":  `^[1-9]\d{3}$`,
	"$randomBankAccountBic":  `^[A-Z]{3}[AEIOU][A-Z]{2}[A-Z]1([A-Z][AEIOU][A-Z]|\d{3})?$`,
	"$randomBankAccountIban": `^[A-Z]{2}\d{2}[A-Z0-9]{11,27}$`,
	"$randomTransactionType": `^(deposit|withdrawal|payment|invoice)$`,
	"$randomCurrencyCode":    `^[A-Z]{3}$`,
	"$randomCurrencyName":    `^[A-Z][A-Za-z]+( [A-Z][a-z]+)*$`,
	"$randomCurrencySymbol":  `^\S{1,3}$`,
	"$randomBitcoin":         `^[13][1-9A-HJ-NP-Za-km-z]{24,33}$`,

	// Negócios
	"$randomCompanyName":   `^` + nameWordRe + `( ` + companySuffixRe + `| - ` + nameWordRe + `|, ` + nameWordRe + ` and ` + nameWordRe + `)$`,
	"$randomCompanySuffix": `^` + companySuffixRe + `$`,
	"$randomBs":            `^` + bsRe + ` ` + bsRe + ` ` + bsRe + `( [a-z]+)?$`,
	"$randomBsBuzz":        `^` + bsRe + `$`,
	"$randomBsAdjective":   `^` + bsRe + `$`,
	"$randomBsNoun":        `^` + bsRe + `( [a-z]+)?$`,

	// Slogans
	"$randomCatchPhrase":           `^` + catchPhraseAdjRe + ` ` + catchPhraseDescRe + ` ` + oneOrTwoWordsRe + `$`,
	"$randomCatchPhraseAdjective":  `^` + catchPhraseAdjRe + `$`,
	"$randomCatchPhraseDescriptor": `^` + catchPhraseDescRe + `$`,
	"$randomCatchPhraseNoun":       `^` + oneOrTwoWordsRe + `$`,

	// Bancos de dados
	"$randomDatabaseColumn":    `^[a-z]+(At)?$`,
	"$randomDatabaseType":      `^[a-z]+$`,
	"$randomDatabaseCollation": `^[a-z0-9]+(_[a-z]+)+$`,
	"$randomDatabaseEngine":    `^[A-Za-z]+$`,

	// Datas
	"$randomDateFuture": `^` + dateRe + `$`,
	"$randomDatePast":   `^` + dateRe + `$`,
	"$randomDateRecent": `^` + dateRe + `$`,
	"$randomWeekday":    `^(Sunday|Monday|Tuesday|Wednesday|Thursday|Friday|Saturday)$`,
	"$randomMonth":      `^(January|February|March|April|May|June|July|August|September|October|November|December)$`,

	// Domínios, e-mails e nomes de usuário
	"$randomDomainSuffix": `^` + tldRe + `$`,
	"$randomDomainWord":   `^[a-z]+$`,
	"$randomDomainName":   `^[a-z]+\.` + tldRe + `$`,
	"$randomUrl":          `^https?://[a-z]+\.` + tldRe + `$`,
	"$randomUserName":     `^` + userNameRe + `$`,
	"$randomEmail":        `^` + userNameRe + `@(gmail|yahoo|hotmail)\.com$`,
	"$randomExampleEmail": `^` + userNameRe + `@example\.(org|com|net)$`,

	// Arquivos e diretórios
	"$randomFileExt":        `^[a-z0-9]+$`,
	"$randomFileType":       `^[a-z]+(-[a-z]+)?$`,
	"$randomMimeType":       `^[a-z]+(-[a-z]+)?/[a-z0-9.+-]+$`,
	"$randomCommonFileType": `^(video|audio|image|text|application)$`,
	"$randomCommonFileExt":  `^[a-z0-9]+$`,
	"$randomFileName":       `^` + fileNameRe + `$`,
	"$randomCommonFileName": `^` + fileNameRe + `$`,
	"$randomDirectoryPath":  `^` + directoryRe + `$`,
	"$randomFilePath":       `^` + directoryRe + `/` + fileNameRe + `$`,

	// Lojas
	"$randomPrice":            `^(0|[1-9]\d{0,3})\.\d{2}$`,
	"$randomProduct":          `^` + nameWordRe + `$`,
	"$randomProductAdjective": `^` + nameWordRe + `$`,
	"$randomProductMaterial":  `^` + nameWordRe + `$`,
	"$randomProductName":      `^` + nameWordRe + ` ` + nameWordRe + ` ` + nameWordRe + `$`,
	"$randomDepartment":       `^` + nameWordRe + `$`,

	// Gramática
	"$randomNoun":      `^` + oneOrTwoWordsRe + `$`,
	"$randomVerb":      `^` + oneOrTwoWordsRe + `$`,
	"$randomIngverb":   `^[a-z]+ing( up)?$`,
	"$randomAdjective": `^[a-z0-9]+([ -][a-z]+)?$`,
	"$randomWord":      `^\S+$`,
	"$randomWords":     `^\S+( \S+){1,4}$`,
	"$randomPhrase":    `^[A-Z][A-Za-z0-9 ,-]+!$`,

	// Lorem ipsum
	"$randomLoremWord":       `^[a-z]+$`,
	"$randomLoremWords":      `^[a-z]+ [a-z]+ [a-z]+$`,
	"$randomLoremSlug":       `^[a-z]+-[a-z]+-[a-z]+$`,
	"$randomLoremSentence":   `^` + loremSentenceRe + `$`,
	"$randomLoremSentences":  `^` + loremSentenceRe + `( ` + loremSentenceRe + `){1,5}$`,
	"$randomLoremParagraph":  `^` + loremParagraphRe + `$`,
	"$randomLoremParagraphs": `^` + loremParagraphRe + "\n \r" + loremParagraphRe + "\n \r" + loremParagraphRe + `$`,
	"$randomLoremLines":      `^` + loremSentenceRe + `(` + "\n" + loremSentenceRe + `){0,4}$`,
	"$randomLoremText":       `^([a-z]+|[a-z]+ [a-z]+ [a-z]+|` + loremSentenceRe + `( ` + loremSentenceRe + `){0,5})$`,
}

func TestGenerateMatchesDynamicPatterns(t *testing.T) {
	for _, name := range DynamicNames() {
		if _, ok := dynamicPatterns[name]; !ok {
			t.Errorf("%s não tem forma descrita no teste", name)
		}
	}
	for _, category := range postmanDynamicVars {
		t.Run(category.category, func(t *testing.T) {
			g := fixedGenerator(2026)
			for _, name := range category.names {
				pattern, ok := dynamicPatterns[name]
				if !ok {
					continue // já acusado acima
				}
				re := regexp.MustCompile(pattern)
				for range iterations {
					if v := mustGenerate(t, g, name); !re.MatchString(v) {
						t.Errorf("%s = %q, fora da forma %s", name, v, pattern)
						break
					}
				}
			}
		})
	}
}

// samples sorteia a mesma dinâmica várias vezes.
func samples(t *testing.T, name string, n int) []string {
	t.Helper()
	g := fixedGenerator(uint64(len(name)) * 7919)
	out := make([]string, n)
	for i := range out {
		out[i] = mustGenerate(t, g, name)
	}
	return out
}

// distinctCount conta os valores diferentes de uma amostra.
func distinctCount(values []string) int {
	seen := map[string]struct{}{}
	for _, v := range values {
		seen[v] = struct{}{}
	}
	return len(seen)
}

// ---- Comuns ----

func TestTimestampAndIsoTimestampUseClock(t *testing.T) {
	g := fixedGenerator(1)
	if got := mustGenerate(t, g, "$isoTimestamp"); got != "2026-12-11T16:18:11.521Z" {
		t.Errorf("$isoTimestamp = %q", got)
	}
	// 16:18:11.521 arredonda para o segundo seguinte: o Postman faz
	// Math.round, não trunca.
	if got, want := mustGenerate(t, g, "$timestamp"), strconv.FormatInt(fixedNow.Unix()+1, 10); got != want {
		t.Errorf("$timestamp = %s, quer %s", got, want)
	}
	if got := mustGenerate(t, g, "$timestamp"); got != "1797005892" {
		t.Errorf("$timestamp = %s, quer 1797005892", got)
	}

	// O fuso de quem fornece o relógio não muda nenhum dos dois.
	inTokyo := &Generator{Now: func() time.Time { return fixedNow.In(time.FixedZone("JST", 9*3600)) }}
	if got := mustGenerate(t, inTokyo, "$isoTimestamp"); got != "2026-12-11T16:18:11.521Z" {
		t.Errorf("$isoTimestamp com relógio em outro fuso = %q", got)
	}
	if got := mustGenerate(t, inTokyo, "$timestamp"); got != "1797005892" {
		t.Errorf("$timestamp com relógio em outro fuso = %s", got)
	}
}

func TestRoundedSeconds(t *testing.T) {
	// Math.round(ms / 1000) do JavaScript, que arredonda a metade para cima —
	// inclusive nos negativos, onde -1.5 vira -1.
	cases := map[int64]int64{
		0:     0,
		499:   0,
		500:   1,
		999:   1,
		1000:  1,
		1499:  1,
		1500:  2,
		-1:    0,
		-499:  0,
		-500:  0,
		-501:  -1,
		-1000: -1,
		-1500: -1,
		-1501: -2,
	}
	for ms, want := range cases {
		if got := roundedSeconds(ms); got != want {
			t.Errorf("roundedSeconds(%d) = %d, quer %d", ms, got, want)
		}
	}
}

func TestGuidIsUUIDv4(t *testing.T) {
	for _, name := range []string{"$guid", "$randomUUID"} {
		values := samples(t, name, iterations)
		for _, v := range values {
			u, err := uuid.Parse(v)
			if err != nil {
				t.Fatalf("%s = %q não é UUID: %v", name, v, err)
			}
			if u.String() != v {
				t.Errorf("%s = %q não está na forma canônica em minúsculas", name, v)
			}
			if version := u[6] >> 4; version != 4 {
				t.Errorf("%s = %q tem versão %d", name, v, version)
			}
			if variant := u[8] >> 6; variant != 0b10 {
				t.Errorf("%s = %q não tem a variante da RFC 9562", name, v)
			}
		}
		if distinctCount(values) != len(values) {
			t.Errorf("%s repetiu valor em %d sorteios", name, len(values))
		}
	}
}

// ---- Texto, números e cores ----

func TestRandomIntRange(t *testing.T) {
	low, high := 1<<30, -1
	for _, v := range samples(t, "$randomInt", 20000) {
		n, err := strconv.Atoi(v)
		if err != nil {
			t.Fatal(err)
		}
		low, high = min(low, n), max(high, n)
	}
	if low != 0 || high != 1000 {
		t.Errorf("em 20000 sorteios o intervalo foi de %d a %d; quer de 0 a 1000, com os extremos", low, high)
	}
}

func TestRandomHexColorDarkOnly(t *testing.T) {
	high := int64(0)
	for _, v := range samples(t, "$randomHexColor", 5000) {
		for ch := range 3 {
			n, err := strconv.ParseInt(v[1+2*ch:3+2*ch], 16, 64)
			if err != nil {
				t.Fatal(err)
			}
			if n > 0x80 {
				t.Fatalf("%s tem canal acima de 80", v)
			}
			high = max(high, n)
		}
	}
	if high != 0x80 {
		t.Errorf("o maior canal visto foi %x; o teto 80 devia aparecer", high)
	}
}

func TestSamplesCoverAllOptions(t *testing.T) {
	// Para as dinâmicas de lista curta, toda opção tem de aparecer.
	cases := map[string]int{
		"$randomBoolean":         2,
		"$randomProtocol":        2,
		"$randomAlphaNumeric":    36,
		"$randomColor":           len(colors),
		"$randomAbbreviation":    len(abbreviations),
		"$randomNamePrefix":      5,
		"$randomNameSuffix":      11,
		"$randomTransactionType": 4,
		"$randomCompanySuffix":   4,
		"$randomDomainSuffix":    6,
		"$randomCommonFileType":  5,
		"$randomWeekday":         7,
		"$randomMonth":           12,
		"$randomDatabaseEngine":  6,
		"$randomBankAccountName": 8,
		"$randomLocale":          len(locales),
		"$randomDirectoryPath":   len(directories),
		// 22 entradas com "Dynamic" repetido, como no original.
		"$randomJobDescriptor": len(jobDescriptors) - 1,
	}
	for name, want := range cases {
		if got := distinctCount(samples(t, name, 200*want)); got != want {
			t.Errorf("%s deu %d valores distintos, quer %d", name, got, want)
		}
	}
}

// ---- Internet ----

func TestRandomIPValidOctets(t *testing.T) {
	for _, v := range samples(t, "$randomIP", iterations) {
		for _, octet := range strings.Split(v, ".") {
			if n, err := strconv.Atoi(octet); err != nil || n > 255 || strconv.Itoa(n) != octet {
				t.Fatalf("%s tem octeto inválido %q", v, octet)
			}
		}
	}
}

func TestRandomUserAgentCoversFiveBrowsers(t *testing.T) {
	browsers := map[string]bool{}
	for _, v := range samples(t, "$randomUserAgent", iterations) {
		switch {
		case strings.Contains(v, "Chrome/"):
			browsers["Chrome"] = true
		case strings.Contains(v, "Firefox/"):
			browsers["Firefox"] = true
		case strings.HasPrefix(v, "Opera/"):
			browsers["Opera"] = true
		case strings.Contains(v, "MSIE "):
			browsers["IE"] = true
		case strings.Contains(v, "Safari/"):
			browsers["Safari"] = true
		default:
			t.Errorf("User-Agent de navegador desconhecido: %s", v)
		}
	}
	if len(browsers) != 5 {
		t.Errorf("apareceram %d navegadores, quer 5", len(browsers))
	}
}

// ---- Nomes, endereço, empresa: as formas alternativas aparecem todas ----

func TestAlternativeFormsAppear(t *testing.T) {
	cases := []struct {
		name     string
		patterns map[string]string
	}{
		{"$randomFullName", map[string]string{
			"com tratamento": `^` + namePrefixRe + ` `,
			"com sufixo":     ` ` + nameSuffixRe + `$`,
			"só o nome":      `^` + nameWordRe + ` ` + nameWordRe + `$`,
		}},
		{"$randomCity", map[string]string{
			"prefixo e nome": `^(North|East|West|South|New|Lake|Port) `,
			"só uma palavra": `^` + nameWordRe + `$`,
		}},
		{"$randomStreetAddress", map[string]string{
			"três dígitos":   `^\d{3} `,
			"quatro dígitos": `^\d{4} `,
			"cinco dígitos":  `^\d{5} `,
		}},
		{"$randomCompanyName", map[string]string{
			"sobrenome e sufixo": ` ` + companySuffixRe + `$`,
			"dois sobrenomes":    ` - `,
			"três sobrenomes":    `, .+ and `,
		}},
		{"$randomUserName", map[string]string{
			"prenome e número":         `^` + nameWordRe + `\d{1,2}$`,
			"com ponto":                `\.`,
			"com sublinhado":           `_`,
			"prenome e sobrenome":      `[._]` + nameWordRe + `$`,
			"prenome, sobrenome e nº":  `[._]` + nameWordRe + `\d{1,2}$`,
			"número de um dígito só":   `[a-z]\d$`,
			"número de dois dígitos":   `\d{2}$`,
			"zero é um número válido":  `[a-z]0$`,
			"noventa e nove é o teto":  `99$`,
			"maiúsculas são mantidas":  `^[A-Z]`,
			"sem espaço nem apóstrofo": `^[^ ']+$`,
		}},
		{"$randomAvatarImage", map[string]string{
			"ipfs":   `cloudflare-ipfs`,
			"github": `githubusercontent`,
		}},
		{"$randomBankAccountBic", map[string]string{
			"oito caracteres":    `^.{8}$`,
			"agência em letras":  `1[A-Z][AEIOU][A-Z]$`,
			"agência em dígitos": `1\d{3}$`,
		}},
		{"$randomPhoneNumberExt", map[string]string{
			"ramal de um dígito":    `^\d-`,
			"ramal de dois dígitos": `^\d{2}-`,
		}},
		{"$randomLoremText", map[string]string{
			"uma palavra":   `^[a-z]+$`,
			"três palavras": `^[a-z]+ [a-z]+ [a-z]+$`,
			"uma frase":     `^` + loremSentenceRe + `$`,
			"várias frases": `^` + loremSentenceRe + ` ` + loremSentenceRe,
		}},
		{"$randomLoremLines", map[string]string{
			"uma linha":    `^[^\n]+$`,
			"cinco linhas": `^([^\n]+\n){4}[^\n]+$`,
		}},
		{"$randomWords", map[string]string{
			"duas":  `^\S+ \S+$`,
			"cinco": `^\S+( \S+){4}$`,
		}},
		{"$randomFileName", map[string]string{
			"uma palavra":   `^[a-z0-9]+\.`,
			"com separador": `_`,
		}},
	}
	for _, c := range cases {
		values := samples(t, c.name, 3000)
		for desc, pattern := range c.patterns {
			re := regexp.MustCompile(pattern)
			if !slices.ContainsFunc(values, re.MatchString) {
				t.Errorf("%s: a forma %q não apareceu em %d sorteios", c.name, desc, len(values))
			}
		}
	}
}

func TestCoordinatesAndPriceInRange(t *testing.T) {
	cases := []struct {
		name      string
		low, high float64
		places    int
	}{
		{"$randomLatitude", -90, 90, 4},
		{"$randomLongitude", -180, 180, 4},
		{"$randomPrice", 0, 1000, 2},
	}
	for _, c := range cases {
		neg, pos := 0, 0
		for _, v := range samples(t, c.name, 5000) {
			n, err := strconv.ParseFloat(v, 64)
			if err != nil {
				t.Fatalf("%s = %q não é número: %v", c.name, v, err)
			}
			if n < c.low || n > c.high {
				t.Errorf("%s = %s, fora de %v a %v", c.name, v, c.low, c.high)
			}
			if _, frac, _ := strings.Cut(v, "."); len(frac) != c.places {
				t.Errorf("%s = %s, quer sempre %d casas", c.name, v, c.places)
			}
			if n < 0 {
				neg++
			} else {
				pos++
			}
		}
		if c.low < 0 && (neg == 0 || pos == 0) {
			t.Errorf("%s: %d negativos e %d positivos; devia haver dos dois", c.name, neg, pos)
		}
	}
}

func TestDecimalFixedPlaces(t *testing.T) {
	cases := []struct {
		n, places int
		want      string
	}{
		{0, 2, "0.00"},
		{5, 2, "0.05"},
		{50, 2, "0.50"},
		{100000, 2, "1000.00"},
		{53155, 2, "531.55"},
		{-273644, 4, "-27.3644"},
		{-1, 4, "-0.0001"},
		{900000, 4, "90.0000"},
		{-1800000, 4, "-180.0000"},
		{406609, 4, "40.6609"},
	}
	for _, c := range cases {
		if got := decimal(c.n, c.places); got != c.want {
			t.Errorf("decimal(%d, %d) = %q, quer %q", c.n, c.places, got, c.want)
		}
	}
}

// ---- Imagens ----

func TestConstantImagesUnchanged(t *testing.T) {
	for _, name := range postmanDynamicVars[6].names {
		if name == "$randomAvatarImage" {
			continue
		}
		if n := distinctCount(samples(t, name, 50)); n != 1 {
			t.Errorf("%s deu %d valores; é constante no Postman", name, n)
		}
	}
}

func TestImageDataUriDecodesSVG(t *testing.T) {
	v := mustGenerate(t, fixedGenerator(1), "$randomImageDataUri")
	const prefix = "data:image/svg+xml;charset=UTF-8,"
	encoded, ok := strings.CutPrefix(v, prefix)
	if !ok {
		t.Fatalf("não começa com %q: %s", prefix, v)
	}
	// Desfaz a percent-codificação à mão, para não depender de net/url
	// concordar com encodeURIComponent.
	var svg strings.Builder
	for i := 0; i < len(encoded); i++ {
		if encoded[i] != '%' {
			svg.WriteByte(encoded[i])
			continue
		}
		b, err := strconv.ParseUint(encoded[i+1:i+3], 16, 8)
		if err != nil {
			t.Fatalf("escape inválido em %q", encoded[i:i+3])
		}
		svg.WriteByte(byte(b))
		i += 2
	}
	text := svg.String()
	for _, snippet := range []string{`<svg xmlns="http://www.w3.org/2000/svg"`, `width="640"`, `height="480"`, `fill="grey"`, `fill="white"`, `>640x480</text>`, `</svg>`} {
		if !strings.Contains(text, snippet) {
			t.Errorf("o SVG não tem %s: %s", snippet, text)
		}
	}
	if strings.Contains(text, "undefined") {
		t.Error("o SVG repete o defeito do original e traz undefined")
	}
}

func TestEncodeURIComponentMatchesJS(t *testing.T) {
	// Os valores esperados são os de encodeURIComponent do JavaScript.
	cases := map[string]string{
		"":                 "",
		"abcXYZ019":        "abcXYZ019",
		"-_.!~*'()":        "-_.!~*'()",
		" ":                "%20",
		`<a b="c">`:        "%3Ca%20b%3D%22c%22%3E",
		"100%":             "100%25",
		"a+b&c=d/e?f#g:h;": "a%2Bb%26c%3Dd%2Fe%3Ff%23g%3Ah%3B",
		"ação":             "a%C3%A7%C3%A3o",
		"@$,[]":            "%40%24%2C%5B%5D",
	}
	for input, want := range cases {
		if got := encodeURIComponent(input); got != want {
			t.Errorf("encodeURIComponent(%q) = %q, quer %q", input, got, want)
		}
	}
}

// ---- Finanças ----

// isValidIBAN confere um IBAN pela regra da ISO 13616, com aritmética de
// precisão arbitrária e sem nada do código testado: os quatro primeiros
// caracteres vão para o fim, cada letra vira dois dígitos (A=10 ... Z=35), e o
// número resultante tem de deixar resto 1 na divisão por 97.
func isValidIBAN(iban string) bool {
	if len(iban) < 5 {
		return false
	}
	var digits strings.Builder
	for _, c := range iban[4:] + iban[:4] {
		switch {
		case c >= '0' && c <= '9':
			digits.WriteRune(c)
		case c >= 'A' && c <= 'Z':
			digits.WriteString(strconv.Itoa(int(c-'A') + 10))
		default:
			return false
		}
	}
	n, ok := new(big.Int).SetString(digits.String(), 10)
	return ok && new(big.Int).Mod(n, big.NewInt(97)).Int64() == 1
}

func TestIBANValidCheckDigits(t *testing.T) {
	// Antes de julgar o gerador, o juiz: os exemplos do registro de IBAN
	// (SWIFT, IBAN Registry) têm de passar, e um dígito trocado tem de falhar.
	examples := []string{
		"BE68539007547034",
		"CH9300762011623852957",
		"DE89370400440532013000",
		"ES9121000418450200051332",
		"FR1420041010050500013M02606",
		"GB82WEST12345698765432",
		"IT60X0542811101000000123456",
		"MT84MALT011000012345MTLCAST001S",
		"NL91ABNA0417164300",
		"NO9386011117947",
		"PT50000201231234567890154",
	}
	for _, iban := range examples {
		if !isValidIBAN(iban) {
			t.Fatalf("o validador do teste recusou o exemplo %s", iban)
		}
		// Os verificadores calculados pelo pacote batem com os do exemplo.
		dv := 98 - mod97(iban[4:]+iban[:2]+"00")
		if got := strconv.Itoa(dv/10) + strconv.Itoa(dv%10); got != iban[2:4] {
			t.Errorf("%s: mod97 dá verificadores %s", iban, got)
		}
	}
	if isValidIBAN("GB82WEST12345698765433") {
		t.Fatal("o validador do teste aceitou um IBAN com dígito trocado")
	}

	// Tamanho de cada país, do registro de IBAN.
	lengths := map[string]int{
		"BE": 16, "BR": 29, "CH": 21, "DE": 22, "ES": 24, "FR": 27,
		"GB": 22, "IT": 27, "MT": 31, "NL": 18, "NO": 15, "PT": 25,
	}
	seenCountries := map[string]bool{}
	for _, v := range samples(t, "$randomBankAccountIban", 3000) {
		if !isValidIBAN(v) {
			t.Fatalf("%s não passa na verificação de IBAN", v)
		}
		countryCode := v[:2]
		seenCountries[countryCode] = true
		if want, ok := lengths[countryCode]; !ok {
			t.Fatalf("%s é de um país sem tamanho no teste", v)
		} else if len(v) != want {
			t.Errorf("%s tem %d caracteres; o IBAN de %s tem %d", v, len(v), countryCode, want)
		}
	}
	if len(seenCountries) != len(ibanFormats) {
		t.Errorf("apareceram %d países, quer %d", len(seenCountries), len(ibanFormats))
	}
}

func TestBICUsesKnownCountryCode(t *testing.T) {
	for _, v := range samples(t, "$randomBankAccountBic", iterations) {
		if len(v) != 8 && len(v) != 11 {
			t.Errorf("%s tem %d caracteres; um BIC tem 8 ou 11", v, len(v))
		}
		if !slices.Contains(countryCodes, v[4:6]) {
			t.Errorf("%s tem código de país desconhecido %q", v, v[4:6])
		}
	}
}

func TestBitcoinLengthRange(t *testing.T) {
	low, high := 1<<30, 0
	for _, v := range samples(t, "$randomBitcoin", 3000) {
		low, high = min(low, len(v)), max(high, len(v))
	}
	if low != 25 || high != 34 {
		t.Errorf("tamanhos de %d a %d; quer de 25 a 34, com os extremos", low, high)
	}
}

func TestCurrencySymbolNeverEmpty(t *testing.T) {
	// Há moeda sem símbolo na lista, e ela não pode ser sorteada aqui.
	emptyCount := 0
	for _, m := range currencies {
		if m.symbol == "" {
			emptyCount++
		}
	}
	if emptyCount == 0 {
		t.Fatal("a lista de moedas devia ter ao menos uma sem símbolo, para o teste valer")
	}
	for _, v := range samples(t, "$randomCurrencySymbol", 2000) {
		if strings.TrimSpace(v) == "" {
			t.Fatal("$randomCurrencySymbol saiu vazio")
		}
	}
}

// ---- Datas ----

// jsDateParseLayout é o formato de formatJSDate visto pelo time.Parse.
const jsDateParseLayout = "Mon Jan 02 2006 15:04:05 GMT-0700 (Coordinated Universal Time)"

func TestDatesInRangeAndUTC(t *testing.T) {
	cases := []struct {
		name      string
		low, high time.Duration // afastamento em relação a agora
	}{
		{"$randomDateFuture", time.Second, 365 * 24 * time.Hour},
		{"$randomDatePast", -365 * 24 * time.Hour, -time.Second},
		{"$randomDateRecent", -24 * time.Hour, -time.Second},
	}
	for _, c := range cases {
		// O texto não tem milissegundos: o instante sai truncado ao segundo.
		minTime := fixedNow.Add(c.low).Truncate(time.Second)
		maxTime := fixedNow.Add(c.high)
		var earliest, latest time.Time
		for i, v := range samples(t, c.name, 5000) {
			when, err := time.Parse(jsDateParseLayout, v)
			if err != nil {
				t.Fatalf("%s = %q não tem o formato de Date#toString: %v", c.name, v, err)
			}
			if when.Before(minTime) || when.After(maxTime) {
				t.Errorf("%s = %s, fora de %s a %s", c.name, v, minTime, maxTime)
			}
			// Escrever de novo dá o mesmo texto: o dia da semana e o mês
			// combinam com a data.
			if got := formatJSDate(when); got != v {
				t.Errorf("%s = %q, mas a data lida se escreve %q", c.name, v, got)
			}
			if i == 0 || when.Before(earliest) {
				earliest = when
			}
			if i == 0 || when.After(latest) {
				latest = when
			}
		}
		// O sorteio usa o alcance inteiro, não um pedaço dele.
		if span := c.high - c.low; latest.Sub(earliest) < span*9/10 {
			t.Errorf("%s: os sorteios cobriram só %s de um alcance de %s", c.name, latest.Sub(earliest), span)
		}
	}
}

func TestDatesIndependentOfClockTimezone(t *testing.T) {
	// O mesmo instante, com a mesma semente, visto de três fusos: o texto tem
	// de ser idêntico — é o que mantém o teste de quem usa o pacote estável
	// entre a máquina de casa e a de integração.
	zones := []*time.Location{
		time.UTC,
		time.FixedZone("BRT", -3*3600),
		time.FixedZone("NPT", 5*3600+45*60),
	}
	var inUTC []string
	for i, zone := range zones {
		g := &Generator{
			Rand: rand.New(rand.NewPCG(5, 8)),
			Now:  func() time.Time { return fixedNow.In(zone) },
		}
		var values []string
		for _, name := range []string{"$randomDateFuture", "$randomDatePast", "$randomDateRecent", "$isoTimestamp", "$timestamp"} {
			values = append(values, mustGenerate(t, g, name))
		}
		if i == 0 {
			inUTC = values
			continue
		}
		if !slices.Equal(values, inUTC) {
			t.Errorf("com o relógio em %s saiu %q; em UTC, %q", zone, values, inUTC)
		}
	}
}

func TestFormatJSDateMatchesDateToString(t *testing.T) {
	// O que new Date(...).toString() escreve numa máquina em UTC.
	cases := []struct {
		when time.Time
		want string
	}{
		{time.Date(2026, 3, 17, 13, 13, 50, 0, time.UTC), "Tue Mar 17 2026 13:13:50 GMT+0000 (Coordinated Universal Time)"},
		{time.Date(2026, 3, 17, 13, 13, 50, 0, time.FixedZone("-03", -3*3600)), "Tue Mar 17 2026 16:13:50 GMT+0000 (Coordinated Universal Time)"},
		{time.Date(2027, 1, 1, 0, 0, 0, 999_000_000, time.UTC), "Fri Jan 01 2027 00:00:00 GMT+0000 (Coordinated Universal Time)"},
		{time.Date(2024, 2, 29, 23, 59, 59, 0, time.UTC), "Thu Feb 29 2024 23:59:59 GMT+0000 (Coordinated Universal Time)"},
	}
	for _, c := range cases {
		if got := formatJSDate(c.when); got != c.want {
			t.Errorf("formatJSDate(%s) = %q, quer %q", c.when, got, c.want)
		}
	}
}

// ---- Domínios, e-mails e arquivos ----

func TestEmailHasUserAndProvider(t *testing.T) {
	for name, providers := range map[string][]string{
		"$randomEmail":        emailProviders,
		"$randomExampleEmail": exampleDomains,
	} {
		seen := map[string]bool{}
		for _, v := range samples(t, name, iterations) {
			user, provider, ok := strings.Cut(v, "@")
			if !ok || user == "" || strings.Contains(provider, "@") {
				t.Fatalf("%s = %q não é usuario@provedor", name, v)
			}
			if !slices.Contains(providers, provider) {
				t.Errorf("%s = %q, provedor fora da lista", name, v)
			}
			seen[provider] = true
		}
		if len(seen) != len(providers) {
			t.Errorf("%s usou %d provedores, quer %d", name, len(seen), len(providers))
		}
	}
}

func TestFilesFromMIMERegistry(t *testing.T) {
	commonExts := map[string]bool{}
	for _, mime := range commonTypes {
		for _, ext := range extsByMIME[mime] {
			commonExts[ext] = true
		}
	}
	extOf := func(file string) string {
		return file[strings.LastIndexByte(file, '.')+1:]
	}
	for _, v := range samples(t, "$randomCommonFileExt", iterations) {
		if !commonExts[v] {
			t.Errorf("$randomCommonFileExt = %q não é extensão de um tipo comum", v)
		}
	}
	for _, v := range samples(t, "$randomCommonFileName", iterations) {
		if !commonExts[extOf(v)] {
			t.Errorf("$randomCommonFileName = %q não tem extensão de um tipo comum", v)
		}
	}
	for _, v := range samples(t, "$randomFileExt", iterations) {
		if !slices.Contains(mimeExts, v) {
			t.Errorf("$randomFileExt = %q não está no registro", v)
		}
	}
	for _, v := range samples(t, "$randomFileName", iterations) {
		if !slices.Contains(mimeExts, extOf(v)) {
			t.Errorf("$randomFileName = %q não tem extensão do registro", v)
		}
	}
	for _, v := range samples(t, "$randomMimeType", iterations) {
		if _, ok := extsByMIME[v]; !ok {
			t.Errorf("$randomMimeType = %q não está no registro", v)
		}
	}
	for _, v := range samples(t, "$randomFilePath", iterations) {
		slash := strings.LastIndexByte(v, '/')
		if !slices.Contains(directories, v[:slash]) {
			t.Errorf("$randomFilePath = %q não começa num diretório da lista", v)
		}
	}
	// Toda categoria do registro aparece em $randomFileType.
	if got := distinctCount(samples(t, "$randomFileType", 3000)); got != len(mimeCategories) {
		t.Errorf("$randomFileType deu %d categorias, quer %d", got, len(mimeCategories))
	}
}

// ---- Gramática e lorem ----

func TestRandomWordIsSingleWord(t *testing.T) {
	for _, v := range samples(t, "$randomWord", 5000) {
		if v == "" || strings.ContainsAny(v, " \t\n") {
			t.Fatalf("$randomWord = %q; quer uma palavra, sem espaço", v)
		}
	}
	if len(wordSources) != 27 {
		t.Errorf("$randomWord sorteia de %d fontes; no original são 27", len(wordSources))
	}
}

func TestRandomPhraseFillsEachSlot(t *testing.T) {
	values := samples(t, "$randomPhrase", iterations)
	for _, v := range values {
		if strings.Contains(v, "{{") || strings.Contains(v, "}}") {
			t.Fatalf("sobrou lacuna sem preencher: %s", v)
		}
	}
	if distinctCount(values) < iterations*9/10 {
		t.Errorf("só %d frases distintas em %d", distinctCount(values), iterations)
	}
}

func TestLoremCounts(t *testing.T) {
	sentences := func(text, sep string) []string { return strings.Split(text, sep) }
	words := func(sentence string) int { return len(strings.Fields(sentence)) }

	bounds := func(name string, countFn func(string) int) (low, high int) {
		low = 1 << 30
		for _, v := range samples(t, name, 3000) {
			n := countFn(v)
			low, high = min(low, n), max(high, n)
		}
		return low, high
	}
	cases := []struct {
		name      string
		countFn   func(string) int
		low, high int
		unit      string
	}{
		{"$randomLoremWords", words, 3, 3, "palavras"},
		{"$randomLoremSlug", func(v string) int { return len(strings.Split(v, "-")) }, 3, 3, "palavras"},
		{"$randomLoremSentence", words, 3, 10, "palavras"},
		{"$randomLoremSentences", func(v string) int { return strings.Count(v, ".") }, 2, 6, "frases"},
		{"$randomLoremParagraph", func(v string) int { return strings.Count(v, ".") }, 3, 6, "frases"},
		{"$randomLoremParagraphs", func(v string) int { return len(sentences(v, "\n \r")) }, 3, 3, "parágrafos"},
		{"$randomLoremLines", func(v string) int { return len(sentences(v, "\n")) }, 1, 5, "linhas"},
	}
	for _, c := range cases {
		if low, high := bounds(c.name, c.countFn); low != c.low || high != c.high {
			t.Errorf("%s teve de %d a %d %s; quer de %d a %d", c.name, low, high, c.unit, c.low, c.high)
		}
	}
}

// ---- O valor entra cru: o que não pode quebrar um corpo JSON ----

func TestValuesDoNotBreakJSON(t *testing.T) {
	// As duas exceções, em que a quebra de linha é a forma do valor.
	allowsNewline := map[string]bool{
		"$randomLoremLines":      true,
		"$randomLoremParagraphs": true,
	}
	g := fixedGenerator(99)
	for _, name := range DynamicNames() {
		for range iterations {
			v := mustGenerate(t, g, name)
			if !utf8.ValidString(v) {
				t.Errorf("%s gerou UTF-8 inválido", name)
				break
			}
			if allowsNewline[name] {
				// Tirando as quebras de linha, nem estas trazem o que quebra.
				v = strings.NewReplacer("\n", "", "\r", "").Replace(v)
			}
			// Dentro de aspas, sem escape nenhum, tem de ser uma string JSON
			// que devolve o próprio valor.
			var parsed string
			if err := json.Unmarshal([]byte(`"`+v+`"`), &parsed); err != nil || parsed != v {
				t.Errorf("%s = %q quebra uma string JSON: %v", name, v, err)
				break
			}
		}
	}
}

func TestNumericValuesAreValidJSON(t *testing.T) {
	// Estas costumam ir sem aspas — {"idade": {{$randomInt}}} — e têm de ser
	// um número JSON válido sempre, não na maioria das vezes: zero à esquerda,
	// por exemplo, é erro de sintaxe.
	g := fixedGenerator(3)
	for _, name := range []string{
		"$randomInt", "$timestamp", "$randomBankAccount", "$randomCreditCardMask",
		"$randomPrice", "$randomLatitude", "$randomLongitude",
	} {
		for range 2000 {
			v := mustGenerate(t, g, name)
			var n json.Number
			if err := json.Unmarshal([]byte(`{"n":`+v+`}`), &struct{ N *json.Number }{&n}); err != nil {
				t.Errorf("%s = %s não é número JSON: %v", name, v, err)
				break
			}
			if n.String() != v {
				t.Errorf("%s = %s foi lido como %s", name, v, n)
				break
			}
		}
	}
	for range 50 {
		v := mustGenerate(t, g, "$randomBoolean")
		var b bool
		if err := json.Unmarshal([]byte(v), &b); err != nil {
			t.Errorf("$randomBoolean = %s não é booleano JSON", v)
		}
	}
}

func TestLoremTextNeverContainsNewline(t *testing.T) {
	for _, v := range samples(t, "$randomLoremText", 5000) {
		if strings.ContainsAny(v, "\n\r") {
			t.Fatalf("$randomLoremText trouxe quebra de linha: %q", v)
		}
	}
}

// ---- Dentro do Expand ----

func TestExpandGeneratesValuePerDynamicOccurrence(t *testing.T) {
	lookup := WithDynamic(nil, fixedGenerator(12))
	got := Expand(`{"a":"{{$guid}}","b":"{{$guid}}","c":{{$randomInt}},"d":{{$randomInt}},"e":{{$randomInt}}}`, lookup)
	var body struct {
		A, B    string
		C, D, E int
	}
	if err := json.Unmarshal([]byte(got), &body); err != nil {
		t.Fatalf("o corpo expandido não é JSON: %v\n%s", err, got)
	}
	if body.A == body.B {
		t.Errorf("os dois {{$guid}} saíram iguais: %s", body.A)
	}
	if body.C == body.D && body.D == body.E {
		t.Errorf("os três {{$randomInt}} saíram iguais: %d", body.C)
	}
}

func TestExpandResolvesAllDynamicsInOneText(t *testing.T) {
	var b strings.Builder
	for _, name := range DynamicNames() {
		b.WriteString("{{" + name + "}}|")
	}
	got := Expand(b.String(), WithDynamic(nil, fixedGenerator(4)))
	if strings.Contains(got, "{{") {
		t.Errorf("sobrou marcador sem resolver: %.200s", got)
	}
	if n := strings.Count(got, "|"); n != 118 {
		t.Errorf("saíram %d campos, quer 118", n)
	}
}
