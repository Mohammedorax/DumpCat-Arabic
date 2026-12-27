package folderpack

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestFinishRestore(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows handle contention")
	}
	for _, mode := range []string{"temporary", "existing", "cancel", "permanent"} {
		t.Run(mode, func(t *testing.T) {
			parent := t.TempDir()
			tmp, dest := filepath.Join(parent, "tmp"), filepath.Join(parent, "dest")
			if err := os.Mkdir(tmp, 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			err := finishRestore(ctx, tmp, dest, func(a, b string) error {
				calls++
				if calls > 1 {
					return os.Rename(a, b)
				}
				switch mode {
				case "existing":
					if e := os.Mkdir(dest, 0700); e != nil {
						t.Fatal(e)
					}
				case "cancel":
					cancel()
				case "permanent":
					return os.ErrInvalid
				}
				return &os.LinkError{Op: "rename", Old: a, New: b, Err: os.ErrPermission}
			})
			if mode == "temporary" {
				if err != nil || calls != 2 {
					t.Fatalf("retry: %d, %v", calls, err)
				}
				if _, e := os.Stat(dest); e != nil {
					t.Fatal(e)
				}
				return
			}
			want := map[string]error{"existing": os.ErrExist, "cancel": context.Canceled, "permanent": os.ErrInvalid}[mode]
			if !errors.Is(err, want) || calls != 1 {
				t.Fatalf("calls %d, got %v, want %v", calls, err, want)
			}
			if _, e := os.Stat(tmp); e != nil {
				t.Fatal(e)
			}
		})
	}
}
