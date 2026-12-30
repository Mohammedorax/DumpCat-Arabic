package runner

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"dumpcat/internal/storage"
)

type logUploadProbe struct {
	storage.Backend
	local           bool
	putErr, listErr error
	listed          bool
	entries         []storage.Entry
}

func (p *logUploadProbe) IsLocal() bool { return p.local }

func (p *logUploadProbe) PutStream(ctx context.Context, rel string, r io.Reader, op *storage.Op) error {
	return p.putErr
}

func (p *logUploadProbe) List(ctx context.Context, rel string) ([]storage.Entry, error) {
	p.listed = true
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(5 * time.Millisecond):
		return p.entries, p.listErr
	}
}

func TestLogUploadLocal(t *testing.T) {
	target, src := logTargetFixture(t)
	ctx := context.Background()
	const rel = "job/wal/20261021/segment.zst"
	if err := putFile(ctx, target, src, rel, 65536, nil); err != nil {
		t.Fatal(err)
	}
	if err := putFile(ctx, target, src, rel, 65535, nil); err == nil || !strings.Contains(err.Error(), "wrong size") {
		t.Fatal(err)
	}
	probe := &logUploadProbe{Backend: target, local: true}
	if err := putFile(ctx, probe, src, rel+"missing", 65536, nil); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := putFile(ctx, probe, src, "job/wal", 0, nil); err == nil {
		t.Fatal("directory treated as a file")
	}
	if probe.listed {
		t.Fatal("local check enumerated siblings")
	}
}

func TestLogUploadRemote(t *testing.T) {
	_, src := logTargetFixture(t)
	const rel = "job/wal/segment"
	ctx := context.Background()
	drop := errors.New("dropped")
	p := &logUploadProbe{putErr: drop}
	if err := putFile(ctx, p, src, rel, 65536, nil); !errors.Is(err, drop) || p.listed {
		t.Fatal(err)
	}
	p.putErr = nil
	p.listErr = drop
	if err := putFile(ctx, p, src, rel, 65536, nil); !errors.Is(err, drop) || !p.listed {
		t.Fatal(err)
	}
	p.listErr = nil
	p.entries = make([]storage.Entry, 100000)
	if err := putFile(ctx, p, src, rel, 65536, nil); err == nil {
		t.Fatal("accepted missing file")
	}
	p.entries[99999] = storage.Entry{Name: "segment", Size: 1}
	if err := putFile(ctx, p, src, rel, 65536, nil); err == nil {
		t.Fatal("accepted wrong size")
	}
	p.entries[99999].Size = 65536
	if err := putFile(ctx, p, src, rel, 65536, nil); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := putFile(canceled, p, src, rel, 65536, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
