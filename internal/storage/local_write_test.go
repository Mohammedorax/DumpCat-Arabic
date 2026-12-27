package storage

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func TestLocalInterruptedStream(t *testing.T) {
	b := &localBackend{root: t.TempDir()}
	ctx := context.Background()
	const name = "database.trn"
	if err := b.PutStream(ctx, name, strings.NewReader("prior"), nil); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{name, "new.trn"} {
		r := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF))
		if err := b.PutStream(ctx, target, r, nil); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("%s: source error lost: %v", target, err)
		}
	}
	if data, err := b.ReadFile(ctx, name); err != nil || string(data) != "prior" {
		t.Fatalf("existing backup changed: %q %v", data, err)
	}
	if entries, err := os.ReadDir(b.root); err != nil || len(entries) != 1 {
		t.Fatalf("failed stream published data or leaked staging files: %v %v", entries, err)
	}
	if err := b.PutStream(ctx, name, strings.NewReader("new"), nil); err != nil {
		t.Fatal(err)
	}
	if data, err := b.ReadFile(ctx, name); err != nil || string(data) != "new" {
		t.Fatalf("retry failed: %q %v", data, err)
	}
}

func TestLocalCopyFailure(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "source"), filepath.Join(dir, "target")
	if err := os.WriteFile(src, []byte("copy"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dst, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst+".partial", []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(context.Background(), src, dst); err == nil {
		t.Fatal("renamed a file over a directory")
	}
	if data, err := os.ReadFile(dst + ".partial"); err != nil || string(data) != "unrelated" {
		t.Fatalf("unrelated file overwritten: %q %v", data, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 3 {
		t.Fatalf("rename leaked staging files: %v %v", entries, err)
	}
}

func TestLocalProbePreservesExistingFile(t *testing.T) {
	b := &localBackend{root: t.TempDir()}
	name := filepath.Join(b.root, ".dumpcat-write-test")
	if err := os.WriteFile(name, []byte("prior"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Test(context.Background()); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(name); err != nil || string(data) != "prior" {
		t.Fatalf("existing file changed by storage probe: %q %v", data, err)
	}
}
