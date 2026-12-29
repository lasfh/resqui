// Package variable concentra a substituição de {{variáveis}} e as variáveis
// dinâmicas do Postman ({{$guid}}, {{$randomInt}} e as outras 116).
//
// O chamador monta o Lookup com a precedência de escopos desejada
// (local > data > environment > collection > globals) e opcionalmente o
// embrulha com WithDynamic, que deixa as dinâmicas por último.
package variable

import (
	"math"
	"strings"
)

// Lookup devolve o valor de um nome exato de variável. É uma função, e não um
// mapa, porque quem a monta precisa decidir a cada consulta: percorrer os
// escopos na ordem de precedência, pular a variável desligada, ficar com a
// última entre duplicatas, gerar um valor novo para uma dinâmica.
//
// ok falso quer dizer "não conheço esse nome", e o marcador fica como está.
// Valor vazio com ok verdadeiro é valor: o marcador some do texto.
//
// O nome chega como está entre as chaves, e qualquer texto sem chaves serve de
// nome: com espaços, pontos, dois-pontos, acentos, "$". Só pelo nome vazio
// Expand nunca pergunta: variável sem chave não existe, e {{}} não cita
// ninguém.
type Lookup func(name string) (value string, ok bool)

// MaxPasses é o limite de passadas do Postman (VARS_SUBREPLACE_LIMIT). É ele
// que faz uma referência circular (a = {{a}}) terminar em vez de girar para
// sempre, e é a profundidade máxima de uma cadeia de variáveis que se citam.
const MaxPasses = 19

// growthAllowance é quanto o resultado de Expand pode passar do tamanho da
// entrada. Precisa caber o uso legítimo mais pesado — um script que guarda uma
// resposta inteira (até 10 MiB) numa variável para reenviá-la — e parar a bomba
// de variáveis que se citam em dobro bem antes de ela pesar na memória.
const growthAllowance = 16 << 20

// Expand substitui {{marcadores}} em s usando lookup com o algoritmo do
// Postman (marcador mais interno \{\{([^{}]*?)\}\}, até MaxPasses, uma
// consulta por ocorrência). Tenta o nome exato antes do nome aparado, ignora
// {{}} vazio e limita o resultado a len(s)+16 MiB contra expansão exponencial.
// Se lookup for nil, devolve s inalterado.
func Expand(s string, lookup Lookup) string {
	return expand(s, lookup, growthAllowance)
}

// expand é Expand com a folga de crescimento escolhida por quem chama. Existe
// separada para os testes exercitarem o teto sem montar textos de 16 MiB.
func expand(s string, lookup Lookup, allowance int) string {
	if lookup == nil {
		return s
	}
	limit := len(s) + allowance
	if limit < len(s) { // a soma deu a volta: não há teto a impor
		limit = math.MaxInt
	}
	// O Postman repete enquanto a passada casar algum marcador, mesmo sem
	// valor; aqui se para na primeira passada que não troca nada. O resultado é
	// o mesmo — repetir as consultas que acabaram de falhar não muda o texto —
	// e um marcador sem valor deixa de custar dezenove varreduras.
	for range MaxPasses {
		next, changed := pass(s, lookup, limit)
		if !changed {
			break
		}
		s = next
	}
	return s
}

// pass troca, da esquerda para a direita, cada marcador de s que tem valor.
// O valor trocado não é examinado de novo aqui: fica para a passada seguinte,
// como no replace global do JavaScript. Sem troca nenhuma, devolve o próprio s
// sem alocar — é o caminho de todo texto que não usa variável.
func pass(s string, lookup Lookup, limit int) (string, bool) {
	var b strings.Builder
	copied := 0    // até onde s já foi escrito em b
	size := len(s) // tamanho do resultado com as trocas feitas até aqui
	changed := false
	for i := 0; ; {
		start, end := nextPlaceholder(s, i)
		if start < 0 {
			break
		}
		i = end
		value, ok := resolve(s[start+2:end-2], lookup)
		if !ok {
			continue
		}
		if size-(end-start)+len(value) > limit {
			continue // não cabe: o marcador fica literal
		}
		size += len(value) - (end - start)
		if !changed {
			changed = true
			b.Grow(size)
		}
		b.WriteString(s[copied:start])
		b.WriteString(value)
		copied = end
	}
	if !changed {
		return s, false
	}
	b.WriteString(s[copied:])
	return b.String(), true
}

// resolve procura o nome como está entre as chaves e, não achando, sem os
// espaços das pontas. O nome vazio não é procurado de nenhum dos dois jeitos.
func resolve(name string, lookup Lookup) (string, bool) {
	if name == "" {
		return "", false
	}
	if value, ok := lookup(name); ok {
		return value, true
	}
	if trimmed := strings.TrimSpace(name); trimmed != "" && len(trimmed) != len(name) {
		return lookup(trimmed)
	}
	return "", false
}

// nextPlaceholder acha o primeiro {{name}} de s a partir de i e devolve onde
// ele começa e onde termina (fim exclusivo), ou -1, -1 se não há mais nenhum.
//
// Casa exatamente o que a expressão \{\{([^{}]*?)\}\} casaria — os testes
// conferem uma contra a outra —, mas é escrita à mão: Expand roda em toda URL,
// todo header e todo corpo de toda requisição, e esta varredura é várias vezes
// mais rápida que a do pacote regexp.
func nextPlaceholder(s string, i int) (start, end int) {
	for {
		j := strings.Index(s[i:], "{{")
		if j < 0 {
			return -1, -1
		}
		start = i + j
		k := start + 2
		for k < len(s) && s[k] != '{' && s[k] != '}' {
			k++
		}
		if k+1 < len(s) && s[k] == '}' && s[k+1] == '}' {
			return start, k + 2
		}
		// O que veio depois do nome não foi "}}", então nenhum marcador começa
		// em start. Pode começar na chave seguinte: em {{{a}} é a segunda "{{"
		// que abre o marcador.
		i = start + 1
	}
}

// References lista, sem repetição e na ordem em que aparecem, os nomes citados
// em s — o que a interface usa para apontar a variável que falta definir.
//
// Os nomes vêm sem os espaços das pontas, que é a forma pela qual Expand os
// procura em último caso, e {{}} não cita ninguém. De um marcador aninhado só
// entra o miolo ({{url_{{env}}}} cita env): o nome de fora depende de um valor,
// e aqui não se consulta valor nenhum. A lista nunca é nula, para virar [] num
// JSON.
//
// Por vir aparado, o nome pode não ser o que Expand achou: num arquivo do
// Postman com uma variável chamada " host ", {{ host }} resolve pelo nome
// exato e References devolve "host". Quem usa a lista para acusar variável
// sem valor deve tratar isso como aviso, não como erro.
func References(s string) []string {
	names := []string{}
	// O mapa, e não uma busca na própria lista, porque s pode ser um corpo
	// importado com milhares de nomes distintos, e a busca linear faria disso
	// um custo quadrático.
	var seen map[string]struct{}
	for i := 0; ; {
		start, end := nextPlaceholder(s, i)
		if start < 0 {
			return names
		}
		i = end
		name := strings.TrimSpace(s[start+2 : end-2])
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		if seen == nil {
			seen = make(map[string]struct{})
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
}

// WithDynamic devolve um Lookup que consulta lookup e, se ele não souber e o
// nome começar com "$", pergunta ao gerador. As dinâmicas ficam por último de
// propósito: é a ordem do Postman, em que qualquer variável do usuário vence a
// dinâmica de mesmo nome.
//
// lookup nulo deixa só as dinâmicas; g nulo vale um Generator sem ajuste. O
// Lookup devolvido pode ser usado por várias goroutines ao mesmo tempo se
// lookup puder e se g não tiver Rand próprio (ver Generator).
func WithDynamic(lookup Lookup, g *Generator) Lookup {
	return func(name string) (string, bool) {
		if lookup != nil {
			if value, ok := lookup(name); ok {
				return value, true
			}
		}
		if strings.HasPrefix(name, "$") {
			return g.Generate(name)
		}
		return "", false
	}
}
