package mssql

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"dumpcat/internal/engine"
)

func TestMemberNamesMatchLegacy(t *testing.T) {
	unsafe := regexp.MustCompile("[^A-Za-z0-9_.-]")
	previous := func(s string) string {
		out := unsafe.ReplaceAllStringFunc(s, func(m string) string {
			var escaped strings.Builder
			for _, c := range []byte(m) {
				fmt.Fprintf(&escaped, "@%02x", c)
			}
			return escaped.String()
		})
		if out == "" || strings.HasPrefix(out, ".") {
			return "_" + out
		}
		return out
	}
	names := []string{"", "..", ".hidden", "A", "A_2", "a", "a_2", "A_4", "a", "a", "A_2", "A_2_2", "a_2", "📈", "العربية", "db@00", "a/b", "a:b", "é", "é"}
	for i := 0; i < 256; i++ {
		names = append(names, string([]byte{byte(i)}), strings.Repeat("المخزون_", 5)+strconv.Itoa(i))
	}
	for _, bundle := range []bool{true, false} {
		used := map[string]int{}
		old := map[string]bool{}
		for _, name := range names {
			base := previous(name)
			if got := engine.SafeFileName(name); got != base {
				t.Fatalf("encoding %q: got %q want %q", name, got, base)
			}
			if bundle {
				base = "db-" + base[:min(len(base), 120)]
			}
			want := base
			for k := 2; old[strings.ToLower(want)]; k++ {
				want = base + "_" + strconv.Itoa(k)
			}
			old[strings.ToLower(want)] = true
			if got := backupMemberName(name, bundle, used); got != want+FileSuffix {
				t.Fatalf("%q: got %q want %q", name, got, want+FileSuffix)
			}
		}
	}
}
