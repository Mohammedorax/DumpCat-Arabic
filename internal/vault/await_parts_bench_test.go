package vault

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkAwaitParts(b *testing.B) {
	for _, tc := range []struct{ n, missing int }{{2, 1}, {1000, 0}, {1000, 500}, {1000, 999}} {
		b.Run(fmt.Sprintf("parts=%d/missing=%d", tc.n, tc.missing), func(b *testing.B) {
			m := &Manager{root: b.TempDir(), ctx: b.Context()}
			k := "test"
			dest := b.TempDir()
			o := offer{ID: id(), Job: id(), File: "dc-20261230T123456.123456789Z-0123456789abcdef.dcsnap"}
			parts := filepath.Join(m.in(k), o.ID)
			if err := os.MkdirAll(parts, 0700); err != nil {
				b.Fatal(err)
			}
			if err := os.MkdirAll(m.out(k), 0700); err != nil {
				b.Fatal(err)
			}
			var requested []string
			for i := range tc.n {
				hash := fmt.Sprintf("%064x", i)
				name := "objects/" + hash + ".dcchunk"
				if i == tc.n-1 {
					name = o.File
				}
				o.Parts = append(o.Parts, part{Path: name, Hash: hash, Size: 1})
				requested = append(requested, hash)
				if i != tc.missing {
					if err := os.WriteFile(filepath.Join(parts, hash), []byte("x"), 0600); err != nil {
						b.Fatal(err)
					}
				}
			}
			if !o.valid() {
				b.Fatal("invalid offer")
			}
			if err := put(m.out(k), o.ID+".need", requested); err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				if err := m.receive(k, dest, o); err != nil {
					b.Fatal(err)
				}
			}
			if len(m.Archives) != 0 {
				b.Fatal("premature completion")
			}
		})
	}
}
