package storage

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"dumpcat/internal/folderpack"
	"golang.org/x/sys/unix"
)

// Use a disposable 2 MiB tmpfs supplied by CI. Never exhaust a host disk.
func TestLocalDiskFull(t *testing.T) {
	mount := os.Getenv("ORAX_QA_TMPFS")
	if mount == "" {
		t.Skip("requires disposable GitHub-hosted tmpfs")
	}
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Fatal("requires disposable GitHub-hosted runner")
	}
	var stat unix.Statfs_t
	if err := unix.Statfs(mount, &stat); err != nil {
		t.Fatal(err)
	}
	if stat.Type != unix.TMPFS_MAGIC || stat.Blocks*uint64(stat.Bsize) != 2<<20 {
		t.Fatal("refusing to fill anything except a 2 MiB tmpfs")
	}
	dir, err := os.MkdirTemp(mount, "test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	b := &localBackend{root: dir}
	ctx := context.Background()
	const name = "previous.trn"
	prior := []byte("last good transaction log")
	if err := b.PutStream(ctx, name, bytes.NewReader(prior), nil); err != nil {
		t.Fatal(err)
	}
	// A stored extension keeps the ZIP entry uncompressed.
	payload := make([]byte, 3<<20)
	src := filepath.Join(t.TempDir(), "payload.zip")
	if err := os.WriteFile(src, payload, 0600); err != nil {
		t.Fatal(err)
	}
	check := func(err error) {
		t.Helper()
		if !errors.Is(err, syscall.ENOSPC) {
			t.Fatalf("expected ENOSPC, got %v", err)
		}
		if data, err := b.ReadFile(ctx, name); err != nil || !bytes.Equal(data, prior) {
			t.Fatalf("previous backup changed: %v", err)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
			t.Fatalf("partial write left files on the volume: %v %v", entries, err)
		}
	}
	check(b.PutStream(ctx, name, bytes.NewReader(payload), nil))
	check(copyFile(ctx, src, b.LocalPath(name)))
	opts := folderpack.Options{Sources: []string{src}, Dest: dir, Format: "zip"}
	archive, err := folderpack.Backup(ctx, opts)
	check(err)
	if archive != "" {
		t.Fatal("failed backup published an archive")
	}
	if err := os.WriteFile(src, prior, 0600); err != nil {
		t.Fatal(err)
	}
	archive, err = folderpack.Backup(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "restored")
	if err := folderpack.Restore(ctx, archive, dest, "", nil); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dest, filepath.Base(src))); err != nil || !bytes.Equal(got, prior) {
		t.Fatalf("restored data did not match: %v", err)
	}
}
