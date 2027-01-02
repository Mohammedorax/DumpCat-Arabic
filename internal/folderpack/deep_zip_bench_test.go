package folderpack

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkSelectiveDeepZIP(b *testing.B) {
	selected := []string{"a0", "unrelated"}
	for i := range 16 {
		selected = append(selected, strings.Repeat("b", i+1))
	}
	names := append([]string(nil), selected...)
	for i := range 48 {
		names = append(names, strings.Repeat("a/", 32760)+fmt.Sprintf("%04d", i))
	}
	file := selectionArchive(b, names)
	var dest string
	for b.Loop() {
		dest = filepath.Join(b.TempDir(), "out")
		if err := Restore(context.Background(), file, dest, "", selected); err != nil {
			b.Fatal(err)
		}
	}
	files, err := os.ReadDir(dest)
	if err != nil || len(files) != len(selected) {
		b.Fatal(err, len(files))
	}
	for _, name := range selected {
		data, err := os.ReadFile(filepath.Join(dest, name))
		if err != nil || string(data) != name {
			b.Fatal(err, name)
		}
	}
}
