package folderpack

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkSevenRestore(t *testing.B) {
	if _, err := sevenCommand(context.Background()); err != nil {
		t.Skip(err)
	}
	t.StopTimer()
	root := t.TempDir()
	ctx := context.Background()
	src := filepath.Join(root, "src")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	data := func(i int) []byte { return bytes.Repeat([]byte(fmt.Sprintf("%08d", i)), 128+i) }
	name := func(i int) string { return fmt.Sprintf("item-%03d", i) }
	for i := range 128 {
		if err := os.WriteFile(filepath.Join(src, name(i)), data(i), 0600); err != nil {
			t.Fatal(err)
		}
	}
	archive, err := Backup(ctx, Options{Sources: []string{src}, Dest: filepath.Join(root, "backups"), Format: "7z", Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; n < t.N; n++ {
		out := filepath.Join(root, fmt.Sprint(n))
		t.StartTimer()
		if err := Restore(ctx, archive, out, "", nil); err != nil {
			t.Fatal(err)
		}
		t.StopTimer()
		for i := range 128 {
			b, e := os.ReadFile(filepath.Join(out, "src", name(i)))
			if e != nil {
				t.Fatal(e)
			}
			if !bytes.Equal(b, data(i)) {
				t.Fatal(i)
			}
		}
	}
}

func TestSevenStreamCorruption(t *testing.T) {
	if _, err := sevenCommand(context.Background()); err != nil {
		t.Skip(err)
	}
	root := t.TempDir()
	ctx := context.Background()
	src := filepath.Join(root, "src")
	must(t, os.Mkdir(src, 0700))
	for i := range 20 {
		must(t, os.WriteFile(filepath.Join(src, fmt.Sprintf("item-%03d", i)), bytes.Repeat([]byte(fmt.Sprintf("%08d", i)), 128), 0600))
	}
	archive, err := Backup(ctx, Options{Sources: []string{src}, Dest: filepath.Join(root, "backups"), Format: "7z", Threads: 1})
	must(t, err)
	out := filepath.Join(root, "out")
	check := func(ctx context.Context) {
		if err := Restore(ctx, archive, out, "", nil); err == nil {
			t.Fatal("accepted failure")
		} else {
			t.Log(err)
		}
		if _, err := os.Lstat(out); !os.IsNotExist(err) {
			t.Fatal("partial result")
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	check(canceled)
	data, err := os.ReadFile(archive)
	must(t, err)
	data[36] ^= 0x51
	must(t, os.WriteFile(archive, data, 0600))
	check(ctx)
}
