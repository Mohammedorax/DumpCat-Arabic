package mssql

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSQLBundleLongNames(t *testing.T) {
	dir := t.TempDir()
	used := map[string]bool{}
	prefix := strings.Repeat("المخزون", 14)
	for _, db := range []string{prefix + "أ", prefix + "ب", "Sales", "SALES", "CON", "a/b", "a:b"} {
		name := backupMemberName(db, true, used)
		if len(name) > 200 || !strings.HasSuffix(name, ".bak") || !filepath.IsLocal(name) || filepath.Base(name) != name {
			t.Fatalf("invalid member name %q", name)
		}
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	if got := backupMemberName("Classic", false, used); got != "Classic.bak" {
		t.Fatal(got)
	}
}
