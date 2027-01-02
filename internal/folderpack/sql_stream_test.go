package folderpack

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func sevenBAKFixture(t testing.TB, count, size int) (string, map[string]BAK) {
	t.Helper()
	ctx := context.Background()
	if _, err := sevenCommand(ctx); err != nil {
		t.Skip(err)
	}
	src := t.TempDir()
	archive := filepath.Join(t.TempDir(), "multi.7z")
	expected := make(map[string]BAK, count)
	for i := range count {
		name := fmt.Sprintf("db-%03d.bak", count-i)
		if i == 0 {
			name = "حساب الفرع.bak"
		}
		if i == 1 {
			name = "test data.bak"
		}
		data := bytes.Repeat([]byte{byte(i), 0x2b, 0x0a, 0xff}, size/4)
		if i >= 2 {
			data = append(data, byte(i))
		}
		mustBAK(t, os.WriteFile(filepath.Join(src, name), data, 0600))
		expected[name] = BAK{Size: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	}
	mustBAK(t, PackBAKs(ctx, src, archive, expected, 1, 1))
	return archive, expected
}

func mustBAK(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestCheckBAKStream(t *testing.T) {
	ctx := context.Background()
	archive, want := sevenBAKFixture(t, 5, 65536)
	must(t, CheckBAKs(ctx, archive, want, ""))
	out := filepath.Join(t.TempDir(), "restore")
	must(t, CheckBAKs(ctx, archive, want, out))
	for name, item := range want {
		data, err := os.ReadFile(filepath.Join(out, name))
		must(t, err)
		if int64(len(data)) != item.Size || fmt.Sprintf("%x", sha256.Sum256(data)) != item.SHA256 {
			t.Fatal(name)
		}
	}
	reject := func(label, path string) {
		t.Helper()
		dest := filepath.Join(t.TempDir(), label)
		if err := CheckBAKs(ctx, path, want, dest); err == nil {
			t.Fatalf("accepted %s", label)
		}
		if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s left output: %v", label, err)
		}
	}
	// Both names have the right size. Only a per-member hash distinguishes them.
	const a, b = "حساب الفرع.bak", "test data.bak"
	want[a], want[b] = want[b], want[a]
	reject("swapped", archive)
	want[a], want[b] = want[b], want[a]
	blob, err := os.ReadFile(archive)
	must(t, err)
	damaged := filepath.Join(t.TempDir(), "corrupt.7z")
	must(t, os.WriteFile(damaged, blob[:len(blob)/2], 0600))
	reject("truncated", damaged)
	// The first compressed block follows the 32-byte 7z signature header.
	blob[32] ^= 0xff
	must(t, os.WriteFile(damaged, blob, 0600))
	if _, _, err := contents(ctx, damaged, ""); err != nil {
		t.Fatalf("test must reach extraction: %v", err)
	}
	reject("corrupt", damaged)
}

func BenchmarkCheckBAKStream(b *testing.B) {
	archive, want := sevenBAKFixture(b, 64, 512<<10)
	for _, restore := range []bool{false, true} {
		b.Run(fmt.Sprintf("restore=%t", restore), func(b *testing.B) {
			b.SetBytes(64 * 512 << 10)
			for b.Loop() {
				output := ""
				if restore {
					output = filepath.Join(b.TempDir(), "out")
				}
				mustBAK(b, CheckBAKs(context.Background(), archive, want, output))
			}
		})
	}
}

// Cancel only once extraction has opened a file, without a timing race.
type cancelBAKWrite struct {
	context.Context
	cancel context.CancelFunc
	dest   string
}

func (c cancelBAKWrite) Err() error {
	if entries, err := os.ReadDir(c.dest); err == nil && len(entries) != 0 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestCancelBAKStream(t *testing.T) {
	archive, want := sevenBAKFixture(t, 3, 65536)
	dest := filepath.Join(t.TempDir(), "out")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := CheckBAKs(cancelBAKWrite{ctx, cancel, dest}, archive, want, dest)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancellation left output: %v", err)
	}
}
