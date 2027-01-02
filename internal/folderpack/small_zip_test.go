package folderpack

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkSmallFileZIP(b *testing.B) {
	for _, n := range []int{1, 1000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			root := b.TempDir()
			src := filepath.Join(root, "src")
			if err := os.Mkdir(src, 0700); err != nil {
				b.Fatal(err)
			}
			for i := 0; i < n; i++ {
				if err := os.WriteFile(filepath.Join(src, fmt.Sprintf("%04d.sql", i)), bytes.Repeat([]byte("INSERT INTO sample VALUES(123);\n"), 32), 0600); err != nil {
					b.Fatal(err)
				}
			}
			o := Options{Format: "zip", Sources: []string{src}, Dest: filepath.Join(root, "dest"), Level: 3}
			for b.Loop() {
				path, err := Backup(context.Background(), o)
				if err != nil {
					b.Fatal(err)
				}
				b.StopTimer()
				if err := os.Remove(path); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
			}
		})
	}
}

func TestZIPMemberIsolation(t *testing.T) {
	for _, level := range []int{1, 3, 9} {
		t.Run(fmt.Sprint(level), func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			src := filepath.Join(root, "src")
			must(t, os.Mkdir(src, 0700))
			data := map[string][]byte{"a.txt": bytes.Repeat([]byte("abc"), 70000), "b.txt": nil, "c.jpg": {1, 2, 3}, "d.sql": bytes.Repeat([]byte("xyz"), 90000), "e.txt": []byte("end")}
			var total int64
			for name, v := range data {
				must(t, os.WriteFile(filepath.Join(src, name), v, 0600))
				total += int64(len(v))
			}
			o := Options{Sources: []string{src}, Dest: filepath.Join(root, "out"), Format: "zip", Level: level}
			var done int64
			o.Progress = func(n, size int64) {
				if size != total || n < done || n > size {
					t.Fatal(n, size)
				}
				done = n
			}
			file, err := Backup(context.Background(), o)
			must(t, err)
			if done != total {
				t.Fatal(done)
			}
			z, err := zip.OpenReader(file)
			must(t, err)
			defer z.Close()
			if len(z.File) != len(data)+1 {
				t.Fatal(len(z.File))
			}
			for i := len(z.File) - 1; i >= 0; i-- {
				f := z.File[i]
				if f.FileInfo().IsDir() {
					continue
				}
				name := filepath.Base(f.Name)
				want, ok := data[name]
				if !ok {
					t.Fatal(name)
				}
				if (name == "c.jpg") != (f.Method == zip.Store) {
					t.Fatal(f.Name, f.Method)
				}
				r, err := f.Open()
				must(t, err)
				got, err := io.ReadAll(r)
				must(t, err)
				must(t, r.Close())
				if !bytes.Equal(got, want) {
					t.Fatal(name)
				}
				delete(data, name)
			}
			if len(data) != 0 {
				t.Fatal("missing members")
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			o.Dest = filepath.Join(root, "cancel")
			o.Progress = func(n, total int64) {
				if n > 0 {
					cancel()
				}
			}
			if _, err := Backup(ctx, o); !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			items, err := os.ReadDir(o.Dest)
			must(t, err)
			if len(items) > 0 {
				t.Fatal(items)
			}
		})
	}
}
