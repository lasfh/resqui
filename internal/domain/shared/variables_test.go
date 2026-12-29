package shared

import (
	"encoding/json"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// patch é o patch que define o valor de uma variável.
func patch(key, value string) VariablePatch { return VariablePatch{Key: key, Value: value} }

// A mesclagem mexe só nas chaves nomeadas e diz, no relato, o que criou,
// preencheu, sobrescreveu e deixou como estava; a variável que ninguém nomeou
// fica onde estava, e a nova entra no fim, ligada.
func TestMergeVariablesOnlyTouchesNamedKeys(t *testing.T) {
	current := []KeyValue{
		{Key: "baseUrl", Value: "", Enabled: true},
		{Key: "token", Value: "antigo", Enabled: true},
		{Key: "intocada", Value: "fica", Enabled: false},
	}
	list, report := MergeVariables(current, []VariablePatch{
		patch("baseUrl", "https://staging.exemplo.com"),
		patch("token", "novo"),
		patch("pagina", "1"),
		patch("intocada", "fica"),
	})

	cases := map[string][]string{
		"criadas": report.Created, "preenchidas": report.Filled,
		"sobrescritas": report.Overwritten, "inalteradas": report.Unchanged,
	}
	want := map[string]string{
		"criadas": "pagina", "preenchidas": "baseUrl",
		"sobrescritas": "token", "inalteradas": "intocada",
	}
	for name, got := range cases {
		if strings.Join(got, ",") != want[name] {
			t.Errorf("%s = %v, queria %q", name, got, want[name])
		}
	}

	// A variável que ninguém nomeou fica onde estava, com o valor e o estado
	// que tinha — inclusive desligada.
	if len(list) != 4 || list[2].Key != "intocada" || list[2].Value != "fica" || list[2].Enabled {
		t.Errorf("a não nomeada devia ficar intacta: %+v", list)
	}
	// E a nova entra no fim, ligada, sem embaralhar quem já estava lá.
	if list[3].Key != "pagina" || !list[3].Enabled {
		t.Errorf("a nova devia entrar no fim e ligada: %+v", list[3])
	}
}

// Em duplicatas, a substituição, o sandbox e o engine leem a última linha ligada.
func TestMergeVariablesPrefersLastEnabled(t *testing.T) {
	enabled := func(key, value string) KeyValue { return KeyValue{Key: key, Value: value, Enabled: true} }
	disabled := func(key, value string) KeyValue { return KeyValue{Key: key, Value: value} }
	cases := []struct {
		name    string
		current []KeyValue
		want    []KeyValue
	}{
		{
			"a desligada depois da ligada fica como estava",
			[]KeyValue{enabled("token", "velho"), disabled("token", "guardado")},
			[]KeyValue{enabled("token", "novo"), disabled("token", "guardado")},
		},
		{
			"entre duas ligadas, a última",
			[]KeyValue{enabled("token", "a"), enabled("token", "b"), disabled("token", "guardado")},
			[]KeyValue{enabled("token", "a"), enabled("token", "novo"), disabled("token", "guardado")},
		},
		{
			// Sem ligada, a última desligada recebe o valor e continua
			// desligada: ligar é decisão de quem manda Enabled.
			"sem ligada, a última desligada",
			[]KeyValue{disabled("token", "a"), disabled("token", "b")},
			[]KeyValue{disabled("token", "a"), disabled("token", "novo")},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			list, _ := MergeVariables(c.current, []VariablePatch{patch("token", "novo")})
			if !slices.Equal(list, c.want) {
				t.Errorf("lista = %+v\nqueria %+v", list, c.want)
			}
		})
	}

	// A marca da última ligada não pode sobreviver a uma mudança de estado:
	// desligada a ligada, o pedido seguinte cai na última linha.
	no := false
	list, _ := MergeVariables(
		[]KeyValue{enabled("token", "a"), disabled("token", "b")},
		[]VariablePatch{{Key: "token", Value: "x", Enabled: &no}, patch("token", "y")},
	)
	if want := []KeyValue{disabled("token", "x"), disabled("token", "y")}; !slices.Equal(list, want) {
		t.Errorf("depois de desligar: %+v, queria %+v", list, want)
	}
}

// TestVarMergerCachesLastEnabledLookup é o par de TestVarMergerLinearPerOperation
// para definir: com a ligada no começo e milhares de desligadas depois, só a
// primeira busca atravessa a lista.
func TestVarMergerCachesLastEnabledLookup(t *testing.T) {
	const rows, rounds = 30_000, 20_000
	m := newVarMerger(manyDisabled(rows))
	for round := range rounds {
		i, exists := m.target("token")
		if !exists || i != 0 {
			t.Fatalf("volta %d: alvo = %d, queria a ligada do começo", round, i)
		}
	}
	if m.visited > rows+1 {
		t.Errorf("a busca passou por %d posições; o teto é uma travessia (%d)", m.visited, rows+1)
	}
}

// Sem enabled nem description no patch, os dois ficam como estavam; informados,
// valem.
func TestMergeVariablesPreservesMissingFields(t *testing.T) {
	disabled, description := false, "o servidor a atender"
	current := []KeyValue{{Key: "baseUrl", Value: "a", Description: "documentada", Enabled: true}}

	// Sem enabled nem description no patch, os dois ficam como estavam: quem
	// só quer trocar o valor não deve apagar o resto sem perceber.
	list, _ := MergeVariables(current, []VariablePatch{patch("baseUrl", "b")})
	if !list[0].Enabled || list[0].Description != "documentada" {
		t.Errorf("os campos ausentes deviam ficar intactos: %+v", list[0])
	}

	// Informados, valem.
	list, _ = MergeVariables(current, []VariablePatch{
		{Key: "baseUrl", Value: "b", Enabled: &disabled, Description: &description},
	})
	if list[0].Enabled || list[0].Description != description {
		t.Errorf("os campos informados deviam valer: %+v", list[0])
	}
}

// A marca de segredo segue a regra de Enabled e Description: ausente não
// mexe — o token marcado que um script renova continua mascarado —, informada
// vale, e a variável nova nasce com a marca que veio.
func TestMergeVariablesSecretFlag(t *testing.T) {
	yes, no := true, false
	current := []KeyValue{{Key: "token", Value: "velho", Enabled: true, Secret: true}}

	list, _ := MergeVariables(current, []VariablePatch{patch("token", "novo")})
	if !list[0].Secret || list[0].Value != "novo" {
		t.Errorf("sem secret no pedido a marca deveria ficar: %+v", list[0])
	}
	list, _ = MergeVariables(current, []VariablePatch{{Key: "token", Value: "novo", Secret: &no}})
	if list[0].Secret {
		t.Error("secret: false deveria tirar a marca")
	}
	list, _ = MergeVariables(nil, []VariablePatch{
		{Key: "chave", Value: "x", Secret: &yes}, {Key: "aberta", Value: "y"},
	})
	if !list[0].Secret || list[1].Secret {
		t.Errorf("a variável nova deveria nascer com a marca informada: %+v", list)
	}
	// Remove ignora a marca, como ignora o resto.
	list, _ = MergeVariables(current, []VariablePatch{{Key: "token", Secret: &no, Remove: true}})
	if len(list) != 0 {
		t.Errorf("remove deveria apagar: %+v", list)
	}
}

// O patch sem chave é ignorado: não entra na lista nem no relato.
func TestMergeVariablesIgnoresEmptyKey(t *testing.T) {
	list, report := MergeVariables(nil, []VariablePatch{patch("", "valor"), patch("ok", "1")})
	if len(list) != 1 || list[0].Key != "ok" {
		t.Errorf("a chave sem nome não devia entrar: %+v", list)
	}
	if strings.Join(report.Created, ",") != "ok" {
		t.Errorf("o relato devia contar só a válida: %+v", report)
	}
}

// A mesclagem trabalha numa cópia: a lista de quem chamou não muda.
func TestMergeVariablesDoesNotMutateInput(t *testing.T) {
	current := []KeyValue{{Key: "token", Value: "antigo", Enabled: true}}
	if _, _ = MergeVariables(current, []VariablePatch{patch("token", "novo")}); current[0].Value != "antigo" {
		t.Errorf("a lista de entrada devia continuar intacta: %+v", current)
	}
}

// removePatch é o patch que um pm.environment.unset vira.
func removePatch(key string) VariablePatch { return VariablePatch{Key: key, Remove: true} }

// O patch com Remove apaga todas as linhas ligadas da chave e deixa as
// desligadas, como o unset do Postman; ignora os outros campos do patch,
// convive com definir a mesma chave no mesmo pedido, e apagar o que não existe
// não é erro — o relato diz que nada mudou.
func TestMergeVariablesRemove(t *testing.T) {
	enabled := func(key, value string) KeyValue { return KeyValue{Key: key, Value: value, Enabled: true} }
	disabled := func(key, value string) KeyValue { return KeyValue{Key: key, Value: value} }
	yes, description := true, "ignorada"

	cases := []struct {
		name    string
		current []KeyValue
		patches []VariablePatch
		want    []KeyValue
		report  MergeReport
	}{
		{
			"apaga a chave e deixa as outras onde estavam",
			[]KeyValue{enabled("a", "1"), enabled("token", "abc"), enabled("z", "9")},
			[]VariablePatch{removePatch("token")},
			[]KeyValue{enabled("a", "1"), enabled("z", "9")},
			MergeReport{Removed: []string{"token"}},
		},
		{
			// Não há erro a devolver: quem pediu queria a chave fora, e ela
			// está fora. O relato diz que nada mudou.
			"chave que não existe",
			[]KeyValue{enabled("a", "1")},
			[]VariablePatch{removePatch("token")},
			[]KeyValue{enabled("a", "1")},
			MergeReport{Unchanged: []string{"token"}},
		},
		{
			// Sobrando uma ligada, a chave continuaria resolvendo — com o
			// valor de uma linha que ninguém estava olhando.
			"apaga todas as duplicatas ligadas",
			[]KeyValue{enabled("token", "velho"), enabled("a", "1"), enabled("token", "novo")},
			[]VariablePatch{removePatch("token")},
			[]KeyValue{enabled("a", "1")},
			MergeReport{Removed: []string{"token"}},
		},
		{
			// É o que o unset do Postman faz, e o que protege o valor que
			// alguém desligou para guardar: o script não o enxerga.
			"a desligada fica",
			[]KeyValue{disabled("token", "guardado"), enabled("a", "1")},
			[]VariablePatch{removePatch("token")},
			[]KeyValue{disabled("token", "guardado"), enabled("a", "1")},
			MergeReport{Unchanged: []string{"token"}},
		},
		{
			"entre duplicatas, sai a ligada e fica a desligada",
			[]KeyValue{enabled("token", "em uso"), disabled("token", "guardado"), enabled("token", "outro")},
			[]VariablePatch{removePatch("token")},
			[]KeyValue{disabled("token", "guardado")},
			MergeReport{Removed: []string{"token"}},
		},
		{
			"value, enabled e description do patch são ignorados",
			[]KeyValue{enabled("token", "abc")},
			[]VariablePatch{{Key: "token", Value: "não é para gravar", Enabled: &yes, Description: &description, Remove: true}},
			[]KeyValue{},
			MergeReport{Removed: []string{"token"}},
		},
		{
			// A variável nova não herda nada da que foi apagada: nem o lugar
			// na lista, nem a descrição.
			"apagar e definir de novo no mesmo pedido",
			[]KeyValue{{Key: "token", Value: "abc", Description: "da sessão", Enabled: true}, enabled("a", "1")},
			[]VariablePatch{removePatch("token"), patch("token", "xyz")},
			[]KeyValue{enabled("a", "1"), enabled("token", "xyz")},
			MergeReport{Removed: []string{"token"}, Created: []string{"token"}},
		},
		{
			"definir e apagar no mesmo pedido",
			[]KeyValue{enabled("a", "1")},
			[]VariablePatch{patch("temp", "x"), patch("a", "2"), removePatch("temp"), removePatch("a")},
			[]KeyValue{},
			MergeReport{Created: []string{"temp"}, Overwritten: []string{"a"}, Removed: []string{"temp", "a"}},
		},
		{
			// O jeito de apagar por aqui uma variável desligada: ligá-la antes.
			"ligar e apagar no mesmo pedido",
			[]KeyValue{disabled("token", "guardado")},
			[]VariablePatch{{Key: "token", Value: "guardado", Enabled: &yes}, removePatch("token")},
			[]KeyValue{},
			MergeReport{Unchanged: []string{"token"}, Removed: []string{"token"}},
		},
		{
			"depois de apagar a ligada, definir cai na desligada que ficou",
			[]KeyValue{disabled("token", "guardado"), enabled("token", "em uso")},
			[]VariablePatch{removePatch("token"), patch("token", "novo")},
			[]KeyValue{disabled("token", "novo")},
			MergeReport{Removed: []string{"token"}, Overwritten: []string{"token"}},
		},
		{
			"apagar duas vezes: a segunda não acha o que apagar",
			[]KeyValue{enabled("token", "abc")},
			[]VariablePatch{removePatch("token"), removePatch("token")},
			[]KeyValue{},
			MergeReport{Removed: []string{"token"}, Unchanged: []string{"token"}},
		},
		{
			"chave vazia com remove também é ignorada",
			[]KeyValue{enabled("", "linha em branco"), enabled("a", "1")},
			[]VariablePatch{removePatch("")},
			[]KeyValue{enabled("", "linha em branco"), enabled("a", "1")},
			MergeReport{},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := slices.Clone(c.current)
			list, report := MergeVariables(c.current, c.patches)
			if !slices.Equal(list, c.want) {
				t.Errorf("lista = %+v\nqueria %+v", list, c.want)
			}
			if !reflect.DeepEqual(report, c.report) {
				t.Errorf("relato = %+v\nqueria %+v", report, c.report)
			}
			if list == nil {
				t.Error("a lista devolvida nunca devia ser nula")
			}
			if !slices.Equal(c.current, before) {
				t.Errorf("a lista de entrada devia continuar intacta: %+v", c.current)
			}
		})
	}
}

// TestMergeVariablesNeverReturnsNilList cobre o que vai para o banco e
// para a resposta do PATCH: apagada a última variável, ou sem nenhuma desde o
// começo, o JSON tem de ser `[]` — `null` quebra quem percorre a lista.
func TestMergeVariablesNeverReturnsNilList(t *testing.T) {
	cases := []struct {
		name    string
		current []KeyValue
		patches []VariablePatch
	}{
		{"nada de um lado nem do outro", nil, nil},
		{"só chave vazia", nil, []VariablePatch{patch("", "x")}},
		{"apagar numa lista vazia", nil, []VariablePatch{removePatch("token")}},
		{"apagar a única", []KeyValue{{Key: "token", Value: "abc", Enabled: true}}, []VariablePatch{removePatch("token")}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			list, _ := MergeVariables(c.current, c.patches)
			if got := marshalJSON(t, list); got != "[]" {
				t.Errorf("JSON da lista = %s, queria []", got)
			}
		})
	}
}

// O JSON do patch com remove e o do relato com as chaves apagadas; sem nada
// apagado, o relato sai como sempre saiu.
func TestMergeWithRemoveJSON(t *testing.T) {
	roundTrip(t, removePatch("token"), `{"key":"token","value":"","remove":true}`)
	roundTrip(t,
		MergeReport{Created: []string{"a"}, Removed: []string{"token", "antiga"}},
		`{"created":["a"],"removed":["token","antiga"]}`)
	// Sem nada apagado, o relato sai como sempre saiu.
	roundTrip(t, MergeReport{Unchanged: []string{"a"}}, `{"unchanged":["a"]}`)
}

// referenceMerge faz o mesmo que MergeVariables do jeito mais direto
// possível — percorrendo a lista inteira a cada pedido. É lenta e óbvia de
// propósito: serve de gabarito para a versão que guarda índices.
func referenceMerge(current []KeyValue, patches []VariablePatch) ([]KeyValue, MergeReport) {
	list := append([]KeyValue{}, current...)
	var report MergeReport
	for _, p := range patches {
		if p.Key == "" {
			continue
		}
		if p.Remove {
			before := len(list)
			list = slices.DeleteFunc(list, func(kv KeyValue) bool { return kv.Key == p.Key && kv.Enabled })
			if len(list) < before {
				report.Removed = append(report.Removed, p.Key)
			} else {
				report.Unchanged = append(report.Unchanged, p.Key)
			}
			continue
		}
		// A última ligada da chave; sem ligada, a última de todas.
		last, enabledIdx := -1, -1
		for i, kv := range list {
			if kv.Key == p.Key {
				last = i
				if kv.Enabled {
					enabledIdx = i
				}
			}
		}
		if enabledIdx >= 0 {
			last = enabledIdx
		}
		if last < 0 {
			list = append(list, KeyValue{
				Key: p.Key, Value: p.Value, Enabled: p.Enabled == nil || *p.Enabled,
				Description: stringOr(p.Description, ""), Secret: p.Secret != nil && *p.Secret,
			})
			report.Created = append(report.Created, p.Key)
			continue
		}
		prev := list[last].Value
		list[last].Value = p.Value
		if p.Enabled != nil {
			list[last].Enabled = *p.Enabled
		}
		if p.Description != nil {
			list[last].Description = *p.Description
		}
		if p.Secret != nil {
			list[last].Secret = *p.Secret
		}
		switch {
		case prev == p.Value:
			report.Unchanged = append(report.Unchanged, p.Key)
		case prev == "":
			report.Filled = append(report.Filled, p.Key)
		default:
			report.Overwritten = append(report.Overwritten, p.Key)
		}
	}
	return list, report
}

// TestMergeVariablesMatchesReference joga pedidos sorteados nas duas
// versões e exige o mesmo resultado. Poucas chaves e listas curtas de
// propósito: é assim que duplicatas, linhas desligadas e a mesma chave várias
// vezes no pedido — os casos em que os índices poderiam se perder — aparecem o
// tempo todo. A semente é fixa: uma falha se repete igual na próxima rodada.
func TestMergeVariablesMatchesReference(t *testing.T) {
	rng := rand.New(rand.NewPCG(2026, 12))
	keys := []string{"a", "b", "c", ""}
	values := []string{"", "1", "2"}
	yes, no, description := true, false, "descrita"

	for round := range 5000 {
		current := make([]KeyValue, rng.IntN(9))
		for i := range current {
			current[i] = KeyValue{
				Key: keys[rng.IntN(len(keys))], Value: values[rng.IntN(len(values))],
				Enabled: rng.IntN(3) > 0,
			}
		}
		patches := make([]VariablePatch, rng.IntN(12))
		for i := range patches {
			p := VariablePatch{Key: keys[rng.IntN(len(keys))], Value: values[rng.IntN(len(values))]}
			switch rng.IntN(4) {
			case 0:
				p.Enabled = &yes
			case 1:
				p.Enabled = &no
			}
			if rng.IntN(4) == 0 {
				p.Description = &description
			}
			switch rng.IntN(4) {
			case 0:
				p.Secret = &yes
			case 1:
				p.Secret = &no
			}
			p.Remove = rng.IntN(3) == 0
			patches[i] = p
		}

		input := slices.Clone(current)
		list, report := MergeVariables(current, patches)
		wantList, wantReport := referenceMerge(input, patches)
		if !slices.Equal(list, wantList) || !reflect.DeepEqual(report, wantReport) {
			t.Fatalf("rodada %d: resultado diferente da referência\n atuais %+v\n  novas %s\n  lista %+v\n queria %+v\n relato %+v\n queria %+v",
				round, input, marshalJSON(t, patches), list, wantList, report, wantReport)
		}
		if !slices.Equal(current, input) {
			t.Fatalf("rodada %d: a lista de entrada foi alterada", round)
		}
	}
}

// manyDisabled monta a lista em que a busca do remove poderia degenerar:
// uma linha ligada no começo e, depois dela, milhares de linhas desligadas
// com a mesma chave.
func manyDisabled(rows int) []KeyValue {
	current := make([]KeyValue, 0, rows+1)
	current = append(current, KeyValue{Key: "token", Value: "primeira", Enabled: true})
	for range rows {
		current = append(current, KeyValue{Key: "token", Value: "guardado"})
	}
	return current
}

// TestMergeVariablesWithManyDisabledRows confere o resultado no caso
// extremo: a mesma chave ligada e apagada milhares de vezes no mesmo pedido,
// no meio de milhares de linhas desligadas que têm de continuar onde estão.
func TestMergeVariablesWithManyDisabledRows(t *testing.T) {
	const rows, rounds = 30_000, 20_000
	yes := true

	patches := make([]VariablePatch, 0, 2*rounds+1)
	for range rounds {
		patches = append(patches, removePatch("token"), VariablePatch{Key: "token", Value: "em uso", Enabled: &yes})
	}
	patches = append(patches, removePatch("token"))

	list, report := MergeVariables(manyDisabled(rows), patches)

	// A cada volta sai uma ligada: a primeira da lista na volta inicial, e
	// depois a última desligada, que o definir tinha acabado de ligar.
	if want := rows - rounds; len(list) != want {
		t.Fatalf("sobraram %d linhas, queria %d", len(list), want)
	}
	for _, kv := range list {
		if kv.Enabled || kv.Value != "guardado" {
			t.Fatalf("só deviam sobrar as desligadas em que ninguém mexeu: %+v", kv)
		}
	}
	if len(report.Removed) != rounds+1 || len(report.Unchanged) != 0 {
		t.Errorf("o relato conta %d remoções e %d sem efeito, queria %d e 0",
			len(report.Removed), len(report.Unchanged), rounds+1)
	}
}

// TestVarMergerLinearPerOperation fixa o motivo de a mesclagem guardar
// índices. Ela roda dentro da transação de escrita do banco, com um pedido que
// vem de fora; se cada remoção atravessasse as linhas desligadas da chave, o
// trabalho seria o tamanho da lista vezes o do pedido. Em vez de cronometrar —
// o que dependeria da máquina —, o teste conta por quantas posições a busca
// passou.
func TestVarMergerLinearPerOperation(t *testing.T) {
	const rows, rounds = 30_000, 20_000
	current := manyDisabled(rows)

	m := newVarMerger(current)
	for round := range rounds {
		if !m.remove("token") {
			t.Fatalf("volta %d: havia uma linha ligada a apagar", round)
		}
		i, exists := m.target("token")
		if !exists {
			t.Fatalf("volta %d: deviam restar linhas desligadas", round)
		}
		m.setEnabled(i, true)
	}

	// A primeira busca atravessa a lista inteira atrás da única linha ligada,
	// que está no começo. Daí em diante a ligada é sempre a última, e cada
	// busca a encontra no primeiro passo.
	if limit := len(current) + rounds; m.visited > limit {
		t.Errorf("apagar passou por %d posições; com a lista de %d linhas e %d remoções o teto é %d",
			m.visited, len(current), rounds, limit)
	}
	// A última volta deixou uma linha ligada: tirá-la custa um passo. Depois
	// disso não há o que apagar, e descobrir isso não custa nenhum.
	before := m.visited
	if !m.remove("token") {
		t.Fatal("a linha ligada na última volta devia ser apagada")
	}
	if m.remove("token") {
		t.Error("não restava linha ligada, e apagar disse que apagou")
	}
	if steps := m.visited - before; steps != 1 {
		t.Errorf("as duas últimas remoções passaram por %d posições, queria 1", steps)
	}
}

// TestMergeVariablesZerosRemovedSlots olha além do fim da lista
// devolvida. A compactação reaproveita o arranjo, e sem zerar a sobra o valor
// de uma variável apagada — o token que o script acabou de mandar esquecer —
// continuaria lá, ao alcance de qualquer um que esticasse a fatia.
func TestMergeVariablesZerosRemovedSlots(t *testing.T) {
	current := []KeyValue{
		{Key: "a", Value: "1", Enabled: true},
		{Key: "token", Value: "valor apagado", Enabled: true},
	}
	list, _ := MergeVariables(current, []VariablePatch{removePatch("token")})
	if len(list) != 1 {
		t.Fatalf("devia sobrar uma variável: %d", len(list))
	}
	for i, kv := range list[:cap(list)] {
		if i >= len(list) && kv != (KeyValue{}) {
			t.Errorf("a posição %d, depois do fim da lista, ainda guarda a variável %q", i, kv.Key)
		}
	}
}

func marshalJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("codificar: %v", err)
	}
	return string(b)
}

func decodeStrict(t *testing.T, raw string, dst any) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		t.Fatalf("decodificar %s: %v", raw, err)
	}
}

func roundTrip[T any](t *testing.T, value T, want string) {
	t.Helper()
	if got := marshalJSON(t, value); got != want {
		t.Errorf("JSON = %s\nqueria %s", got, want)
	}
	var decoded T
	decodeStrict(t, want, &decoded)
	if !reflect.DeepEqual(decoded, value) {
		t.Errorf("voltou %+v\nqueria %+v", decoded, value)
	}
}
