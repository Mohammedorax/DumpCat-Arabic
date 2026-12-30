package folderpack

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkGuardedSnapshot(b *testing.B) {
	ctx := context.Background()
	root := b.TempDir()
	src := filepath.Join(root, "ledger.bin")
	data := bytes.Repeat([]byte("ledger  "), 1<<20)
	if err := os.WriteFile(src, data, 0600); err != nil {
		b.Fatal(err)
	}
	opt := Options{Sources: []string{src}, Dest: filepath.Join(root, "repo"), Format: "zstd", Threads: 1, Password: "isolated test password"}
	var err error
	opt.Baseline, err = Backup(ctx, opt)
	if err != nil {
		b.Fatal(err)
	}
	var out string
	for b.Loop() {
		file, err := Backup(ctx, opt)
		if err != nil {
			b.Fatal(err)
		}
		opt.Baseline = file
		out = filepath.Join(b.TempDir(), "out")
		if err = Restore(ctx, file, out, opt.Password, nil); err != nil {
			b.Fatal(err)
		}
	}
	got, err := os.ReadFile(filepath.Join(out, "ledger.bin"))
	if err != nil || !bytes.Equal(got, data) {
		b.Fatal(err)
	}
}
