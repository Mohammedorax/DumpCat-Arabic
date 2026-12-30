package folderpack

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkProtectedHistory(b *testing.B) {
	ctx := context.Background()
	root := b.TempDir()
	src, dest := filepath.Join(root, "input"), filepath.Join(root, "repo")
	if err := os.Mkdir(src, 0700); err != nil {
		b.Fatal(err)
	}
	for i := range 128 {
		name := fmt.Sprintf("ledger-%d", i)
		if err := os.WriteFile(filepath.Join(src, name), []byte(name), 0600); err != nil {
			b.Fatal(err)
		}
	}
	latest, err := Backup(ctx, Options{Sources: []string{src}, Dest: dest, Format: "zstd", Threads: 1})
	if err != nil {
		b.Fatal(err)
	}
	data, err := os.ReadFile(latest)
	if err != nil {
		b.Fatal(err)
	}
	for i := range 127 {
		file := filepath.Join(dest, fmt.Sprintf("dc-20250101T000000.000000000Z-%016x.dcsnap", i))
		if err := os.WriteFile(file, data, 0600); err != nil {
			b.Fatal(err)
		}
	}
	eligible := map[string]bool{latest: true}
	for b.Loop() {
		if err := PruneEligible(dest, 1, eligible); err != nil {
			b.Fatal(err)
		}
	}
	snapshots, err := snapshots(dest)
	if err != nil || len(snapshots) != 128 {
		b.Fatal(err, len(snapshots))
	}
	out := filepath.Join(root, "restore")
	if err := Restore(ctx, snapshots[127], out, "", nil); err != nil {
		b.Fatal(err)
	}
	for i := range 128 {
		name := fmt.Sprintf("ledger-%d", i)
		contents, err := os.ReadFile(filepath.Join(out, "input", name))
		if err != nil || string(contents) != name {
			b.Fatal(err, name)
		}
	}
}
