package folderpack

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestProtectedHistoryChecksAllManifests(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "ledger")
	dest := filepath.Join(root, "repo")
	must(t, os.WriteFile(src, []byte("123"), 0600))
	opt := Options{Sources: []string{src}, Dest: dest, Format: "zstd", Threads: 1}
	ctx := context.Background()
	first, err := Backup(ctx, opt)
	must(t, err)
	second, err := Backup(ctx, opt)
	must(t, err)
	eligible := map[string]bool{second: true}
	must(t, PruneEligible(dest, 1, eligible))
	original, err := os.ReadFile(first)
	must(t, err)
	must(t, os.WriteFile(first, []byte("invalid"), 0600))
	if err := PruneEligible(dest, 1, eligible); err == nil {
		t.Fatal("corrupt protected manifest accepted")
	}
	must(t, os.WriteFile(first, original, 0600))
	paths, err := Files(first)
	must(t, err)
	if len(paths) != 2 {
		t.Fatal(paths)
	}
	// The next pass must check the object again.
	data, err := os.ReadFile(paths[0])
	must(t, err)
	must(t, os.Remove(paths[0]))
	if err := PruneEligible(dest, 1, eligible); err == nil {
		t.Fatal("missing object accepted")
	}
	must(t, os.WriteFile(paths[0], data, 0600))
	// An actual expiry must still account for the shared object.
	eligible[first] = true
	must(t, PruneEligible(dest, 1, eligible))
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatal("first did not expire")
	}
	restored := filepath.Join(root, "out")
	must(t, Restore(ctx, second, restored, "", nil))
	got, err := os.ReadFile(filepath.Join(restored, "ledger"))
	must(t, err)
	if string(got) != "123" {
		t.Fatal("incomplete restore")
	}
}
