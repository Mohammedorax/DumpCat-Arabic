package engine

import (
	"reflect"
	"strings"
	"testing"
)

func TestTableExclusions(t *testing.T) {
	excluded := []string{"shop.audit", "shop.sales.big", "crm.x", "shop.", "shop.audit", "Shop.Mixed", "   shop.trim   ", "malformed", "shop. x", "shop..", "shop .space", "  مخزن.حركات  ", ".empty", "a.b.c", "a.*", "shop.sales.*"}
	// Keep the pre-index parser as a compatibility reference. A different
	// order, spelling or dropped duplicate can change the dump command.
	for _, list := range [][]string{nil, {}, excluded} {
		index := TableExclusions(list)
		for _, db := range []string{"shop", "crm", "Shop", "missing", "مخزن", "a", "a.b", "shop ", ""} {
			var expected []string
			for _, e := range list {
				name, pattern, ok := strings.Cut(strings.TrimSpace(e), ".")
				if ok && db == name && pattern != "" {
					expected = append(expected, pattern)
				}
			}
			if !reflect.DeepEqual(index[db], expected) {
				t.Fatalf("%q got %q, want %q", db, index[db], expected)
			}
		}
	}
}
