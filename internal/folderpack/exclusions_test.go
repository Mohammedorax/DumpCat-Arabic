package folderpack

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkIncrementalExclusions(b *testing.B) {
	for _, n := range []int{0, 16, 1024} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			ctx := context.Background()
			root := b.TempDir()
			source := filepath.Join(root, "Orders")
			if err := os.Mkdir(source, 0700); err != nil {
				b.Fatal(err)
			}
			opt := Options{Sources: []string{source}, Dest: filepath.Join(root, "backup"), Format: "zstd", Threads: 1}
			for i := range n + 32 {
				name := fmt.Sprintf("Invoice-%04d.txt", i)
				if err := os.WriteFile(filepath.Join(source, name), []byte(name), 0600); err != nil {
					b.Fatal(err)
				}
				if i < n {
					opt.Exclude = append(opt.Exclude, fmt.Sprintf("ORDERS/invoice-%04d.txt", i))
				}
			}
			baseline, err := Backup(ctx, opt)
			if err != nil {
				b.Fatal(err)
			}
			opt.Baseline = baseline
			var latest string
			for b.Loop() {
				latest, err = Backup(ctx, opt)
				if err != nil {
					b.Fatal(err)
				}
			}
			dest := filepath.Join(root, "restore")
			if err := Restore(ctx, latest, dest, "", nil); err != nil {
				b.Fatal(err)
			}
			files, err := os.ReadDir(filepath.Join(dest, "Orders"))
			if err != nil || len(files) != 32 {
				b.Fatal(err, len(files))
			}
			for i := range 32 {
				name := fmt.Sprintf("Invoice-%04d.txt", n+i)
				data, err := os.ReadFile(filepath.Join(dest, "Orders", name))
				if err != nil || string(data) != name {
					b.Fatal(err, name)
				}
			}
		})
	}
}
