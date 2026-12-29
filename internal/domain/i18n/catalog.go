package i18n

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// catalog guarda as traduções de cada idioma, indexadas pelo texto em
// português. É escrito no init dos arquivos de internal/infrastructure/i18n/catalog
// e lido concorrentemente; o RWMutex permite leituras paralelas.
type catalog struct {
	mu           sync.RWMutex
	translations map[Locale]map[string]string
	// rejections são as entradas que Register não aceitou. Não derrubam o
	// programa: a mensagem sai em português, e o teste de cobertura as acusa.
	rejections []rejection
}

// rejection é uma entrada que Register não aceitou, e por quê. Chave vazia é o
// registro inteiro recusado (o idioma não é de tradução).
type rejection struct {
	Locale Locale
	Key    string
	Reason string
}

func (r rejection) String() string {
	if r.Key == "" {
		return fmt.Sprintf("idioma %q: %s", r.Locale, r.Reason)
	}
	return fmt.Sprintf("%s %q: %s", r.Locale, r.Key, r.Reason)
}

// defaultCatalog é o catálogo de todo o programa.
var defaultCatalog = &catalog{translations: map[Locale]map[string]string{}}

// Register acrescenta traduções do idioma l ao catálogo. A chave é o texto em
// português, exatamente como aparece no código (com os verbos de formato); o
// valor, a mesma frase em l.
//
// Uma entrada só entra se for segura de usar: o idioma tem de ser um dos
// suportados (e não o de origem, que não se traduz), a tradução não pode ser
// vazia e tem de consumir os mesmos argumentos com os mesmos verbos que o
// original — senão a frase sairia com %!d(string=...) no meio, ou sem o
// valor. Quando a ordem das palavras muda, o índice explícito (%[2]s) diz
// qual argumento vai onde. A mesma chave registrada de novo com outra
// tradução também é recusada, e a primeira fica.
//
// O que é recusado não entra e não derruba nada: a mensagem continua em
// português, e o teste de cobertura do pacote lista as recusas. Seguro para
// uso concorrente, mas o lugar dele é o init de um arquivo do catálogo.
func Register(l Locale, translations map[string]string) {
	defaultCatalog.register(l, translations)
}

func (c *catalog) register(l Locale, translations map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if l == PtBR || !slices.Contains(Supported(), l) {
		c.rejections = append(c.rejections, rejection{Locale: l, Reason: "não é um idioma de tradução"})
		return
	}
	table := c.translations[l]
	if table == nil {
		table = make(map[string]string, len(translations))
		c.translations[l] = table
	}
	// Em ordem, para a lista de recusas sair igual a cada execução.
	for _, key := range slices.Sorted(maps.Keys(translations)) {
		translation := translations[key]
		if err := checkTranslation(key, translation); err != nil {
			c.rejections = append(c.rejections, rejection{Locale: l, Key: key, Reason: err.Error()})
			continue
		}
		if existing, exists := table[key]; exists && existing != translation {
			c.rejections = append(c.rejections, rejection{Locale: l, Key: key,
				Reason: fmt.Sprintf("registrada duas vezes, com %q e com %q", existing, translation)})
			continue
		}
		table[key] = translation
	}
}

// lookup devolve a tradução de key em l, se houver.
func (c *catalog) lookup(l Locale, key string) (string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	t, ok := c.translations[l][key]
	return t, ok
}

// hasLocale diz se há alguma tradução para l: sem nenhuma, Localize nem
// percorre a cadeia, porque tudo sairia em português de qualquer jeito.
func (c *catalog) hasLocale(l Locale) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.translations[l]) > 0
}

// rejected devolve uma cópia das recusas, para o teste de cobertura.
func (c *catalog) rejected() []rejection {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return slices.Clone(c.rejections)
}

// T devolve o texto format no idioma l, formatado com args como o
// fmt.Sprintf o formataria. É para o texto que não é erro: aviso, rótulo,
// linha de ajuda. Sem tradução, sai o português; um argumento que é erro sai
// no idioma l (ver Localize).
func T(l Locale, format string, args ...any) string {
	if l == PtBR {
		if len(args) == 0 && !strings.Contains(format, "%") {
			return format
		}
		return fmt.Sprintf(format, args...)
	}
	return render(l, format, args, false, 0)
}

// Tc é o T no idioma do contexto (ver WithLocale): a forma de quem está dentro
// de um pedido e não precisa saber de idioma nenhum.
func Tc(ctx context.Context, format string, args ...any) string {
	return T(FromContext(ctx), format, args...)
}

// render monta a mensagem format no idioma l. literal marca o texto de
// New, que não é formato e sai como está. Os argumentos que são erro saem
// localizados também; depth limita a recursão por eles.
func render(l Locale, format string, args []any, literal bool, depth int) string {
	translated, ok := defaultCatalog.lookup(l, format)
	if !ok {
		translated = format
	}
	if literal {
		return translated
	}
	if len(args) == 0 && !strings.Contains(translated, "%") {
		return translated
	}
	args = localizeArgs(translated, args, l, depth)
	// fmt.Errorf, e não Sprintf: só ele aceita o %w do formato de um erro, e
	// com o mesmo texto que o Sprintf daria para %v.
	return fmt.Errorf(translated, args...).Error()
}

// checkTranslation diz por que translation não pode substituir original, ou nil
// se pode: os dois têm de consumir os mesmos argumentos, cada um com o mesmo
// verbo (largura, precisão e flags podem mudar; o índice explícito %[n]
// conta como o argumento n). É a conferência de Register, e também a do
// teste de cobertura, para os dois dizerem a mesma coisa.
func checkTranslation(original, translation string) error {
	if translation == "" {
		return errEmptyTranslation
	}
	want, err := signature(original)
	if err != nil {
		return fmt.Errorf("o original tem formato malformado: %w", err)
	}
	got, err := signature(translation)
	if err != nil {
		return fmt.Errorf("a tradução tem formato malformado: %w", err)
	}
	if want != got {
		return fmt.Errorf("verbos diferentes do original: %s na tradução, %s no original",
			readable(got), readable(want))
	}
	return nil
}

// errEmptyTranslation é a recusa da tradução em branco: ela apagaria a mensagem
// na tela, o que é pior que mostrá-la em português.
var errEmptyTranslation = fmt.Errorf("tradução vazia")

// readable mostra uma assinatura vazia como o que ela significa.
func readable(a string) string {
	if a == "" {
		return "nenhum verbo"
	}
	return a
}

// signature descreve os argumentos que um formato consome, lendo-o como o fmt
// lê: "1:%s 2:%d" quer dizer o primeiro argumento com %s e o segundo com %d.
// A ordem dos verbos no texto não entra — é o que deixa a tradução reordenar
// a frase com %[n]. Um argumento usado com dois verbos aparece com os dois.
func signature(format string) (string, error) {
	uses, err := argUses(format)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(uses))
	for _, n := range slices.Sorted(maps.Keys(uses)) {
		for _, v := range slices.Sorted(maps.Keys(uses[n])) {
			parts = append(parts, strconv.Itoa(n+1)+":%"+string(v))
		}
	}
	return strings.Join(parts, " "), nil
}

// argUses lê o formato como o fmt lê e diz, para cada argumento
// (contando do zero), os verbos que o consomem; o * de largura ou precisão
// conta como o verbo '*'.
func argUses(format string) (map[int]map[rune]bool, error) {
	uses := map[int]map[rune]bool{}
	use := func(arg int, verb rune) {
		if uses[arg] == nil {
			uses[arg] = map[rune]bool{}
		}
		uses[arg][verb] = true
	}
	arg := 0
	for i := 0; i < len(format); {
		if format[i] != '%' {
			i++
			continue
		}
		i++
		for i < len(format) && strings.IndexByte("+-# 0", format[i]) >= 0 {
			i++
		}
		var err error
		if arg, i, err = explicitIndex(format, i, arg); err != nil {
			return nil, err
		}
		// Largura: número, ou * que consome um argumento inteiro.
		if i < len(format) && format[i] == '*' {
			use(arg, '*')
			arg++
			i++
		} else {
			for i < len(format) && format[i] >= '0' && format[i] <= '9' {
				i++
			}
		}
		if i < len(format) && format[i] == '.' {
			i++
			if arg, i, err = explicitIndex(format, i, arg); err != nil {
				return nil, err
			}
			if i < len(format) && format[i] == '*' {
				use(arg, '*')
				arg++
				i++
			} else {
				for i < len(format) && format[i] >= '0' && format[i] <= '9' {
					i++
				}
			}
		}
		if arg, i, err = explicitIndex(format, i, arg); err != nil {
			return nil, err
		}
		if i >= len(format) {
			return nil, fmt.Errorf("%% sem verbo no fim")
		}
		verb, size := utf8.DecodeRuneInString(format[i:])
		i += size
		if verb == '%' {
			// %% é o sinal de porcento; não consome argumento.
			continue
		}
		use(arg, verb)
		arg++
	}
	return uses, nil
}

// explicitIndex lê um [n] na posição i, se houver, e devolve o argumento que
// passa a valer (n-1) e a posição depois dele.
func explicitIndex(format string, i, arg int) (int, int, error) {
	if i >= len(format) || format[i] != '[' {
		return arg, i, nil
	}
	end := strings.IndexByte(format[i:], ']')
	if end < 0 {
		return 0, 0, fmt.Errorf("índice de argumento sem ]")
	}
	n, err := strconv.Atoi(format[i+1 : i+end])
	if err != nil || n < 1 || n > 99 {
		return 0, 0, fmt.Errorf("índice de argumento inválido: %s", format[i:i+end+1])
	}
	return n - 1, i + end + 1, nil
}
