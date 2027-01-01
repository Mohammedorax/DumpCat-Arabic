package mssql

import (
	"context"
	"crypto/sha256"
	"testing"

	"dumpcat/internal/store"
)

func TestContentComparison(t *testing.T) {
	set := func(rows ...[]any) rowSet {
		var result rowSet
		h := sha256.New()
		for _, row := range rows {
			result.add(h, row, new([64]byte))
		}
		return result
	}
	a := []any{"عربي", nil, []byte{0, 255}}
	b := []any{"عربي", "", []byte{0, 255}}
	if set(a, b) != set(b, a) || set(a, b) == set(a, a) || set(a, a) == set(b, b) ||
		set([]any{"ab", "c"}) == set([]any{"a", "bc"}) || set(a) == set(b) {
		t.Fatal("content check failed on unordered, duplicate or nullable rows")
	}
	run := &store.Run{Meta: map[string]any{}}
	if CheckContent(context.Background(), nil, run, store.DrillDB{}) != nil {
		t.Fatal("legacy backup should not require signatures")
	}
	run.Meta[contentKey] = map[string]any{"orders": ""}
	c := CheckContent(context.Background(), nil, run, store.DrillDB{Name: "orders"})
	if c == nil || c.Status != store.CheckFailed {
		t.Fatal("unavailable signatures cannot pass")
	}
}
