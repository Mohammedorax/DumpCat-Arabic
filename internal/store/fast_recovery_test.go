package store

import (
	"path/filepath"
	"testing"
)

func TestFastRecoveryGuard(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "fixture.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.MayNeedFastRecovery() {
		t.Fatal("fresh catalog")
	}
	for _, x := range []struct {
		k, v string
		want bool
	}{
		{"unrelated", "set", false}, {"fastmode:1", "", false}, {"fastmode:220", "invalid json", true}, {"fastmode:220", "", false}, {"fastmode:1", "{}", true}, {"fastmode:2", "{}", true}, {"fastmode:1", "", true}, {"fastmode:2", "", false},
	} {
		if err := s.SetKV(x.k, x.v); err != nil {
			t.Fatal(err)
		}
		if s.MayNeedFastRecovery() != x.want {
			t.Fatal(x)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if !s.MayNeedFastRecovery() {
		t.Fatal("query errors must not suppress recovery")
	}
}
