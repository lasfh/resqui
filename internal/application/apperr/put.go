package apperr

import (
	"reflect"
	"slices"
	"strings"

	"github.com/lasfh/resqui/internal/application/dto"
)

// PresentFields é um alias para dto.PresentFields para que os serviços de
// aplicação referenciem o mapa de campos presentes em atualizações parciais via apperr ou dto.
type PresentFields = dto.PresentFields

// ApplyPresentFields copia cada campo exportado de topo de incoming para current
// quando o nome JSON está em present e não consta em immutable.
func ApplyPresentFields[T any](current *T, incoming T, present PresentFields, immutable []string) {
	dst, src := reflect.ValueOf(current).Elem(), reflect.ValueOf(incoming)
	t := dst.Type()
	for i := range t.NumField() {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		name := jsonFieldName(field)
		if name == "" || !present.Has(name) || containsFold(immutable, name) {
			continue
		}
		dst.Field(i).Set(src.Field(i))
	}
}

func jsonFieldName(field reflect.StructField) string {
	tag, ok := field.Tag.Lookup("json")
	if !ok {
		return field.Name
	}
	name, _, _ := strings.Cut(tag, ",")
	switch name {
	case "-":
		return ""
	case "":
		return field.Name
	}
	return name
}

func containsFold(list []string, s string) bool {
	return slices.ContainsFunc(list, func(item string) bool { return strings.EqualFold(item, s) })
}
