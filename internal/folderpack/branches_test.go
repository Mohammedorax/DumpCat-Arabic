package folderpack

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSourceOverlapReference(t *testing.T) {
	root := t.TempDir()
	volume := filepath.VolumeName(root) + string(filepath.Separator)
	names := []string{volume, root, filepath.Dir(root)}
	for _, name := range []string{"a", "A", "ab", "a/x", "a/x/y", "A/Y", "A/z", "Á", "á", "é", "e\u0301", "İ", "i", "Σ", "ς", "عربي", "عربي/بيانات", "other/بيانات", "🔎"} {
		names = append(names, filepath.Join(root, name))
	}
	if runtime.GOOS == "windows" {
		names = append(names, "Z:/", "Z:/a", "Z:/a/b", "//server/share/", "//server/share/foo", "//server/share2/foo", "//server/share/foo/bar")
	}
	for _, x := range names {
		for _, y := range names {
			a, b := filepath.Clean(x), filepath.Clean(y)
			if got, want := describeSource(a).overlaps(describeSource(b)), contains(a, b) || contains(b, a); got != want {
				t.Fatalf("overlap(%q,%q)=%v want %v", a, b, got, want)
			}
		}
	}
}
func TestCollidingAliasesReference(t *testing.T) {
	root := t.TempDir()
	opt := Options{Dest: filepath.Join(root, "out")}
	var want []string
	used := map[string]bool{}
	for i, name := range []string{"Ledger", "ledger-2", "LEDGER", "Ledger-4", "Ledger", "Ledger-2", "ledger", "بيانات", "بيانات", "بيانات-3", "بيانات", "Á", "á", "Á-3", "á"} {
		src := filepath.Join(root, fmt.Sprint(i), name)
		must(t, os.MkdirAll(src, 0700))
		opt.Sources = append(opt.Sources, src)
		alias := name
		for j := 2; used[strings.ToLower(alias)]; j++ {
			alias = fmt.Sprintf("%s-%d", name, j)
		}
		used[strings.ToLower(alias)] = true
		want = append(want, alias)
	}
	files, _, err := scan(context.Background(), opt)
	must(t, err)
	if len(files) != len(want) {
		t.Fatal(len(files))
	}
	for i, file := range files {
		if file.Name != want[i] {
			t.Fatalf("%d: got %q want %q", i, file.Name, want[i])
		}
	}
}
