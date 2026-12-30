package runner

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dumpcat/internal/engine"
	"dumpcat/internal/pipeline"
	"dumpcat/internal/storage"
)

// Compressed stream round trip with a closed SQLite fixture. Only the
// destinations and their commit latency are simulated.
func BenchmarkStreamSnapshot(b *testing.B) {
	src := filepath.Join(b.TempDir(), "src.db")
	dst := filepath.Join(b.TempDir(), "dst.db")
	db, err := sql.Open("sqlite", src)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TABLE ledger(id INTEGER PRIMARY KEY, memo BLOB); WITH RECURSIVE seq(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM seq WHERE x<8192) INSERT INTO ledger SELECT x,zeroblob(1024) FROM seq"); err != nil {
		b.Fatal(err)
	}
	if err = db.Close(); err != nil {
		b.Fatal(err)
	}
	original, err := os.ReadFile(src)
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		s := &streamSink{ctx: b.Context(), sinkBase: sinkBase{chain: pipeline.ChainOptions{Compression: pipeline.CompZstd, Threads: 1}}}
		for range 16 {
			s.targets = append(s.targets, &streamTarget{backend: &finalizingTarget{delay: 100 * time.Millisecond}})
		}
		w, err := s.Create("ledger.db", engine.FileOpts{Compress: true})
		if err != nil {
			b.Fatal(err)
		}
		f, err := os.Open(src)
		if err != nil {
			b.Fatal(err)
		}
		_, err = io.Copy(w, f)
		f.Close()
		if err != nil {
			b.Fatal(err)
		}
		if err = w.Close(); err != nil {
			b.Fatal(err)
		}
		blob := s.targets[0].backend.(*finalizingTarget).data.Bytes()
		for _, target := range s.targets {
			if !bytes.Equal(blob, target.backend.(*finalizingTarget).data.Bytes()) {
				b.Fatal("destination mismatch")
			}
		}
		r, cleanup, err := pipeline.NewReader(bytes.NewReader(blob), pipeline.CompZstd, false, "")
		if err != nil {
			b.Fatal(err)
		}
		out, err := os.Create(dst)
		if err != nil {
			b.Fatal(err)
		}
		_, err = io.Copy(out, r)
		cleanup()
		closeErr := out.Close()
		if err != nil || closeErr != nil {
			b.Fatal(err, closeErr)
		}
		got, err := os.ReadFile(dst)
		if err != nil || !bytes.Equal(original, got) {
			b.Fatal("round trip mismatch", err)
		}
		restored, err := sql.Open("sqlite", dst)
		if err != nil {
			b.Fatal(err)
		}
		var ok string
		err = restored.QueryRow("PRAGMA integrity_check").Scan(&ok)
		restored.Close()
		if err != nil || ok != "ok" {
			b.Fatal(ok, err)
		}
	}
}

type barrierTarget struct {
	storage.Backend
	ready   chan<- struct{}
	release <-chan struct{}
	drop    bool
}

func (d barrierTarget) PutStream(ctx context.Context, _ string, r io.Reader, _ *storage.Op) error {
	if d.drop {
		return io.ErrUnexpectedEOF
	}
	if _, err := io.Copy(io.Discard, r); err != nil {
		return err
	}
	d.ready <- struct{}{}
	select {
	case <-d.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func TestStreamCommitBarrier(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ready := make(chan struct{}, 2)
	release := make(chan struct{})
	s := &streamSink{ctx: ctx}
	for i := 0; i < 3; i++ {
		s.targets = append(s.targets, &streamTarget{backend: barrierTarget{ready: ready, release: release, drop: i == 1}})
	}
	w, err := s.Create("ledger", engine.FileOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write([]byte("data")); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- w.Close() }()
	for range 2 {
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatal("did not signal all destinations")
		}
	}
	if len(s.Files()) != 0 {
		t.Fatal("published before acknowledgements")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.targets[1].failed, io.ErrUnexpectedEOF) || len(s.Files()) != 1 || len(s.alive()) != 2 {
		t.Fatal("bad partial outcome")
	}
}
func TestStreamCommitFailures(t *testing.T) {
	for _, fail := range []int{1, 2} {
		s := &streamSink{ctx: t.Context()}
		for i := 0; i < 2; i++ {
			d := &finalizingTarget{}
			if i < fail {
				d.err = io.ErrClosedPipe
			}
			s.targets = append(s.targets, &streamTarget{backend: d})
		}
		w, err := s.Create("ledger", engine.FileOpts{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte("data")); err != nil {
			t.Fatal(err)
		}
		if err = w.Close(); (err != nil) != (fail == 2) || len(s.Files()) != 2-fail || len(s.alive()) != 2-fail {
			t.Fatal(err)
		}
	}
}

type interruptedStream struct{ storage.Backend }

func (interruptedStream) PutStream(_ context.Context, _ string, r io.Reader, _ *storage.Op) error {
	if _, err := io.CopyN(io.Discard, r, 17); err != nil {
		return err
	}
	return io.ErrUnexpectedEOF
}
func TestStreamMidwriteDrop(t *testing.T) {
	good := &finalizingTarget{}
	s := &streamSink{ctx: t.Context(), targets: []*streamTarget{{backend: interruptedStream{}}, {backend: good}}}
	w, err := s.Create("ledger", engine.FileOpts{})
	if err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("ledger"), 1024)
	if _, err := w.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.targets[0].failed, io.ErrUnexpectedEOF) || len(s.Files()) != 1 || !bytes.Equal(good.data.Bytes(), payload) {
		t.Fatal("wrong survivor or bytes")
	}
}
func TestStreamCancelWhileCommitting(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ready := make(chan struct{}, 2)
	s := &streamSink{ctx: ctx}
	for range 2 {
		s.targets = append(s.targets, &streamTarget{backend: barrierTarget{ready: ready}})
	}
	w, err := s.Create("ledger", engine.FileOpts{})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- w.Close() }()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("no commit started")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil || len(s.Files()) != 0 || len(s.alive()) != 0 {
			t.Fatal("canceled upload recorded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel stalled")
	}
}
