package folderpack

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
)

func TestSplitArchive(t *testing.T) {
	for _, format := range []string{"zip", "7z"} {
		t.Run(format, func(t *testing.T) {
			ctx := context.Background()
			if format == "7z" {
				if _, err := sevenCommand(ctx); err != nil {
					t.Skip("7-Zip unavailable")
				}
			}
			root := t.TempDir()
			src := filepath.Join(root, "source")
			must(t, os.Mkdir(src, 0700))
			data := make([]byte, (2<<20)+17)
			_, err := rand.Read(data)
			must(t, err)
			must(t, os.WriteFile(filepath.Join(src, "أرشيف.bin"), data, 0600))
			o := Options{Format: format, Dest: filepath.Join(root, "out"), Sources: []string{src}, SplitMB: 1}
			index, err := Backup(ctx, o)
			must(t, err)
			parts, err := Files(index)
			must(t, err)
			if len(parts) != 4 || parts[3] != index {
				t.Fatal(parts)
			}
			list, err := List(index, "")
			must(t, err)
			if len(list) != 2 {
				t.Fatal(list)
			}
			dest := filepath.Join(root, "restore")
			must(t, Restore(ctx, index, dest, "", []string{"source/أرشيف.bin"}))
			got, err := os.ReadFile(filepath.Join(dest, "source", "أرشيف.bin"))
			must(t, err)
			if !bytes.Equal(got, data) {
				t.Fatal("round trip mismatch")
			}
			next, err := Backup(ctx, o)
			must(t, err)
			must(t, Prune(o.Dest, 1))
			for _, path := range parts {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("expired part retained", path)
				}
			}
			parts, err = Files(next)
			must(t, err)
			b, err := os.ReadFile(parts[1])
			must(t, err)
			b[12] ^= 1
			must(t, os.WriteFile(parts[1], b, 0600))
			bad := filepath.Join(root, "damaged")
			if err = Restore(ctx, next, bad, "", nil); err == nil {
				t.Fatal("corrupt part accepted")
			}
			if _, err = os.Stat(bad); !os.IsNotExist(err) {
				t.Fatal("corrupt archive published a directory")
			}
			must(t, os.Remove(parts[0]))
			if _, err = Files(next); err == nil {
				t.Fatal("missing part accepted")
			}
		})
	}
}
