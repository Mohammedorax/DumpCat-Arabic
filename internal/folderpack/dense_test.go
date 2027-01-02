package folderpack

import (
	"strings"
	"testing"
)

func TestLongSelectionOrder(t *testing.T) {
	base := strings.Repeat("x/", 129)
	pool := []string{"a", "a-", "a/ab", "a./x", "a/a", "a/a/b", "a/A", "a0", "a/\u0628\u064a\u0627\u0646", "a/\u0628"}
	for i := range pool {
		pool[i] = base + pool[i]
	}
	for _, a := range pool {
		for _, b := range pool {
			got, want := compareSelectionPath(a, b), strings.Compare(a+"/", b+"/")
			if (got < 0) != (want < 0) || (got > 0) != (want > 0) {
				t.Fatal(a, b)
			}
		}
	}
	for mask := 1; mask < 1<<len(pool); mask++ {
		var selected []string
		for i, v := range pool {
			if mask&(1<<i) != 0 {
				selected = append(selected, v)
			}
		}
		s := newRestoreSelection(selected)
		for _, n := range selected {
			s.names[n] = true
		}
		for _, p := range pool {
			for _, suffix := range []string{"", "/child", "-/nested", ".x/child", "/\u0641\u0631\u0639"} {
				name := p + suffix
				want := false
				for _, sel := range selected {
					if name == sel || strings.HasPrefix(name, sel+"/") {
						want = true
						break
					}
				}
				if s.includes(name) != want {
					t.Fatal(mask, name, want)
				}
			}
		}
	}
}
