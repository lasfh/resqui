package apperr

import (
	"encoding/json"
	"testing"
)

func TestNonNilSlice(t *testing.T) {
	var nilSlice []string
	empty := NonNilSlice(nilSlice)
	if empty == nil || len(empty) != 0 {
		t.Fatalf("NonNilSlice(nil) = %#v, quer a lista vazia", empty)
	}
	if b, err := json.Marshal(empty); err != nil || string(b) != "[]" {
		t.Errorf("no JSON = %s (%v), quer []", b, err)
	}
	if b, _ := json.Marshal(nilSlice); string(b) != "null" {
		t.Errorf("a lista nula no JSON = %s; o teste perdeu a referência", b)
	}

	filled := []int{1, 2}
	if got := NonNilSlice(filled); len(got) != 2 || &got[0] != &filled[0] {
		t.Errorf("NonNilSlice(%v) = %v, quer a mesma lista", filled, got)
	}
	existing := []struct{}{}
	if got := NonNilSlice(existing); got == nil || len(got) != 0 {
		t.Errorf("NonNilSlice(vazia) = %#v", got)
	}
}
