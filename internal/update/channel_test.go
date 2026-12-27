package update

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestReleaseVersionOrder(t *testing.T) {
	ordered := []string{"2.6.0", "2.6.1-1", "2.6.1-alpha", "2.6.1-alpha.1", "2.6.1-dev", "2.6.1-rc.2", "2.6.1-rc.10", "2.6.1-rc.999999999999999999999999", "2.6.1-rc.a", "v2.6.1"}
	for i, a := range ordered {
		for j, b := range ordered {
			got := Compare(a, b)
			if (i < j && got != -1) || (i == j && got != 0) || (i > j && got != 1) {
				t.Errorf("%q vs %q: %d", a, b, got)
			}
		}
	}
	if Compare("2.6.1+windows.02", "v2.6.1") != 0 || Compare("v2.6", "2.6.0") != 0 {
		t.Fatal("metadata or legacy version comparison")
	}
}
func TestReleaseRejectMalformedVersion(t *testing.T) {
	for _, v := range []string{"vv2.6.1", "v 2.6.1", "2.6.1-", "2.6.1+", "2.06.1", "2.6.1-rc..2", "2.6.1-rc.01", "2.6.1-a/b", "2.6.1+a+b", "2.6.1-م"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _ = json.NewEncoder(w).Encode(Release{Version: v}) }))
		t.Cleanup(srv.Close)
		if _, err := Fetch(context.Background(), srv.URL+"/rel", nil); err == nil {
			t.Errorf("invalid release accepted: %q", v)
		}
	}
}

func TestAutoAnyHourAttemptsOncePerCalendarDay(t *testing.T) {
	e, audit := autoEnv(t, 0, 0)
	probe = func(context.Context, string, string) error { return errors.New("test failure") }
	p := e.m.Policy()
	p.Loc = time.FixedZone("Aden", 3*60*60)
	at := time.Date(2026, 12, 27, 23, 30, 0, 0, p.Loc)
	for i, offset := range []time.Duration{0, 5 * time.Minute, 31 * time.Minute} {
		e.m.autoTick(context.Background(), p, at.Add(offset))
		waitPhase(t, e.m, "failed")
		want := 1
		if i == 2 {
			want = 2
		}
		if len(*audit) != want {
			t.Fatalf("tick %d: got %d attempts, want %d", i, len(*audit), want)
		}
	}
	noRestart(t, e)
}

func TestAutoStableChannel(t *testing.T) {
	e, audit := autoEnv(t, 0, 0)
	e.m.Version = "1.0.1-dev"
	e.m.autoTick(context.Background(), e.m.Policy(), time.Now())
	if len(*audit) != 0 || e.m.Status().Auto.Blocked == "" {
		t.Fatal("automatic upgrade attempted on development build")
	}
	noRestart(t, e)
	e.m.Version = "1.0.0"
	for _, tc := range []struct {
		target string
		want   bool
	}{
		{"1.1.0-dev", false}, {"1.1.0-rc.1", false}, {"1.1.0", true}, {"1.0.0", false}, {"0.9.0", false}, {"bad", false},
	} {
		if e.m.autoEligible(&Release{Version: tc.target, SignedBy: "test"}) != tc.want {
			t.Errorf("unexpected automatic eligibility: %s", tc.target)
		}
	}
	if e.m.autoEligible(&Release{Version: "2.0.0"}) {
		t.Fatal("unsigned candidate accepted")
	}
}

func TestBundledEngineUsesPackageUpdater(t *testing.T) {
	e, audit := autoEnv(t, 0, 0)
	e.m.Bundled = true
	if _, err := e.m.Check(context.Background(), ""); !errors.Is(err, errBundled) {
		t.Fatal("queried engine feed", err)
	}
	if err := e.m.Install("", true, "admin"); !errors.Is(err, errBundled) {
		t.Fatal("forced engine-only install", err)
	}
	if err := e.m.Rollback("admin"); !errors.Is(err, errBundled) {
		t.Fatal("engine-only rollback", err)
	}
	e.m.autoTick(context.Background(), e.m.Policy(), time.Now())
	st := e.m.Status()
	if st.Available || st.Rollback.Available || st.Auto.Blocked == "" || len(*audit) != 0 {
		t.Fatal("standalone engine update exposed in desktop mode")
	}
	noRestart(t, e)
}
