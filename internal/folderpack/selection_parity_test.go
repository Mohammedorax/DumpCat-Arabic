package folderpack

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Compare real restored trees with the original linear selection rule.
// Include parent directories created implicitly by selected leaves.
func TestRestoreSelectionParity(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	names := []string{"src", "src/a", "src/a/empty", "src/ab", "src/حساب", "src/a/x.txt", "src/a/y.txt", "src/ab/x.txt", "src/حساب/x.txt", "src/root.txt"}
	entries := map[string]string{}
	for i, name := range names {
		path := filepath.Join(root, name)
		if i < 5 {
			must(t, os.MkdirAll(path, 0700))
			entries[name] = ""
		} else {
			entries[name] = "payload: " + name
			must(t, os.WriteFile(path, []byte(entries[name]), 0600))
		}
	}
	for _, format := range []string{"zip", "zstd", "7z"} {
		t.Run(format, func(t *testing.T) {
			if format == "7z" {
				if _, err := sevenCommand(ctx); err != nil {
					t.Skip("7-Zip unavailable")
				}
			}
			archive, err := Backup(ctx, Options{Sources: []string{filepath.Join(root, "src")}, Dest: filepath.Join(root, format), Format: format})
			must(t, err)
			rng := rand.New(rand.NewPCG(37, 42))
			for i := range 10 {
				var selected []string
				for range i % 5 {
					selected = append(selected, names[rng.IntN(len(names))])
				}
				want := map[string]string{}
				for name, content := range entries {
					match := len(selected) == 0
					for _, s := range selected {
						if name == s || strings.HasPrefix(name, s+"/") {
							match = true
							break
						}
					}
					if match {
						want[name] = content
						for parent := filepath.Dir(filepath.FromSlash(name)); parent != "."; parent = filepath.Dir(parent) {
							want[filepath.ToSlash(parent)] = ""
						}
					}
				}
				dest := filepath.Join(root, fmt.Sprintf("out-%s-%d", format, i))
				must(t, Restore(ctx, archive, dest, "", selected))
				got := map[string]string{}
				must(t, filepath.WalkDir(dest, func(path string, d fs.DirEntry, err error) error {
					if err != nil || path == dest {
						return err
					}
					rel, err := filepath.Rel(dest, path)
					if err != nil {
						return err
					}
					var data []byte
					if !d.IsDir() {
						data, err = os.ReadFile(path)
					}
					got[filepath.ToSlash(rel)] = string(data)
					return err
				}))
				if !maps.Equal(want, got) {
					t.Fatalf("selected %q: got %v, want %v", selected, got, want)
				}
			}
		})
	}
}

// Cancel deterministically after a selected file has been staged, before
// publication. A timer would make the test dependent on disk speed.
type cancelOnStaging struct {
	context.Context
	cancel context.CancelFunc
	parent string
}

func (c cancelOnStaging) Err() error {
	items, err := os.ReadDir(c.parent)
	if err == nil {
		for _, item := range items {
			if strings.HasPrefix(item.Name(), ".dc-restore-") {
				if _, err := os.Stat(filepath.Join(c.parent, item.Name(), "first")); err == nil {
					c.cancel()
				}
			}
		}
	}
	return c.Context.Err()
}

func TestSelectiveZIPCancellation(t *testing.T) {
	file := selectionArchive(t, []string{"first", "skip", "second"})
	parent := t.TempDir()
	dest := filepath.Join(parent, "out")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := Restore(cancelOnStaging{ctx, cancel, parent}, file, dest, "", []string{"first", "second"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	items, err := os.ReadDir(parent)
	must(t, err)
	if len(items) != 0 {
		t.Fatalf("partial output after cancellation: %v", items)
	}
	must(t, Restore(context.Background(), file, dest, "", []string{"second"}))
	data, err := os.ReadFile(filepath.Join(dest, "second"))
	must(t, err)
	if string(data) != "second" {
		t.Fatal("retry returned different data")
	}
}

func TestCanceledSelectionLeavesNoParents(t *testing.T) {
	file := selectionArchive(t, []string{"a", "b"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	parent := filepath.Join(t.TempDir(), "new")
	err := Restore(ctx, file, filepath.Join(parent, "out"), "", []string{"a"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(parent); !os.IsNotExist(err) {
		t.Fatalf("canceled restore created its parent: %v", err)
	}
}

// The parent first appears just before disk-space planning. Cancel at the
// first poll from that point and record any staging directory still present.
type cancelDuringSizing struct {
	context.Context
	cancel context.CancelFunc
	parent string
	staged bool
}

func (c *cancelDuringSizing) Err() error {
	if items, err := os.ReadDir(c.parent); err == nil {
		for _, item := range items {
			if strings.HasPrefix(item.Name(), ".dc-restore-") {
				c.staged = true
			}
		}
		c.cancel()
	}
	return c.Context.Err()
}

func TestSelectiveZIPCancelDuringSizing(t *testing.T) {
	file := selectionArchive(t, []string{"first", "skip", "second"})
	parent := filepath.Join(t.TempDir(), "new")
	dest := filepath.Join(parent, "out")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	probe := &cancelDuringSizing{Context: ctx, cancel: cancel, parent: parent}
	err := Restore(probe, file, dest, "", []string{"second"})
	if !errors.Is(err, context.Canceled) || probe.staged {
		t.Fatalf("cancellation reached staging: staged=%v, err=%v", probe.staged, err)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("canceled restore published output: %v", err)
	}
	must(t, Restore(t.Context(), file, dest, "", []string{"second"}))
}
