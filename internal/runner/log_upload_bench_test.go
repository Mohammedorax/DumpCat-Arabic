package runner

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"dumpcat/internal/storage"
	"dumpcat/internal/store"
)

func logTargetFixture(tb testing.TB) (storage.Backend, string) {
	tb.Helper()
	sm := storage.NewManager(nil, tb.TempDir(), func() string { return "" }, func() []string { return nil })
	b, err := sm.Get(&store.Storage{Type: "local", Config: map[string]string{"path": tb.TempDir()}})
	if err != nil {
		tb.Fatal(err)
	}
	source := filepath.Join(tb.TempDir(), "staged")
	if err := os.WriteFile(source, bytes.Repeat([]byte{0x7f}, 65536), 0600); err != nil {
		tb.Fatal(err)
	}
	return b, source
}

func BenchmarkPutLogFile(b *testing.B) {
	for _, n := range []int{0, 5000, 20000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			target, src := logTargetFixture(b)
			for i := range n {
				if err := os.WriteFile(target.LocalPath(fmt.Sprintf("segment-%06d", i)), nil, 0600); err != nil {
					b.Fatal(err)
				}
			}
			for b.Loop() {
				if err := putFile(context.Background(), target, src, "segment-next", 65536, nil); err != nil {
					b.Fatal(err)
				}
			}
			got, err := os.ReadFile(target.LocalPath("segment-next"))
			if err != nil || !bytes.Equal(got, bytes.Repeat([]byte{0x7f}, 65536)) {
				b.Fatal("bad upload", err)
			}
		})
	}
}
