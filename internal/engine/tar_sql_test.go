package engine

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkTarSQL(b *testing.B) {
	src, dst := b.TempDir(), b.TempDir()
	for i := 0; i < 512; i++ {
		if err := os.WriteFile(filepath.Join(src, fmt.Sprintf("db.t%d-schema.sql", i)), []byte(fmt.Sprintf("CREATE TABLE t%d (id INT);", i)), 0600); err != nil {
			b.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := TarDir(src, &buf); err != nil {
		b.Fatal(err)
	}
	want := sha256.Sum256(buf.Bytes())
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf.Reset()
		if err := TarDir(src, &buf); err != nil {
			b.Fatal(err)
		}
		if n, err := UntarTo(bytes.NewReader(buf.Bytes()), dst); n != 512 || err != nil {
			b.Fatal(n, err)
		}
	}
	b.StopTimer()
	if sha256.Sum256(buf.Bytes()) != want {
		b.Fatal("archive changed")
	}
	for i := 0; i < 512; i++ {
		got, err := os.ReadFile(filepath.Join(dst, fmt.Sprintf("db.t%d-schema.sql", i)))
		if err != nil || string(got) != fmt.Sprintf("CREATE TABLE t%d (id INT);", i) {
			b.Fatal(i, err)
		}
	}
}

func TestTarSnapshotRoundtrip(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "fixture.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TABLE records(id INTEGER PRIMARY KEY, payload BLOB); WITH RECURSIVE ids(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM ids WHERE x<1024) INSERT INTO records SELECT x, randomblob(1024) FROM ids"); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	for i, size := range []int{0, 1, 32767, 32768, 32769} {
		if err := os.WriteFile(filepath.Join(src, fmt.Sprint(i)), bytes.Repeat([]byte{byte(i)}, size), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := TarDir(src, &buf); err != nil {
		t.Fatal(err)
	}
	if n, err := UntarTo(bytes.NewReader(buf.Bytes()), dst); n != 6 || err != nil {
		t.Fatal(n, err)
	}
	files, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range files {
		before, err := os.ReadFile(filepath.Join(src, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		after, err := os.ReadFile(filepath.Join(dst, entry.Name()))
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal(entry.Name(), err)
		}
	}
	restored, err := sql.Open("sqlite", filepath.Join(dst, "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	var ok string
	if err := restored.QueryRow("PRAGMA integrity_check").Scan(&ok); err != nil || ok != "ok" {
		t.Fatal(ok, err)
	}
	if _, err := UntarTo(io.LimitReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()/2)), t.TempDir()); err == nil {
		t.Fatal("accepted truncated archive")
	}
}
