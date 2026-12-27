package mssql

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
)

func TestSQLBundlePreserveUnidentifiedBAK(t *testing.T) {
	dir := localFiles(t.TempDir())
	const name = "remote.BAK"
	in := io.NopCloser(strings.NewReader("original"))
	check, remove, err := deferredBAKRemoval(dir, name, in)
	if err != nil {
		t.Fatalf("cleanup should not prevent archiving: %v", err)
	}
	if data, err := io.ReadAll(in); err != nil || string(data) != "original" {
		t.Fatalf("backup stream changed: %v", err)
	}
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	// The agent's stream has no stable file identity. A file with the
	// same name when cleanup runs could belong to a different operation.
	if err := os.WriteFile(dir.path(name), []byte("replaced"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := check(); err == nil || !strings.Contains(err.Error(), "يدوي") {
		t.Errorf("missing manual-review warning: %v", err)
	}
	if err := remove(context.Background()); err == nil {
		t.Error("cleanup accepted an unidentified file")
	}
	if data, err := os.ReadFile(dir.path(name)); err != nil || string(data) != "replaced" {
		t.Fatalf("unidentified file was altered: %v", err)
	}
}

func TestSQLBundleProtectReplacement(t *testing.T) {
	dir := localFiles(t.TempDir())
	name := "qa.bak"
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	hold := func() func() error {
		in, _, err := dir.Open(context.Background(), name)
		must(err)
		check, remove, err := deferredBAKRemoval(dir, name, in)
		must(err)
		must(in.Close())
		must(check())
		return func() error { return remove(context.Background()) }
	}
	must(os.WriteFile(dir.path(name), []byte("original"), 0600))
	remove := hold()
	must(os.Rename(dir.path(name), dir.path("original.bak")))
	must(os.WriteFile(dir.path(name), []byte("replaced"), 0600))
	if remove() == nil {
		t.Fatal("removed a replacement file")
	}
	data, err := os.ReadFile(dir.path(name))
	must(err)
	if string(data) != "replaced" {
		t.Fatal("replacement was altered")
	}
	remove = hold()
	must(remove())
	if _, err = os.Stat(dir.path(name)); !os.IsNotExist(err) {
		t.Fatal("unchanged file not cleaned")
	}
}
