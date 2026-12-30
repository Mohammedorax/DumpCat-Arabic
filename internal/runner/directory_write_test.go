package runner

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"dumpcat/internal/engine"
	"dumpcat/internal/pipeline"
)

func TestDirectoryWriters(t *testing.T) {
	dir := t.TempDir()
	s, err := newDirSink(dir, pipeline.ChainOptions{Compression: pipeline.CompZstd, Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			name := fmt.Sprintf("ledger-%02d", i)
			compressed := i%2 == 0
			f, err := s.Create(name, engine.FileOpts{Compress: compressed})
			if err != nil {
				t.Error(err)
				return
			}
			data := bytes.Repeat([]byte{byte(i + 1)}, i*8193)
			if _, err = f.Write(data); err != nil {
				t.Error(err)
				return
			}
			if err = f.Close(); err != nil {
				t.Error(err)
				return
			}
			if _, err = f.Write([]byte("stale")); err == nil {
				t.Error("closed writer accepted bytes")
			}
			if err = f.Close(); err != nil {
				t.Error(err)
			}
			if compressed {
				name += ".zst"
			}
			raw, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Error(err)
				return
			}
			comp, _ := pipeline.DetectFromName(name)
			rd, cleanup, err := pipeline.NewReader(bytes.NewReader(raw), comp, false, "")
			if err != nil {
				t.Error(err)
				return
			}
			defer cleanup()
			got, err := io.ReadAll(rd)
			if err != nil || !bytes.Equal(data, got) {
				t.Error(name, err)
			}
		}()
	}
	wg.Wait()
	files := s.Files()
	if len(files) != 16 {
		t.Fatal(len(files))
	}
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(dir, f.Name))
		if err != nil || f.SHA256 != fmt.Sprintf("%x", sha256.Sum256(raw)) || int64(len(raw)) != f.Size {
			t.Fatal(f.Name, err)
		}
	}
}

func TestDirectoryFailedWrite(t *testing.T) {
	dir := t.TempDir()
	s, err := newDirSink(dir, pipeline.ChainOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"aborted", "broken", "good"} {
		w, err := s.Create(name, engine.FileOpts{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(name)); err != nil {
			t.Fatal(err)
		}
		switch i {
		case 0:
			w.(engine.Aborter).Abort(errors.New("cancel"))
		case 1:
			if err = w.(*dirFile).f.Close(); err != nil {
				t.Fatal(err)
			}
			if w.Close() == nil {
				t.Fatal("lost file error")
			}
		default:
			if err = w.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if files := s.Files(); len(files) != 1 || files[0].Name != "good" {
		t.Fatal(files)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "good")); err != nil || string(data) != "good" {
		t.Fatal(err, string(data))
	}
}
