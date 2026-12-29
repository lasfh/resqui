package variable

import (
	"encoding/binary"
	"strconv"
	"strings"
	"time"
	"uuid"
)

// Os geradores abaixo reproduzem a FORMA do que o Postman gera, em Go puro e
// sem biblioteca de dados falsos. O comportamento de cada um é o do gerador
// original — postman-collection, lib/superstring/dynamic-variables.js, que se
// apoia no @faker-js/faker 5.5.3 em inglês —, reescrito a partir do que ele
// produz: nenhum código de lá foi copiado para cá.
//
// Onde o original quebraria um corpo JSON sem necessidade, ou dependeria da
// máquina em que roda, há um desvio deliberado, e o comentário do gerador diz
// qual: $randomBankAccount e $randomCreditCardMask (sem zero inicial),
// $randomLoremText (sem quebra de linha), as três datas (sempre em UTC) e
// $randomImageDataUri (com dimensões de verdade).

const (
	digits    = "0123456789"
	lowercase = "abcdefghijklmnopqrstuvwxyz"
	uppercase = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	hexDigits = "0123456789abcdef"
	vowels    = "AEIOU"
	// base58 é o alfabeto dos endereços de Bitcoin: sem 0, O, I e l, que se
	// confundem na leitura.
	base58 = "123456789abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ"
)

// ---- Comuns ----

// guid atende $guid e $randomUUID: um UUID versão 4, em minúsculas.
//
// Sem fonte própria, quem gera é o pacote uuid da biblioteca padrão, com a
// aleatoriedade do sistema. Com Rand fixado, os 122 bits saem dele, para um
// teste poder contar com o valor — e nesse caso o identificador é tão
// previsível quanto a semente, o que para dado de teste não é defeito.
func (g *Generator) guid() string {
	if g == nil || g.Rand == nil {
		return uuid.NewV4().String()
	}
	var u uuid.UUID
	binary.BigEndian.PutUint64(u[:8], g.Rand.Uint64())
	binary.BigEndian.PutUint64(u[8:], g.Rand.Uint64())
	u[6] = u[6]&0x0f | 0x40 // versão 4
	u[8] = u[8]&0x3f | 0x80 // variante da RFC 9562
	return u.String()
}

// timestamp atende $timestamp: os segundos desde 1970.
func (g *Generator) timestamp() string {
	return strconv.FormatInt(roundedSeconds(g.now().UnixMilli()), 10)
}

// roundedSeconds converte milissegundos em segundos como o Postman, que
// faz Math.round(ms / 1000): arredonda, não trunca, e o meio segundo sobe. Na
// segunda metade de cada segundo o valor já é o do segundo seguinte.
func roundedSeconds(ms int64) int64 {
	s, rem := ms/1000, ms%1000
	if rem < 0 { // antes de 1970 a divisão do Go arredonda para o lado errado
		s--
		rem += 1000
	}
	if rem >= 500 {
		s++
	}
	return s
}

// isoTimestamp atende $isoTimestamp: ISO 8601 em UTC, com milissegundos.
func (g *Generator) isoTimestamp() string {
	return g.now().UTC().Format("2006-01-02T15:04:05.000Z")
}

// ---- Texto, números e cores ----

func (g *Generator) alphaNumeric() string {
	return string(g.char(digits + lowercase))
}

func (g *Generator) randomInt() string {
	return strconv.Itoa(g.between(0, 1000))
}

// hexColor atende $randomHexColor. Cada canal é a metade de um número de 0 a
// 256, logo vai de 00 a 80: só saem cores escuras. É assim no original, e a
// forma (#rrggbb em minúsculas) é o que importa.
func (g *Generator) hexColor() string {
	b := []byte("#000000")
	for ch := range 3 {
		v := g.between(0, 256) / 2
		b[1+2*ch] = hexDigits[v>>4]
		b[2+2*ch] = hexDigits[v&0x0f]
	}
	return string(b)
}

// ---- Internet ----

// ipv4 não evita faixa nenhuma: 0.0.0.0, 127.0.0.1 e 10.0.0.1 podem sair.
func (g *Generator) ipv4() string {
	b := make([]byte, 0, 15)
	for octet := range 4 {
		if octet > 0 {
			b = append(b, '.')
		}
		b = strconv.AppendInt(b, int64(g.between(0, 255)), 10)
	}
	return string(b)
}

// ipv6 escreve os oito grupos por extenso, sem a compressão com "::".
func (g *Generator) ipv6() string {
	return g.groups(8, 4, ':')
}

func (g *Generator) mac() string {
	return g.groups(6, 2, ':')
}

// groups sorteia n grupos de dígitos hexadecimais, separados por sep.
func (g *Generator) groups(n, size int, sep byte) string {
	b := make([]byte, 0, n*(size+1))
	for i := range n {
		if i > 0 {
			b = append(b, sep)
		}
		for range size {
			b = append(b, g.char(hexDigits))
		}
	}
	return string(b)
}

// password atende $randomPassword: 15 caracteres de A-Z, a-z, 0-9 e sublinhado,
// que é o \w do JavaScript — sem pontuação que precise de escape.
func (g *Generator) password() string {
	return g.sequence(uppercase+lowercase+digits+"_", 15)
}

// userAgent monta o cabeçalho de um de cinco navegadores, com versão e sistema
// sorteados. Não tenta ser um navegador que existe: basta ter a cara de um.
func (g *Generator) userAgent() string {
	n := func(low, high int) string { return strconv.Itoa(g.between(low, high)) }
	switch g.intN(5) {
	case 0: // Chrome
		return "Mozilla/5.0 (" + g.pick(platforms) + ") AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" +
			n(100, 131) + ".0." + n(4000, 6999) + "." + n(0, 199) + " Safari/537.36"
	case 1: // Firefox
		version := n(100, 133) + ".0"
		return "Mozilla/5.0 (" + g.pick(platforms) + "; rv:" + version + ") Gecko/20100101 Firefox/" + version
	case 2: // Safari
		return "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_" + n(0, 7) +
			") AppleWebKit/605.1.15 (KHTML, like Gecko) Version/" + n(14, 18) + "." + n(0, 6) + " Safari/605.1.15"
	case 3: // Opera
		return "Opera/9." + n(10, 80) + " (" + g.pick(platforms) + "; U; en-US) Presto/2." +
			n(8, 12) + "." + n(160, 390) + " Version/" + n(10, 12) + ".00"
	default: // Internet Explorer
		return "Mozilla/5.0 (compatible; MSIE " + n(7, 10) + ".0; Windows NT 6." + n(0, 3) +
			"; Trident/" + n(3, 7) + ".0)"
	}
}

func (g *Generator) semver() string {
	return g.mask("#.#.#")
}

// ---- Nomes ----

// fullName atende $randomFullName: de nove sorteios, um vem com tratamento
// ("Dr. Allan Hahn"), um com sufixo ("Maria Koch PhD") e sete só com prenome e
// sobrenome.
func (g *Generator) fullName() string {
	form := g.between(0, 8)
	name := g.pick(firstNames) + " " + g.pick(lastNames)
	switch form {
	case 0:
		return g.pick(namePrefixes) + " " + name
	case 1:
		return name + " " + g.pick(nameSuffixes)
	}
	return name
}

// ---- Telefone, endereço e localização ----

// phoneNumber atende $randomPhoneNumber, no formato norte-americano: o primeiro
// dígito do código de área e o da central nunca são 0 nem 1.
func (g *Generator) phoneNumber() string {
	return g.mask("!##-!##-####")
}

func (g *Generator) phoneNumberExt() string {
	return strconv.Itoa(g.between(1, 99)) + "-" + g.phoneNumber()
}

// city inventa um nome numa de quatro formas: "East Ryan", "New Daisyberg",
// "Daisyberg" ou "Spinkahaven". O sufixo vai colado ao nome.
func (g *Generator) city() string {
	switch g.intN(4) {
	case 0:
		return g.pick(cityPrefixes) + " " + g.pick(firstNames) + g.pick(citySuffixes)
	case 1:
		return g.pick(cityPrefixes) + " " + g.pick(firstNames)
	case 2:
		return g.pick(firstNames) + g.pick(citySuffixes)
	default:
		return g.pick(lastNames) + g.pick(citySuffixes)
	}
}

// streetName atende $randomStreetName: um prenome ou um sobrenome, meio a meio, e o
// tipo de logradouro.
func (g *Generator) streetName() string {
	names := lastNames
	if g.intN(2) == 1 {
		names = firstNames
	}
	return g.pick(names) + " " + g.pick(streetSuffixes)
}

// streetAddress atende $randomStreetAddress: número de cinco, quatro ou três
// dígitos, um terço das vezes cada, e o nome da rua. O número pode começar com
// zero, como no original; aqui ele sempre está no meio de um texto.
func (g *Generator) streetAddress() string {
	number := []string{"#####", "####", "###"}[g.intN(3)]
	return g.mask(number) + " " + g.streetName()
}

func (g *Generator) latitude() string  { return g.coordinate(90) }
func (g *Generator) longitude() string { return g.coordinate(180) }

// coordinate sorteia um ângulo de -limit a +limit graus e o escreve sempre
// com quatro casas. O sorteio é em décimos de milésimo de grau, inteiro, para
// o texto não depender de arredondamento de ponto flutuante.
func (g *Generator) coordinate(limit int) string {
	return decimal(g.between(-limit*10000, limit*10000), 4)
}

// decimal escreve n, contado em unidades de 10^-places, com exatamente esse
// número de casas: decimal(-273644, 4) é "-27.3644". O resultado é sempre um
// número JSON válido — tem dígito antes do ponto e não tem zero à esquerda.
func decimal(n, places int) string {
	b := make([]byte, 0, 12)
	if n < 0 {
		b = append(b, '-')
		n = -n
	}
	scale := 1
	for range places {
		scale *= 10
	}
	b = strconv.AppendInt(b, int64(n/scale), 10)
	b = append(b, '.')
	frac := strconv.Itoa(n % scale)
	for range places - len(frac) {
		b = append(b, '0')
	}
	return string(append(b, frac...))
}

// ---- Imagens ----

// avatar atende $randomAvatarImage: meio a meio entre os dois endereços que o
// gerador original usa. São só textos — nada aqui confere se a imagem existe.
func (g *Generator) avatar() string {
	if g.intN(2) == 0 {
		return "https://cloudflare-ipfs.com/ipfs/Qmd3W5DuhgHirLHGVixi6V76LhCkZUz6pnFt5AJBiyvHye/avatar/" +
			strconv.Itoa(g.between(0, 1249)) + ".jpg"
	}
	return "https://avatars.githubusercontent.com/u/" + strconv.Itoa(g.between(0, 100000000))
}

// imageDataURI é o valor de $randomImageDataUri: um SVG de fundo cinza com as
// dimensões escritas em branco, percent-codificado numa URL data:. É constante.
//
// No Postman o gerador é chamado sem largura nem altura e o SVG sai com
// width="undefined"; aqui ele tem os 640×480 das outras imagens, que é o que
// aquele código pretendia.
var imageDataURI = "data:image/svg+xml;charset=UTF-8," + encodeURIComponent(
	`<svg xmlns="http://www.w3.org/2000/svg" width="640" height="480">`+
		`<rect width="100%" height="100%" fill="grey"/>`+
		`<text x="50%" y="50%" font-size="20" dominant-baseline="middle" text-anchor="middle" fill="white">640x480</text>`+
		`</svg>`)

// encodeURIComponent é o encodeURIComponent do JavaScript: só letras, dígitos
// e - _ . ! ~ * ' ( ) passam sem escape. Nem url.QueryEscape (que troca espaço
// por "+") nem url.PathEscape (que deixa passar "&", "=" e ":") dão o mesmo
// texto.
func encodeURIComponent(s string) string {
	const unreserved = "-_.!~*'()"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			strings.IndexByte(unreserved, c) >= 0:
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte("0123456789ABCDEF"[c>>4])
			b.WriteByte("0123456789ABCDEF"[c&0x0f])
		}
	}
	return b.String()
}

// ---- Finanças ----

// bankAccount atende $randomBankAccount: oito dígitos. No original o primeiro pode
// ser zero; aqui não, para que {"conta": {{$randomBankAccount}}} — sem aspas —
// seja sempre JSON válido, e não um corpo que quebra uma vez em dez.
func (g *Generator) bankAccount() string {
	return g.noLeadingZero(8)
}

// creditCardMask atende $randomCreditCardMask: quatro dígitos, sem zero
// inicial pelo mesmo motivo de bankAccount.
func (g *Generator) creditCardMask() string {
	return g.noLeadingZero(4)
}

// noLeadingZero sorteia n dígitos, o primeiro de 1 a 9.
func (g *Generator) noLeadingZero(n int) string {
	b := make([]byte, n)
	b[0] = g.char("123456789")
	for i := 1; i < n; i++ {
		b[i] = g.char(digits)
	}
	return string(b)
}

func (g *Generator) bankAccountName() string {
	return g.pick(accountTypes) + " Account"
}

// bic atende $randomBankAccountBic, com 8 ou 11 caracteres: três letras, uma
// vogal, o código de um país, uma letra e "1"; depois, em 10% dos casos, o
// código de agência letra-vogal-letra, em 30% três dígitos, e no resto nada.
// Tem a forma de um BIC; não é o de nenhum banco.
func (g *Generator) bic() string {
	b := make([]byte, 0, 11)
	b = append(b, g.char(uppercase), g.char(uppercase), g.char(uppercase), g.char(vowels))
	b = append(b, g.pick(countryCodes)...)
	b = append(b, g.char(uppercase), '1')
	switch chance := g.between(0, 100); {
	case chance < 10:
		b = append(b, g.char(uppercase), g.char(vowels), g.char(uppercase))
	case chance < 40:
		b = append(b, g.char(digits), g.char(digits), g.char(digits))
	}
	return string(b)
}

// iban atende $randomBankAccountIban: país, dois dígitos verificadores e o
// BBAN no formato do país, sem espaços. Os verificadores são os de verdade
// (ISO 13616): um validador de IBAN aceita o valor, embora a conta não exista.
func (g *Generator) iban() string {
	format := ibanFormats[g.intN(len(ibanFormats))]
	bban := make([]byte, len(format.bban))
	for i := range bban {
		switch format.bban[i] {
		case 'a':
			bban[i] = g.char(uppercase)
		case 'n':
			bban[i] = g.char(digits)
		default:
			bban[i] = g.char(uppercase + digits)
		}
	}
	// O verificador é 98 menos o resto por 97 do BBAN seguido do país e de "00".
	dv := 98 - mod97(string(bban)+format.country+"00")
	return format.country + string([]byte{'0' + byte(dv/10), '0' + byte(dv%10)}) + string(bban)
}

// mod97 calcula o resto por 97 de um texto de IBAN, em que cada dígito vale
// ele mesmo e cada letra vale dois dígitos, de A=10 a Z=35. Vai acumulando o
// resto porque o número inteiro, com mais de trinta dígitos, não cabe em
// nenhum tipo inteiro.
func mod97(s string) int {
	rem := 0
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= '0' && c <= '9' {
			rem = (rem*10 + int(c-'0')) % 97
		} else {
			rem = (rem*100 + int(c-'A') + 10) % 97
		}
	}
	return rem
}

// bitcoin atende $randomBitcoin: de 25 a 34 caracteres, o primeiro "1" ou "3"
// e os outros em base58. Não é um endereço válido — falta a soma de
// verificação —, só tem a forma de um.
func (g *Generator) bitcoin() string {
	b := make([]byte, g.between(25, 34))
	b[0] = g.char("13")
	for i := 1; i < len(b); i++ {
		b[i] = g.char(base58)
	}
	return string(b)
}

// ---- Negócios ----

// companyName atende $randomCompanyName, um terço das vezes em cada forma:
// "Grady LLC", "Johns - Kassulke" ou "Rowe, Quitzon and Kuhn".
func (g *Generator) companyName() string {
	switch g.intN(3) {
	case 0:
		return g.pick(lastNames) + " " + g.pick(companySuffixes)
	case 1:
		return g.pick(lastNames) + " - " + g.pick(lastNames)
	default:
		return g.pick(lastNames) + ", " + g.pick(lastNames) + " and " + g.pick(lastNames)
	}
}

// ---- Datas ----

// oneYear é o alcance de $randomDateFuture e $randomDatePast. São 365 dias
// exatos, como no original, e não um ano de calendário.
const oneYear = 365 * 24 * time.Hour

func (g *Generator) dateFuture() string {
	return formatJSDate(g.now().Add(g.offset(oneYear)))
}

func (g *Generator) datePast() string {
	return formatJSDate(g.now().Add(-g.offset(oneYear)))
}

func (g *Generator) dateRecent() string {
	return formatJSDate(g.now().Add(-g.offset(24 * time.Hour)))
}

// offset sorteia quanto uma data fica longe de agora: de um segundo até
// o alcance, em milissegundos inteiros, como o original.
func (g *Generator) offset(span time.Duration) time.Duration {
	minMS := time.Second.Milliseconds()
	return time.Duration(minMS+g.int64N(span.Milliseconds()-minMS+1)) * time.Millisecond
}

// formatJSDate escreve um instante como o Date#toString do JavaScript, que é o que o
// Postman põe no lugar das três dinâmicas de data.
//
// Lá o texto sai no fuso da máquina, com o nome longo do fuso entre parênteses
// ("Brasilia Standard Time"), que o Go não conhece. Aqui sai sempre em UTC:
// não muda de uma máquina para outra, não quebra teste em servidor de
// integração, e é letra por letra o que o Postman produz numa máquina em UTC.
// Quem lê com new Date(...) aceita as duas formas.
func formatJSDate(t time.Time) string {
	return t.UTC().Format("Mon Jan 02 2006 15:04:05") + " GMT+0000 (Coordinated Universal Time)"
}

// ---- Domínios, e-mails e nomes de usuário ----

// domainWord é um prenome em minúsculas: os prenomes daqui não têm
// pontuação a remover.
func (g *Generator) domainWord() string {
	return strings.ToLower(g.pick(firstNames))
}

func (g *Generator) domainName() string {
	return g.domainWord() + "." + g.pick(domainSuffixes)
}

// url atende $randomUrl: protocolo e domínio, sem caminho.
func (g *Generator) url() string {
	return g.pick(protocols) + "://" + g.domainName()
}

// userName atende $randomUserName, um terço das vezes em cada forma: "Alia99",
// "Jarrell.Gutkowski" ou "Lottie_Smitham24". As maiúsculas ficam.
func (g *Generator) userName() string {
	form := g.intN(3)
	name := g.pick(firstNames)
	if form == 0 {
		return name + strconv.Itoa(g.between(0, 99))
	}
	name += string(g.char("._")) + g.pick(lastNames)
	if form == 2 {
		name += strconv.Itoa(g.between(0, 99))
	}
	return name
}

func (g *Generator) email() string {
	return g.userName() + "@" + g.pick(emailProviders)
}

func (g *Generator) exampleEmail() string {
	return g.userName() + "@" + g.pick(exampleDomains)
}

// ---- Arquivos e diretórios ----

// commonFileExt atende $randomCommonFileExt: sorteia um dos nove tipos comuns
// e depois uma das extensões dele — por isso "pdf" sai muito mais que "m2v".
func (g *Generator) commonFileExt() string {
	return g.pick(extsByMIME[g.pick(commonTypes)])
}

func (g *Generator) fileName() string {
	return g.fileStem() + "." + g.pick(mimeExts)
}

func (g *Generator) commonFileName() string {
	return g.fileStem() + "." + g.commonFileExt()
}

// fileStem é o nome antes do ponto: de uma a três palavras, em
// minúsculas, com "_" no lugar de tudo que não é letra, dígito ou "_" — o
// espaço entre as palavras inclusive ("soft_keyboard", "24_7").
func (g *Generator) fileStem() string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' {
			return r
		}
		return '_'
	}, strings.ToLower(g.wordList(g.between(1, 3))))
}

func (g *Generator) filePath() string {
	return g.pick(directories) + "/" + g.fileName()
}

// ---- Lojas ----

// price atende $randomPrice: de 0.00 a 1000.00, sempre com duas casas e sem
// símbolo de moeda. O sorteio é em centavos inteiros.
func (g *Generator) price() string {
	return decimal(g.between(0, 100000), 2)
}

// ---- Gramática ----

// wordSources são os 27 lugares de onde $randomWord tira uma palavra: é o
// que faz dela ora um produto, ora um país, ora um verbo.
var wordSources = []generatorFunc{
	pickFrom(departments),
	joinPick(productAdjectives, productMaterials, products),
	pickFrom(productAdjectives),
	pickFrom(productMaterials),
	pickFrom(products),
	pickFrom(colors),

	pickFrom(catchPhraseAdjectives),
	pickFrom(catchPhraseDescriptors),
	pickFrom(catchPhraseNouns),
	pickFrom(bsAdjectives),
	pickFrom(bsVerbs),
	pickFrom(bsNouns),

	pickFrom(streetSuffixes),
	pickFrom(counties),
	pickFrom(countryNames),
	pickFrom(states),

	(*Generator).bankAccountName,
	pickFrom(transactionTypes),
	pickFrom(currencyNames),

	pickFrom(techNouns),
	pickFrom(techVerbs),
	pickFrom(techAdjectives),
	pickFrom(ingVerbs),
	pickFrom(abbreviations),

	pickFrom(jobDescriptors),
	pickFrom(jobAreas),
	pickFrom(jobTypes),
}

// word atende $randomWord. A fonte sorteada pode dar mais de uma palavra
// ("Home Loan Account"); fica só um dos pedaços, ao acaso.
func (g *Generator) word() string {
	parts := strings.Fields(wordSources[g.intN(len(wordSources))](g))
	return parts[g.intN(len(parts))]
}

// wordList repete word n vezes, com espaço entre elas.
func (g *Generator) wordList(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = g.word()
	}
	return strings.Join(parts, " ")
}

// words atende $randomWords: de duas a cinco.
func (g *Generator) words() string {
	return g.wordList(g.between(2, 5))
}

// phrase atende $randomPhrase. Os modelos usam a sintaxe de marcadores do
// próprio pacote, e quem os preenche é Expand: como ele consulta a cada
// ocorrência, dois {{noun}} no mesmo modelo saem diferentes.
func (g *Generator) phrase() string {
	return Expand(g.pick(phraseTemplates), func(slot string) (string, bool) {
		switch slot {
		case "verb":
			return g.pick(techVerbs), true
		case "noun":
			return g.pick(techNouns), true
		case "adjective":
			return g.pick(techAdjectives), true
		case "abbreviation":
			return g.pick(abbreviations), true
		case "ingverb":
			return g.pick(ingVerbs), true
		}
		return "", false
	})
}

// ---- Lorem ipsum ----

// loremWordList sorteia n palavras latinas e as une com sep.
func (g *Generator) loremWordList(n int, sep string) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = g.pick(lorem)
	}
	return strings.Join(parts, sep)
}

func (g *Generator) loremWords() string {
	return g.loremWordList(3, " ")
}

func (g *Generator) loremSlug() string {
	return g.loremWordList(3, "-")
}

// loremSentence tem de três a dez palavras, inicial maiúscula e ponto final.
func (g *Generator) loremSentence() string {
	sentence := g.loremWordList(g.between(3, 10), " ")
	return strings.ToUpper(sentence[:1]) + sentence[1:] + "."
}

// loremSentenceList une n frases com sep.
func (g *Generator) loremSentenceList(n int, sep string) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = g.loremSentence()
	}
	return strings.Join(parts, sep)
}

func (g *Generator) loremSentences() string {
	return g.loremSentenceList(g.between(2, 6), " ")
}

func (g *Generator) loremParagraph() string {
	return g.loremSentenceList(g.between(3, 6), " ")
}

// loremParagraphs atende $randomLoremParagraphs: três parágrafos separados
// pela sequência "\n \r" — quebra de linha, espaço, retorno de carro. Parece
// engano, mas é o que o gerador original escreve, e é por ela que um script
// feito para o Postman separa os parágrafos. A quebra de linha faz parte da
// forma deste valor, e por isso ele não cabe cru dentro de uma string JSON.
func (g *Generator) loremParagraphs() string {
	parts := make([]string, 3)
	for i := range parts {
		parts[i] = g.loremParagraph()
	}
	return strings.Join(parts, "\n \r")
}

// loremLines atende $randomLoremLines: de uma a cinco frases, uma por linha.
// Como nos parágrafos, a quebra de linha é a forma do valor.
func (g *Generator) loremLines() string {
	return g.loremSentenceList(g.between(1, 5), "\n")
}

// loremText atende $randomLoremText: uma das outras formas de lorem, ao acaso.
//
// O original sorteia entre sete, e duas delas — parágrafos e linhas — trazem
// quebra de linha: o mesmo corpo JSON passaria em cinco de cada sete envios e
// quebraria nos outros dois. Aqui o sorteio fica nas cinco formas de uma linha
// só, e o valor nunca quebra o corpo; quem quer as quebras pede
// $randomLoremLines ou $randomLoremParagraphs pelo nome.
func (g *Generator) loremText() string {
	switch g.intN(5) {
	case 0:
		return g.pick(lorem)
	case 1:
		return g.loremWords()
	case 2:
		return g.loremSentence()
	case 3:
		return g.loremSentences()
	default:
		return g.loremParagraph()
	}
}
