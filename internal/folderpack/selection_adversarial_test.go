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

func TestLongSelectionPrefixLengths(t *testing.T) {
	for _, size := range []int{255, 256, 257, 2048} {
		long := strings.Repeat("x/", (size-1)/2) + strings.Repeat("y", 2-size%2)
		selected := []string{"leaf", "x/a", long, "فرع", "leaf"}
		s := newRestoreSelection(selected)
		for _, key := range selected {
			s.names[key] = true
		}
		for _, name := range []string{long, long + "/leaf", long + "/nested/child", long + "2", long + "2/leaf", "فرع/sub", long[:len(long)-2], "leaf/file", "Leaf/file", "x/a/child", "x/ab", strings.Repeat("z/", 32760) + "tail"} {
			want := false
			for _, key := range selected {
				if name == key || strings.HasPrefix(name, key+"/") {
					want = true
					break
				}
			}
			if got := s.includes(name); got != want {
				t.Fatal(size, name, got, want)
			}
		}
	}
}
