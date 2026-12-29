package variable

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// allLists reúne os vocabulários pelo nome, para os testes que valem para
// todos. Lista nova em vocab.go entra aqui também.
func allLists() map[string][]string {
	return map[string][]string{
		"colors": colors, "abbreviations": abbreviations, "techAdjectives": techAdjectives,
		"techNouns": techNouns, "techVerbs": techVerbs,
		"ingVerbs": ingVerbs, "phraseTemplates": phraseTemplates, "locales": locales,
		"protocols": protocols, "domainSuffixes": domainSuffixes,
		"emailProviders": emailProviders, "exampleDomains": exampleDomains,
		"platforms": platforms, "firstNames": firstNames, "lastNames": lastNames,
		"namePrefixes": namePrefixes, "nameSuffixes": nameSuffixes,
		"jobDescriptors": jobDescriptors, "jobAreas": jobAreas, "jobTypes": jobTypes,
		"cityPrefixes": cityPrefixes, "citySuffixes": citySuffixes, "streetSuffixes": streetSuffixes,
		"countryNames": countryNames, "countryCodes": countryCodes, "states": states,
		"counties": counties, "accountTypes": accountTypes, "transactionTypes": transactionTypes,
		"currencyCodes": currencyCodes, "currencyNames": currencyNames,
		"currencySymbols": currencySymbols, "companySuffixes": companySuffixes,
		"bsVerbs": bsVerbs, "bsAdjectives": bsAdjectives,
		"bsNouns": bsNouns, "catchPhraseAdjectives": catchPhraseAdjectives,
		"catchPhraseDescriptors": catchPhraseDescriptors, "catchPhraseNouns": catchPhraseNouns,
		"dbColumns": dbColumns, "dbTypes": dbTypes,
		"dbCollations": dbCollations, "dbEngines": dbEngines,
		"weekdays": weekdays, "months": months, "mimeNames": mimeNames,
		"mimeExts": mimeExts, "mimeCategories": mimeCategories,
		"commonCategories": commonCategories, "commonTypes": commonTypes,
		"directories": directories, "productAdjectives": productAdjectives,
		"productMaterials": productMaterials, "products": products,
		"departments": departments, "lorem": lorem,
	}
}

func TestVocabDoesNotBreakJSON(t *testing.T) {
	for name, list := range allLists() {
		if len(list) == 0 {
			t.Errorf("%s está vazia: sortear dela daria pânico", name)
		}
		for _, entry := range list {
			if strings.TrimSpace(entry) != entry || entry == "" {
				t.Errorf("%s tem entrada vazia ou com espaço nas pontas: %q", name, entry)
			}
			if strings.Contains(entry, "  ") {
				t.Errorf("%s tem entrada com dois espaços seguidos: %q", name, entry)
			}
			for _, r := range entry {
				if r == '"' || r == '\\' || r < 0x20 || r == 0x7f || r == '�' {
					t.Errorf("%s tem entrada com caractere que quebra JSON: %q", name, entry)
					break
				}
			}
		}
	}
}

func TestFullListsMatchOriginalSize(t *testing.T) {
	// Os tamanhos são os das listas originais (locale "en" do @faker-js/faker
	// 5.5.3; a de diretórios é do próprio postman-collection). O teste pega a
	// entrada perdida ou repetida numa edição.
	cases := map[string]struct {
		list []string
		want int
	}{
		"cores (A.1)":                {colors, 31},
		"siglas (A.2)":               {abbreviations, 29},
		"adjetivos técnicos (A.2)":   {techAdjectives, 18},
		"substantivos técnicos":      {techNouns, 24},
		"verbos técnicos (A.2)":      {techVerbs, 18},
		"verbos em -ing (A.2)":       {ingVerbs, 16},
		"idiomas (A.3)":              {locales, 128},
		"descritores de cargo (A.4)": {jobDescriptors, 22},
		"áreas de cargo (A.4)":       {jobAreas, 37},
		"tipos de cargo (A.4)":       {jobTypes, 25},
		"prefixos de cidade (A.5)":   {cityPrefixes, 7},
		"sufixos de cidade (A.5)":    {citySuffixes, 19},
		"colunas (A.8)":              {dbColumns, 14},
		"tipos de coluna (A.8)":      {dbTypes, 24},
		"collations (A.8)":           {dbCollations, 7},
		"engines (A.8)":              {dbEngines, 6},
		"diretórios (A.9)":           {directories, 60},
		"adjetivos de produto":       {productAdjectives, 17},
		"materiais (A.10)":           {productMaterials, 11},
		"produtos (A.10)":            {products, 24},
		"departamentos (A.10)":       {departments, 22},
		"tratamentos":                {namePrefixes, 5},
		"sufixos de nome":            {nameSuffixes, 11},
		"tipos de conta":             {accountTypes, 8},
		"tipos de transação":         {transactionTypes, 4},
		"sufixos de empresa":         {companySuffixes, 4},
		"sufixos de domínio":         {domainSuffixes, 6},
		"provedores de e-mail":       {emailProviders, 3},
		"domínios de exemplo":        {exampleDomains, 3},
		"categorias comuns":          {commonCategories, 5},
		"tipos comuns de arquivo":    {commonTypes, 9},
		"dias da semana":             {weekdays, 7},
		"meses":                      {months, 12},
		"modelos de frase":           {phraseTemplates, 8},
	}
	for name, c := range cases {
		if len(c.list) != c.want {
			t.Errorf("%s: %d entradas, quer %d", name, len(c.list), c.want)
		}
	}
}

func TestProperNamesAreLettersOnly(t *testing.T) {
	// $randomUserName, $randomDomainWord e $randomCity colam prenome e
	// sobrenome em outras coisas sem limpar nada: só funciona porque aqui não
	// há espaço, apóstrofo nem hífen.
	re := regexp.MustCompile(`^[A-Z][a-z]+$`)
	for _, name := range slices.Concat(firstNames, lastNames) {
		if !re.MatchString(name) {
			t.Errorf("%q não é uma palavra só de letras com inicial maiúscula", name)
		}
	}
	for name, list := range map[string][]string{"firstNames": firstNames, "lastNames": lastNames} {
		if dups := len(list) - len(slices.Compact(slices.Sorted(slices.Values(list)))); dups != 0 {
			t.Errorf("%s repete %d entradas", name, dups)
		}
		if len(list) < 100 {
			t.Errorf("%s tem só %d entradas; cem é o piso combinado", name, len(list))
		}
	}
}

func TestLoremIsLowercaseASCII(t *testing.T) {
	// loremSentence põe a inicial maiúscula cortando o primeiro byte: a palavra
	// tem de ser ASCII.
	re := regexp.MustCompile(`^[a-z]+$`)
	for _, word := range lorem {
		if !re.MatchString(word) {
			t.Errorf("%q não é uma palavra em minúsculas ASCII", word)
		}
	}
	if len(lorem) < 150 {
		t.Errorf("lorem tem só %d palavras", len(lorem))
	}
}

func TestMIMERegistryConsistent(t *testing.T) {
	if dups := len(mimeNames) - len(slices.Compact(slices.Sorted(slices.Values(mimeNames)))); dups != 0 {
		t.Errorf("o registro repete %d tipos", dups)
	}
	for _, mt := range mimeTypes {
		if strings.Count(mt.name, "/") != 1 {
			t.Errorf("%q não é tipo/subtipo", mt.name)
		}
	}
	// Os nove tipos comuns existem e têm extensão: sortear de lista vazia
	// daria pânico em $randomCommonFileExt.
	for _, mt := range commonTypes {
		if len(extsByMIME[mt]) == 0 {
			t.Errorf("o tipo comum %s não tem extensão no registro", mt)
		}
	}
	// As categorias comuns são categorias do registro.
	for _, category := range commonCategories {
		if !slices.Contains(mimeCategories, category) {
			t.Errorf("a categoria comum %s não aparece no registro", category)
		}
	}
	// As doze categorias que o registro original tem.
	want := []string{
		"application", "audio", "chemical", "font", "image", "message",
		"model", "multipart", "text", "video", "x-conference", "x-shader",
	}
	if !slices.Equal(mimeCategories, want) {
		t.Errorf("categorias do registro: %q, quer %q", mimeCategories, want)
	}
}

func TestIBANFormatsUseValidNotation(t *testing.T) {
	low, high := 1<<30, 0
	for _, f := range ibanFormats {
		if !slices.Contains(countryCodes, f.country) {
			t.Errorf("o país %s do IBAN não está na lista de países", f.country)
		}
		if strings.Trim(f.bban, "anc") != "" {
			t.Errorf("o BBAN de %s usa símbolo fora de a, n e c: %q", f.country, f.bban)
		}
		size := 4 + len(f.bban)
		low, high = min(low, size), max(high, size)
	}
	// A descrição do Postman fala em IBAN de 15 a 31 caracteres.
	if low != 15 || high != 31 {
		t.Errorf("os formatos vão de %d a %d caracteres; quer de 15 a 31", low, high)
	}
}

func TestPhraseTemplatesUseKnownSlots(t *testing.T) {
	slots := []string{"verb", "noun", "adjective", "abbreviation", "ingverb"}
	used := map[string]bool{}
	for _, tmpl := range phraseTemplates {
		if !strings.HasSuffix(tmpl, "!") {
			t.Errorf("o modelo não termina em \"!\": %s", tmpl)
		}
		for _, slot := range References(tmpl) {
			used[slot] = true
			if !slices.Contains(slots, slot) {
				t.Errorf("lacuna desconhecida {{%s}} em: %s", slot, tmpl)
			}
		}
	}
	for _, slot := range slots {
		if !used[slot] {
			t.Errorf("nenhum modelo usa a lacuna {{%s}}", slot)
		}
	}
}

func TestCurrenciesAndCountriesValid(t *testing.T) {
	codeRe := regexp.MustCompile(`^[A-Z]{3}$`)
	for _, m := range currencies {
		if !codeRe.MatchString(m.code) || m.name == "" {
			t.Errorf("moeda malformada: %+v", m)
		}
	}
	if slices.Contains(currencySymbols, "") {
		t.Error("currencySymbols tem entrada vazia")
	}
	alpha2Re := regexp.MustCompile(`^[A-Z]{2}$`)
	for _, p := range countries {
		if !alpha2Re.MatchString(p.code) || p.name == "" {
			t.Errorf("país malformado: %+v", p)
		}
	}
	if dups := len(countryCodes) - len(slices.Compact(slices.Sorted(slices.Values(countryCodes)))); dups != 0 {
		t.Errorf("a lista de países repete %d códigos", dups)
	}
}
