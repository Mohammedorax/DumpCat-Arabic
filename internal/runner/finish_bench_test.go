package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"testing"
	"time"

	"dumpcat/internal/engine"
	"dumpcat/internal/storage"
)

type finalizingTarget struct {
	storage.Backend
	delay time.Duration
	data  bytes.Buffer
	err   error
}

func (t *finalizingTarget) PutStream(ctx context.Context, _ string, r io.Reader, _ *storage.Op) error {
	if _, err := io.Copy(&t.data, r); err != nil {
		return err
	}
	if t.delay > 0 {
		time.Sleep(t.delay)
	}
	return t.err
}

func BenchmarkStreamFinish(b *testing.B) {
	data := bytes.Repeat([]byte("INSERT INTO ledger VALUES (1);\n"), 8192)
	for _, n := range []int{1, 3, 16} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			for b.Loop() {
				s := &streamSink{ctx: b.Context()}
				for range n {
					s.targets = append(s.targets, &streamTarget{backend: &finalizingTarget{delay: 25 * time.Millisecond}})
				}
				file, err := s.Create("ledger.sql", engine.FileOpts{})
				if err != nil {
					b.Fatal(err)
				}
				if _, err := file.Write(data); err != nil {
					b.Fatal(err)
				}
				if err := file.Close(); err != nil {
					b.Fatal(err)
				}
				files := s.Files()
				if len(files) != 1 || files[0].SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) {
					b.Fatal("metadata")
				}
				for _, t := range s.targets {
					if !bytes.Equal(t.backend.(*finalizingTarget).data.Bytes(), data) {
						b.Fatal("content")
					}
				}
			}
		})
	}
}
