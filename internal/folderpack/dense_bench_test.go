package folderpack

import (
	"fmt"
	"strings"
	"testing"
)

func BenchmarkSelectionDense(b *testing.B) {
	selected := make([]string, 4096)
	for i := range selected {
		selected[i] = strings.Repeat("a/", i) + "b"
	}
	s := newRestoreSelection(selected)
	for _, v := range selected {
		s.names[v] = true
	}
	name := strings.Repeat("a/", 4096) + "z"
	for b.Loop() {
		if s.includes(name) {
			b.Fatal("unexpected selection")
		}
	}
}
func BenchmarkDenseCombined(b *testing.B) {
	selected := make([]string, 4096)
	for i := range selected {
		selected[i] = strings.Repeat("a/", i) + "b"
	}
	names := make([]string, 2048)
	for i := range names {
		names[i] = strings.Repeat("a/", 4096) + fmt.Sprintf("%d", i)
	}
	for b.Loop() {
		s := newRestoreSelection(selected)
		for _, v := range selected {
			s.names[v] = true
		}
		for _, name := range names {
			if s.includes(name) {
				b.Fatal("unexpected selection")
			}
		}
	}
}
