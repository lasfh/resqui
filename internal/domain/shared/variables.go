package shared

import "slices"

// Mesclagem de variáveis.
//
// Definir uma variável não pode significar reenviar a lista inteira. Quem faz
// isso precisa ler antes, e entre a leitura e a gravação cabe outra escrita —
// que se perde sem deixar rastro. Com a mesclagem, quem chama diz apenas as
// chaves que quer definir, e as outras nem entram na conversa.

// VariablePatch é uma variável a definir — ou, com Remove, a apagar. Value
// sempre vale; Enabled, Description e Secret são ponteiros porque ausente quer
// dizer "não mexa nisso" numa variável que já existe — e uma nova nasce
// ligada e sem a marca de segredo, que é o único padrão útil.
type VariablePatch struct {
	Key         string  `json:"key"`
	Value       string  `json:"value"`
	Enabled     *bool   `json:"enabled,omitempty"`
	Description *string `json:"description,omitempty"`
	// Secret marca (ou desmarca) o valor como segredo (ver KeyValue.Secret).
	// Ausente preserva a marca de quem já existe: um script que renova um token
	// marcado não deve fazê-lo aparecer na tela. Vem no mesmo pedido do valor,
	// e não numa segunda escrita, para que o valor nunca fique gravado sem a
	// marca entre uma escrita e outra.
	Secret *bool `json:"secret,omitempty"`
	// Remove apaga a chave em vez de defini-la — o pm.environment.unset de um
	// script. Value, Enabled, Description e Secret são ignorados.
	Remove bool `json:"remove,omitempty"`
}

// MergeReport conta o que aconteceu com cada chave informada. As cinco listas
// não se sobrepõem enquanto cada chave for informada uma vez só; a que aparece
// mais de uma vez no mesmo pedido é contada a cada vez, na ordem em que foi
// aplicada. As que interessam são Overwritten e Removed: trocar um valor que
// já existia e apagar uma variável são as únicas operações aqui capazes de
// destruir alguma coisa.
type MergeReport struct {
	// Created não existiam antes.
	Created []string `json:"created,omitempty"`
	// Filled existiam vazias e ganharam valor — o caso do {{baseUrl}} logo
	// depois de uma importação.
	Filled []string `json:"filled,omitempty"`
	// Overwritten tinham valor e passaram a ter outro.
	Overwritten []string `json:"overwritten,omitempty"`
	// Unchanged foram informadas com o valor que já tinham — ou mandadas apagar
	// sem que houvesse o que apagar.
	Unchanged []string `json:"unchanged,omitempty"`
	// Removed existiam e foram apagadas.
	Removed []string `json:"removed,omitempty"`
}

// MergeVariables aplica patches sobre current preservando a ordem existente
// (novas vão ao fim) e operando apenas nas chaves nomeadas.
//
// Em duplicatas, define altera a última linha ligada (caindo na última
// desligada se não houver ligada). Remove apaga todas as ligadas e preserva as
// desligadas, espelhando o unset do Postman. A lista retornada nunca é nula.
func MergeVariables(current []KeyValue, patches []VariablePatch) ([]KeyValue, MergeReport) {
	m := newVarMerger(current)
	var report MergeReport
	for _, patch := range patches {
		if patch.Key == "" {
			continue
		}
		if patch.Remove {
			if m.remove(patch.Key) {
				report.Removed = append(report.Removed, patch.Key)
			} else {
				report.Unchanged = append(report.Unchanged, patch.Key)
			}
			continue
		}

		i, exists := m.target(patch.Key)
		if !exists {
			m.add(KeyValue{
				Key: patch.Key, Value: patch.Value, Enabled: patch.Enabled == nil || *patch.Enabled,
				Description: stringOr(patch.Description, ""), Secret: patch.Secret != nil && *patch.Secret,
			})
			report.Created = append(report.Created, patch.Key)
			continue
		}

		prev := m.rows[i].Value
		m.rows[i].Value = patch.Value
		if patch.Enabled != nil {
			m.setEnabled(i, *patch.Enabled)
		}
		if patch.Description != nil {
			m.rows[i].Description = *patch.Description
		}
		if patch.Secret != nil {
			m.rows[i].Secret = *patch.Secret
		}
		switch {
		case prev == patch.Value:
			report.Unchanged = append(report.Unchanged, patch.Key)
		case prev == "":
			report.Filled = append(report.Filled, patch.Key)
		default:
			report.Overwritten = append(report.Overwritten, patch.Key)
		}
	}
	return m.list(), report
}

// varMerger é a lista em obras. Guarda onde está cada chave para que definir e
// apagar não precisem percorrer a lista a cada pedido: a mesclagem roda dentro
// da transação de escrita do banco, com um pedido que vem de fora — de uma
// chamada à API, das mutações de um script —, e o tempo dela não pode crescer
// com o produto do tamanho da lista pelo do pedido.
type varMerger struct {
	// rows é uma cópia: a lista de quem chamou não é alterada.
	rows []KeyValue
	// positions guarda, por chave e em ordem, os índices das linhas que valem.
	positions map[string][]int
	// enabledCount conta, por chave, quantas dessas linhas estão ligadas. É o que
	// deixa apagar responder na hora quando não há o que apagar, e parar de
	// procurar assim que apagou tudo.
	enabledCount map[string]int
	// lastEnabled guarda, por chave, o índice da última linha ligada que target
	// já encontrou; ausente quer dizer "procure de novo".
	lastEnabled map[string]int
	// deleted marca as linhas removidas, que só saem da lista no fim: tirá-las
	// na hora mudaria o índice de todas as seguintes.
	deleted map[int]bool
	// visited conta as posições por onde remove passou. Não decide nada: é a
	// medida que o teste usa para garantir que a busca continua proporcional ao
	// que há para apagar, e não ao tamanho da lista vezes o do pedido.
	visited int
}

// newVarMerger começa a mesclagem sobre uma cópia de current, já com as
// posições e a contagem das ligadas de cada chave.
func newVarMerger(current []KeyValue) *varMerger {
	m := &varMerger{
		rows:         append([]KeyValue(nil), current...),
		positions:    make(map[string][]int, len(current)),
		enabledCount: make(map[string]int, len(current)),
		deleted:      map[int]bool{},

		lastEnabled: map[string]int{},
	}
	for i, kv := range m.rows {
		m.positions[kv.Key] = append(m.positions[kv.Key], i)
		if kv.Enabled {
			m.enabledCount[kv.Key]++
		}
	}
	return m
}

// target devolve o índice da linha que recebe o valor novo: a última ligada com
// a chave, ou a última de todas quando nenhuma está ligada.
//
// A busca pela ligada guarda o que achou em lastEnabled: sem isso, uma linha
// ligada no começo seguida de milhares de desligadas da mesma chave faria cada
// pedido atravessá-las de novo. A marca só se perde quando a chave muda de
// estado (setEnabled, remove), e aí a busca seguinte recomeça do fim.
func (m *varMerger) target(key string) (int, bool) {
	p := m.positions[key]
	if len(p) == 0 {
		return 0, false
	}
	if m.enabledCount[key] == 0 {
		return p[len(p)-1], true
	}
	if i, ok := m.lastEnabled[key]; ok {
		return i, true
	}
	for _, i := range slices.Backward(p) {
		m.visited++
		if m.rows[i].Enabled {
			m.lastEnabled[key] = i
			return i, true
		}
	}
	// A contagem diz que há uma ligada; não achá-la é defeito da contagem, e
	// a última linha é o comportamento mais próximo do de antes.
	return p[len(p)-1], true
}

// add põe uma linha nova no fim da lista.
func (m *varMerger) add(kv KeyValue) {
	m.positions[kv.Key] = append(m.positions[kv.Key], len(m.rows))
	if kv.Enabled {
		m.enabledCount[kv.Key]++
		// A nova é a última da chave: se está ligada, é a última ligada.
		m.lastEnabled[kv.Key] = len(m.rows)
	}
	m.rows = append(m.rows, kv)
}

// setEnabled liga ou desliga a linha i, mantendo a contagem em dia.
func (m *varMerger) setEnabled(i int, enabled bool) {
	if m.rows[i].Enabled == enabled {
		return
	}
	m.rows[i].Enabled = enabled
	key := m.rows[i].Key
	if enabled {
		m.enabledCount[key]++
	} else {
		m.enabledCount[key]--
	}
	delete(m.lastEnabled, key)
}

// remove remove as linhas ligadas da chave e diz se havia alguma.
//
// Procura do fim para o começo e para quando a contagem zera. Depois de uma
// remoção, a única linha da chave que pode voltar a estar ligada é a última —
// sem ligada nenhuma, é só nela que definir mexe —, de modo que a busca seguinte a encontra de
// primeira: as desligadas que ficaram para trás não são percorridas de novo a
// cada pedido.
func (m *varMerger) remove(key string) bool {
	remaining := m.enabledCount[key]
	if remaining == 0 {
		return false
	}
	p := m.positions[key]
	start := len(p)
	for start > 0 && remaining > 0 {
		start--
		m.visited++
		if i := p[start]; m.rows[i].Enabled {
			m.deleted[i] = true
			p[start] = -1
			remaining--
		}
	}
	// De start em diante a lista foi percorrida: ficam as desligadas, na ordem.
	kept := p[:start]
	for _, i := range p[start:] {
		if i >= 0 {
			kept = append(kept, i)
		}
	}
	if len(kept) == 0 {
		delete(m.positions, key)
	} else {
		m.positions[key] = kept
	}
	delete(m.enabledCount, key)
	delete(m.lastEnabled, key)
	return true
}

// list devolve as linhas que sobraram, na ordem original.
func (m *varMerger) list() []KeyValue {
	if len(m.deleted) == 0 {
		return NonNil(m.rows)
	}
	alive := m.rows[:0]
	for i, kv := range m.rows {
		if !m.deleted[i] {
			alive = append(alive, kv)
		}
	}
	// O que sobrou no fim do arranjo são valores apagados — possivelmente um
	// token. Zerá-los evita que continuem ao alcance de quem esticar a fatia.
	clear(m.rows[len(alive):])
	return alive
}

// stringOr devolve o texto apontado por p, ou fallback quando p é nil — o campo
// que não veio no pedido.
func stringOr(p *string, fallback string) string {
	if p == nil {
		return fallback
	}
	return *p
}

// MergeResult é o resultado de uma mesclagem de variáveis.
type MergeResult struct {
	// Name é o da coleção ou do ambiente (ou "Globais"), para quem chamou
	// poder dizer onde mexeu sem ter de ir buscar o dono depois.
	Name      string
	Variables []KeyValue
	Report    MergeReport
}
