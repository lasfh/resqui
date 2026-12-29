package engine

import (
	"maps"
	"slices"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/variable"
)

// Nomes dos escopos usados em Mutation.Scope e domscript.VariableRef.Scope.
const (
	ScopeGlobals     = "globals"
	ScopeCollection  = "collection"
	ScopeEnvironment = "environment"
	ScopeData        = "data"
	ScopeLocal       = "local"
)

// Scopes mantém os cinco escopos de variável tipados (usando script.Scopes para
// evitar conversões com o sandbox). Não é seguro para uso concorrente.
type Scopes struct {
	s              script.Scopes
	hasEnvironment bool
	hasCollection  bool
	globalsHidden  bool
}

// NewScopes inicializa os escopos com as variáveis habilitadas e nomeadas de c,
// além de data (iteração) e locals (capturas de fluxo/valores iniciais).
func NewScopes(c Context, data map[string]any, locals map[string]string) *Scopes {
	s := &Scopes{hasEnvironment: c.Environment != nil, hasCollection: c.Collection != nil}
	s.s.Globals = fromKeyValues(c.Globals)
	if c.Collection != nil {
		s.s.Collection = fromKeyValues(c.Collection.Variables)
	}
	if c.Environment != nil {
		s.s.Environment = fromKeyValues(c.Environment.Variables)
		s.s.EnvironmentName = c.Environment.Name
	}
	s.SetData(data)
	s.SetLocals(locals)
	return s
}

func fromKeyValues(kvs []shared.KeyValue) []script.Variable {
	out := make([]script.Variable, 0, len(kvs))
	for _, kv := range kvs {
		if kv.Enabled && kv.Key != "" {
			out = append(out, script.Variable{Key: kv.Key, Value: kv.Value})
		}
	}
	return out
}

// SetData substitui a linha de dados da iteração em ordem alfabética determinística.
func (s *Scopes) SetData(row map[string]any) {
	s.s.Data = make([]script.Variable, 0, len(row))
	for _, k := range slices.Sorted(maps.Keys(row)) {
		if k != "" {
			s.s.Data = append(s.s.Data, script.Variable{Key: k, Value: row[k]})
		}
	}
}

// SetLocals sobrepõe variáveis no escopo local (capturas de fluxo/valores iniciais).
func (s *Scopes) SetLocals(locals map[string]string) {
	var ms []script.Mutation
	for _, k := range slices.Sorted(maps.Keys(locals)) {
		if k != "" {
			ms = append(ms, script.Mutation{Op: script.MutationSet, Key: k, Value: locals[k], Text: locals[k]})
		}
	}
	s.s.Local = applyToScope(s.s.Local, ms)
}

// hideGlobals esvazia as globais e descarta escritas (coleção não confiável via MCP).
func (s *Scopes) hideGlobals() {
	s.globalsHidden = true
	s.s.Globals = nil
}

// Apply aplica mutações vindas do sandbox segundo a semântica de VariableScope.
func (s *Scopes) Apply(m script.Mutations) {
	if !s.globalsHidden {
		s.s.Globals = applyToScope(s.s.Globals, m.Globals)
	}
	s.s.Collection = applyToScope(s.s.Collection, m.Collection)
	s.s.Environment = applyToScope(s.s.Environment, m.Environment)
	s.s.Local = applyToScope(s.s.Local, m.Local)
}

// applyToScope espelha a regra de internal/adapter/outbound/script entre requisições.
func applyToScope(list []script.Variable, ms []script.Mutation) []script.Variable {
	for _, m := range ms {
		if m.Key == "" {
			continue
		}
		switch m.Op {
		case script.MutationSet:
			found := false
			for i := len(list) - 1; i >= 0; i-- {
				if list[i].Key == m.Key && !list[i].Disabled {
					list[i].Value = m.Value
					found = true
					break
				}
			}
			if !found {
				list = append(list, script.Variable{Key: m.Key, Value: m.Value})
			}
		case script.MutationUnset:
			list = slices.DeleteFunc(list, func(v script.Variable) bool { return v.Key == m.Key && !v.Disabled })
		}
	}
	return list
}

// precedence ordena local > dados > ambiente > coleção > globais.
func (s *Scopes) precedence() [5][]script.Variable {
	return [5][]script.Variable{s.s.Local, s.s.Data, s.s.Environment, s.s.Collection, s.s.Globals}
}

// Lookup resolve {{variáveis}} pelo escopo mais forte. Um valor nil bloqueia a
// queda para escopos inferiores (por isso não usa mapa achatado).
func (s *Scopes) Lookup() variable.Lookup {
	return func(name string) (string, bool) {
		for _, scope := range s.precedence() {
			if v, ok := lastEnabled(scope, name); ok {
				if v.Value == nil {
					return "", false
				}
				return variable.Stringify(v.Value), true
			}
		}
		return "", false
	}
}

// lastEnabled escolhe a última variável habilitada em caso de duplicata.
func lastEnabled(list []script.Variable, name string) (script.Variable, bool) {
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Key == name && !list[i].Disabled {
			return list[i], true
		}
	}
	return script.Variable{}, false
}

// Get devolve o valor efetivo da variável já convertido para texto.
func (s *Scopes) Get(name string) (string, bool) {
	return s.Lookup()(name)
}

// Flatten achata os escopos em httpclient.Vars mantendo a semântica de nil
// (apaga a chave para não cair em escopos inferiores). Usado por chamadores como cURL.
func (s *Scopes) Flatten() httpclient.Vars {
	out := httpclient.Vars{}
	scopes := s.precedence()
	for i := len(scopes) - 1; i >= 0; i-- {
		for _, v := range scopes[i] {
			if v.Key == "" || v.Disabled {
				continue
			}
			if v.Value == nil {
				delete(out, v.Key)
				continue
			}
			out[v.Key] = variable.Stringify(v.Value)
		}
	}
	return out
}

func (s *Scopes) toScript() script.Scopes {
	c := s.s
	c.Globals = slices.Clone(c.Globals)
	c.Collection = slices.Clone(c.Collection)
	c.Environment = slices.Clone(c.Environment)
	c.Data = slices.Clone(c.Data)
	c.Local = slices.Clone(c.Local)
	return c
}
