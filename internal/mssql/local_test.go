package mssql

import (
	"os"
	"testing"
)

func TestLocalSQL(t *testing.T) {
	for _, tc := range []struct {
		dynamic, fixed string
		open, want     int
		state          string
	}{
		{"", "1433", 1433, 1433, "listening"}, {"51891", "", 51891, 51891, "listening"}, {"0", "1544,1433", 1433, 1433, "listening"},
		{"0", "", 0, 0, "unknown"}, {"99999", "-1", 0, 0, "unknown"}, {"50891", "1445", 0, 50891, "closed"},
	} {
		x := selectBinding(LocalInstance{Name: "SHOP"}, []binding{{"127.0.0.1", tc.dynamic, tc.fixed}}, func(_ string, p int) bool { return p == tc.open })
		if x.State != tc.state || x.Port != tc.want {
			t.Fatalf("got %+v for %+v", x, tc)
		}
	}
	for _, state := range []string{"stopped", "disabled"} {
		selectBinding(LocalInstance{State: state}, []binding{{"127.0.0.1", "", "1433"}}, func(string, int) bool { t.Fatal("unexpected probe"); return false })
	}
	a := []LocalInstance{{Name: "SQLEXPRESS", Host: "127.0.0.1", State: "listening", Port: 50000}}
	if instancePort(a, "127.0.0.1", "sqlexpress") != 50000 || instancePort(a, "other", "SQLEXPRESS") != 0 {
		t.Fatal("wrong target")
	}
	a[0].Port = 50001
	if instancePort(a, "127.0.0.1", "SQLEXPRESS") != 50001 {
		t.Fatal("dynamic port not refreshed")
	}
	if os.Getenv("DUMPCAT_CHECK_LOCAL_SQL") == "1" {
		list := LocalInstances()
		t.Logf("Windows SQL instances: %+v", list)
		if len(list) == 0 {
			t.Fatal("no SQL instances")
		}
	}
}
