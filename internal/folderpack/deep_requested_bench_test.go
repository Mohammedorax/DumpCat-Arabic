package folderpack

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkDeepRequestedZIP(b *testing.B) {
	selected := []string{strings.Repeat(strings.Repeat("x", 192)+"/", 48) + "data"}
	for i := range 16 {
		selected = append(selected, fmt.Sprintf("file-%02d", i))
	}
	names := append([]string(nil), selected...)
	for i := range 512 {
		names = append(names, strings.Repeat("a/", 4800)+fmt.Sprintf("%04d", i))
	}
	file := selectionArchive(b, names)
	var dest string
	for b.Loop() {
		dest = filepath.Join(b.TempDir(), "out")
		if err := Restore(context.Background(), file, dest, "", selected); err != nil {
			b.Fatal(err)
		}
	}
	for _, name := range selected {
		data, err := os.ReadFile(filepath.Join(dest, name))
		if err != nil || string(data) != name {
			b.Fatal(err, name)
		}
	}
	if _, err := os.Stat(filepath.Join(dest, "a")); !os.IsNotExist(err) {
		b.Fatal("unexpected unselected output")
	}
}
