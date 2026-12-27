package mssql

import (
	"context"
	"os"
	"testing"
)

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
