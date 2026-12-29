package variable

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// maxDepth limita as listas dentro de listas que Stringify percorre.
// É o mesmo teto do decodificador de encoding/json, então tudo que ele entrega
// é convertido por inteiro; o limite só existe para que uma lista montada em Go
// que contenha a si mesma não derrube o processo por estouro de pilha.
const maxDepth = 10000

// maxTextLen é o tamanho em que Stringify para de juntar os itens de uma
// lista. Uma árvore vinda de JSON nunca chega perto; o limite é para o valor
// montado por um script, em que a mesma lista pode aparecer duas vezes dentro
// de outra, e esta dentro de outra — quarenta níveis disso são um trilhão de
// itens. É a folga de Expand porque um texto maior que ela não caberia em
// troca nenhuma.
const maxTextLen = growthAllowance

// Stringify converte um valor JSON decodificado (string, float64, bool, nil,
// map[string]any, []any) no texto que o Postman põe no lugar do marcador — o
// toString() do JavaScript, e não o JSON do valor:
//
//   - string entra como está;
//   - número sai como o JavaScript o escreve: 5, 1.5, 1e+21;
//   - booleano vira true ou false, e nil vira null;
//   - objeto vira [object Object];
//   - lista vira os itens separados por vírgula, sem colchetes; dentro dela,
//     nil vira vazio e outra lista entra achatada ([1, null, [2, 3]] dá
//     "1,,2,3"), que é o que o join do JavaScript faz.
//
// É a regra para a linha de um arquivo de dados e para o valor que um script
// guardou sem ser texto. Seguir o Postman aqui importa mais do que ser útil:
// uma coleção que conta com "[object Object]" é rara, mas uma que conta com
// 1.0 chegando como "1" é comum.
//
// Uma coisa esta função não decide: no Postman, null num dado de iteração não
// vira texto — o marcador fica —, e o mesmo vale para o null que um script
// guarda com pm.variables.set. Isso cabe a quem monta o
// Lookup, que responde ok falso nesses casos em vez de chamar Stringify.
//
// Os tipos inteiros do Go e json.Number também são aceitos; qualquer outro
// valor sai pelo formato padrão do pacote fmt.
//
// O valor pode vir de um script, e por isso há dois tetos: listas aninhadas
// além de dez mil níveis viram vazio, e a lista cujo texto passa de 16 MiB é
// cortada ali.
func Stringify(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return "null"
	case []any:
		var b strings.Builder
		joinSlice(&b, x, 0)
		return b.String()
	}
	return formatItem(v)
}

// joinSlice escreve os itens de uma lista como o Array.prototype.join do
// JavaScript: vírgula entre eles, vazio no lugar de null, lista interna
// achatada pela mesma regra. Devolve falso quando o texto passou do limite e
// a conversão inteira tem de parar — não só esta lista.
func joinSlice(b *strings.Builder, items []any, depth int) bool {
	if depth > maxDepth {
		return true // fundo demais (ou lista que contém a si mesma): vira vazio
	}
	for i, item := range items {
		if b.Len() > maxTextLen {
			return false
		}
		if i > 0 {
			b.WriteByte(',')
		}
		switch x := item.(type) {
		case nil:
		case string:
			b.WriteString(x)
		case []any:
			if !joinSlice(b, x, depth+1) {
				return false
			}
		default:
			b.WriteString(formatItem(x))
		}
	}
	return true
}

// formatItem converte o que não é string, nil nem lista.
func formatItem(v any) string {
	switch x := v.(type) {
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return formatJSNumber(x, 64)
	case float32:
		return formatJSNumber(float64(x), 32)
	case map[string]any:
		return "[object Object]"
	case json.Number:
		// Quem decodifica com UseNumber recebe o texto do número; o JavaScript
		// teria feito dele um double, e é esse double que ele escreveria.
		if f, err := strconv.ParseFloat(x.String(), 64); err == nil {
			return formatJSNumber(f, 64)
		}
		return x.String()
	case int:
		return strconv.FormatInt(int64(x), 10)
	case int8:
		return strconv.FormatInt(int64(x), 10)
	case int16:
		return strconv.FormatInt(int64(x), 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint:
		return strconv.FormatUint(uint64(x), 10)
	case uint8:
		return strconv.FormatUint(uint64(x), 10)
	case uint16:
		return strconv.FormatUint(uint64(x), 10)
	case uint32:
		return strconv.FormatUint(uint64(x), 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	}
	return fmt.Sprint(v)
}

// formatJSNumber escreve um número como o Number.prototype.toString do JavaScript: o
// menor número de dígitos que identifica o valor, por extenso de 1e-6 até
// abaixo de 1e21 e em notação científica fora disso.
//
// O formato 'g' do Go não serve porque troca de notação em outros limiares
// (1e-5 em vez de 1e-7, por exemplo), e é o texto, não o valor, que vai parar
// na URL ou no corpo.
//
// bits é a precisão de origem, 32 ou 64: um float32 promovido a float64 traz
// dígitos que nunca estiveram nele (0.1 viraria 0.10000000149011612).
func formatJSNumber(f float64, bits int) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0" // o JavaScript não escreve o sinal do zero negativo
	}
	if abs := math.Abs(f); abs >= 1e-6 && abs < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, bits)
	}
	b := strconv.AppendFloat(make([]byte, 0, 24), f, 'e', -1, bits)
	// O Go escreve o expoente com pelo menos dois dígitos (1e-07); o
	// JavaScript, só com os necessários (1e-7).
	if n := len(b); n >= 4 && b[n-2] == '0' && (b[n-3] == '-' || b[n-3] == '+') {
		b[n-2] = b[n-1]
		b = b[:n-1]
	}
	return string(b)
}
