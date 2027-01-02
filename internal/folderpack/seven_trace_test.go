package folderpack

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSevenTrace(t *testing.T) {
	entries := []entry{{Name: "d", Dir: true}, {Name: "d/a"}, {Name: "d/b"}}
	for _, s := range []string{"- d/\n- d/a\n- d/b\n", "- d/\n- d/b\n- d/a\n", "- d/\n- d/a\n", "- d/\n- d/A\n- d/b\n", "- d/\n- d/a\n- d/b\n- extra\n", ""} {
		tr := sevenTrace{limit: 100}
		for _, ch := range []byte(s) {
			tr.Write([]byte{ch})
		}
		if tr.matches(entries) != (s == "- d/\n- d/a\n- d/b\n") {
			t.Fatal(s)
		}
		tr.Write(bytes.Repeat([]byte("x"), 101))
		if tr.matches(entries) {
			t.Fatal("overflow")
		}
	}
	for _, input := range []string{"xx", "b"} {
		s := sevenStream{pipe: io.NopCloser(strings.NewReader(input))}
		if s.copy(context.Background(), entry{Size: 2, crc: "00000000"}, io.Discard) == nil {
			t.Fatal("invalid payload")
		}
	}
}
func TestSevenFullOrder(t *testing.T) {
	ctx := context.Background()
	if _, err := sevenCommand(ctx); err != nil {
		t.Skip(err)
	}
	root := t.TempDir()
	src := filepath.Join(root, "src")
	must(t, os.MkdirAll(filepath.Join(src, "nested"), 0700))
	files := map[string]string{"a.txt": "111", "b.txt": "222", "nested/empty": "", "nested/قاعدة.sql": "333"}
	for n, data := range files {
		must(t, os.WriteFile(filepath.Join(src, n), []byte(data), 0600))
	}
	archive, err := Backup(ctx, Options{Sources: []string{src}, Dest: filepath.Join(root, "backups"), Format: "7z", Threads: 1})
	must(t, err)
	out := filepath.Join(root, "out")
	must(t, Restore(ctx, archive, out, "", nil))
	for n, want := range files {
		b, e := os.ReadFile(filepath.Join(out, "src", n))
		must(t, e)
		if string(b) != want {
			t.Fatal(n)
		}
	}
	selected := filepath.Join(root, "picked")
	must(t, Restore(ctx, archive, selected, "", []string{"src/b.txt"}))
	if _, e := os.Stat(filepath.Join(selected, "src", "a.txt")); !os.IsNotExist(e) {
		t.Fatal("unselected file")
	}
}
