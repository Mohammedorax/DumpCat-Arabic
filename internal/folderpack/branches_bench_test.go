package folderpack

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkFolderBranches(b *testing.B) {
	ctx := context.Background()
	root := b.TempDir()
	opt := Options{Dest: filepath.Join(root, "repo"), Format: "zstd", Threads: 1}
	const count = 1536
	for n := range count {
		folder := filepath.Join(root, fmt.Sprintf("branch-%04d", n), "Ledger")
		if err := os.MkdirAll(folder, 0700); err != nil {
			b.Fatal(err)
		}
		if n%64 == 0 {
			if err := os.WriteFile(filepath.Join(folder, "report"), []byte(fmt.Sprint(n)), 0600); err != nil {
				b.Fatal(err)
			}
		}
		opt.Sources = append(opt.Sources, folder)
	}
	var dest string
	for b.Loop() {
		archive, err := Backup(ctx, opt)
		if err != nil {
			b.Fatal(err)
		}
		dest = filepath.Join(b.TempDir(), "out")
		if err = Restore(ctx, archive, dest, "", nil); err != nil {
			b.Fatal(err)
		}
	}
	files, err := os.ReadDir(dest)
	if err != nil || len(files) != count {
		b.Fatal(len(files), err)
	}
	for n := range count {
		name := "Ledger"
		if n != 0 {
			name += fmt.Sprintf("-%d", n+1)
		}
		dir := filepath.Join(dest, name)
		children, err := os.ReadDir(dir)
		if err != nil {
			b.Fatal(err)
		}
		if n%64 == 0 {
			data, err := os.ReadFile(filepath.Join(dir, "report"))
			if err != nil || string(data) != fmt.Sprint(n) || len(children) != 1 {
				b.Fatal(dir, err)
			}
		} else if len(children) != 0 {
			b.Fatal(dir)
		}
	}
}
