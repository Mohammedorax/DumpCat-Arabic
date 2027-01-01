package folderpack

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func selectionArchive(t testing.TB, names []string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "selection.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for _, name := range names {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(name, "/") {
			if _, err := w.Write([]byte(name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRestoreSelection(t *testing.T) {
	file := selectionArchive(t, []string{"Case/", "Case/a/b", "Case/sibling", "Case2/x", "حساب", "other"})
	root := t.TempDir()
	dest := filepath.Join(root, "ok")
	must(t, Restore(context.Background(), file, dest, "", []string{"Case", "حساب", "Case"}))
	for _, name := range []string{"Case/a/b", "حساب"} {
		data, err := os.ReadFile(filepath.Join(dest, name))
		must(t, err)
		if string(data) != name {
			t.Fatal(name)
		}
	}
	for _, name := range []string{"Case2", "other"} {
		if _, err := os.Stat(filepath.Join(dest, name)); !os.IsNotExist(err) {
			t.Fatal(name, err)
		}
	}
	for _, tc := range []struct {
		dest  string
		names []string
	}{{"all", nil}, {"empty", []string{}}, {"single", []string{"Case/a/b"}}} {
		target := filepath.Join(root, tc.dest)
		must(t, Restore(context.Background(), file, target, "", tc.names))
		data, err := os.ReadFile(filepath.Join(target, "Case/a/b"))
		must(t, err)
		if string(data) != "Case/a/b" {
			t.Fatal(tc.dest)
		}
		_, err = os.Stat(filepath.Join(target, "Case/sibling"))
		if len(tc.names) == 0 {
			must(t, err)
		} else if !os.IsNotExist(err) {
			t.Fatal(tc.dest, err)
		}
	}
	for _, name := range []string{"case", "Case/a", "Case/", "missing", ""} {
		bad := filepath.Join(root, "bad")
		err := Restore(context.Background(), file, bad, "", []string{"Case", name, "last"})
		if err == nil || err.Error() != fmt.Sprintf("عنصر مفقود %q", name) {
			t.Fatal(name, err)
		}
		if _, err := os.Stat(bad); !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

func BenchmarkRestoreSelectedZIP(b *testing.B) {
	names := make([]string, 60000)
	for i := range names {
		names[i] = fmt.Sprintf("records/%08d.txt", i)
	}
	file := selectionArchive(b, names)
	for _, count := range []int{1, 2000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			selected := names[len(names)-count:]
			for b.Loop() {
				dest := filepath.Join(b.TempDir(), "out")
				if err := Restore(context.Background(), file, dest, "", selected); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// Sparse directory trees exercise selection independently of large payload writes.
func BenchmarkRestoreSelectedDirectories(b *testing.B) {
	names := make([]string, 60000)
	for i := range names {
		names[i] = fmt.Sprintf("records/%08d/", i)
	}
	selected := make([]string, 2000)
	for i, name := range names[len(names)-len(selected):] {
		selected[i] = strings.TrimSuffix(name, "/")
	}
	file := selectionArchive(b, append(names, names[len(names)-1]+"data"))
	for b.Loop() {
		dest := filepath.Join(b.TempDir(), "out")
		if err := Restore(context.Background(), file, dest, "", selected); err != nil {
			b.Fatal(err)
		}
	}
}

func TestSingleZIPRestoreRejectsDamage(t *testing.T) {
	for _, tc := range []struct{ name, other string }{
		{"checksum", "other"}, {"collision", "TARGET"}, {"unsafe", "../outside"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := selectionArchive(t, []string{"target", tc.other})
			if tc.name == "checksum" {
				z, err := zip.OpenReader(file)
				must(t, err)
				offset, err := z.File[0].DataOffset()
				must(t, err)
				must(t, z.Close())
				f, err := os.OpenFile(file, os.O_WRONLY, 0)
				must(t, err)
				_, err = f.WriteAt([]byte("X"), offset)
				must(t, err)
				must(t, f.Close())
			}
			parent := t.TempDir()
			err := Restore(context.Background(), file, filepath.Join(parent, "out"), "", []string{"target"})
			if err == nil || (tc.name == "checksum" && !errors.Is(err, zip.ErrChecksum)) {
				t.Fatalf("unexpected restore result: %v", err)
			}
			children, err := os.ReadDir(parent)
			must(t, err)
			if len(children) != 0 {
				t.Fatalf("left partial output: %v", children)
			}
		})
	}
}

// A later selected member can fail after earlier files have already been
// written. No partial tree should be published, and the same destination
// should still be usable after the source has been repaired.
func TestSelectedDirectoryLateCRCFailure(t *testing.T) {
	file := selectionArchive(t, []string{"items/", "items/first", "items/last", "items2/unselected"})
	z, err := zip.OpenReader(file)
	must(t, err)
	offset, err := z.File[2].DataOffset()
	must(t, err)
	must(t, z.Close())
	change := func(b byte) {
		f, err := os.OpenFile(file, os.O_WRONLY, 0)
		must(t, err)
		_, err = f.WriteAt([]byte{b}, offset)
		must(t, err)
		must(t, f.Close())
	}
	parent := t.TempDir()
	dest := filepath.Join(parent, "out")
	selected := []string{"items", "items/first", "items"}
	change('X')
	if err := Restore(context.Background(), file, dest, "", selected); !errors.Is(err, zip.ErrChecksum) {
		t.Fatalf("expected late checksum failure, got %v", err)
	}
	children, err := os.ReadDir(parent)
	must(t, err)
	if len(children) != 0 {
		t.Fatalf("partial output after checksum error: %v", children)
	}
	change('i')
	must(t, Restore(context.Background(), file, dest, "", selected))
	for _, name := range []string{"items/first", "items/last"} {
		data, err := os.ReadFile(filepath.Join(dest, name))
		must(t, err)
		if string(data) != name {
			t.Fatalf("wrong retry content for %s", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dest, "items2")); !os.IsNotExist(err) {
		t.Fatalf("selected sibling: %v", err)
	}
}

func TestCanceledZIPContents(t *testing.T) {
	file := selectionArchive(t, []string{"a", "b"})
	zipReader, err := zip.OpenReader(file)
	must(t, err)
	defer zipReader.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	entries, _, err := contentsWithZIP(ctx, file, "", zipReader)
	if !errors.Is(err, context.Canceled) || len(entries) != 0 {
		t.Fatalf("canceled ZIP listing returned %d entries, error %v", len(entries), err)
	}
}

// An ancestor can absorb its descendants in the long-path search index,
// but every explicit request must still exist before publishing anything.
func TestLongSelectionMissingDescendant(t *testing.T) {
	parent := strings.Repeat("س", 129)
	leaf := parent + "/ok"
	file := selectionArchive(t, []string{parent + "/", leaf, parent + "/second", parent + "-/other", parent + "0/other"})
	root := t.TempDir()
	dest := filepath.Join(root, "restored")
	missing := parent + "/missing"
	err := Restore(t.Context(), file, dest, "", []string{parent, leaf, missing, "later"})
	if err == nil || err.Error() != fmt.Sprintf("عنصر مفقود %q", missing) {
		t.Fatalf("unexpected missing selection error: %v", err)
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatalf("destination after failed selection: %v", err)
	}
	must(t, Restore(t.Context(), file, dest, "", []string{leaf, parent, leaf}))
	for _, name := range []string{leaf, parent + "/second"} {
		got, err := os.ReadFile(filepath.Join(dest, name))
		must(t, err)
		if string(got) != name {
			t.Fatal("wrong restored contents")
		}
	}
	children, err := os.ReadDir(dest)
	must(t, err)
	if len(children) != 1 || children[0].Name() != parent {
		t.Fatal("unexpected sibling restored")
	}
}
