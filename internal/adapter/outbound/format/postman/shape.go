package postman

import (
	"bytes"
	"encoding/json"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Limites estruturais verificados antes da decodificação: uma lista de milhões
// de "{}" cabe em 64 MiB mas alocaria dezenas de gigabytes ao ser montada.
const (
	// MaxElements é quantos elementos uma lista, ou quantas chaves um objeto,
	// pode ter. É o mesmo teto dos itens: nenhum header, query ou exemplo de
	// verdade chega perto.
	MaxElements = MaxItems
	// MaxValues é quantos valores JSON — objetos, listas, textos, números,
	// booleanos e null — o documento inteiro pode ter. Uma coleção grande, de
	// milhares de requisições com headers e exemplos, fica na casa das
	// centenas de milhares.
	MaxValues = 2_000_000
	// MaxNesting é quantos níveis de objetos e listas, um dentro do outro, o
	// documento pode ter. Cada pasta gasta dois (o objeto e a lista item), e
	// portable.MaxDepth pastas com o que vai dentro de uma requisição cabem
	// com folga.
	MaxNesting = 512
)

// errShape é a causa comum dos erros de forma.
var errShape = i18n.New("o documento passa dos limites de tamanho")

// jsonLevel é um objeto ou lista aberto durante checkShape.
type jsonLevel struct {
	isObject bool
	// expectKey diz, num objeto, que o próximo token é uma chave.
	expectKey bool
	n         int
}

// checkShape percorre o documento token a token, sem montá-lo, e recusa o que
// passa de MaxElements, MaxValues ou MaxNesting. A memória usada é a da pilha
// de níveis. Erro de sintaxe não é dele: devolve nil e deixa a decodificação
// de verdade dizer qual foi, com a mensagem de sempre.
func checkShape(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var stack []jsonLevel
	// valueClosed marca, no objeto de cima, que o valor de uma chave acabou.
	valueClosed := func() {
		if len(stack) > 0 && stack[len(stack)-1].isObject {
			stack[len(stack)-1].expectKey = true
		}
	}
	values := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			// Fim do documento (io.EOF) ou erro de sintaxe: aqui não há mais
			// o que medir.
			return nil
		}
		d, delim := tok.(json.Delim)
		if delim && (d == ']' || d == '}') {
			if len(stack) == 0 {
				return nil
			}
			stack = stack[:len(stack)-1]
			valueClosed()
			continue
		}
		if len(stack) > 0 {
			top := &stack[len(stack)-1]
			if top.isObject && top.expectKey {
				// Uma chave: conta como elemento do objeto, não como valor.
				top.expectKey = false
				top.n++
				if top.n > MaxElements {
					return i18n.Errorf("%w: um objeto tem mais de %d chaves", errShape, MaxElements)
				}
				continue
			}
			if !top.isObject {
				top.n++
				if top.n > MaxElements {
					return i18n.Errorf("%w: uma lista tem mais de %d elementos", errShape, MaxElements)
				}
			}
		}
		values++
		if values > MaxValues {
			return i18n.Errorf("%w: são mais de %d valores", errShape, MaxValues)
		}
		if delim {
			if len(stack) >= MaxNesting {
				return i18n.Errorf("%w: são mais de %d níveis de objetos e listas", errShape, MaxNesting)
			}
			stack = append(stack, jsonLevel{isObject: d == '{', expectKey: d == '{'})
			continue
		}
		valueClosed()
	}
}
