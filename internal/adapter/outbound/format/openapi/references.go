package openapi

import (
	"net/url"
	"strconv"
	"strings"
)

// maxRefHops limita uma corrente de $ref que aponta para outro $ref. Documento
// real não passa de dois ou três; o teto corta o ciclo `A → B → A` sem
// precisar de um conjunto de visitados em cada chamada.
const maxRefHops = 16

// resolve segue um $ref interno até o valor que ele aponta. Referência a
// outro arquivo não é buscada: o importador recebe um arquivo só, e buscar
// endereços citados por um arquivo de fora seria abrir a porta para ele ler o
// disco ou a rede de quem importa.
func (c *conversion) resolve(ref string) (any, bool) {
	if !strings.HasPrefix(ref, "#") {
		c.externalRefs[ref] = true
		return nil, false
	}
	pointer := strings.TrimPrefix(ref, "#")
	if pointer == "" {
		return c.root, true
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil, false // âncora por nome ($anchor do 3.1): não suportada
	}
	cur := any(c.root)
	for _, part := range strings.Split(pointer[1:], "/") {
		// Um $ref é um fragmento de URI: `#/paths/~1casos~1%7Bid%7D` aponta
		// para "/casos/{id}". Primeiro desfaz o escape de URI, depois o do
		// ponteiro JSON (RFC 6901: ~1 é "/", ~0 é "~", nesta ordem).
		if p, err := url.PathUnescape(part); err == nil {
			part = p
		}
		part = strings.ReplaceAll(part, "~1", "/")
		part = strings.ReplaceAll(part, "~0", "~")
		switch v := cur.(type) {
		case *orderedObject:
			next, ok := v.values[part]
			if !ok {
				return nil, false
			}
			cur = next
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(v) {
				return nil, false
			}
			cur = v[i]
		default:
			return nil, false
		}
	}
	return cur, true
}

// follow devolve o objeto que um valor descreve, seguindo os $ref. Nil quando
// o valor não é objeto ou a referência não leva a lugar nenhum.
func (c *conversion) follow(v any) *orderedObject {
	o := asObject(v)
	for range maxRefHops {
		ref := o.text("$ref")
		if o == nil || ref == "" {
			return o
		}
		target, ok := c.resolve(ref)
		if !ok {
			return nil
		}
		o = asObject(target)
	}
	return nil
}
