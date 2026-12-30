package folderpack

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkExplicitSources(b *testing.B) {
	for _, count := range []int{1, 64, 1024, 4096} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			ctx := context.Background()
			root := b.TempDir()
			src := filepath.Join(root, "Orders")
			if err := os.Mkdir(src, 0700); err != nil {
				b.Fatal(err)
			}
			opt := Options{Dest: filepath.Join(root, "archive"), Format: "zstd", Threads: 1}
			for i := range count {
				file := filepath.Join(src, fmt.Sprintf("invoice-%05d.txt", i))
				if err := os.WriteFile(file, []byte(filepath.Base(file)), 0600); err != nil {
					b.Fatal(err)
				}
				opt.Sources = append(opt.Sources, file)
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
			out := filepath.Join(root, "out")
			if err := Restore(ctx, latest, out, "", nil); err != nil {
				b.Fatal(err)
			}
			files, err := os.ReadDir(out)
			if err != nil || len(files) != count {
				b.Fatal(err, len(files))
			}
			for _, f := range opt.Sources {
				name := filepath.Base(f)
				data, err := os.ReadFile(filepath.Join(out, name))
				if err != nil || string(data) != name {
					b.Fatal(err, name)
				}
			}
		})
	}
}
