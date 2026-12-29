package grpcclient

import (
	"encoding/json"

	"google.golang.org/protobuf/reflect/protoreflect"
)

const maxSampleDepth = 6

// SamplePayload gera um exemplo JSON formatado para uma mensagem protobuf,
// tratando Well-Known Types comuns, maps, listas e proteção contra ciclos.
func SamplePayload(md protoreflect.MessageDescriptor) string {
	if md == nil {
		return "{}"
	}
	v := sampleMessage(md, map[protoreflect.FullName]bool{}, 0)
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(b)
}

func sampleMessage(md protoreflect.MessageDescriptor, seen map[protoreflect.FullName]bool, depth int) any {
	full := md.FullName()
	switch full {
	case "google.protobuf.Timestamp":
		return "2026-01-01T00:00:00Z"
	case "google.protobuf.Duration":
		return "1s"
	case "google.protobuf.Empty":
		return map[string]any{}
	case "google.protobuf.Struct":
		return map[string]any{}
	case "google.protobuf.Value":
		return ""
	case "google.protobuf.ListValue":
		return []any{}
	case "google.protobuf.StringValue":
		return ""
	case "google.protobuf.BoolValue":
		return false
	case "google.protobuf.Int32Value", "google.protobuf.Int64Value",
		"google.protobuf.UInt32Value", "google.protobuf.UInt64Value":
		return 0
	case "google.protobuf.FloatValue", "google.protobuf.DoubleValue":
		return 0.0
	case "google.protobuf.BytesValue":
		return ""
	}

	if depth >= maxSampleDepth || seen[full] {
		return map[string]any{}
	}
	seen[full] = true
	defer delete(seen, full)

	obj := make(map[string]any, md.Fields().Len())
	usedOneofs := map[protoreflect.FullName]bool{}
	fields := md.Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		if oo := f.ContainingOneof(); oo != nil && !oo.IsSynthetic() {
			if usedOneofs[oo.FullName()] {
				continue
			}
			usedOneofs[oo.FullName()] = true
		}
		if f.IsMap() {
			val := sampleScalarOrMsg(f.MapValue(), seen, depth+1)
			obj[f.JSONName()] = map[string]any{"key": val}
			continue
		}
		if f.IsList() {
			obj[f.JSONName()] = []any{sampleScalarOrMsg(f, seen, depth+1)}
			continue
		}
		obj[f.JSONName()] = sampleScalarOrMsg(f, seen, depth+1)
	}
	return obj
}

func sampleScalarOrMsg(f protoreflect.FieldDescriptor, seen map[protoreflect.FullName]bool, depth int) any {
	switch f.Kind() {
	case protoreflect.BoolKind:
		return false
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint32Kind, protoreflect.Fixed32Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return 0
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return 0.0
	case protoreflect.StringKind:
		return ""
	case protoreflect.BytesKind:
		return ""
	case protoreflect.EnumKind:
		vals := f.Enum().Values()
		if vals.Len() > 0 {
			return string(vals.Get(0).Name())
		}
		return 0
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return sampleMessage(f.Message(), seen, depth)
	default:
		return nil
	}
}
