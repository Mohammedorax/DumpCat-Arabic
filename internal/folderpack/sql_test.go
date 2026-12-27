package folderpack

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSQLBundleMembers(t *testing.T) {
	ctx := context.Background()
	for _, ext := range []string{".zip", ".7z"} {
		t.Run(ext, func(t *testing.T) {
			if ext == ".7z" {
				if _, err := sevenCommand(ctx); err != nil {
					t.Skip(err)
				}
			}
			dir := t.TempDir()
			payload := []byte("بيانات الاختبار")
			for _, name := range []string{"db-one.bak", "db-two.bak", "unrelated.bak"} {
				if err := os.WriteFile(filepath.Join(dir, name), payload, 0600); err != nil {
					t.Fatal(err)
				}
			}
			item := BAK{Size: int64(len(payload)), SHA256: fmt.Sprintf("%x", sha256.Sum256(payload))}
			want := map[string]BAK{"db-one.bak": item, "db-two.bak": item}
			archive := filepath.Join(t.TempDir(), "data"+ext)
			if err := PackBAKs(ctx, dir, archive, want, 1, 1); err != nil {
				t.Fatal(err)
			}
			if err := CheckBAKs(ctx, archive, want, ""); err != nil {
				t.Fatalf("only explicitly selected files may enter the archive: %v", err)
			}
			out := filepath.Join(t.TempDir(), "extract")
			item.SHA256 = "wrong"
			want["db-two.bak"] = item
			if err := CheckBAKs(ctx, archive, want, out); err == nil {
				t.Fatal("accepted modified BAK")
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Fatal("failed verification left plaintext BAKs behind")
			}
			if err := CheckBAKs(ctx, archive, want, dir); err == nil {
				t.Fatal("accepted an existing output directory")
			}
			if b, err := os.ReadFile(filepath.Join(dir, "unrelated.bak")); err != nil || string(b) != string(payload) {
				t.Fatal("unrelated file was touched")
			}
		})
	}
}
