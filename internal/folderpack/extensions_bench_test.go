package folderpack

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkExcludedExtensions(b *testing.B) {
	root := b.TempDir()
	src := filepath.Join(root, "Branch")
	if err := os.Mkdir(src, 0700); err != nil {
		b.Fatal(err)
	}
	opt := Options{Sources: []string{src}, Dest: filepath.Join(root, "repo"), Format: "zstd", Threads: 1}
	for i := range 512 {
		opt.Exclude = append(opt.Exclude, fmt.Sprintf("*.tmp%03d", i))
	}
	for i := range 2048 {
		name := fmt.Sprintf("report-%04d.tmp%03d", i, i%512)
		if err := os.WriteFile(filepath.Join(src, name), nil, 0600); err != nil {
			b.Fatal(err)
		}
	}
	for i := range 16 {
		name := fmt.Sprintf("keep-%02d.bin", i)
		if err := os.WriteFile(filepath.Join(src, name), bytes.Repeat([]byte(name), 512), 0600); err != nil {
			b.Fatal(err)
		}
	}
	var out string
	for b.Loop() {
		a, err := Backup(context.Background(), opt)
		if err != nil {
			b.Fatal(err)
		}
		out = filepath.Join(b.TempDir(), "out")
		if err := Restore(context.Background(), a, out, "", nil); err != nil {
			b.Fatal(err)
		}
	}
	items, err := os.ReadDir(filepath.Join(out, "Branch"))
	if err != nil || len(items) != 16 {
		b.Fatal(err, len(items))
	}
	for i := range 16 {
		name := fmt.Sprintf("keep-%02d.bin", i)
		data, err := os.ReadFile(filepath.Join(out, "Branch", name))
		if err != nil || !bytes.Equal(data, bytes.Repeat([]byte(name), 512)) {
			b.Fatal(name, err)
		}
	}
}
