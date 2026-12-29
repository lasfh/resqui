package mcp

import (
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/redact"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// A política de segredo do servidor MCP.
//
// O Resqui existe para guardar tokens e senhas e usá-los por você. Se o agente
// pudesse lê-los, a vantagem de mandar executar uma requisição salva — em vez
// de montar um curl — desapareceria: a credencial cairia no contexto do modelo,
// e de lá vai para o provedor, para os logs e para o resto da conversa.
//
// Daí a regra: o agente vê a *forma* do que existe, e não os valores. Um valor
// escrito como {{variável}} volta como está, porque a referência não revela
// nada e é o que ele precisa para entender a requisição. Qualquer outro valor
// de um campo sensível volta oculto.
//
// São três defesas, uma por cima da outra:
//
//   - lista de permissão por estrutura: cada visão (view.go) copia só os
//     campos escolhidos, e campo novo no domínio não sai sem alguém decidir;
//   - ocultação por nome: o valor de um header, parâmetro ou campo de nome
//     sensível vira •••, salvo se for só {{referência}};
//   - ocultação por valor (redact.go): depois da execução as variáveis já
//     foram resolvidas, e um script pode escrever o token no nome de um teste.
//     Ali o nome do lugar não denuncia nada, então o MCP procura no texto os
//     valores que sabe serem segredo — os das variáveis secretas e das
//     credenciais em vigor — e os troca por •••.
//
// O corpo enviado não volta de jeito nenhum — em uma requisição de login ele é
// a senha —, nem o console dos scripts, nem o código deles. Quem quiser o envio
// inteiro tem o histórico na interface, que é de quem está na frente da máquina.

// redactedMark ocupa o lugar de um valor que o agente não precisa ver.
const redactedMark = "•••"

// A política mora em internal/domain/redact, comum ao MCP e ao contexto mandado à
// IA; daqui saem só os nomes que o resto do pacote (e as suítes de ataque)
// usam, com a marca do MCP.

// onlyReferences diz se o valor é feito apenas de {{variáveis}} e espaços.
func onlyReferences(v string) bool { return redact.OnlyReferences(v) }

// sensitiveName diz se um header, parâmetro ou campo pede discrição.
func sensitiveName(name string) bool { return redact.SensitiveName(name) }

// redactValue devolve o valor como está quando ele não passa de referência a
// variável, e o esconde em qualquer outro caso.
func redactValue(v string) string { return redact.Value(v, redactedMark) }

// pair é uma linha de header, query, cookie ou campo de formulário, já sem o
// valor que não deve sair daqui.
type pair struct {
	Key     string `json:"key"`
	Value   string `json:"value,omitempty"`
	Enabled bool   `json:"enabled"`
}

// toPairs converte uma lista do domínio ocultando o que for sensível pelo nome.
// Um valor não sensível volta inteiro: a URL base ou um Accept são justamente
// o que o agente precisa ler para entender a requisição. Uma variável marcada
// como secreta também volta oculta, seja qual for o nome dela.
func toPairs(kvs []shared.KeyValue) []pair {
	out := make([]pair, 0, len(kvs))
	for _, kv := range kvs {
		val := kv.Value
		if kv.Secret || sensitiveName(kv.Key) {
			val = redactValue(val)
		}
		out = append(out, pair{Key: kv.Key, Value: val, Enabled: kv.Enabled})
	}
	return out
}

// redactWrittenBody esconde, num corpo como foi salvo, o valor dos pares de
// chave sensível (redact.WrittenBody): `{"senha": "•••"}`.
func redactWrittenBody(text string) string { return redact.WrittenBody(text, redactedMark) }

// redactHeaders limpa os headers de um envio ou de uma resposta. Aqui as
// variáveis já foram resolvidas, então só o nome do header pode denunciar o
// segredo — e um Set-Cookie é uma credencial tanto quanto um Authorization.
// Os que passam pelo nome ainda passam pela ocultação por valor de quem chama.
func redactHeaders(h map[string][]string) map[string][]string {
	out := make(map[string][]string, len(h))
	for name, vals := range h {
		if sensitiveName(name) {
			out[name] = []string{redactedMark}
			continue
		}
		out[name] = vals
	}
	return out
}

// redactURL esconde o que numa URL costuma ser credencial (redact.URL): os
// parâmetros de nome sensível da query e do fragmento, o usuário e a senha
// antes do host e o que no caminho tem cara de credencial.
func redactURL(raw string) string { return redact.URL(raw, redactedMark) }

// truncate corta o texto no limite, dizendo se cortou. Um download de alguns
// megabytes não pode entrar inteiro na janela de contexto do agente.
func truncate(text string, limit int) (string, bool) {
	return truncateIn(i18n.PtBR, text, limit)
}

// truncateIn é truncate com o aviso do corte no idioma l, o do servidor: o
// aviso é texto que o agente lê junto da saída.
func truncateIn(l i18n.Locale, text string, limit int) (string, bool) {
	if limit <= 0 || len(text) <= limit {
		return text, false
	}
	// O corte respeita os limites das runes: metade de um caractere UTF-8 vira
	// lixo na tela de quem lê.
	cut := limit
	for cut > 0 && !utf8Start(text[cut]) {
		cut--
	}
	if l == "" {
		l = i18n.PtBR
	}
	return text[:cut] + i18n.T(l, "\n… (truncado: %d de %d bytes)", cut, len(text)), true
}

// utf8Start diz se o byte começa uma rune.
func utf8Start(b byte) bool { return b&0xC0 != 0x80 }
