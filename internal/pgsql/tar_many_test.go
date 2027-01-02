package pgsql

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkTarManyTables(b *testing.B) {
	dir := b.TempDir()
	toc := map[string]string{}
	payload := []byte("1\tentry\n2\tdata\n\\.\n")
	for i := 0; i < 1024; i++ {
		name := fmt.Sprintf("%d.dat", i)
		toc[name] = "public.t" + fmt.Sprint(i)
		if err := os.WriteFile(filepath.Join(dir, name), payload, 0600); err != nil {
			b.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if _, err := tarDump(dir, &buf, toc); err != nil {
		b.Fatal(err)
	}
	want := sha256.Sum256(buf.Bytes())
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf.Reset()
		rows, err := tarDump(dir, &buf, toc)
		if err != nil {
			b.Fatal(err)
		}
		for _, t := range toc {
			if rows[t] != 2 {
				b.Fatal(t)
			}
		}
	}
	b.StopTimer()
	if sha256.Sum256(buf.Bytes()) != want {
		b.Fatal("archive changed")
	}
	tr := tar.NewReader(&buf)
	for len(toc) > 0 {
		h, err := tr.Next()
		if err != nil {
			b.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil || !bytes.Equal(data, payload) || toc[h.Name] == "" {
			b.Fatal(h.Name, err)
		}
		delete(toc, h.Name)
	}
}
func TestTarMixedFiles(t *testing.T) {
	dir := t.TempDir()
	files := map[string][]byte{"toc.dat": bytes.Repeat([]byte{1}, 65537), "1.dat": append(bytes.Repeat([]byte("a"), 32767), []byte("\n\\.\n")...), "2.dat": []byte("\\.\n"), "empty": nil}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	rows, err := tarDump(dir, &buf, map[string]string{"1.dat": "a", "2.dat": "b"})
	if err != nil || len(rows) != 2 || rows["a"] != 1 || rows["b"] != 0 {
		t.Fatal(err, rows)
	}
	tr := tar.NewReader(&buf)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		want, ok := files[h.Name]
		got, err := io.ReadAll(tr)
		if err != nil || !ok || !bytes.Equal(got, want) {
			t.Fatal(h.Name, err)
		}
		delete(files, h.Name)
	}
	if len(files) != 0 {
		t.Fatal("missing files")
	}
}
