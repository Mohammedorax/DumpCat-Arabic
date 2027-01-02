package mssql

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"dumpcat/internal/engine"
	"dumpcat/internal/store"
)

func TestClosedBacklogHeaders(t *testing.T) {
	dir := t.TempDir()
	s := &logStream{h: &engine.LogHost{Dir: dir}}
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("incomplete"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func() {
		t.Helper()
		var want []string
		for _, n := range s.staged() {
			if _, err := os.Stat(filepath.Join(dir, n+".json")); err == nil {
				want = append(want, n)
			}
		}
		if got := s.Closed(); !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	write("ignored.trn.json")
	write("00000088-orphan.trn.json")
	for n := 12; n > 0; n-- {
		name := fmt.Sprintf("%08d-sales.trn", n)
		write(name)
		switch n {
		case 1: // missing
		case 2:
			write(name + ".JSON")
		default:
			write(name + ".json")
		}
		check()
	}
	name := "00000003-sales.trn"
	if _, err := s.Seal(t.Context(), &store.Job{}, name); err == nil {
		t.Fatal("corrupt header accepted")
	}
	if err := os.Remove(filepath.Join(dir, name+".json")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Seal(t.Context(), &store.Job{}, name); err == nil {
		t.Fatal("removed header accepted")
	}
	check()
}
