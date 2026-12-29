package aihttp

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxMessageRunes limita mensagens externas exibidas (mesmo teto de claude).
const MaxMessageRunes = 300

// MaxDisplayRunes limita nomes de exibição de modelos/quantizações.
const MaxDisplayRunes = 100

// maxID limita identificadores de máquina (CleanID).
const maxID = 100

// MaskedSecret substitui segredos removidos de mensagens.
const MaskedSecret = "•••"

// minSecretLen é o menor segredo procurado pelo valor: um mais curto
// apareceria dentro de palavras comuns e a mensagem viraria uma fileira de
// marcas. É o redact.MinSecret; as chaves de verdade têm dezenas de bytes.
const minSecretLen = 6

// Formas de credencial tiradas de toda mensagem, conheça-se ou não o valor.
var (
	// maskedKeyPattern é a chave que o servidor devolve mascarada: o 401 da
	// OpenAI repete os 8 primeiros e os 4 últimos caracteres
	// ("sk-inval********este", medido). É "sk-" seguido de asteriscos em
	// algum ponto da palavra.
	maskedKeyPattern = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]*\*+[A-Za-z0-9_*-]*`)
	// asterisksPattern é qualquer palavra com quatro asteriscos seguidos ou
	// mais: é a forma de mascarar de quase todo serviço, e o que sobra dela
	// em volta dos asteriscos ainda é pedaço do segredo.
	asterisksPattern = regexp.MustCompile(`[A-Za-z0-9_.:/+=-]*\*{4,}[A-Za-z0-9_.:/+=*-]*`)
	// anthropicKeyPattern é a chave da Anthropic inteira, a mesma regra de
	// redact.AnthropicKeys.
	anthropicKeyPattern = regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{8,}`)
	// openaiKeyPattern é a chave da OpenAI inteira (sk-proj-…, sk-…): sk- com 20
	// ou mais caracteres de chave. looksLikeKey separa dela os nomes de pacote
	// como sk-learn-compatible-models-and-tools.
	openaiKeyPattern = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`)
	// geminiKeyPattern é a chave de API do Gemini/Google AI Studio (AIza…).
	geminiKeyPattern = regexp.MustCompile(`\bAIza[A-Za-z0-9_-]{25,}`)
)

// CleanMessage sanitiza mensagens de servidores de IA antes de log ou tela:
// remove segredos exatos (≥6 bytes), chaves mascaradas (sk-...* ou ≥4
// asteriscos), formatos Anthropic/OpenAI/Gemini, controles e caracteres de
// formatação (Cf), e trunca em MaxMessageRunes.
//
// A remoção de segredos roda antes e depois de stripControls para impedir
// evasão com caracteres invisíveis intercalados.
func CleanMessage(msg string, secrets ...string) string {
	msg = stripSecrets(msg, secrets)
	msg = stripControls(msg)
	msg = stripSecrets(msg, secrets)
	return truncate(msg, MaxMessageRunes)
}

// stripSecrets tira os segredos dados e as formas conhecidas.
func stripSecrets(msg string, secrets []string) string {
	for _, s := range secrets {
		if s = strings.TrimSpace(s); len(s) >= minSecretLen {
			msg = strings.ReplaceAll(msg, s, MaskedSecret)
		}
	}
	if strings.Contains(msg, "*") {
		msg = maskedKeyPattern.ReplaceAllString(msg, MaskedSecret)
		msg = asterisksPattern.ReplaceAllString(msg, MaskedSecret)
	}
	if strings.Contains(msg, "sk-") {
		msg = anthropicKeyPattern.ReplaceAllString(msg, MaskedSecret)
		msg = openaiKeyPattern.ReplaceAllStringFunc(msg, func(m string) string {
			if looksLikeKey(m[len("sk-"):]) {
				return MaskedSecret
			}
			return m
		})
	}
	if strings.Contains(msg, "AIza") {
		msg = geminiKeyPattern.ReplaceAllString(msg, MaskedSecret)
	}
	return msg
}

// looksLikeKey diz se o que vem depois de "sk-" tem ao menos uma letra e um
// dígito, como toda chave gerada; um nome escrito por gente raramente tem.
func looksLikeKey(s string) bool {
	return strings.ContainsFunc(s, unicode.IsLetter) && strings.ContainsFunc(s, unicode.IsDigit)
}

// stripControls troca os controles e as quebras por espaço, apaga os de
// formatação e junta os espaços. Byte inválido de UTF-8 vira U+FFFD.
func stripControls(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.Is(unicode.Cf, r):
			return -1
		case unicode.IsControl(r):
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "�"))
	return strings.Join(strings.Fields(s), " ")
}

// truncate corta s em max runas, com "…" no lugar do resto.
func truncate(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return strings.TrimRightFunc(string(r[:max]), unicode.IsSpace) + "…"
}

// CleanDisplayText limpa um texto de exibição que veio de um servidor de IA
// (o nome de um modelo, o tamanho e a quantização): sem controle, sem
// caractere de direção nem de largura zero, numa linha só e com até max
// runas (MaxDisplayRunes quando max ≤ 0). O React escapa o HTML, mas desenha
// os caracteres de direção: um nome com U+202E inverteria o resto da linha.
// Não serve para o id do modelo, que é validado pela regra do provedor e
// descartado quando não passa, nunca consertado.
func CleanDisplayText(s string, max int) string {
	if max <= 0 {
		max = MaxDisplayRunes
	}
	return truncate(stripControls(s), max)
}

// CleanID limpa um identificador de máquina vindo de fora — o x-request-id,
// o type, o code e o param de um erro —: só letras e dígitos ASCII e
// _ - . : [ ], até 100 bytes. Ele vai para o log e para a mensagem, e um id
// não tem por que trazer outra coisa.
func CleanID(id string) string {
	id = strings.Map(func(r rune) rune {
		switch {
		case r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			return r
		case strings.ContainsRune("_-.:[]", r):
			return r
		}
		return -1
	}, id)
	if len(id) > maxID {
		id = id[:maxID]
	}
	return id
}

// maxTokens é o teto de uma contagem de tokens lida de um servidor: bem
// acima de qualquer janela real, e longe do estouro quando somada.
const maxTokens = 1_000_000_000

// ClampTokens limita uma contagem de tokens vinda de fora a 0…1e9 antes de
// ela ser somada ou mostrada: um servidor hostil mandaria um uso negativo ou
// perto do estouro do int64.
func ClampTokens(n int64) int64 {
	return min(max(n, 0), maxTokens)
}
