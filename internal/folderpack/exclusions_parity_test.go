package folderpack

import (
	"path"
	"path/filepath"
	"strings"
	"testing"
)

func TestExclusionsParity(t *testing.T) {
	// Keep the original rule semantics as an independent reference.
	previous := func(patterns []string, rel string) bool {
		for _, pattern := range patterns {
			pattern = strings.ToLower(strings.TrimSpace(filepath.ToSlash(pattern)))
			for _, name := range []string{path.Base(rel), rel} {
				if ok, _ := path.Match(pattern, strings.ToLower(name)); ok {
					return true
				}
			}
		}
		return false
	}
	names := []string{"x/.log", "a.", "file.log/", "a/b.lOg", "x.log/untouched", "x.x.tar.gz", "x.a/b.txt", "x.مختبر", "a.log.tmp", "x.abc]", "a..tmp", "data.💾", "a", "x/a", "x/sub/a", "A.LOG", "x/A.log", "X/ORDER.TXT", "orders/فاتورة.txt", "Orders/Item12", "x/UPPER", "literal]", "orders", "x/Été", "x/a*"}
	patterns := []string{"*.", "*.LOG", "*.abc]", "*.مختبر", "*.💾", "*.tmp", "*.tar.gz", "*.a/*.txt", "*.a/b.txt", "*.??", "*.[a-z]*", " A ", "", "x/a", "*.log", "?.log", "x/*", "order*.txt", "[x]/a", "X/[a-z]*", "orders/فاتورة.txt", "ORDERS/ITEM??", "upper", "literal]", "orders", "ÉTÉ", "x\\a", "a\\*"}
	cases := [][]string{nil, patterns, {"x/a", "x/A", "A", "*.log"}, {"x/*", "ORDERS", "[0-9]"}}
	for _, pattern := range patterns {
		cases = append(cases, []string{pattern})
	}
	for _, tc := range cases {
		rules, err := prepareExclusions(tc)
		if err != nil {
			t.Fatal(tc, err)
		}
		for _, name := range names {
			if rules.matches(name) != previous(tc, name) {
				t.Fatalf("patterns %q, name %q", tc, name)
			}
		}
	}
	if _, err := prepareExclusions([]string{"*", "bad["}); err == nil {
		t.Fatal("malformed pattern accepted")
	}
}
