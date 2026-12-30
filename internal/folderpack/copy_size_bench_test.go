package folderpack

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func smallZIP(b *testing.B, count int) (string, map[string]BAK) {
	b.Helper()
	file := filepath.Join(b.TempDir(), "batch.zip")
	dest, err := os.Create(file)
	if err != nil {
		b.Fatal(err)
	}
	z := zip.NewWriter(dest)
	expected := map[string]BAK{}
	for i := range count {
		name := fmt.Sprintf("file-%05d.bak", i)
		data := bytes.Repeat([]byte(name), 32+i%64)
		w, err := z.Create(name)
		if err != nil {
			b.Fatal(err)
		}
		if _, err = w.Write(data); err != nil {
			b.Fatal(err)
		}
		expected[name] = BAK{int64(len(data)), digest(data)}
	}
	if err = z.Close(); err != nil {
		b.Fatal(err)
	}
	if err = dest.Close(); err != nil {
		b.Fatal(err)
	}
	return file, expected
}

func BenchmarkSmallZIPVerify(b *testing.B) {
	file, expected := smallZIP(b, 4096)
	for b.Loop() {
		if err := CheckBAKs(context.Background(), file, expected, ""); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSmallZIPRestore(b *testing.B) {
	file, expected := smallZIP(b, 128)
	var latest string
	for b.Loop() {
		latest = filepath.Join(b.TempDir(), "out")
		if err := Restore(context.Background(), file, latest, "", nil); err != nil {
			b.Fatal(err)
		}
	}
	for name, want := range expected {
		got, err := os.ReadFile(filepath.Join(latest, name))
		if err != nil || digest(got) != want.SHA256 {
			b.Fatal(name, err)
		}
	}
}
