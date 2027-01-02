package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"testing"

	"dumpcat/internal/storage"
	"dumpcat/internal/store"
)

type sqlProbe struct {
	storage.Backend
	data []byte
}

func (b sqlProbe) Open(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(b.data)), nil
}

func BenchmarkSQLVerify(b *testing.B) {
	data := bytes.Repeat([]byte("insert into t values (1234);\n"), 1<<20)
	data = append(data, []byte("-- Dump completed\n")...)
	f := store.BackupFile{Kind: "sql", Name: "dump.sql", Size: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	backend := sqlProbe{data: data}
	b.ReportAllocs()
	b.SetBytes(f.Size)
	for b.Loop() {
		if err := new(Runner).verifyFile(context.Background(), new(Task), new(store.Run), new(store.RunLocation), backend, f); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSQLTail(b *testing.B) {
	data := bytes.Repeat([]byte("x"), 32<<10)
	w := &tailWriter{max: 512}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		w.Write(data)
	}
}

func TestSQLTailBoundary(t *testing.T) {
	for _, limit := range []int{0, 1, 512} {
		w := &tailWriter{max: limit}
		var want []byte
		for _, size := range []int{0, 1, 511, 512, 513, 5, 0, 32768, 6, 32, 480, 511, 10} {
			p := bytes.Repeat([]byte{byte(size)}, size)
			want = append(want, p...)
			if len(want) > limit {
				want = want[len(want)-limit:]
			}
			n, err := w.Write(p)
			clear(p)
			if err != nil || n != size || !bytes.Equal(w.b, want) {
				t.Fatalf("limit=%d size=%d got %d bytes err=%v", limit, size, n, err)
			}
		}
	}
}

func TestSQLVerifyTail(t *testing.T) {
	for _, tc := range []struct {
		name    string
		data    string
		badHash bool
		ok      bool
	}{
		{"split across reads", string(bytes.Repeat([]byte("x"), 32762)) + "Dump completed", false, true},
		{"outside tail", "Dump completed" + string(bytes.Repeat([]byte("x"), 512)), false, false},
		{"truncated", "Dump comple", false, false},
		{"checksum mismatch", "Dump completed", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(tc.data)
			f := store.BackupFile{Kind: "sql", Name: "dump.sql", Size: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
			if tc.badHash {
				f.SHA256 = fmt.Sprintf("%064x", 0)
			}
			err := new(Runner).verifyFile(context.Background(), new(Task), new(store.Run), new(store.RunLocation), sqlProbe{data: data}, f)
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected result: %v", err)
			}
		})
	}
}
