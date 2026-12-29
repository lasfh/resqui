// Package httpclient resolve variáveis e executa requisições HTTP.
package httpclient

import (
	"strings"

	domcol "github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/variable"
)

// Vars é um conjunto resolvido de variáveis: um nome, um valor. A precedência
// entre escopos já foi decidida por quem o montou.
type Vars map[string]string

// BuildVars mescla variáveis da coleção e do ambiente; o ambiente tem precedência,
// que é a expectativa usual: o ambiente selecionado sobrescreve o padrão da coleção.
// Entre duas linhas ligadas de mesmo nome num mesmo escopo vale a última, como
// no Postman — é o que a sobrescrita no mapa já faz.
func BuildVars(collection []shared.KeyValue, env []shared.KeyValue) Vars {
	v := Vars{}
	for _, kv := range collection {
		if kv.Enabled && kv.Key != "" {
			v[kv.Key] = kv.Value
		}
	}
	for _, kv := range env {
		if kv.Enabled && kv.Key != "" {
			v[kv.Key] = kv.Value
		}
	}
	return v
}

// lookup expõe o mapa no formato que internal/domain/variable consulta.
func (v Vars) lookup(name string) (string, bool) {
	val, ok := v[name]
	return val, ok
}

// Expand substitui {{nome}} pelo valor correspondente, pelo algoritmo do
// Postman que mora em internal/domain/variable: um valor que cita outra variável é
// resolvido também (até 19 passadas), e {{$guid}}, {{$randomInt}} e as outras
// dinâmicas geram um valor novo a cada ocorrência quando nenhuma variável de
// mesmo nome existe.
//
// Placeholders sem valor conhecido são mantidos literalmente, para que o
// usuário veja no painel de request enviado o que ficou por definir.
//
// Cada chamada é uma resolução independente: quem precisa de várias partes
// de UMA requisição coerentes entre si usa a Spec, que resolve tudo com um só
// gerador de dinâmicas.
func (v Vars) Expand(s string) string {
	return v.expander().expand(s)
}

// ExpandFields resolve os campos de um corpo de formulário, descartando os
// desligados e os sem nome. O arquivo de um campo não passa por expansão: ele
// é uma referência, não texto.
func (v Vars) ExpandFields(fields []domcol.BodyField) []domcol.BodyField {
	return v.expander().expandFields(fields)
}

// ExpandKV devolve uma cópia dos pares habilitados com chave e valor resolvidos.
func (v Vars) ExpandKV(kvs []shared.KeyValue) []shared.KeyValue {
	return v.expander().expandKV(kvs)
}

// ExpandAuth resolve as variáveis dentro de uma configuração de autenticação:
// os campos de sempre e todos os valores de Params, porque qualquer
// parâmetro de assinatura pode vir de uma variável de ambiente.
func (v Vars) ExpandAuth(a domcol.Auth) domcol.Auth {
	return v.expander().expandAuth(a)
}

// Missing devolve os nomes de variáveis usados nas partes que não têm valor
// definido. Os nomes vêm sem os espaços das pontas (é como variable.References os
// dá), e uma dinâmica conhecida ({{$guid}}) não falta: ela sempre tem valor.
func (v Vars) Missing(parts ...string) []string {
	e := v.expander()
	seen := map[string]bool{}
	out := []string{}
	for _, s := range parts {
		for _, name := range variable.References(s) {
			if seen[name] {
				continue
			}
			seen[name] = true
			if _, ok := e.lookup(name); !ok {
				out = append(out, name)
			}
		}
	}
	return out
}

// expander do mapa, com o gerador padrão de dinâmicas.
func (v Vars) expander() expander {
	return newExpander(v.lookup, nil)
}

// expander resolve as variáveis de UMA requisição. Existe para que o Lookup
// com as dinâmicas seja montado uma vez só por execução, e não a cada campo:
// é a mesma consulta para a URL, os headers, o corpo e a autenticação.
type expander struct {
	lookup variable.Lookup
}

// newExpander embrulha lookup com as dinâmicas do gerador g (nulo usa o
// padrão). As dinâmicas ficam por último: uma variável do usuário chamada
// $guid vence a dinâmica de mesmo nome.
func newExpander(lookup variable.Lookup, g *variable.Generator) expander {
	return expander{lookup: variable.WithDynamic(lookup, g)}
}

// specExpander escolhe a fonte de variáveis da Spec: o Lookup, quando quem
// chama precisa de uma regra que um mapa não expressa, senão o mapa Vars.
func specExpander(spec Spec) expander {
	lookup := spec.Lookup
	if lookup == nil {
		lookup = spec.Vars.lookup
	}
	return newExpander(lookup, spec.Dynamic)
}

func (e expander) expand(s string) string {
	return variable.Expand(s, e.lookup)
}

func (e expander) expandKV(kvs []shared.KeyValue) []shared.KeyValue {
	out := make([]shared.KeyValue, 0, len(kvs))
	for _, kv := range kvs {
		if !kv.Enabled || isBlankKey(kv.Key) {
			continue
		}
		out = append(out, shared.KeyValue{
			Key:     e.expand(kv.Key),
			Value:   e.expand(kv.Value),
			Enabled: true,
		})
	}
	return out
}

func (e expander) expandFields(fields []domcol.BodyField) []domcol.BodyField {
	out := make([]domcol.BodyField, 0, len(fields))
	for _, f := range fields {
		if !f.Enabled || isBlankKey(f.Key) {
			continue
		}
		out = append(out, domcol.BodyField{
			Key:         e.expand(f.Key),
			Type:        f.Type,
			Value:       e.expand(f.Value),
			FileID:      f.FileID,
			ContentType: e.expand(f.ContentType),
			Enabled:     true,
		})
	}
	return out
}

func (e expander) expandAuth(a domcol.Auth) domcol.Auth {
	a.Token = e.expand(a.Token)
	a.Username = e.expand(a.Username)
	a.Password = e.expand(a.Password)
	a.Key = e.expand(a.Key)
	a.APIValue = e.expand(a.APIValue)
	if len(a.Params) > 0 {
		// Um mapa novo, e não escrita no de a: a cópia de um Auth aponta para o
		// mesmo mapa da requisição salva, e resolvê-lo ali gravaria o valor de
		// uma variável — talvez um token — de volta na requisição.
		params := make(map[string]string, len(a.Params))
		for k, val := range a.Params {
			params[k] = e.expand(val)
		}
		a.Params = params
	}
	return a
}

// isBlankKey diz se a chave de uma linha está em branco. Linha sem nome não vai
// para a rede: um header ou campo sem nome não existe.
func isBlankKey(key string) bool { return strings.TrimSpace(key) == "" }
