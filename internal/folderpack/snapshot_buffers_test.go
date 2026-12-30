package folderpack

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkIncrementalBuffers(b *testing.B) {
	for _, size := range []int{4096, blockSize + 7} {
		for _, threads := range []int{1, 6} {
			b.Run(fmt.Sprintf("bytes=%d/workers=%d", size, threads), func(b *testing.B) {
				root := b.TempDir()
				src := filepath.Join(root, "source")
				if err := os.Mkdir(src, 0700); err != nil {
					b.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(src, "data"), bytes.Repeat([]byte("a"), size), 0600); err != nil {
					b.Fatal(err)
				}
				o := Options{Sources: []string{src}, Dest: filepath.Join(root, "archive"), Threads: threads, Format: "zstd", Level: 1}
				if _, err := Backup(context.Background(), o); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				for b.Loop() {
					if _, err := Backup(context.Background(), o); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func TestSnapshotBufferSizes(t *testing.T) {
	for _, sizes := range [][]int{{0}, {1, 32, 256, 4096, 7, 23, 1, 12345, 27}, {1, blockSize - 1, blockSize, blockSize + 1, 2*blockSize + 1}} {
		t.Run(fmt.Sprint(sizes), func(t *testing.T) {
			root := t.TempDir()
			src := filepath.Join(root, "src")
			must(t, os.Mkdir(src, 0700))
			for i, size := range sizes {
				must(t, os.WriteFile(filepath.Join(src, fmt.Sprint(i)), bytes.Repeat([]byte{byte(i + 1)}, size), 0600))
			}
			for _, workers := range []int{1, 6} {
				archive, err := Backup(context.Background(), Options{Sources: []string{src}, Dest: filepath.Join(root, "backups"), Threads: workers, Level: 1})
				must(t, err)
				dest := filepath.Join(root, fmt.Sprint(workers))
				must(t, Restore(context.Background(), archive, dest, "", nil))
				for i, size := range sizes {
					data, err := os.ReadFile(filepath.Join(dest, "src", fmt.Sprint(i)))
					must(t, err)
					if !bytes.Equal(data, bytes.Repeat([]byte{byte(i + 1)}, size)) {
						t.Fatalf("file %d size %d workers %d differs", i, size, workers)
					}
				}
			}
		})
	}
}
