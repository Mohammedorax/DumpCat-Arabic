package runner

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"dumpcat/internal/engine"
	"dumpcat/internal/pipeline"
)

func BenchmarkDirectorySnapshots(b *testing.B) {
	for _, count := range []int{1, 128} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			src := filepath.Join(b.TempDir(), "fixture.db")
			db, err := sql.Open("sqlite", src)
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			if _, err = db.Exec("CREATE TABLE ledger(id INTEGER PRIMARY KEY, data BLOB); INSERT INTO ledger VALUES (1,randomblob(65536))"); err != nil {
				b.Fatal(err)
			}
			if err = db.Close(); err != nil {
				b.Fatal(err)
			}
			data, err := os.ReadFile(src)
			if err != nil {
				b.Fatal(err)
			}
			want := fmt.Sprintf("%x", sha256.Sum256(data))
			dir := b.TempDir()
			for b.Loop() {
				s, err := newDirSink(dir, pipeline.ChainOptions{Compression: pipeline.CompNone})
				if err != nil {
					b.Fatal(err)
				}
				for i := range count {
					f, err := s.Create(fmt.Sprintf("tenant-%04d.db", i), engine.FileOpts{})
					if err != nil {
						b.Fatal(err)
					}
					if _, err = f.Write(data); err != nil {
						b.Fatal(err)
					}
					if err = f.Close(); err != nil {
						b.Fatal(err)
					}
				}
				files := s.Files()
				if len(files) != count {
					b.Fatal(len(files))
				}
				for _, file := range files {
					got, err := os.ReadFile(filepath.Join(dir, file.Name))
					if err != nil || file.SHA256 != want || !bytes.Equal(got, data) {
						b.Fatal(file.Name, err)
					}
				}
			}
		})
	}
}
