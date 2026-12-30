package folderpack

import (
	"strings"
	"testing"
)

func TestSelectionAdversarialParity(t *testing.T) {
	pool := []string{"root", "root/a", "root/ab", "root/a/nested", "root/A", "root/عربي", "root/عربي/١", "root/e\u0301", "root/é", "root/🔎"}
	candidates := append([]string{}, pool...)
	for _, name := range pool {
		candidates = append(candidates, name+"/child", name+"suffix", name+"/a/sub", name+"2/sub")
	}
	for mask := range 1 << len(pool) {
		var selected []string
		for i, name := range pool {
			if mask&(1<<i) != 0 {
				selected = append(selected, name)
			}
		}
		selection := newRestoreSelection(selected)
		for _, n := range selected {
			selection.names[n] = true
		}
		for _, name := range candidates {
			want := len(selected) == 0
			for _, sel := range selected {
				if name == sel || strings.HasPrefix(name, sel+"/") {
					want = true
					break
				}
			}
			if selection.includes(name) != want {
				t.Fatalf("selection %v name %q want %v", selected, name, want)
			}
		}
	}
}

func BenchmarkSelectionDeep(b *testing.B) {
	name := strings.Repeat("a/", 32766) + "z"
	selected := []string{"a0", "unrelated"}
	for i := range 16 {
		selected = append(selected, strings.Repeat("b", i+1))
	}
	selection := newRestoreSelection(selected)
	for _, n := range selected {
		selection.names[n] = true
	}
	for b.Loop() {
		if selection.includes(name) {
			b.Fatal("unexpected match")
		}
	}
}
