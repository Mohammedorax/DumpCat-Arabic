package folderpack

import (
	"context"
	"crypto/sha256"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkIncrementalVerify(b *testing.B) {
	root := b.TempDir()
	src := filepath.Join(root, "ledger.bin")
	f, err := os.Create(src)
	if err != nil {
		b.Fatal(err)
	}
	want := sha256.New()
	const size = 128 << 20
	_, err = io.CopyN(io.MultiWriter(f, want), rand.New(rand.NewSource(90)), size)
	if err != nil {
		b.Fatal(err)
	}
	if err = f.Close(); err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	opt := Options{Sources: []string{src}, Dest: filepath.Join(root, "snapshots"), Format: "zstd", Threads: 1, Level: 1}
	opt.Baseline, err = Backup(ctx, opt)
	if err != nil {
		b.Fatal(err)
	}
	var latest string
	b.SetBytes(size)
	for b.Loop() {
		latest, err = Backup(ctx, opt)
		if err != nil {
			b.Fatal(err)
		}
	}
	out := filepath.Join(root, "out")
	if err = Restore(ctx, latest, out, "", nil); err != nil {
		b.Fatal(err)
	}
	restored, err := os.Open(filepath.Join(out, "ledger.bin"))
	if err != nil {
		b.Fatal(err)
	}
	defer restored.Close()
	got := sha256.New()
	if n, err := io.Copy(got, restored); err != nil || n != size || string(got.Sum(nil)) != string(want.Sum(nil)) {
		b.Fatal("bad restore", n, err)
	}
}
